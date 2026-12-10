package dockit

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

const sampleMD = "# Quarterly Report\n\n" +
	"Revenue grew **12%** over the quarter, with *steady* demand and `api_v2` traffic up.\n" +
	"See [the dashboard](https://example.com/q3) for detail.\n\n" +
	"## Highlights\n\n" +
	"- New customers in Lusaka\n" +
	"- Churn down\n" +
	"  - Enterprise: 2%\n" +
	"  - SMB: 5%\n" +
	"- Café opening — next month\n\n" +
	"3. Third step first\n" +
	"4. Then the fourth\n\n" +
	"| Region | Revenue | Note |\n" +
	"| --- | ---: | --- |\n" +
	"| North | 1,200 | a \\| b |\n" +
	"| South | 900 | |\n\n" +
	"> Quoted remark here.\n\n" +
	"```go\nfunc main() {\n\tprintln(\"hi\")\n}\n```\n\n" +
	"---\n\n" +
	"Closing paragraph with snake_case_name intact.\n"

// ---------------- Markdown ----------------

func TestParseMarkdownBlocks(t *testing.T) {
	bs := ParseMarkdown(sampleMD)
	var kinds []BlockKind
	for _, b := range bs {
		kinds = append(kinds, b.Kind)
	}
	want := []BlockKind{BlockHeading, BlockPara, BlockHeading, BlockList, BlockList, BlockTable, BlockQuote, BlockCode, BlockRule, BlockPara}
	if fmt.Sprint(kinds) != fmt.Sprint(want) {
		t.Fatalf("kinds = %v, want %v", kinds, want)
	}
	if bs[0].Level != 1 || PlainText(bs[0].Spans) != "Quarterly Report" {
		t.Errorf("heading = %d %q", bs[0].Level, PlainText(bs[0].Spans))
	}
	list := bs[3].Items
	if len(list) != 5 || list[2].Depth != 1 || list[3].Depth != 1 || list[4].Depth != 0 {
		t.Errorf("list depths wrong: %+v", list)
	}
	ol := bs[4].Items
	if !ol[0].Ordered || ol[0].Number != 3 || ol[1].Number != 4 {
		t.Errorf("ordered list = %+v", ol)
	}
	tb := bs[5]
	if len(tb.Rows) != 3 || len(tb.Rows[1]) != 3 || PlainText(tb.Rows[1][2]) != "a | b" || PlainText(tb.Rows[2][2]) != "" {
		t.Errorf("table rows = %q", fmt.Sprint(tb.Rows))
	}
	code := bs[7]
	if len(code.Lines) != 3 || code.Lines[1] != "\tprintln(\"hi\")" {
		t.Errorf("code lines = %q", code.Lines)
	}
	if got := PlainText(bs[9].Spans); got != "Closing paragraph with snake_case_name intact." {
		t.Errorf("snake_case paragraph = %q", got)
	}
}

func TestParseInline(t *testing.T) {
	cases := []struct {
		in   string
		want string // text with markers: *b* for bold, /i/ for italic, `c` for code
	}{
		{"plain", "plain"},
		{"a **bold** word", "a *bold* word"},
		{"a __bold__ word", "a *bold* word"},
		{"an *it* and _it_", "an /it/ and /it/"},
		{"`x*y`", "`x*y`"},
		{"snake_case_name", "snake_case_name"},
		{"2 * 3 * 4", "2 * 3 * 4"},
		{"lonely **star", "lonely **star"},
		{`escaped \*not\*`, "escaped *not*"},
		{"[site](https://a.b)", "site (https://a.b)"},
		{"[https://a.b](https://a.b)", "https://a.b"},
		{"***both***", "*/both/*"},
	}
	for _, c := range cases {
		var b strings.Builder
		for _, s := range ParseInline(c.in) {
			x := s.Text
			if s.Code {
				x = "`" + x + "`"
			}
			if s.Italic {
				x = "/" + x + "/"
			}
			if s.Bold {
				x = "*" + x + "*"
			}
			b.WriteString(x)
		}
		if b.String() != c.want {
			t.Errorf("ParseInline(%q) = %q, want %q", c.in, b.String(), c.want)
		}
	}
}

// ---------------- PDF ----------------

