package workbench

// 统一登录（SSO）入口：前置 broker 验完登录后，用 Ed25519 私钥给每个请求现签一个 X-SSO-Identity 头（60 秒有效）：
//   base64url(JSON{sub,username,name,email,aud,exp(毫秒)}) + "." + base64url(Ed25519 签名("sso-id:" + 第一段))
// auth.env：SSO_PUBKEY（broker 公钥，一行 base64 SPKI）、SSO_AUD=eval。
// 身份映射：auth/sso-bindings.json（SSO user_id → openId，接续已有账号）里有的用原账号，
// 没有的记成 sso:<user_id> 的访客；openId 等于 OWNER_OPEN_ID 的是管理员。

import (
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	dlIdentityHeader = "X-SSO-Identity"
	dlIdentityTTL    = 60 * time.Second
	dlIdentitySkew   = 5 * time.Minute // 两边时钟允许差 5 分钟
)

var dlTokenChars = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type dlClaims struct {
	Sub      string  `json:"sub"`
	Username string  `json:"username"`
	Name     string  `json:"name"`
	Email    string  `json:"email"`
	Aud      string  `json:"aud"`
	Exp      float64 `json:"exp"`
}

func parseDLPublicKey(v string) ed25519.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(v))
	if err != nil || len(raw) == 0 {
		return nil
	}
	k, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return nil
	}
	pub, _ := k.(ed25519.PublicKey)
	return pub
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// verifyDLIdentity 返回校验通过的身份；aud 必填，别的项目签出来的头不认。
func verifyDLIdentity(pub ed25519.PublicKey, token, aud string, now time.Time) *dlClaims {
	if pub == nil || aud == "" || token == "" || len(token) > 4096 {
		return nil
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || !dlTokenChars.MatchString(parts[0]+parts[1]) {
		return nil
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !ed25519.Verify(pub, []byte("sso-id:"+parts[0]), sig) {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return nil
	}
	var c dlClaims
	if json.Unmarshal(raw, &c) != nil || c.Aud != aud {
		return nil
	}
	ms := float64(now.UnixMilli())
	if c.Exp <= ms-float64(dlIdentitySkew.Milliseconds()) || c.Exp > ms+float64((dlIdentityTTL+dlIdentitySkew).Milliseconds()) {
		return nil
	}
	c.Sub, c.Username, c.Email = clip(c.Sub, 128), clip(c.Username, 64), clip(c.Email, 128)
	if c.Sub == "" {
		return nil
	}
	c.Name = clip(c.Name, 40)
	if c.Name == "" {
		c.Name = c.Username
	}
	if c.Name == "" {
		c.Name, _, _ = strings.Cut(c.Email, "@")
	}
	if c.Name == "" {
		c.Name = c.Sub
	}
	return &c
}

// 绑定表每次按修改时间重读，加人不用重启
func (a *Auth) dlBinding(sub string) string {
	file := filepath.Join(a.dir, "sso-bindings.json")
	st, err := os.Stat(file)
	a.mu.Lock()
	defer a.mu.Unlock()
	if err != nil {
		a.dlBindings, a.dlBindingsAt = nil, time.Time{}
		return ""
	}
	if !st.ModTime().Equal(a.dlBindingsAt) {
		m := map[string]string{}
		if raw, err := os.ReadFile(file); err == nil && json.Unmarshal(raw, &m) == nil {
			a.dlBindings, a.dlBindingsAt = m, st.ModTime()
		}
	}
	return a.dlBindings[sub]
}

// dlPrefixAllowed：默认只认 /x/ 前缀；auth.env 的 SSO_PREFIXES（逗号分隔，如 /skill-eval）可额外放行指定前缀。
func (a *Auth) dlPrefixAllowed(r *http.Request) bool {
	p := forwardedPrefix(r)
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "/x/") {
		return true
	}
	for _, item := range strings.Split(a.env["SSO_PREFIXES"], ",") {
		item = strings.TrimRight(strings.TrimSpace(item), "/")
		if item != "" && p == item {
			return true
		}
	}
	return false
}

// verifyDLSSO 只在 /x/ 或 SSO_PREFIXES 允许的前缀入口认身份头；公网直连和其他前缀一律不看。
func (a *Auth) verifyDLSSO(r *http.Request) *Identity {
	if !a.dlPrefixAllowed(r) {
		return nil
	}
	vals := r.Header.Values(dlIdentityHeader)
	if len(vals) != 1 {
		return nil
	}
	c := verifyDLIdentity(parseDLPublicKey(a.env["SSO_PUBKEY"]), vals[0], strings.TrimSpace(a.env["SSO_AUD"]), time.Now())
	if c == nil {
		return nil
	}
	if openID := a.dlBinding(c.Sub); openID != "" {
		a.mu.Lock()
		ident := a.identityLocked(openID)
		a.mu.Unlock()
		if ident.Name == "" {
			ident.Name = c.Name
		}
		return ident
	}
	role := "guest"
	if a.team {
		role = "member"
	}
	return &Identity{Role: role, OpenID: "sso:" + c.Sub, Name: c.Name}
}

// dlOrigin：SSO 入口的页面在 broker 域名下，写请求的 Origin 是它（auth.env 的 SSO_ORIGIN）。
// 跨站写应由 broker 按 Sec-Fetch-Site 拦掉，这里另有 X-Skill-Eval 自定义头兜底。
func (a *Auth) dlOrigin(r *http.Request, u *url.URL) bool {
	want := strings.TrimRight(strings.TrimSpace(a.env["SSO_ORIGIN"]), "/")
	return want != "" && a.dlPrefixAllowed(r) && u.Scheme+"://"+u.Host == want
}
