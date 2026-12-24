package workbench

import (
	"bytes"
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

func authService(t *testing.T) (*Service, *Auth) {
	t.Helper()
	root := t.TempDir()
	env := "OWNER_OPEN_ID=ou_owner\nPUBLIC_URL=https://eval.example:18443\nSSO_AUD=eval\nSSO_PUBKEY=" + testDLPub + "\n"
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
	return &Service{store: st, root: root, pptRoot: root, auth: a}, a
}

var testDLPub, testDLPriv = func() (string, ed25519.PrivateKey) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(pub)
	return base64.StdEncoding.EncodeToString(der), priv
}()

// loginAs：按内网 /x/eval 入口登录，绑定表把 sso-<openID> 接到 openID；返回给请求加身份头的函数
func loginAs(t *testing.T, a *Auth, openID, name string) func(*http.Request) {
	t.Helper()
	a.mu.Lock()
	a.data.Users[openID] = authUser{OpenID: openID, Name: name}
	file := filepath.Join(a.dir, "sso-bindings.json")
	m := map[string]string{}
	if raw, err := os.ReadFile(file); err == nil {
		json.Unmarshal(raw, &m)
	}
	m["sso-"+openID] = openID
	raw, _ := json.Marshal(m)
	os.MkdirAll(a.dir, 0o700)
	if err := os.WriteFile(file, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	a.dlBindingsAt = time.Time{}
	a.mu.Unlock()
	return func(r *http.Request) {
		r.Header.Set("X-Forwarded-Prefix", "/x/eval")
		r.Header.Set(dlIdentityHeader, signDL(t, testDLPriv, map[string]any{"sub": "sso-" + openID, "aud": "eval", "exp": time.Now().Add(time.Minute).UnixMilli()}))
	}
}

func serve(svc *Service, req *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	svc.Handler().ServeHTTP(w, req)
	return w
}

func TestAuthEntrances(t *testing.T) {
	svc, a := authService(t)
	// 本机入口（含 ProtoHub 反代）不需要登录，按管理员处理
	if w := serve(svc, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/me", nil)); w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"owner"`) {
		t.Fatalf("本机入口不是管理员：%d %s", w.Code, w.Body.String())
	}
	// 未登记的 Host 一律拒绝
	if w := serve(svc, httptest.NewRequest("GET", "http://evil.example/api/state", nil)); w.Code != 403 {
		t.Fatalf("陌生 Host 未拒绝：%d", w.Code)
	}
	// 公网入口未登录：接口 401，页面跳登录
	if w := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/state", nil)); w.Code != 401 {
		t.Fatalf("公网未登录接口未拦截：%d", w.Code)
	}
	// 页面：提示从登录入口进
	for _, p := range []string{"/runs?x=1", "/auth/login", "/auth/callback?code=c&state=s"} {
		if w := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443"+p, nil)); w.Code != 401 || !strings.Contains(w.Body.String(), "请从登录入口访问") {
			t.Fatalf("%s 公网未登录页面：%d %s", p, w.Code, w.Header().Get("Location"))
		}
	}
	_ = a
}

