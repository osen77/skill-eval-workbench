package workbench

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/mux"
)

// 本机历史运行导入：把已在本机跑完的 PPTX 与逐页截图复制进平台，作为
// kind=import 的运行记录。只复制、读取文件，不执行导入目录里的任何脚本。
type localImportRequest struct {
	RevisionID  string   `json:"revisionId"`
	CaseID      string   `json:"caseId"`
	Directory   string   `json:"directory"`
	Label       string   `json:"label"`
	Model       string   `json:"model"`
	Environment string   `json:"environment"`
	CreatedAt   string   `json:"createdAt"`
	DurationMS  int64    `json:"durationMs"`
	Cost        *float64 `json:"cost"`
	Note        string   `json:"note"`
	// 上传接口填：上传人和 zip hash，不从请求体读。
	creator      Creator
	uploadDigest string
}

func (s *Service) agentImportLocal(w http.ResponseWriter, r *http.Request) {
	var b localImportRequest
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	run, err := s.importLocal(b)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, run)
}

func (s *Service) importLocal(b localImportRequest) (Run, error) {
	if !filepath.IsAbs(b.Directory) {
		return Run{}, errors.New("directory 必须是本机绝对目录")
	}
	if strings.TrimSpace(b.Label) == "" {
		return Run{}, errors.New("label 不能为空")
	}
	st := s.store.snapshot()
	if _, err := findRevision(st.Revisions, b.RevisionID); err != nil {
		return Run{}, err
	}
	if err := sameProject(st, b.RevisionID, b.CaseID); err != nil {
		return Run{}, err
	}
	for _, v := range st.Runs {
		if v.Kind == "import" && v.CaseID == b.CaseID && v.RevisionID == b.RevisionID && v.Label == b.Label {
			return Run{}, errors.New("同一用例、版本和标签的导入已存在：" + v.ID)
		}
	}
	runID := id("import")
	dir := filepath.Join(s.store.root, "runs", runID)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return Run{}, err
	}
	final := filepath.Join(dir, "artifacts")
	if err := agentCopyImport(b.Directory, final); err != nil {
		os.RemoveAll(dir)
		return Run{}, err
	}
	pages, arts, checks, err := collectArtifacts(final)
	if err != nil {
		os.RemoveAll(dir)
		return Run{}, err
	}
	if b.uploadDigest != "" {
		checks = append(checks, Check{Name: "Skill 调用", Status: "unknown", Detail: "上传人在自己电脑上生成，平台未核验调用轨迹"})
		checks = append(checks, Check{Name: "上传包", Status: "info", Detail: "zip sha256 " + b.uploadDigest})
	} else {
		checks = append(checks, Check{Name: "Skill 调用", Status: "unknown", Detail: "本机历史运行导入，未在平台内核验调用轨迹"})
	}
	if b.Note != "" {
		checks = append(checks, Check{Name: "导入说明", Status: "info", Detail: b.Note})
	}
	model, env, created := b.Model, b.Environment, b.CreatedAt
	if model == "" {
		model = "未知"
	}
	if env == "" {
		env = "本机 Claude Code · 历史导入"
	}
	if created == "" {
		created = now()
	}
	run := Run{ID: runID, CaseID: b.CaseID, RevisionID: b.RevisionID, Label: b.Label, Status: "imported", Kind: "import", Environment: env, Model: model, CreatedAt: created, FinishedAt: now(), Directory: dir, Pages: pages, Artifacts: arts, Checks: checks, DurationMS: b.DurationMS, Cost: b.Cost, Creator: b.creator}
	source := b.Directory
	if b.uploadDigest != "" {
		source = "upload:" + b.uploadDigest // 临时解压目录随后删除，记 zip hash 才有意义
	}
	if err = writeJSON(filepath.Join(dir, "local-import.json"), map[string]any{"source": source, "importedAt": run.FinishedAt, "request": b, "uploadedBy": b.creator}); err != nil {
		os.RemoveAll(dir)
		return Run{}, err
	}
	err = s.store.update(func(st *State) error {
		st.Runs = append(st.Runs, run)
		return nil
	})
	if err != nil {
		os.RemoveAll(dir)
	}
	return run, err
}

