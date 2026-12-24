package workbench

import "testing"

func TestBackfillDoubaoModel(t *testing.T) {
	gen := map[string]agentReceipt{"generate": {Phase: "generate", Status: "generated"}}
	run := Run{Kind: "doubao", Model: "未知", Phases: gen}
	backfillDoubaoModel(&run, Settings{})
	if run.Model != "doubao-2.1-lite（默认兜底）" {
		t.Fatalf("默认兜底：%q", run.Model)
	}
	run = Run{Kind: "doubao", Model: "未知", Phases: gen}
	backfillDoubaoModel(&run, Settings{DoubaoModel: "seed-lite-7b"})
	if run.Model != "seed-lite-7b（默认兜底）" {
		t.Fatalf("设置覆盖：%q", run.Model)
	}
	// 桥接回报过模型、生成未完成、非豆包运行，都不改。
	reported := Run{Kind: "doubao", Model: "seed-lite-7b（客户端选择）", Phases: gen}
	failed := Run{Kind: "doubao", Model: "未知", Phases: map[string]agentReceipt{"generate": {Phase: "generate", Status: "failed"}}}
	local := Run{Kind: "local", Model: "未知", Phases: gen}
	for _, r := range []*Run{&reported, &failed, &local} {
		before := r.Model
		backfillDoubaoModel(r, Settings{})
		if r.Model != before {
			t.Fatalf("不该改：%q → %q", before, r.Model)
		}
	}
}
