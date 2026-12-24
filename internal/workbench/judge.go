package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// 裁判 skill 的平台约定（见 ppt-judge/references/platform.md）：
//   - scripts/platform_prepare.sh <评价目录>：模型启动前由平台执行，整理页图、inspect、联系表。模型本身保持只读。
//   - 模型在评分 JSON 的 reason 里交 judgement.json 全文；平台用 scripts/build_canvas.py 落盘、算总分、出 canvas。
// 没有这两个脚本的裁判按原样运行；交回的是两维评分（ppt-ev-judge 的 dimensions.E/V）时，平台读出分数和理由。

const judgePrepareScript = "scripts/platform_prepare.sh"
const judgeReportScript = "scripts/build_canvas.py"

// evaluationDir 评价目录放在 work-root 下：裁判是独立会话，放在 Projects 下会加载个人 CLAUDE.md 与记忆。
func (s *Service) evaluationDir(id string) string {
	if s.workRoot != "" {
		return filepath.Join(s.workRoot, "evaluations", id)
	}
	return filepath.Join(s.store.root, "evaluations", id)
}

// iterationDir 提案的分析 / 修改阶段同理放在 work-root 下。
func (s *Service) iterationDir(id, phase string) string {
	if s.workRoot != "" {
		return filepath.Join(s.workRoot, "iterations", id, phase)
	}
	return filepath.Join(s.store.root, "iterations", id, phase)
}

// judgeSettings 返回评价用的设置：裁判单独配了模型就换上，其余沿用。
func judgeSettings(st Settings) Settings {
	if m := strings.TrimSpace(st.JudgeModel); m != "" {
		st.Model = m
	}
	return st
}

// reportDir 是给 ProtoHub 打开的报告副本，必须在 ux-workspace 下且不在 .data 里。
func (s *Service) reportDir(id string) string { return filepath.Join(s.root, "judge-reports", id) }

// syncJudge 源目录变了就登记新快照，并把引用旧快照的项目切过去。旧评价仍记着各自的 judgeHash。
func (s *Service) syncJudge(judgeID string) (string, error) {
	st := s.store.snapshot()
	j, err := findRevision(st.Judges, judgeID)
	if err != nil || j.Source == "" {
		return judgeID, err
	}
	if _, statErr := os.Stat(filepath.Join(j.Source, "SKILL.md")); statErr != nil {
		return judgeID, nil // 源目录已不存在，继续用冻结快照
	}
	h, err := hashDirectory(j.Source)
	if err != nil || h == j.Hash {
		return judgeID, err
	}
	for _, other := range st.Judges { // 已有同内容快照（例如来回改过）就直接复用
		if other.Source == j.Source && other.Hash == h {
			return other.ID, s.repointJudge(judgeID, other.ID)
		}
	}
	name := strings.TrimSpace(strings.Split(j.Name, " @")[0]) + " @" + time.Now().Format("01-02 15:04")
	rev, err := s.store.capture(j.Source, name, j.ID)
	if err != nil {
		return judgeID, err
	}
	if err = s.store.update(func(st *State) error { st.Judges = append(st.Judges, rev); return nil }); err != nil {
		return judgeID, err
	}
	return rev.ID, s.repointJudge(judgeID, rev.ID)
}

func (s *Service) repointJudge(from, to string) error {
	return s.store.update(func(st *State) error {
		for i := range st.Projects {
			if st.Projects[i].JudgeID == from {
				st.Projects[i].JudgeID = to
			}
		}
		if st.Settings.JudgeID == from {
			st.Settings.JudgeID = to
		}
		return nil
	})
}

func judgeSkillDir(dir, skillName string) string {
	return filepath.Join(dir, ".claude", "skills", skillName)
}

// runJudgePrepare 执行冻结快照里的预处理脚本（快照 hash 已在 prepareSkill 校验）。
func runJudgePrepare(ctx context.Context, dir, skillName string) error {
	script := filepath.Join(judgeSkillDir(dir, skillName), judgePrepareScript)
	if _, err := os.Stat(script); err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := runProcessEnv(ctx, os.Environ(), dir, filepath.Join(dir, "prepare.log"), "/bin/bash", script, dir); err != nil {
		b, _ := os.ReadFile(filepath.Join(dir, "prepare.log"))
		return fmt.Errorf("裁判预处理失败：%v %s", err, strings.TrimSpace(string(b)))
	}
	return nil
}