func TestGuestPermissions(t *testing.T) {
	svc, a := authService(t)
	guest := loginAs(t, a, "ou_guest", "同事")
	owner := loginAs(t, a, "ou_owner", "管理员甲")
	do := func(as func(*http.Request), method, path, body string) int {
		req := httptest.NewRequest(method, "https://eval.example:18443"+path, bytes.NewBufferString(body))
		as(req)
		if method != "GET" {
			req.Header.Set("X-Skill-Eval", "1")
			req.Header.Set("Origin", "https://eval.example:18443")
		}
		return serve(svc, req).Code
	}
	if c := do(guest, "GET", "/api/state", ""); c != 200 {
		t.Fatalf("访客不能看：%d", c)
	}
	for _, p := range [][2]string{{"PUT", "/api/settings"}, {"POST", "/api/runs"}, {"POST", "/api/proposals/x/approve"}, {"GET", "/api/agent/inbox"}, {"GET", "/api/jobs/x/log"}, {"GET", "/api/skill-package"}} {
		if c := do(guest, p[0], p[1], "{}"); c != 403 {
			t.Fatalf("访客可以 %s %s：%d", p[0], p[1], c)
		}
	}
	// 访客写评价：通过权限层（用例不存在返回 400 而不是 403）
	if c := do(guest, "POST", "/api/feedback", `{"caseId":"none","text":"x"}`); c != 400 {
		t.Fatalf("访客写评价未通过权限层：%d", c)
	}
	if c := do(owner, "GET", "/api/agent/inbox", ""); c == 403 || c == 401 {
		t.Fatalf("管理员被拦：%d", c)
	}
	req := httptest.NewRequest("GET", "https://eval.example:18443/api/me", nil)
	guest(req)
	if b := serve(svc, req).Body.String(); !strings.Contains(b, `"role":"guest"`) || !strings.Contains(b, `"openId":"ou_guest"`) {
		t.Fatalf("访客身份不对：%s", b)
	}
}

