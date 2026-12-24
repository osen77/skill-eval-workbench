package workbench

import (
	"bytes"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type Revision struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId,omitempty"` // 裁判 skill 不属于项目，为空
	Name      string `json:"name"`
	SkillName string `json:"skillName"`
	Hash      string `json:"hash"`
	ParentID  string `json:"parentId,omitempty"`
	Directory string `json:"directory,omitempty"`
	Source    string `json:"source"`
	CreatedAt string `json:"createdAt"`
	// 快照登记后被删掉的文件（如未授权参考图）。Hash 随之更新，删除前的 hash 记在这里。
	Redactions []Redaction `json:"redactions,omitempty"`
	Creator
}
type Redaction struct {
	Paths      []string `json:"paths"`
	Reason     string   `json:"reason"`
	At         string   `json:"at"`
	HashBefore string   `json:"hashBefore"`
	HashAfter  string   `json:"hashAfter"`
}
type Case struct {
	ID          string     `json:"id"`
	ProjectID   string     `json:"projectId"`
	Name        string     `json:"name"`
	Prompt      string     `json:"prompt"`
	Attachments []Artifact `json:"attachments,omitempty"`
	Expected    string     `json:"expected,omitempty"`
	CreatedAt   string     `json:"createdAt,omitempty"`
	Creator
}
type Artifact struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	Kind string `json:"kind"`
	Size int64  `json:"size"`
}
type Page struct {
	ImageSource string `json:"imageSource,omitempty"`
	Number      int    `json:"number"`
	Title       string `json:"title"`
	Text        string `json:"text,omitempty"`
	ArtifactID  string `json:"artifactId,omitempty"`
}
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}
type Run struct {
	Executor    string                  `json:"executor,omitempty"`
	Render      *RenderManifest         `json:"render,omitempty"`
	Phases      map[string]agentReceipt `json:"phases,omitempty"`
	ID          string                  `json:"id"`
	CaseID      string                  `json:"caseId"`
	RevisionID  string                  `json:"revisionId"`
	Label       string                  `json:"label"`
	Status      string                  `json:"status"`
	Kind        string                  `json:"kind"`
	Environment string                  `json:"environment"`
	Model       string                  `json:"model"`
	Effort      string                  `json:"effort,omitempty"`
	CreatedAt   string                  `json:"createdAt"`
	FinishedAt  string                  `json:"finishedAt,omitempty"`
	Error       string                  `json:"error,omitempty"`
	Pages       []Page                  `json:"pages"`
	Artifacts   []Artifact              `json:"artifacts"`
	Checks      []Check                 `json:"checks"`
	Directory   string                  `json:"directory"`
	Cost        *float64                `json:"cost,omitempty"`
	DurationMS  int64                   `json:"durationMs,omitempty"`
	ResultPath  string                  `json:"resultPath,omitempty"`
	ProposalID  string                  `json:"proposalId,omitempty"`
	Creator
}
type Feedback struct {
	ID          string     `json:"id"`
	CaseID      string     `json:"caseId"`
	LeftID      string     `json:"leftId"`
	RightID     string     `json:"rightId"`
	LeftPage    int        `json:"leftPage"`
	RightPage   int        `json:"rightPage"`
	Preference  string     `json:"preference"`
	Text        string     `json:"text"`
	Expected    string     `json:"expected"`
	Kind        string     `json:"kind"`
	Status      string     `json:"status"`
	Attachments []Artifact `json:"attachments"`
	Author      string     `json:"author,omitempty"`
	AuthorID    string     `json:"authorId,omitempty"`
	CreatedAt   string     `json:"createdAt"`
}
type Pair struct {
	Left  int `json:"left"`
	Right int `json:"right"`
}
type Pairing struct {
	LeftID  string `json:"leftId"`
	RightID string `json:"rightId"`
	Pairs   []Pair `json:"pairs"`
}
type Settings struct {
	Criteria          string   `json:"criteria"`
	JudgeID           string   `json:"judgeId,omitempty"` // 已迁到 Project；effectiveSettings 会按用例填回
	Model             string   `json:"model"`
	JudgeModel        string   `json:"judgeModel,omitempty"` // 裁判单独用的模型；空值沿用 Model
	Budget            float64  `json:"budget"`
	GenerationEnabled bool     `json:"generationEnabled"`
	Executor          string   `json:"executor"`
	Effort            string   `json:"effort,omitempty"`      // 本机生成的思考深度，写进 CLAUDE_CODE_EFFORT_LEVEL；空值用模型默认
	OutputKind        string   `json:"outputKind,omitempty"`  // 被测 Skill 的产物类型，决定前端查看器；空值按 pptx
	DoubaoModel       string   `json:"doubaoModel,omitempty"` // 豆包运行没回报模型时的兜底记录；空值按 defaultDoubaoModel
	GroupIDs          []string `json:"groupIds,omitempty"`    // 已迁到 Project；团队服务里项目对哪些飞书群可见，同 JudgeID 一样经设置页读写
}
type Evaluation struct {
	Executor   string   `json:"executor,omitempty"`
	ID         string   `json:"id"`
	RunID      string   `json:"runId"`
	Status     string   `json:"status"`
	Criteria   string   `json:"criteria"`
	JudgeID    string   `json:"judgeId"`
	JudgeHash  string   `json:"judgeHash"`
	Model      string   `json:"model"`
	CreatedAt  string   `json:"createdAt"`
	Reason     string   `json:"reason"`
	Score      *float64 `json:"score,omitempty"`
	Pass       *bool    `json:"pass,omitempty"`
	Error      string   `json:"error,omitempty"`
	ResultPath string   `json:"resultPath,omitempty"`
	Report     string   `json:"report,omitempty"` // 裁判报告的 ProtoHub 路径（report.canvas）
	Agent      string   `json:"agent,omitempty"`  // 外部裁判（executor=external）用的 Agent：claude-code / codex / doubao
	Creator
}