// checkPDFStructure checks every xref offset points at its object and the trailer's startxref points at the xref.
func checkPDFStructure(t *testing.T, data []byte) {
	t.Helper()
	s := string(data)
	if !strings.HasPrefix(s, "%PDF-1.4\n") || !strings.HasSuffix(s, "%%EOF\n") {
		t.Fatalf("bad header or trailer")
	}
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindStringSubmatch(s)
	if m == nil {
		t.Fatal("no startxref")
	}
	x, _ := strconv.Atoi(m[1])
	if !strings.HasPrefix(s[x:], "xref\n0 ") {
		t.Fatalf("startxref %d doesn't point at xref", x)
	}
	lines := strings.Split(s[x:], "\n")
	n, _ := strconv.Atoi(strings.Fields(lines[1])[1])
	for i := 1; i < n; i++ {
		off, _ := strconv.Atoi(strings.Fields(lines[2+i])[0])
		if !strings.HasPrefix(s[off:], fmt.Sprintf("%d 0 obj\n", i)) {
			t.Fatalf("xref entry %d (offset %d) doesn't point at its object", i, off)
		}
	}
	// stream lengths
	for _, sm := range regexp.MustCompile(`<< /Length (\d+) >>\nstream\n`).FindAllStringSubmatchIndex(s, -1) {
		l, _ := strconv.Atoi(s[sm[2]:sm[3]])
		if !strings.HasPrefix(s[sm[1]+l:], "\nendstream") {
			t.Fatalf("stream at %d: /Length %d doesn't end at endstream", sm[0], l)
		}
	}
}

