package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSyncJudgeFollowsSource(t *testing.T) {
	svc, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	src := t.TempDir()
	write := func(body string) {
		if err := os.WriteFile(filepath.Join(src, "SKILL.md"), []byte("---\nname: ppt-judge\n---\n"+body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("v1")
	j, err := svc.store.capture(src, "ppt-judge", "")
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.store.update(func(st *State) error {
		st.Judges = append(st.Judges, j)
		st.Projects = append(st.Projects, Project{ID: "p1", Name: "PPT", JudgeID: j.ID})
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	if id, err := svc.syncJudge(j.ID); err != nil || id != j.ID || len(svc.store.snapshot().Judges) != 1 {
		t.Fatalf("unchanged source should not register: id=%s err=%v", id, err)
	}

	write("v2")
	id, err := svc.syncJudge(j.ID)
	if err != nil || id == j.ID {
		t.Fatalf("changed source should register a new snapshot: id=%s err=%v", id, err)
	}
	st := svc.store.snapshot()
	if len(st.Judges) != 2 || st.Projects[len(st.Projects)-1].JudgeID != id {
		t.Fatalf("project not repointed: %+v", st.Projects)
	}
	if nj, _ := findRevision(st.Judges, id); nj.ParentID != j.ID || nj.Hash == j.Hash {
		t.Fatalf("new snapshot should chain to the old one with a new hash: %+v", nj)
	}

	write("v1") // 改回旧内容：复用已有快照，不重复登记
	if back, err := svc.syncJudge(id); err != nil || back != j.ID || len(svc.store.snapshot().Judges) != 2 {
		t.Fatalf("reverted source should reuse snapshot: back=%s err=%v n=%d", back, err, len(svc.store.snapshot().Judges))
	}
	if svc.store.snapshot().Projects[len(st.Projects)-1].JudgeID != j.ID {
		t.Fatal("project should point back to the matching snapshot")
	}
}

func TestProtoHubPath(t *testing.T) {
	t.Setenv("SKILL_EVAL_PROTOHUB_ROOT", "/srv/ux-workspace/")
	if p, err := protoHubPath("/srv/ux-workspace/projects/skill-eval/judge-reports/e1"); err != nil || p != "/ux-workspace/projects/skill-eval/judge-reports/e1" {
		t.Fatalf("got %s %v", p, err)
	}
	if _, err := protoHubPath("/tmp/x"); err == nil {
		t.Fatal("paths outside ux-workspace must be rejected")
	}
}

func TestJudgeModelAndWorkRootDirs(t *testing.T) {
	base := Settings{Model: "claude-sonnet-5-5", Executor: "local"}
	if judgeSettings(base).Model != "claude-sonnet-5-5" {
		t.Fatal("empty judgeModel should fall back to model")
	}
	base.JudgeModel = "claude-opus-5-5"
	if got := judgeSettings(base); got.Model != "claude-opus-5-5" || base.Model != "claude-sonnet-5-5" {
		t.Fatalf("judge model should only override the evaluation copy: %+v", got)
	}
	work := t.TempDir()
	svc, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.SetWorkRoot(work); err != nil {
		t.Fatal(err)
	}
	if d := svc.iterationDir("p1", "apply"); d != filepath.Join(work, "iterations", "p1", "apply") {
		t.Fatalf("iteration dir should live under work-root: %s", d)
	}
}

func TestReadResultPrefersAssertionReason(t *testing.T) {
	p := filepath.Join(t.TempDir(), "results.json")
	body := `{"results":{"results":[{"success":true,"gradingResult":{"pass":true,"score":0,"reason":"All assertions passed","componentResults":[{"reason":"{\"decks\":[]}"}]}}]}}`
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := readResult(p)
	if err != nil || r.Reason != `{"decks":[]}` {
		t.Fatalf("judge reason should come from the single assertion: %q %v", r.Reason, err)
	}
}

func TestEvaluationDetailSteps(t *testing.T) {
	work := t.TempDir()
	svc, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.SetWorkRoot(work); err != nil {
		t.Fatal(err)
	}
	if err = svc.store.update(func(st *State) error { st.Evaluations = append(st.Evaluations, Evaluation{ID: "eval-1"}); return nil }); err != nil {
		t.Fatal(err)
	}
	dir := svc.evaluationDir("eval-1")
	sess := filepath.Join(work, ".claude-cfg", "projects", nonAlnum.ReplaceAllString(dir, "-"))
	if err = os.MkdirAll(sess, 0700); err != nil {
		t.Fatal(err)
	}
	read := `{"type":"assistant","timestamp":"2026-11-04T00:00:00Z","message":{"content":[{"type":"tool_use","id":"t1","name":"Read","input":{"file_path":"` + dir + `/.claude/skills/ppt-judge/references/platform.md"}}]}}`
	// 同一个 tool_use 在流式记录里会重复出现，只算一次
	lines := read + "\n" + read + "\n" + `{"type":"assistant","timestamp":"2026-11-04T00:01:30Z","message":{"content":[{"type":"tool_use","id":"t2","name":"WebSearch","input":{"query":"课文原文"}}]}}` + "\n"
	if err = os.WriteFile(filepath.Join(sess, "s.jsonl"), []byte(lines), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := svc.evaluationDetail("eval-1")
	if err != nil || len(d.Steps) != 2 || d.Steps[0].Target != "references/platform.md" || d.Steps[1].Target != "课文原文" || d.DurationMS != 90000 {
		t.Fatalf("got %+v %v", d, err)
	}
}

func TestJudgeFindingsAndBasis(t *testing.T) {
	svc, err := New(t.TempDir(), t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	st := State{
		Runs: []Run{{ID: "r1", CaseID: "c1", Label: "v1"}, {ID: "r2", CaseID: "c2"}},
		Evaluations: []Evaluation{
			{ID: "e-old", RunID: "r1", Status: "completed", CreatedAt: "2026-11-01"},
			{ID: "e-new", RunID: "r1", Status: "completed", CreatedAt: "2026-11-02"},
			{ID: "e-fail", RunID: "r1", Status: "failed", CreatedAt: "2026-11-03"},
			{ID: "e-other", RunID: "r2", Status: "completed", CreatedAt: "2026-11-02"},
		},
	}
	doc := `{"verdict":"能用","fix_first":{"A":["改句式"]},"decks":[{"issues":[{"sev":"中","tag":"前后内容不一致","pages":[6],"text":"句式不一致"},{"sev":"低","tag":"x","text":"小问题"}]}]}`
	for _, id := range []string{"e-old", "e-new", "e-other"} {
		_ = os.MkdirAll(svc.reportDir(id), 0700)
		_ = os.WriteFile(filepath.Join(svc.reportDir(id), "judgement.json"), []byte(doc), 0600)
	}
	f := svc.judgeFindings(st, "c1")
	if len(f) != 1 || f[0].EvaluationID != "e-new" || len(f[0].Issues) != 1 || f[0].FixFirst[0] != "改句式" || f[0].Version != "v1" {
		t.Fatalf("want only the latest completed evaluation of the case, low issues dropped: %+v", f)
	}
	b := checkBasis([]Basis{{Source: "judge", Ref: "e-new", Text: "a"}, {Source: "judge", Ref: "e-made-up", Text: "b"}, {Source: "feedback", Ref: "fb1", Text: "c"}}, []Feedback{{ID: "fb1", RightID: "r9"}}, f)
	if len(b) != 2 || b[0].RunID != "r1" || b[1].RunID != "r9" {
		t.Fatalf("basis must keep only real refs and carry run ids: %+v", b)
	}
}

func TestDimensionJudgement(t *testing.T) {
	text := "场景：教学\n表达与呈现 2 / 4：…\n\n```json\n{\"dimensions\":{\"E\":{\"score\":2,\"reason\":\"主线清楚\"},\"V\":{\"score\":3,\"reason\":\"画面讲究\"}},\"fix_first\":[\"补图\"]}\n```"
	summary, score, pass, ok := dimensionJudgement(text)
	if !ok || score != 2.5/4 || pass || !strings.HasPrefix(summary, "表达 2 · 视觉 3") || !strings.Contains(summary, "1. 补图") {
		t.Fatalf("got %q %v %v %v", summary, score, pass, ok)
	}
	if _, _, _, ok := dimensionJudgement("只有一段文字结论"); ok {
		t.Fatal("非两维格式应当 ok=false")
	}
}
