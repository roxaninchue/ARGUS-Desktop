package docs

// Writing documents: a new Word (.docx) document from plain text, a new Excel
// (.xlsx) workbook from rows, and filling a PDF's text form fields. Only the
// standard library is used, the same as the readers: a .docx/.xlsx is a zip of
// XML, and a filled PDF is the same file rewritten with each field's value in
// its dictionary (plus /NeedAppearances, so a viewer draws the new value).

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ---------------- Word ----------------

// WriteDOCX writes a Word document where each line of text is a paragraph (a
// blank line is an empty paragraph, so text and spacing are kept).
func WriteDOCX(path, title, text string) error {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	var body strings.Builder
	if t := strings.TrimSpace(title); t != "" {
		body.WriteString(`<w:p><w:pPr><w:pStyle w:val="Title"/></w:pPr><w:r><w:t xml:space="preserve">` + xmlEscape(t) + `</w:t></w:r></w:p>`)
	}
	for _, line := range lines {
		body.WriteString(`<w:p><w:r><w:t xml:space="preserve">` + xmlEscape(line) + `</w:t></w:r></w:p>`)
	}
	doc := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>` + body.String() +
		`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440"/></w:sectPr></w:body></w:document>`
	styles := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:rPr><w:b/><w:sz w:val="36"/></w:rPr></w:style></w:styles>`
	return writeZip(path, map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"word/document.xml": doc,
		"word/styles.xml":   styles,
	})
}

// ---------------- Excel ----------------

// WriteXLSX writes a workbook with one sheet whose rows are the given cells: a
// cell that is a number is stored as a number, everything else as text.
func WriteXLSX(path, sheet string, rows [][]string) error {
	if strings.TrimSpace(sheet) == "" {
		sheet = "Sheet1"
	}
	width := 0
	for _, r := range rows {
		if len(r) > width {
			width = len(r)
		}
	}
	if width == 0 {
		width = 1
	}
	var sd strings.Builder
	sd.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if len(rows) > 0 {
		fmt.Fprintf(&sd, `<dimension ref="A1:%s%d"/>`, colName(width-1), len(rows))
	}
	sd.WriteString("<sheetData>")
	for i, row := range rows {
		fmt.Fprintf(&sd, `<row r="%d">`, i+1)
		for j, cell := range row {
			ref := colName(j) + strconv.Itoa(i+1)
			if n, ok := excelNumber(cell); ok {
				fmt.Fprintf(&sd, `<c r="%s"><v>%s</v></c>`, ref, n)
				continue
			}
			if cell == "" {
				continue
			}
			fmt.Fprintf(&sd, `<c r="%s" t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, xmlEscape(cell))
		}
		sd.WriteString("</row>")
	}
	sd.WriteString("</sheetData></worksheet>")
	book := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` + xmlEscape(sheet) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`
	return writeZip(path, map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`,
		"xl/_rels/workbook.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`,
		"xl/workbook.xml":          book,
		"xl/worksheets/sheet1.xml": sd.String(),
		"xl/styles.xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="1"><font><sz val="11"/><name val="Calibri"/></font></fonts><fills count="1"><fill><patternFill patternType="none"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/></cellXfs></styleSheet>`,
	})
}

// excelNumber is a cell's number when it is one (and not a phone number or an
// amount written with leading zeros).
func excelNumber(s string) (string, bool) {
	t := strings.TrimSpace(s)
	if t == "" || t == "-" {
		return "", false
	}
	if len(t) > 1 && t[0] == '0' && t[1] != '.' {
		return "", false
	}
	if len(t) > 1 && (t[0] == '+') {
		return "", false
	}
	if _, err := strconv.ParseFloat(t, 64); err != nil {
		return "", false
	}
	return t, true
}

// colName is a 0-based column's letters: 0 → A, 25 → Z, 26 → AA.
func colName(i int) string {
	if i < 0 {
		return "A"
	}
	var b []byte
	for n := i; ; n = n/26 - 1 {
		b = append([]byte{byte('A' + n%26)}, b...)
		if n < 26 {
			break
		}
	}
	return string(b)
}

// writeZip writes a zip of the given parts (folders are created).
func writeZip(path string, files map[string]string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, err := w.Create(n)
		if err != nil {
			return err
		}
		if _, err := f.Write([]byte(files[n])); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
	}
	return b.String()
}

// ---------------- PDF forms ----------------

// PDFFields lists a PDF's fillable text fields and the values they hold now (a
// field with no value is listed with an empty one).
func PDFFields(path string) (map[string]string, error) {
	d, err := openPDF(path)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, n := range d.nums() {
		o := d.objs[n]
		name := fieldName(o.dict)
		if name == "" || fieldType(d, n) != "Tx" {
			continue
		}
		out[name] = fieldValue(o.dict)
	}
	if len(out) == 0 {
		return nil, errors.New("this PDF has no fillable text form fields")
	}
	return out, nil
}

