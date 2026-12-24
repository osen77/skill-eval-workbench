package workbench

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// RegisterAgentRoutes registers relative to the existing /api subrouter. These
// endpoints only prepare files and record local results; they never dispatch work.
func (s *Service) RegisterAgentRoutes(api *mux.Router) {
	api.HandleFunc("/agent/doubao/prepare", s.agentDoubaoPrepare).Methods("POST")
	api.HandleFunc("/agent/runs/{id}", s.agentGetRun).Methods("GET")
	api.HandleFunc("/agent/runs/{id}/screenshots", s.agentScreenshots).Methods("POST")
	api.HandleFunc("/agent/runs/{id}/evidence", s.agentEvidence).Methods("POST")
	api.HandleFunc("/agent/runs/{id}/import", s.agentImportRun).Methods("POST")
	api.HandleFunc("/agent/runs/{id}/status", s.agentRunStatus).Methods("POST")
	api.HandleFunc("/agent/import-local", s.agentImportLocal).Methods("POST")
	api.HandleFunc("/agent/runs/{id}/meta", s.agentImportMeta).Methods("POST")
	api.HandleFunc("/agent/revisions/{id}/meta", s.agentRevisionMeta).Methods("POST")
	api.HandleFunc("/agent/revisions/{id}/delete", s.agentDeleteRevision).Methods("POST")
	api.HandleFunc("/agent/revisions/{id}/redact", s.agentRedactRevision).Methods("POST")
	api.HandleFunc("/agent/revisions-placeholder", s.agentPlaceholderRevision).Methods("POST")
	api.HandleFunc("/agent/cases/{id}/move", s.agentMoveCase).Methods("POST")
	api.HandleFunc("/agent/cases/{id}/meta", s.agentCaseMeta).Methods("POST")
	api.HandleFunc("/agent/runs/{id}/delete", s.agentDeleteImport).Methods("POST")
	api.HandleFunc("/agent/runs/{id}/recollect", s.agentRecollect).Methods("POST")
	api.HandleFunc("/agent/inbox", s.agentInbox).Methods("GET")
	api.HandleFunc("/agent/feedback/{id}/ack", s.agentAckFeedback).Methods("POST")
}

type agentAdaptation struct {
	Protocol           int    `json:"protocol"`
	ZipSHA256          string `json:"zipSha256"`
	RevisionID         string `json:"revisionId"`
	LogicalVersionHash string `json:"logicalVersionHash"`
	AdaptedHash        string `json:"adaptedHash"`
	SkillMDSha256      string `json:"skillMdSha256"`
	ExpectedSkillName  string `json:"expectedSkillName"`
	VersionDir         string `json:"versionDir"`
	TargetDir          string `json:"targetDir"`
}

type agentPreparation struct {
	Case         Case            `json:"case"`
	Run          Run             `json:"run"`
	ZipPath      string          `json:"zipPath"`
	Instructions string          `json:"instructions"`
	Adaptation   agentAdaptation `json:"adaptation"`
}

func (s *Service) agentGetRun(w http.ResponseWriter, r *http.Request) {
	run, err := findRun(s.store.snapshot(), mux.Vars(r)["id"])
	if err != nil {
		bad(w, err)
		return
	}
	dir, err := s.agentRunDir(run)
	if err != nil {
		bad(w, err)
		return
	}
	var adaptation agentAdaptation
	path, err := safePath(dir, filepath.Join(dir, "adaptation.json"))
	if err != nil {
		bad(w, err)
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		bad(w, err)
		return
	}
	if err = json.Unmarshal(raw, &adaptation); err != nil {
		bad(w, err)
		return
	}
	path, err = safePath(dir, filepath.Join(dir, "instructions.txt"))
	if err != nil {
		bad(w, err)
		return
	}
	instructions, err := os.ReadFile(path)
	if err != nil {
		bad(w, err)
		return
	}
	zipPath, err := safePath(dir, filepath.Join(dir, "skill.zip"))
	if err != nil {
		bad(w, err)
		return
	}
	var c Case
	caseBytes, err := os.ReadFile(filepath.Join(dir, "case.json"))
	if err != nil || json.Unmarshal(caseBytes, &c) != nil {
		bad(w, errors.New("案例快照无法读取"))
		return
	}
	reply(w, 200, agentPreparation{Case: c, Run: run, ZipPath: zipPath, Instructions: string(instructions), Adaptation: adaptation})
}

