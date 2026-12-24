package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
)

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func bad(w http.ResponseWriter, err error) { reply(w, 400, map[string]string{"error": err.Error()}) }
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	return decodeJSON(r.Body, v)
}
func decodeString(s string, v any) error { return decodeJSON(strings.NewReader(s), v) }
func decodeJSON(body io.Reader, v any) error {
	d := json.NewDecoder(body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return errors.New("请求必须只有一个 JSON 对象")
	}
	return nil
}

type identityKey struct{}

var validForwardedPrefix = regexp.MustCompile(`^(/[a-zA-Z0-9_-]+)+$`)

func forwardedPrefix(r *http.Request) string {
	p := strings.TrimSpace(r.Header.Get("X-Forwarded-Prefix"))
	if i := strings.IndexByte(p, ','); i >= 0 {
		p = strings.TrimSpace(p[:i])
	}
	p = strings.TrimRight(p, "/")
	if p == "" || !validForwardedPrefix.MatchString(p) {
		return ""
	}
	return p
}

func serveIndexHTML(w http.ResponseWriter, r *http.Request, indexPath string) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Add("Vary", "X-Forwarded-Prefix")
	prefix := forwardedPrefix(r)
	if prefix == "" {
		http.ServeFile(w, r, indexPath)
		return
	}
	raw, err := os.ReadFile(indexPath)
	if err != nil {
		http.Error(w, "前端构建缺失", 500)
		return
	}
	html := string(raw)
	html = strings.Replace(html, "<html ", `<html data-basepath="`+prefix+`" `, 1)
	html = strings.ReplaceAll(html, `src="/assets/`, `src="`+prefix+`/assets/`)
	html = strings.ReplaceAll(html, `href="/assets/`, `href="`+prefix+`/assets/`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(html))
}