type judgementDoc struct {
	Scene struct {
		Type string `json:"type"`
	} `json:"scene"`
	Decks []struct {
		ID     string         `json:"id"`
		Scores map[string]int `json:"scores"`
	} `json:"decks"`
	Verdict  string              `json:"verdict"`
	FixFirst map[string][]string `json:"fix_first"`
}

// dimensionJudgement 读两维评分：允许前面有三行可读结论，取最后一个 JSON 对象里的 dimensions.E/V。
// 分数 = 两维均分 / 4，均分 ≥ 3 算可用。不是这种格式时 ok=false。
func dimensionJudgement(reason string) (summary string, score float64, pass bool, ok bool) {
	raw := strings.TrimSpace(reason)
	if i := strings.LastIndex(raw, "```json"); i >= 0 {
		raw = raw[i+len("```json"):]
	}
	if i, k := strings.Index(raw, "{"), strings.LastIndex(raw, "}"); i >= 0 && k > i {
		raw = raw[i : k+1]
	}
	var doc struct {
		Dimensions map[string]struct {
			Score  *float64 `json:"score"`
			Reason string   `json:"reason"`
		} `json:"dimensions"`
		FixFirst []string `json:"fix_first"`
	}
	if json.Unmarshal([]byte(raw), &doc) != nil {
		return "", 0, false, false
	}
	e, v := doc.Dimensions["E"], doc.Dimensions["V"]
	if e.Score == nil || v.Score == nil {
		return "", 0, false, false
	}
	avg := (*e.Score + *v.Score) / 2
	lines := []string{fmt.Sprintf("表达 %g · 视觉 %g ｜ 均分 %.1f / 4", *e.Score, *v.Score, avg)}
	if e.Reason != "" {
		lines = append(lines, "", "表达："+e.Reason)
	}
	if v.Reason != "" {
		lines = append(lines, "", "视觉："+v.Reason)
	}
	if len(doc.FixFirst) > 0 {
		lines = append(lines, "", "先改：")
		for i, f := range doc.FixFirst {
			lines = append(lines, fmt.Sprintf("%d. %s", i+1, f))
		}
	}
	return strings.Join(lines, "\n"), avg / 4, avg >= 3, true
}