var agentDirName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,119}$`)
var agentNameChars = regexp.MustCompile(`[^a-z0-9-]+`)

func agentVersionDir(rev Revision) string {
	if rev.ParentID == "" {
		base := filepath.Base(rev.Source)
		if agentDirName.MatchString(base) {
			return base
		}
	}
	return rev.ID
}

// Rewrite only the top-level frontmatter name, never a body example named name:.
func agentRenameSkill(b []byte, name string) ([]byte, error) {
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) < 3 || lines[0] != "---" {
		return nil, errors.New("SKILL.md 缺少 frontmatter")
	}
	found, end := -1, -1
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			end = i
			break
		}
		if strings.HasPrefix(lines[i], "name:") {
			if found >= 0 {
				return nil, errors.New("frontmatter name 重复")
			}
			found = i
		}
	}
	if found < 0 || end < 0 {
		return nil, errors.New("frontmatter 缺少唯一 name 或结束标记")
	}
	lines[found] = "name: " + name
	return []byte(strings.Join(lines, "\n")), nil
}

func (s *Service) agentDoubaoPrepare(w http.ResponseWriter, r *http.Request) {
	var b struct {
		RevisionID string `json:"revisionId"`
		CaseID     string `json:"caseId"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	p, err := s.prepareDoubao(b.RevisionID, b.CaseID)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, http.StatusCreated, p)
}

func (s *Service) prepareDoubao(revID, caseID string) (agentPreparation, error) {
	st := s.store.snapshot()
	rev, err := findRevision(st.Revisions, revID)
	if err != nil {
		return agentPreparation{}, err
	}
	c, err := findCase(st, caseID)
	if err != nil {
		return agentPreparation{}, err
	}
	if err = sameProject(st, revID, caseID); err != nil {
		return agentPreparation{}, err
	}
	if err = s.checkDoubaoSlot(st); err != nil {
		return agentPreparation{}, err
	}
	if rev.Directory == "" || rev.Hash == "" {
		return agentPreparation{}, errors.New("版本没有冻结快照")
	}
	h, err := hashDirectory(rev.Directory)
	if err != nil {
		return agentPreparation{}, err
	}
	if h != rev.Hash {
		return agentPreparation{}, errors.New("冻结快照 hash 已变化")
	}
	run := Run{ID: id("run"), CaseID: c.ID, RevisionID: rev.ID, Label: rev.Name, Status: "prepared", Kind: "doubao", Environment: "豆包", Model: "未知", CreatedAt: now(), Pages: []Page{}, Artifacts: []Artifact{}, Checks: []Check{{Name: "Skill 调用", Status: "unknown", Detail: "仅准备运行副本，未派发或调用"}}}
	run.Directory = filepath.Join(s.store.root, "runs", run.ID)
	if err = os.MkdirAll(filepath.Dir(run.Directory), 0700); err != nil {
		return agentPreparation{}, err
	}
	if err = os.Mkdir(run.Directory, 0700); err != nil {
		return agentPreparation{}, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(run.Directory)
		}
	}()
	versionDir := agentVersionDir(rev)
	if !agentDirName.MatchString(versionDir) {
		return agentPreparation{}, errors.New("版本目录标识无效")
	}
	copied := filepath.Join(run.Directory, "package", versionDir)
	if err = copyDirectory(rev.Directory, copied); err != nil {
		return agentPreparation{}, err
	}
	h, err = hashDirectory(copied)
	if err != nil {
		return agentPreparation{}, err
	}
	if h != rev.Hash {
		return agentPreparation{}, errors.New("复制期间冻结快照变化")
	}
	label := strings.Trim(agentNameChars.ReplaceAllString(strings.ToLower(versionDir), "-"), "-")
	if len(label) > 30 {
		label = strings.Trim(label[:30], "-")
	}
	name := "ppt-" + label + "-" + sum([]byte(rev.ID + rev.Hash))[:20]
	skillPath := filepath.Join(copied, "SKILL.md")
	original, err := os.ReadFile(skillPath)
	if err != nil {
		return agentPreparation{}, err
	}
	adapted, err := agentRenameSkill(original, name)
	if err != nil {
		return agentPreparation{}, err
	}
	if err = os.WriteFile(skillPath, adapted, 0600); err != nil {
		return agentPreparation{}, err
	}
	adaptedHash, err := hashDirectory(copied)
	if err != nil {
		return agentPreparation{}, err
	}
	a := agentAdaptation{Protocol: 2, RevisionID: rev.ID, LogicalVersionHash: rev.Hash, AdaptedHash: adaptedHash, SkillMDSha256: sum(adapted), ExpectedSkillName: name, VersionDir: versionDir, TargetDir: "~/DoubaoWork/skills/" + name}
	zipPath := filepath.Join(run.Directory, "skill.zip")
	if err = agentZip(copied, versionDir, zipPath); err != nil {
		return agentPreparation{}, err
	}
	zipBytes, err := os.ReadFile(zipPath)
	if err != nil {
		return agentPreparation{}, err
	}
	a.ZipSHA256 = sum(zipBytes)
	if err = writeJSON(filepath.Join(run.Directory, "adaptation.json"), a); err != nil {
		return agentPreparation{}, err
	}
	instructions := fmt.Sprintf("用我 skills 目录里的 %s 版本，使用 /%s（%s），不要使用内置或其他同名版本。\n\n%s", name, name, a.TargetDir, c.Prompt)
	if strings.TrimSpace(c.Expected) != "" {
		instructions += "\n预期：" + c.Expected
	}
	// Persist the exact case input separately without putting it inside the skill ZIP.
	if err = writeJSON(filepath.Join(run.Directory, "case.json"), c); err != nil {
		return agentPreparation{}, err
	}
	if err = os.WriteFile(filepath.Join(run.Directory, "instructions.txt"), []byte(instructions), 0600); err != nil {
		return agentPreparation{}, err
	}
	// 名额在写入时再查一次：前面的检查只是提前失败，并发准备时以这里为准。
	if err = s.store.update(func(st *State) error {
		if err := s.checkDoubaoSlot(*st); err != nil {
			return err
		}
		st.Runs = append(st.Runs, run)
		return nil
	}); err != nil {
		return agentPreparation{}, err
	}
	keep = true
	return agentPreparation{Case: c, Run: run, ZipPath: zipPath, Instructions: instructions, Adaptation: a}, nil
}