// FillPDF writes the given values into a PDF's text form fields and saves the
// file, returning the fields it set and the names the form doesn't have.
func FillPDF(path string, values map[string]string) (filled, missing []string, err error) {
	d, err := openPDF(path)
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(values))
	for k := range values {
		names = append(names, k)
	}
	sort.Strings(names)
	touched := map[int]bool{}
	for _, want := range names {
		found := false
		for _, n := range d.nums() {
			o := d.objs[n]
			if fieldName(o.dict) != want || fieldType(d, n) != "Tx" {
				continue
			}
			o.dict = setPDFValue(o.dict, values[want])
			touched[n] = true
			found = true
			filled = append(filled, want)
		}
		if !found {
			missing = append(missing, want)
		}
	}
	if len(touched) == 0 {
		if len(missing) > 0 {
			return nil, missing, errors.New("no field in this PDF has that name")
		}
		return nil, nil, errors.New("this PDF has no fillable text form fields")
	}
	if cat := d.rootNum3(); cat != 0 {
		if o := d.objs[cat]; o != nil {
			if af := refOf(o.dict, "/AcroForm"); af != 0 {
				if a := d.objs[af]; a != nil && !bytes.Contains(a.dict, []byte("/NeedAppearances")) {
					a.dict = appendDict(a.dict, "/NeedAppearances true")
				}
			}
		}
	}
	out, err := d.rewrite()
	if err != nil {
		return filled, missing, err
	}
	if err := os.WriteFile(path, out, 0o644); err != nil {
		return filled, missing, err
	}
	return filled, missing, nil
}

func (d *pdfDoc) nums() []int {
	out := make([]int, 0, len(d.objs))
	for n := range d.objs {
		out = append(out, n)
	}
	sort.Ints(out)
	return out
}

// rootNum3 is the catalog's object number, read the same way ReadPDF reads it.
func (d *pdfDoc) rootNum3() int {
	for _, n := range d.nums() {
		if bytes.Contains(d.objs[n].dict, []byte("/Type/Catalog")) || bytes.Contains(d.objs[n].dict, []byte("/Type /Catalog")) {
			return n
		}
	}
	return 0
}

// fieldName is a field dictionary's /T (its name), unescaped.
func fieldName(dict []byte) string {
	// /T as a complete key (not part of /Type, /Trademark etc.).
	i := indexKey(dict, "/T")
	if i < 0 {
		return ""
	}
	rest := bytes.TrimLeft(dict[i+len("/T"):], " \r\n\t")
	if len(rest) == 0 || rest[0] != '(' {
		return ""
	}
	s, _ := literal(rest)
	return s
}

// fieldType is a field's /FT, following /Parent when the field itself doesn't
// carry it (a child field inherits the type).
func fieldType(d *pdfDoc, n int) string {
	o := d.objs[n]
	for depth := 0; o != nil && depth < 8; depth++ {
		if ft := nameValue(o.dict, "/FT"); ft != "" {
			return ft
		}
		parent := refOf(o.dict, "/Parent")
		if parent == 0 {
			break
		}
		o = d.objs[parent]
	}
	return ""
}

// nameValue is a dictionary's value for a key that is a name (/FT /Tx → Tx).
func nameValue(dict []byte, key string) string {
	i := indexKey(dict, key)
	if i < 0 {
		return ""
	}
	rest := bytes.TrimLeft(dict[i+len(key):], " \r\n\t")
	if len(rest) == 0 || rest[0] != '/' {
		return ""
	}
	j := 1
	for j < len(rest) && !space(rest[j]) && !delim(rest[j]) {
		j++
	}
	return string(rest[1:j])
}

// fieldValue is a field's current /V as text ("" when it has none).
func fieldValue(dict []byte) string {
	i := bytes.Index(dict, []byte("/V"))
	if i < 0 {
		return ""
	}
	rest := bytes.TrimLeft(dict[i+2:], " \r\n\t")
	if len(rest) == 0 {
		return ""
	}
	switch rest[0] {
	case '(':
		s, _ := literal(rest)
		return s
	case '<':
		s, _ := hexString(rest)
		return s
	}
	return ""
}

// setPDFValue sets a field dictionary's /V to text, replacing a value it had.
func setPDFValue(dict []byte, v string) []byte {
	dict = dropKey(dict, "/V")
	return appendDict(dict, "/V ("+escapePDFString(v)+")")
}

