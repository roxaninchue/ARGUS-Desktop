package dockit

import (
	"os"
	"strings"
	"testing"
)

func TestXLSXGrid(t *testing.T) {
	data, err := BuildXLSX([]Sheet{
		{Name: "Sales", Rows: [][]any{{"Item", "Qty", "Total"}, {"Pens", 3, "=B2*2"}, {"Ink"}}},
		{Name: "Notes", Rows: [][]any{{"hello"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	g, err := XLSXGrid(data, "", 10, 10)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(g.Sheets, ",") != "Sales,Notes" || g.Sheet != "Sales" {
		t.Fatalf("sheets %v / %q", g.Sheets, g.Sheet)
	}
	if g.TotalRows != 3 || g.TotalCols != 3 || g.Cols != 3 || len(g.Rows) != 3 {
		t.Fatalf("size: %+v", g)
	}
	if g.Rows[0][0] != "Item" || g.Rows[1][1] != "3" || len(g.Rows[2]) != 3 || g.Rows[2][1] != "" {
		t.Fatalf("cells: %q", g.Rows)
	}
	g2, err := XLSXGrid(data, "notes", 10, 10)
	if err != nil || g2.Sheet != "Notes" || g2.Rows[0][0] != "hello" {
		t.Fatalf("named sheet: %+v %v", g2, err)
	}
	if _, err := XLSXGrid(data, "Nope", 10, 10); err == nil || !strings.Contains(err.Error(), "no sheet called") {
		t.Fatalf("missing sheet: %v", err)
	}
	cut, _ := XLSXGrid(data, "", 2, 2)
	if len(cut.Rows) != 2 || cut.Cols != 2 || len(cut.Rows[0]) != 2 || cut.TotalRows != 3 || cut.TotalCols != 3 {
		t.Fatalf("cap: %+v", cut)
	}
	if _, err := XLSXGrid([]byte("not a zip"), "", 1, 1); err == nil {
		t.Fatal("garbage should fail")
	}
	fx, err := os.ReadFile("testdata/openpyxl.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if g, err := XLSXGrid(fx, "", 0, 0); err != nil || g.TotalRows == 0 {
		t.Fatalf("fixture: %+v %v", g, err)
	}
}

func TestPPTXSlides(t *testing.T) {
	fx, err := os.ReadFile("testdata/python-pptx.pptx")
	if err != nil {
		t.Fatal(err)
	}
	s, err := PPTXSlides(fx)
	if err != nil || len(s) == 0 || s[0].N != 1 {
		t.Fatalf("%+v %v", s, err)
	}
	doc, _ := Read("x.pptx", fx, ReadOptions{})
	if doc.Pages != len(s) {
		t.Fatalf("slides %d vs Read %d", len(s), doc.Pages)
	}
	if _, err := PPTXSlides([]byte("PK nope")); err == nil {
		t.Fatal("broken zip should fail")
	}
	if _, err := PPTXSlides(nil); err == nil {
		t.Fatal("empty should fail")
	}
}
