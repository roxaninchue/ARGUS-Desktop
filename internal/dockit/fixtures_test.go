package dockit

import (
	"os"
	"strings"
	"testing"
)

// Files made by other programs (testdata/, written by reportlab, python-docx, openpyxl and python-pptx), so reading is
// checked against documents this package didn't write.

func readFixture(t *testing.T, name string, opt ReadOptions) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	d, err := Read(name, b, opt)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return d.Text
}

func wantLines(t *testing.T, name, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s: missing %q in:\n%s", name, w, got)
		}
	}
}

func TestFixturePDFBase14(t *testing.T) {
	got := readFixture(t, "reportlab-base14.pdf", ReadOptions{})
	wantLines(t, "reportlab-base14.pdf", got, "--- Page 1 ---\nLease Agreement\nTenant: Mwila Banda Rent: ZMW 4,500 per month",
		"The lease runs from 1 January 2027 to 31 December 2027.", "Deposit: two months' rent, refundable.\nNotice period: 30 days in writing.",
		"--- Page 2 ---\nPage two: signatures\nLandlord ________ Tenant ________")
	p2 := readFixture(t, "reportlab-base14.pdf", ReadOptions{Pages: "2"})
	if strings.Contains(p2, "Lease Agreement") || !strings.Contains(p2, "signatures") {
		t.Errorf("page 2 alone:\n%s", p2)
	}
}

func TestFixturePDFEmbeddedFont(t *testing.T) {
	got := readFixture(t, "reportlab-ttf.pdf", ReadOptions{})
	wantLines(t, "reportlab-ttf.pdf", got, "Unicode check: Привет мир, Ελληνικά, naïve café", "Totals: 1,250.00 → 1 300,00")
}

func TestFixtureDOCX(t *testing.T) {
	got := readFixture(t, "python-docx.docx", ReadOptions{})
	want := "# Board Minutes\n# Attendance\nPresent: Chanda, Mutale, Phiri.\nBudget approved at ZMW 120,000 for 2027.\n" +
		"- Hire two engineers\n- Open Ndola office\n- First action\n| Owner | Due |\n| Mutale | 15 Jan |\nNext meeting: 3 February."
	if got != want {
		t.Errorf("python-docx.docx:\n%s\nwant:\n%s", got, want)
	}
	// an edit of a document Word's template made keeps it readable and changes only the text asked for
	b, _ := os.ReadFile("testdata/python-docx.docx")
	out, _, err := Apply("m.docx", b, Edit{Replace: true, OldText: "ZMW 120,000", NewText: "ZMW 150,000"})
	if err != nil {
		t.Fatal(err)
	}
	d, err := Read("m.docx", out, ReadOptions{})
	if err != nil || strings.Replace(want, "120,000", "150,000", 1) != d.Text {
		t.Errorf("after edit: %v\n%s", err, d.Text)
	}
}

func TestFixtureXLSX(t *testing.T) {
	got := readFixture(t, "openpyxl.xlsx", ReadOptions{})
	wantLines(t, "openpyxl.xlsx", got, `Workbook sheets: "Sales", "Empty".`, `Sheet "Sales": 4 rows, 4 columns (range A1:D4)`,
		"1 | Date | Units | Price | Total", "2 | 2027-01-05 | 10 | 2.5 | 25 {=B2*C2}", "3 | 2027-01-06 | 4 | 3 | 12 {=B3*C3}",
		"4 | Sum | 14 {=SUM(B2:B3)} |  | 37 {=SUM(D2:D3)}")
	if e := readFixture(t, "openpyxl.xlsx", ReadOptions{Sheet: "Empty"}); !strings.HasSuffix(e, `Sheet "Empty" is empty.`) {
		t.Errorf("empty sheet: %q", e)
	}
	b, _ := os.ReadFile("testdata/openpyxl.xlsx")
	out, _, err := Apply("s.xlsx", b, Edit{Cells: CellEdit{Cells: map[string]any{"B3": 6.0}}})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := Read("s.xlsx", out, ReadOptions{})
	wantLines(t, "edited openpyxl.xlsx", d.Text, "3 | 2027-01-06 | 6 | 3 | 18 {=B3*C3}", "4 | Sum | 16 {=SUM(B2:B3)} |  | 43 {=SUM(D2:D3)}")
}

func TestFixturePPTX(t *testing.T) {
	got := readFixture(t, "python-pptx.pptx", ReadOptions{})
	want := "--- Slide 1 ---\nArgus Launch\nDecember 2026\n\n--- Slide 2 ---\nPlan\nShip on the 25th\nTest everything"
	if got != want {
		t.Errorf("python-pptx.pptx:\n%q\nwant\n%q", got, want)
	}
}
