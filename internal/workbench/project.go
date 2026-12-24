package workbench

// 项目：一个被测 skill 一个项目。用例和版本直接归属项目，运行、评价、提案经用例/版本间接归属。
// 产物类型、裁判、基准版本按项目存；模型、预算、执行环境、生成开关是全局运行环境，仍在 Settings。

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

type Project struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	OutputKind string `json:"outputKind"`
	JudgeID    string `json:"judgeId"`
	BaselineID string `json:"baselineId"`
	CreatedAt  string `json:"createdAt"`
	Creator
	Shared bool `json:"shared,omitempty"` // 团队服务：true 时其他成员可见；否则仅管理员与创建者可见
	// 团队服务：历史飞书群可见字段，已停用保留兼容。
	GroupIDs []string `json:"groupIds,omitempty"`
}

const defaultProjectName = "PPT Skill"

func validOutputKind(kind string) bool {
	return kind == "pptx" || kind == "image" || kind == "markdown" || kind == "html" || kind == "xlsx"
}

func findProject(st State, id string) (Project, error) {
	for _, p := range st.Projects {
		if p.ID == id {
			return p, nil
		}
	}
	return Project{}, errors.New("项目不存在")
}

// resolveProjectID 处理接口传入的项目：空值只在仅有一个项目时默认取它（兼容旧 CLI）。
func resolveProjectID(st State, id string) (string, error) {
	if id == "" {
		if len(st.Projects) == 1 {
			return st.Projects[0].ID, nil
		}
		return "", errors.New("请指定项目")
	}
	_, err := findProject(st, id)
	return id, err
}

func projectOfCase(st State, caseID string) Project {
	for _, c := range st.Cases {
		if c.ID == caseID {
			p, _ := findProject(st, c.ProjectID)
			return p
		}
	}
	return Project{}
}

// effectiveSettings 是某个用例实际生效的设置：全局运行环境 + 所属项目的裁判与产物类型。
func effectiveSettings(st State, caseID string) Settings {
	settings := st.Settings
	p := projectOfCase(st, caseID)
	settings.JudgeID = p.JudgeID
	settings.OutputKind = p.OutputKind
	settings.GroupIDs = p.GroupIDs
	return settings
}

func sameProject(st State, revID, caseID string) error {
	rev, err := findRevision(st.Revisions, revID)
	if err != nil {
		return err
	}
	c, err := findCase(st, caseID)
	if err != nil {
		return err
	}
	if rev.ProjectID != c.ProjectID {
		return errors.New("版本与用例不属于同一个项目")
	}
	return nil
}

// migrateProjects 把没有项目的旧数据整体归入默认项目，并把旧的全局裁判、产物类型、基准挪进去。
func migrateProjects(st *State) {
	if len(st.Projects) == 0 {
		kind := st.Settings.OutputKind
		if kind == "" {
			kind = "pptx"
		}
		st.Projects = []Project{{ID: id("project"), Name: defaultProjectName, OutputKind: kind, JudgeID: st.Settings.JudgeID, BaselineID: st.BaselineID, CreatedAt: now()}}
	}
	fallback := st.Projects[0].ID
	for i := range st.Cases {
		if st.Cases[i].ProjectID == "" {
			st.Cases[i].ProjectID = fallback
		}
	}
	for i := range st.Revisions {
		if st.Revisions[i].ProjectID == "" {
			st.Revisions[i].ProjectID = fallback
		}
	}
	st.Settings.JudgeID, st.Settings.OutputKind, st.BaselineID = "", "", ""
}

// backupBeforeMigration 在首次迁移前把 state.json 原样复制一份。
func backupBeforeMigration(dataRoot string, st State) error {
	if len(st.Projects) > 0 {
		return nil
	}
	src := filepath.Join(dataRoot, "state.json")
	raw, err := os.ReadFile(src)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return os.WriteFile(fmt.Sprintf("%s.bak-before-projects-%s", src, time.Now().Format("20060102-150405")), raw, 0o600)
}

func (s *Service) createProject(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name       string `json:"name"`
		OutputKind string `json:"outputKind"`
	}
	if err := decode(w, r, &body); err != nil {
		bad(w, err)
		return
	}
	body.Name = strings.TrimSpace(body.Name)
	if body.Name == "" || len([]rune(body.Name)) > 40 {
		bad(w, errors.New("项目名称需为 1–40 个字"))
		return
	}
	if body.OutputKind == "" {
		body.OutputKind = "pptx"
	}
	if !validOutputKind(body.OutputKind) {
		bad(w, errors.New("无效产物类型"))
		return
	}
	p := Project{ID: id("project"), Name: body.Name, OutputKind: body.OutputKind, CreatedAt: now(), Creator: creatorOf(r)}
	err := s.store.update(func(st *State) error {
		for _, v := range st.Projects {
			if v.Name == p.Name {
				return errors.New("已有同名项目")
			}
		}
		st.Projects = append(st.Projects, p)
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, p)
}

