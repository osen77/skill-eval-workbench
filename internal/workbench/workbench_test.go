package workbench

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFeedbackPersistence(t *testing.T) {
	root := t.TempDir()
	s, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.update(func(st *State) error {
		st.Feedback = append(st.Feedback, Feedback{ID: "f1", Text: "第 3 页文字挤在一起"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	loaded, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.snapshot().Feedback[0].Text != "第 3 页文字挤在一起" {
		t.Fatal("反馈未持久化")
	}
}
func TestPromptfooOffline(t *testing.T) {
	root, _ := filepath.Abs("../..")
	dir := t.TempDir()
	manifest := filepath.Join(dir, "input.json")
	if err := writeJSON(manifest, map[string]string{"runId": "offline-check"}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{root: root}
	config := map[string]any{"prompts": []string{"本地结构校验，不调用模型"}, "providers": []any{map[string]any{"id": "file://" + filepath.Join(root, "engine", "artifact-provider.mjs"), "config": map[string]string{"manifest": manifest}}}, "tests": []any{map[string]any{"assert": []any{map[string]string{"type": "is-json"}}}}}
	if err := svc.runPromptfoo(context.Background(), dir, config); err != nil {
		log, _ := os.ReadFile(filepath.Join(dir, "engine.log"))
		t.Fatalf("%v\n%s", err, log)
	}
	result, err := readResult(filepath.Join(dir, "results.json"))
	if err != nil || !result.Success {
		t.Fatalf("实际引擎结果无法导入：%+v, %v", result, err)
	}
}

func TestPromptfooResult(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "results.json")
	data := `{"results":{"results":[{"success":true,"response":{"output":{"changes":[]}},"gradingResult":{"reason":"第 2 页文字可读","pass":true,"score":0.8}}]}}`
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := readResult(path)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Success || r.Score == nil || *r.Score != 0.8 || r.Cost != nil {
		t.Fatalf("结果映射错误：%+v", r)
	}
	if err = os.WriteFile(path, []byte(`{"results":{"results":[]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = readResult(path); err == nil {
		t.Fatal("空结果被误判成功")
	}
}
func TestApprovalAndPatchBoundary(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := t.TempDir()
	original := []byte("---\nname: ppt\n---\n保留表现力\n")
	if err = os.WriteFile(filepath.Join(source, "SKILL.md"), original, 0600); err != nil {
		t.Fatal(err)
	}
	rev, err := store.capture(source, "v1", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error {
		st.Revisions = append(st.Revisions, rev)
		st.Cases = append(st.Cases, Case{ID: "c1"})
		return nil
	})
	svc := &Service{store: store}
	st := store.snapshot()
	p := Proposal{ParentID: rev.ID, ParentHash: rev.Hash, CaseID: "c1", AllowedFiles: []string{"SKILL.md"}, Criteria: st.Settings.Criteria, Model: st.Settings.Model, Status: "pending"}
	change := Change{Path: "SKILL.md", BeforeHash: sum(original), Content: "---\nname: ppt\n---\n保留表现力，修复断行\n"}
	if _, err = svc.applyCandidate(p, []Change{change}); err == nil {
		t.Fatal("未批准就应用了修改")
	}
	p.Status = "applying"
	p.ApprovedAt = now()
	bad := change
	bad.Path = "../SKILL.md"
	if _, err = svc.applyCandidate(p, []Change{bad}); err == nil {
		t.Fatal("越界补丁被接受")
	}
	p.JudgeID = "another-judge"
	if _, err = svc.applyCandidate(p, []Change{change}); err == nil {
		t.Fatal("裁判变更未使审批失效")
	}
	p.JudgeID = st.Settings.JudgeID
	next, err := svc.applyCandidate(p, []Change{change})
	if err != nil {
		t.Fatal(err)
	}
	if next.Hash == rev.Hash {
		t.Fatal("快照没有变化")
	}
	b, _ := os.ReadFile(filepath.Join(source, "SKILL.md"))
	if !bytes.Equal(b, original) {
		t.Fatal("原始 skill 被修改")
	}
}
func TestEvaluationRequiresJudgeSkill(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error {
		migrateProjects(st)
		st.Cases = []Case{{ID: "c", ProjectID: st.Projects[0].ID}}
		st.Runs = []Run{{ID: "r", CaseID: "c"}}
		return nil
	})
	svc := &Service{store: store}
	if _, err := svc.launchEvaluation("r", true); err == nil || err.Error() != "请先在本项目设置中选择裁判 skill" {
		t.Fatalf("未选择裁判时应阻止评价，实际：%v", err)
	}
}

func TestArtifactAndCSRFBoundary(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.txt")
	_ = os.WriteFile(outside, []byte("private"), 0600)
	_ = os.Symlink(outside, filepath.Join(root, "linked.txt"))
	if _, err := safePath(root, filepath.Join(root, "linked.txt")); err == nil {
		t.Fatal("允许通过符号链接越界")
	}
	st, _ := openStore(root)
	svc := &Service{store: st, root: root, pptRoot: root}
	req := httptest.NewRequest("POST", "http://127.0.0.1:4783/api/feedback", bytes.NewBufferString(`{}`))
	w := httptest.NewRecorder()
	svc.Handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatalf("缺少写入标记仍通过：%d", w.Code)
	}
	req = httptest.NewRequest("POST", "http://127.0.0.1:4783/api/feedback", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Skill-Eval", "1")
	req.Header.Set("Origin", "https://evil.example")
	w = httptest.NewRecorder()
	svc.Handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("跨来源请求被接受")
	}
	req = httptest.NewRequest("POST", "http://127.0.0.1:4783/api/feedback", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Skill-Eval", "1")
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("X-Forwarded-Host", "skill-eval.example.com:18443")
	w = httptest.NewRecorder()
	svc.Handler().ServeHTTP(w, req)
	if w.Code != 403 {
		t.Fatal("Origin 与 X-Forwarded-Host 不一致仍被接受")
	}
	req = httptest.NewRequest("POST", "http://127.0.0.1:4783/api/feedback", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Skill-Eval", "1")
	req.Header.Set("Origin", "https://skill-eval.example.com:18443")
	req.Header.Set("X-Forwarded-Host", "skill-eval.example.com:18443")
	w = httptest.NewRecorder()
	svc.Handler().ServeHTTP(w, req)
	if w.Code == 403 {
		t.Fatalf("ProtoHub 反代来源写入被拒：%s", w.Body.String())
	}
}
func TestPPTXAndPairing(t *testing.T) {
	if titleSimilarity("Warm-up", "Draw and") != 0 {
		t.Fatal("共享字母不能被当成相同内容")
	}
	path := filepath.Join(t.TempDir(), "test.pptx")
	f, _ := os.Create(path)
	z := zip.NewWriter(f)
	w, _ := z.Create("ppt/presentation.xml")
	_, _ = w.Write([]byte("<presentation/>"))
	w, _ = z.Create("ppt/slides/slide1.xml")
	_, _ = w.Write([]byte(`<slide><t>There is a big bed</t></slide>`))
	_ = z.Close()
	_ = f.Close()
	pages, checks, err := readPPTX(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 || pages[0].Title != "There is a big bed" || checks[2].Status != "unknown" {
		t.Fatalf("错误的PPT解析：%+v", pages)
	}
	pairs := initialPairs(Run{Pages: pages}, Run{Pages: []Page{{Number: 2, Title: "There is a big bed"}, {Number: 1, Title: "额外新增页"}}})
	b, _ := json.Marshal(pairs)
	if string(b) != `[{"left":1,"right":2},{"left":0,"right":1}]` {
		t.Fatalf("配对错误 %s", b)
	}
}
func TestBackfillCaseCreatedAt(t *testing.T) {
	st := &State{
		Cases: []Case{{ID: "a"}, {ID: "b"}, {ID: "c", CreatedAt: "2026-01-01T00:00:00Z"}},
		Runs:  []Run{{CaseID: "a", CreatedAt: "2026-10-30T12:00:00Z"}, {CaseID: "a", CreatedAt: "2026-10-28T14:00:00Z"}, {CaseID: "c", CreatedAt: "2026-10-01T00:00:00Z"}},
	}
	backfillCaseCreatedAt(st)
	if st.Cases[0].CreatedAt != "2026-10-28T14:00:00Z" {
		t.Fatalf("未取最早运行时间：%s", st.Cases[0].CreatedAt)
	}
	if st.Cases[1].CreatedAt == "" {
		t.Fatal("没有运行的用例未补时间")
	}
	if st.Cases[2].CreatedAt != "2026-01-01T00:00:00Z" {
		t.Fatal("覆盖了已有创建时间")
	}
}

func TestStateCachingCompactAndArtifactHeaders(t *testing.T) {
	root := t.TempDir()
	store, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(root, "slide-1.png")
	pptxPath := filepath.Join(root, "deck.pptx")
	if err := os.WriteFile(imgPath, []byte("fake-png"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pptxPath, []byte("fake-pptx"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := store.update(func(st *State) error {
		st.Runs = append(st.Runs, Run{
			ID: "r1", CaseID: "c1", Label: "v1", Status: "completed",
			Pages: []Page{{Number: 1, Title: "封面", Text: "很长的正文字段", ArtifactID: "a-img"}},
			Artifacts: []Artifact{
				{ID: "a-img", Name: "slide-1.png", Path: imgPath, Kind: "image", Size: 8},
				{ID: "a-pptx", Name: "deck.pptx", Path: pptxPath, Kind: "pptx", Size: 9},
			},
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	svc := &Service{store: store}
	handler := svc.Handler()

	// 1. compact=1 + gzip：裁掉 pages[].text 和 image artifacts，保留 pptx
	req := httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state?compact=1", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("compact gzip 失败：code=%d enc=%s", w.Code, w.Header().Get("Content-Encoding"))
	}
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("缺少 ETag")
	}
	gr, err := gzip.NewReader(bytes.NewReader(w.Body.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(gr)
	_ = gr.Close()
	var compactSt State
	if err := json.Unmarshal(raw, &compactSt); err != nil {
		t.Fatal(err)
	}
	if len(compactSt.Runs) != 1 || compactSt.Runs[0].Pages[0].Text != "" {
		t.Fatalf("compact 未裁掉 pages.text：%+v", compactSt.Runs)
	}
	if len(compactSt.Runs[0].Artifacts) != 1 || compactSt.Runs[0].Artifacts[0].Kind != "pptx" {
		t.Fatalf("compact 未仅保留非图片产物：%+v", compactSt.Runs[0].Artifacts)
	}

	// 2. If-None-Match 命中 304
	req304 := httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state?compact=1", nil)
	req304.Header.Set("If-None-Match", etag)
	w304 := httptest.NewRecorder()
	handler.ServeHTTP(w304, req304)
	if w304.Code != 304 || w304.Body.Len() != 0 {
		t.Fatalf("期望 304 空响应，得到 code=%d len=%d", w304.Code, w304.Body.Len())
	}

	// 3. 完整 /api/state 保持兼容（仍有 pages.text 和全部 artifacts）
	reqFull := httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state", nil)
	wFull := httptest.NewRecorder()
	handler.ServeHTTP(wFull, reqFull)
	var fullSt State
	if err := json.Unmarshal(wFull.Body.Bytes(), &fullSt); err != nil {
		t.Fatal(err)
	}
	if fullSt.Runs[0].Pages[0].Text != "很长的正文字段" || len(fullSt.Runs[0].Artifacts) != 2 {
		t.Fatalf("完整 /api/state 被意外裁剪：%+v", fullSt.Runs[0])
	}

	// 4. 更新状态后 ETag 变化，旧 ETag 返回 200
	if err := store.update(func(st *State) error {
		st.Feedback = append(st.Feedback, Feedback{ID: "f1", Text: "新评论"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	reqAfter := httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state?compact=1", nil)
	reqAfter.Header.Set("If-None-Match", etag)
	wAfter := httptest.NewRecorder()
	handler.ServeHTTP(wAfter, reqAfter)
	if wAfter.Code != 200 || wAfter.Header().Get("ETag") == etag {
		t.Fatalf("状态更新后 ETag 未失效：code=%d newETag=%s", wAfter.Code, wAfter.Header().Get("ETag"))
	}

	// 5. 图片产物带 immutable 强缓存，下载与非图片带 attachment 且不带 immutable
	wImg := httptest.NewRecorder()
	handler.ServeHTTP(wImg, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/artifact/a-img", nil))
	if wImg.Code != 200 || !strings.Contains(wImg.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("图片产物缺少 immutable 缓存：code=%d cc=%s", wImg.Code, wImg.Header().Get("Cache-Control"))
	}
	wDl := httptest.NewRecorder()
	handler.ServeHTTP(wDl, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/artifact/a-img?download=1", nil))
	if wDl.Code != 200 || !strings.Contains(wDl.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("下载参数未生效：code=%d cd=%s", wDl.Code, wDl.Header().Get("Content-Disposition"))
	}
}

func TestForwardedPrefixSubpath(t *testing.T) {
	root := t.TempDir()
	dist := filepath.Join(root, "frontend", "dist")
	if err := os.MkdirAll(dist, 0o755); err != nil {
		t.Fatal(err)
	}
	indexHTML := `<!doctype html><html lang="zh-CN"><head><script type="module" src="/assets/index-123.js"></script><link rel="stylesheet" href="/assets/index-123.css"></head><body><div id="root"></div></body></html>`
	if err := os.WriteFile(filepath.Join(dist, "index.html"), []byte(indexHTML), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st, root: root, pptRoot: root}
	handler := svc.Handler()

	// 1. 无 X-Forwarded-Prefix：保持原根路径 index.html
	wRoot := httptest.NewRecorder()
	handler.ServeHTTP(wRoot, httptest.NewRequest("GET", "http://127.0.0.1:4783/", nil))
	if wRoot.Code != 200 || strings.Contains(wRoot.Body.String(), "data-basepath") || !strings.Contains(wRoot.Body.String(), `src="/assets/index-123.js"`) {
		t.Fatalf("无前缀响应异常：code=%d body=%s", wRoot.Code, wRoot.Body.String())
	}

	// 2. 带合法 X-Forwarded-Prefix: /eval：注入 data-basepath、重写 /assets/、响应头带 Vary
	for _, path := range []string{"/", "/compare"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:4783"+path, nil)
		req.Header.Set("X-Forwarded-Prefix", "/eval")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `data-basepath="/eval"`) || !strings.Contains(body, `src="/eval/assets/index-123.js"`) || !strings.Contains(body, `href="/eval/assets/index-123.css"`) {
			t.Fatalf("合法前缀响应异常 (%s)：code=%d body=%s", path, w.Code, body)
		}
		if !strings.Contains(w.Header().Get("Vary"), "X-Forwarded-Prefix") {
			t.Fatalf("缺少 Vary: X-Forwarded-Prefix 头 (%s)：%v", path, w.Header().Values("Vary"))
		}
	}

	// 3. 非法 X-Forwarded-Prefix：被忽略，返回原 index.html 且不含恶意字符
	for _, badPrefix := range []string{"//evil.com", `/eval"><script>`, "/a/../b"} {
		req := httptest.NewRequest("GET", "http://127.0.0.1:4783/", nil)
		req.Header.Set("X-Forwarded-Prefix", badPrefix)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "data-basepath") || strings.Contains(body, "evil.com") || strings.Contains(body, "<script>") {
			t.Fatalf("非法前缀未被忽略 (%q)：code=%d body=%s", badPrefix, w.Code, body)
		}
	}
}

func TestCloneStateIsolation(t *testing.T) {
	cost := 1.25
	score := 8.5
	pass := true
	orig := State{
		Projects:  []Project{{ID: "p1", GroupIDs: []string{"oc_1"}}},
		Revisions: []Revision{{ID: "r1", Redactions: []Redaction{{Paths: []string{"a.txt"}}}}},
		Cases:     []Case{{ID: "c1", ProjectID: "p1", Attachments: []Artifact{{ID: "a1"}}}},
		Runs: []Run{{
			ID:        "run1",
			CaseID:    "c1",
			Cost:      &cost,
			Pages:     []Page{{Number: 1, Title: "P1"}},
			Artifacts: []Artifact{{ID: "art1"}},
			Checks:    []Check{{Name: "chk"}},
			Phases:    map[string]agentReceipt{"gen": {Status: "done"}},
			Render:    &RenderManifest{Pages: []RenderPage{{Number: 1, Path: "p1.png"}}},
		}},
		Feedback:    []Feedback{{ID: "f1", Attachments: []Artifact{{ID: "fa1"}}}},
		Pairings:    []Pairing{{LeftID: "run1", Pairs: []Pair{{Left: 1, Right: 1}}}},
		Evaluations: []Evaluation{{ID: "e1", RunID: "run1", Score: &score, Pass: &pass}},
		Proposals:   []Proposal{{ID: "pr1", AllowedFiles: []string{"SKILL.md"}, Basis: []Basis{{Pages: []int{1}}}}},
		Settings:    Settings{GroupIDs: []string{"oc_1"}},
	}

	cloned := cloneState(orig)
	cloned.Projects[0].GroupIDs[0] = "mut"
	cloned.Revisions[0].Redactions[0].Paths[0] = "mut"
	cloned.Cases[0].Attachments[0].ID = "mut"
	*cloned.Runs[0].Cost = 99
	cloned.Runs[0].Pages[0].Title = "mut"
	cloned.Runs[0].Artifacts[0].ID = "mut"
	cloned.Runs[0].Checks[0].Name = "mut"
	cloned.Runs[0].Phases["gen"] = agentReceipt{Status: "mut"}
	cloned.Runs[0].Render.Pages[0].Path = "mut"
	cloned.Feedback[0].Attachments[0].ID = "mut"
	cloned.Pairings[0].Pairs[0].Left = 9
	*cloned.Evaluations[0].Score = 0
	*cloned.Evaluations[0].Pass = false
	cloned.Proposals[0].AllowedFiles[0] = "mut"
	cloned.Proposals[0].Basis[0].Pages[0] = 9
	cloned.Settings.GroupIDs[0] = "mut"

	if orig.Projects[0].GroupIDs[0] != "oc_1" ||
		orig.Revisions[0].Redactions[0].Paths[0] != "a.txt" ||
		orig.Cases[0].Attachments[0].ID != "a1" ||
		*orig.Runs[0].Cost != 1.25 ||
		orig.Runs[0].Pages[0].Title != "P1" ||
		orig.Runs[0].Artifacts[0].ID != "art1" ||
		orig.Runs[0].Checks[0].Name != "chk" ||
		orig.Runs[0].Phases["gen"].Status != "done" ||
		orig.Runs[0].Render.Pages[0].Path != "p1.png" ||
		orig.Feedback[0].Attachments[0].ID != "fa1" ||
		orig.Pairings[0].Pairs[0].Left != 1 ||
		*orig.Evaluations[0].Score != 8.5 ||
		!*orig.Evaluations[0].Pass ||
		orig.Proposals[0].AllowedFiles[0] != "SKILL.md" ||
		orig.Proposals[0].Basis[0].Pages[0] != 1 ||
		orig.Settings.GroupIDs[0] != "oc_1" {
		t.Fatalf("cloneState 未做到深拷贝隔离：%+v", orig)
	}
}

func TestServeStateProjectScoped(t *testing.T) {
	root := t.TempDir()
	st, err := openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.update(func(s *State) error {
		s.Projects = []Project{{ID: "p1", Name: "项目一"}, {ID: "p2", Name: "项目二"}}
		s.Judges = []Revision{{ID: "j1", Name: "裁判"}}
		s.Revisions = []Revision{{ID: "v1", ProjectID: "p1", Name: "v1"}, {ID: "v2", ProjectID: "p2", Name: "v2"}}
		s.Cases = []Case{{ID: "c1", ProjectID: "p1", Name: "c1"}, {ID: "c2", ProjectID: "p2", Name: "c2"}}
		s.Runs = []Run{{ID: "r1", CaseID: "c1", RevisionID: "v1"}, {ID: "r2", CaseID: "c2", RevisionID: "v2"}}
		s.Feedback = []Feedback{{ID: "f1", CaseID: "c1", Text: "one"}, {ID: "f2", CaseID: "c2", Text: "two"}}
		s.Evaluations = []Evaluation{{ID: "e1", RunID: "r1"}, {ID: "e2", RunID: "r2"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	svc := &Service{store: st, root: root, pptRoot: root}
	handler := svc.Handler()

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state?compact=1&scope=project&project=p2", nil))
	if w.Code != 200 {
		t.Fatalf("scope=project 请求失败：%d %s", w.Code, w.Body.String())
	}
	var p2St State
	if err := json.Unmarshal(w.Body.Bytes(), &p2St); err != nil {
		t.Fatal(err)
	}
	if len(p2St.Projects) != 2 || len(p2St.Judges) != 1 || len(p2St.Cases) != 1 || p2St.Cases[0].ID != "c2" || len(p2St.Runs) != 1 || p2St.Runs[0].ID != "r2" || len(p2St.Feedback) != 1 || p2St.Feedback[0].ID != "f2" || len(p2St.Evaluations) != 1 || p2St.Evaluations[0].ID != "e2" {
		t.Fatalf("scope=project 按 project 裁剪异常：%+v", p2St)
	}

	// 按 case 也能定位到 p2
	wCase := httptest.NewRecorder()
	handler.ServeHTTP(wCase, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state?compact=1&scope=project&case=c2", nil))
	var caseSt State
	if err := json.Unmarshal(wCase.Body.Bytes(), &caseSt); err != nil {
		t.Fatal(err)
	}
	if len(caseSt.Cases) != 1 || caseSt.Cases[0].ID != "c2" {
		t.Fatalf("scope=project 按 case 定位异常：%+v", caseSt)
	}

	// 不带 scope=project 仍返回全部项目数据
	wAll := httptest.NewRecorder()
	handler.ServeHTTP(wAll, httptest.NewRequest("GET", "http://127.0.0.1:4783/api/state?compact=1", nil))
	var allSt State
	if err := json.Unmarshal(wAll.Body.Bytes(), &allSt); err != nil {
		t.Fatal(err)
	}
	if len(allSt.Cases) != 2 || len(allSt.Runs) != 2 || len(allSt.Feedback) != 2 {
		t.Fatalf("不带 scope=project 时应返回全量：%+v", allSt)
	}
}
