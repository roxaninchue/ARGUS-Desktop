// Package docs reads the documents people keep on this computer without sending
// them anywhere: the text of a PDF page by page, of a Word (.docx) document and
// of an Excel (.xlsx) workbook. Only the standard library is used: a PDF's text
// sits in its page content streams (usually zlib-compressed), and a .docx/.xlsx
// is a zip of XML.
//
// Limits, stated honestly. PDF text comes from each page's content stream, so a
// scan (an image inside a PDF) has no text and needs internal/ocr on a converted
// copy; a PDF whose fonts carry a custom encoding can come out garbled, and the
// Note says so instead of pretending. Word text is word/document.xml (body
// paragraphs, tables and line breaks, not headers, footnotes or comments).
// Excel cells use the stored values, with styled dates shown as dates.
package docs

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// maxSize is the biggest file Argus reads as a document (a bigger one is not a
// report or a contract but a database or a disk image).
const maxSize = 64 << 20

// open reads a document into memory and checks it is the size Argus expects.
func open(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("that's a folder, not a document")
	}
	if st.Size() > maxSize {
		return nil, fmt.Errorf("that file is %.1f MB, bigger than the %d MB Argus reads", float64(st.Size())/(1<<20), maxSize>>20)
	}
	return os.ReadFile(path)
}

// ---------------- PDF ----------------

// PDF is one PDF's text: how many pages it has, the text of each page ("" for a
// page whose content is an image, like a scan) and a Note when some of it could
// not be read cleanly.
type PDF struct {
	Pages int
	Text  []string
	Note  string
}

var (
	// objRe finds each indirect object. A stream that happens to contain the text
	// "endobj" cuts that object short; the worst case is one page losing text
	// rather than the whole file failing.
	objRe = regexp.MustCompile(`(?s)(\d+)\s+\d+\s+obj\b(.*?)endobj`)
	// pageRe marks a page object (not the /Pages node that lists them).
	pageRe = regexp.MustCompile(`/Type\s*/Page\b[^s]`)
	// contentsRe finds a page's content streams, one ref or a list of them.
	contentsRe = regexp.MustCompile(`/Contents\s*(?:(\d+)\s+\d+\s+R|\[([^\]]*)\])`)
	refRe      = regexp.MustCompile(`(\d+)\s+\d+\s+R`)
	// countRe is the /Count of the page tree, used when no page object parses.
	countRe = regexp.MustCompile(`/Count\s+(\d+)`)
)

// ReadPDF reads a PDF's text page by page.
func ReadPDF(path string) (PDF, error) {
	var out PDF
	data, err := open(path)
	if err != nil {
		return out, err
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return out, fmt.Errorf("that isn't a PDF%s", extHint(path, ".pdf"))
	}
	objs := pdfObjects(data)
	// Pages in the order their objects appear: writers allocate pages in document
	// order, and the /Kids tree only repeats that order.
	var nums []int
	for n, body := range objs {
		if pageRe.Match(body) {
			nums = append(nums, n)
		}
	}
	sort.Ints(nums)
	if len(nums) == 0 {
		// No page objects parsed (an unusual or damaged file): use the page tree's
		// /Count and read every readable content stream in file order.
		if m := countRe.FindSubmatch(data); m != nil {
			out.Pages, _ = strconv.Atoi(string(m[1]))
		}
		for _, n := range sortedKeys(objs) {
			if t := pageText(pdfDecode(pdfStream(objs[n]))); strings.TrimSpace(t) != "" {
				out.Text = append(out.Text, t)
			}
		}
		out.Pages = max(out.Pages, len(out.Text))
		out.Note = pdfNote(out.Text)
		return out, nil
	}
	out.Pages = len(nums)
	for _, n := range nums {
		out.Text = append(out.Text, pdfPageText(objs[n], objs))
	}
	out.Note = pdfNote(out.Text)
	return out, nil
}

