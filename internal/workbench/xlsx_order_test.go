package workbench

import "testing"

func TestOrderXLSXPagesFollowsManifestTitles(t *testing.T) {
	pages := []Page{{Number: 1, Title: "入库表"}, {Number: 2, Title: "出库表"}, {Number: 3, Title: "汇总表"}}
	manifest := []RenderPage{{Number: 1, Title: "汇总表"}, {Number: 2, Title: "入库表"}, {Number: 3, Title: "出库表"}}
	got := orderXLSXPages(pages, manifest)
	want := []string{"汇总表", "入库表", "出库表"}
	for i, p := range got {
		if p.Title != want[i] || p.Number != i+1 {
			t.Fatalf("page %d = %+v, want %s", i, p, want[i])
		}
	}
}

func TestOrderXLSXPagesKeepsWorkbookOrderOnMismatch(t *testing.T) {
	pages := []Page{{Number: 1, Title: "A"}, {Number: 2, Title: "B"}}
	for _, manifest := range [][]RenderPage{
		{{Number: 1}, {Number: 2}},
		{{Number: 1, Title: "B"}, {Number: 2, Title: "C"}},
		{{Number: 1, Title: "B"}, {Number: 2, Title: "B"}},
	} {
		got := orderXLSXPages(pages, manifest)
		if got[0].Title != "A" || got[1].Title != "B" {
			t.Fatalf("manifest %+v reordered to %+v", manifest, got)
		}
	}
}
