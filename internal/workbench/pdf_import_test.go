package workbench

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCollectArtifactsPDFOnly(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "screens"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"deck.pdf", "screens/p02.png", "screens/p01.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pages, arts, checks, err := collectArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].Number != 1 || pages[1].ArtifactID == "" {
		t.Fatalf("pages = %+v", pages)
	}
	if arts[0].Kind != "file" || checks[0].Status != "unknown" {
		t.Fatalf("arts = %+v checks = %+v", arts, checks)
	}
	if err = os.Remove(filepath.Join(dir, "deck.pdf")); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = collectArtifacts(dir); err == nil {
		t.Fatal("没有 PPTX 和 PDF 时应报错")
	}
	if err = os.WriteFile(filepath.Join(dir, "slides.json"), []byte(`{"url":"https://example.larkoffice.com/slides/x"}`), 0600); err != nil {
		t.Fatal(err)
	}
	pages, arts, checks, err = collectArtifacts(dir)
	if err != nil || len(pages) != 2 || filepath.Base(arts[0].Path) != "slides.json" || checks[len(checks)-1].Detail != "2 / 2 页有飞书幻灯片截图（收集后截取）" {
		t.Fatalf("slides: pages = %+v arts = %+v checks = %+v err = %v", pages, arts, checks, err)
	}
}

func TestCollectGeneratedFallsBackToWork(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "work", "screens"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"work/deck.pdf", "work/screens/p01.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	pages, _, checks, err := collectGenerated(dir)
	if err != nil || len(pages) != 1 || checks[len(checks)-1].Name != "产物位置" {
		t.Fatalf("pages=%v checks=%v err=%v", pages, checks, err)
	}
}
