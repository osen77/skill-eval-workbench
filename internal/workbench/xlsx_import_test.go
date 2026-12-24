package workbench

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func createTestXlsx(t *testing.T, path string) {
	t.Helper()
	buf := new(bytes.Buffer)
	zw := zip.NewWriter(buf)

	files := map[string]string{
		"xl/workbook.xml": `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheets><sheet name="总览" sheetId="1" r:id="rId1"/><sheet name="详情" sheetId="2" r:id="rId2"/><sheet name="隐藏表" sheetId="3" r:id="rId3" state="hidden"/></sheets></workbook>`,
		"xl/worksheets/sheet1.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row><c t="inlineStr"><is><t>标题文字</t></is></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml": `<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData><row><c t="inlineStr"><is><t>详情数据</t></is></c></row></sheetData></worksheet>`,
	}
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestCollectArtifactsXLSX(t *testing.T) {
	dir := t.TempDir()
	xlsxPath := filepath.Join(dir, "report.xlsx")
	createTestXlsx(t, xlsxPath)

	if err := os.MkdirAll(filepath.Join(dir, "screens"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "screens", "p01.png"), []byte("fake-png-1"), 0600); err != nil {
		t.Fatal(err)
	}

	pages, arts, checks, err := collectArtifacts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("expected 2 pages, got %d", len(pages))
	}
	if pages[0].Title != "总览" || pages[1].Title != "详情" {
		t.Fatalf("unexpected page titles: %+v", pages)
	}
	if pages[0].ArtifactID == "" {
		t.Fatalf("page 1 should have artifactID linked")
	}
	if pages[1].ArtifactID != "" {
		t.Fatalf("page 2 should not have artifactID linked yet")
	}
	if arts[0].Kind != "xlsx" {
		t.Fatalf("expected arts[0].Kind == 'xlsx', got %s", arts[0].Kind)
	}
	if checks[0].Name != "XLSX 文件结构" || checks[0].Status != "pass" {
		t.Fatalf("unexpected check: %+v", checks[0])
	}
}