// Creator 记录谁登记或上传的；本机管理员发起的旧记录为空。
type Creator struct {
	CreatedBy string `json:"createdBy,omitempty"` // 显示名
	CreatorID string `json:"creatorId,omitempty"` // 飞书 open_id，用于“只能改自己上传的”
}
type Change struct {
	Path       string `json:"path"`
	BeforeHash string `json:"beforeHash"`
	Before     string `json:"before,omitempty"`
	Content    string `json:"content"`
}
type Proposal struct {
	ID           string   `json:"id"`
	RunID        string   `json:"runId"`
	ParentID     string   `json:"parentId"`
	ParentHash   string   `json:"parentHash"`
	CaseID       string   `json:"caseId"`
	Intent       string   `json:"intent"`
	AllowedFiles []string `json:"allowedFiles"`
	Criteria     string   `json:"criteria"`
	JudgeID      string   `json:"judgeId"`
	JudgeHash    string   `json:"judgeHash"`
	Model        string   `json:"model"`
	Status       string   `json:"status"`
	CreatedAt    string   `json:"createdAt"`
	ApprovedAt   string   `json:"approvedAt,omitempty"`
	CandidateID  string   `json:"candidateId,omitempty"`
	Executor     string   `json:"executor"`
	Error        string   `json:"error,omitempty"`
	Changes      []Change `json:"changes"`
	Basis        []Basis  `json:"basis,omitempty"` // 起草时模型标出的依据，已校验引用存在
}

