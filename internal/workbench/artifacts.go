package workbench

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var slideName = regexp.MustCompile(`^ppt/slides/slide([0-9]+)\.xml$`)
var imageName = regexp.MustCompile(`(?i)^p([0-9]+)\.(jpg|jpeg|png|webp)$`)

func readPPTX(path string) ([]Page, []Check, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, err
	}
	defer z.Close()
	pages := []Page{}
	hasPresentation := false
	native := 0
	for _, f := range z.File {
		if f.Name == "ppt/presentation.xml" {
			hasPresentation = true
		}
		m := slideName.FindStringSubmatch(f.Name)
		if m == nil {
			continue
		}
		if f.UncompressedSize64 > 8<<20 {
			return nil, nil, errors.New("单页 XML 超出读取上限")
		}
		r, e := f.Open()
		if e != nil {
			return nil, nil, e
		}
		d := xml.NewDecoder(io.LimitReader(r, 8<<20))
		texts := []string{}
		for {
			tok, e := d.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				r.Close()
				return nil, nil, e
			}
			if el, ok := tok.(xml.StartElement); ok && el.Name.Local == "t" {
				var text string
				if e = d.DecodeElement(&text, &el); e != nil {
					r.Close()
					return nil, nil, e
				}
				if strings.TrimSpace(text) != "" {
					texts = append(texts, text)
					native++
				}
			}
		}
		r.Close()
		n, _ := strconv.Atoi(m[1])
		title := fmt.Sprintf("第 %d 页", n)
		if len(texts) > 0 {
			title = texts[0]
		}
		pages = append(pages, Page{Number: n, Title: title, Text: strings.Join(texts, " ")})
	}
	if !hasPresentation || len(pages) == 0 {
		return nil, nil, errors.New("文件缺少演示文稿结构")
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Number < pages[j].Number })
	checks := []Check{{Name: "PPTX 文件结构", Status: "pass", Detail: fmt.Sprintf("ZIP/XML 可读，包含 %d 页", len(pages))}, {Name: "原生文字证据", Status: "info", Detail: fmt.Sprintf("检测到 %d 个文字片段；不代表所有图表都可编辑", native)}, {Name: "服务端 lint", Status: "unknown", Detail: "未读取逐页写入凭据，不能认定通过"}, {Name: "PowerPoint 兼容性", Status: "unknown", Detail: "未在 PowerPoint 中打开、修改并保存"}}
	return pages, checks, nil
}
func readXLSX(path string) ([]Page, []Check, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, nil, err
	}
	defer z.Close()

	var sheets []string
	var workbookFound bool
	for _, f := range z.File {
		if f.Name == "xl/workbook.xml" {
			workbookFound = true
			if f.UncompressedSize64 > 8<<20 {
				return nil, nil, errors.New("工作簿 XML 超出读取上限")
			}
			r, e := f.Open()
			if e != nil {
				return nil, nil, e
			}
			d := xml.NewDecoder(io.LimitReader(r, 8<<20))
			for {
				tok, e := d.Token()
				if e == io.EOF {
					break
				}
				if e != nil {
					r.Close()
					return nil, nil, e
				}
				if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "sheet" {
					var name string
					hidden := false
					for _, attr := range se.Attr {
						if attr.Name.Local == "name" {
							name = attr.Value
						} else if attr.Name.Local == "state" && (attr.Value == "hidden" || attr.Value == "veryHidden") {
							hidden = true
						}
					}
					if name != "" && !hidden {
						sheets = append(sheets, name)
					}
				}
			}
			r.Close()
			break
		}
	}
	if !workbookFound || len(sheets) == 0 {
		return nil, nil, errors.New("文件缺少工作簿结构")
	}

	native := 0
	for _, f := range z.File {
		if f.Name == "xl/sharedStrings.xml" || strings.HasPrefix(f.Name, "xl/worksheets/sheet") {
			if f.UncompressedSize64 > 16<<20 {
				continue
			}
			r, e := f.Open()
			if e != nil {
				continue
			}
			d := xml.NewDecoder(io.LimitReader(r, 16<<20))
			for {
				tok, e := d.Token()
				if e != nil {
					break
				}
				if se, ok := tok.(xml.StartElement); ok && (se.Name.Local == "t" || se.Name.Local == "v") {
					var text string
					if e := d.DecodeElement(&text, &se); e == nil && strings.TrimSpace(text) != "" {
						native++
					}
				}
			}
			r.Close()
		}
	}

	pages := make([]Page, len(sheets))
	for i, name := range sheets {
		pages[i] = Page{
			Number: i + 1,
			Title:  name,
		}
	}

	checks := []Check{
		{Name: "XLSX 文件结构", Status: "pass", Detail: fmt.Sprintf("ZIP/XML 可读，包含 %d 个工作表", len(pages))},
		{Name: "原生文字证据", Status: "info", Detail: fmt.Sprintf("检测到 %d 个数据/文字片段", native)},
		{Name: "Excel 兼容性", Status: "unknown", Detail: "未在 Excel 中打开、修改并保存"},
	}
	return pages, checks, nil
}
func artifact(path, kind string) (Artifact, error) {
	info, err := os.Stat(path)
	if err != nil {
		return Artifact{}, err
	}
	return Artifact{ID: id("a"), Name: filepath.Base(path), Path: path, Kind: kind, Size: info.Size()}, nil
}
func collectArtifacts(directory string) ([]Page, []Artifact, []Check, error) {
	files, err := os.ReadDir(directory)
	if err != nil {
		return nil, nil, nil, err
	}
	var pptx, pdf, xlsx string
	// slides.json 是只有飞书幻灯片时的交付：记录幻灯片链接，页面来自收集后截取的 screens/。
	slides := filepath.Join(directory, "slides.json")
	if info, e := os.Stat(slides); e != nil || info.IsDir() {
		slides = ""
	}
	for _, f := range files {
		ext := filepath.Ext(f.Name())
		if !f.IsDir() && strings.EqualFold(ext, ".pptx") && pptx == "" {
			pptx = filepath.Join(directory, f.Name())
		}
		if !f.IsDir() && strings.EqualFold(ext, ".xlsx") && xlsx == "" {
			xlsx = filepath.Join(directory, f.Name())
		}
		if !f.IsDir() && strings.EqualFold(ext, ".pdf") && pdf == "" {
			pdf = filepath.Join(directory, f.Name())
		}
	}
	screenshots, _ := os.ReadDir(filepath.Join(directory, "screens"))
	var pages []Page
	var checks []Check
	var a Artifact
	if pptx != "" {
		if _, err = safePath(directory, pptx); err != nil {
			return nil, nil, nil, err
		}
		if pages, checks, err = readPPTX(pptx); err != nil {
			return nil, nil, nil, err
		}
		if a, err = artifact(pptx, "pptx"); err != nil {
			return nil, nil, nil, err
		}
	} else if xlsx != "" {
		if _, err = safePath(directory, xlsx); err != nil {
			return nil, nil, nil, err
		}
		if pages, checks, err = readXLSX(xlsx); err != nil {
			return nil, nil, nil, err
		}
		if a, err = artifact(xlsx, "xlsx"); err != nil {
			return nil, nil, nil, err
		}
	} else if source := pdf + slides; source != "" {
		// 只有 PDF 或飞书幻灯片链接的交付：页面来自 screens/ 下的逐页图，不解析文字。
		if pdf != "" {
			source = pdf
		}
		if _, err = safePath(directory, source); err != nil {
			return nil, nil, nil, err
		}
		for _, f := range screenshots {
			if m := imageName.FindStringSubmatch(f.Name()); m != nil && !f.IsDir() {
				n, _ := strconv.Atoi(m[1])
				pages = append(pages, Page{Number: n, Title: fmt.Sprintf("第 %d 页", n)})
			}
		}
		if len(pages) == 0 {
			return nil, nil, nil, errors.New("只有 PDF 或幻灯片链接时需要 screens/ 下的逐页图")
		}
		sort.Slice(pages, func(i, j int) bool { return pages[i].Number < pages[j].Number })
		kind := "PDF"
		if pdf == "" {
			kind = "飞书幻灯片"
		}
		checks = []Check{{Name: "PPTX 文件结构", Status: "unknown", Detail: "只有" + kind + "交付，没有 PPTX，未检查可编辑性"}}
		if a, err = artifact(source, "file"); err != nil {
			return nil, nil, nil, err
		}
	} else {
		return nil, nil, nil, errors.New("运行目录没有 PPTX、XLSX、PDF 或 slides.json 产物")
	}
	arts := []Artifact{a}
	for _, f := range screenshots {
		m := imageName.FindStringSubmatch(f.Name())
		if m == nil || f.IsDir() {
			continue
		}
		path := filepath.Join(directory, "screens", f.Name())
		if _, err = safePath(directory, path); err != nil {
			return nil, nil, nil, err
		}
		a, err = artifact(path, "image")
		if err != nil {
			return nil, nil, nil, err
		}
		arts = append(arts, a)
		n, _ := strconv.Atoi(m[1])
		matched := false
		for i := range pages {
			if pages[i].Number == n {
				pages[i].ArtifactID = a.ID
				matched = true
			}
		}
		if !matched {
			pages = append(pages, Page{Number: n, Title: fmt.Sprintf("第 %d 页", n), ArtifactID: a.ID})
		}
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Number < pages[j].Number })
	count := 0
	for _, p := range pages {
		if p.ArtifactID != "" {
			count++
		}
	}
	shot := "在线截图"
	if pptx == "" && xlsx != "" {
		shot = "工作表逐页图"
	} else if pptx == "" && pdf != "" {
		shot = "PDF 逐页图"
	} else if pptx == "" {
		shot = "飞书幻灯片截图（收集后截取）"
	}
	status := "pass"
	if count != len(pages) {
		status = "unknown"
	}
	checks = append(checks, Check{Name: "逐页截图", Status: status, Detail: fmt.Sprintf("%d / %d 页有%s", count, len(pages), shot)})
	for _, name := range []string{"run-log.md", "artifact-manifest.json", "results.json"} {
		p := filepath.Join(directory, name)
		if _, e := safePath(directory, p); e == nil {
			a, e := artifact(p, "file")
			if e == nil {
				arts = append(arts, a)
			}
		}
	}
	return pages, arts, checks, nil
}