func TestBuildPDFReadsBack(t *testing.T) {
	b, err := Build("r.pdf", Content{Markdown: sampleMD})
	if err != nil {
		t.Fatal(err)
	}
	checkPDFStructure(t, b.Data)
	if !strings.HasPrefix(b.Summary, "1 page,") || !strings.Contains(b.Summary, "1 table") {
		t.Errorf("summary = %q", b.Summary)
	}
	if !bytes.Contains(b.Data, []byte("/Title (Quarterly Report)")) || !bytes.Contains(b.Data, []byte("/Producer (Argus)")) {
		t.Error("title or producer missing from the info dictionary")
	}
	d, err := Read("r.pdf", b.Data, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	flat := strings.Join(strings.Fields(d.Text), " ") // a wrapped line reads as one
	for _, want := range []string{"Quarterly Report", "Revenue grew 12% over the quarter", "steady demand", "api_v2",
		"the dashboard (https://example.com/q3)", "New customers in Lusaka", "Enterprise: 2%", "Café opening — next month",
		"3.", "Third step first", "4.", "Region", "Revenue", "North", "1,200", "a | b", "Quoted remark here.",
		`println("hi")`, "snake_case_name intact", "--- Page 1 ---"} {
		if !strings.Contains(flat, want) {
			t.Errorf("PDF text is missing %q:\n%s", want, d.Text)
		}
	}
	if d.Pages != 1 {
		t.Errorf("pages = %d", d.Pages)
	}
}

func TestBuildPDFManyPagesAndTablesAcrossPages(t *testing.T) {
	var md strings.Builder
	md.WriteString("# Long\n\n| # | Item |\n| --- | --- |\n")
	for i := 1; i <= 120; i++ {
		fmt.Fprintf(&md, "| %d | row number %d |\n", i, i)
	}
	md.WriteString("\n")
	for i := 0; i < 40; i++ {
		md.WriteString("This is a long paragraph that wraps across the width of the page and keeps going so that line breaking is exercised properly. ")
	}
	md.WriteString("\n\n```\n" + strings.Repeat("x", 300) + "\n```\n")
	b, err := Build("long.pdf", Content{Markdown: md.String()})
	if err != nil {
		t.Fatal(err)
	}
	checkPDFStructure(t, b.Data)
	n, err := PDFPageCount(b.Data)
	if err != nil || n < 4 {
		t.Fatalf("pages = %d, %v", n, err)
	}
	d, err := Read("long.pdf", b.Data, ReadOptions{Pages: "2"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(d.Text, "--- Page 2 ---") || strings.Contains(d.Text, "--- Page 1 ---") {
		t.Errorf("page 2 only: %q", d.Text[:min(80, len(d.Text))])
	}
	if !strings.Contains(d.Text, "Item") { // the header row repeats on a new page
		t.Errorf("table header not repeated on page 2")
	}
	all, _ := Read("long.pdf", b.Data, ReadOptions{})
	for _, want := range []string{"row number 1", "row number 60", "row number 120"} {
		if !strings.Contains(all.Text, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Count(all.Text, "x") < 300 {
		t.Errorf("long code line lost characters")
	}
}

func TestBuildPDFNonLatin(t *testing.T) {
	b, err := Build("u.pdf", Content{Markdown: "Hello 世界 and ünïcödé €5 – ok"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.Summary, "2 characters") {
		t.Errorf("summary = %q", b.Summary)
	}
	d, err := Read("u.pdf", b.Data, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text, "ünïcödé €5 – ok") {
		t.Errorf("Latin-1 and WinAnsi text lost: %q", d.Text)
	}
}

func TestPDFEscapes(t *testing.T) {
	b, _ := Build("e.pdf", Content{Markdown: `Parens (like this) and back\\slash`})
	checkPDFStructure(t, b.Data)
	d, err := Read("e.pdf", b.Data, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Text, `Parens (like this) and back\slash`) {
		t.Errorf("text = %q", d.Text)
	}
}

func TestPDFHeaderFix(t *testing.T) {
	b, _ := Build("a.pdf", Content{Markdown: "Version two"})
	v2 := append([]byte(nil), b.Data...)
	copy(v2, "%PDF-2.0")
	d, err := Read("a.pdf", v2, ReadOptions{})
	if err != nil || !strings.Contains(d.Text, "Version two") {
		t.Fatalf("PDF 2.0 header: %v %+v", err, d)
	}
	if !bytes.Equal(v2[:8], []byte("%PDF-2.0")) {
		t.Error("the caller's bytes were changed")
	}
}

func TestPDFNoText(t *testing.T) {
	d := &pdfDoc{}
	d.newPage()
	d.rect(10, 10, 100, 100, 0.5)
	data := d.bytes("")
	_, err := Read("scan.pdf", data, ReadOptions{})
	if !errors.Is(err, ErrNoText) {
		t.Fatalf("err = %v, want ErrNoText", err)
	}
}

func TestPDFGarbageNeverPanics(t *testing.T) {
	good, _ := Build("g.pdf", Content{Markdown: sampleMD})
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 300; i++ {
		data := append([]byte(nil), good.Data...)
		for j := 0; j < 1+rng.Intn(40); j++ {
			data[9+rng.Intn(len(data)-9)] = byte(rng.Intn(256))
		}
		if rng.Intn(4) == 0 {
			data = data[:9+rng.Intn(len(data)-9)]
		}
		_, _ = Read("g.pdf", data, ReadOptions{}) // must return, never panic
	}
}

func TestParsePages(t *testing.T) {
	cases := []struct {
		spec string
		n    int
		want string
		err  bool
	}{
		{"", 5, "[]", false},
		{"all", 5, "[]", false},
		{"3", 5, "[3]", false},
		{"1-3", 5, "[1 2 3]", false},
		{"4-", 5, "[4 5]", false},
		{"-2", 5, "[1 2]", false},
		{"5,1-2,2", 5, "[1 2 5]", false},
		{"2–3", 5, "[2 3]", false},
		{"3-9", 5, "[3 4 5]", false},
		{"6", 5, "", true},
		{"0", 5, "", true},
		{"3-1", 5, "", true},
		{"x", 5, "", true},
	}
	for _, c := range cases {
		got, err := ParsePages(c.spec, c.n)
		if (err != nil) != c.err {
			t.Errorf("ParsePages(%q) err = %v", c.spec, err)
			continue
		}
		if !c.err && fmt.Sprint(got) != c.want && !(c.want == "[]" && got == nil) {
			t.Errorf("ParsePages(%q) = %v, want %s", c.spec, got, c.want)
		}
	}
}

// ---------------- Word ----------------

func checkZipXML(t *testing.T, data []byte) map[string][]byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	parts := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			t.Fatalf("%s: %v", f.Name, err)
		}
		parts[f.Name] = b
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			dec := xml.NewDecoder(bytes.NewReader(b))
			for {
				_, err := dec.Token()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatalf("%s is not well-formed XML: %v", f.Name, err)
				}
			}
		}
	}
	return parts
}

func TestBuildDOCXReadsBack(t *testing.T) {
	b, err := Build("r.docx", Content{Markdown: sampleMD + "\nControl \x01 char & <tags>\n"})
	if err != nil {
		t.Fatal(err)
	}
	parts := checkZipXML(t, b.Data)
	for _, p := range []string{"[Content_Types].xml", "_rels/.rels", docMain, "word/styles.xml", "word/numbering.xml", "word/_rels/document.xml.rels", "docProps/core.xml", "docProps/app.xml"} {
		if _, ok := parts[p]; !ok {
			t.Errorf("missing part %s", p)
		}
	}
	if !bytes.Contains(parts["docProps/app.xml"], []byte("<Application>Argus</Application>")) {
		t.Error("application name")
	}
	if !bytes.Contains(parts["docProps/core.xml"], []byte("<dc:title>Quarterly Report</dc:title>")) {
		t.Error("title")
	}
	// the ordered list starting at 3 gets its own numbering instance that starts at 3
	if !bytes.Contains(parts["word/numbering.xml"], []byte(`<w:num w:numId="2"><w:abstractNumId w:val="1"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="3"/>`)) {
		t.Error("numbered list doesn't restart at 3")
	}
	d, err := Read("r.docx", b.Data, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# Quarterly Report", "## Highlights", "- New customers in Lusaka", "- Enterprise: 2%",
		"- Third step first", "| Region | Revenue | Note |", "| North | 1,200 | a | b |", "Quoted remark here.",
		"func main() {", "Control  char & <tags>", "the dashboard (https://example.com/q3)"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("docx text is missing %q:\n%s", want, d.Text)
		}
	}
}