// finishJudgement 把模型交回的 judgement 落盘、生成报告，返回给页面看的摘要、0–1 分数、是否可用（≥3 分）和报告路径。
// reason 不是 judgement（老式裁判）时 ok=false，调用方保留原 reason。
func (s *Service) finishJudgement(dir, skillName, evalID, reason string) (summary string, score float64, pass bool, report string, ok bool, err error) {
	builder := filepath.Join(judgeSkillDir(dir, skillName), judgeReportScript)
	if _, statErr := os.Stat(builder); statErr != nil {
		summary, score, pass, ok = dimensionJudgement(reason)
		return summary, score, pass, "", ok, nil
	}
	raw := strings.TrimSpace(reason)
	if i, k := strings.Index(raw, "{"), strings.LastIndex(raw, "}"); i >= 0 && k > i {
		raw = raw[i : k+1]
	}
	var obj map[string]any
	if json.Unmarshal([]byte(raw), &obj) != nil || obj["decks"] == nil {
		return "", 0, false, "", false, errors.New("裁判没有按约定交回 judgement JSON，原文保留在评价记录里")
	}
	out := s.reportDir(evalID)
	if err = os.MkdirAll(out, 0700); err != nil {
		return
	}
	// 报告需要的页图和联系表复制一份到 ProtoHub 可见的目录。
	for _, rel := range []string{"slides", "sheet-A.jpg", "inspect-A.json"} {
		if _, e := os.Stat(filepath.Join(dir, rel)); e == nil {
			if e = copyTree(filepath.Join(dir, rel), filepath.Join(out, rel)); e != nil {
				return "", 0, false, "", false, e
			}
		}
	}
	// 团队服务器上没有 ProtoHub：报告照样生成在 judge-reports/ 下，只是没有可打开的 ProtoHub 路径。
	base, baseErr := protoHubPath(out)
	if baseErr == nil {
		obj["base"] = base
	}
	b, _ := json.MarshalIndent(obj, "", "  ")
	if err = os.WriteFile(filepath.Join(out, "judgement.json"), b, 0600); err != nil {
		return
	}
	py := firstNonEmpty(os.Getenv("SKILL_EVAL_PYTHON"), "python3")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err = runProcessEnv(ctx, os.Environ(), out, filepath.Join(dir, "report.log"), py, "-E", builder, filepath.Join(out, "judgement.json"), filepath.Join(out, "report.canvas"), "--scores", filepath.Join(out, "scores.json")); err != nil {
		lb, _ := os.ReadFile(filepath.Join(dir, "report.log"))
		return "", 0, false, "", false, fmt.Errorf("报告生成失败：%v %s", err, strings.TrimSpace(string(lb)))
	}
	var totals map[string]float64
	sb, err := os.ReadFile(filepath.Join(out, "scores.json"))
	if err == nil {
		err = json.Unmarshal(sb, &totals)
	}
	if err != nil {
		return
	}
	var doc judgementDoc
	_ = json.Unmarshal(b, &doc)
	lines := []string{}
	for _, d := range doc.Decks {
		t := totals[d.ID]
		score, pass = t/4, t >= 3
		lines = append(lines, fmt.Sprintf("内容 %d · 表达 %d · 视觉 %d ｜ 总分 %.2f / 4（%s）", d.Scores["C"], d.Scores["E"], d.Scores["V"], t, doc.Scene.Type))
		if fx := doc.FixFirst[d.ID]; len(fx) > 0 {
			lines = append(lines, doc.Verdict, "", "先改：")
			for i, f := range fx {
				lines = append(lines, fmt.Sprintf("%d. %s", i+1, f))
			}
		}
		break // 平台每次只评一份
	}
	if base != "" {
		report = filepath.Join(base, "report.canvas")
	}
	return strings.Join(lines, "\n"), score, pass, report, true, nil
}

// refinishEvaluation 用已有 results.json 重新收卷（收卷或出报告环节出错修好后用），不再调用模型。
func (s *Service) refinishEvaluation(id string) (Evaluation, error) {
	st := s.store.snapshot()
	var e Evaluation
	for _, v := range st.Evaluations {
		if v.ID == id {
			e = v
		}
	}
	if e.ID == "" {
		return e, errors.New("评价不存在")
	}
	if e.Status != "failed" {
		return e, errors.New("只有失败的评价可以重新收卷")
	}
	j, err := findRevision(st.Judges, e.JudgeID)
	if err != nil {
		return e, err
	}
	dir := s.evaluationDir(e.ID)
	result, err := readResult(filepath.Join(dir, "results.json"))
	if err != nil {
		return e, err
	}
	if result.Error != "" {
		return e, errors.New("引擎本身报错，需要重新评价：" + result.Error)
	}
	summary, score, pass, report, ok, err := s.finishJudgement(dir, j.SkillName, e.ID, result.Reason)
	if err != nil {
		return e, err
	}
	if !ok {
		return e, errors.New("该裁判没有平台收卷约定")
	}
	err = s.store.update(func(st *State) error {
		for i := range st.Evaluations {
			if st.Evaluations[i].ID == id {
				v := &st.Evaluations[i]
				v.Status, v.Error, v.Reason, v.Report, v.Score, v.Pass = "completed", "", summary, report, &score, &pass
				e = *v
			}
		}
		return nil
	})
	return e, err
}

// protoHubPath 把本机路径换成 ProtoHub 路径（/ux-workspace/ 开头），canvas 里的图片靠它定位。
func protoHubPath(p string) (string, error) {
	root := os.Getenv("SKILL_EVAL_PROTOHUB_ROOT") // 工作区绝对路径，以 / 结尾；不用 ProtoHub 可不设
	if root == "" || !strings.HasPrefix(p, root) {
		return "", errors.New("报告目录不在 ux-workspace 下，ProtoHub 打不开：" + p)
	}
	return "/ux-workspace/" + strings.TrimPrefix(p, root), nil
}

func copyTree(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return copyArtifact(src, dst)
	}
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		return copyArtifact(p, filepath.Join(dst, rel))
	})
}
