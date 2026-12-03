package docs

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// objSpec is one indirect object of a test PDF: a dictionary, optionally with a
// stream body (compressed or not).
type objSpec struct {
	num    int
	dict   string
	stream []byte
	flate  bool
}

// buildPDF writes a PDF from objects, setting each stream's /Length and adding
// the filter when asked, then the given trailer text.
func buildPDF(t *testing.T, objs []objSpec, tail string) string {
	t.Helper()
	var b bytes.Buffer
	b.WriteString("%PDF-1.5\n")
	for _, o := range objs {
		b.WriteString(strconv.Itoa(o.num) + " 0 obj\n")
		dict, body := o.dict, o.stream
		if o.flate {
			var z bytes.Buffer
			w := zlib.NewWriter(&z)
			if _, err := w.Write(body); err != nil {
				t.Fatal(err)
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			body = z.Bytes()
			dict = strings.Replace(dict, ">>", "/Filter /FlateDecode >>", 1)
		}
		if body != nil {
			dict = strings.Replace(dict, ">>", "/Length "+strconv.Itoa(len(body))+" >>", 1)
			b.WriteString(dict + "\nstream\n")
			b.Write(body)
			b.WriteString("\nendstream")
		} else {
			b.WriteString(dict)
		}
		b.WriteString("\nendobj\n")
	}
	b.WriteString(tail)
	return b.String()
}

func writeTempPDF(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.pdf")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// TestReadPDFObjectStream reads pages packed inside a compressed object stream,
// where the first packed object sits at offset 0 and the page tree is only
// reachable through it.
func TestReadPDFObjectStream(t *testing.T) {
	inner := []struct {
		num  int
		body string
	}{
		{3, "<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>"},
		{4, "<< /Type /Page /Parent 2 0 R /Contents 6 0 R >>"},
		{1, "<< /Type /Catalog /Pages 2 0 R >>"},
		{2, "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>"},
	}
	var hdr, data strings.Builder
	for _, it := range inner {
		fmt.Fprintf(&hdr, "%d %d ", it.num, data.Len())
		data.WriteString(it.body + "\n")
	}
	packed := hdr.String() + data.String()
	body := buildPDF(t, []objSpec{
		{num: 5, dict: "<< >>", stream: []byte("BT /F1 12 Tf 72 720 Td (First page) Tj ET")},
		{num: 6, dict: "<< >>", stream: []byte("BT /F1 12 Tf 72 720 Td (Second page) Tj ET")},
		{num: 7, dict: fmt.Sprintf("<< /Type /ObjStm /N %d /First %d >>", len(inner), hdr.Len()), stream: []byte(packed), flate: true},
	}, "trailer\n<< /Root 1 0 R /Size 8 >>\n%%EOF\n")

	got, err := ReadPDF(writeTempPDF(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if got.Pages != 2 || len(got.Text) != 2 {
		t.Fatalf("pages: %+v", got)
	}
	if !strings.Contains(got.Text[0], "First page") || !strings.Contains(got.Text[1], "Second page") {
		t.Fatalf("text: %+v", got.Text)
	}
}

// TestReadPDFToUnicodeFont reads a two-byte Identity-H font through its
// ToUnicode CMap, the way a browser's PDF has its text.
func TestReadPDFToUnicodeFont(t *testing.T) {
	cmap := "/CIDInit /ProcSet findresource begin\nbegincmap\n1 begincodespacerange\n<0000> <FFFF>\nendcodespacerange\n2 beginbfchar\n<0001> <0048>\n<0002> <0069>\nendbfchar\nendcmap\n"
	body := buildPDF(t, []objSpec{
		{num: 1, dict: "<< /Type /Catalog /Pages 2 0 R >>"},
		{num: 2, dict: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{num: 3, dict: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 10 0 R >> >> /Contents 5 0 R >>"},
		{num: 5, dict: "<< >>", stream: []byte("BT /F1 12 Tf 72 720 Td <00010002> Tj ET")},
		{num: 10, dict: "<< /Type /Font /Subtype /Type0 /BaseFont /Test /Encoding /Identity-H /ToUnicode 11 0 R >>"},
		{num: 11, dict: "<< >>", stream: []byte(cmap)},
	}, "trailer\n<< /Root 1 0 R /Size 12 >>\n%%EOF\n")

	got, err := ReadPDF(writeTempPDF(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Text) != 1 || strings.TrimSpace(got.Text[0]) != "Hi" {
		t.Fatalf("text: %q", got.Text)
	}
}

// TestReadPDFIndirectEncoding reads a font whose /Encoding is another object and
// whose Differences list runs a number into the next glyph name (65/fi).
func TestReadPDFIndirectEncoding(t *testing.T) {
	body := buildPDF(t, []objSpec{
		{num: 1, dict: "<< /Type /Catalog /Pages 2 0 R >>"},
		{num: 2, dict: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{num: 3, dict: "<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 10 0 R >> >> /Contents 5 0 R >>"},
		{num: 5, dict: "<< >>", stream: []byte("BT /F1 12 Tf 72 720 Td (AC) Tj ET")},
		{num: 10, dict: "<< /Type /Font /Subtype /Type1 /BaseFont /Test /FirstChar 0 /LastChar 255 /Encoding 20 0 R >>"},
		{num: 20, dict: "<< /Type /Encoding /Differences [ 0 /.notdef 65/fi ] >>"},
	}, "trailer\n<< /Root 1 0 R /Size 21 >>\n%%EOF\n")

	got, err := ReadPDF(writeTempPDF(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Text) != 1 || !strings.Contains(got.Text[0], "fiC") {
		t.Fatalf("text: %q", got.Text)
	}
}

// TestReadPDFStreamIndirectLength reads a compressed stream whose /Length is
// another object, so its bytes must be decoded to the real end.
func TestReadPDFStreamIndirectLength(t *testing.T) {
	text := "BT /F1 12 Tf 72 720 Td (Indirect length) Tj ET"
	var z bytes.Buffer
	w := zlib.NewWriter(&z)
	if _, err := w.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	comp := z.Bytes()
	body := buildPDF(t, []objSpec{
		{num: 1, dict: "<< /Type /Catalog /Pages 2 0 R >>"},
		{num: 2, dict: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{num: 3, dict: "<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>"},
		{num: 5, dict: "<< /Filter /FlateDecode /Length 6 0 R >>", stream: comp},
		{num: 6, dict: strconv.Itoa(len(comp))},
	}, "trailer\n<< /Root 1 0 R /Size 7 >>\n%%EOF\n")

	got, err := ReadPDF(writeTempPDF(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Text) != 1 || !strings.Contains(got.Text[0], "Indirect length") {
		t.Fatalf("text: %q", got.Text)
	}
}

// TestReadPDFFormAndInlineImage reads a Form XObject's text and skips an inline
// image's binary, which must never come out as words.
func TestReadPDFFormAndInlineImage(t *testing.T) {
	img := string([]byte{'B', 'I', ' ', '/', 'W', ' ', '2', ' ', '/', 'H', ' ', '1', ' ', '/', 'B', 'P', 'C', ' ', '8', ' ', 'I', 'D', ' ', 0x00, 0x01, 0x02, 0x03, ' ', 'E', 'I'})
	body := buildPDF(t, []objSpec{
		{num: 1, dict: "<< /Type /Catalog /Pages 2 0 R >>"},
		{num: 2, dict: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{num: 3, dict: "<< /Type /Page /Parent 2 0 R /Resources << /XObject << /Fm1 4 0 R >> >> /Contents 5 0 R >>"},
		{num: 4, dict: "<< /Type /XObject /Subtype /Form /BBox [0 0 200 200] >>", stream: []byte("BT /F1 12 Tf 10 10 Td (Inside the form) Tj ET")},
		{num: 5, dict: "<< >>", stream: []byte("q " + img + " Q /Fm1 Do")},
	}, "trailer\n<< /Root 1 0 R /Size 6 >>\n%%EOF\n")

	got, err := ReadPDF(writeTempPDF(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Text) != 1 || !strings.Contains(got.Text[0], "Inside the form") {
		t.Fatalf("text: %q", got.Text)
	}
	for _, r := range got.Text[0] {
		if r < 0x20 && r != '\n' && r != '\t' {
			t.Fatalf("inline image bytes leaked into the text: %q", got.Text[0])
		}
	}
}

// TestReadPDFJoinsOneLine reads text placed word by word with Td on one line as
// one line, and a move down as a new line.
func TestReadPDFJoinsOneLine(t *testing.T) {
	content := "BT /F1 10 Tf 72 720 Td (Hello) Tj 30 0 Td (world) Tj 0 -20 Td (second line) Tj ET"
	body := buildPDF(t, []objSpec{
		{num: 1, dict: "<< /Type /Catalog /Pages 2 0 R >>"},
		{num: 2, dict: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>"},
		{num: 3, dict: "<< /Type /Page /Parent 2 0 R /Contents 5 0 R >>"},
		{num: 5, dict: "<< >>", stream: []byte(content)},
	}, "trailer\n<< /Root 1 0 R /Size 6 >>\n%%EOF\n")

	got, err := ReadPDF(writeTempPDF(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Text) != 1 {
		t.Fatalf("pages: %+v", got.Text)
	}
	lines := strings.Split(strings.TrimSpace(got.Text[0]), "\n")
	if len(lines) != 2 || lines[0] != "Hello world" || lines[1] != "second line" {
		t.Fatalf("lines: %q", lines)
	}
}
