package workbench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gorilla/mux"
)

type RenderPage struct {
	Number int    `json:"number"`
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Title  string `json:"title,omitempty"`
}
type RenderManifest struct {
	SourceArtifactID string       `json:"sourceArtifactId"`
	SourceSHA256     string       `json:"sourceSha256"`
	Renderer         string       `json:"renderer"`
	RendererVersion  string       `json:"rendererVersion"`
	RenderedAt       string       `json:"renderedAt"`
	Pages            []RenderPage `json:"pages"`
}
type screenshotRequest struct {
	ReplacesFingerprint string         `json:"replacesFingerprint"`
	Force               bool           `json:"force,omitempty"`
	Directory           string         `json:"directory"`
	Manifest            RenderManifest `json:"manifest"`
}

func renderFingerprint(m RenderManifest) string {
	m.RenderedAt = ""
	b, _ := json.Marshal(m)
	return sum(b)
}
func (s *Service) agentScreenshots(w http.ResponseWriter, r *http.Request) {
	var b screenshotRequest
	if err := decode(w, r, &b); err != nil {
		bad(w, err)
		return
	}
	run, err := s.attachScreenshots(mux.Vars(r)["id"], b)
	if err != nil {
		bad(w, err)
		return
	}
	reply(w, 200, run)
}
func (s *Service) attachScreenshots(runID string, b screenshotRequest) (Run, error) {
	var result Run
	err := s.store.update(func(st *State) error {
		run, err := findRun(*st, runID)
		if err != nil {
			return err
		}
		if !agentFinished(run) {
			return errors.New("先导入原始产物，再补充截图")
		}
		dir, err := s.screenshotRunDir(run)
		if err != nil {
			return err
		}
		var source Artifact
		for _, a := range run.Artifacts {
			if a.ID == b.Manifest.SourceArtifactID && (a.Kind == "pptx" || a.Kind == "xlsx") {
				source = a
			}
		}
		if source.ID == "" {
			return errors.New("源 PPTX 或 XLSX 不属于此运行")
		}
		sourcePath, err := safePath(dir, source.Path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(sourcePath)
		if err != nil {
			return err
		}
		if sum(raw) != b.Manifest.SourceSHA256 {
			return errors.New("源文件 hash 不匹配")
		}
		if run.Render != nil {
			if !b.Force && renderFingerprint(*run.Render) == renderFingerprint(b.Manifest) {
				result = run
				return nil
			}
			fingerprintMatch := b.ReplacesFingerprint == renderFingerprint(*run.Render)
			if (!b.Force && !fingerprintMatch) || run.Render.SourceArtifactID != b.Manifest.SourceArtifactID || run.Render.SourceSHA256 != b.Manifest.SourceSHA256 {
				return errors.New("已有不同截图清单；修复需提供当前清单指纹且保持源文件不变")
			}
		}
		if source.Kind == "xlsx" {
			xlsxPages, _, err := readXLSX(sourcePath)
			if err != nil {
				return err
			}
			if len(xlsxPages) != len(b.Manifest.Pages) {
				return fmt.Errorf("XLSX 可见工作表数 (%d) 与渲染页数 (%d) 不一致", len(xlsxPages), len(b.Manifest.Pages))
			}
			run.Pages = orderXLSXPages(xlsxPages, b.Manifest.Pages)
		} else if len(b.Manifest.Pages) != len(run.Pages) || len(run.Pages) == 0 {
			return errors.New("截图页数与源文件不一致")
		}
		if (b.Manifest.Renderer != "@web-ppt/core" && b.Manifest.Renderer != "libreoffice") || b.Manifest.RendererVersion == "" {
			return errors.New("未知截图渲染器")
		}
		if _, err := time.Parse(time.RFC3339Nano, b.Manifest.RenderedAt); err != nil {
			return errors.New("截图时间无效")
		}
		if !filepath.IsAbs(b.Directory) {
			return errors.New("截图目录必须为绝对路径")
		}
		info, err := os.Lstat(b.Directory)
		if err != nil {
			return err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return errors.New("截图源目录不可为符号链接")
		}
		stage, err := os.MkdirTemp(dir, ".screens-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(stage)
		seen := map[int]bool{}
		var total int64
		for _, p := range b.Manifest.Pages {
			if p.Number < 1 || p.Number > len(run.Pages) || seen[p.Number] || p.Path != fmt.Sprintf("p%02d.png", p.Number) {
				return errors.New("截图页码或文件名无效")
			}
			seen[p.Number] = true
			path := filepath.Join(b.Directory, p.Path)
			stat, err := os.Lstat(path)
			if err != nil {
				return err
			}
			if !stat.Mode().IsRegular() || stat.Size() > 16<<20 {
				return errors.New("截图不是普通图片或超过大小限制")
			}
			total += stat.Size()
			if total > 256<<20 {
				return errors.New("截图总大小超限")
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if sum(data) != p.SHA256 {
				return errors.New("截图 hash 不匹配")
			}
			config, err := png.DecodeConfig(bytes.NewReader(data))
			if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 || config.Width*config.Height > 32_000_000 {
				return errors.New("截图尺寸无效")
			}
			if _, err := png.Decode(bytes.NewReader(data)); err != nil {
				return errors.New("截图 PNG 无法解码")
			}
			if err := os.WriteFile(filepath.Join(stage, p.Path), data, 0600); err != nil {
				return err
			}
		}
		if err := writeJSON(filepath.Join(stage, "render-manifest.json"), b.Manifest); err != nil {
			return err
		}
		final := filepath.Join(dir, "rendered-screens-"+renderFingerprint(b.Manifest)[:16])
		if _, err := os.Lstat(final); !errors.Is(err, os.ErrNotExist) {
			if b.Force {
				_ = os.RemoveAll(final)
			} else {
				return errors.New("补图目录已存在，请核对已有补充记录")
			}
		}
		if err := os.Rename(stage, final); err != nil {
			return err
		}
		imageSource := "本机浏览器渲染"
		if b.Manifest.Renderer == "libreoffice" {
			imageSource = "本机 LibreOffice 渲染"
		}
		isReplacement := b.Force || b.ReplacesFingerprint != ""
		for i := range run.Pages {
			if run.Pages[i].ArtifactID != "" && (!isReplacement || (run.Pages[i].ImageSource != "本机浏览器渲染" && run.Pages[i].ImageSource != "本机 LibreOffice 渲染")) {
				continue
			}
			a, err := artifact(filepath.Join(final, fmt.Sprintf("p%02d.png", run.Pages[i].Number)), "image")
			if err != nil {
				return err
			}
			run.Artifacts = append(run.Artifacts, a)
			run.Pages[i].ArtifactID = a.ID
			run.Pages[i].ImageSource = imageSource
		}
		manifestArtifact, err := artifact(filepath.Join(final, "render-manifest.json"), "file")
		if err != nil {
			return err
		}
		run.Artifacts = append(run.Artifacts, manifestArtifact)
		run.Render = &b.Manifest
		updated := false
		for i := range run.Checks {
			if run.Checks[i].Name == "逐页截图" {
				if b.Manifest.Renderer == "libreoffice" {
					run.Checks[i] = Check{Name: "逐页截图", Status: "recorded", Detail: fmt.Sprintf("%d / %d 页可预览，缺图由 LibreOffice 本机补充渲染", len(run.Pages), len(run.Pages))}
				} else {
					run.Checks[i] = Check{Name: "逐页截图", Status: "recorded", Detail: fmt.Sprintf("%d / %d 页可预览，缺图由 @web-ppt/core 本机补充渲染；非原始在线截图，不能证明 PowerPoint 保真", len(run.Pages), len(run.Pages))}
				}
				updated = true
			}
		}
		if !updated {
			run.Checks = append(run.Checks, Check{Name: "逐页截图", Status: "recorded", Detail: "已补充本机渲染页图，非原始在线截图"})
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

// 补图支持豆包运行、本机导入运行（手动取回的 PPTX 导入后也要能补页图）和已完成的本机生成运行。
func (s *Service) screenshotRunDir(run Run) (string, error) {
	if run.Kind == "doubao" {
		return s.agentRunDir(run)
	}
	root := s.store.root
	expected := filepath.Join(root, "runs", run.ID)
	// 本机生成运行（xlsx 产物不带页图）也能补图：目录在 work-root 或 runs/ 下，按生成时的规则核对。
	if run.Kind == "generation" && s.workRoot != "" {
		root, expected = s.workRoot, filepath.Join(s.workRoot, run.ID)
	}
	if (run.Kind != "import" && run.Kind != "generation") || !agentDirName.MatchString(run.ID) || filepath.Clean(run.Directory) != expected {
		return "", errors.New("只能给豆包、导入或本机生成运行补图")
	}
	if run.Kind == "generation" && run.Status != "completed" {
		return "", errors.New("只能给已完成的本机生成运行补图")
	}
	info, err := os.Lstat(expected)
	if err != nil {
		return "", err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("Run 目录无效")
	}
	return safePath(root, expected)
}

// orderXLSXPages 按清单标题重排工作表页（仅调整展示顺序，如把汇总页放到第一页）；
// 标题缺失或与可见工作表集合不一致时保持工作簿顺序。
func orderXLSXPages(pages []Page, manifest []RenderPage) []Page {
	byTitle := make(map[string]Page, len(pages))
	for _, p := range pages {
		byTitle[p.Title] = p
	}
	if len(byTitle) != len(pages) || len(manifest) != len(pages) {
		return pages
	}
	ordered := make([]Page, len(pages))
	used := map[string]bool{}
	for _, m := range manifest {
		p, ok := byTitle[m.Title]
		if !ok || used[m.Title] || m.Number < 1 || m.Number > len(pages) {
			return pages
		}
		used[m.Title] = true
		p.Number = m.Number
		ordered[m.Number-1] = p
	}
	return ordered
}
