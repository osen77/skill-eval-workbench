package workbench

import (
	"bytes"
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateProjects(t *testing.T) {
	st := &State{
		Cases:      []Case{{ID: "c1"}},
		Revisions:  []Revision{{ID: "v1"}},
		Settings:   Settings{JudgeID: "j1", OutputKind: "", Model: "m"},
		BaselineID: "v1",
	}
	migrateProjects(st)
	if len(st.Projects) != 1 || st.Projects[0].Name != defaultProjectName {
		t.Fatalf("未建默认项目：%+v", st.Projects)
	}
	p := st.Projects[0]
	if p.JudgeID != "j1" || p.BaselineID != "v1" || p.OutputKind != "pptx" {
		t.Fatalf("全局裁判/基准/产物类型未迁入项目：%+v", p)
	}
	if st.Cases[0].ProjectID != p.ID || st.Revisions[0].ProjectID != p.ID {
		t.Fatal("用例或版本未归入默认项目")
	}
	if st.Settings.JudgeID != "" || st.BaselineID != "" || st.Settings.Model != "m" {
		t.Fatal("旧字段未清空或误清全局设置")
	}
	migrateProjects(st)
	if len(st.Projects) != 1 {
		t.Fatal("重复迁移新建了项目")
	}
}

func TestBackupBeforeMigration(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "state.json"), []byte(`{"cases":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := backupBeforeMigration(root, State{}); err != nil {
		t.Fatal(err)
	}
	m, _ := filepath.Glob(filepath.Join(root, "state.json.bak-before-projects-*"))
	if len(m) != 1 {
		t.Fatalf("未备份：%v", m)
	}
	if err := backupBeforeMigration(root, State{Projects: []Project{{ID: "p"}}}); err != nil {
		t.Fatal(err)
	}
	if m2, _ := filepath.Glob(filepath.Join(root, "state.json.bak-before-projects-*")); len(m2) != 1 {
		t.Fatal("已迁移后仍重复备份")
	}
}

func TestProjectScoping(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error {
		st.Projects = []Project{{ID: "pa", Name: "A", OutputKind: "pptx", JudgeID: "ja"}, {ID: "pb", Name: "B", OutputKind: "html", JudgeID: "jb"}}
		st.Cases = []Case{{ID: "ca", ProjectID: "pa"}, {ID: "cb", ProjectID: "pb"}}
		st.Revisions = []Revision{{ID: "va", ProjectID: "pa"}}
		return nil
	})
	st := store.snapshot()
	if s := effectiveSettings(st, "cb"); s.JudgeID != "jb" || s.OutputKind != "html" {
		t.Fatalf("未取用例所属项目的设置：%+v", s)
	}
	if err := sameProject(st, "va", "cb"); err == nil {
		t.Fatal("跨项目运行未拒绝")
	}
	if _, err := resolveProjectID(st, ""); err == nil {
		t.Fatal("多项目时缺省项目未报错")
	}
	svc := &Service{store: store}
	post := func(path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "http://127.0.0.1:4783"+path, bytes.NewBufferString(body))
		req.Header.Set("X-Skill-Eval", "1")
		svc.Handler().ServeHTTP(w, req)
		return w
	}
	if w := post("/api/projects", `{"name":"飞书卡片","outputKind":"image"}`); w.Code != 200 {
		t.Fatalf("新建项目失败：%d %s", w.Code, w.Body.String())
	}
	if w := post("/api/projects", `{"name":"飞书卡片"}`); w.Code != 400 {
		t.Fatal("同名项目未拒绝")
	}
	if w := post("/api/cases", `{"name":"n","prompt":"p"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "请指定项目") {
		t.Fatalf("多项目建用例未要求项目：%d %s", w.Code, w.Body.String())
	}
	if w := post("/api/cases", `{"name":"n","prompt":"p","projectId":"pb"}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"projectId":"pb"`) {
		t.Fatalf("建用例未归属项目：%d %s", w.Code, w.Body.String())
	}
}

func TestMoveCase(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error {
		st.Projects = []Project{{ID: "pa", Name: "A"}, {ID: "pt", Name: "测试"}}
		st.Cases = []Case{{ID: "c1", ProjectID: "pa"}, {ID: "c2", ProjectID: "pa"}, {ID: "c3", ProjectID: "pa"}}
		st.Revisions = []Revision{{ID: "v1", ProjectID: "pa", Hash: "h", Directory: "/snap/v1"}}
		st.Runs = []Run{{ID: "r1", CaseID: "c1", RevisionID: "v1"}, {ID: "r2", CaseID: "c1", RevisionID: "v1"}, {ID: "r3", CaseID: "c2", RevisionID: "v1"}}
		st.Proposals = []Proposal{{ID: "p1", CaseID: "c3"}}
		return nil
	})
	svc := &Service{store: store}
	if _, err := svc.moveCase("c1", "pt"); err != nil {
		t.Fatal(err)
	}
	st := store.snapshot()
	c, _ := findCase(st, "c1")
	if c.ProjectID != "pt" || len(st.Revisions) != 2 {
		t.Fatalf("未移动或版本记录数不对：%+v %d", c, len(st.Revisions))
	}
	m := st.Revisions[1]
	if m.ProjectID != "pt" || m.Hash != "h" || m.Directory != "/snap/v1" {
		t.Fatalf("镜像版本不对：%+v", m)
	}
	r1, _ := findRun(st, "r1")
	r2, _ := findRun(st, "r2")
	r3, _ := findRun(st, "r3")
	if r1.RevisionID != m.ID || r2.RevisionID != m.ID || r3.RevisionID != "v1" {
		t.Fatal("运行改挂不对：只能改被移动用例的运行，且同一版本只登记一次")
	}
	if err := sameProject(st, r1.RevisionID, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.moveCase("c3", "pt"); err == nil {
		t.Fatal("有提案的用例不应移动")
	}
}

func TestParallelJobs(t *testing.T) {
	svc := &Service{jobs: map[string]context.CancelFunc{}, maxJobs: 2}
	if _, err := svc.reserve("a"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.reserve("a"); err == nil {
		t.Fatal("同一任务重复启动未拒绝")
	}
	if _, err := svc.reserve("b"); err != nil {
		t.Fatalf("第二个任务应可并行：%v", err)
	}
	if _, err := svc.reserve("c"); err == nil || !strings.Contains(err.Error(), "上限 2") {
		t.Fatalf("超过上限未拒绝：%v", err)
	}
	svc.release("a")
	if _, err := svc.reserve("c"); err != nil {
		t.Fatalf("释放后应可再启动：%v", err)
	}
}

func TestDoubaoSlots(t *testing.T) {
	svc := &Service{maxDoubao: 2}
	st := State{Runs: []Run{{Kind: "doubao", Status: "prepared"}, {Kind: "doubao", Status: "generate_failed"}, {Kind: "doubao", Status: "completed"}, {Kind: "generation", Status: "running"}}}
	if err := svc.checkDoubaoSlot(st); err != nil {
		t.Fatalf("失败、完成和本机运行不应占豆包名额：%v", err)
	}
	st.Runs = append(st.Runs, Run{Kind: "doubao", Status: "running"})
	if err := svc.checkDoubaoSlot(st); err == nil || !strings.Contains(err.Error(), "上限 2") {
		t.Fatalf("豆包超过上限未拒绝：%v", err)
	}
}

func TestSettingsEditableWhileRunning(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error {
		migrateProjects(st)
		st.Cases = []Case{{ID: "c", ProjectID: st.Projects[0].ID}}
		return nil
	})
	svc := &Service{store: store, jobs: map[string]context.CancelFunc{}}
	if _, err := svc.reserve("eval-running"); err != nil {
		t.Fatal(err)
	}
	defer svc.release("eval-running")
	put := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("PUT", "http://127.0.0.1:4783/api"+path, strings.NewReader(body))
		if strings.HasPrefix(path, "/runs") {
			req = httptest.NewRequest("POST", "http://127.0.0.1:4783/api"+path, strings.NewReader(body))
		}
		req.Header.Set("X-Skill-Eval", "1")
		w := httptest.NewRecorder()
		svc.Handler().ServeHTTP(w, req)
		return w
	}
	if w := put("/settings", `{"model":"claude-sonnet-5-5","budget":15,"generationEnabled":true}`); w.Code != 200 {
		t.Fatalf("有任务在跑时改设置被拒：%d %s", w.Code, w.Body.String())
	}
	if w := put("/runs", `{"revisionId":"v","caseId":"c","confirmed":true,"executor":"doubao"}`); w.Code != 400 || !strings.Contains(w.Body.String(), "prepare-doubao") {
		t.Fatalf("网页发起豆包运行未拒绝：%d %s", w.Code, w.Body.String())
	}
}

