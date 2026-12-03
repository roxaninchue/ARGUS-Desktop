package tools

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/docs"
)

// The document writers are in the tool table and find_tools can reach them.
func TestDocumentWritersAreRegistered(t *testing.T) {
	want := map[string]string{
		"docx_write": "Word",
		"xlsx_write": "Excel",
		"pdf_fill":   "PDF",
	}
	have := map[string]string{}
	for _, tl := range All() {
		have[tl.Function.Name] = tl.Function.Description
	}
	for name, word := range want {
		desc, ok := have[name]
		if !ok {
			t.Errorf("%s is not in the tool table", name)
			continue
		}
		if !strings.Contains(desc, word) {
			t.Errorf("%s's description should name what it writes (%q): %q", name, word, desc)
		}
		if IsCore(name) {
			t.Errorf("%s should be found with find_tools, not sent every turn (docs/LEAN-TOOLS.md)", name)
		}
	}
}

// docx_write end to end through Run, with no shell and the project folder as
// the working folder (the way a turn starts).
func TestRunDocxWrite(t *testing.T) {
	dir := t.TempDir()
	e := &Env{
		Root: dir, Yolo: true,
		Shell:   NewShell("sh", "/bin/sh", dir),
		Status:  func(string) {},
		Confirm: func(title, detail string) bool { return true },
	}
	out := Run(e, "docx_write", `{"path":"letter.docx","title":"Meeting","text":"Hi Luke\n\nMonday at 10:00\n\nBest"}`)
	if !strings.Contains(out, "Wrote") {
		t.Fatalf("docx_write didn't say it wrote: %q", out)
	}
	if !strings.Contains(out, "letter.docx") {
		t.Fatalf("docx_write didn't name the file: %q", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "letter.docx")); err != nil {
		t.Fatalf("docx_write did not create the file: %v", err)
	}
	text, err := docs.ReadDOCX(filepath.Join(dir, "letter.docx"))
	if err != nil {
		t.Fatalf("docx_write result is not a readable .docx: %v", err)
	}
	if !strings.Contains(text, "Meeting") || !strings.Contains(text, "Monday at 10:00") {
		t.Fatalf("docx_write did not write the text: %q", text)
	}
}

// xlsx_write end to end through Run.
func TestRunXlsxWrite(t *testing.T) {
	dir := t.TempDir()
	e := &Env{
		Root: dir, Yolo: true,
		Shell:   NewShell("sh", "/bin/sh", dir),
		Status:  func(string) {},
		Confirm: func(title, detail string) bool { return true },
	}
	out := Run(e, "xlsx_write", `{"path":"sales.xlsx","sheet":"Q1","rows":"Month\tRevenue\nJan\t1200\nFeb\t1350"}`)
	if !strings.Contains(out, "Wrote") {
		t.Fatalf("xlsx_write didn't say it wrote: %q", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "sales.xlsx")); err != nil {
		t.Fatalf("xlsx_write did not create the file: %v", err)
	}
	rows, err := docs.ReadXLSX(filepath.Join(dir, "sales.xlsx"), "Q1", 50)
	if err != nil {
		t.Fatalf("xlsx_write result is not a readable .xlsx: %v", err)
	}
	if !strings.Contains(rows, "Month") || !strings.Contains(rows, "1200") || !strings.Contains(rows, "1350") {
		t.Fatalf("xlsx_write did not write the rows: %q", rows)
	}
}

// pdf_fill end to end through Run, on a PDF that has form fields.
func TestRunPdfFill(t *testing.T) {
	dir := t.TempDir()
	form := filepath.Join(dir, "form.pdf")
	// A minimal AcroForm PDF with one text field named "Name".
	formData, err := buildFormPDF(&FormField{Num: 4, Name: "Name"})
	if err != nil {
		t.Fatalf("setup (buildFormPDF): %v", err)
	}
	if err := os.WriteFile(form, formData, 0o644); err != nil {
		t.Fatalf("setup (write): %v", err)
	}
	// Inspect the PDF bytes
	t.Logf("PDF first 300 bytes: %q", formData[:min(300, len(formData))])
	fieldsBefore, err := docs.PDFFields(form)
	if err != nil {
		t.Fatalf("PDFFields before fill: %v", err)
	}
	if len(fieldsBefore) == 0 {
		t.Fatalf("expected at least one field before fill, got none")
	}
	e := &Env{
		Root: dir, Yolo: true,
		Shell:   NewShell("sh", "/bin/sh", dir),
		Status:  func(string) {},
		Confirm: func(title, detail string) bool { return true },
	}
	out := Run(e, "pdf_fill", `{"path":"form.pdf","values":"Name=Luke"}`)
	if !strings.Contains(out, "Filled") {
		t.Fatalf("pdf_fill didn't say it filled: %q", out)
	}
	if !strings.Contains(out, "Name") {
		t.Fatalf("pdf_fill didn't name the field: %q", out)
	}
	fields, err := docs.PDFFields(form)
	if err != nil {
		t.Fatalf("PDFFields after fill: %v", err)
	}
	if fields["Name"] != "Luke" {
		t.Fatalf("pdf_fill didn't set Name=Luke; fields: %v", fields)
	}
}

// A PDF with a text field: 1 0 obj (catalog), 2 0 obj (pages), 3 0 obj (page),
// 4 0 obj (field with /T and /FT /Tx).
func buildFormPDF(field *FormField) ([]byte, error) {
	objects := []struct {
		num  int
		dict string
	}{
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{3, "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] >>"},
		{field.Num, "<< /Type /Annot /Subtype /Widget /T (" + field.Name + ") /FT /Tx /V () >>"},
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n")
	b.WriteString("%\xe2\xe3\xcf\xd3\n")
	offset := map[int]int{}
	for _, o := range objects {
		offset[o.num] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", o.num, o.dict)
	}
	xrefOff := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", objects[len(objects)-1].num+1)
	for _, o := range objects {
		fmt.Fprintf(&b, "%010d 00000 n \n", offset[o.num])
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		objects[len(objects)-1].num+1, 1, xrefOff)
	return b.Bytes(), nil
}

// FormField is one fillable field for buildFormPDF.
type FormField struct {
	Num  int
	Name string
}

func init() {
}
