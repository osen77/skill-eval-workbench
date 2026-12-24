package workbench

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 评价详情：完整 judgement（报告目录里的 judgement.json）+ 裁判会话的执行过程，供页面展开查看。
// 执行过程只列工具和对象（读了哪个文件、搜了什么），不返回模型的思考或文件内容。

type judgeStep struct {
	Tool   string `json:"tool"`
	Target string `json:"target"`
}

type evaluationDetail struct {
	Judgement  json.RawMessage `json:"judgement,omitempty"`
	Steps      []judgeStep     `json:"steps"`
	DurationMS int64           `json:"durationMs,omitempty"`
	InputTok   int64           `json:"inputTokens,omitempty"`
	OutputTok  int64           `json:"outputTokens,omitempty"`
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

func (s *Service) evaluationDetail(id string) (evaluationDetail, error) {
	d := evaluationDetail{Steps: []judgeStep{}}
	found := false
	for _, e := range s.store.snapshot().Evaluations {
		found = found || e.ID == id
	}
	if !found {
		return d, errors.New("评价不存在")
	}
	if b, err := os.ReadFile(filepath.Join(s.reportDir(id), "judgement.json")); err == nil && json.Valid(b) {
		d.Judgement = b
	}
	dir := s.evaluationDir(id)
	if b, err := os.ReadFile(filepath.Join(dir, "results.json")); err == nil {
		var r struct {
			Results struct {
				Results []struct {
					Grading struct {
						Tokens struct {
							Prompt     int64 `json:"prompt"`
							Completion int64 `json:"completion"`
						} `json:"tokensUsed"`
					} `json:"gradingResult"`
				} `json:"results"`
			} `json:"results"`
		}
		if json.Unmarshal(b, &r) == nil && len(r.Results.Results) == 1 {
			d.InputTok, d.OutputTok = r.Results.Results[0].Grading.Tokens.Prompt, r.Results.Results[0].Grading.Tokens.Completion
		}
	}
	if s.workRoot == "" {
		return d, nil
	}
	// Claude Code 把会话记在 <config>/projects/<cwd 非字母数字换成 -> 下。
	files, _ := filepath.Glob(filepath.Join(s.workRoot, ".claude-cfg", "projects", nonAlnum.ReplaceAllString(dir, "-"), "*.jsonl"))
	sort.Strings(files)
	for _, f := range files {
		steps, ms := judgeSteps(f, dir)
		d.Steps = append(d.Steps, steps...)
		d.DurationMS += ms
	}
	return d, nil
}

func judgeSteps(path, dir string) ([]judgeStep, int64) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0
	}
	defer f.Close()
	steps := []judgeStep{}
	seen := map[string]bool{}
	var first, last time.Time
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var m struct {
			Type      string `json:"type"`
			Timestamp string `json:"timestamp"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue
		}
		if t, e := time.Parse(time.RFC3339Nano, m.Timestamp); e == nil {
			if first.IsZero() {
				first = t
			}
			last = t
		}
		if m.Type != "assistant" {
			continue
		}
		var blocks []struct {
			Type  string         `json:"type"`
			ID    string         `json:"id"`
			Name  string         `json:"name"`
			Input map[string]any `json:"input"`
		}
		if json.Unmarshal(m.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			if b.Type != "tool_use" || seen[b.ID] {
				continue
			}
			seen[b.ID] = true
			steps = append(steps, judgeStep{Tool: b.Name, Target: stepTarget(b.Name, b.Input, dir)})
		}
	}
	var ms int64
	if !first.IsZero() {
		ms = last.Sub(first).Milliseconds()
	}
	return steps, ms
}

func stepTarget(tool string, in map[string]any, dir string) string {
	str := func(k string) string { v, _ := in[k].(string); return v }
	switch tool {
	case "Read", "Write", "Edit":
		p := strings.TrimPrefix(strings.TrimPrefix(str("file_path"), dir), "/")
		if i := strings.Index(p, ".claude/skills/"); i >= 0 { // 裁判 skill 自己的文件只留 skill 内路径
			if parts := strings.SplitN(p[i+len(".claude/skills/"):], "/", 2); len(parts) == 2 {
				p = parts[1]
			}
		}
		return p
	case "WebSearch":
		return str("query")
	case "WebFetch":
		return str("url")
	case "Glob", "Grep":
		return str("pattern")
	case "Skill":
		return str("skill")
	case "Bash":
		return str("description")
	}
	return ""
}