// wordDoc is a .docx whose body is the given XML, as Word writes it: text split across runs.
func wordDoc(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, s string, method uint16) {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, s)
	}
	add("[Content_Types].xml", docxContentTypes, zip.Deflate)
	add("_rels/.rels", docxRootRels, zip.Deflate)
	add(docMain, xml.Header+`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`+body+
		`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/></w:sectPr></w:body></w:document>`, zip.Deflate)
	add("word/media/image1.png", "\x89PNG fake image bytes", zip.Store)
	add("word/styles.xml", docxStyles, zip.Deflate)
	zw.Close()
	return buf.Bytes()
}

const splitRuns = `<w:p><w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t>Invoice</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t xml:space="preserve">Total due: </w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>ZMW 1,</w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>500</w:t></w:r><w:r><w:t xml:space="preserve"> by Friday.</w:t></w:r></w:p>` +
	`<w:p><w:r><w:t>Paid &amp; thanks.</w:t></w:r><w:r><w:tab/><w:t>Again: paid.</w:t></w:r></w:p>`

func TestReplaceDOCXAcrossRuns(t *testing.T) {
	src := wordDoc(t, splitRuns)
	out, n, err := ReplaceDOCX(src, "ZMW 1,500", "ZMW 2,750 & <more>")
	if err != nil || n != 1 {
		t.Fatalf("replace: %d %v", n, err)
	}
	parts := checkZipXML(t, out)
	d, _ := readDOCX(out)
	if !strings.Contains(d, "Total due: ZMW 2,750 & <more> by Friday.") {
		t.Fatalf("text after replace:\n%s", d)
	}
	x := string(parts[docMain])
	if !strings.Contains(x, `<w:rPr><w:b/></w:rPr><w:t xml:space="preserve">ZMW 2,750 &amp; &lt;more&gt;</w:t>`) {
		t.Errorf("replacement didn't keep the bold run's formatting:\n%s", x)
	}
	// every other part is copied as it was
	srcParts := checkZipXML(t, src)
	for name, b := range srcParts {
		if name == docMain {
			continue
		}
		if !bytes.Equal(parts[name], b) {
			t.Errorf("part %s changed", name)
		}
	}
	if len(parts) != len(srcParts) {
		t.Errorf("parts: %d, was %d", len(parts), len(srcParts))
	}
}

