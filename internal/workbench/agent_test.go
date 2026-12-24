package workbench

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

func agentFixture(t *testing.T) (*Service, Revision, []byte) {
	t.Helper()
	store, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(t.TempDir(), "1.0.48-k12-minimal")
	if err = os.Mkdir(source, 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("---\nname: ppt\ndescription: test\n---\n真实内容\nname: body-example\n")
	if err = os.WriteFile(filepath.Join(source, "SKILL.md"), original, 0600); err != nil {
		t.Fatal(err)
	}
	rev, err := store.capture(source, "minimal", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = store.update(func(st *State) error {
		st.Revisions = append(st.Revisions, rev)
		st.Cases = append(st.Cases, Case{ID: "c1", Prompt: "做一份课件"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return &Service{store: store}, rev, original
}

func agentRequest(t *testing.T, s *Service, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r := mux.NewRouter()
	api := r.PathPrefix("/api").Subrouter()
	s.RegisterAgentRoutes(api)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(method, path, bytes.NewReader(b)))
	return w
}

func agentPrepareFixture(t *testing.T, s *Service, rev Revision) agentPreparation {
	t.Helper()
	w := agentRequest(t, s, "POST", "/api/agent/doubao/prepare", map[string]string{"revisionId": rev.ID, "caseId": "c1"})
	if w.Code != 201 {
		t.Fatalf("prepare %d: %s", w.Code, w.Body.String())
	}
	var p agentPreparation
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAgentPrepareFrozenCopy(t *testing.T) {
	s, rev, original := agentFixture(t)
	p := agentPrepareFixture(t, s, rev)
	loaded, err := openStore(s.store.root)
	if err != nil {
		t.Fatal(err)
	}
	recovered := agentRequest(t, &Service{store: loaded}, "GET", "/api/agent/runs/"+p.Run.ID, nil)
	if recovered.Code != 200 {
		t.Fatalf("get run %d %s", recovered.Code, recovered.Body.String())
	}
	var recovery agentPreparation
	if err := json.Unmarshal(recovered.Body.Bytes(), &recovery); err != nil {
		t.Fatal(err)
	}
	if recovery.Run.ID != p.Run.ID || recovery.Instructions != p.Instructions || recovery.Adaptation != p.Adaptation || recovery.ZipPath == "" {
		t.Fatal("prepared run recovery changed data")
	}
	if p.Run.Status != "prepared" || p.Run.Model != "未知" || p.Run.Environment != "豆包" {
		t.Fatalf("unexpected run %+v", p.Run)
	}
	if p.Adaptation.VersionDir != "1.0.48-k12-minimal" || !strings.HasPrefix(p.Adaptation.ExpectedSkillName, "ppt-1-0-48-k12-minimal-") {
		t.Fatalf("bad adaptation %+v", p.Adaptation)
	}
	for _, dir := range []string{rev.Source, rev.Directory} {
		got, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
		if err != nil || !bytes.Equal(got, original) {
			t.Fatalf("source modified: %s: %v", dir, err)
		}
	}
	hash, err := hashDirectory(rev.Directory)
	if err != nil || hash != rev.Hash {
		t.Fatal("frozen hash changed", err)
	}
	z, err := zip.OpenReader(p.ZipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 1 || z.File[0].Name != "1.0.48-k12-minimal/SKILL.md" {
		t.Fatalf("bad ZIP layout %+v", z.File)
	}
	f, err := z.Open(z.File[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var adapted bytes.Buffer
	if _, err = adapted.ReadFrom(f); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(adapted.String(), "name: "+p.Adaptation.ExpectedSkillName+"\n") || !strings.Contains(adapted.String(), "name: body-example") {
		t.Fatal("frontmatter rewrite changed body")
	}
	if sum(adapted.Bytes()) != p.Adaptation.SkillMDSha256 || p.Adaptation.LogicalVersionHash != rev.Hash || p.Adaptation.AdaptedHash == rev.Hash {
		t.Fatal("hash metadata mismatch")
	}
	if p.Adaptation.Protocol != 2 || p.Adaptation.TargetDir != "~/DoubaoWork/skills/"+p.Adaptation.ExpectedSkillName || len(p.Adaptation.ExpectedSkillName) > 64 {
		t.Fatal("安装目录或名称不匹配")
	}
	zipBytes, err := os.ReadFile(p.ZipPath)
	if err != nil || sum(zipBytes) != p.Adaptation.ZipSHA256 {
		t.Fatal("ZIP hash 不匹配")
	}
	if !strings.Contains(p.Instructions, "用我 skills 目录里的 "+p.Adaptation.ExpectedSkillName+" 版本") {
		t.Fatal("缺少精确 skill 指令")
	}
	for _, text := range []string{"ph-task", "submit", "skillInvocation", "平台 Run", "上传", "解压", "execution-evidence"} {
		if strings.Contains(p.Instructions, text) {
			t.Fatalf("生成指令混入交接要求 %q", text)
		}
	}
	// Candidate versions use IDs rather than inheriting the parent's source basename.
	candidate := rev
	candidate.ID = id("v")
	candidate.ParentID = rev.ID
	if err = s.store.update(func(st *State) error { st.Revisions = append(st.Revisions, candidate); return nil }); err != nil {
		t.Fatal(err)
	}
	other := agentPrepareFixture(t, s, candidate)
	if other.Adaptation.VersionDir != candidate.ID || other.Adaptation.ExpectedSkillName == p.Adaptation.ExpectedSkillName {
		t.Fatal("candidate name not unique")
	}
}

func agentPPTX(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "deck.pptx"))
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for name, content := range map[string]string{"ppt/presentation.xml": "<presentation/>", "ppt/slides/slide1.xml": "<slide><t>课件第一页</t></slide>"} {
		w, e := z.Create(name)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write([]byte(content)); e != nil {
			t.Fatal(e)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Mkdir(filepath.Join(dir, "screens"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "screens", "p01.jpg"), []byte("local fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestAgentImportCannotForgeVerification(t *testing.T) {
	for _, mode := range []string{"missing", "malformed", "wrong-name", "wrong-hash", "wrong-path", "recorded", "self-claimed-invocation"} {
		t.Run(mode, func(t *testing.T) {
			s, rev, _ := agentFixture(t)
			p := agentPrepareFixture(t, s, rev)
			source := agentPPTX(t)
			evidence := map[string]any{"loadedPath": "/Users/doubao/DoubaoWork/skills/" + p.Adaptation.ExpectedSkillName, "skillName": p.Adaptation.ExpectedSkillName, "skillMdSha256": p.Adaptation.SkillMDSha256}
			switch mode {
			case "wrong-name":
				evidence["skillName"] = "ppt"
			case "wrong-hash":
				evidence["skillMdSha256"] = "forged"
			case "wrong-path":
				evidence["loadedPath"] = "/tmp/default-ppt"
			case "self-claimed-invocation":
				evidence["skillInvocation"] = map[string]any{"verified": true, "status": "pass"}
			}
			if mode != "missing" {
				if err := writeJSON(filepath.Join(source, "execution-evidence.json"), evidence); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "malformed" {
				if err := os.WriteFile(filepath.Join(source, "execution-evidence.json"), []byte("{"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			w := agentRequest(t, s, "POST", "/api/agent/runs/"+p.Run.ID+"/import", agentImportRequest{Directory: source, Model: "豆包实际自报模型", PhTaskID: "task1", PhRunID: "ph-run1"})
			if w.Code != 200 {
				t.Fatalf("import %d %s", w.Code, w.Body.String())
			}
			var run Run
			if err := json.Unmarshal(w.Body.Bytes(), &run); err != nil {
				t.Fatal(err)
			}
			if run.Status != "completed_unverified" || len(run.Pages) != 1 || run.Pages[0].ArtifactID == "" {
				t.Fatalf("bad import %+v", run)
			}
			loading, invocation := false, false
			for _, c := range run.Checks {
				if c.Name == "Skill 加载证据" {
					loading = true
					expected := "unknown"
					if mode == "recorded" || mode == "self-claimed-invocation" {
						expected = "recorded"
					}
					if c.Status != expected {
						t.Fatalf("unexpected evidence %+v", c)
					}
				}
				if c.Name == "Skill 调用" {
					invocation = true
					if c.Status != "unknown" {
						t.Fatalf("forged invocation accepted %+v", c)
					}
				}
			}
			if !loading || !invocation {
				t.Fatal("missing visible checks")
			}
			for _, art := range run.Artifacts {
				if _, err := safePath(filepath.Join(p.Run.Directory, "artifacts"), art.Path); err != nil {
					t.Fatal("artifact not copied locally", err)
				}
				if _, err := os.Stat(art.Path); err != nil {
					t.Fatal(err)
				}
			}
			again := agentRequest(t, s, "POST", "/api/agent/runs/"+p.Run.ID+"/import", agentImportRequest{Directory: source})
			if again.Code == 200 {
				t.Fatal("overwrote completed run")
			}
			loaded, err := openStore(s.store.root)
			if err != nil {
				t.Fatal(err)
			}
			persisted, err := findRun(loaded.snapshot(), run.ID)
			if err != nil || persisted.Status != run.Status {
				t.Fatal("run not persisted", err)
			}
		})
	}
}

func TestAgentImportRejectsSymlinksAndInvalidLocalPaths(t *testing.T) {
	for _, mode := range []string{"file-link", "directory-link", "root-link", "relative", "url", "remote"} {
		t.Run(mode, func(t *testing.T) {
			s, rev, _ := agentFixture(t)
			p := agentPrepareFixture(t, s, rev)
			source := agentPPTX(t)
			outside := t.TempDir()
			switch mode {
			case "file-link":
				target := filepath.Join(outside, "secret")
				if err := os.WriteFile(target, []byte("secret"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, filepath.Join(source, "evidence-link")); err != nil {
					t.Fatal(err)
				}
			case "directory-link":
				if err := os.Symlink(outside, filepath.Join(source, "linked-dir")); err != nil {
					t.Fatal(err)
				}
			case "root-link":
				link := filepath.Join(outside, "root")
				if err := os.Symlink(source, link); err != nil {
					t.Fatal(err)
				}
				source = link
			case "relative":
				source = "relative"
			case "url":
				source = "https://example.com/results"
			case "remote":
				source = "//remote/share/results"
			}
			if _, err := s.importDoubao(p.Run.ID, agentImportRequest{Directory: source}); err == nil {
				t.Fatal("untrusted source accepted")
			}
			run, err := findRun(s.store.snapshot(), p.Run.ID)
			if err != nil || run.Status != "prepared" {
				t.Fatal("rejected import mutated run", err)
			}
			if _, err = os.Stat(filepath.Join(p.Run.Directory, "artifacts")); !os.IsNotExist(err) {
				t.Fatal("partial import remained", err)
			}
		})
	}
}

func TestAgentBridgeReceiptAndFeedbackBoundaries(t *testing.T) {
	s, rev, _ := agentFixture(t)
	p := agentPrepareFixture(t, s, rev)
	path := "/api/agent/runs/" + p.Run.ID + "/status"
	submitted := agentReceipt{Status: "submitted", Key: "dispatch-1", TaskID: "task1", PhTaskID: "ph-task1", ConversationID: "conversation1"}
	running := submitted
	running.Status = "running"
	unknown := submitted
	unknown.Status = "outcome_unknown"
	for _, receipt := range []agentReceipt{unknown, submitted, submitted, running, submitted} {
		w := agentRequest(t, s, "POST", path, receipt)
		if w.Code != 200 {
			t.Fatalf("receipt %d %s", w.Code, w.Body.String())
		}
	}
	var log agentReceiptLog
	raw, err := os.ReadFile(filepath.Join(p.Run.Directory, "bridge-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &log); err != nil {
		t.Fatal(err)
	}
	if len(log.History) != 3 || log.Current.Status != "running" || log.Current.PhTaskID != "ph-task1" {
		t.Fatalf("not idempotent %+v", log)
	}
	run, err := findRun(s.store.snapshot(), p.Run.ID)
	if err != nil || run.Status != "running" {
		t.Fatal("duplicate regressed status", err)
	}
	for _, receipt := range []agentReceipt{{Status: "completed", Key: "dispatch-1"}, {Status: "running", Key: "dispatch-2"}, {Status: "running", Key: "dispatch-1", TaskID: "other"}, {Status: "running", Key: "dispatch-1", ConversationID: "other"}} {
		if w := agentRequest(t, s, "POST", path, receipt); w.Code == 200 {
			t.Fatalf("unsafe receipt accepted %+v", receipt)
		}
	}
	if err = s.store.update(func(st *State) error {
		st.Feedback = []Feedback{{ID: "f1", Status: "recorded"}, {ID: "f2", Status: "processed"}, {ID: "f3", Status: "pending"}}
		st.Proposals = []Proposal{{ID: "p1", Status: "pending"}, {ID: "p2", Status: "approved"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	inbox := agentRequest(t, s, "GET", "/api/agent/inbox", nil)
	var items struct {
		Feedback  []Feedback `json:"feedback"`
		Proposals []Proposal `json:"proposals"`
	}
	if err = json.Unmarshal(inbox.Body.Bytes(), &items); err != nil {
		t.Fatal(err)
	}
	if len(items.Feedback) != 2 || len(items.Proposals) != 1 {
		t.Fatalf("bad inbox %s", inbox.Body.String())
	}
	if w := agentRequest(t, s, "POST", "/api/agent/feedback/f1/ack", map[string]bool{"confirmed": false}); w.Code == 200 {
		t.Fatal("ack without confirmation")
	}
	if w := agentRequest(t, s, "POST", "/api/agent/feedback/f1/ack", map[string]bool{"confirmed": true}); w.Code != 200 {
		t.Fatalf("ack %s", w.Body.String())
	}
	st := s.store.snapshot()
	if st.Feedback[0].Status != "processed" || st.Proposals[0].Status != "pending" || st.Proposals[1].Status != "approved" {
		t.Fatal("ack mutated proposal approval")
	}
}

func TestAgentPhaseSeparation(t *testing.T) {
	s, rev, _ := agentFixture(t)
	p := agentPrepareFixture(t, s, rev)
	url := "/api/agent/runs/" + p.Run.ID + "/status"
	post := func(b agentReceipt, want int) {
		t.Helper()
		w := agentRequest(t, s, "POST", url, b)
		if w.Code != want {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
	}
	post(agentReceipt{Phase: "generate", Status: "submitted", Key: "gen", PhTaskID: "ph"}, 400)
	post(agentReceipt{Phase: "install", Status: "submitted", Key: "ins", TaskID: "i", PhTaskID: "ph"}, 200)
	post(agentReceipt{Phase: "install", Status: "installed", Key: "ins", TaskID: "i", PhTaskID: "ph"}, 200)
	post(agentReceipt{Phase: "generate", Status: "generated", Key: "gen", TaskID: "g", PhTaskID: "ph", ConversationID: "123", DurationMS: 1200}, 200)
	post(agentReceipt{Phase: "collect", Status: "submitted", Key: "col", TaskID: "c", PhTaskID: "ph", ConversationID: "other"}, 400)
	post(agentReceipt{Phase: "collect", Status: "submitted", Key: "col", TaskID: "c", PhTaskID: "ph", ConversationID: "123"}, 200)
	post(agentReceipt{Phase: "collect", Status: "failed", Key: "col", TaskID: "c", PhTaskID: "ph", ConversationID: "123", DurationMS: 9000}, 200)
	run, _ := findRun(s.store.snapshot(), p.Run.ID)
	if run.Status != "collect_failed" || run.DurationMS != 1200 || run.Phases["generate"].Status != "generated" {
		t.Fatal("收集污染了生成状态或耗时")
	}
}

func TestAgentImportIntegrity(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "final.pptx")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	arts := []Artifact{{Path: path, Kind: "pptx"}}
	manifest := map[string]any{"files": []map[string]string{{"path": "final.pptx", "sha256": sum([]byte("original"))}}}
	if err := writeJSON(filepath.Join(dir, "collection-manifest.json"), manifest); err != nil {
		t.Fatal(err)
	}
	check, err := agentIntegrityCheck(dir, arts)
	if err != nil || check.Status != "recorded" {
		t.Fatal(check, err)
	}
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := agentIntegrityCheck(dir, arts); err == nil {
		t.Fatal("hash 不符仍被接受")
	}
}

func TestAgentZipDeterministic(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: x\n---\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pack := func(name string) []byte {
		out := filepath.Join(t.TempDir(), name)
		if err := agentZip(dir, "v1", out); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	first := pack("a.zip")
	// 准备包每次重写 SKILL.md，mtime 和权限都会变；同一内容的 ZIP 仍必须字节一致。
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "SKILL.md"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(dir, "SKILL.md"), 0644); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, pack("b.zip")) {
		t.Fatal("同一内容两次打包字节不同")
	}
}

func TestAgentCaseMetaAttachments(t *testing.T) {
	s, _, _ := agentFixture(t)
	dir := filepath.Join(s.store.root, "uploads", "upload-1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "01.png")
	if err := os.WriteFile(path, []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "x.png")
	if err := os.WriteFile(outside, []byte("png"), 0600); err != nil {
		t.Fatal(err)
	}
	if w := agentRequest(t, s, "POST", "/api/agent/cases/c1/meta", map[string]any{"attachments": []Artifact{{ID: "a0", Name: "x.png", Path: outside}}}); w.Code == 200 {
		t.Fatal("上传目录外的附件不应接受")
	}
	if w := agentRequest(t, s, "POST", "/api/agent/cases/c1/meta", map[string]any{"attachments": []Artifact{{ID: "a1", Name: "01.png", Path: path, Kind: "image"}}}); w.Code != 200 {
		t.Fatalf("挂附件 %d: %s", w.Code, w.Body.String())
	}
	c, _ := findCase(s.store.snapshot(), "c1")
	if len(c.Attachments) != 1 || c.Attachments[0].Path != path || c.Prompt != "做一份课件" {
		t.Fatalf("附件或 prompt 不对：%+v", c)
	}
	if w := agentRequest(t, s, "POST", "/api/agent/cases/c1/meta", map[string]any{"name": "新名"}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if c, _ = findCase(s.store.snapshot(), "c1"); len(c.Attachments) != 1 {
		t.Fatal("只改名不应清掉附件")
	}
}

func TestAgentDeleteFailedGeneration(t *testing.T) {
	s, rev, _ := agentFixture(t)
	s.workRoot = t.TempDir()
	dir := filepath.Join(s.workRoot, "run-f1")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.store.update(func(st *State) error {
		st.Runs = append(st.Runs,
			Run{ID: "run-f1", CaseID: "c1", RevisionID: rev.ID, Kind: "generation", Status: "failed", Directory: dir},
			Run{ID: "run-ok", CaseID: "c1", RevisionID: rev.ID, Kind: "generation", Status: "completed"},
			Run{ID: "run-go", CaseID: "c1", RevisionID: rev.ID, Kind: "generation", Status: "running"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"run-ok", "run-go"} {
		if w := agentRequest(t, s, "POST", "/api/agent/runs/"+id+"/delete", nil); w.Code == 200 {
			t.Fatalf("%s 不应能删除", id)
		}
	}
	if w := agentRequest(t, s, "POST", "/api/agent/runs/run-f1/delete", nil); w.Code != 200 {
		t.Fatalf("删除失败运行 %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("失败运行的工作目录应一并删除")
	}
}

func TestAgentDeleteImportWithEvaluations(t *testing.T) {
	s, rev, _ := agentFixture(t)
	s.workRoot = t.TempDir()
	evalDir := filepath.Join(s.workRoot, "evaluations", "eval-x1")
	if err := os.MkdirAll(evalDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := s.store.update(func(st *State) error {
		st.Runs = append(st.Runs, Run{ID: "import-i1", CaseID: "c1", RevisionID: rev.ID, Kind: "import", Status: "completed"})
		st.Evaluations = append(st.Evaluations,
			Evaluation{ID: "eval-x1", RunID: "import-i1", ResultPath: filepath.Join(evalDir, "results.json")},
			Evaluation{ID: "eval-keep", RunID: "run-other"})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if w := agentRequest(t, s, "POST", "/api/agent/runs/import-i1/delete", nil); w.Code == 200 {
		t.Fatal("有裁判结果时默认应拒绝删除")
	}
	if w := agentRequest(t, s, "POST", "/api/agent/runs/import-i1/delete?evaluations=1", nil); w.Code != 200 {
		t.Fatalf("连同裁判结果删除失败 %d: %s", w.Code, w.Body.String())
	}
	st := s.store.snapshot()
	if len(st.Evaluations) != 1 || st.Evaluations[0].ID != "eval-keep" {
		t.Fatalf("只应删掉该运行的裁判结果: %+v", st.Evaluations)
	}
	if _, err := os.Stat(evalDir); !os.IsNotExist(err) {
		t.Fatal("裁判结果目录应一并删除")
	}
}