// bootstrap 只在首次启动、且有 ppt-optimization 示例目录时导入首例；没有就保持空平台。
func (s *Store) bootstrap(pptRoot string) error {
	if pptRoot == "" || len(s.snapshot().Cases) > 0 {
		return nil
	}
	current, err := s.capture(filepath.Join(pptRoot, "skill-version", "1.0.48-k12-minimal"), "1.0.48 · minimal", "")
	if err != nil {
		return err
	}
	c := Case{ID: "case-unit5", Name: "There is a big bed", Prompt: "帮我做一个 PEP 五年级英语上册 Unit 5 There is a big bed Part A Let's learn 的课件", CreatedAt: now()}
	revisions := []Revision{current}
	runs := []Run{}
	for _, suffix := range []string{"r1", "r2"} {
		dir := filepath.Join(pptRoot, "runs", "2026-10-29-sol-k12"+suffix+"-c3-en-pep5-u5")
		pages, arts, checks, e := collectArtifacts(dir)
		if e != nil {
			return fmt.Errorf("导入 %s: %w", suffix, e)
		}
		r := Revision{ID: "historical-" + suffix, Name: "1.0.48-k12" + suffix, SkillName: "ppt", Source: "历史产物记录；运行时完整 skill 快照未恢复", CreatedAt: "2026-10-29T00:00:00Z"}
		revisions = append(revisions, r)
		metadata := struct {
			Model string `json:"model_requested"`
		}{}
		if b, e := os.ReadFile(filepath.Join(dir, "eval_metadata.json")); e == nil {
			_ = json.Unmarshal(b, &metadata)
		}
		model := metadata.Model
		if model == "" {
			model = "未知"
		}
		runs = append(runs, Run{ID: "import-" + suffix, CaseID: c.ID, RevisionID: r.ID, Label: "k12" + suffix, Status: "imported", Kind: "import", Environment: "本机 Claude Code · 历史导入", Model: model, CreatedAt: "2026-10-29T00:00:00Z", Directory: dir, Pages: pages, Artifacts: arts, Checks: checks})
	}
	return s.update(func(st *State) error {
		st.Revisions = revisions
		st.Cases = []Case{c}
		st.Runs = runs
		st.BaselineID = current.ID
		return nil
	})
}
func initialPairs(left, right Run) []Pair {
	used := map[int]bool{}
	pairs := []Pair{}
	for _, l := range left.Pages {
		matched := 0
		best := 0.0
		for _, r := range right.Pages {
			if used[r.Number] {
				continue
			}
			score := titleSimilarity(l.Title, r.Title)
			if l.Text != "" && r.Text != "" {
				score = .2*score + .8*titleSimilarity(l.Text, r.Text)
			}
			if score > best {
				best = score
				matched = r.Number
			}
		}
		if best < 0.28 {
			matched = 0
		}
		if matched != 0 {
			used[matched] = true
		}
		pairs = append(pairs, Pair{Left: l.Number, Right: matched})
	}
	for _, r := range right.Pages {
		if !used[r.Number] {
			pairs = append(pairs, Pair{Right: r.Number})
		}
	}
	return pairs
}

var contentWords = regexp.MustCompile(`[a-z0-9]+|[\p{Han}]+`)

func titleSimilarity(a, b string) float64 {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return 0
	}
	if strings.EqualFold(a, b) {
		return 1
	}
	tokens := func(text string) map[string]bool {
		set := map[string]bool{}
		for _, word := range contentWords.FindAllString(strings.ToLower(text), -1) {
			if word == "the" || word == "and" || word == "a" || word == "is" || word == "to" {
				continue
			}
			runes := []rune(word)
			if runes[0] > 127 && len(runes) > 1 {
				for i := 0; i < len(runes)-1; i++ {
					set[string(runes[i:i+2])] = true
				}
			} else {
				set[word] = true
			}
		}
		return set
	}
	set, other := tokens(a), tokens(b)
	intersection := 0
	for word := range other {
		if set[word] {
			intersection++
		}
	}
	if len(set)+len(other) == 0 {
		return 0
	}
	return float64(2*intersection) / float64(len(set)+len(other))
}