// appendDict adds an entry before a dictionary's closing >>.
func appendDict(dict []byte, entry string) []byte {
	d := bytes.TrimRight(dict, " \r\n\t")
	if bytes.HasSuffix(d, []byte(">>")) {
		return append(append(append([]byte{}, d[:len(d)-2]...), ' '), []byte(entry+" >>")...)
	}
	return append(append([]byte{}, dict...), []byte(" "+entry)...)
}

// dropKey removes a direct key and its value from a dictionary (the value of /V
// is a string, a hex string or a reference).
func dropKey(dict []byte, key string) []byte {
	i := bytes.Index(dict, []byte(key))
	if i < 0 {
		return dict
	}
	j := i + len(key)
	for j < len(dict) && space(dict[j]) {
		j++
	}
	switch {
	case j < len(dict) && dict[j] == '(':
		_, n := literal(dict[j:])
		j += n
	case j < len(dict) && dict[j] == '<' && j+1 < len(dict) && dict[j+1] != '<':
		_, n := hexString(dict[j:])
		j += n
	default:
		if m := refK.FindSubmatchIndex(dict[j:]); m != nil && m[0] == 0 {
			j += m[1]
		} else {
			k := j
			for k < len(dict) && !space(dict[k]) && !delim(dict[k]) {
				k++
			}
			j = k
		}
	}
	out := append([]byte{}, dict[:i]...)
	out = append(out, dict[j:]...)
	return out
}

// escapePDFString writes text inside a PDF string: ( ) and \ escaped.
func escapePDFString(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '(', ')', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// indexKey finds a PDF name as a complete key (not as a substring of a longer
// name like /Type containing /T): it must be followed by a delimiter or end of
// the dictionary.
func indexKey(dict []byte, key string) int {
	k := []byte(key)
	idx := 0
	for {
		i := bytes.Index(dict[idx:], k)
		if i < 0 {
			return -1
		}
		i += idx
		after := i + len(k)
		if after >= len(dict) {
			return i // key at the very end
		}
		ch := dict[after]
		if isKeyDelim(ch) {
			return i
		}
		// It is part of a longer name (e.g. /T inside /Type): skip past it.
		idx = after
	}
}

func isKeyDelim(ch byte) bool {
	switch ch {
	case ' ', '\t', '\n', '\r', '(', '/', '<', '[', '>', ']', '{', '}':
		return true
	}
	return false
}

var lengthEntryK = regexp.MustCompile(`/Length\s+(?:\d+\s+\d+\s+R|\d+)`)

// rewrite writes the whole document out again with a classic cross-reference
// table: every object as it now is, its stream's /Length set to the real length.
func (d *pdfDoc) rewrite() ([]byte, error) {
	nums := d.nums()
	root := d.rootNum3()
	if root == 0 {
		return nil, errors.New("this PDF has no catalog object, so it can't be rewritten")
	}
	maxNum := 0
	if len(nums) > 0 {
		maxNum = nums[len(nums)-1]
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offsets := map[int]int{}
	for _, n := range nums {
		if n <= 0 {
			continue
		}
		o := d.objs[n]
		offsets[n] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n", n)
		dict := o.dict
		if o.raw != nil {
			dict = lengthEntryK.ReplaceAll(dict, []byte("/Length "+strconv.Itoa(len(o.raw))))
			b.Write(bytes.TrimRight(dict, " \r\n\t"))
			b.WriteString("\nstream\n")
			b.Write(o.raw)
			b.WriteString("\nendstream")
		} else {
			b.Write(bytes.TrimRight(dict, " \r\n\t"))
		}
		b.WriteString("\nendobj\n")
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n", maxNum+1)
	b.WriteString("0000000000 65535 f \n")
	for i := 1; i <= maxNum; i++ {
		if off, ok := offsets[i]; ok {
			fmt.Fprintf(&b, "%010d 00000 n \n", off)
		} else {
			b.WriteString("0000000000 65535 f \n")
		}
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", maxNum+1, root, xref)
	return b.Bytes(), nil
}

// openPDF parses a PDF the way ReadPDF does, refusing encrypted files.
func openPDF(path string) (*pdfDoc, error) {
	data, err := open(path)
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(data[:min(len(data), 1024)], []byte("%PDF-")) {
		return nil, fmt.Errorf("that isn't a PDF%s", extHint(path, ".pdf"))
	}
	lengths := objLengths(data)
	d := &pdfDoc{objs: scanPDF(data, lengths)}
	d.expandObjStm()
	if bytes.Contains(data[max(0, len(data)-4096):], []byte("/Encrypt")) {
		return nil, fmt.Errorf("%s is encrypted; fill it in a viewer, or save an unprotected copy first", filepath.Base(path))
	}
	return d, nil
}