func identityOf(r *http.Request) *Identity {
	if v, ok := r.Context().Value(identityKey{}).(*Identity); ok {
		return v
	}
	return &Identity{}
}
func (s *Service) Handler() http.Handler {
	if s.auth == nil {
		s.auth, _ = openAuth(s.store.root)
	}
	r := mux.NewRouter()
	api := r.PathPrefix("/api").Subrouter()
	s.RegisterAgentRoutes(api)
	api.HandleFunc("/revisions/diff", s.revisionDiff).Methods("GET")
	api.HandleFunc("/revisions/{id}/file", s.revisionFile).Methods("GET")
	api.HandleFunc("/revisions/{id}/zip", s.revisionZip).Methods("GET")
	api.HandleFunc("/me", func(w http.ResponseWriter, r *http.Request) {
		id := identityOf(r)
		avatar := ""
		if id.Avatar != "" {
			avatar = forwardedPrefix(r) + "/api/avatar/" + id.Avatar
		}
		reply(w, 200, map[string]any{"role": id.Role, "openId": id.OpenID, "name": id.Name, "avatar": avatar, "profile": s.profile, "canToken": id.OpenID != ""})
	}).Methods("GET")
	api.HandleFunc("/avatar/{id}", func(w http.ResponseWriter, r *http.Request) { s.auth.serveAvatar(w, r, mux.Vars(r)["id"]) }).Methods("GET")
	api.HandleFunc("/state", s.serveState).Methods("GET")
	api.HandleFunc("/tokens", s.tokens).Methods("GET", "POST")
	api.HandleFunc("/tokens/{id}", s.deleteToken).Methods("DELETE")
	api.HandleFunc("/team/revisions", s.uploadRevision).Methods("POST")
	api.HandleFunc("/team/runs", s.uploadRun).Methods("POST")
	api.HandleFunc("/team/evaluations", s.startExternalEvaluation).Methods("POST")
	api.HandleFunc("/team/evaluations/{id}/pack", s.evaluationPack).Methods("GET")
	api.HandleFunc("/team/evaluations/{id}/submit", s.submitEvaluation).Methods("POST")
	api.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		_, engineErr := os.Stat(filepath.Join(s.root, "engine", "node_modules", ".bin", "promptfoo"))
		reply(w, 200, map[string]any{"engineInstalled": engineErr == nil, "engine": "Promptfoo 0.125.1", "scope": map[bool]string{true: "团队服务", false: "仅本机"}[s.team()], "realRunsVerified": false})
	}).Methods("GET")
	api.HandleFunc("/artifact/{id}", s.serveArtifact).Methods("GET")
	api.HandleFunc("/settings", s.saveSettings).Methods("PUT")
	api.HandleFunc("/projects", s.createProject).Methods("POST")
	api.HandleFunc("/projects/{id}/share", s.shareProject).Methods("PUT")
	api.HandleFunc("/skill-package", s.skillPackage).Methods("GET")
	api.HandleFunc("/agent/local/preflight", s.localPreflight).Methods("GET")
	api.HandleFunc("/cases", s.createCase).Methods("POST")
	api.HandleFunc("/feedback", s.saveFeedback).Methods("POST")
	api.HandleFunc("/feedback/{id}", s.deleteFeedback).Methods("DELETE")
	api.HandleFunc("/feedback/{id}/case", s.feedbackToCase).Methods("POST")
	api.HandleFunc("/upload", s.upload).Methods("POST")
	api.HandleFunc("/pairing", s.pairing).Methods("GET", "PUT")
	api.HandleFunc("/revisions", s.registerRevision).Methods("POST")
	api.HandleFunc("/revisions/{id}/files", s.revisionFiles).Methods("GET")
	api.HandleFunc("/baseline", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			RevisionID string `json:"revisionId"`
		}
		if err := decode(w, r, &body); err != nil {
			bad(w, err)
			return
		}
		err := s.store.update(func(st *State) error {
			v, e := findRevision(st.Revisions, body.RevisionID)
			if e != nil {
				return e
			}
			if v.Hash == "" {
				return errors.New("历史记录缺少快照，不能设为可运行基准")
			}
			for i := range st.Projects {
				if st.Projects[i].ID == v.ProjectID {
					st.Projects[i].BaselineID = v.ID
					return nil
				}
			}
			return errors.New("版本没有所属项目")
		})
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	}).Methods("POST")
	api.HandleFunc("/runs", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			RevisionID string  `json:"revisionId"`
			CaseID     string  `json:"caseId"`
			Confirmed  bool    `json:"confirmed"`
			Executor   string  `json:"executor"` // 本次运行的环境、模型、思考深度和预算，空值沿用设置
			Model      string  `json:"model"`
			Effort     string  `json:"effort"`
			Budget     float64 `json:"budget"`
		}
		if err := decode(w, r, &b); err != nil {
			bad(w, err)
			return
		}
		settings := effectiveSettings(s.store.snapshot(), b.CaseID)
		switch b.Executor {
		case "", "local", "local_cpa":
		case "doubao":
			bad(w, errors.New("豆包运行由 Claude Code 通过 prepare-doubao 派发，不在这里发起"))
			return
		default:
			bad(w, errors.New("无效执行环境"))
			return
		}
		if b.Executor != "" {
			settings.Executor = b.Executor
		}
		if m := strings.TrimSpace(b.Model); m != "" {
			settings.Model = m
		}
		if !validEffort(b.Effort) {
			bad(w, errors.New("思考深度只能是 low、medium、high、xhigh 或 max"))
			return
		}
		if b.Effort != "" {
			settings.Effort = b.Effort
		}
		if b.Budget < 0 || b.Budget > 100 {
			bad(w, errors.New("单次预算应在 0–100 美元之间"))
			return
		}
		if b.Budget > 0 {
			settings.Budget = b.Budget
		}
		run, err := s.launchRunConfigured(&settings, b.RevisionID, b.CaseID, b.Confirmed)
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 202, run)
	}).Methods("POST")
	api.HandleFunc("/evaluations", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			RunID     string `json:"runId"`
			Confirmed bool   `json:"confirmed"`
		}
		if err := decode(w, r, &b); err != nil {
			bad(w, err)
			return
		}
		e, err := s.launchEvaluation(b.RunID, b.Confirmed)
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 202, e)
	}).Methods("POST")
	api.HandleFunc("/evaluations/{id}/detail", func(w http.ResponseWriter, r *http.Request) {
		d, err := s.evaluationDetail(mux.Vars(r)["id"])
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 200, d)
	}).Methods("GET")
	api.HandleFunc("/evaluations/{id}/refinish", func(w http.ResponseWriter, r *http.Request) {
		e, err := s.refinishEvaluation(mux.Vars(r)["id"])
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 200, e)
	}).Methods("POST")
	api.HandleFunc("/jobs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if err := s.stop(mux.Vars(r)["id"]); err != nil {
			bad(w, err)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	}).Methods("POST")
	api.HandleFunc("/jobs/{id}/log", s.log).Methods("GET")
	api.HandleFunc("/proposals", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ParentID     string   `json:"parentId"`
			RunID        string   `json:"runId"`
			CaseID       string   `json:"caseId"`
			Intent       string   `json:"intent"`
			AllowedFiles []string `json:"allowedFiles"`
		}
		if err := decode(w, r, &b); err != nil {
			bad(w, err)
			return
		}
		p, err := s.createProposal(b.ParentID, b.RunID, b.CaseID, b.Intent, b.AllowedFiles)
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 201, p)
	}).Methods("POST")
	api.HandleFunc("/proposals/analyze", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			ParentID  string `json:"parentId"`
			RunID     string `json:"runId"`
			CaseID    string `json:"caseId"`
			Confirmed bool   `json:"confirmed"`
		}
		if err := decode(w, r, &b); err != nil {
			bad(w, err)
			return
		}
		p, err := s.analyzeProposal(b.ParentID, b.RunID, b.CaseID, b.Confirmed)
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 202, p)
	}).Methods("POST")
	api.HandleFunc("/proposals/{id}/approve", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Confirmed bool `json:"confirmed"`
		}
		if err := decode(w, r, &b); err != nil {
			bad(w, err)
			return
		}
		p, err := s.approveProposal(mux.Vars(r)["id"], b.Confirmed)
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 202, p)
	}).Methods("POST")
	api.HandleFunc("/proposals/{id}/reject", func(w http.ResponseWriter, r *http.Request) {
		err := s.store.update(func(st *State) error {
			for i := range st.Proposals {
				p := &st.Proposals[i]
				if p.ID == mux.Vars(r)["id"] {
					if p.Status != "pending" {
						return errors.New("只能撤回待确认提案")
					}
					p.Status = "rejected"
					return nil
				}
			}
			return errors.New("提案不存在")
		})
		if err != nil {
			bad(w, err)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	}).Methods("POST")
	api.NotFoundHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply(w, 404, map[string]string{"error": "接口不存在"})
	})
	r.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dist := filepath.Join(s.root, "frontend", "dist")
		clean := filepath.Clean("/" + r.URL.Path)
		path := filepath.Join(dist, clean)
		if p, e := safePath(dist, path); e == nil {
			if info, e := os.Stat(p); e == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					http.ServeFile(w, r, p)
					return
				}
				if clean == "/index.html" {
					serveIndexHTML(w, r, p)
					return
				}
				http.ServeFile(w, r, p)
				return
			}
		}
		serveIndexHTML(w, r, filepath.Join(dist, "index.html"))
	})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; style-src 'self' 'unsafe-inline'; script-src 'self' 'wasm-unsafe-eval'; font-src 'self' data:; connect-src 'self' blob:; object-src 'none'; frame-ancestors 'self'; base-uri 'self'")
		public := s.auth.isPublic(req)
		if !public && !isLocalHost(requestHost(req)) {
			http.Error(w, "仅接受本机 Host", 403)
			return
		}
		ident := s.auth.identify(req)
		if ident == nil {
			if strings.HasPrefix(req.URL.Path, "/api/") {
				reply(w, 401, map[string]string{"error": "请先登录"})
			} else {
				entry := "请联系管理员获取登录入口"
				if s.team() && strings.TrimSpace(s.auth.env["PUBLIC_URL"]) != "" {
					entry = strings.TrimSpace(s.auth.env["PUBLIC_URL"])
				}
				authPage(w, 401, "请从登录入口访问", `<p>`+entry+`</p>`)
			}
			return
		}
		if code, msg := s.permit(req, ident); code != 0 {
			reply(w, code, map[string]string{"error": msg})
			return
		}
		if req.Method != "GET" && req.Method != "HEAD" {
			if req.Header.Get("X-Skill-Eval") != "1" {
				http.Error(w, "缺少同源写入标记", 403)
				return
			}
			if origin := req.Header.Get("Origin"); origin != "" {
				u, e := url.Parse(origin)
				// ProtoHub 本机服务反代会把 Host 改写为 127.0.0.1，浏览器 Origin 对应的是 X-Forwarded-Host。
				fwd := req.Header.Get("X-Forwarded-Host")
				if e != nil || (u.Host != req.Host && (fwd == "" || u.Host != fwd) && !s.auth.dlOrigin(req, u)) {
					http.Error(w, "拒绝跨来源写入", 403)
					return
				}
			}
		}
		r.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), identityKey{}, ident)))
	})
}
// compactState 裁掉前端页面从不读取的大字段（页内全文 text、冗余 image/file artifact、本地磁盘路径与 render.pages 清单），显著降低传输与解析体积。
func compactState(st State) State {
	if len(st.Runs) == 0 {
		return st
	}
	runs := make([]Run, len(st.Runs))
	for i, r := range st.Runs {
		r.Directory = ""
		r.ResultPath = ""
		if r.Render != nil {
			rc := *r.Render
			rc.Pages = nil
			r.Render = &rc
		}
		if len(r.Pages) > 0 {
			pages := make([]Page, len(r.Pages))
			for j, p := range r.Pages {
				p.Text = ""
				pages[j] = p
			}
			r.Pages = pages
		}
		if len(r.Artifacts) > 0 {
			keep := make([]Artifact, 0, 2)
			for _, a := range r.Artifacts {
				if a.Kind == "pptx" || a.Kind == "xlsx" {
					a.Path = ""
					keep = append(keep, a)
				}
			}
			r.Artifacts = keep
		}
		runs[i] = r
	}
	st.Runs = runs
	return st
}

