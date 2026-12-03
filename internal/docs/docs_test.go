package docs

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// pdfFile writes a two-page PDF whose content streams hold the given text ops.
func pdfFile(t *testing.T, compressed bool) string {
	t.Helper()
	stream := func(s string) []byte {
		if !compressed {
			return []byte("stream\n" + s + "\nendstream")
		}
		var b bytes.Buffer
		z := zlib.NewWriter(&b)
		if _, err := z.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		head := []byte("stream\n")
		return append(append(head, b.Bytes()...), []byte("\nendstream")...)
	}
	var f bytes.Buffer
	f.WriteString("%PDF-1.4\n")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>",
		"<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>",
	}
	for i, o := range objects {
		f.WriteString(itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	first := stream("BT /F1 12 Tf 72 720 Td (Quarterly report) Tj ET")
	f.WriteString("5 0 obj\n<< /Length " + itoa(len(first)) + " /Filter /FlateDecode >>\n")
	f.Write(first)
	f.WriteString("\nendobj\n")
	second := stream("BT /F1 12 Tf 72 720 Td (Second page: total 120) Tj T* (Less \\(12\\)) Tj ET")
	f.WriteString("6 0 obj\n<< /Length " + itoa(len(second)) + " >>\n")
	f.Write(second)
	f.WriteString("\nendobj\n%%EOF\n")
	p := filepath.Join(t.TempDir(), "report.pdf")
	if err := os.WriteFile(p, f.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func itoa(n int) string {
	var b [8]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func TestReadPDFUncompressed(t *testing.T) {
	p := pdfFile(t, false)
	got, err := ReadPDF(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Pages != 2 || len(got.Text) != 2 {
		t.Fatalf("pages: %+v", got)
	}
	if !strings.Contains(got.Text[0], "Quarterly report") {
		t.Errorf("page 1: %q", got.Text[0])
	}
	if !strings.Contains(got.Text[1], "total 120") || !strings.Contains(got.Text[1], "Less (12)") {
		t.Errorf("page 2: %q", got.Text[1])
	}
	if got.Note != "" {
		t.Errorf("clean text shouldn't carry a note: %q", got.Note)
	}
}

func TestReadPDFCompressed(t *testing.T) {
	got, err := ReadPDF(pdfFile(t, true))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Text) != 2 || !strings.Contains(got.Text[0], "Quarterly report") || !strings.Contains(got.Text[1], "Less (12)") {
		t.Fatalf("pages: %+v", got.Text)
	}
}

func TestReadPDFRejectsOtherFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "notes.pdf")
	if err := os.WriteFile(p, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPDF(p); err == nil || !strings.Contains(err.Error(), "isn't a PDF") {
		t.Fatalf("want a clear refusal, got %v", err)
	}
}

// zipFile writes a zip with the given entries.
func zipWrite(t *testing.T, path string, files map[string]string) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range files {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadDOCXParagraphsAndTable(t *testing.T) {
	p := zipWrite(t, filepath.Join(t.TempDir(), "plan.docx"), map[string]string{
		"word/document.xml": `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>
<w:p><w:r><w:t>Quarterly report</w:t></w:r></w:p>
<w:p><w:r><w:t>Sales</w:t></w:r><w:r><w:tab/><w:t>120</w:t></w:r></w:p>
<w:tbl>
<w:tr><w:tc><w:p><w:r><w:t>Item</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>Total</w:t></w:r></w:p></w:tc></w:tr>
<w:tr><w:tc><w:p><w:r><w:t>Phones</w:t></w:r></w:p></w:tc><w:tc><w:p><w:r><w:t>120</w:t></w:r></w:p></w:tc></w:tr>
</w:tbl>
<w:p><w:r><w:t>Written by Finn</w:t></w:r></w:p>
</w:body></w:document>`,
	})
	got, err := ReadDOCX(p)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"Quarterly report", "Sales\t120", "Item\tTotal", "Phones\t120", "Written by Finn"}
	lines := strings.Split(got, "\n")
	if len(lines) != len(want) {
		t.Fatalf("lines: %q", lines)
	}
	for i, w := range want {
		if lines[i] != w {
			t.Errorf("line %d: %q (want %q)", i+1, lines[i], w)
		}
	}
}

func TestReadDOCXRejectsOtherFiles(t *testing.T) {
	p := filepath.Join(t.TempDir(), "plan.docx")
	if err := os.WriteFile(p, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadDOCX(p); err == nil || !strings.Contains(err.Error(), "isn't a Word .docx") {
		t.Fatalf("want a clear refusal, got %v", err)
	}
}

const xlsxWorkbook = `<?xml version="1.0" encoding="UTF-8"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">
<sheets><sheet name="Sales" sheetId="1" r:id="rId1"/><sheet name="Stock" sheetId="2" r:id="rId2"/></sheets></workbook>`

const xlsxRels = `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/>
<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/>
</Relationships>`

func xlsxFile(t *testing.T) string {
	t.Helper()
	return zipWrite(t, filepath.Join(t.TempDir(), "sales.xlsx"), map[string]string{
		"xl/workbook.xml":            xlsxWorkbook,
		"xl/_rels/workbook.xml.rels": xlsxRels,
		"xl/sharedStrings.xml": `<?xml version="1.0" encoding="UTF-8"?>
<sst xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" count="2" uniqueCount="2">
<si><t>Item</t></si><si><t>Sold on</t></si></sst>`,
		"xl/styles.xml": `<?xml version="1.0" encoding="UTF-8"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
<cellXfs count="2"><xf numFmtId="0"/><xf numFmtId="14"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>
<row r="2"><c r="A2" t="inlineStr"><is><t>Widget</t></is></c><c r="B2" s="1"><v>45000</v></c></row>
<row r="3"><c r="B3" t="inlineStr"><is><t>Bool true</t></is></c><c r="C3"><v>12.5</v></c></row>
</sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml": `<?xml version="1.0" encoding="UTF-8"?>
<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>
<row r="1"><c r="A1" t="s"><v>0</v></c></row>
</sheetData></worksheet>`,
	})
}

func TestXLSXSheetsAndRows(t *testing.T) {
	p := xlsxFile(t)
	names, err := Sheets(p)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names, ",") != "Sales,Stock" {
		t.Fatalf("sheets: %v", names)
	}
	got, err := ReadXLSX(p, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Item\tSold on", "12.5", "2023-03-15", "Bool true"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "Sheet: Sales (of Sales, Stock)") {
		t.Errorf("header: %q", got)
	}
	stock, err := ReadXLSX(p, "stock", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stock, "Sheet: Stock") || !strings.Contains(stock, "Item") {
		t.Errorf("named sheet: %q", stock)
	}
	if _, err := ReadXLSX(p, "Nope", 10); err == nil || !strings.Contains(err.Error(), "no sheet called") {
		t.Fatalf("want a clear refusal, got %v", err)
	}
}