// pdfObjects maps each indirect object's number to its body.
func pdfObjects(data []byte) map[int][]byte {
	out := map[int][]byte{}
	for _, m := range objRe.FindAllSubmatch(data, -1) {
		n, err := strconv.Atoi(string(m[1]))
		if err != nil {
			continue
		}
		if _, seen := out[n]; !seen {
			out[n] = m[2]
		}
	}
	return out
}

func sortedKeys(m map[int][]byte) []int {
	out := make([]int, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// pdfPageText is one page's text from its /Contents streams.
func pdfPageText(body []byte, objs map[int][]byte) string {
	m := contentsRe.FindSubmatch(body)
	if m == nil {
		return ""
	}
	var refs []int
	if len(m[1]) > 0 {
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			refs = append(refs, n)
		}
	} else {
		for _, r := range refRe.FindAllSubmatch(m[2], -1) {
			if n, err := strconv.Atoi(string(r[1])); err == nil {
				refs = append(refs, n)
			}
		}
	}
	var parts []string
	for _, n := range refs {
		if t := pageText(pdfDecode(pdfStream(objs[n]))); strings.TrimSpace(t) != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "\n")
}

// pdfStream is the bytes between "stream" and "endstream" in an object body.
func pdfStream(body []byte) []byte {
	i := bytes.Index(body, []byte("stream"))
	if i < 0 {
		return nil
	}
	rest := body[i+len("stream"):]
	switch {
	case bytes.HasPrefix(rest, []byte("\r\n")):
		rest = rest[2:]
	case bytes.HasPrefix(rest, []byte("\n")), bytes.HasPrefix(rest, []byte("\r")):
		rest = rest[1:]
	}
	j := bytes.Index(rest, []byte("endstream"))
	if j < 0 {
		return nil
	}
	return rest[:j]
}

// pdfDecode inflates a stream (zlib, then raw deflate) and falls back to the
// bytes as they are, which is how an uncompressed content stream is stored.
func pdfDecode(raw []byte) []byte {
	raw = bytes.TrimRight(raw, "\r\n")
	if len(raw) == 0 {
		return nil
	}
	if z, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
		var b bytes.Buffer
		if _, err := io.Copy(&b, z); err == nil {
			_ = z.Close()
			return b.Bytes()
		}
		_ = z.Close()
	}
	if b, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw))); err == nil && len(b) > 0 {
		return b
	}
	return raw
}

// pageText pulls the shown text out of a content stream: literal and hex strings
// before Tj, the array before TJ (a gap of 0.1 em or more is a space) and a line
// break at Td, TD, T* and ' (the operators that move to a new line).
func pageText(c []byte) string {
	var b, pending strings.Builder
	depth := 0
	flush := func() {
		if pending.Len() > 0 {
			b.WriteString(pending.String())
			pending.Reset()
		}
	}
	nl := func() {
		flush()
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") {
			b.WriteByte('\n')
		}
	}
	for i := 0; i < len(c); {
		ch := c[i]
		switch {
		case ch == '(':
			s, n := literal(c[i:])
			pending.WriteString(s)
			i += n
		case ch == '<' && i+1 < len(c) && c[i+1] == '<':
			i = skipDict(c, i)
		case ch == '<':
			s, n := hexString(c[i:])
			pending.WriteString(s)
			i += n
		case ch == '[':
			depth++
			i++
		case ch == ']':
			if depth > 0 {
				depth--
			}
			i++
		case ch == '%':
			for i < len(c) && c[i] != '\n' && c[i] != '\r' {
				i++
			}
		case ch == '-' || ch == '+' || ch == '.' || ch >= '0' && ch <= '9':
			f, n := number(c[i:])
			if depth > 0 && f <= -100 {
				pending.WriteByte(' ')
			}
			i += n
		case ch == '/':
			i++
			for i < len(c) && !delim(c[i]) {
				i++
			}
		case ch == '\'' || ch == '"':
			nl()
			i++
		case space(ch) || ch == '>' || ch == '{' || ch == '}':
			i++
		default:
			op, n := operator(c[i:])
			if n == 0 {
				i++
				continue
			}
			i += n
			switch op {
			case "Tj", "TJ", "ET":
				flush()
			case "Td", "TD", "T*":
				nl()
			}
		}
	}
	flush()
	return cleanText(b.String())
}