func anonGuestTargetProject(st State, projectID, caseID string) string {
	if projectID != "" {
		for _, p := range st.Projects {
			if p.ID == projectID {
				return p.ID
			}
		}
	}
	if caseID != "" {
		for _, c := range st.Cases {
			if c.ID == caseID {
				return c.ProjectID
			}
		}
	}
	if len(st.Projects) > 0 {
		return st.Projects[0].ID
	}
	return ""
}

func anonGuestState(st State, targetProjectID string) State {
	out := State{
		Settings:    st.Settings,
		Projects:    []Project{},
		Revisions:   []Revision{},
		Judges:      []Revision{},
		Cases:       []Case{},
		Runs:        []Run{},
		Feedback:    []Feedback{},
		Pairings:    []Pairing{},
		Evaluations: []Evaluation{},
		Proposals:   []Proposal{},
	}
	if targetProjectID == "" {
		return out
	}
	for _, p := range st.Projects {
		if p.ID == targetProjectID {
			out.Projects = append(out.Projects, p)
			break
		}
	}
	cases := map[string]bool{}
	for _, c := range st.Cases {
		if c.ProjectID == targetProjectID {
			out.Cases = append(out.Cases, c)
			cases[c.ID] = true
		}
	}
	for _, v := range st.Revisions {
		if v.ProjectID == targetProjectID {
			out.Revisions = append(out.Revisions, v)
		}
	}
	runs := map[string]bool{}
	for _, r := range st.Runs {
		if cases[r.CaseID] {
			out.Runs = append(out.Runs, r)
			runs[r.ID] = true
		}
	}
	for _, p := range st.Pairings {
		if runs[p.LeftID] && runs[p.RightID] {
			out.Pairings = append(out.Pairings, p)
		}
	}
	return out
}

