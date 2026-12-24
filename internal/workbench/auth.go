package workbench

// 登录与身份。两条入口：
//   - 本机 Host（127.0.0.1 / localhost，含 ProtoHub 本机服务反代，它把 Host 改写成 127.0.0.1）一律视为管理员；
//     ProtoHub 那一层只放行管理员，所以这里不再要求登录。
//   - 公网 Host（auth.env 的 PUBLIC_URL）必须经 SSO 或 Token 登录。OWNER_OPEN_ID 是管理员，其余账号只能看和写评价。
//   - 团队服务（-profile team）：本机 Host 不再免登录；非管理员是 member，可上传版本、产物和裁判结果，
//     只看自己创建或已分享的项目。CLI 用个人 API Token（Authorization: Bearer）代替 cookie。
// 日志与报错里不出现 secret、code、token。

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)


type Identity struct {
	Role   string // owner | member（团队服务）| guest（个人服务的公网访客）
	OpenID string // 本机免登录的管理员取 OWNER_OPEN_ID，可能为空
	Name   string
	Avatar string // 头像文件 ID，空表示没有
}

type authUser struct {
	OpenID string `json:"openId"`
	Name   string `json:"name"`
	Avatar string `json:"avatar,omitempty"`
}
type authSession struct {
	OpenID    string    `json:"openId"`
	ExpiresAt time.Time `json:"expiresAt"`
}
type authFile struct {
	Users    map[string]authUser    `json:"users"`
	Sessions map[string]authSession `json:"sessions"`         // key = sha256(token)
	Tokens   map[string]apiToken    `json:"tokens,omitempty"` // key = sha256(token)
}

// apiToken 是给 CLI 用的个人令牌，明文只在创建时返回一次。
type apiToken struct {
	ID         string    `json:"id"`
	OpenID     string    `json:"openId"`
	Label      string    `json:"label"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt,omitempty"`
}

type Auth struct {
	env          map[string]string
	publicHost   string // 不含端口
	publicNoAuth bool   // 仅 personal 公网入口免登录（访客只读+评价）
	dir          string
	mu           sync.Mutex
	data         authFile
	team         bool // 团队服务：本机 Host 也要登录或 Token
	dlBindings   map[string]string // 内网 /x/ 入口的 SSO 绑定表，见 dlsso.go
	dlBindingsAt time.Time
}

func parseEnvFile(path string) map[string]string {
	out := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			out[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return out
}

// openAuth 读取 <data>/auth.env；没有 PUBLIC_URL 时只开本机入口。
func openAuth(dataRoot string) (*Auth, error) {
	a := &Auth{env: parseEnvFile(filepath.Join(dataRoot, "auth.env")), dir: filepath.Join(dataRoot, "auth"),

		data: authFile{Users: map[string]authUser{}, Sessions: map[string]authSession{}, Tokens: map[string]apiToken{}}}
	if raw, err := os.ReadFile(filepath.Join(a.dir, "auth.json")); err == nil {
		if err := json.Unmarshal(raw, &a.data); err != nil {
			return nil, fmt.Errorf("读取登录数据失败: %w", err)
		}
		if a.data.Users == nil {
			a.data.Users = map[string]authUser{}
		}
		if a.data.Sessions == nil {
			a.data.Sessions = map[string]authSession{}
		}
		if a.data.Tokens == nil {
			a.data.Tokens = map[string]apiToken{}
		}
	}
	if u, err := url.Parse(a.env["PUBLIC_URL"]); err == nil && u.Scheme == "https" && u.Hostname() != "" {
		a.publicNoAuth = strings.EqualFold(strings.TrimSpace(a.env["PUBLIC_AUTH"]), "none")
		a.publicHost = u.Hostname()
	}
	return a, nil
}

func (a *Auth) saveLocked() error {
	if err := os.MkdirAll(a.dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(a.data, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(a.dir, "auth.json.tmp")
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(a.dir, "auth.json"))
}

func hashToken(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }
func randomToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}
func requestHost(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	return strings.ToLower(host)
}
func isLocalHost(h string) bool { return h == "127.0.0.1" || h == "localhost" || h == "::1" }
func (a *Auth) isPublic(r *http.Request) bool {
	return a.publicHost != "" && requestHost(r) == a.publicHost
}
func (a *Auth) owner() authUser {
	a.mu.Lock()
	defer a.mu.Unlock()
	if u, ok := a.data.Users[a.env["OWNER_OPEN_ID"]]; ok && a.env["OWNER_OPEN_ID"] != "" {
		return u
	}
	return authUser{Name: "管理员"}
}

// identify 返回请求身份；公网入口未登录时返回 nil。
func (a *Auth) identify(r *http.Request) *Identity {
	local := isLocalHost(requestHost(r))
	if local && !a.team {
		u := a.owner()
		return &Identity{Role: "owner", OpenID: a.env["OWNER_OPEN_ID"], Name: u.Name, Avatar: u.Avatar}
	}
	if !local && !a.isPublic(r) {
		return nil
	}
	if bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return a.identifyToken(strings.TrimSpace(bearer))
	}
	if local { // 团队服务的本机 Host 只认 Token：cookie 是 Secure 的，本机 http 拿不到也不该拿
		return nil
	}
	if ident := a.verifyDLSSO(r); ident != nil {
		return ident
	}
	if a.publicNoAuth && !a.team {
		return &Identity{Role: "guest", Name: "访客"}
	}
	return nil
}