// literal reads a PDF string in parentheses, with its escapes, and returns the
// text and how many bytes it used.
func literal(c []byte) (string, int) {
	if len(c) == 0 || c[0] != '(' {
		return "", 1
	}
	var b []byte
	level := 1
	for i := 1; i < len(c); i++ {
		switch c[i] {
		case '\\':
			if i+1 >= len(c) {
				return asStr(b), i + 1
			}
			i++
			switch c[i] {
			case 'n':
				b = append(b, '\n')
			case 'r':
				b = append(b, '\r')
			case 't':
				b = append(b, '\t')
			case 'b':
				b = append(b, '\b')
			case 'f':
				b = append(b, '\f')
			case '\n', '\r':
				// A line continuation: nothing is added.
			default:
				if c[i] >= '0' && c[i] <= '7' {
					v, n := 0, 0
					for n < 3 && i < len(c) && c[i] >= '0' && c[i] <= '7' {
						v = v*8 + int(c[i]-'0')
						i++
						n++
					}
					i--
					b = append(b, byte(v))
				} else {
					b = append(b, c[i])
				}
			}
		case '(':
			level++
			b = append(b, '(')
		case ')':
			level--
			if level == 0 {
				return asStr(b), i + 1
			}
			b = append(b, ')')
		default:
			b = append(b, c[i])
		}
	}
	return asStr(b), len(c)
}

// hexString reads a PDF string in angle brackets (<48656c6c6f>).
func hexString(c []byte) (string, int) {
	end := bytes.IndexByte(c, '>')
	if end < 0 {
		return "", len(c)
	}
	var b []byte
	hi := -1
	for _, ch := range c[1:end] {
		v, ok := hexVal(ch)
		if !ok {
			continue
		}
		if hi < 0 {
			hi = v
			continue
		}
		b = append(b, byte(hi<<4|v))
		hi = -1
	}
	if hi >= 0 {
		b = append(b, byte(hi<<4))
	}
	return asStr(b), end + 1
}

func hexVal(ch byte) (int, bool) {
	switch {
	case ch >= '0' && ch <= '9':
		return int(ch - '0'), true
	case ch >= 'a' && ch <= 'f':
		return int(ch-'a') + 10, true
	case ch >= 'A' && ch <= 'F':
		return int(ch-'A') + 10, true
	}
	return 0, false
}

// skipDict skips a << … >> dictionary so its /Name strings aren't read as text.
func skipDict(c []byte, i int) int {
	level := 0
	for i < len(c) {
		switch {
		case c[i] == '<' && i+1 < len(c) && c[i+1] == '<':
			level++
			i += 2
		case c[i] == '>' && i+1 < len(c) && c[i+1] == '>':
			level--
			i += 2
			if level <= 0 {
				return i
			}
		case c[i] == '(':
			_, n := literal(c[i:])
			i += n
		default:
			i++
		}
	}
	return i
}

