package workbench

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// teamService：团队服务，两个项目，A 对张三可见，B 对成员都不可见，李四什么都看不到。
func teamService(t *testing.T) (*Service, map[string]string) {
	t.Helper()
	svc, a := authService(t)
	if err := svc.SetProfile(ProfileTeam); err != nil {
		t.Fatal(err)
	}
	visible := map[string]bool{"ou_zhang": true}
	svc.memberVisible = func(openID string, p Project) bool { return p.ID == "project-a" && visible[openID] }
	a.data.Users["ou_zhang"] = authUser{OpenID: "ou_zhang", Name: "张三"}
	a.data.Users["ou_li"] = authUser{OpenID: "ou_li", Name: "李四"}
	ids := map[string]string{}
	err := svc.store.update(func(st *State) error {
		st.Projects = []Project{{ID: "project-a", Name: "A", OutputKind: "pptx", GroupIDs: []string{"oc_alphaxxxxxx"}}, {ID: "project-b", Name: "B", OutputKind: "pptx"}}
		st.Cases = []Case{{ID: "case-a", ProjectID: "project-a", Name: "a", Prompt: "p"}, {ID: "case-b", ProjectID: "project-b", Name: "b", Prompt: "p"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, who := range []string{"ou_zhang", "ou_li", "ou_owner"} {
		token := "se_" + randomToken()
		a.data.Tokens[hashToken(token)] = apiToken{ID: id("token"), OpenID: who}
		ids[who] = token
	}
	return svc, ids
}

func teamReq(method, path, token string, body io.Reader, contentType string) *http.Request {
	req := httptest.NewRequest(method, "https://eval.example:18443"+path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("X-Skill-Eval", "1")
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	return req
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(content))
	}
	zw.Close()
	return buf.Bytes()
}

func multipartBody(t *testing.T, zipData []byte, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", "upload.zip")
	fw.Write(zipData)
	mw.Close()
	return &buf, mw.FormDataContentType()
}

func TestTeamIdentityAndVisibility(t *testing.T) {
	svc, tokens := teamService(t)
	// 团队服务里本机 Host 不再免登录
	if w := serve(svc, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state", nil)); w.Code != 401 {
		t.Fatalf("团队服务本机入口未要求登录：%d", w.Code)
	}
	req := httptest.NewRequest("GET", "http://127.0.0.1:4783/api/me", nil)
	req.Header.Set("Authorization", "Bearer "+tokens["ou_zhang"])
	if w := serve(svc, req); w.Code != 200 || !strings.Contains(w.Body.String(), `"role":"member"`) || !strings.Contains(w.Body.String(), `"profile":"team"`) {
		t.Fatalf("Token 身份不对：%d %s", w.Code, w.Body.String())
	}
	if w := serve(svc, teamReq("GET", "/api/state", "se_bogus", nil, "")); w.Code != 401 {
		t.Fatalf("无效 Token 未拒绝：%d", w.Code)
	}
	var st State
	w := serve(svc, teamReq("GET", "/api/state", tokens["ou_zhang"], nil, ""))
	json.Unmarshal(w.Body.Bytes(), &st)
	if len(st.Projects) != 1 || st.Projects[0].ID != "project-a" || len(st.Cases) != 1 {
		t.Fatalf("群成员应只看到项目 A：%+v", st.Projects)
	}
	w = serve(svc, teamReq("GET", "/api/state", tokens["ou_li"], nil, ""))
	json.Unmarshal(w.Body.Bytes(), &st)
	if len(st.Projects) != 0 || len(st.Cases) != 0 {
		t.Fatalf("不在群里的人不应看到项目：%+v", st.Projects)
	}
	w = serve(svc, teamReq("GET", "/api/state", tokens["ou_owner"], nil, ""))
	json.Unmarshal(w.Body.Bytes(), &st)
	if len(st.Projects) != 2 {
		t.Fatalf("管理员应看到全部项目")
	}
	// 写入也按项目核对
	if w := serve(svc, teamReq("POST", "/api/cases", tokens["ou_zhang"], strings.NewReader(`{"name":"x","prompt":"y","projectId":"project-b"}`), "application/json")); w.Code != 400 {
		t.Fatalf("不可见项目建用例未拒绝：%d", w.Code)
	}
	if w := serve(svc, teamReq("POST", "/api/cases", tokens["ou_zhang"], strings.NewReader(`{"name":"x","prompt":"y","projectId":"project-a"}`), "application/json")); w.Code != 200 || !strings.Contains(w.Body.String(), `"createdBy":"张三"`) {
		t.Fatalf("可见项目建用例失败：%d %s", w.Code, w.Body.String())
	}
	if w := serve(svc, teamReq("POST", "/api/feedback", tokens["ou_zhang"], strings.NewReader(`{"caseId":"case-b","text":"x"}`), "application/json")); w.Code != 400 {
		t.Fatalf("不可见用例写评价未拒绝：%d", w.Code)
	}
	// 服务器不调用模型，管理员也一样
	for _, path := range []string{"/api/runs", "/api/evaluations", "/api/proposals/analyze"} {
		if w := serve(svc, teamReq("POST", path, tokens["ou_owner"], strings.NewReader(`{}`), "application/json")); w.Code != 409 {
			t.Fatalf("%s 在团队服务未关闭：%d", path, w.Code)
		}
	}
	// member 不能动设置、项目
	if w := serve(svc, teamReq("PUT", "/api/settings?project=project-a", tokens["ou_zhang"], strings.NewReader(`{}`), "application/json")); w.Code != 403 {
		t.Fatalf("member 改设置未拒绝：%d", w.Code)
	}
}

func TestTeamTokens(t *testing.T) {
	svc, a := authService(t)
	if err := svc.SetProfile(ProfileTeam); err != nil {
		t.Fatal(err)
	}
	cookie := loginAs(t, a, "ou_zhang", "张三")
	req := teamReq("POST", "/api/tokens", "", strings.NewReader(`{"label":"我的 Mac"}`), "application/json")
	cookie(req)
	w := serve(svc, req)
	var created struct{ Token, ID string }
	json.Unmarshal(w.Body.Bytes(), &created)
	if w.Code != 201 || !strings.HasPrefix(created.Token, "se_") {
		t.Fatalf("创建 Token 失败：%d %s", w.Code, w.Body.String())
	}
	if w := serve(svc, teamReq("GET", "/api/me", created.Token, nil, "")); !strings.Contains(w.Body.String(), "张三") {
		t.Fatalf("新 Token 不可用：%s", w.Body.String())
	}
	raw, _ := os.ReadFile(filepath.Join(svc.store.root, "auth", "auth.json"))
	if strings.Contains(string(raw), created.Token) {
		t.Fatal("Token 明文落盘")
	}
	if w := serve(svc, teamReq("DELETE", "/api/tokens/"+created.ID, created.Token, nil, "")); w.Code != 200 {
		t.Fatalf("删除 Token 失败：%d", w.Code)
	}
	if w := serve(svc, teamReq("GET", "/api/me", created.Token, nil, "")); w.Code != 401 {
		t.Fatalf("删除后 Token 仍可用：%d", w.Code)
	}
	// 个人服务的访客碰不到团队接口
	personal, pa := authService(t)
	guest := loginAs(t, pa, "ou_guest", "访客")
	req = teamReq("GET", "/api/tokens", "", nil, "")
	guest(req)
	if w := serve(personal, req); w.Code != 403 {
		t.Fatalf("个人服务访客能访问 Token 接口：%d", w.Code)
	}
}

func TestTeamUploadsAndExternalJudge(t *testing.T) {
	svc, tokens := teamService(t)
	skill := zipOf(t, map[string]string{"my-skill/SKILL.md": "---\nname: my-skill\n---\n正文", "my-skill/references/a.md": "ref"})
	body, ct := multipartBody(t, skill, map[string]string{"name": "v1", "projectId": "project-a"})
	w := serve(svc, teamReq("POST", "/api/team/revisions", tokens["ou_zhang"], body, ct))
	var up struct {
		Revision Revision
		Existing bool
	}
	json.Unmarshal(w.Body.Bytes(), &up)
	if w.Code != 201 || up.Revision.SkillName != "my-skill" || up.Revision.CreatedBy != "张三" {
		t.Fatalf("上传版本失败：%d %s", w.Code, w.Body.String())
	}
	body, ct = multipartBody(t, skill, map[string]string{"name": "v1 again", "projectId": "project-a"})
	w = serve(svc, teamReq("POST", "/api/team/revisions", tokens["ou_zhang"], body, ct))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"existing":true`) {
		t.Fatalf("同 hash 重传应复用：%d %s", w.Code, w.Body.String())
	}
	body, ct = multipartBody(t, skill, map[string]string{"name": "v1", "projectId": "project-b"})
	if w := serve(svc, teamReq("POST", "/api/team/revisions", tokens["ou_zhang"], body, ct)); w.Code != 400 {
		t.Fatalf("往不可见项目上传未拒绝：%d", w.Code)
	}
	evil := zipOf(t, map[string]string{"../escape/SKILL.md": "---\nname: x\n---"})
	body, ct = multipartBody(t, evil, map[string]string{"name": "evil", "projectId": "project-a"})
	if w := serve(svc, teamReq("POST", "/api/team/revisions", tokens["ou_zhang"], body, ct)); w.Code != 400 || !strings.Contains(w.Body.String(), "不安全") {
		t.Fatalf("路径穿越未拒绝：%d %s", w.Code, w.Body.String())
	}

	run := zipOf(t, map[string]string{"out/deck.pdf": "%PDF-1.4", "out/screens/p01.png": "png", "out/run-log.md": "log"})
	meta, _ := json.Marshal(map[string]any{"revisionId": up.Revision.ID, "caseId": "case-a", "label": "张三 · 第一次", "model": "claude-sonnet-5-5"})
	body, ct = multipartBody(t, run, map[string]string{"meta": string(meta)})
	w = serve(svc, teamReq("POST", "/api/team/runs", tokens["ou_zhang"], body, ct))
	var r Run
	json.Unmarshal(w.Body.Bytes(), &r)
	if w.Code != 201 || r.CreatedBy != "张三" || len(r.Artifacts) == 0 || !strings.Contains(r.Environment, "张三") {
		t.Fatalf("上传运行失败：%d %s", w.Code, w.Body.String())
	}
	if entries, _ := os.ReadDir(filepath.Join(svc.store.root, "staging")); len(entries) != 0 {
		t.Fatalf("临时目录没清理：%v", entries)
	}
	// 李四看不到项目 A 的产物
	if w := serve(svc, teamReq("GET", "/api/artifact/"+r.Artifacts[0].ID, tokens["ou_li"], nil, "")); w.Code != 404 {
		t.Fatalf("不可见产物未拦截：%d", w.Code)
	}

	// 外部裁判：项目没选裁判时拒绝
	if w := serve(svc, teamReq("POST", "/api/team/evaluations", tokens["ou_zhang"], strings.NewReader(`{"runId":"`+r.ID+`","agent":"codex"}`), "application/json")); w.Code != 400 {
		t.Fatalf("没选裁判未拒绝：%d", w.Code)
	}
	judgeDir := t.TempDir()
	os.WriteFile(filepath.Join(judgeDir, "SKILL.md"), []byte("---\nname: my-judge\n---\n评分"), 0o600)
	j, err := svc.store.capture(judgeDir, "judge", "")
	if err != nil {
		t.Fatal(err)
	}
	j.Source = ""
	svc.store.update(func(st *State) error {
		st.Judges = append(st.Judges, j)
		st.Projects[0].JudgeID = j.ID
		return nil
	})
	w = serve(svc, teamReq("POST", "/api/team/evaluations", tokens["ou_zhang"], strings.NewReader(`{"runId":"`+r.ID+`","agent":"codex","model":"gpt-6"}`), "application/json"))
	var e Evaluation
	json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != 201 || e.Status != "awaiting" || e.Agent != "codex" {
		t.Fatalf("发起外部裁判失败：%d %s", w.Code, w.Body.String())
	}
	w = serve(svc, teamReq("GET", "/api/team/evaluations/"+e.ID+"/pack", tokens["ou_zhang"], nil, ""))
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("材料包不是 zip：%d %v", w.Code, err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	if !names[judgePackGuide] || !names["input.json"] || !names[".claude/skills/my-judge/SKILL.md"] {
		t.Fatalf("材料包内容不全：%v", names)
	}
	if w := serve(svc, teamReq("GET", "/api/team/evaluations/"+e.ID+"/pack", tokens["ou_li"], nil, "")); w.Code != 404 {
		t.Fatalf("不可见评价的材料包未拦截：%d", w.Code)
	}
	// 别人不能替发起人交卷（管理员把李四加进群也一样）
	svc.memberVisible = func(string, Project) bool { return true }
	if w := serve(svc, teamReq("POST", "/api/team/evaluations/"+e.ID+"/submit", tokens["ou_li"], strings.NewReader(`{"judgement":"x"}`), "application/json")); w.Code != 403 {
		t.Fatalf("非发起人交卷未拒绝：%d", w.Code)
	}
	w = serve(svc, teamReq("POST", "/api/team/evaluations/"+e.ID+"/submit", tokens["ou_zhang"], strings.NewReader(`{"judgement":"整体可用，第 1 页标题偏小"}`), "application/json"))
	json.Unmarshal(w.Body.Bytes(), &e)
	if w.Code != 200 || e.Status != "completed" || !strings.Contains(e.Reason, "标题偏小") {
		t.Fatalf("交卷失败：%d %s", w.Code, w.Body.String())
	}
	if w := serve(svc, teamReq("POST", "/api/team/evaluations/"+e.ID+"/submit", tokens["ou_zhang"], strings.NewReader(`{"judgement":"again"}`), "application/json")); w.Code != 400 {
		t.Fatalf("重复交卷未拒绝：%d", w.Code)
	}
}

func TestTeamProjectOwnershipAndSharing(t *testing.T) {
	svc, tokens := teamService(t)
	svc.memberVisible = nil
	svc.root = t.TempDir()
	if err := os.MkdirAll(filepath.Join(svc.root, "skill", "skill-eval"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(svc.root, "scripts"), 0o700); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(svc.root, "skill", "skill-eval", "TEAM.md"), []byte("平台目录：`x`\n"), 0o600)
	for _, f := range teamCLI {
		os.WriteFile(filepath.Join(svc.root, "scripts", f), []byte("# "+f+"\n"), 0o600)
	}

	// 同事张三创建项目 P1
	w := serve(svc, teamReq("POST", "/api/projects", tokens["ou_zhang"], strings.NewReader(`{"name":"张三项目","outputKind":"pptx"}`), "application/json"))
	if w.Code != 200 {
		t.Fatalf("member 创建项目失败：%d %s", w.Code, w.Body.String())
	}
	var p1 Project
	json.Unmarshal(w.Body.Bytes(), &p1)
	if p1.CreatorID != "ou_zhang" || p1.CreatedBy != "张三" || p1.Shared {
		t.Fatalf("新项目归属不对：%+v", p1)
	}
	// 张三可见 P1，李四不可见 P1，管理员可见全部（原有 A/B + P1 = 3）
	var st State
	json.Unmarshal(serve(svc, teamReq("GET", "/api/state", tokens["ou_zhang"], nil, "")).Body.Bytes(), &st)
	if len(st.Projects) != 1 || st.Projects[0].ID != p1.ID {
		t.Fatalf("张三应只看到自己创建的项目：%+v", st.Projects)
	}
	json.Unmarshal(serve(svc, teamReq("GET", "/api/state", tokens["ou_li"], nil, "")).Body.Bytes(), &st)
	if len(st.Projects) != 0 {
		t.Fatalf("李四不应看到未分享的他人项目：%+v", st.Projects)
	}
	json.Unmarshal(serve(svc, teamReq("GET", "/api/state", tokens["ou_owner"], nil, "")).Body.Bytes(), &st)
	if len(st.Projects) != 3 {
		t.Fatalf("管理员应看到全部 3 个项目，实际 %d", len(st.Projects))
	}
	// 李四不能替张三分享
	if w := serve(svc, teamReq("PUT", "/api/projects/"+p1.ID+"/share", tokens["ou_li"], strings.NewReader(`{"shared":true}`), "application/json")); w.Code != 403 {
		t.Fatalf("他人分享未拦截：%d", w.Code)
	}
	// 张三开启分享后李四可见
	if w := serve(svc, teamReq("PUT", "/api/projects/"+p1.ID+"/share", tokens["ou_zhang"], strings.NewReader(`{"shared":true}`), "application/json")); w.Code != 200 || !strings.Contains(w.Body.String(), `"shared":true`) {
		t.Fatalf("创建者分享失败：%d %s", w.Code, w.Body.String())
	}
	json.Unmarshal(serve(svc, teamReq("GET", "/api/state", tokens["ou_li"], nil, "")).Body.Bytes(), &st)
	if len(st.Projects) != 1 || st.Projects[0].ID != p1.ID {
		t.Fatalf("分享后李四应看到 P1：%+v", st.Projects)
	}
	// 管理员可取消分享
	if w := serve(svc, teamReq("PUT", "/api/projects/"+p1.ID+"/share", tokens["ou_owner"], strings.NewReader(`{"shared":false}`), "application/json")); w.Code != 200 {
		t.Fatalf("管理员取消分享失败：%d %s", w.Code, w.Body.String())
	}
	json.Unmarshal(serve(svc, teamReq("GET", "/api/state", tokens["ou_li"], nil, "")).Body.Bytes(), &st)
	if len(st.Projects) != 0 {
		t.Fatalf("取消分享后李四不应再看到 P1：%+v", st.Projects)
	}
	// 下载团队 skill 包带 X-Forwarded-Prefix: /skill-eval 时，platform.json 含 /skill-eval
	pkgReq := teamReq("GET", "/api/skill-package", tokens["ou_zhang"], nil, "")
	pkgReq.Header.Set("X-Forwarded-Prefix", "/skill-eval")
	w = serve(svc, pkgReq)
	if w.Code != 200 {
		t.Fatalf("下载团队包失败：%d %s", w.Code, w.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatalf("团队包不是 zip：%v", err)
	}
	found := false
	for _, f := range zr.File {
		if f.Name == "skill-eval/platform.json" {
			rc, _ := f.Open()
			b, _ := io.ReadAll(rc)
			rc.Close()
			if !strings.Contains(string(b), "https://eval.example:18443/skill-eval") {
				t.Fatalf("platform.json 地址不对：%s", string(b))
			}
			found = true
		}
	}
	if !found {
		t.Fatal("团队包缺少 platform.json")
	}
}