func (s *Service) shareProject(w http.ResponseWriter, r *http.Request) {
	projectID := mux.Vars(r)["id"]
	var body struct {
		Shared bool `json:"shared"`
	}
	if err := decode(w, r, &body); err != nil {
		bad(w, err)
		return
	}
	ident := identityOf(r)
	var updated Project
	denied := false
	err := s.store.update(func(st *State) error {
		for i := range st.Projects {
			if st.Projects[i].ID == projectID {
				p := st.Projects[i]
				if ident.Role != "owner" && (ident.OpenID == "" || p.CreatorID == "" || p.CreatorID != ident.OpenID) {
					denied = true
					return errors.New("只有管理员或项目创建者可以修改分享状态")
				}
				st.Projects[i].Shared = body.Shared
				updated = st.Projects[i]
				return nil
			}
		}
		return errors.New("项目不存在")
	})
	if err != nil {
		if denied {
			reply(w, 403, map[string]string{"error": err.Error()})
			return
		}
		bad(w, err)
		return
	}
	reply(w, 200, updated)
}

// applyProjectSettings 把设置页里属于项目的字段（裁判、产物类型）写回项目。
func applyProjectSettings(st *State, projectID string, settings Settings) error {
	for i := range st.Projects {
		if st.Projects[i].ID == projectID {
			st.Projects[i].JudgeID = settings.JudgeID
			if settings.OutputKind != "" {
				st.Projects[i].OutputKind = settings.OutputKind
			}
			if settings.GroupIDs != nil {
				st.Projects[i].GroupIDs = settings.GroupIDs
			}
			return nil
		}
	}
	return errors.New("项目不存在")
}

// moveCase 把用例连同它的运行、反馈移到另一个项目。运行引用的版本若属于原项目，
// 在目标项目登记一条指向同一冻结快照的版本记录（不复制目录、hash 不变），运行改挂到它。
// 有提案的用例不移：提案的父版本与候选版本链无法安全拆分。
func (s *Service) moveCase(caseID, projectID string) (Case, error) {
	var moved Case
	err := s.store.update(func(st *State) error {
		target, err := findProject(*st, projectID)
		if err != nil {
			return err
		}
		ci := -1
		for i := range st.Cases {
			if st.Cases[i].ID == caseID {
				ci = i
			}
		}
		if ci < 0 {
			return errors.New("找不到用例")
		}
		if st.Cases[ci].ProjectID == target.ID {
			return errors.New("用例已在该项目")
		}
		for _, p := range st.Proposals {
			if p.CaseID == caseID {
				return errors.New("用例有修改提案，不能移动：" + p.ID)
			}
		}
		mirror := map[string]string{} // 原版本 ID → 目标项目里的版本 ID
		for i := range st.Runs {
			r := &st.Runs[i]
			if r.CaseID != caseID || r.RevisionID == "" {
				continue
			}
			rev, err := findRevision(st.Revisions, r.RevisionID)
			if err != nil {
				return err
			}
			if rev.ProjectID == target.ID {
				continue
			}
			if _, ok := mirror[rev.ID]; !ok {
				found := ""
				for _, v := range st.Revisions {
					if v.ProjectID == target.ID && v.Hash == rev.Hash && v.Directory == rev.Directory {
						found = v.ID
					}
				}
				if found == "" {
					mirrored := rev
					mirrored.ID, mirrored.ProjectID, mirrored.ParentID = id("v"), target.ID, ""
					mirrored.Source = "引用版本 " + rev.ID + " 的同一快照（用例移入本项目时登记）"
					st.Revisions = append(st.Revisions, mirrored)
					found = mirrored.ID
				}
				mirror[rev.ID] = found
			}
			r.RevisionID = mirror[rev.ID]
		}
		st.Cases[ci].ProjectID = target.ID
		moved = st.Cases[ci]
		return nil
	})
	return moved, err
}

func (s *Service) agentMoveCase(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ProjectID string `json:"projectId"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	if !b.Confirmed {
		bad(w, errors.New("移动用例需 --confirm"))
		return
	}
	c, err := s.moveCase(mux.Vars(r)["id"], b.ProjectID)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, c)
}