func (a *Auth) identityLocked(openID string) *Identity {
	u := a.data.Users[openID]
	role := "guest"
	if a.team {
		role = "member"
	}
	if openID == a.env["OWNER_OPEN_ID"] {
		role = "owner"
	}
	return &Identity{Role: role, OpenID: openID, Name: u.Name, Avatar: u.Avatar}
}

func (a *Auth) identifyToken(token string) *Identity {
	if token == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	key := hashToken(token)
	t, ok := a.data.Tokens[key]
	if !ok {
		return nil
	}
	if _, known := a.data.Users[t.OpenID]; !known && t.OpenID != a.env["OWNER_OPEN_ID"] {
		return nil
	}
	if time.Since(t.LastUsedAt) > time.Hour { // 只粗粒度记最近使用，免得每个请求都写盘
		t.LastUsedAt = time.Now()
		a.data.Tokens[key] = t
		_ = a.saveLocked()
	}
	return a.identityLocked(t.OpenID)
}

// 访客只能看产物和写页级评价；本机 Agent 接口、日志、skill 打包与一切修改仅管理员。
var guestWritable = map[string]bool{"POST /api/feedback": true, "POST /api/upload": true}

func isAnonGuest(ident *Identity) bool {
	return ident != nil && ident.Role == "guest" && ident.OpenID == ""
}

func anonGuestAllowed(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == "GET" || r.Method == "HEAD" {
		if strings.HasPrefix(p, "/api/evaluations/") && strings.HasSuffix(p, "/detail") {
			return false
		}
		return !strings.HasPrefix(p, "/api/agent/") && !strings.HasPrefix(p, "/api/team/") && p != "/api/tokens" && p != "/api/skill-package" && !(strings.HasPrefix(p, "/api/jobs/") && strings.HasSuffix(p, "/log"))
	}
	return false
}

func guestAllowed(r *http.Request) bool {
	p := r.URL.Path
	if r.Method == "GET" || r.Method == "HEAD" {
		return !strings.HasPrefix(p, "/api/agent/") && !strings.HasPrefix(p, "/api/team/") && p != "/api/tokens" && p != "/api/skill-package" && !(strings.HasPrefix(p, "/api/jobs/") && strings.HasSuffix(p, "/log"))
	}
	if r.Method == "DELETE" && strings.HasPrefix(p, "/api/feedback/") && !strings.Contains(strings.TrimPrefix(p, "/api/feedback/"), "/") {
		return true
	}
	return guestWritable[r.Method+" "+p]
}

func cookieHeaderPath(name, value, path string, maxAge int) string {
	if path == "" {
		path = "/"
	}
	return fmt.Sprintf("%s=%s; Path=%s; HttpOnly; Secure; SameSite=Lax; Max-Age=%d", name, value, path, maxAge)
}

func cookieHeader(name, value string, maxAge int) string {
	return cookieHeaderPath(name, value, "/", maxAge)
}

func safeReturnTo(v string) string {
	if !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.Contains(v, `\`) {
		return "/"
	}
	for _, c := range v {
		if c <= 0x1f || c == 0x7f {
			return "/"
		}
	}
	return v
}

func authPage(w http.ResponseWriter, status int, title, body string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title><body style="font:15px/1.6 -apple-system,BlinkMacSystemFont,'PingFang SC',sans-serif;color:#1f2329;background:#f5f6f7;display:grid;place-items:center;min-height:100vh;margin:0"><main style="background:#fff;padding:32px 40px;border-radius:12px;text-align:center"><h1 style="font-size:18px;font-weight:600;margin:0 0 8px">%s</h1>%s</main></body></html>`, title, title, body)
}

var avatarIDPattern = regexp.MustCompile(`^[a-f0-9]{24}$`)

func (a *Auth) serveAvatar(w http.ResponseWriter, r *http.Request, id string) {
	if !avatarIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, filepath.Join(a.dir, "avatars", id))
}