var agentZipTime = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func agentZip(directory, versionDir, path string) (err error) {
	files, err := skillFiles(directory)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	defer func() {
		if e := z.Close(); err == nil {
			err = e
		}
		if e := f.Close(); err == nil {
			err = e
		}
	}()
	for _, rel := range files {
		info, e := os.Stat(filepath.Join(directory, rel))
		if e != nil {
			return e
		}
		header, e := zip.FileInfoHeader(info)
		if e != nil {
			return e
		}
		header.Name = versionDir + "/" + filepath.ToSlash(rel)
		header.Method = zip.Deflate
		// 时间戳和权限固定，同一版本每次打包字节一致，hash 才能用来复用上传和跳过重复安装。
		header.Modified = agentZipTime
		header.SetMode(0644)
		out, e := z.CreateHeader(header)
		if e != nil {
			return e
		}
		b, e := os.ReadFile(filepath.Join(directory, rel))
		if e != nil {
			return e
		}
		if _, e = out.Write(b); e != nil {
			return e
		}
	}
	return nil
}

type agentImportRequest struct {
	Directory string `json:"directory"`
	Model     string `json:"model"`
	PhTaskID  string `json:"phTaskId"`
	PhRunID   string `json:"phRunId"`
}

func agentFinished(r Run) bool {
	return r.FinishedAt != "" || r.Status == "completed" || r.Status == "completed_unverified" || r.Status == "imported"
}