func TestAuthPublicNoAuth(t *testing.T) {
	root := t.TempDir()
	env := "PUBLIC_URL=https://eval.example:18443\nPUBLIC_AUTH=none\nOWNER_OPEN_ID=ou_owner\n"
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

	if err := svc.SetProfile(ProfileTeam); err == nil {
		t.Fatal("team 模式不应允许 PUBLIC_AUTH=none")
	}

	// 陌生 Host 仍拒绝
	if w := serve(svc, httptest.NewRequest("GET", "http://evil.example/api/state", nil)); w.Code != 403 {
		t.Fatalf("陌生 Host 未拒绝：%d", w.Code)
	}
	// 本机入口仍是管理员
	if w := serve(svc, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/me", nil)); w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"owner"`) {
		t.Fatalf("本机入口不是管理员：%d %s", w.Code, w.Body.String())
	}
	// 公网免登录访客身份
	me := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/me", nil))
	if me.Code != 200 || !strings.Contains(me.Body.String(), `"role":"guest"`) || !strings.Contains(me.Body.String(), `"name":"访客"`) || !strings.Contains(me.Body.String(), `"canToken":false`) {
		t.Fatalf("公网免登录身份不对：%d %s", me.Code, me.Body.String())
	}
	// 匿名访客只读当前单项目、无评价/提案数据，禁止写评价与查评价详情
	if err := st.update(func(s *State) error {
		s.Projects = []Project{
			{ID: "p1", Name: "项目一"},
			{ID: "p2", Name: "项目二"},
		}
		s.Cases = []Case{
			{ID: "c1", ProjectID: "p1", Name: "用例一"},
			{ID: "c2", ProjectID: "p2", Name: "用例二"},
		}
		s.Revisions = []Revision{
			{ID: "v1", ProjectID: "p1", Name: "v1"},
			{ID: "v2", ProjectID: "p2", Name: "v2"},
		}
		s.Judges = []Revision{{ID: "j1", Name: "裁判"}}
		s.Runs = []Run{{ID: "r1", CaseID: "c1"}, {ID: "r2", CaseID: "c2"}}
		s.Feedback = []Feedback{{ID: "f1", CaseID: "c1", Text: "内部评价"}}
		s.Evaluations = []Evaluation{{ID: "e1", RunID: "r1"}}
		s.Proposals = []Proposal{{ID: "pr1", CaseID: "c1", Intent: "提案"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	wState := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/state", nil))
	if wState.Code != 200 {
		t.Fatalf("公网访客不能读状态：%d", wState.Code)
	}
	var anonSt State
	if err := json.Unmarshal(wState.Body.Bytes(), &anonSt); err != nil {
		t.Fatal(err)
	}
	if len(anonSt.Projects) != 1 || anonSt.Projects[0].ID != "p1" || len(anonSt.Cases) != 1 || anonSt.Cases[0].ID != "c1" || len(anonSt.Runs) != 1 || anonSt.Runs[0].ID != "r1" || len(anonSt.Feedback) != 0 || len(anonSt.Evaluations) != 0 || len(anonSt.Proposals) != 0 || len(anonSt.Judges) != 0 {
		t.Fatalf("匿名访客状态裁剪异常：%+v", anonSt)
	}

	wStateCase2 := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/state?case=c2", nil))
	var anonSt2 State
	if err := json.Unmarshal(wStateCase2.Body.Bytes(), &anonSt2); err != nil {
		t.Fatal(err)
	}
	if len(anonSt2.Projects) != 1 || anonSt2.Projects[0].ID != "p2" || len(anonSt2.Cases) != 1 || anonSt2.Cases[0].ID != "c2" || len(anonSt2.Runs) != 1 || anonSt2.Runs[0].ID != "r2" {
		t.Fatalf("按 case 定位项目裁剪异常：%+v", anonSt2)
	}

	wStateProj2 := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/state?project=p2", nil))
	var anonStP2 State
	if err := json.Unmarshal(wStateProj2.Body.Bytes(), &anonStP2); err != nil {
		t.Fatal(err)
	}
	if len(anonStP2.Projects) != 1 || anonStP2.Projects[0].ID != "p2" || len(anonStP2.Cases) != 1 || anonStP2.Cases[0].ID != "c2" || len(anonStP2.Runs) != 1 || anonStP2.Runs[0].ID != "r2" || len(anonStP2.Feedback) != 0 || len(anonStP2.Evaluations) != 0 || len(anonStP2.Proposals) != 0 || len(anonStP2.Judges) != 0 {
		t.Fatalf("按 project 定位项目裁剪异常：%+v", anonStP2)
	}

	wStateProjInvalid := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/state?project=nope", nil))
	var anonStInvalid State
	if err := json.Unmarshal(wStateProjInvalid.Body.Bytes(), &anonStInvalid); err != nil {
		t.Fatal(err)
	}
	if len(anonStInvalid.Projects) != 1 || anonStInvalid.Projects[0].ID != "p1" {
		t.Fatalf("无效 project 参数回退异常：%+v", anonStInvalid)
	}

	wStateProjFallbackCase := serve(svc, httptest.NewRequest("GET", "https://eval.example:18443/api/state?project=nope&case=c2", nil))
	var anonStFallback State
	if err := json.Unmarshal(wStateProjFallbackCase.Body.Bytes(), &anonStFallback); err != nil {
		t.Fatal(err)
	}
	if len(anonStFallback.Projects) != 1 || anonStFallback.Projects[0].ID != "p2" {
		t.Fatalf("无效 project 带有效 case 回退异常：%+v", anonStFallback)
	}

	// 管理员接口与匿名写评价/查详情全部拦截
	do := func(method, path, body string) int {
		req := httptest.NewRequest(method, "https://eval.example:18443"+path, bytes.NewBufferString(body))
		if method != "GET" {
			req.Header.Set("X-Skill-Eval", "1")
			req.Header.Set("Origin", "https://eval.example:18443")
		}
		return serve(svc, req).Code
	}
	for _, p := range [][2]string{{"PUT", "/api/settings"}, {"POST", "/api/runs"}, {"POST", "/api/proposals/x/approve"}, {"GET", "/api/agent/inbox"}, {"GET", "/api/jobs/x/log"}, {"GET", "/api/skill-package"}, {"GET", "/api/tokens"}, {"GET", "/api/evaluations/e1/detail"}, {"POST", "/api/feedback"}, {"POST", "/api/upload"}} {
		if c := do(p[0], p[1], "{}"); c != 403 {
			t.Fatalf("匿名访客可以 %s %s：%d", p[0], p[1], c)
		}
	}
}