// Basis 是提案的一条依据：来自人工反馈（feedback）或裁判评价（judge）。
type Basis struct {
	Source string `json:"source"`
	Ref    string `json:"ref"`
	RunID  string `json:"runId,omitempty"`
	Pages  []int  `json:"pages,omitempty"`
	Text   string `json:"text"`
}
type State struct {
	Projects    []Project    `json:"projects"`
	Revisions   []Revision   `json:"revisions"`
	Judges      []Revision   `json:"judges"`
	Cases       []Case       `json:"cases"`
	Runs        []Run        `json:"runs"`
	Feedback    []Feedback   `json:"feedback"`
	Pairings    []Pairing    `json:"pairings"`
	Evaluations []Evaluation `json:"evaluations"`
	Proposals   []Proposal   `json:"proposals"`
	Settings    Settings     `json:"settings"`
	BaselineID  string       `json:"baselineId,omitempty"` // 已迁到 Project，仅为读取旧数据保留
}
type cachedJSON struct {
	raw  []byte
	gzip []byte
}
type Store struct {
	mu        sync.RWMutex
	data      State
	root      string
	version   uint64
	artifacts map[string]Artifact
	jsonCache map[string]cachedJSON
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }
func id(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return prefix + "-" + hex.EncodeToString(b)
}
func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func openStore(root string) (*Store, error) {
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, err
	}
	s := &Store{root: root, version: 1}
	b, err := os.ReadFile(filepath.Join(root, "state.json"))
	if err == nil {
		if err = json.Unmarshal(b, &s.data); err != nil {
			return nil, err
		}
		s.rebuildIndexesLocked()
		return s, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	s.data = State{Projects: []Project{}, Revisions: []Revision{}, Judges: []Revision{}, Cases: []Case{}, Runs: []Run{}, Feedback: []Feedback{}, Pairings: []Pairing{}, Evaluations: []Evaluation{}, Proposals: []Proposal{}, Settings: Settings{Model: "claude-opus-5-5", Budget: 5}}
	s.rebuildIndexesLocked()
	return s, nil
}
func (s *Store) rebuildIndexesLocked() {
	m := make(map[string]Artifact, len(s.data.Runs)*8)
	for _, run := range s.data.Runs {
		for _, a := range run.Artifacts {
			m[a.ID] = a
		}
	}
	for _, f := range s.data.Feedback {
		for _, a := range f.Attachments {
			m[a.ID] = a
		}
	}
	s.artifacts = m
	s.jsonCache = nil
}
func (s *Store) stateVersion() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version
}
func (s *Store) read(fn func(st *State)) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fn(&s.data)
}
func (s *Store) findArtifact(key string) (Artifact, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.artifacts != nil {
		a, ok := s.artifacts[key]
		return a, ok
	}
	var found Artifact
	for _, run := range s.data.Runs {
		for _, a := range run.Artifacts {
			if a.ID == key {
				found = a
			}
		}
	}
	for _, f := range s.data.Feedback {
		for _, a := range f.Attachments {
			if a.ID == key {
				found = a
			}
		}
	}
	return found, found.ID != ""
}
func gzipBytes(raw []byte) []byte {
	var buf bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	_, _ = gz.Write(raw)
	_ = gz.Close()
	return buf.Bytes()
}
func (s *Store) cachedStateBytes(key string, wantGzip bool, build func(st *State) State) (payload []byte, gzipped bool, ver uint64) {
	s.mu.RLock()
	ver = s.version
	if c, ok := s.jsonCache[key]; ok {
		if !wantGzip && len(c.raw) > 0 {
			s.mu.RUnlock()
			return c.raw, false, ver
		}
		if wantGzip && len(c.gzip) > 0 {
			s.mu.RUnlock()
			return c.gzip, true, ver
		}
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	ver = s.version
	if s.jsonCache == nil {
		s.jsonCache = map[string]cachedJSON{}
	}
	c := s.jsonCache[key]
	if len(c.raw) == 0 {
		raw, _ := json.Marshal(build(&s.data))
		c.raw = raw
	}
	if wantGzip && len(c.gzip) == 0 {
		c.gzip = gzipBytes(c.raw)
	}
	s.jsonCache[key] = c
	if wantGzip {
		return c.gzip, true, ver
	}
	return c.raw, false, ver
}
func cloneRevisions(src []Revision) []Revision {
	if src == nil {
		return nil
	}
	out := make([]Revision, len(src))
	for i, r := range src {
		if r.Redactions != nil {
			reds := make([]Redaction, len(r.Redactions))
			for j, red := range r.Redactions {
				red.Paths = slices.Clone(red.Paths)
				reds[j] = red
			}
			r.Redactions = reds
		}
		out[i] = r
	}
	return out
}

func cloneState(s State) State {
	out := s
	if s.Projects != nil {
		out.Projects = make([]Project, len(s.Projects))
		for i, p := range s.Projects {
			p.GroupIDs = slices.Clone(p.GroupIDs)
			out.Projects[i] = p
		}
	}
	out.Revisions = cloneRevisions(s.Revisions)
	out.Judges = cloneRevisions(s.Judges)
	if s.Cases != nil {
		out.Cases = make([]Case, len(s.Cases))
		for i, c := range s.Cases {
			c.Attachments = slices.Clone(c.Attachments)
			out.Cases[i] = c
		}
	}
	if s.Runs != nil {
		out.Runs = make([]Run, len(s.Runs))
		for i, r := range s.Runs {
			if r.Render != nil {
				rm := *r.Render
				rm.Pages = slices.Clone(rm.Pages)
				r.Render = &rm
			}
			r.Phases = maps.Clone(r.Phases)
			r.Pages = slices.Clone(r.Pages)
			r.Artifacts = slices.Clone(r.Artifacts)
			r.Checks = slices.Clone(r.Checks)
			if r.Cost != nil {
				c := *r.Cost
				r.Cost = &c
			}
			out.Runs[i] = r
		}
	}
	if s.Feedback != nil {
		out.Feedback = make([]Feedback, len(s.Feedback))
		for i, f := range s.Feedback {
			f.Attachments = slices.Clone(f.Attachments)
			out.Feedback[i] = f
		}
	}
	if s.Pairings != nil {
		out.Pairings = make([]Pairing, len(s.Pairings))
		for i, p := range s.Pairings {
			p.Pairs = slices.Clone(p.Pairs)
			out.Pairings[i] = p
		}
	}
	if s.Evaluations != nil {
		out.Evaluations = make([]Evaluation, len(s.Evaluations))
		for i, e := range s.Evaluations {
			if e.Score != nil {
				v := *e.Score
				e.Score = &v
			}
			if e.Pass != nil {
				v := *e.Pass
				e.Pass = &v
			}
			out.Evaluations[i] = e
		}
	}
	if s.Proposals != nil {
		out.Proposals = make([]Proposal, len(s.Proposals))
		for i, p := range s.Proposals {
			p.AllowedFiles = slices.Clone(p.AllowedFiles)
			p.Changes = slices.Clone(p.Changes)
			if p.Basis != nil {
				basis := make([]Basis, len(p.Basis))
				for j, b := range p.Basis {
					b.Pages = slices.Clone(b.Pages)
					basis[j] = b
				}
				p.Basis = basis
			}
			out.Proposals[i] = p
		}
	}
	out.Settings.GroupIDs = slices.Clone(s.Settings.GroupIDs)
	return out
}

func (s *Store) snapshot() State {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneState(s.data)
}
func (s *Store) writeStateLocked(next *State) error {
	b, err := json.Marshal(next)
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(s.root, ".state-*")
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
	return os.Rename(temp.Name(), filepath.Join(s.root, "state.json"))
}

var (
	errFeedbackNotFound  = errors.New("找不到这条评价")
	errFeedbackForbidden = errors.New("只能删除自己的评价")
)

func (s *Store) appendFeedback(f Feedback) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.data.Feedback
	next := make([]Feedback, len(prev), len(prev)+1)
	copy(next, prev)
	next = append(next, f)
	s.data.Feedback = next
	if err := s.writeStateLocked(&s.data); err != nil {
		s.data.Feedback = prev
		return err
	}
	s.version++
	if s.artifacts != nil {
		for _, a := range f.Attachments {
			s.artifacts[a.ID] = a
		}
	}
	s.jsonCache = nil
	return nil
}