// asStr turns a PDF string's bytes into text: UTF-16BE when it starts with the
// byte order mark, otherwise UTF-8 if it is valid, else Latin-1.
func asStr(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
		}
		return string(utf16.Decode(u))
	}
	if utf8.Valid(b) {
		return string(b)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

func number(c []byte) (float64, int) {
	n := 0
	for n < len(c) && (c[n] >= '0' && c[n] <= '9' || c[n] == '-' || c[n] == '+' || c[n] == '.') {
		n++
	}
	f, err := strconv.ParseFloat(string(c[:n]), 64)
	if err != nil {
		return 0, max(n, 1)
	}
	return f, n
}

func operator(c []byte) (string, int) {
	n := 0
	for n < len(c) && !space(c[n]) && !delim(c[n]) {
		n++
	}
	if n == 0 {
		return "", 0
	}
	return string(c[:n]), n
}

func delim(ch byte) bool {
	switch ch {
	case '(', ')', '<', '>', '[', ']', '{', '}', '/', '%':
		return true
	}
	return false
}

func space(ch byte) bool {
	return ch == ' ' || ch == '\n' || ch == '\r' || ch == '\t' || ch == '\f' || ch == 0
}

// cleanText tidies extracted text: trailing spaces, more than one blank line and
// control characters.
func cleanText(s string) string {
	var b strings.Builder
	blank := 0
	for _, line := range strings.Split(s, "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			blank++
			if blank > 1 {
				continue
			}
		} else {
			blank = 0
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

// pdfNote flags pages that came out garbled: a custom font encoding shows up as
// private-use codepoints or unprintable text, and saying so is better than
// handing the model noise as if it were the document.
func pdfNote(pages []string) string {
	var n, odd int
	for _, p := range pages {
		for _, r := range p {
			n++
			if r < 0x20 && r != '\n' && r != '\t' || r >= 0xE000 && r <= 0xF8FF || r >= 0xF0000 || r == 0xFFFD {
				odd++
			}
		}
	}
	if n < 200 || odd*3 < n {
		return ""
	}
	return "some pages use embedded fonts with a custom encoding, so their text may come out garbled; ocr reads a screenshot of the page, and a PDF exported with text reads cleanly"
}

// ---------------- Word ----------------

// ReadDOCX reads the text of a Word (.docx) document: paragraphs as lines,
// table cells separated by tabs and line breaks kept.
func ReadDOCX(path string) (string, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("that isn't a Word .docx file%s (%v)", extHint(path, ".docx"), err)
	}
	defer z.Close()
	f := zipFile(z, "word/document.xml")
	if f == nil {
		return "", errors.New("that .docx has no word/document.xml, so its text can't be read")
	}
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	return docxText(rc), nil
}

// docxText reads Word body text from word/document.xml: paragraphs as lines,
// and a table as one line per row with its cells separated by tabs (a paragraph
// inside a cell doesn't break the row). A document cut short still reads up to
// the cut.
func docxText(r io.Reader) string {
	var b strings.Builder
	inText := false
	table, cell := 0, 0
	d := xml.NewDecoder(r)
	for {
		t, err := d.Token()
		if err != nil {
			break
		}
		switch tok := t.(type) {
		case xml.StartElement:
			switch tok.Name.Local {
			case "t":
				inText = true
			case "tab":
				b.WriteByte('\t')
			case "br", "cr":
				b.WriteByte('\n')
			case "tbl":
				table++
			case "tr":
				cell = 0
			case "tc":
				if table > 0 {
					if cell > 0 {
						b.WriteByte('\t')
					}
					cell++
				}
			}
		case xml.EndElement:
			switch tok.Name.Local {
			case "t":
				inText = false
			case "p":
				if table == 0 {
					b.WriteByte('\n')
				}
			case "tr":
				if table > 0 {
					b.WriteByte('\n')
				}
			case "tbl":
				if table > 0 {
					table--
				}
			}
		case xml.CharData:
			if inText {
				b.WriteString(string(tok))
			}
		}
	}
	return tidy(b.String())
}

// tidy trims each line's right-hand tabs and spaces, collapses blank lines and
// drops the ones at the start and end.
func tidy(s string) string {
	var out []string
	blank := 0
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimRight(line, "\t ")
		if line == "" {
			blank++
			if blank > 1 || len(out) == 0 {
				continue
			}
		} else {
			blank = 0
		}
		out = append(out, line)
	}
	for len(out) > 0 && strings.TrimSpace(out[len(out)-1]) == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

// ---------------- Excel ----------------

// Sheets lists an Excel (.xlsx) workbook's sheet names in order.
func Sheets(path string) ([]string, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, fmt.Errorf("that isn't an Excel .xlsx file%s (%v)", extHint(path, ".xlsx"), err)
	}
	defer z.Close()
	names, _ := workbookSheets(z)
	if len(names) == 0 {
		return nil, errors.New("that workbook has no sheets")
	}
	return names, nil
}

// ReadXLSX reads rows of one sheet, the first one when sheet is empty: cells are
// separated by tabs and rows by lines, using the stored values, with a styled
// date shown as a date.
func ReadXLSX(path, sheet string, maxRows int) (string, error) {
	if maxRows <= 0 {
		maxRows = 60
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		return "", fmt.Errorf("that isn't an Excel .xlsx file%s (%v)", extHint(path, ".xlsx"), err)
	}
	defer z.Close()
	names, targets := workbookSheets(z)
	if len(names) == 0 {
		return "", errors.New("that workbook has no sheets")
	}
	title, file := strings.TrimSpace(sheet), ""
	for i, n := range names {
		if title == "" || strings.EqualFold(n, title) {
			title, file = n, targets[i]
			break
		}
	}
	if file == "" {
		return "", fmt.Errorf("no sheet called %q in that workbook; its sheets are %s", sheet, strings.Join(names, ", "))
	}
	f := zipFile(z, file)
	if f == nil {
		return "", fmt.Errorf("the sheet %q is missing from the file", title)
	}
	rc, err := f.Open()
	if err != nil {
		return "", err
	}
	defer rc.Close()
	rows, err := sheetRows(rc, sharedStrings(z), dateStyles(z), maxRows)
	if err != nil && len(rows) == 0 {
		return "", err
	}
	head := "Sheet: " + title
	if len(names) > 1 {
		head += " (of " + strings.Join(names, ", ") + ")"
	}
	if len(rows) == 0 {
		return head + "\n\n(no rows with values)", nil
	}
	return head + "\n\n" + strings.Join(rows, "\n"), nil
}

// workbookSheets lists the sheet names in workbook order and the file each one
// lives in (xl/worksheets/sheet1.xml…), through xl/_rels/workbook.xml.rels.
func workbookSheets(z *zip.ReadCloser) (names, targets []string) {
	rels := map[string]string{}
	if f := zipFile(z, "xl/_rels/workbook.xml.rels"); f != nil {
		if rc, err := f.Open(); err == nil {
			var b struct {
				Rel []struct {
					ID     string `xml:"Id,attr"`
					Target string `xml:"Target,attr"`
				} `xml:"Relationship"`
			}
			if err := xml.NewDecoder(rc).Decode(&b); err == nil {
				for _, r := range b.Rel {
					t := strings.TrimPrefix(r.Target, "/")
					if !strings.HasPrefix(t, "xl/") {
						t = "xl/" + strings.TrimPrefix(t, "./")
					}
					rels[r.ID] = t
				}
			}
			_ = rc.Close()
		}
	}
	var ids []string
	if f := zipFile(z, "xl/workbook.xml"); f != nil {
		if rc, err := f.Open(); err == nil {
			var b struct {
				Sheets []struct {
					Name string `xml:"name,attr"`
					ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
				} `xml:"sheets>sheet"`
			}
			if err := xml.NewDecoder(rc).Decode(&b); err == nil {
				for _, s := range b.Sheets {
					names = append(names, s.Name)
					ids = append(ids, s.ID)
				}
			}
			_ = rc.Close()
		}
	}
	if len(names) == 0 {
		// No workbook (a hand-built file): take every sheet file in the archive.
		for _, f := range z.File {
			if strings.HasPrefix(f.Name, "xl/worksheets/") && strings.HasSuffix(f.Name, ".xml") {
				names = append(names, "sheet"+strconv.Itoa(len(names)+1))
				targets = append(targets, f.Name)
			}
		}
		return names, targets
	}
	for i, id := range ids {
		if t := rels[id]; t != "" {
			targets = append(targets, t)
		} else {
			targets = append(targets, fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1))
		}
	}
	return names, targets
}