func scopeStateToProject(st State, targetProjectID string) State {
	projects := st.Projects
	if projects == nil {
		projects = []Project{}
	}
	judges := st.Judges
	if judges == nil {
		judges = []Revision{}
	}
	out := State{
		Settings:    st.Settings,
		Projects:    projects,
		Revisions:   []Revision{},
		Judges:      judges,
		Cases:       []Case{},
		Runs:        []Run{},
		Feedback:    []Feedback{},
		Pairings:    []Pairing{},
		Evaluations: []Evaluation{},
		Proposals:   []Proposal{},
		BaselineID:  st.BaselineID,
	}
	if targetProjectID == "" {
		return out
	}
	cases := map[string]bool{}
	for _, c := range st.Cases {
		if c.ProjectID == targetProjectID {
			out.Cases = append(out.Cases, c)
			cases[c.ID] = true
		}
	}
	for _, v := range st.Revisions {
		if v.ProjectID == targetProjectID {
			out.Revisions = append(out.Revisions, v)
		}
	}
	runs := map[string]bool{}
	for _, r := range st.Runs {
		if cases[r.CaseID] {
			out.Runs = append(out.Runs, r)
			runs[r.ID] = true
		}
	}
	for _, f := range st.Feedback {
		if cases[f.CaseID] {
			out.Feedback = append(out.Feedback, f)
		}
	}
	for _, p := range st.Pairings {
		if runs[p.LeftID] && runs[p.RightID] {
			out.Pairings = append(out.Pairings, p)
		}
	}
	for _, e := range st.Evaluations {
		if runs[e.RunID] {
			out.Evaluations = append(out.Evaluations, e)
		}
	}
	for _, pr := range st.Proposals {
		if cases[pr.CaseID] {
			out.Proposals = append(out.Proposals, pr)
		}
	}
	return out
}

