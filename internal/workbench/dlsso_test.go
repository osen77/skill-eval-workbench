package workbench

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func signDL(t *testing.T, priv ed25519.PrivateKey, claims map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(claims)
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	return b64 + "." + base64.RawURLEncoding.EncodeToString(ed25519.Sign(priv, []byte("sso-id:"+b64)))
}

func TestAuthDLIdentity(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	root := t.TempDir()
	env := "PUBLIC_URL=https://eval.example:18443\nPUBLIC_AUTH=none\nPUBLIC_LOGIN=none\nOWNER_OPEN_ID=ou_owner\n" +
		"SSO_PUBKEY=" + base64.StdEncoding.EncodeToString(der) + "\nSSO_AUD=eval\nSSO_ORIGIN=https://intra.example\n"
	if err := os.WriteFile(filepath.Join(root, "auth.env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "auth"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "auth", "auth.json"), []byte(`{"users":{"ou_owner":{"openId":"ou_owner","name":"管理员甲"},"ou_a":{"openId":"ou_a","name":"甲"}}}`), 0o600)
	os.WriteFile(filepath.Join(root, "auth", "sso-bindings.json"), []byte(`{"sso-o":"ou_owner","sso-a":"ou_a"}`), 0o600)
	st, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	a, err := openAuth(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st, root: root, pptRoot: root, auth: a}

	now := time.Now()
	tok := func(sub string, extra map[string]any) string {
		c := map[string]any{"sub": sub, "username": "u-" + sub, "aud": "eval", "exp": now.Add(time.Minute).UnixMilli()}
		for k, v := range extra {
			c[k] = v
		}
		return signDL(t, priv, c)
	}
	req := func(method, path, prefix string, idents ...string) *http.Request {
		r := httptest.NewRequest(method, "https://eval.example:18443"+path, nil)
		if prefix != "" {
			r.Header.Set("X-Forwarded-Prefix", prefix)
		}
		for _, v := range idents {
			r.Header.Add(dlIdentityHeader, v)
		}
		return r
	}
	me := func(r *http.Request) string {
		w := serve(svc, r)
		if w.Code != 200 {
			t.Fatalf("/api/me %d", w.Code)
		}
		return w.Body.String()
	}
	has := func(body string, subs ...string) bool {
		for _, s := range subs {
			if !strings.Contains(body, s) {
				return false
			}
		}
		return true
	}

	// 绑定到 owner：管理员，能进管理员接口；站内没有登录 / 退出按钮
	if b := me(req("GET", "/api/me", "/x/eval", tok("sso-o", nil))); !has(b, `"role":"owner"`, `"name":"管理员甲"`) || strings.Contains(b, "canLog") {
		t.Fatalf("owner：%s", b)
	}
	if w := serve(svc, req("GET", "/api/tokens", "/x/eval", tok("sso-o", nil))); w.Code != 200 {
		t.Fatalf("owner 管理员接口 %d", w.Code)
	}
	// 绑定到老账号：原名字；没绑：sso:<id> 的实名访客，名字用 SSO 姓名
	if b := me(req("GET", "/api/me", "/x/eval", tok("sso-a", nil))); !has(b, `"role":"guest"`, `"name":"甲"`, `"openId":"ou_a"`) {
		t.Fatalf("绑定访客：%s", b)
	}
	if b := me(req("GET", "/api/me", "/x/eval", tok("sso-z", map[string]any{"name": "张三"}))); !has(b, `"role":"guest"`, `"name":"张三"`, `"openId":"sso:sso-z"`, `"canToken":true`) {
		t.Fatalf("未绑访客：%s", b)
	}
	if w := serve(svc, req("GET", "/api/tokens", "/x/eval", tok("sso-z", nil))); w.Code != 403 {
		t.Fatalf("访客不该进管理员接口 %d", w.Code)
	}
	// 时钟偏差：本机慢 86 秒照常认
	if b := me(req("GET", "/api/me", "/x/eval", tok("sso-o", map[string]any{"exp": now.Add(146 * time.Second).UnixMilli()}))); !has(b, `"role":"owner"`) {
		t.Fatalf("时钟偏差：%s", b)
	}

	// 一律不认：别的项目、别的私钥、过期、超长有效期、篡改、两个头、非 /x 前缀、公网直连
	bad := map[string]*http.Request{
		"aud":   req("GET", "/api/me", "/x/eval", tok("sso-o", map[string]any{"aud": "task"})),
		"key":   req("GET", "/api/me", "/x/eval", signDL(t, other, map[string]any{"sub": "sso-o", "aud": "eval", "exp": now.Add(time.Minute).UnixMilli()})),
		"exp":   req("GET", "/api/me", "/x/eval", tok("sso-o", map[string]any{"exp": now.Add(-6 * time.Minute).UnixMilli()})),
		"long":  req("GET", "/api/me", "/x/eval", tok("sso-o", map[string]any{"exp": now.Add(10 * time.Minute).UnixMilli()})),
		"forge": req("GET", "/api/me", "/x/eval", base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"sso-o","aud":"eval","exp":9e15}`))+"."+strings.Split(tok("sso-z", nil), ".")[1]),
		"two":   req("GET", "/api/me", "/x/eval", tok("sso-o", nil), tok("sso-o", nil)),
		"/eval": req("GET", "/api/me", "/eval", tok("sso-o", nil)),
		"root":  req("GET", "/api/me", "", tok("sso-o", nil)),
	}
	for k, r := range bad {
		if b := me(r); !has(b, `"role":"guest"`, `"name":"访客"`, `"openId":""`) {
			t.Fatalf("%s 不该认：%s", k, b)
		}
	}

	// 写请求：内网域名的 Origin 只在 /x 入口放行（非 /x 入口身份头不认，匿名访客写评价本来就 403）
	write := func(prefix, origin string) int {
		r := httptest.NewRequest("POST", "https://eval.example:18443/api/feedback", strings.NewReader(`{"caseId":"none","text":"x"}`))
		if prefix != "" {
			r.Header.Set("X-Forwarded-Prefix", prefix)
		}
		r.Header.Set(dlIdentityHeader, tok("sso-z", nil))
		r.Header.Set("X-Skill-Eval", "1")
		r.Header.Set("Origin", origin)
		return serve(svc, r).Code
	}
	if c := write("/x/eval", "https://intra.example"); c != 400 { // 过了同源和权限，卡在用例不存在
		t.Fatalf("内网同源写 %d", c)
	}
	if c := write("/x/eval", "https://evil.example"); c != 403 {
		t.Fatalf("外站写 %d", c)
	}
	if c := write("", "https://intra.example"); c != 403 {
		t.Fatalf("非 /x 入口不该认内网 Origin %d", c)
	}

	// 评价：作者取身份头里的人（不信请求体）；删除只许本人和管理员
	if err := st.update(func(s *State) error {
		s.Projects = []Project{{ID: "p1", Name: "项目一"}}
		s.Cases = []Case{{ID: "c1", ProjectID: "p1", Name: "用例一"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	send := func(method, path, body string, idents ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://eval.example:18443"+path, strings.NewReader(body))
		r.Header.Set("X-Forwarded-Prefix", "/x/eval")
		r.Header.Set("X-Skill-Eval", "1")
		r.Header.Set("Origin", "https://intra.example")
		for _, v := range idents {
			r.Header.Add(dlIdentityHeader, v)
		}
		return serve(svc, r)
	}
	zhang := tok("sso-z", map[string]any{"name": "张三"})
	addFb := func(text string) Feedback {
		w := send("POST", "/api/feedback", `{"caseId":"c1","author":"spoof","text":"`+text+`"}`, zhang)
		if w.Code != 201 {
			t.Fatalf("访客写评价 %d %s", w.Code, w.Body.String())
		}
		var fb Feedback
		json.Unmarshal(w.Body.Bytes(), &fb)
		if fb.Author != "张三" || fb.AuthorID != "sso:sso-z" {
			t.Fatalf("评价作者应取身份头：%+v", fb)
		}
		return fb
	}
	fb := addFb("内网同事评价")
	if w := send("DELETE", "/api/feedback/"+fb.ID, ""); w.Code != 403 {
		t.Fatalf("匿名访客不该能删 %d", w.Code)
	}
	if w := send("DELETE", "/api/feedback/"+fb.ID, "", tok("sso-a", nil)); w.Code != 403 {
		t.Fatalf("他人不该能删 %d", w.Code)
	}
	if w := send("DELETE", "/api/feedback/"+fb.ID, "", zhang); w.Code != 200 {
		t.Fatalf("本人删除 %d %s", w.Code, w.Body.String())
	}
	fb = addFb("第二条")
	if w := send("DELETE", "/api/feedback/"+fb.ID, "", tok("sso-o", nil)); w.Code != 200 {
		t.Fatalf("管理员删除 %d %s", w.Code, w.Body.String())
	}
	if n := len(st.snapshot().Feedback); n != 0 {
		t.Fatalf("评价没删干净：%d", n)
	}
}

func TestAuthDLIdentityExtraPrefixTeam(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	root := t.TempDir()
	env := "PUBLIC_URL=https://eval.example\nOWNER_OPEN_ID=ou_owner\n" +
		"SSO_PUBKEY=" + base64.StdEncoding.EncodeToString(der) + "\nSSO_AUD=skill-eval\n" +
		"SSO_ORIGIN=https://eval.example\nSSO_PREFIXES=/skill-eval\n"
	if err := os.WriteFile(filepath.Join(root, "auth.env"), []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	a, err := openAuth(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st, root: root, pptRoot: root, auth: a}
	if err := svc.SetProfile(ProfileTeam); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tok := func(sub, name string) string {
		return signDL(t, priv, map[string]any{"sub": sub, "name": name, "aud": "skill-eval", "exp": now.Add(time.Minute).UnixMilli()})
	}
	req := func(method, path, prefix, body, origin, ident string) *http.Request {
		r := httptest.NewRequest(method, "https://eval.example"+path, strings.NewReader(body))
		if prefix != "" {
			r.Header.Set("X-Forwarded-Prefix", prefix)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if ident != "" {
			r.Header.Set(dlIdentityHeader, ident)
		}
		r.Header.Set("X-Skill-Eval", "1")
		return r
	}
	li := tok("sso-li", "李四")
	// 未绑定老账号的 SSO 同事在 team 模式获得 member 角色
	w := serve(svc, req("GET", "/api/me", "/skill-eval", "", "", li))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"member"`) || !strings.Contains(w.Body.String(), `"openId":"sso:sso-li"`) || !strings.Contains(w.Body.String(), `"name":"李四"`) {
		t.Fatalf("team SSO member 不对：%d %s", w.Code, w.Body.String())
	}
	// 创建 CLI Token 并用 Bearer 调 /api/me 验证保留姓名与 member 角色
	w = serve(svc, req("POST", "/api/tokens", "/skill-eval", `{"label":"cli"}`, "https://eval.example", li))
	var created struct{ Token string }
	json.Unmarshal(w.Body.Bytes(), &created)
	if w.Code != 201 || !strings.HasPrefix(created.Token, "se_") {
		t.Fatalf("SSO 用户创建 Token 失败：%d %s", w.Code, w.Body.String())
	}
	br := httptest.NewRequest("GET", "https://eval.example/api/me", nil)
	br.Header.Set("Authorization", "Bearer "+created.Token)
	if w := serve(svc, br); w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"member"`) || !strings.Contains(w.Body.String(), `"name":"李四"`) {
		t.Fatalf("Bearer Token 校验失败：%d %s", w.Code, w.Body.String())
	}
	// 未列出的前缀和空前缀一律不认
	for _, p := range []string{"/eval", "/skill-eval-other", ""} {
		if w := serve(svc, req("GET", "/api/me", p, "", "", li)); w.Code != 401 {
			t.Fatalf("前缀 %q 不该认：%d", p, w.Code)
		}
		if w := serve(svc, req("POST", "/api/tokens", p, `{"label":"bad"}`, "https://eval.example", li)); w.Code != 401 {
			t.Fatalf("前缀 %q 写请求不该放行：%d", p, w.Code)
		}
	}
}
