package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gorilla/mux"
)

// 人工取证包（2.0-corrected，须人工审阅）和豆包桥接 trace 导出（schema 1.0.0，按原 turn 自动核验）是两种协议。
const traceSchema = "1.0.0"

type traceManifest struct {
	Schema     string            `json:"schema_version"`
	Task       string            `json:"task_id"`
	CID        string            `json:"conversation_id"`
	SID        string            `json:"session_id"`
	Operation  string            `json:"operation_id"`
	Missing    []string          `json:"missing_fields"`
	Redactions []struct {
		Count int `json:"count"`
	} `json:"redactions"`
	FileHashes map[string]string `json:"file_hashes"`
	Source     struct {
		Records int `json:"total_records_in_turn"`
	} `json:"source"`
}

type forensicManifest struct {
	Version string `json:"manifest_version"`
	Target  struct {
		Task      string `json:"original_task_id"`
		CID       string `json:"conversation_id_cid"`
		SID       string `json:"session_id_sid"`
		Operation string `json:"operation_id"`
		Skill     string `json:"target_skill_name"`
	} `json:"target_identity"`
	Boundary struct {
		Count    int    `json:"target_turn_record_count"`
		Range    string `json:"target_turn_line_range"`
		Excluded bool   `json:"excluded_turn_body_included"`
	} `json:"turn_boundary"`
	Files []struct {
		Path string `json:"path"`
		Hash string `json:"sha256"`
	} `json:"files"`
}