func TestReplaceDOCXCases(t *testing.T) {
	src := wordDoc(t, splitRuns)
	if _, _, err := ReplaceDOCX(src, "nowhere", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("not found: %v", err)
	}
	if _, n, err := ReplaceDOCX(src, "aid", "x"); !errors.Is(err, ErrAmbiguous) || n != 2 {
		t.Errorf("ambiguous: %d %v", n, err)
	}
	if _, _, err := ReplaceDOCX(src, "Invoice\nTotal", "x"); err == nil {
		t.Error("a match across paragraphs should be refused")
	}
	if _, _, err := ReplaceDOCX(src, "", "x"); err == nil {
		t.Error("empty old_text")
	}
	out, _, err := ReplaceDOCX(src, "Paid & thanks.", "Paid.\nThank you")
	if err != nil {
		t.Fatal(err)
	}
	parts := checkZipXML(t, out)
	if !strings.Contains(string(parts[docMain]), `<w:t xml:space="preserve">Paid.</w:t><w:br/><w:t xml:space="preserve">Thank you</w:t>`) {
		t.Errorf("line break not written:\n%s", parts[docMain])
	}
	// deleting text works and leaves the neighbours
	out, _, err = ReplaceDOCX(src, " by Friday", "")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := readDOCX(out)
	if !strings.Contains(d, "Total due: ZMW 1,500.") {
		t.Errorf("after delete: %q", d)
	}
	h, _ := readDOCX(src)
	if !strings.HasPrefix(h, "# Invoice") || !strings.Contains(h, "Paid & thanks.\tAgain: paid.") {
		t.Errorf("read: %q", h)
	}
}

func TestAppendDOCX(t *testing.T) {
	src := wordDoc(t, splitRuns)
	out, err := AppendDOCX(src, "## Notes\n\n- one\n- two\n\n1. first\n2. second")
	if err != nil {
		t.Fatal(err)
	}
	parts := checkZipXML(t, out)
	x := string(parts[docMain])
	if strings.Index(x, "Notes") > strings.Index(x, "<w:sectPr") {
		t.Error("appended content landed after the section settings")
	}
	d, _ := readDOCX(out)
	for _, want := range []string{"## Notes", "•\tone", "1.\tfirst", "2.\tsecond", "Again: paid."} {
		if !strings.Contains(d, want) {
			t.Errorf("missing %q in:\n%s", want, d)
		}
	}
	if _, err := AppendDOCX(src, "   \n"); err == nil {
		t.Error("an empty append should be refused")
	}
}

func TestDOCXHeadingFromStyleNames(t *testing.T) {
	styles := xml.Header + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:style w:type="paragraph" w:styleId="Kop2"><w:name w:val="heading 2"/></w:style></w:styles>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create(docMain)
	io.WriteString(w, `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:pPr><w:pStyle w:val="Kop2"/></w:pPr><w:r><w:t>Localised heading</w:t></w:r></w:p></w:body></w:document>`)
	w, _ = zw.Create("word/styles.xml")
	io.WriteString(w, styles)
	zw.Close()
	d, err := Read("x.docx", buf.Bytes(), ReadOptions{})
	if err != nil || d.Text != "## Localised heading" {
		t.Fatalf("%+v %v", d, err)
	}
}

// ---------------- Excel ----------------

