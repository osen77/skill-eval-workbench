package workbench

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
)

func diffTestRevision(t *testing.T, id string, files map[string]string) Revision {
	t.Helper()
	dir := t.TempDir()
	for p, content := range files {
		target := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := hashDirectory(dir)
	if err != nil {
		t.Fatal(err)
	}
	return Revision{ID: id, Name: id, Directory: dir, Hash: hash}
}
func diffTestService(revisions ...Revision) *Service {
	return &Service{store: &Store{data: State{Revisions: revisions}}}
}
func TestRevisionDiffChanges(t *testing.T) {
	left := diffTestRevision(t, "left", map[string]string{"SKILL.md": "name: original\n", "refs/delete.txt": "gone", "refs/edit.txt": "old\n", "same.txt": "same"})
	right := diffTestRevision(t, "right", map[string]string{"SKILL.md": "name: original\n", "refs/add.txt": "new", "refs/edit.txt": "new\n", "same.txt": "same"})
	s := diffTestService(left, right)
	w := httptest.NewRecorder()
	s.revisionDiff(w, httptest.NewRequest("GET", "/api/revisions/diff?left=left&right=right", nil))
	if w.Code != 200 {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	var result RevisionDiff
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Left.ID != "left" || result.Right.ID != "right" || result.Scope != "source" {
		t.Fatalf("wrong metadata: %+v", result)
	}
	if result.Summary != (diffSummary{Added: 1, Deleted: 1, Modified: 1}) || len(result.Files) != 3 {
		t.Fatalf("wrong diff: %+v", result)
	}
	expected := []string{"added", "deleted", "modified"}
	for i, entry := range result.Files {
		if entry.Status != expected[i] || entry.Kind != "text" {
			t.Fatalf("wrong entry: %+v", entry)
		}
	}
	modified := result.Files[2]
	if *modified.OldText != "old\n" || *modified.NewText != "new\n" || modified.OldHash != sum([]byte("old\n")) || modified.NewSize != 4 {
		t.Fatalf("wrong contents: %+v", modified)
	}
	// Verify the wire shape independently of the Go response structs.
	var wire map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &wire)
	for _, key := range []string{"left", "right", "files", "summary"} {
		if wire[key] == nil {
			t.Fatalf("missing %s", key)
		}
	}
	w = httptest.NewRecorder()
	s.revisionDiff(w, httptest.NewRequest("GET", "/?left=left&right=left", nil))
	if !strings.Contains(w.Body.String(), `"files":[]`) {
		t.Fatal(w.Body.String())
	}
}
func TestRevisionDiffMissingSnapshot(t *testing.T) {
	good := diffTestRevision(t, "good", map[string]string{"SKILL.md": "source"})
	for _, broken := range []Revision{
		{ID: "bad", Source: good.Directory},
		{ID: "bad", Directory: good.Directory},
		{ID: "bad", Directory: filepath.Join(t.TempDir(), "missing"), Hash: "hash", Source: good.Directory},
		{ID: "bad", Directory: t.TempDir(), Hash: "hash", Source: good.Directory},
	} {
		s := diffTestService(good, broken)
		w := httptest.NewRecorder()
		s.revisionDiff(w, httptest.NewRequest("GET", "/?left=good&right=bad", nil))
		if w.Code != 400 || !strings.Contains(w.Body.String(), "完整快照") {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		w = httptest.NewRecorder()
		s.revisionFile(w, httptest.NewRequest("GET", "/?id=bad&path=SKILL.md", nil))
		if w.Code != 400 {
			t.Fatalf("Source fallback: %s", w.Body.String())
		}
	}
}
func TestRevisionFileBoundary(t *testing.T) {
	rev := diffTestRevision(t, "v", map[string]string{"SKILL.md": "safe", "refs/a.txt": "inside", "image.png": "\x89PNG\r\n\x1a\nimage"})
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("SECRET"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(rev.Directory, "escape")); err != nil {
		t.Fatal(err)
	}
	s := diffTestService(rev)
	for _, p := range []string{"../secret", filepath.Join(outside, "secret"), "escape/secret", "refs/../../secret", "refs\\a.txt", ".", "refs", ""} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/?path="+url.QueryEscape(p), nil)
		r = mux.SetURLVars(r, map[string]string{"id": "v"})
		s.revisionFile(w, r)
		if w.Code != 400 || strings.Contains(w.Body.String(), "SECRET") {
			t.Fatalf("unsafe path %q: %d %s", p, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"refs/a.txt", "image.png"} {
		w := httptest.NewRecorder()
		s.revisionFile(w, mux.SetURLVars(httptest.NewRequest("GET", "/?path="+url.QueryEscape(p), nil), map[string]string{"id": "v"}))
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", p, w.Code, w.Body.String())
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatal("missing nosniff")
		}
	}
	w := httptest.NewRecorder()
	s.revisionDiff(w, httptest.NewRequest("GET", "/?left=v&right=v", nil))
	if w.Code != 400 {
		t.Fatal("diff accepted symlink snapshot")
	}
}
func TestRevisionDiffKindsAndLimit(t *testing.T) {
	left := diffTestRevision(t, "left", map[string]string{"SKILL.md": "source"})
	right := diffTestRevision(t, "right", map[string]string{
		"SKILL.md": "source", "large.txt": strings.Repeat("x", revisionTextLimit+1),
		"image.png": "\x89PNG\r\n\x1a\nimage", "binary.dat": "abc\x00def",
		"empty.txt": "", "exact.txt": strings.Repeat("x", revisionTextLimit),
	})
	s := diffTestService(left, right)
	w := httptest.NewRecorder()
	s.revisionDiff(w, httptest.NewRequest("GET", "/?left=left&right=right", nil))
	if w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	var result RevisionDiff
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	entries := map[string]RevisionDiffEntry{}
	for _, entry := range result.Files {
		entries[entry.Path] = entry
	}
	large := entries["large.txt"]
	if large.Kind != "text" || !large.Truncated || large.NewText != nil || large.NewSize != revisionTextLimit+1 || large.Notice == "" || large.NewHash != sum([]byte(strings.Repeat("x", revisionTextLimit+1))) {
		t.Fatalf("wrong large entry: %+v", large)
	}
	if entries["binary.dat"].Kind != "binary" || entries["image.png"].Kind != "image" {
		t.Fatal("wrong kinds")
	}
	if entries["empty.txt"].NewText == nil || *entries["empty.txt"].NewText != "" {
		t.Fatal("empty text lost")
	}
	if entries["exact.txt"].NewText == nil || entries["exact.txt"].Truncated {
		t.Fatal("1 MB should be included")
	}
}
func TestRevisionDiffInvalidIDs(t *testing.T) {
	s := diffTestService()
	for _, query := range []string{"", "?left=x", "?left=x&right=y"} {
		w := httptest.NewRecorder()
		s.revisionDiff(w, httptest.NewRequest("GET", "/"+query, nil))
		if w.Code != 400 {
			t.Fatalf("%s: %d", query, w.Code)
		}
	}
}

func TestRevisionDiffJudgeSnapshots(t *testing.T) {
	left := diffTestRevision(t, "judge-a", map[string]string{"SKILL.md": "rubric: v1\n"})
	right := diffTestRevision(t, "judge-b", map[string]string{"SKILL.md": "rubric: v2\n"})
	s := &Service{store: &Store{data: State{Judges: []Revision{left, right}}}}
	w := httptest.NewRecorder()
	s.revisionDiff(w, httptest.NewRequest("GET", "/api/revisions/diff?left=judge-a&right=judge-b", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"modified":1`) {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.revisionFile(w, mux.SetURLVars(httptest.NewRequest("GET", "/?path=SKILL.md", nil), map[string]string{"id": "judge-b"}))
	if w.Code != 200 || w.Body.String() != "rubric: v2\n" {
		t.Fatalf("%d: %s", w.Code, w.Body.String())
	}
}

func TestRevisionZip(t *testing.T) {
	rev := diffTestRevision(t, "rev", map[string]string{"SKILL.md": "name: demo\n", "refs/a.md": "A"})
	rev.SkillName = "ppt 视觉"
	s := diffTestService(rev)
	w := httptest.NewRecorder()
	s.revisionZip(w, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"id": "rev"}))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), `filename="ppt-`) {
		t.Fatalf("%d %s: %s", w.Code, w.Header().Get("Content-Disposition"), w.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "ppt/SKILL.md,ppt/refs/a.md" {
		t.Fatalf("wrong entries: %v", names)
	}
	w = httptest.NewRecorder()
	s.revisionZip(w, mux.SetURLVars(httptest.NewRequest("GET", "/", nil), map[string]string{"id": "missing"}))
	if w.Code == 200 {
		t.Fatal("missing revision should fail")
	}
}