// 修正导入运行的元数据（模型名、标签、所属版本、导入说明、开始时间）；豆包运行只能改模型名。不改产物、耗时与评价。
// 改所属版本只用于把历史导入从无快照的占位版本挂到补登记的快照上，由调用方先核对 hash。
func (s *Service) agentImportMeta(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Model      string `json:"model"`
		Label      string `json:"label"`
		RevisionID string `json:"revisionId"`
		Note       string `json:"note"`
		CreatedAt  string `json:"createdAt"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	runID := mux.Vars(r)["id"]
	var result Run
	err := s.store.update(func(st *State) error {
		for i := range st.Runs {
			if st.Runs[i].ID != runID {
				continue
			}
			if st.Runs[i].Kind == "doubao" {
				// 豆包运行只允许修正模型名（桥接没回报模型时的人工更正），不改版本、时间和说明。
				if b.Label != "" || b.RevisionID != "" || b.Note != "" || b.CreatedAt != "" {
					return errors.New("豆包运行只能修改模型名")
				}
			} else if st.Runs[i].Kind != "import" {
				return errors.New("只能修改导入或豆包运行的元数据")
			}
			if m := strings.TrimSpace(b.Model); m != "" {
				st.Runs[i].Model = m
			}
			if l := strings.TrimSpace(b.Label); l != "" {
				st.Runs[i].Label = l
			}
			if b.RevisionID != "" {
				if err := sameProject(*st, b.RevisionID, st.Runs[i].CaseID); err != nil {
					return err
				}
				st.Runs[i].RevisionID = b.RevisionID
			}
			if b.CreatedAt != "" {
				if _, err := time.Parse(time.RFC3339, b.CreatedAt); err != nil {
					return errors.New("createdAt 需要 RFC3339 时间")
				}
				st.Runs[i].CreatedAt = b.CreatedAt
			}
			if n := strings.TrimSpace(b.Note); n != "" {
				found := false
				for j := range st.Runs[i].Checks {
					if st.Runs[i].Checks[j].Name == "导入说明" {
						st.Runs[i].Checks[j].Detail, found = n, true
					}
				}
				if !found {
					st.Runs[i].Checks = append(st.Runs[i].Checks, Check{Name: "导入说明", Status: "info", Detail: n})
				}
			}
			result = st.Runs[i]
			return nil
		}
		return errors.New("找不到运行：" + runID)
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, result)
}

// 修改版本或裁判的显示名、创建时间（补登记的历史版本用当时的定稿时间）。不动快照文件与 hash。
func (s *Service) agentRevisionMeta(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name      string `json:"name"`
		CreatedAt string `json:"createdAt"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	name := strings.TrimSpace(b.Name)
	if len(name) > 200 || (name == "" && b.CreatedAt == "") {
		bad(w, errors.New("名称超长，或名称与时间都为空"))
		return
	}
	if b.CreatedAt != "" {
		if _, err := time.Parse(time.RFC3339, b.CreatedAt); err != nil {
			bad(w, errors.New("createdAt 需要 RFC3339 时间"))
			return
		}
	}
	revID := mux.Vars(r)["id"]
	var result Revision
	err := s.store.update(func(st *State) error {
		for _, list := range [][]Revision{st.Revisions, st.Judges} { // 裁判也能改名
			for i := range list {
				if list[i].ID == revID {
					if name != "" {
						list[i].Name = name
					}
					if b.CreatedAt != "" {
						list[i].CreatedAt = b.CreatedAt
					}
					result = list[i]
					return nil
				}
			}
		}
		return errors.New("找不到版本：" + revID)
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, result)
}

// 修改用例名称或 prompt（补回当初拿不到的原始 prompt）。不动运行和评价。
func (s *Service) agentCaseMeta(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name        string      `json:"name"`
		Prompt      string      `json:"prompt"`
		Attachments *[]Artifact `json:"attachments"` // 传了就整体替换用例附件；只接受 /upload 返回的文件
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	name, prompt := strings.TrimSpace(b.Name), strings.TrimSpace(b.Prompt)
	if len(name) > 200 || (name == "" && prompt == "" && b.Attachments == nil) {
		bad(w, errors.New("名称超长，或名称、prompt、附件都没传"))
		return
	}
	if b.Attachments != nil {
		for _, a := range *b.Attachments {
			if _, err := safePath(filepath.Join(s.store.root, "uploads"), a.Path); err != nil {
				bad(w, fmt.Errorf("附件不在上传目录：%s", a.Name))
				return
			}
			if info, err := os.Stat(a.Path); err != nil || info.IsDir() {
				bad(w, fmt.Errorf("附件不存在：%s", a.Name))
				return
			}
		}
	}
	caseID := mux.Vars(r)["id"]
	var result Case
	err := s.store.update(func(st *State) error {
		for i := range st.Cases {
			if st.Cases[i].ID == caseID {
				if name != "" {
					st.Cases[i].Name = name
				}
				if prompt != "" {
					st.Cases[i].Prompt = prompt
				}
				if b.Attachments != nil {
					st.Cases[i].Attachments = *b.Attachments
				}
				result = st.Cases[i]
				return nil
			}
		}
		return errors.New("找不到用例：" + caseID)
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, result)
}

// 删除未被引用的版本及其冻结快照。被运行、提案、子版本、基准或裁判设置引用时拒绝。
func (s *Service) agentDeleteRevision(w http.ResponseWriter, r *http.Request) {
	revID := mux.Vars(r)["id"]
	var dir string
	err := s.store.update(func(st *State) error {
		idx := -1
		for i, v := range st.Revisions {
			if v.ID == revID {
				idx = i
			}
			if v.ParentID == revID {
				return errors.New("有子版本引用，不能删除：" + v.ID)
			}
		}
		if idx < 0 {
			return errors.New("找不到版本：" + revID)
		}
		for _, p := range st.Projects {
			if p.BaselineID == revID || p.JudgeID == revID {
				return errors.New("版本是项目「" + p.Name + "」的基准或裁判，不能删除")
			}
		}
		for _, v := range st.Runs {
			if v.RevisionID == revID {
				return errors.New("有运行引用，不能删除：" + v.ID)
			}
		}
		for _, p := range st.Proposals {
			if p.ParentID == revID || p.CandidateID == revID || p.JudgeID == revID {
				return errors.New("有提案引用，不能删除：" + p.ID)
			}
		}
		dir = st.Revisions[idx].Directory
		st.Revisions = append(st.Revisions[:idx], st.Revisions[idx+1:]...)
		// 用例跨项目移动时，目标项目会登记一条引用同一快照目录的版本；还有引用时只删记录，不删目录。
		for _, v := range st.Revisions {
			if v.Directory == dir {
				dir = ""
			}
		}
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	if dir != "" {
		if p, e := safePath(filepath.Join(s.store.root, "revisions"), dir); e == nil && p != filepath.Join(s.store.root, "revisions") {
			_ = os.RemoveAll(p)
		}
	}
	reply(w, 200, map[string]string{"deleted": revID})
}

// 从冻结快照里删掉指定文件或目录（如未授权参考图），记录删除前后的 hash，并把 Hash 更新为删除后的值。
func (s *Service) agentRedactRevision(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Paths  []string `json:"paths"`
		Reason string   `json:"reason"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	if len(b.Paths) == 0 || strings.TrimSpace(b.Reason) == "" {
		bad(w, errors.New("paths 与 reason 不能为空"))
		return
	}
	revID := mux.Vars(r)["id"]
	st := s.store.snapshot()
	rev, err := findRevision(st.Revisions, revID)
	if err != nil {
		bad(w, err)
		return
	}
	if rev.Directory == "" || rev.Hash == "" {
		bad(w, errors.New("版本没有冻结快照"))
		return
	}
	for _, v := range st.Runs {
		if v.RevisionID == revID && v.Status == "running" {
			bad(w, errors.New("该版本有运行中的任务："+v.ID))
			return
		}
	}
	before, err := hashDirectory(rev.Directory)
	if err != nil {
		bad(w, err)
		return
	}
	if before != rev.Hash {
		bad(w, errors.New("冻结快照 hash 已变化，先核对再脱敏"))
		return
	}
	var targets []string
	for _, p := range b.Paths {
		full, e := safePath(rev.Directory, filepath.Join(rev.Directory, p))
		if e != nil || full == filepath.Clean(rev.Directory) {
			bad(w, errors.New("路径无效："+p))
			return
		}
		if _, e = os.Lstat(full); e != nil {
			bad(w, errors.New("快照里没有："+p))
			return
		}
		targets = append(targets, full)
	}
	for _, t := range targets {
		if err = os.RemoveAll(t); err != nil {
			bad(w, err)
			return
		}
	}
	after, err := hashDirectory(rev.Directory)
	if err != nil {
		bad(w, err)
		return
	}
	var result Revision
	err = s.store.update(func(st *State) error {
		for i := range st.Revisions {
			if st.Revisions[i].ID == revID {
				st.Revisions[i].Hash = after
				st.Revisions[i].Redactions = append(st.Revisions[i].Redactions, Redaction{Paths: b.Paths, Reason: strings.TrimSpace(b.Reason), At: now(), HashBefore: before, HashAfter: after})
				result = st.Revisions[i]
				return nil
			}
		}
		return errors.New("找不到版本：" + revID)
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, result)
}

// 登记无快照的历史版本：运行用过、但当时的文件没有保留下来。只能挂历史导入，不能生成或比较 diff。
func (s *Service) agentPlaceholderRevision(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name      string `json:"name"`
		SkillName string `json:"skillName"`
		Source    string `json:"source"`
		CreatedAt string `json:"createdAt"`
		ProjectID string `json:"projectId"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.Source) == "" {
		bad(w, errors.New("name 与 source 不能为空"))
		return
	}
	created := b.CreatedAt
	if created == "" {
		created = now()
	} else if _, err := time.Parse(time.RFC3339, created); err != nil {
		bad(w, errors.New("createdAt 需要 RFC3339 时间"))
		return
	}
	rev := Revision{ID: id("v"), Name: strings.TrimSpace(b.Name), SkillName: b.SkillName, Source: strings.TrimSpace(b.Source), CreatedAt: created}
	err := s.store.update(func(st *State) error {
		pid, err := resolveProjectID(*st, b.ProjectID)
		if err != nil {
			return err
		}
		rev.ProjectID = pid
		st.Revisions = append(st.Revisions, rev)
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, rev)
}

// 删除历史导入运行及其复制的产物。只允许 kind=import，且没有被评价、裁判、提案或页码配对引用。
func (s *Service) agentDeleteImport(w http.ResponseWriter, r *http.Request) {
	runID := mux.Vars(r)["id"]
	var dir string
	var evalDirs []string
	err := s.store.update(func(st *State) error {
		idx := -1
		for i, v := range st.Runs {
			if v.ID == runID {
				idx = i
			}
		}
		if idx < 0 {
			return errors.New("找不到运行：" + runID)
		}
		run := st.Runs[idx]
		if run.Kind != "import" && !(run.Kind == "generation" && (run.Status == "failed" || run.Status == "cancelled")) {
			return errors.New("只能删除历史导入运行，或失败、已取消的生成运行")
		}
		for _, f := range st.Feedback {
			if f.LeftID == runID || f.RightID == runID {
				return errors.New("有评价引用，不能删除：" + f.ID)
			}
		}
		withEvals := r.URL.Query().Get("evaluations") == "1"
		kept := st.Evaluations[:0:0]
		for _, e := range st.Evaluations {
			if e.RunID == runID {
				if !withEvals {
					return errors.New("有裁判结果引用，不能删除（加 --with-evaluations 连同裁判结果一起删）")
				}
				evalDirs = append(evalDirs, filepath.Dir(e.ResultPath))
				continue
			}
			kept = append(kept, e)
		}
		for _, p := range st.Proposals {
			if p.RunID == runID {
				return errors.New("有提案引用，不能删除：" + p.ID)
			}
		}
		for _, p := range st.Pairings {
			if p.LeftID == runID || p.RightID == runID {
				return errors.New("有页码配对引用，不能删除")
			}
		}
		dir = st.Runs[idx].Directory
		st.Evaluations = kept
		st.Runs = append(st.Runs[:idx], st.Runs[idx+1:]...)
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	roots := []string{filepath.Join(s.store.root, "runs")}
	if s.workRoot != "" {
		roots = append(roots, s.workRoot)
	}
	for _, root := range roots {
		if p, e := safePath(root, dir); e == nil && p != root && filepath.Base(p) == runID {
			_ = os.RemoveAll(p)
		}
	}
	if s.workRoot != "" {
		evalRoot := filepath.Join(s.workRoot, "evaluations")
		for _, d := range evalDirs {
			if p, e := safePath(evalRoot, d); e == nil && p != evalRoot && strings.HasPrefix(filepath.Base(p), "eval-") {
				_ = os.RemoveAll(p)
			}
		}
	}
	reply(w, 200, map[string]any{"deleted": runID, "evaluations": len(evalDirs)})
}

// 生成运行的产物收集：模型有时把 PPTX 和 screens/ 写在 work/ 子目录而不是运行目录根，根目录收集失败时退到 work/。
func collectGenerated(dir string) ([]Page, []Artifact, []Check, error) {
	pages, arts, checks, err := collectArtifacts(dir)
	if err == nil {
		return pages, arts, checks, nil
	}
	sub := filepath.Join(dir, "work")
	if _, e := safePath(dir, sub); e != nil {
		return nil, nil, nil, err
	}
	p2, a2, c2, e2 := collectArtifacts(sub)
	if e2 != nil {
		return nil, nil, nil, err
	}
	c2 = append(c2, Check{Name: "产物位置", Status: "info", Detail: "PPTX 与截图在 work/ 下，不在运行目录根；平台从 work/ 收集"})
	return p2, a2, c2, nil
}

// 收集失败的生成运行重新收集已有文件，不重新生成。引擎结果必须成功，原错误记进检查项。
func (s *Service) agentRecollect(w http.ResponseWriter, r *http.Request) {
	runID := mux.Vars(r)["id"]
	st := s.store.snapshot()
	var run Run
	found := false
	for _, v := range st.Runs {
		if v.ID == runID {
			run, found = v, true
		}
	}
	if !found {
		bad(w, errors.New("找不到运行："+runID))
		return
	}
	if run.Kind != "generation" || run.Status != "failed" {
		bad(w, errors.New("只能重新收集失败的生成运行"))
		return
	}
	result, err := readResult(filepath.Join(run.Directory, "results.json"))
	if err != nil {
		bad(w, err)
		return
	}
	if result.Error != "" || !result.Success {
		bad(w, errors.New("引擎结果不是成功，不能靠重新收集改判"))
		return
	}
	pages, arts, checks, err := collectGenerated(run.Directory)
	if err != nil {
		bad(w, err)
		return
	}
	checks = append(checks, Check{Name: "重新收集", Status: "info", Detail: "首次收集失败（" + run.Error + "）；" + now() + " 从已有文件重新收集，未重新生成"})
	var out Run
	err = s.store.update(func(st *State) error {
		for i := range st.Runs {
			if st.Runs[i].ID == runID {
				v := &st.Runs[i]
				v.Status, v.Error, v.Pages, v.Artifacts, v.Checks = "completed", "", pages, arts, checks
				out = *v
				return nil
			}
		}
		return errors.New("找不到运行：" + runID)
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, out)
}