func (s *Service) serveState(w http.ResponseWriter, r *http.Request) {
	ident := identityOf(r)
	compact := r.URL.Query().Get("compact") == "1"
	wantGzip := strings.Contains(r.Header.Get("Accept-Encoding"), "gzip")
	ver := s.store.stateVersion()

	anon := isAnonGuest(ident)
	projectScoped := compact && !anon && r.URL.Query().Get("scope") == "project"
	projectParam := strings.TrimSpace(r.URL.Query().Get("project"))
	caseParam := strings.TrimSpace(r.URL.Query().Get("case"))
	scopeTag := "all"
	targetProjectID := ""
	if ident.Role == "member" {
		var ids []string
		s.store.read(func(st *State) {
			ver = s.store.version
			for _, p := range st.Projects {
				if s.projectVisible(ident, p) {
					ids = append(ids, p.ID)
				}
			}
			if projectScoped {
				targetProjectID = anonGuestTargetProject(s.visibleState(ident, *st), projectParam, caseParam)
			}
		})
		scopeTag = "m-" + sum([]byte(ident.OpenID+"|"+strings.Join(ids, ",")))[:12]
		if projectScoped {
			scopeTag += "-p-" + targetProjectID
		}
	} else if anon {
		s.store.read(func(st *State) {
			ver = s.store.version
			targetProjectID = anonGuestTargetProject(*st, projectParam, caseParam)
		})
		scopeTag = "anon-" + targetProjectID
	} else if projectScoped {
		s.store.read(func(st *State) {
			ver = s.store.version
			targetProjectID = anonGuestTargetProject(*st, projectParam, caseParam)
		})
		scopeTag = "p-" + targetProjectID
	}
	modeTag := "full"
	if compact {
		modeTag = "compact"
	}
	makeETag := func(v uint64) string {
		return fmt.Sprintf(`W/"v%d-%s-%s"`, v, scopeTag, modeTag)
	}
	etag := makeETag(ver)

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("Vary", "Accept-Encoding")
	if r.Header.Get("If-None-Match") == etag {
		w.Header().Set("ETag", etag)
		w.WriteHeader(http.StatusNotModified)
		return
	}

	var payload []byte
	var gzipped bool
	if ident.Role != "member" && !anon {
		cacheKey := modeTag
		if projectScoped {
			cacheKey = modeTag + "-" + scopeTag
		}
		payload, gzipped, ver = s.store.cachedStateBytes(cacheKey, wantGzip, func(st *State) State {
			if projectScoped {
				tid := anonGuestTargetProject(*st, projectParam, caseParam)
				return compactState(scopeStateToProject(*st, tid))
			}
			if compact {
				return compactState(*st)
			}
			return *st
		})
	} else {
		var view State
		s.store.read(func(st *State) {
			ver = s.store.version
			if anon {
				view = anonGuestState(*st, anonGuestTargetProject(*st, projectParam, caseParam))
			} else {
				vis := s.visibleState(ident, *st)
				if projectScoped {
					view = scopeStateToProject(vis, anonGuestTargetProject(vis, projectParam, caseParam))
				} else {
					view = vis
				}
			}
		})
		if compact {
			view = compactState(view)
		}
		raw, _ := json.Marshal(view)
		if wantGzip {
			payload, gzipped = gzipBytes(raw), true
		} else {
			payload = raw
		}
	}
	w.Header().Set("ETag", makeETag(ver))
	if gzipped {
		w.Header().Set("Content-Encoding", "gzip")
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(payload)
}

func (s *Service) serveArtifact(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["id"]
	found, ok := s.store.findArtifact(key)
	if !ok || found.ID == "" {
		http.NotFound(w, r)
		return
	}
	p, err := safePath(s.store.root, found.Path)
	if err != nil && s.pptRoot != "" {
		p, err = safePath(filepath.Join(s.pptRoot, "runs"), found.Path)
	}
	if err != nil && s.workRoot != "" {
		p, err = safePath(s.workRoot, found.Path)
	}
	if err != nil {
		http.Error(w, "文件路径已变化", 403)
		return
	}
	if found.Kind != "image" || r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(found.Name)))
	} else {
		// 产物 ID 随机生成且内容不可变，图片可直接强缓存，切换页面与返回看片台 0ms 复用。
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	http.ServeFile(w, r, p)
}
func (s *Service) saveSettings(w http.ResponseWriter, r *http.Request) {
	projectID, err := resolveProjectID(s.store.snapshot(), r.URL.Query().Get("project"))
	if err != nil {
		bad(w, err)
		return
	}
	// 局部更新：以当前设置（含本项目的裁判、产物类型）为底，请求里没传的字段保持原值；要清空就显式传空值。
	project, _ := findProject(s.store.snapshot(), projectID)
	settings := s.store.snapshot().Settings
	settings.JudgeID, settings.OutputKind, settings.GroupIDs = project.JudgeID, project.OutputKind, project.GroupIDs
	if err := decode(w, r, &settings); err != nil {
		bad(w, err)
		return
	}
	if strings.TrimSpace(settings.Model) == "" || settings.Budget <= 0 || settings.Budget > 100 {
		bad(w, errors.New("模型不能为空；单次预算应在 0–100 美元之间"))
		return
	}
	if !validEffort(settings.Effort) {
		bad(w, errors.New("思考深度只能是 low、medium、high、xhigh 或 max"))
		return
	}
	if _, err := s.execution(judgeSettings(settings)); settings.JudgeModel != "" && err != nil {
		bad(w, fmt.Errorf("裁判模型：%w", err))
		return
	}
	// 运行中也可以改：每个任务发起时已拷下当时的设置（环境、模型、预算、裁判），之后不再读全局设置。
	if settings.Executor != "" && settings.Executor != "local" && settings.Executor != "local_cpa" && settings.Executor != "doubao" {
		bad(w, errors.New("无效执行环境"))
		return
	}
	if settings.OutputKind != "" && !validOutputKind(settings.OutputKind) {
		bad(w, errors.New("无效产物类型"))
		return
	}
	if _, err := s.execution(settings); err != nil {
		bad(w, err)
		return
	}
	settings.Criteria = "" // 旧字段仅兼容历史数据，新评价只使用裁判 skill。
	if settings.JudgeID != "" {
		if _, err := findRevision(s.store.snapshot().Judges, settings.JudgeID); err != nil {
			bad(w, err)
			return
		}
	}
	err = s.store.update(func(st *State) error {
		if err := applyProjectSettings(st, projectID, settings); err != nil {
			return err
		}
		st.Settings = settings
		st.Settings.JudgeID, st.Settings.OutputKind, st.Settings.GroupIDs = "", "", nil
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, settings)
}
func (s *Service) saveFeedback(w http.ResponseWriter, r *http.Request) {
	var f Feedback
	if err := decode(w, r, &f); err != nil {
		bad(w, err)
		return
	}
	if strings.TrimSpace(f.Text) == "" && f.Preference == "" {
		bad(w, errors.New("请选出偏好或写下具体意见"))
		return
	}
	if err := s.requireCase(r, f.CaseID); err != nil {
		bad(w, err)
		return
	}
	if f.Preference != "" && f.Preference != "left" && f.Preference != "right" && f.Preference != "tie" {
		bad(w, errors.New("无效偏好"))
		return
	}
	// 附件路径只能来自本服务 upload 创建的文件，不能借请求导出任意本机文件。
	for _, a := range f.Attachments {
		if _, err := safePath(filepath.Join(s.store.root, "uploads"), a.Path); err != nil {
			bad(w, err)
			return
		}
		if a.Kind != "image" && a.Kind != "file" {
			bad(w, errors.New("附件类型无效"))
			return
		}
	}
	f.ID = id("feedback")
	ident := identityOf(r)
	f.Author = ident.Name
	f.AuthorID = ident.OpenID
	f.CreatedAt = now()
	f.Status = "recorded"
	if f.Kind == "issue" {
		f.Status = "pending"
	}
	if f.Attachments == nil {
		f.Attachments = []Artifact{}
	}
	if err := s.store.appendFeedback(f); err != nil {
		bad(w, err)
		return
	}
	reply(w, 201, f)
}

func canDeleteFeedback(ident *Identity, f Feedback) bool {
	if ident == nil {
		return false
	}
	if ident.Role == "owner" {
		return true
	}
	if isAnonGuest(ident) {
		return false
	}
	if f.AuthorID != "" {
		return ident.OpenID != "" && f.AuthorID == ident.OpenID
	}
	return f.Author != "" && ident.Name != "" && f.Author == ident.Name
}

func (s *Service) deleteFeedback(w http.ResponseWriter, r *http.Request) {
	ident := identityOf(r)
	fid := mux.Vars(r)["id"]
	err := s.store.deleteFeedback(fid, func(st *State, f Feedback) error {
		if ident.Role == "member" && !s.projectVisible(ident, projectOfCase(*st, f.CaseID)) {
			return errFeedbackNotFound
		}
		if !canDeleteFeedback(ident, f) {
			return errFeedbackForbidden
		}
		return nil
	})
	if errors.Is(err, errFeedbackNotFound) {
		reply(w, 404, map[string]string{"error": err.Error()})
		return
	}
	if errors.Is(err, errFeedbackForbidden) {
		reply(w, 403, map[string]string{"error": err.Error()})
		return
	}
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
func (s *Service) upload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 21<<20)
	if err := r.ParseMultipartForm(20 << 20); err != nil {
		bad(w, err)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("file")
	if err != nil {
		bad(w, err)
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	allowed := map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".webp": true, ".pdf": true, ".pptx": true, ".txt": true, ".md": true, ".docx": true, ".xlsx": true}
	if !allowed[ext] {
		bad(w, errors.New("支持图片、PDF、PPTX、DOCX、XLSX 和文本，不接受可执行文件"))
		return
	}
	dir := filepath.Join(s.store.root, "uploads", id("upload"))
	if err = os.MkdirAll(dir, 0700); err != nil {
		bad(w, err)
		return
	}
	path := filepath.Join(dir, filepath.Base(header.Filename))
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		bad(w, err)
		return
	}
	_, err = io.Copy(out, file)
	out.Close()
	if err != nil {
		bad(w, err)
		return
	}
	kind := "file"
	if ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".webp" {
		kind = "image"
	}
	a, err := artifact(path, kind)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 201, a)
}
func (s *Service) feedbackToCase(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name   string `json:"name"`
		Prompt string `json:"prompt"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	if strings.TrimSpace(b.Name) == "" || strings.TrimSpace(b.Prompt) == "" {
		bad(w, errors.New("请补充可复现的输入和用例名"))
		return
	}
	c := Case{ID: id("case"), Name: b.Name, Prompt: b.Prompt, CreatedAt: now()}
	err := s.store.update(func(st *State) error {
		for i := range st.Feedback {
			f := &st.Feedback[i]
			if f.ID == mux.Vars(r)["id"] && f.Kind == "issue" {
				if f.Status == "converted" {
					return errors.New("此问题已转为用例")
				}
				f.Status = "converted"
				c.ProjectID = projectOfCase(*st, f.CaseID).ID
				c.Attachments = f.Attachments
				c.Expected = f.Expected
				st.Cases = append(st.Cases, c)
				return nil
			}
		}
		return errors.New("找不到待复现问题")
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 201, c)
}
func (s *Service) pairing(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" {
		st := s.store.snapshot()
		left, err := findRun(st, r.URL.Query().Get("left"))
		if err != nil {
			bad(w, err)
			return
		}
		right, err := findRun(st, r.URL.Query().Get("right"))
		if err != nil {
			bad(w, err)
			return
		}
		for _, p := range st.Pairings {
			if p.LeftID == left.ID && p.RightID == right.ID {
				reply(w, 200, p)
				return
			}
		}
		reply(w, 200, Pairing{LeftID: left.ID, RightID: right.ID, Pairs: initialPairs(left, right)})
		return
	}
	var p Pairing
	if err := decode(w, r, &p); err != nil {
		bad(w, err)
		return
	}
	st := s.store.snapshot()
	left, err := findRun(st, p.LeftID)
	if err != nil {
		bad(w, err)
		return
	}
	right, err := findRun(st, p.RightID)
	if err != nil {
		bad(w, err)
		return
	}
	if left.CaseID != right.CaseID {
		bad(w, errors.New("只允许同一用例的页面配对"))
		return
	}
	for _, pair := range p.Pairs {
		if pair.Left < 0 || pair.Left > len(left.Pages) || pair.Right < 0 || pair.Right > len(right.Pages) || (pair.Left == 0 && pair.Right == 0) {
			bad(w, errors.New("页码超出范围"))
			return
		}
	}
	err = s.store.update(func(st *State) error {
		for i := range st.Pairings {
			if st.Pairings[i].LeftID == p.LeftID && st.Pairings[i].RightID == p.RightID {
				st.Pairings[i] = p
				return nil
			}
		}
		st.Pairings = append(st.Pairings, p)
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, p)
}
func (s *Service) registerRevision(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Path      string `json:"path"`
		Name      string `json:"name"`
		Kind      string `json:"kind"`
		ProjectID string `json:"projectId"`
	}
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	if !filepath.IsAbs(b.Path) || strings.TrimSpace(b.Name) == "" {
		bad(w, errors.New("请填写绝对目录路径和版本名"))
		return
	}
	projectID := ""
	if b.Kind != "judge" {
		var err error
		if projectID, err = resolveProjectID(s.store.snapshot(), b.ProjectID); err != nil {
			bad(w, err)
			return
		}
	}
	rev, err := s.store.capture(b.Path, b.Name, "")
	if err != nil {
		bad(w, err)
		return
	}
	rev.ProjectID, rev.Creator = projectID, creatorOf(r)
	err = s.store.update(func(st *State) error {
		if b.Kind == "judge" {
			st.Judges = append(st.Judges, rev)
		} else {
			st.Revisions = append(st.Revisions, rev)
		}
		return nil
	})
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 201, rev)
}
func (s *Service) revisionFiles(w http.ResponseWriter, r *http.Request) {
	rev, err := findSnapshot(s.store.snapshot(), mux.Vars(r)["id"])
	if err != nil {
		bad(w, err)
		return
	}
	if rev.Directory == "" {
		reply(w, 200, []string{})
		return
	}
	files, err := skillFiles(rev.Directory)
	if err != nil {
		bad(w, err)
		return
	}
	docs := []string{}
	for _, f := range files {
		if allowedDocument(f) {
			docs = append(docs, f)
		}
	}
	reply(w, 200, docs)
}
func (s *Service) log(w http.ResponseWriter, r *http.Request) {
	key := mux.Vars(r)["id"]
	st := s.store.snapshot()
	path := ""
	for _, v := range st.Runs {
		if v.ID == key && v.Kind != "import" {
			path = filepath.Join(v.Directory, "engine.log")
		}
	}
	for _, v := range st.Evaluations {
		if v.ID == key {
			path = filepath.Join(s.evaluationDir(key), "engine.log")
		}
	}
	for _, v := range st.Proposals {
		if v.ID == key {
			phase := "analysis"
			if v.ApprovedAt != "" {
				phase = "apply"
			}
			path = filepath.Join(s.iterationDir(key, phase), "engine.log")
		}
	}
	if path == "" {
		reply(w, 200, map[string]string{"text": "历史导入没有本工作台的执行日志。"})
		return
	}
	raw := path
	path, err := safePath(s.store.root, raw)
	if err != nil && s.workRoot != "" { // 评价与提案目录在 work-root 下
		path, err = safePath(s.workRoot, raw)
	}
	if err != nil {
		reply(w, 200, map[string]string{"text": "尚无日志"})
		return
	}
	f, err := os.Open(path)
	if err != nil {
		bad(w, err)
		return
	}
	defer f.Close()
	info, _ := f.Stat()
	if info.Size() > 128<<10 {
		_, _ = f.Seek(-(128 << 10), io.SeekEnd)
	}
	b, err := io.ReadAll(io.LimitReader(f, 128<<10))
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, map[string]string{"text": redactLog(b), "bytes": strconv.FormatInt(info.Size(), 10)})
}