func (s *Store) deleteFeedback(fid string, check func(st *State, f Feedback) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	prev := s.data.Feedback
	idx := -1
	for i := range prev {
		if prev[i].ID == fid {
			idx = i
			break
		}
	}
	if idx < 0 {
		return errFeedbackNotFound
	}
	target := prev[idx]
	if check != nil {
		if err := check(&s.data, target); err != nil {
			return err
		}
	}
	next := make([]Feedback, 0, len(prev)-1)
	next = append(next, prev[:idx]...)
	next = append(next, prev[idx+1:]...)
	s.data.Feedback = next
	if err := s.writeStateLocked(&s.data); err != nil {
		s.data.Feedback = prev
		return err
	}
	s.version++
	if len(target.Attachments) > 0 {
		s.rebuildIndexesLocked()
	} else {
		s.jsonCache = nil
	}
	return nil
}

func (s *Store) update(f func(*State) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneState(s.data)
	if err := f(&next); err != nil {
		return err
	}
	if err := s.writeStateLocked(&next); err != nil {
		return err
	}
	s.data = next
	s.version++
	s.rebuildIndexesLocked()
	return nil
}
func findRun(s State, rid string) (Run, error) {
	for _, r := range s.Runs {
		if r.ID == rid {
			return r, nil
		}
	}
	return Run{}, errors.New("找不到运行")
}