func TestBuildXLSXReadsBack(t *testing.T) {
	b, err := Build("budget.xlsx", Content{Sheets: []Sheet{
		{Name: "Budget", Rows: [][]any{
			{"Item", "Cost", "Code"},
			{"Rent", 5000.0, "007"},
			{"Food", "1200.50", "A|B"},
			{"Total", "=SUM(B2:B3)", nil},
		}},
		{Name: "Notes", Rows: [][]any{{"Line one\nline two"}, {true}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if b.Summary != `2 sheets: "Budget" (4 rows), "Notes" (2 rows)` {
		t.Errorf("summary = %q", b.Summary)
	}
	f, err := excelize.OpenReader(bytes.NewReader(b.Data))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if typ, _ := f.GetCellType("Budget", "B3"); typ == excelize.CellTypeSharedString || typ == excelize.CellTypeInlineString {
		t.Errorf("\"1200.50\" should be stored as a number, got type %v", typ)
	}
	if v, _ := f.GetCellValue("Budget", "C2"); v != "007" {
		t.Errorf("\"007\" should stay text, got %q", v)
	}
	if fm, _ := f.GetCellFormula("Budget", "B4"); fm != "SUM(B2:B3)" {
		t.Errorf("formula = %q", fm)
	}
	st, _ := f.GetCellStyle("Budget", "A1")
	if style, _ := f.GetStyle(st); style == nil || style.Font == nil || !style.Font.Bold {
		t.Error("header row not bold")
	}
	panes, _ := f.GetPanes("Budget")
	if !panes.Freeze || panes.YSplit != 1 {
		t.Errorf("header row not frozen: %+v", panes)
	}
	if _, ok := mustRead(t, b.Data, "Notes"); !ok {
		return
	}
	d, err := Read("budget.xlsx", b.Data, ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`Workbook sheets: "Budget", "Notes".`, `Sheet "Budget": 4 rows, 3 columns (range A1:C4)`,
		"row | A | B | C", "1 | Item | Cost | Code", "2 | Rent | 5000 | 007", "3 | Food | 1200.5 | A\\|B", "4 | Total | 6200.5 {=SUM(B2:B3)}"} {
		if !strings.Contains(d.Text, want) {
			t.Errorf("missing %q in:\n%s", want, d.Text)
		}
	}
	n, _ := mustRead(t, b.Data, "notes") // sheet names match without case
	if !strings.Contains(n, `1 | Line one\nline two`) || !strings.Contains(n, "2 | TRUE") {
		t.Errorf("notes sheet:\n%s", n)
	}
	if _, err := Read("budget.xlsx", b.Data, ReadOptions{Sheet: "Nope"}); err == nil || !strings.Contains(err.Error(), `"Budget", "Notes"`) {
		t.Errorf("missing sheet: %v", err)
	}
}

func mustRead(t *testing.T, data []byte, sheet string) (string, bool) {
	t.Helper()
	d, err := Read("x.xlsx", data, ReadOptions{Sheet: sheet})
	if err != nil {
		t.Errorf("read sheet %q: %v", sheet, err)
		return "", false
	}
	return d.Text, true
}

func TestXLSXPaging(t *testing.T) {
	rows := [][]any{{"n"}}
	for i := 1; i <= 450; i++ {
		rows = append(rows, []any{float64(i)})
	}
	b, err := Build("big.xlsx", Content{Sheets: []Sheet{{Name: "Data", Rows: rows}}})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := Read("big.xlsx", b.Data, ReadOptions{})
	if !strings.Contains(d.Text, "Rows 1-200 of 451 shown; offset 201 reads on.") || strings.Contains(d.Text, "\n201 | ") {
		t.Errorf("first page:\n%s", d.Text[len(d.Text)-200:])
	}
	d, _ = Read("big.xlsx", b.Data, ReadOptions{Offset: 440, Limit: 50})
	if !strings.Contains(d.Text, "\n451 | 450") || !strings.Contains(d.Text, "Rows 440-451 of 451 shown.") {
		t.Errorf("last page:\n%s", d.Text)
	}
	d, _ = Read("big.xlsx", b.Data, ReadOptions{Offset: 900})
	if !strings.Contains(d.Text, "There are no rows from row 900 on.") {
		t.Errorf("past the end:\n%s", d.Text)
	}
}

func TestEditXLSX(t *testing.T) {
	b, _ := Build("b.xlsx", Content{Sheets: []Sheet{
		{Name: "Budget", Rows: [][]any{{"Item", "Cost"}, {"Rent", 5000.0}, {"Food", 1200.0}, {"Total", "=SUM(B2:B3)"}}},
		{Name: "My Notes", Rows: [][]any{{"keep me"}}},
	}})
	out, sum, err := Apply("b.xlsx", b.Data, Edit{Cells: CellEdit{
		Cells: map[string]any{"B2": 5500.0, "'My Notes'!B1": "added", "Summary!A1": "=Budget!B4", "a1": "Line"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sum, `created sheet "Summary"`) || !strings.Contains(sum, `set 2 cells in "Budget" (A1, B2)`) ||
		!strings.Contains(sum, `set 1 cell in "My Notes" (B1)`) {
		t.Errorf("summary = %q", sum)
	}
	d, _ := Read("b.xlsx", out, ReadOptions{Sheet: "Budget"})
	if !strings.Contains(d.Text, "1 | Line | Cost") || !strings.Contains(d.Text, "4 | Total | 6700 {=SUM(B2:B3)}") {
		t.Errorf("after edit:\n%s", d.Text)
	}
	s, _ := Read("b.xlsx", out, ReadOptions{Sheet: "Summary"})
	if !strings.Contains(s.Text, "1 | 6700 {=Budget!B4}") {
		t.Errorf("summary sheet:\n%s", s.Text)
	}
	n, _ := Read("b.xlsx", out, ReadOptions{Sheet: "My Notes"})
	if !strings.Contains(n.Text, "1 | keep me | added") {
		t.Errorf("notes:\n%s", n.Text)
	}
	f, _ := excelize.OpenReader(bytes.NewReader(out))
	st, _ := f.GetCellStyle("Budget", "B1")
	if style, _ := f.GetStyle(st); style == nil || style.Font == nil || !style.Font.Bold {
		t.Error("the edit lost the header's bold")
	}
	f.Close()

	out2, sum2, err := Apply("b.xlsx", out, Edit{Cells: CellEdit{Sheet: "Budget", AppendRows: [][]any{{"Water", 300.0}, {"Power", "450"}}, Cells: map[string]any{"B3": ""}}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sum2, `added 2 rows to "Budget" (rows 5-6)`) {
		t.Errorf("summary = %q", sum2)
	}
	d2, _ := Read("b.xlsx", out2, ReadOptions{Sheet: "Budget"})
	if !strings.Contains(d2.Text, "5 | Water | 300") || !strings.Contains(d2.Text, "6 | Power | 450") || !strings.Contains(d2.Text, "\n3 | Food\n") {
		t.Errorf("after append:\n%s", d2.Text)
	}

	for _, bad := range []Edit{
		{Cells: CellEdit{Cells: map[string]any{"ZZZZ1": 1.0}}},
		{Cells: CellEdit{Cells: map[string]any{"hello": 1.0}}},
		{Cells: CellEdit{}},
		{Replace: true, OldText: "a", NewText: "b"},
		{Cells: CellEdit{Sheet: "bad[name]", Cells: map[string]any{"A1": 1.0}}},
	} {
		if _, _, err := Apply("b.xlsx", b.Data, bad); err == nil {
			t.Errorf("edit %+v should be refused", bad)
		}
	}
}

func TestBuildXLSXFromMarkdownTables(t *testing.T) {
	b, err := Build("t.xlsx", Content{Markdown: "## Sales: Q1/Q2\n\n| Month | Units |\n|---|---|\n| Jan | 10 |\n| Feb | 12 |\n\n| A |\n|---|\n| 1 |\n"})
	if err != nil {
		t.Fatal(err)
	}
	d, _ := Read("t.xlsx", b.Data, ReadOptions{Sheet: "Sales  Q1 Q2"})
	if d == nil || !strings.Contains(d.Text, "3 | Feb | 12") {
		t.Fatalf("sheet from table: %+v", d)
	}
	if !strings.Contains(b.Summary, "2 sheets") {
		t.Errorf("summary = %q", b.Summary)
	}
	if _, err := Build("t.xlsx", Content{Markdown: "no tables here"}); err == nil {
		t.Error("a workbook with no rows should be refused")
	}
	if _, err := Build("t.xlsx", Content{Sheets: []Sheet{{Name: "A"}, {Name: "a"}}}); err == nil {
		t.Error("two sheets with one name should be refused")
	}
}

// ---------------- PowerPoint ----------------

func TestReadPPTX(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	slide := func(n int, texts ...string) {
		w, _ := zw.Create(fmt.Sprintf("ppt/slides/slide%d.xml", n))
		var b strings.Builder
		b.WriteString(`<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"><p:cSld><p:spTree>`)
		for _, s := range texts {
			b.WriteString(`<p:sp><p:txBody><a:p><a:r><a:t>` + s + `</a:t></a:r></a:p></p:txBody></p:sp>`)
		}
		b.WriteString(`</p:spTree></p:cSld></p:sld>`)
		io.WriteString(w, b.String())
	}
	slide(10, "Tenth")
	slide(2, "Second", "More &amp; more")
	slide(1, "Title slide")
	w, _ := zw.Create("ppt/slides/_rels/slide1.xml.rels")
	io.WriteString(w, "<Relationships/>")
	zw.Close()
	d, err := Read("deck.pptx", buf.Bytes(), ReadOptions{})
	if err != nil {
		t.Fatal(err)
	}
	want := "--- Slide 1 ---\nTitle slide\n\n--- Slide 2 ---\nSecond\nMore & more\n\n--- Slide 3 ---\nTenth"
	if d.Text != want || d.Pages != 3 {
		t.Errorf("deck = %q (%d)", d.Text, d.Pages)
	}
	if _, err := Build("deck.pptx", Content{Markdown: "x"}); err == nil {
		t.Error("writing a deck should be refused")
	}
}

// ---------------- formats and errors ----------------

func TestKindsAndErrors(t *testing.T) {
	for path, k := range map[string]Kind{"a.PDF": PDF, "b.docx": DOCX, "c.xlsm": XLSX, "d.pptx": PPTX, "e.markdown": MD, "f.txt": ""} {
		if KindOf(path) != k {
			t.Errorf("KindOf(%q) = %q", path, KindOf(path))
		}
	}
	cases := []struct {
		path string
		data []byte
		want string
	}{
		{"a.pdf", nil, "empty"},
		{"a.pdf", []byte("hello, not a pdf"), "not a PDF"},
		{"a.pdf", []byte("junk%PDF-1.4\n"), "extra bytes"},
		{"a.docx", []byte("plain text"), "zip"},
		{"a.xlsx", []byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, "older binary Office file"},
		{"a.docx", []byte("PK\x03\x04broken"), "not a valid Word document"},
		{"a.xls", []byte("x"), ".xls"},
		{"a.doc", []byte("x"), ".doc"},
		{"a.txt", []byte("x"), "not a document"},
		{"a.md", []byte{0xff, 0xfe}, "UTF-8"},
	}
	for _, c := range cases {
		_, err := Read(c.path, c.data, ReadOptions{})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Read(%s, %q) err = %v, want it to mention %q", c.path, c.data, err, c.want)
		}
	}
	if _, _, err := Apply("a.pdf", []byte("%PDF-1.4\n"), Edit{Append: "x"}); err == nil || !strings.Contains(err.Error(), "can't be edited in place") {
		t.Errorf("pdf edit: %v", err)
	}
	if _, err := Build("a.pdf", Content{}); err == nil {
		t.Error("an empty PDF should be refused")
	}
	if _, err := Build("a.odt", Content{Markdown: "x"}); err == nil || !strings.Contains(err.Error(), "OpenDocument") {
		t.Errorf("odt: %v", err)
	}
}

func TestMarkdownEdit(t *testing.T) {
	src := []byte("# Notes\n\nfirst line\nsecond line")
	out, sum, err := Apply("n.md", src, Edit{Replace: true, OldText: "first", NewText: "1st", Append: "- added item"})
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "# Notes\n\n1st line\nsecond line\n\n- added item\n" {
		t.Errorf("md = %q", out)
	}
	if sum != "replaced 1 passage; added 1 list at the end" {
		t.Errorf("summary = %q", sum)
	}
	if _, _, err := Apply("n.md", src, Edit{Replace: true, OldText: "line", NewText: "x"}); err == nil || !strings.Contains(err.Error(), "2 places") {
		t.Errorf("ambiguous: %v", err)
	}
	if _, _, err := Apply("n.md", src, Edit{Replace: true, OldText: "x", NewText: "x"}); err == nil {
		t.Error("a no-op replace should be refused")
	}
	if _, _, err := Apply("n.md", src, Edit{Cells: CellEdit{Cells: map[string]any{"A1": 1}}}); err == nil {
		t.Error("cells on a Markdown file should be refused")
	}
}

func TestSheetsIntoPDFAndDOCX(t *testing.T) {
	sh := []Sheet{{Name: "T", Rows: [][]any{{"a", "b"}, {1.0, "x|y"}}}}
	for _, p := range []string{"s.pdf", "s.docx"} {
		b, err := Build(p, Content{Sheets: sh})
		if err != nil {
			t.Fatal(err)
		}
		d, err := Read(p, b.Data, ReadOptions{})
		if err != nil || !strings.Contains(d.Text, "x|y") {
			t.Errorf("%s: %v %+v", p, err, d)
		}
	}
}
