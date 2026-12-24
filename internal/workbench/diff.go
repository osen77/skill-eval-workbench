package workbench

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/gorilla/mux"
)

const revisionTextLimit = 1 << 20

// RevisionDiff compares source snapshots, not the renamed/adapted runtime skill.
// Text is returned verbatim for a frontend line diff; no quadratic LCS table is built.
type RevisionDiff struct {
	Left      diffRevisionMeta    `json:"left"`
	Right     diffRevisionMeta    `json:"right"`
	Summary   diffSummary         `json:"summary"`
	Scope     string              `json:"scope"`
	TextLimit int                 `json:"textLimit"`
	Files     []RevisionDiffEntry `json:"files"`
}
type RevisionDiffEntry struct {
	Path      string  `json:"path"`
	Status    string  `json:"status"`
	Kind      string  `json:"kind"`
	OldHash   string  `json:"oldHash"`
	NewHash   string  `json:"newHash"`
	OldSize   int64   `json:"oldSize"`
	NewSize   int64   `json:"newSize"`
	OldText   *string `json:"oldText,omitempty"`
	NewText   *string `json:"newText,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Notice    string  `json:"notice,omitempty"`
}
type diffRevisionMeta struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Hash string `json:"hash"`
}
type diffSummary struct {
	Added    int `json:"added"`
	Deleted  int `json:"deleted"`
	Modified int `json:"modified"`
}
type RevisionDiffFile struct {
	Hash           string  `json:"hash"`
	Size           int64   `json:"size"`
	Kind           string  `json:"kind"`
	Content        *string `json:"content,omitempty"`
	ContentOmitted string  `json:"contentOmitted,omitempty"`
}

// OpenRoot confines every subsequent open (including symlink resolution) to this
// snapshot, avoiding the check-then-open race of EvalSymlinks + os.Open.
func openDiffSnapshot(rev Revision) (*os.Root, error) {
	if rev.Directory == "" || rev.Hash == "" {
		return nil, fmt.Errorf("版本 %s 缺少完整快照，不能比较或读取文件；不会使用 Source 替代", rev.ID)
	}
	root, err := os.OpenRoot(rev.Directory)
	if err != nil {
		return nil, fmt.Errorf("版本 %s 的完整快照不可用: %w", rev.ID, err)
	}
	info, err := root.Lstat("SKILL.md")
	if err != nil || !info.Mode().IsRegular() {
		root.Close()
		return nil, fmt.Errorf("版本 %s 的完整快照缺少常规文件 SKILL.md", rev.ID)
	}
	return root, nil
}

func (s *Service) revisionDiff(w http.ResponseWriter, r *http.Request) {
	leftID, rightID := r.URL.Query().Get("left"), r.URL.Query().Get("right")
	if leftID == "" || rightID == "" {
		bad(w, errors.New("必须提供 left 和 right 版本 ID"))
		return
	}
	st := s.store.snapshot()
	left, err := findSnapshot(st, leftID)
	if err != nil {
		bad(w, err)
		return
	}
	right, err := findSnapshot(st, rightID)
	if err != nil {
		bad(w, err)
		return
	}
	oldFiles, err := readDiffSnapshot(left)
	if err != nil {
		bad(w, err)
		return
	}
	newFiles, err := readDiffSnapshot(right)
	if err != nil {
		bad(w, err)
		return
	}
	paths := make([]string, 0, len(oldFiles)+len(newFiles))
	for p := range oldFiles {
		paths = append(paths, p)
	}
	for p := range newFiles {
		if _, ok := oldFiles[p]; !ok {
			paths = append(paths, p)
		}
	}
	sort.Strings(paths)
	result := RevisionDiff{Left: diffRevisionMeta{left.ID, left.Name, left.Hash}, Right: diffRevisionMeta{right.ID, right.Name, right.Hash}, Scope: "source", TextLimit: revisionTextLimit, Files: []RevisionDiffEntry{}}
	for _, p := range paths {
		old, next := oldFiles[p], newFiles[p]
		if old != nil && next != nil && old.Hash == next.Hash {
			continue
		}
		entry := RevisionDiffEntry{Path: p, Status: "modified"}
		if old != nil {
			entry.OldHash, entry.OldSize, entry.OldText = old.Hash, old.Size, old.Content
		}
		if next != nil {
			entry.NewHash, entry.NewSize, entry.NewText = next.Hash, next.Size, next.Content
		}
		switch {
		case old == nil:
			entry.Status = "added"
			result.Summary.Added++
		case next == nil:
			entry.Status = "deleted"
			result.Summary.Deleted++
		default:
			result.Summary.Modified++
		}
		for _, side := range []*RevisionDiffFile{old, next} {
			if side != nil && side.ContentOmitted != "" {
				entry.Truncated = true
				entry.Notice = side.ContentOmitted
			}
		}
		entry.Kind = "text"
		for _, f := range []*RevisionDiffFile{old, next} {
			if f == nil {
				continue
			}
			if f.Kind == "binary" {
				entry.Kind = "binary"
				break
			}
			if f.Kind == "image" {
				entry.Kind = "image"
			}
		}
		result.Files = append(result.Files, entry)
	}
	reply(w, http.StatusOK, result)
}

func readDiffSnapshot(rev Revision) (map[string]*RevisionDiffFile, error) {
	root, err := openDiffSnapshot(rev)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	files := map[string]*RevisionDiffFile{}
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("快照不接受符号链接: %s", p)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("快照包含不支持的文件: %s", p)
		}
		f, err := root.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("不是常规文件: %s", p)
		}
		// Retain at most 1 MB + 1 byte while streaming the hash of the entire file.
		prefix, err := io.ReadAll(io.LimitReader(f, revisionTextLimit+1))
		if err != nil {
			return err
		}
		h := sha256.New()
		_, _ = h.Write(prefix)
		remaining, err := io.Copy(h, f)
		if err != nil {
			return err
		}
		size := int64(len(prefix)) + remaining
		item := &RevisionDiffFile{Hash: hex.EncodeToString(h.Sum(nil)), Size: size, Kind: diffFileKind(p, prefix, size > revisionTextLimit)}
		if item.Kind == "text" {
			if size > revisionTextLimit {
				item.ContentOmitted = "文本超过 1 MB，未返回内容"
			} else {
				content := string(prefix)
				item.Content = &content
			}
		}
		files[p] = item
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("版本 %s 的完整快照无法读取: %w", rev.ID, err)
	}
	return files, nil
}

func diffFileKind(name string, b []byte, truncated bool) string {
	sample := b
	if len(sample) > 512 {
		sample = sample[:512]
	}
	mime := http.DetectContentType(sample)
	if strings.HasPrefix(mime, "image/") {
		return "image"
	}
	// SVG is text at the byte level but should be offered as an image preview.
	if strings.EqualFold(path.Ext(name), ".svg") && bytes.Contains(bytes.ToLower(sample), []byte("<svg")) {
		return "image"
	}
	// A limited read can end in the middle of a UTF-8 rune.
	text := b
	if truncated {
		for n := 0; n < utf8.UTFMax && len(text) > 0 && !utf8.Valid(text); n++ {
			text = text[:len(text)-1]
		}
	}
	if !utf8.Valid(text) {
		return "binary"
	}
	for _, c := range text {
		if c < 32 && c != '\n' && c != '\r' && c != '\t' && c != '\f' {
			return "binary"
		}
	}
	return "text"
}

// revisionFile accepts /revisions/{id}/file?path=relative/path (or ?id=ID).
// It never accepts a filesystem root or falls back to Revision.Source.
func (s *Service) revisionFile(w http.ResponseWriter, r *http.Request) {
	revisionID := mux.Vars(r)["id"]
	if revisionID == "" {
		revisionID = r.URL.Query().Get("id")
	}
	rel := r.URL.Query().Get("path")
	if revisionID == "" || rel == "" || rel == "." || !fs.ValidPath(rel) || strings.Contains(rel, "\\") {
		bad(w, errors.New("必须提供版本 ID 和快照内的相对文件路径"))
		return
	}
	rev, err := findSnapshot(s.store.snapshot(), revisionID)
	if err != nil {
		bad(w, err)
		return
	}
	root, err := openDiffSnapshot(rev)
	if err != nil {
		bad(w, err)
		return
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		bad(w, errors.New("快照文件不存在或路径超出快照根目录"))
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		bad(w, errors.New("只能读取快照内的常规文件"))
		return
	}
	// Force downloads for active formats (HTML/SVG), while raster images can be
	// previewed inline. Never execute snapshot content under the app's origin.
	sample := make([]byte, 512)
	n, err := f.Read(sample)
	if err != nil && err != io.EOF {
		bad(w, err)
		return
	}
	if _, err = f.Seek(0, io.SeekStart); err != nil {
		bad(w, err)
		return
	}
	mime := http.DetectContentType(sample[:n])
	if !strings.HasPrefix(mime, "image/") || mime == "image/svg+xml" {
		mime = "application/octet-stream"
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, path.Base(rel), info.ModTime(), f)
}

// revisionZip 把冻结快照打成 zip 下载：包内顶层目录是 skill 名，只收常规文件，遇到符号链接直接拒绝。
func (s *Service) revisionZip(w http.ResponseWriter, r *http.Request) {
	rev, err := findSnapshot(s.store.snapshot(), mux.Vars(r)["id"])
	if err != nil {
		bad(w, err)
		return
	}
	root, err := openDiffSnapshot(rev)
	if err != nil {
		bad(w, err)
		return
	}
	defer root.Close()
	name := safeFileName(rev.SkillName)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	err = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("快照不接受符号链接: %s", p)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("快照包含不支持的文件: %s", p)
		}
		f, err := root.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		zf, err := zw.CreateHeader(&zip.FileHeader{Name: path.Join(name, p), Method: zip.Deflate, Modified: info.ModTime()})
		if err != nil {
			return err
		}
		_, err = io.Copy(zf, f)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		reply(w, 500, map[string]string{"error": "打包快照失败：" + err.Error()})
		return
	}
	short := rev.Hash
	if len(short) > 8 {
		short = short[:8]
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.zip"`, name, short))
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(buf.Bytes())
}

// safeFileName 只保留字母、数字和 . _ -，用于下载文件名和 zip 顶层目录。
func safeFileName(s string) string {
	b := strings.Builder{}
	for _, c := range s {
		if c < 128 && (c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			b.WriteRune(c)
		} else {
			b.WriteRune('-')
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "skill"
	}
	return out
}