func (s *Service) agentEvidence(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Directory string `json:"directory"`
		Reviewed  bool   `json:"reviewed"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	run, err := s.attachEvidence(mux.Vars(r)["id"], b.Directory, b.Reviewed)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, run)
}

func verifyForensic(files map[string][]byte, m forensicManifest, run Run, a agentAdaptation) (int, error) {
	fail := func() (int, error) { return 0, errors.New("取证包身份、原 turn 或工具返回不匹配") }
	phase := run.Phases["generate"]
	if m.Version != "2.0-corrected" || m.Target.Task == "" || m.Target.Task != phase.TaskID || m.Target.CID != phase.ConversationID || m.Target.SID == "" || m.Target.Operation == "" || m.Target.Skill != a.ExpectedSkillName || m.Boundary.Excluded || m.Boundary.Count < 1 || m.Boundary.Range != fmt.Sprintf("1-%d", m.Boundary.Count) {
		return fail()
	}
	var job struct {
		ID        string `json:"job_id"`
		Operation string `json:"operation_id"`
		CID       string `json:"conversation_id"`
		SID       string `json:"session_id"`
		Kind      string `json:"task_kind"`
	}
	if json.Unmarshal(files["bindings/worker-job-"+m.Target.Task+".json"], &job) != nil || job.ID != m.Target.Task || job.Operation != m.Target.Operation || job.CID != m.Target.CID || job.SID != m.Target.SID || job.Kind != "create" {
		return fail()
	}
	operationOK := false
	for name, raw := range files {
		if !strings.HasPrefix(name, "bindings/api-operation-") {
			continue
		}
		var op struct {
			ID     string `json:"id"`
			Result string `json:"result"`
		}
		var result struct {
			CID string `json:"conversation_id"`
			SID string `json:"session_id"`
		}
		if json.Unmarshal(raw, &op) == nil && json.Unmarshal([]byte(op.Result), &result) == nil && op.ID == m.Target.Operation && result.CID == m.Target.CID && result.SID == m.Target.SID {
			operationOK = true
		}
	}
	if !operationOK {
		return fail()
	}
	var trajectory []byte
	for name, raw := range files {
		if strings.HasPrefix(name, "trajectory/") && strings.HasSuffix(name, ".jsonl") {
			if trajectory != nil {
				return fail()
			}
			trajectory = raw
		}
	}
	lines := bytes.Split(bytes.TrimSpace(trajectory), []byte("\n"))
	if len(lines) != m.Boundary.Count {
		return fail()
	}
	type call struct {
		ID       string `json:"id"`
		Function struct {
			Name string          `json:"name"`
			Args json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	calls := map[string]call{}
	results := map[string]string{}
	for _, line := range lines {
		var row struct {
			Role    string `json:"role"`
			Content string `json:"content"`
			Calls   []call `json:"tool_calls"`
			ID      string `json:"tool_call_id"`
		}
		if json.Unmarshal(line, &row) != nil || (row.Role != "assistant" && row.Role != "tool") {
			return fail()
		}
		for _, c := range row.Calls {
			if c.ID == "" {
				return fail()
			}
			if _, ok := calls[c.ID]; ok {
				return fail()
			}
			calls[c.ID] = c
		}
		if row.Role == "tool" {
			if _, ok := calls[row.ID]; !ok {
				return fail()
			}
			if _, ok := results[row.ID]; ok {
				return fail()
			}
			results[row.ID] = row.Content
		}
	}
	if len(calls) == 0 || len(calls) != len(results) {
		return fail()
	}
	read, executed := false, false
	for id, c := range calls {
		var args struct {
			Path    string `json:"file_path"`
			Command string `json:"command"`
		}
		raw := c.Function.Args
		var text string
		if json.Unmarshal(raw, &text) == nil {
			raw = []byte(text)
		}
		if json.Unmarshal(raw, &args) != nil {
			return fail()
		}
		suffix := "/DoubaoWork/skills/" + m.Target.Skill
		if c.Function.Name == "Read" && strings.HasSuffix(args.Path, suffix+"/SKILL.md") && strings.Contains(results[id], "name: "+m.Target.Skill) {
			read = true
		}
		if c.Function.Name == "Bash" && strings.Contains(args.Command, suffix+"/scripts/multiagent_sync.py export ") && strings.Contains(results[id], "exited with code 0.") && strings.Contains(results[id], `"ok": true`) {
			executed = true
		}
	}
	if !read || !executed {
		return fail()
	}
	return len(calls), nil
}

// verifyTrace 核对 trace 导出与本次生成的绑定、原 turn 工具调用逐 ID 配对，并要求原 turn 实际读取了目标 SKILL.md。
func verifyTrace(files map[string][]byte, m traceManifest, run Run, a agentAdaptation) (calls, skillCalls int, err error) {
	fail := func(why string) (int, int, error) { return 0, 0, errors.New("trace 导出不匹配：" + why) }
	phase := run.Phases["generate"]
	if m.Task == "" || m.Task != phase.TaskID || m.CID != phase.ConversationID || m.SID == "" || m.Operation == "" {
		return fail("原生成 task 或会话")
	}
	var binding struct {
		Task      string `json:"task_id"`
		CID       string `json:"conversation_id"`
		SID       string `json:"session_id"`
		Operation string `json:"operation_id"`
		Kind      string `json:"task_kind"`
		Worker    *struct {
			Job       string `json:"job_id"`
			Operation string `json:"operation_id"`
			CID       string `json:"conversation_id"`
			SID       string `json:"session_id"`
		} `json:"worker_record"`
	}
	if json.Unmarshal(files["binding_evidence.json"], &binding) != nil || binding.Worker == nil {
		return fail("缺少绑定证据")
	}
	w := binding.Worker
	if binding.Task != m.Task || binding.CID != m.CID || binding.SID != m.SID || binding.Operation != m.Operation || binding.Kind != "create" ||
		w.Job != m.Task || w.Operation != m.Operation || w.CID != m.CID || w.SID != m.SID {
		return fail("task / operation / 会话绑定")
	}
	lines := bytes.Split(bytes.TrimSpace(files["trajectory_turn.jsonl"]), []byte("\n"))
	if len(lines) == 0 || len(lines) != m.Source.Records {
		return fail("原 turn 记录数")
	}
	type call struct {
		ID       string `json:"id"`
		Function struct {
			Name string          `json:"name"`
			Args json.RawMessage `json:"arguments"`
		} `json:"function"`
	}
	all := map[string]call{}
	results := map[string]string{}
	for _, line := range lines {
		var row struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
			Calls   []call          `json:"tool_calls"`
			ID      string          `json:"tool_call_id"`
		}
		if json.Unmarshal(line, &row) != nil || (row.Role != "assistant" && row.Role != "tool") {
			return fail("轨迹记录格式")
		}
		for _, c := range row.Calls {
			if _, dup := all[c.ID]; c.ID == "" || dup {
				return fail("工具调用 ID")
			}
			all[c.ID] = c
		}
		if row.Role == "tool" {
			if _, ok := all[row.ID]; !ok {
				return fail("工具返回没有对应调用")
			}
			if _, dup := results[row.ID]; dup {
				return fail("工具返回重复")
			}
			var text string
			if json.Unmarshal(row.Content, &text) != nil {
				text = string(row.Content)
			}
			results[row.ID] = text
		}
	}
	if len(all) == 0 || len(all) != len(results) {
		return fail("工具调用与返回未逐一配对")
	}
	dir := "/DoubaoWork/skills/" + a.ExpectedSkillName + "/"
	read := false
	for id, c := range all {
		args := c.Function.Args
		var text string
		if json.Unmarshal(args, &text) == nil {
			args = []byte(text)
		}
		if strings.Contains(string(args), dir) {
			skillCalls++
		}
		var path struct {
			Path string `json:"file_path"`
		}
		if c.Function.Name == "Read" && json.Unmarshal(args, &path) == nil && strings.HasSuffix(path.Path, dir+"SKILL.md") && strings.Contains(results[id], "name: "+a.ExpectedSkillName) {
			read = true
		}
	}
	if !read {
		return fail("原 turn 没有读取目标 SKILL.md")
	}
	return len(all), skillCalls, nil
}

func (s *Service) attachEvidence(runID, directory string, reviewed bool) (Run, error) {
	var result Run
	err := s.store.update(func(st *State) error {
		run, err := findRun(*st, runID)
		if err != nil {
			return err
		}
		if !agentFinished(run) {
			return errors.New("先导入原始产物")
		}
		dir, err := s.agentRunDir(run)
		if err != nil {
			return err
		}
		var a agentAdaptation
		raw, err := os.ReadFile(filepath.Join(dir, "adaptation.json"))
		if err != nil {
			return err
		}
		if err = json.Unmarshal(raw, &a); err != nil {
			return err
		}
		read := func(name string) ([]byte, error) {
			path, err := safePath(directory, filepath.Join(directory, name))
			if err != nil {
				return nil, err
			}
			info, err := os.Stat(path)
			if err != nil {
				return nil, err
			}
			if !info.Mode().IsRegular() || info.Size() > 16<<20 {
				return nil, errors.New("证据文件超限或不是普通文件")
			}
			return os.ReadFile(path)
		}
		if !filepath.IsAbs(directory) {
			return errors.New("证据目录须为绝对路径")
		}
		manifest, err := read("manifest.json")
		if err != nil {
			return err
		}
		var m forensicManifest
		var tm traceManifest
		if err = json.Unmarshal(manifest, &m); err != nil {
			return err
		}
		type listed struct{ Path, Hash string }
		var list []listed
		isTrace := json.Unmarshal(manifest, &tm) == nil && tm.Schema == traceSchema
		if isTrace {
			for p, h := range tm.FileHashes {
				list = append(list, listed{p, strings.TrimPrefix(h, "sha256:")})
			}
		} else {
			if !reviewed {
				return errors.New("先审阅原 turn 绑定、工具返回和缺失项，再确认归档")
			}
			for _, f := range m.Files {
				list = append(list, listed{f.Path, f.Hash})
			}
		}
		if len(list) < 1 || len(list) > 64 {
			return errors.New("证据文件数量无效")
		}
		files := map[string][]byte{"manifest.json": manifest}
		total := len(manifest)
		for _, f := range list {
			if f.Path == "" || filepath.IsAbs(f.Path) || filepath.Clean(f.Path) != f.Path || strings.Contains(f.Path, "\\") {
				return errors.New("证据路径无效")
			}
			if _, ok := files[f.Path]; ok {
				return errors.New("证据路径重复")
			}
			data, err := read(f.Path)
			if err != nil {
				return err
			}
			if sum(data) != f.Hash {
				return errors.New("证据 hash 不匹配：" + f.Path)
			}
			total += len(data)
			if total > 64<<20 {
				return errors.New("证据总大小超限")
			}
			files[f.Path] = data
		}
		var checks []Check
		if isTrace {
			count, skillCalls, err := verifyTrace(files, tm, run, a)
			if err != nil {
				return err
			}
			redacted := 0
			for _, r := range tm.Redactions {
				redacted += r.Count
			}
			missing := "无"
			if len(tm.Missing) > 0 {
				missing = strings.Join(tm.Missing, "、")
			}
			checks = []Check{
				{Name: "Skill 加载证据", Status: "recorded", Detail: "原 turn 的 Read 参数与返回确认读取目标 SKILL.md；未观测当时的文件 hash，不声明与冻结版本逐字相同"},
				{Name: "Skill 调用", Status: "pass", Detail: fmt.Sprintf("豆包 trace 导出自动核验：%d 个工具调用与返回逐 ID 配对，其中 %d 个指向目标 skill 目录；原 job、operation、会话绑定本次生成", count, skillCalls)},
				{Name: "原始轨迹完整性", Status: "recorded", Detail: fmt.Sprintf("trace schema %s，文件 hash 匹配，%d 条记录。缺失：%s；脱敏 %d 处，非字节原件", tm.Schema, tm.Source.Records, missing, redacted)},
			}
		} else {
			count, err := verifyForensic(files, m, run, a)
			if err != nil {
				return err
			}
			checks = []Check{
				{Name: "Skill 加载证据", Status: "recorded", Detail: "原 turn Read 参数与返回确认读取目标 SKILL.md；历史文件 hash 未观测，不声明与冻结版本逐字相同"},
				{Name: "Skill 调用", Status: "pass", Detail: fmt.Sprintf("已审阅原始轨迹：%d 个工具调用与返回逐 ID 配对；确认目标 skill 读取及该目录导出脚本成功执行。原 job 和 API operation 绑定 generation task/CID/SID", count)},
				{Name: "原始轨迹完整性", Status: "recorded", Detail: "人工取证 schema 2.0-corrected；文件 hash 匹配。缺逐条时间、首 user 消息、历史 skill hash；72 秒时间差原因未知。客户端完成事件不作为生成结束时间；生成耗时不变"},
			}
		}
		// 调用验收以原轨迹确认目标 skill 名称为准；历史 hash 缺失仅作说明。
		run.Status = "completed"
		final := filepath.Join(dir, "forensic-"+sum(manifest)[:16])
		for _, art := range run.Artifacts {
			if art.Path == filepath.Join(final, "manifest.json") {
				for i := range st.Runs {
					if st.Runs[i].ID == runID {
						st.Runs[i] = run
					}
				}
				result = run
				return nil
			}
		}
		stage, err := os.MkdirTemp(dir, ".forensic-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		for name, data := range files {
			path := filepath.Join(stage, name)
			if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				return err
			}
			if err = os.WriteFile(path, data, 0600); err != nil {
				return err
			}
		}
		if _, err = os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
			return errors.New("证据目录已存在但未入库，请核对")
		}
		if err = os.Rename(stage, final); err != nil {
			return err
		}
		for name := range files {
			art, err := artifact(filepath.Join(final, name), "file")
			if err != nil {
				return err
			}
			run.Artifacts = append(run.Artifacts, art)
		}
		for _, check := range checks {
			found := false
			for i := range run.Checks {
				if run.Checks[i].Name == check.Name {
					run.Checks[i] = check
					found = true
				}
			}
			if !found {
				run.Checks = append(run.Checks, check)
			}
		}
		for i := range st.Runs {
			if st.Runs[i].ID == runID {
				st.Runs[i] = run
				result = run
				return nil
			}
		}
		return errors.New("运行不存在")
	})
	return result, err
}
