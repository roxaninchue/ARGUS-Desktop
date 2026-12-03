package tools

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The document readers are in the tool table and find_tools can reach them.
func TestDocumentToolsAreRegistered(t *testing.T) {
	want := map[string]string{
		"pdf_read":  "PDF",
		"docx_read": "Word",
		"xlsx_read": "Excel",
		"ocr":       "text in an image",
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
			t.Errorf("%s's description should name what it reads (%q): %q", name, word, desc)
		}
		if IsCore(name) {
			t.Errorf("%s should be found with find_tools, not sent every turn (docs/LEAN-TOOLS.md)", name)
		}
	}
}

// A .docx read end to end through Run, with no shell and the project folder as
// the working folder (the way a turn starts).
func TestRunDocxRead(t *testing.T) {
	dir := t.TempDir()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create("word/document.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(`<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Invoice 12</w:t></w:r></w:p></w:body></w:document>`)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "invoice.docx"), b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	e := &Env{Root: dir, Yolo: true}
	out := Run(e, "docx_read", `{"path":"invoice.docx"}`)
	if !strings.Contains(out, "Invoice 12") || !strings.Contains(out, "Word document") {
		t.Fatalf("got %q", out)
	}
	// A file that isn't a Word document gets a fact about what it is.
	out = Run(e, "docx_read", `{"path":"nope.docx"}`)
	if !strings.HasPrefix(out, "Error: ") {
		t.Fatalf("missing file: %q", out)
	}
	// A PDF handed to docx_read points at pdf_read.
	out = Run(e, "docx_read", `{"path":"report.pdf"}`)
	if !strings.Contains(out, "pdf_read") {
		t.Fatalf("wrong reader hint: %q", out)
	}
	// No path is refused before touching the disk.
	out = Run(e, "docx_read", `{}`)
	if !strings.Contains(out, "no path") {
		t.Fatalf("missing path: %q", out)
	}
}