// findSnapshot 在被测版本和裁判快照里按 ID 查找；查看文件和 diff 两类都支持。
func findSnapshot(st State, rid string) (Revision, error) {
	if r, err := findRevision(st.Revisions, rid); err == nil {
		return r, nil
	}
	return findRevision(st.Judges, rid)
}

func findRevision(list []Revision, rid string) (Revision, error) {
	for _, r := range list {
		if r.ID == rid {
			return r, nil
		}
	}
	return Revision{}, errors.New("找不到版本快照")
}
func findCase(s State, cid string) (Case, error) {
	for _, c := range s.Cases {
		if c.ID == cid {
			return c, nil
		}
	}
	return Case{}, errors.New("找不到案例")
}
func inside(root, path string) bool {
	r, err := filepath.Rel(root, path)
	return err == nil && r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator)) && !filepath.IsAbs(r)
}
func safePath(root, path string) (string, error) {
	r, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	p, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !inside(r, p) {
		return "", errors.New("文件超出允许目录")
	}
	return p, nil
}
func skillFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("快照不接受符号链接：%s", path)
		}
		if d.IsDir() {
			if path != root && (d.Name() == ".git" || d.Name() == "node_modules" || d.Name() == "__pycache__") {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("不支持的文件：%s", path)
		}
		rel, _ := filepath.Rel(root, path)
		files = append(files, rel)
		return nil
	})
	sort.Strings(files)
	return files, err
}
func hashDirectory(root string) (string, error) {
	files, err := skillFiles(root)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, rel := range files {
		b, e := os.ReadFile(filepath.Join(root, rel))
		if e != nil {
			return "", e
		}
		fmt.Fprintf(h, "%d:%s:%d:", len(rel), rel, len(b))
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
func copyDirectory(src, dst string) error {
	files, err := skillFiles(src)
	if err != nil {
		return err
	}
	var total int64
	for _, rel := range files {
		info, e := os.Stat(filepath.Join(src, rel))
		if e != nil {
			return e
		}
		total += info.Size()
		if total > 256<<20 {
			return errors.New("skill 超过 256 MB 快照上限")
		}
		b, e := os.ReadFile(filepath.Join(src, rel))
		if e != nil {
			return e
		}
		target := filepath.Join(dst, rel)
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		mode := fs.FileMode(0600)
		if info.Mode()&0111 != 0 {
			mode = 0700
		}
		if e = os.WriteFile(target, b, mode); e != nil {
			return e
		}
	}
	return nil
}
func (s *Store) capture(source, name, parent string) (Revision, error) {
	source, err := filepath.Abs(source)
	if err != nil {
		return Revision{}, err
	}
	source, err = filepath.EvalSymlinks(source)
	if err != nil {
		return Revision{}, err
	}
	b, err := os.ReadFile(filepath.Join(source, "SKILL.md"))
	if err != nil {
		return Revision{}, errors.New("目录中缺少 SKILL.md")
	}
	skillName := ""
	for _, l := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(l, "name:") {
			skillName = strings.Trim(strings.TrimSpace(strings.TrimPrefix(l, "name:")), "\"'")
			break
		}
	}
	if skillName == "" || strings.ContainsAny(skillName, "/\\.") {
		return Revision{}, errors.New("SKILL.md 的 name 无效")
	}
	r := Revision{ID: id("v"), Name: name, SkillName: skillName, ParentID: parent, Source: source, CreatedAt: now()}
	r.Directory = filepath.Join(s.root, "revisions", r.ID)
	if err = copyDirectory(source, r.Directory); err != nil {
		return Revision{}, err
	}
	r.Hash, err = hashDirectory(r.Directory)
	return r, err
}