func zipFile(z *zip.ReadCloser, name string) *zip.File {
	name = strings.TrimPrefix(name, "/")
	for _, f := range z.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// sharedStrings reads xl/sharedStrings.xml: the strings cells point at by index.
func sharedStrings(z *zip.ReadCloser) []string {
	f := zipFile(z, "xl/sharedStrings.xml")
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	var out []string
	var cur strings.Builder
	in := false
	d := xml.NewDecoder(rc)
	for {
		t, err := d.Token()
		if err != nil {
			break
		}
		switch tok := t.(type) {
		case xml.StartElement:
			switch tok.Name.Local {
			case "si":
				cur.Reset()
			case "t":
				in = true
			}
		case xml.EndElement:
			switch tok.Name.Local {
			case "t":
				in = false
			case "si":
				out = append(out, cur.String())
			}
		case xml.CharData:
			if in {
				cur.WriteString(string(tok))
			}
		}
	}
	return out
}

// dateStyles reads xl/styles.xml: for each cell format index, true when the
// format shows a date or a time.
func dateStyles(z *zip.ReadCloser) []bool {
	f := zipFile(z, "xl/styles.xml")
	if f == nil {
		return nil
	}
	rc, err := f.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()
	var b struct {
		NumFmts []struct {
			ID   int    `xml:"numFmtId,attr"`
			Code string `xml:"formatCode,attr"`
		} `xml:"numFmts>numFmt"`
		Xfs []struct {
			ID int `xml:"numFmtId,attr"`
		} `xml:"cellXfs>xf"`
	}
	if err := xml.NewDecoder(rc).Decode(&b); err != nil {
		return nil
	}
	custom := map[int]string{}
	for _, n := range b.NumFmts {
		custom[n.ID] = n.Code
	}
	out := make([]bool, len(b.Xfs))
	for i, x := range b.Xfs {
		out[i] = isDateFmt(x.ID, custom[x.ID])
	}
	return out
}

// isDateFmt is true for Excel's built-in date and time formats (14–22, 45–47)
// and for a custom format that spells out a year, month, day, hour or minute.
func isDateFmt(id int, code string) bool {
	if id >= 14 && id <= 22 || id >= 45 && id <= 47 {
		return true
	}
	if id < 164 || code == "" {
		return false
	}
	var b strings.Builder
	inQuote, inBracket := false, false
	for i := 0; i < len(code); i++ {
		switch ch := code[i]; {
		case ch == '"':
			inQuote = !inQuote
		case inQuote:
		case ch == '[':
			inBracket = true
		case ch == ']':
			inBracket = false
		case inBracket:
		case ch == '\\':
			i++
		default:
			b.WriteByte(ch)
		}
	}
	f := strings.ToLower(b.String())
	return strings.ContainsAny(f, "ymdhs") && !strings.Contains(f, "general")
}

// sheetRows reads one sheet's rows: cells joined by tabs, values from the shared
// strings, inline strings, numbers, booleans, a formula's result and dates.
func sheetRows(r io.Reader, shared []string, dates []bool, maxRows int) ([]string, error) {
	var out []string
	var row []string
	var val strings.Builder
	kind, style := "", 0
	inVal, inInline, inText := false, false, false
	d := xml.NewDecoder(r)
	for {
		t, err := d.Token()
		if err != nil {
			if err == io.EOF {
				break
			}
			return out, err
		}
		switch tok := t.(type) {
		case xml.StartElement:
			switch tok.Name.Local {
			case "row":
				row = row[:0]
			case "c":
				kind, style, inInline = "", 0, false
				for _, a := range tok.Attr {
					switch a.Name.Local {
					case "t":
						kind = a.Value
					case "s":
						style, _ = strconv.Atoi(a.Value)
					}
				}
				col := 0
				for _, a := range tok.Attr {
					if a.Name.Local == "r" {
						col = cellCol(a.Value)
					}
				}
				// Keep the columns under their letters, so a gap shows as an empty cell.
				for len(row) < col {
					row = append(row, "")
				}
				if len(row) == col {
					row = append(row, "")
				}
			case "v":
				inVal = true
				val.Reset()
			case "is":
				inInline = true
			case "t":
				if inInline {
					inText = true
				}
			}
		case xml.EndElement:
			switch tok.Name.Local {
			case "v":
				inVal = false
				setCell(row, val.String(), kind, shared, dates, style)
			case "t":
				inText = false
			case "c":
				if inInline {
					setCell(row, val.String(), kind, shared, dates, style)
					inInline = false
				}
			case "row":
				for len(row) > 0 && row[len(row)-1] == "" {
					row = row[:len(row)-1]
				}
				if len(row) > 0 {
					out = append(out, strings.Join(row, "\t"))
				}
				if len(out) >= maxRows {
					return out, nil
				}
			}
		case xml.CharData:
			if inVal || inText {
				val.WriteString(string(tok))
			}
		}
	}
	return out, nil
}

// setCell writes one cell's shown value into the row's last column.
func setCell(row []string, v, kind string, shared []string, dates []bool, style int) {
	if len(row) == 0 {
		return
	}
	cell := v
	switch kind {
	case "s":
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 && n < len(shared) {
			cell = shared[n]
		} else {
			cell = ""
		}
	case "b":
		if v == "1" {
			cell = "TRUE"
		} else if v == "0" {
			cell = "FALSE"
		}
	case "":
		// A number with a date format is a date.
		if style >= 0 && style < len(dates) && dates[style] {
			if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
				cell = excelDate(f)
			}
		}
	}
	row[len(row)-1] = cell
}