// agentRunDir prevents a caller-selected run or a symlinked directory from
// redirecting writes outside this service's own run tree.
func (s *Service) agentRunDir(run Run) (string, error) {
	expected := filepath.Join(s.store.root, "runs", run.ID)
	if run.Kind != "doubao" || !agentDirName.MatchString(run.ID) || filepath.Clean(run.Directory) != expected {
		return "", errors.New("不是豆包准备 Run")
	}
	p, err := safePath(s.store.root, expected)
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(expected)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("Run 目录无效")
	}
	return p, nil
}

func (s *Service) agentImportRun(w http.ResponseWriter, r *http.Request) {
	var b agentImportRequest
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	run, err := s.importDoubao(mux.Vars(r)["id"], b)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, run)
}

// Copy untrusted local input through os.Root: even a concurrent symlink swap
// cannot escape the input root. No imported scripts are executed.
func agentCopyImport(source, dest string) error {
	if !filepath.IsAbs(source) || strings.HasPrefix(source, "//") || strings.Contains(source, `\`) {
		return errors.New("directory 必须是本机绝对目录，不接受远程路径或 URL")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("导入源必须是真实目录，不能是符号链接")
	}
	root, err := os.OpenRoot(source)
	if err != nil {
		return err
	}
	defer root.Close()
	var total int64
	return fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("导入不接受符号链接：%s", rel)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("不支持的导入文件：%s", rel)
		}
		in, e := root.Open(rel)
		if e != nil {
			return e
		}
		defer in.Close()
		stat, e := in.Stat()
		if e != nil {
			return e
		}
		if !stat.Mode().IsRegular() {
			return errors.New("导入文件类型已变化")
		}
		b, e := io.ReadAll(io.LimitReader(in, (64<<20)+1))
		if e != nil {
			return e
		}
		total += int64(len(b))
		if len(b) > 64<<20 || total > 256<<20 {
			return errors.New("导入超过单文件 64 MB / 总计 256 MB 上限")
		}
		target := filepath.Join(dest, filepath.FromSlash(rel))
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		out, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = out.Write(b)
		closeErr := out.Close()
		if e != nil {
			return e
		}
		return closeErr
	})
}

func (s *Service) importDoubao(runID string, b agentImportRequest) (Run, error) {
	var result Run
	// Serialise imports/status updates with Store.update. This also ensures two
	// concurrent imports cannot overwrite an already completed run.
	err := s.store.update(func(st *State) error {
		run, err := findRun(*st, runID)
		if err != nil {
			return err
		}
		if agentFinished(run) {
			return errors.New("已完成 Run 不允许覆盖")
		}
		dir, err := s.agentRunDir(run)
		if err != nil {
			return err
		}
		source, err := filepath.Abs(b.Directory)
		if err != nil {
			return err
		}
		if !filepath.IsAbs(b.Directory) {
			return errors.New("directory 必须是本机绝对目录")
		}
		resolved, err := filepath.EvalSymlinks(source)
		if err != nil {
			return err
		}
		if inside(resolved, dir) || inside(dir, resolved) {
			return errors.New("导入源与 Run 目录不能重叠")
		}
		stage, err := os.MkdirTemp(dir, ".import-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		if err = agentCopyImport(b.Directory, stage); err != nil {
			return err
		}
		pages, arts, checks, err := collectArtifacts(stage)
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
		integrity, err := agentIntegrityCheck(stage, arts)
		if err != nil {
			return err
		}
		evidence := agentEvidenceCheck(stage, a)
		checks = append(checks, integrity, evidence, Check{Name: "Skill 调用", Status: "unknown", Detail: "未核验实际调用轨迹；名字、路径、hash 和自报 skillInvocation 均不能代替人工核验"})
		evidencePath := filepath.Join(stage, "execution-evidence.json")
		if _, err = os.Stat(evidencePath); err == nil {
			art, e := artifact(evidencePath, "file")
			if e != nil {
				return e
			}
			arts = append(arts, art)
		}
		metadata := map[string]any{"model": b.Model, "phTaskId": b.PhTaskID, "phRunId": b.PhRunID, "importedAt": now(), "evidence": evidence}
		if err = writeJSON(filepath.Join(stage, "agent-import.json"), metadata); err != nil {
			return err
		}
		final := filepath.Join(dir, "artifacts")
		if _, err = os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
			return errors.New("artifacts 已存在，不允许覆盖")
		}
		if err = os.Rename(stage, final); err != nil {
			return err
		}
		for i := range arts {
			rel, _ := filepath.Rel(stage, arts[i].Path)
			arts[i].Path = filepath.Join(final, rel)
		}
		run.Status = "completed_unverified"
		run.FinishedAt = now()
		run.Error = ""
		run.Pages = pages
		run.Artifacts = arts
		run.Checks = checks
		if strings.TrimSpace(b.Model) != "" && (b.Model != "未知" || run.Model == "未知") {
			run.Model = b.Model
		}
		for i := range st.Runs {
			if st.Runs[i].ID == runID {
				st.Runs[i] = run
				result = run
				return nil
			}
		}
		return errors.New("Run 不存在")
	})
	return result, err
}

func agentEvidenceCheck(directory string, a agentAdaptation) Check {
	check := Check{Name: "Skill 加载证据", Status: "unknown", Detail: "缺少 execution-evidence.json；未验证加载或调用"}
	b, err := os.ReadFile(filepath.Join(directory, "execution-evidence.json"))
	if err != nil {
		return check
	}
	var evidence struct {
		LoadedPath      string          `json:"loadedPath"`
		SkillName       string          `json:"skillName"`
		SkillMDSha256   string          `json:"skillMdSha256"`
		SkillInvocation json.RawMessage `json:"skillInvocation"`
	}
	if json.Unmarshal(b, &evidence) != nil {
		check.Detail = "加载证据 JSON 无效；调用未验证"
		return check
	}
	// Never expand ~ with the platform machine's home: this is a recorded remote
	// path comparison, not a request to access that machine's filesystem.
	path := evidence.LoadedPath
	suffix := "/DoubaoWork/skills/" + filepath.Base(a.TargetDir)
	pathOK := path == a.TargetDir || (strings.HasPrefix(path, "/") && filepath.Clean(path) == path && strings.HasSuffix(path, suffix))
	if !pathOK || evidence.SkillName != a.ExpectedSkillName || a.SkillMDSha256 == "" || evidence.SkillMDSha256 != a.SkillMDSha256 {
		check.Detail = "加载证据的 loadedPath / skillName / skillMdSha256 与准备记录不一致；调用未验证"
		return check
	}
	check.Status = "recorded"
	check.Detail = "已核对加载证据，调用仍需轨迹人工核验"
	if len(evidence.SkillInvocation) == 0 || string(evidence.SkillInvocation) == "null" {
		check.Detail += "；缺少 skillInvocation 记录"
	}
	return check
}

type agentReceipt struct {
	Phase          string `json:"phase,omitempty"`
	StartedAt      string `json:"startedAt,omitempty"`
	FinishedAt     string `json:"finishedAt,omitempty"`
	DurationMS     int64  `json:"durationMs,omitempty"`
	Model          string `json:"model,omitempty"`
	Status         string `json:"status"`
	TaskID         string `json:"taskId"`
	PhTaskID       string `json:"phTaskId"`
	Key            string `json:"key"`
	ConversationID string `json:"conversationId"`
	Error          string `json:"error"`
}

type agentReceiptLog struct {
	Current   agentReceipt   `json:"current"`
	History   []agentReceipt `json:"history"`
	UpdatedAt string         `json:"updatedAt"`
}

// Atomic sidecars leave State unchanged and survive service restarts.
func agentWriteJSON(path string, value any) error {
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".agent-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if _, err = temp.Write(b); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err = temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func (s *Service) agentRunStatus(w http.ResponseWriter, r *http.Request) {
	var b agentReceipt
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	allowed := map[string]bool{"submitted": true, "running": true, "needs_input": true, "outcome_unknown": true, "failed": true}
	if b.Phase != "" {
		allowed["installed"] = b.Phase == "install"
		allowed["generated"] = b.Phase == "generate"
		allowed["collected"] = b.Phase == "collect"
		allowed["watch_interrupted"] = true
		if b.Phase != "install" && b.Phase != "generate" && b.Phase != "collect" {
			bad(w, errors.New("无效阶段"))
			return
		}
	}
	if !allowed[b.Status] || strings.TrimSpace(b.Key) == "" {
		bad(w, errors.New("需合法桥接状态和非空幂等 key；不能通过此接口完成 Run"))
		return
	}
	var result Run
	err := s.store.update(func(st *State) error {
		run, err := findRun(*st, mux.Vars(r)["id"])
		if err != nil {
			return err
		}
		if agentFinished(run) {
			return errors.New("已完成 Run 不允许桥接状态覆盖")
		}
		dir, err := s.agentRunDir(run)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, "bridge-receipt.json")
		log := agentReceiptLog{History: []agentReceipt{}}
		raw, err := os.ReadFile(path)
		if err == nil {
			if err = json.Unmarshal(raw, &log); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		var previous agentReceipt
		for _, old := range log.History {
			if old.PhTaskID != "" && b.PhTaskID != "" && old.PhTaskID != b.PhTaskID {
				return errors.New("此运行已绑定其他 ProtoHub Task")
			}
			if old.Phase != b.Phase {
				continue
			}
			previous = old
			if old.Key != b.Key {
				return errors.New("此 Run 已绑定其他幂等 key，不允许重复派发")
			}
			if old.TaskID != "" && b.TaskID != "" && old.TaskID != b.TaskID {
				return errors.New("幂等 key 的 taskId 冲突")
			}
			if old.ConversationID != "" && b.ConversationID != "" && old.ConversationID != b.ConversationID {
				return errors.New("幂等 key 的 conversationId 冲突")
			}
			if old.PhTaskID != "" && b.PhTaskID != "" && old.PhTaskID != b.PhTaskID {
				return errors.New("幂等 key 的 phTaskId 冲突")
			}
		}
		if b.TaskID == "" {
			b.TaskID = previous.TaskID
		}
		if b.ConversationID == "" {
			b.ConversationID = previous.ConversationID
		}
		if b.PhTaskID == "" {
			b.PhTaskID = log.Current.PhTaskID
		}
		// Retried old receipts must not regress a later status.
		duplicate := false
		for _, old := range log.History {
			if old == b {
				duplicate = true
				break
			}
		}
		if duplicate {
			result = run
			b = log.Current
			return nil
		}
		if err := validateAgentPhase(run, b, previous); err != nil {
			return err
		}
		log.Current = b
		log.History = append(log.History, b)
		log.UpdatedAt = now()
		if err = agentWriteJSON(path, log); err != nil {
			return err
		}
		run.Status = b.Status
		run.Error = b.Error
		applyAgentPhase(&run, b)
		backfillDoubaoModel(&run, st.Settings)
		// failed is a bridge outcome, not a completed import; a later recovered
		// outcome can still be imported and must not claim verified completion.
		for i := range st.Runs {
			if st.Runs[i].ID == run.ID {
				st.Runs[i] = run
				result = run
				return nil
			}
		}
		return errors.New("Run 不存在")
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, map[string]any{"run": result, "receipt": b})
}

func (s *Service) agentInbox(w http.ResponseWriter, r *http.Request) {
	st := s.store.snapshot()
	feedback := []Feedback{}
	proposals := []Proposal{}
	for _, f := range st.Feedback {
		if f.Status != "processed" {
			feedback = append(feedback, f)
		}
	}
	for _, p := range st.Proposals {
		if p.Status == "pending" {
			proposals = append(proposals, p)
		}
	}
	runs := []Run{}
	for _, run := range st.Runs {
		if run.Kind == "doubao" && !agentFinished(run) {
			runs = append(runs, run)
		}
	}
	reply(w, 200, map[string]any{"feedback": feedback, "proposals": proposals, "runs": runs})
}

func (s *Service) agentAckFeedback(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Confirmed bool `json:"confirmed"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	if !b.Confirmed {
		bad(w, errors.New("仅用户确认反馈已应用后才能确认 processed"))
		return
	}
	var result Feedback
	err := s.store.update(func(st *State) error {
		for i := range st.Feedback {
			if st.Feedback[i].ID == mux.Vars(r)["id"] {
				st.Feedback[i].Status = "processed"
				result = st.Feedback[i]
				return nil
			}
		}
		return errors.New("反馈不存在")
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, result)
}