func TestSettingsPartialUpdate(t *testing.T) {
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = store.update(func(st *State) error {
		migrateProjects(st)
		st.Judges = []Revision{{ID: "j1"}}
		st.Projects[0].JudgeID = "j1"
		st.Settings = Settings{Model: "claude-sonnet-5-5", JudgeModel: "claude-opus-5-5", Budget: 15, GenerationEnabled: true}
		return nil
	})
	svc := &Service{store: store, jobs: map[string]context.CancelFunc{}}
	put := func(body string) {
		t.Helper()
		req := httptest.NewRequest("PUT", "http://127.0.0.1:4783/api/settings", strings.NewReader(body))
		req.Header.Set("X-Skill-Eval", "1")
		w := httptest.NewRecorder()
		svc.Handler().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("保存设置失败：%d %s", w.Code, w.Body.String())
		}
	}
	put(`{"generationEnabled":false}`)
	st := store.snapshot()
	if st.Settings.GenerationEnabled || st.Settings.JudgeModel != "claude-opus-5-5" || st.Settings.Model != "claude-sonnet-5-5" || st.Projects[0].JudgeID != "j1" {
		t.Fatalf("只改生成开关却动了别的字段：%+v %+v", st.Settings, st.Projects[0])
	}
	put(`{"judgeModel":""}`)
	if store.snapshot().Settings.JudgeModel != "" {
		t.Fatal("显式传空值未清空裁判模型")
	}
}