// cellCol is a cell's 0-based column from its letters: A1 → 0, B4 → 1, AA7 → 26.
func cellCol(ref string) int {
	col, seen := 0, false
	for i := 0; i < len(ref); i++ {
		ch := ref[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		if ch < 'A' || ch > 'Z' {
			break
		}
		col = col*26 + int(ch-'A') + 1
		seen = true
	}
	if !seen {
		return 0
	}
	return col - 1
}

// excelDate shows an Excel serial number as a date: day 1 is 1900-01-01, and a
// number of 60 or more is one day later because Excel counts a 29 Feb 1900 that
// never existed. A fraction of a day becomes HH:MM.
func excelDate(serial float64) string {
	if serial <= 0 || serial > 2958465 {
		return strconv.FormatFloat(serial, 'f', -1, 64)
	}
	days := int(serial)
	if days >= 60 {
		days--
	}
	day := time.Date(1899, 12, 31, 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
	out := day.Format("2006-01-02")
	if frac := serial - float64(int(serial)); frac >= 0.5/86400 {
		secs := int(frac*86400 + 0.5)
		if h, m := secs/3600, secs%3600/60; h > 0 || m > 0 {
			out += fmt.Sprintf(" %02d:%02d", h, m)
		}
	}
	return out
}

// extHint names the reader a file needs when a reader was handed another kind of
// document.
func extHint(path, want string) string {
	ext := strings.ToLower(filepath.Ext(path))
	if ext == "" || ext == want {
		return ""
	}
	switch ext {
	case ".pdf":
		return " (read it with pdf_read)"
	case ".docx":
		return " (read it with docx_read)"
	case ".xlsx":
		return " (read it with xlsx_read)"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return " (read the text in it with ocr)"
	case ".doc", ".xls", ".ppt", ".odt", ".ods":
		return " (save it as " + want + " and read it again: Argus reads .docx and .xlsx, not the older " + ext + ")"
	}
	return " (" + ext + " is not a document kind Argus reads)"
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
