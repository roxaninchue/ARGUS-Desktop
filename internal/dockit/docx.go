package dockit

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
)

// Word documents (.docx): read as Markdown-like text, written from Markdown, and edited in place by replacing one
// exact piece of text or by adding Markdown at the end. Edits change word/document.xml alone and copy every other part
// of the file byte for byte, so styles, images, headers and comments stay as they were.

const docMain = "word/document.xml"

// ---------------- reading ----------------

// readDOCX returns the body of a .docx as text: headings as "#" lines, list paragraphs as "- " lines, tables as
// "|"-separated rows, one paragraph per line.
func readDOCX(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", errNotZip("Word document")
	}
	body, err := zipFile(zr, docMain)
	if err != nil {
		return "", fmt.Errorf("not a Word document: it has no %s", docMain)
	}
	headings, lists := docxStyleKinds(zr)
	return docxText(body, headings, lists)
}

// docxStyleKinds reads word/styles.xml: the style ids that are headings, with their levels ("heading 1", "Title"),
// and the ids of list styles ("List Bullet", "List Number 2"), whose numbering comes from the style.
func docxStyleKinds(zr *zip.Reader) (map[string]int, map[string]bool) {
	out := map[string]int{}
	lists := map[string]bool{}
	b, err := zipFile(zr, "word/styles.xml")
	if err != nil {
		return out, lists
	}
	dec := xml.NewDecoder(bytes.NewReader(b))
	id := ""
	for {
		t, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch se.Name.Local {
		case "style":
			id = attr(se, "styleId")
		case "name":
			if id == "" {
				continue
			}
			n := strings.ToLower(attr(se, "val"))
			if strings.HasPrefix(n, "list bullet") || strings.HasPrefix(n, "list number") {
				lists[id] = true
			}
			if n == "title" {
				out[id] = 1
			} else if strings.HasPrefix(n, "heading ") {
				if lv, err := strconv.Atoi(strings.TrimPrefix(n, "heading ")); err == nil && lv >= 1 && lv <= 6 {
					out[id] = lv
				}
			}
		}
	}
	return out, lists
}

func attr(se xml.StartElement, local string) string {
	for _, a := range se.Attr {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func docxText(body []byte, headings map[string]int, lists map[string]bool) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader(body))
	var out strings.Builder
	var para strings.Builder
	level, list, inT := 0, false, false
	tableDepth := 0
	var row []string
	cellStart := 0
	pDepth := 0
	for {
		t, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("the document's text couldn't be read: %v", err)
		}
		switch e := t.(type) {
		case xml.StartElement:
			switch e.Name.Local {
			case "p":
				pDepth++
				if pDepth == 1 {
					para.Reset()
					level, list = 0, false
				}
			case "pStyle":
				v := attr(e, "val")
				if lv, ok := headings[v]; ok {
					level = lv
				} else if lv := builtinHeading(v); lv > 0 {
					level = lv
				}
				if lists[v] {
					list = true
				}
			case "numPr":
				list = true
			case "t":
				inT = true
			case "tab":
				if pDepth > 0 {
					para.WriteByte('\t')
				}
			case "br", "cr":
				if pDepth > 0 {
					para.WriteByte(' ')
				}
			case "tbl":
				tableDepth++
			case "tr":
				if tableDepth == 1 {
					row = nil
				}
			case "tc":
				if tableDepth == 1 {
					cellStart = 0
				}
			}
		case xml.EndElement:
			switch e.Name.Local {
			case "t":
				inT = false
			case "p":
				pDepth--
				if pDepth > 0 {
					continue
				}
				text := strings.TrimRight(para.String(), " \t")
				if tableDepth > 0 {
					if cellStart > 0 && len(row) > 0 {
						row[len(row)-1] += " " + text
					} else {
						row = append(row, text)
					}
					cellStart++
					continue
				}
				switch {
				case text == "":
					out.WriteString("\n")
				case level > 0:
					out.WriteString(strings.Repeat("#", level) + " " + text + "\n")
				case list:
					out.WriteString("- " + text + "\n")
				default:
					out.WriteString(text + "\n")
				}
			case "tr":
				if tableDepth == 1 {
					out.WriteString("| " + strings.Join(row, " | ") + " |\n")
				}
			case "tbl":
				tableDepth--
			}
		case xml.CharData:
			if inT && pDepth > 0 {
				para.Write(e)
			}
		}
	}
	return collapseBlank(out.String()), nil
}

// builtinHeading reads "Heading2", "heading 2" or "Title" as a level when styles.xml doesn't name the style.
func builtinHeading(id string) int {
	l := strings.ToLower(strings.ReplaceAll(id, " ", ""))
	if l == "title" {
		return 1
	}
	if strings.HasPrefix(l, "heading") {
		if n, err := strconv.Atoi(strings.TrimPrefix(l, "heading")); err == nil && n >= 1 && n <= 6 {
			return n
		}
	}
	return 0
}

// collapseBlank keeps at most one blank line in a row and trims the ends.
func collapseBlank(s string) string {
	lines := strings.Split(s, "\n")
	var out []string
	blank := 0
	for _, l := range lines {
		if strings.TrimSpace(l) == "" {
			blank++
			if blank > 1 {
				continue
			}
			l = ""
		} else {
			blank = 0
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// ---------------- writing ----------------

// docxBody is the body XML for Markdown blocks. standalone uses this package's own styles and numbering (a new
// document); otherwise every paragraph carries its formatting directly, so it looks right inside any document.
type docxBody struct {
	b          strings.Builder
	standalone bool
	nums       []int // for a standalone document: one numbering instance per numbered list, with its start
}

func xmlText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\t' || r == '\n' || r == '\r' || r >= 0x20 && r != 0xFFFE && r != 0xFFFF && !(r >= 0xD800 && r <= 0xDFFF) {
			b.WriteRune(r)
		}
	}
	return html.EscapeString(b.String())
}

func (d *docxBody) runs(spans []Span, size int, bold bool) {
	for _, s := range spans {
		d.b.WriteString("<w:r><w:rPr>")
		if s.Code {
			d.b.WriteString(`<w:rFonts w:ascii="Courier New" w:hAnsi="Courier New" w:cs="Courier New"/>`)
		}
		if s.Bold || bold {
			d.b.WriteString("<w:b/>")
		}
		if s.Italic {
			d.b.WriteString("<w:i/>")
		}
		if size > 0 {
			fmt.Fprintf(&d.b, `<w:sz w:val="%d"/><w:szCs w:val="%d"/>`, size, size)
		}
		d.b.WriteString(`</w:rPr>`)
		for i, part := range strings.Split(s.Text, "\t") { // a tab is its own element in a run
			if i > 0 {
				d.b.WriteString("<w:tab/>")
			}
			if part != "" {
				d.b.WriteString(`<w:t xml:space="preserve">` + xmlText(part) + `</w:t>`)
			}
		}
		d.b.WriteString("</w:r>")
	}
}

var docxHeadingSize = []int{40, 32, 28, 26, 24, 22} // half-points

func (d *docxBody) block(bl Block) {
	switch bl.Kind {
	case BlockHeading:
		if d.standalone {
			fmt.Fprintf(&d.b, `<w:p><w:pPr><w:pStyle w:val="Heading%d"/></w:pPr>`, bl.Level)
			d.runs(bl.Spans, 0, false)
		} else {
			fmt.Fprintf(&d.b, `<w:p><w:pPr><w:pStyle w:val="Heading%d"/><w:keepNext/><w:spacing w:before="240" w:after="120"/></w:pPr>`, bl.Level)
			d.runs(bl.Spans, docxHeadingSize[bl.Level-1], true)
		}
		d.b.WriteString("</w:p>")
	case BlockPara:
		d.b.WriteString("<w:p>")
		d.runs(bl.Spans, 0, false)
		d.b.WriteString("</w:p>")
	case BlockQuote:
		d.b.WriteString(`<w:p><w:pPr><w:ind w:left="720"/></w:pPr>`)
		d.runs(italicize(bl.Spans), 0, false)
		d.b.WriteString("</w:p>")
	case BlockRule:
		d.b.WriteString(`<w:p><w:pPr><w:pBdr><w:bottom w:val="single" w:sz="6" w:space="1" w:color="999999"/></w:pBdr></w:pPr></w:p>`)
	case BlockCode:
		for _, l := range bl.Lines {
			d.b.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="0"/><w:shd w:val="clear" w:color="auto" w:fill="F2F2F2"/></w:pPr>`)
			if l != "" {
				d.runs([]Span{{Text: l, Code: true}}, 19, false)
			}
			d.b.WriteString("</w:p>")
		}
		d.b.WriteString("<w:p/>")
	case BlockList:
		d.list(bl.Items)
	case BlockTable:
		d.table(bl)
	}
}

func (d *docxBody) list(items []ListItem) {
	// A numbered run at one depth keeps one numbering instance; it restarts when the list does.
	numAt := map[int]int{}
	counters := map[int]int{}
	for _, it := range items {
		for k := range numAt {
			if k > it.Depth {
				delete(numAt, k)
				delete(counters, k)
			}
		}
		left := 720 + 360*it.Depth
		if d.standalone {
			numID := 1 // bullets
			if it.Ordered {
				id, ok := numAt[it.Depth]
				if !ok {
					start := it.Number
					if start <= 0 {
						start = 1
					}
					d.nums = append(d.nums, start)
					id = len(d.nums) + 1 // ids 2.. are numbered lists
					numAt[it.Depth] = id
				}
				numID = id
			} else {
				delete(numAt, it.Depth)
			}
			fmt.Fprintf(&d.b, `<w:p><w:pPr><w:pStyle w:val="ListParagraph"/><w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr></w:pPr>`, min(it.Depth, 8), numID)
			d.runs(it.Spans, 0, false)
			d.b.WriteString("</w:p>")
			continue
		}
		var marker string
		if it.Ordered {
			n, ok := counters[it.Depth]
			if !ok {
				n = max(it.Number, 1) - 1
			}
			n++
			counters[it.Depth] = n
			marker = strconv.Itoa(n) + "."
		} else {
			delete(counters, it.Depth)
			marker = "•"
		}
		fmt.Fprintf(&d.b, `<w:p><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr>`, left)
		d.runs([]Span{{Text: marker + "\t"}}, 0, false)
		d.runs(it.Spans, 0, false)
		d.b.WriteString("</w:p>")
	}
}

func (d *docxBody) table(bl Block) {
	cols := 0
	for _, r := range bl.Rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return
	}
	w := 9000 / cols // twentieths of a point across the text width of an A4 page
	d.b.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="0" w:type="auto"/><w:tblBorders>`)
	for _, side := range []string{"top", "left", "bottom", "right", "insideH", "insideV"} {
		fmt.Fprintf(&d.b, `<w:%s w:val="single" w:sz="4" w:space="0" w:color="999999"/>`, side)
	}
	d.b.WriteString(`</w:tblBorders></w:tblPr><w:tblGrid>`)
	for c := 0; c < cols; c++ {
		fmt.Fprintf(&d.b, `<w:gridCol w:w="%d"/>`, w)
	}
	d.b.WriteString("</w:tblGrid>")
	for ri, r := range bl.Rows {
		header := bl.Header && ri == 0
		d.b.WriteString("<w:tr>")
		if header {
			d.b.WriteString(`<w:trPr><w:tblHeader/></w:trPr>`)
		}
		for c := 0; c < cols; c++ {
			fmt.Fprintf(&d.b, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>`, w)
			if header {
				d.b.WriteString(`<w:shd w:val="clear" w:color="auto" w:fill="E7E6E6"/>`)
			}
			d.b.WriteString("</w:tcPr><w:p>")
			if c < len(r) {
				d.runs(r[c], 0, header)
			}
			d.b.WriteString("</w:p></w:tc>")
		}
		d.b.WriteString("</w:tr>")
	}
	d.b.WriteString("</w:tbl><w:p/>")
}

// BuildDOCX writes Markdown as a new Word document. title, when not empty, is its title in the file's properties.
func BuildDOCX(markdown, title string) ([]byte, error) {
	d := &docxBody{standalone: true}
	for _, bl := range ParseMarkdown(markdown) {
		d.block(bl)
	}
	doc := xml.Header + `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><w:body>` +
		d.b.String() +
		`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="708" w:footer="708" w:gutter="0"/></w:sectPr></w:body></w:document>`
	now := time.Now().UTC().Format("2006-01-02T15:04:05Z")
	core := xml.Header + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<dc:title>` + xmlText(title) + `</dc:title><dc:creator>` + xmlText(brand.NAME) + `</dc:creator>` +
		`<dcterms:created xsi:type="dcterms:W3CDTF">` + now + `</dcterms:created><dcterms:modified xsi:type="dcterms:W3CDTF">` + now + `</dcterms:modified></cp:coreProperties>`
	app := xml.Header + `<Properties xmlns="http://schemas.openxmlformats.org/officeDocument/2006/extended-properties"><Application>` + xmlText(brand.NAME) + `</Application></Properties>`
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", docxContentTypes},
		{"_rels/.rels", docxRootRels},
		{"docProps/core.xml", core},
		{"docProps/app.xml", app},
		{docMain, doc},
		{"word/_rels/document.xml.rels", docxDocRels},
		{"word/styles.xml", docxStyles},
		{"word/numbering.xml", docxNumbering(d.nums)},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range parts {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: p.name, Method: zip.Deflate, Modified: time.Now()})
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, p.body); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

const docxContentTypes = xml.Header + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
	`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
	`<Default Extension="xml" ContentType="application/xml"/>` +
	`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
	`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
	`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>` +
	`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
	`<Override PartName="/docProps/app.xml" ContentType="application/vnd.openxmlformats-officedocument.extended-properties+xml"/>` +
	`</Types>`

const docxRootRels = xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
	`<Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/extended-properties" Target="docProps/app.xml"/>` +
	`</Relationships>`

const docxDocRels = xml.Header + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
	`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
	`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/>` +
	`</Relationships>`

var docxStyles = func() string {
	var b strings.Builder
	b.WriteString(xml.Header + `<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	b.WriteString(`<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="Calibri" w:cs="Calibri"/><w:sz w:val="22"/><w:szCs w:val="22"/><w:lang w:val="en-US"/></w:rPr></w:rPrDefault>`)
	b.WriteString(`<w:pPrDefault><w:pPr><w:spacing w:after="160" w:line="264" w:lineRule="auto"/></w:pPr></w:pPrDefault></w:docDefaults>`)
	b.WriteString(`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:qFormat/></w:style>`)
	for i, sz := range docxHeadingSize {
		fmt.Fprintf(&b, `<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/><w:basedOn w:val="Normal"/><w:next w:val="Normal"/><w:qFormat/>`+
			`<w:pPr><w:keepNext/><w:spacing w:before="%d" w:after="120"/><w:outlineLvl w:val="%d"/></w:pPr><w:rPr><w:b/><w:sz w:val="%d"/><w:szCs w:val="%d"/></w:rPr></w:style>`,
			i+1, i+1, 360-40*i, i, sz, sz)
	}
	b.WriteString(`<w:style w:type="paragraph" w:styleId="ListParagraph"><w:name w:val="List Paragraph"/><w:basedOn w:val="Normal"/><w:qFormat/><w:pPr><w:spacing w:after="60"/><w:contextualSpacing/></w:pPr></w:style>`)
	b.WriteString(`</w:styles>`)
	return b.String()
}()

// docxNumbering has abstract list 0 (bullets) as numId 1 and, for each numbered list, an instance of abstract list 1
// (decimal) restarting at its start, as numIds 2, 3 ….
func docxNumbering(starts []int) string {
	var b strings.Builder
	b.WriteString(xml.Header + `<w:numbering xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">`)
	bullets := []string{"•", "◦", "▪"}
	b.WriteString(`<w:abstractNum w:abstractNumId="0"><w:multiLevelType w:val="hybridMultilevel"/>`)
	for lv := 0; lv < 9; lv++ {
		fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="%s"/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`,
			lv, bullets[lv%3], 720+360*lv)
	}
	b.WriteString(`</w:abstractNum><w:abstractNum w:abstractNumId="1"><w:multiLevelType w:val="hybridMultilevel"/>`)
	formats := []string{"decimal", "lowerLetter", "lowerRoman"}
	for lv := 0; lv < 9; lv++ {
		fmt.Fprintf(&b, `<w:lvl w:ilvl="%d"><w:start w:val="1"/><w:numFmt w:val="%s"/><w:lvlText w:val="%%%d."/><w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="360"/></w:pPr></w:lvl>`,
			lv, formats[lv%3], lv+1, 720+360*lv)
	}
	b.WriteString(`</w:abstractNum><w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`)
	for i, st := range starts {
		fmt.Fprintf(&b, `<w:num w:numId="%d"><w:abstractNumId w:val="1"/>`, i+2)
		for lv := 0; lv < 9; lv++ {
			s := 1
			if lv == 0 {
				s = st
			}
			fmt.Fprintf(&b, `<w:lvlOverride w:ilvl="%d"><w:startOverride w:val="%d"/></w:lvlOverride>`, lv, s)
		}
		b.WriteString(`</w:num>`)
	}
	b.WriteString(`</w:numbering>`)
	return b.String()
}

// ---------------- editing ----------------

var (
	wtRe    = regexp.MustCompile(`<w:t(?:\s[^>]*)?/>|<w:t(?:\s[^>]*)?>([^<]*)</w:t>`)
	pOpenRe = regexp.MustCompile(`<w:p[\s>/]`)
)

// textNode is one <w:t> element: where it is in the XML and its text.
type textNode struct {
	start, end int // the whole element
	text       string
	para       int
}

func docxNodes(x string) []textNode {
	// paragraph boundaries: each node belongs to the last <w:p> opened before it
	opens := pOpenRe.FindAllStringIndex(x, -1)
	var nodes []textNode
	pi := -1
	for _, m := range wtRe.FindAllStringSubmatchIndex(x, -1) {
		for pi+1 < len(opens) && opens[pi+1][0] < m[0] {
			pi++
		}
		t := ""
		if m[2] >= 0 {
			t = html.UnescapeString(x[m[2]:m[3]])
		}
		nodes = append(nodes, textNode{start: m[0], end: m[1], text: t, para: pi})
	}
	return nodes
}

// ErrNotFound and ErrAmbiguous say why a replace changed nothing.
var (
	ErrNotFound  = errors.New("old_text not found")
	ErrAmbiguous = errors.New("old_text matches more than one place")
)

// ReplaceDOCX replaces the one place where old appears in the document's text with repl. old may run across
// differently formatted parts of a paragraph, but not across paragraphs. The replacement takes the formatting of the
// text where the match starts; a newline in repl becomes a line break.
func ReplaceDOCX(data []byte, old, repl string) ([]byte, int, error) {
	if old == "" {
		return nil, 0, errors.New("old_text is empty")
	}
	if strings.Contains(old, "\n") {
		return nil, 0, errors.New("old_text must be inside one paragraph (it has a line break)")
	}
	body, zr, err := docxMain(data)
	if err != nil {
		return nil, 0, err
	}
	x := string(body)
	nodes := docxNodes(x)
	// one string per paragraph, with each character's node and offset
	type pos struct{ node, off int }
	type para struct {
		text []rune
		at   []pos
	}
	paras := map[int]*para{}
	var order []int
	for ni, n := range nodes {
		p := paras[n.para]
		if p == nil {
			p = &para{}
			paras[n.para] = p
			order = append(order, n.para)
		}
		for off, r := range []rune(n.text) {
			p.text = append(p.text, r)
			p.at = append(p.at, pos{ni, off})
		}
	}
	oldR := []rune(old)
	count := 0
	var hitP *para
	hitAt := -1
	for _, k := range order {
		p := paras[k]
		s := string(p.text)
		c := strings.Count(s, old)
		if c > 0 && hitP == nil {
			hitP = p
			hitAt = len([]rune(s[:strings.Index(s, old)]))
		}
		count += c
	}
	switch {
	case count == 0:
		return nil, 0, ErrNotFound
	case count > 1:
		return nil, count, ErrAmbiguous
	}
	first, last := hitP.at[hitAt], hitP.at[hitAt+len(oldR)-1]
	newText := map[int]string{}
	for ni := first.node; ni <= last.node; ni++ {
		if nodes[ni].para != nodes[first.node].para {
			continue
		}
		rs := []rune(nodes[ni].text)
		switch {
		case ni == first.node && ni == last.node:
			newText[ni] = string(rs[:first.off]) + repl + string(rs[last.off+1:])
		case ni == first.node:
			newText[ni] = string(rs[:first.off]) + repl
		case ni == last.node:
			newText[ni] = string(rs[last.off+1:])
		default:
			newText[ni] = ""
		}
	}
	var b strings.Builder
	prev := 0
	for ni := first.node; ni <= last.node; ni++ {
		t, ok := newText[ni]
		if !ok {
			continue
		}
		n := nodes[ni]
		b.WriteString(x[prev:n.start])
		b.WriteString(wtElement(t))
		prev = n.end
	}
	b.WriteString(x[prev:])
	out, err := rezip(zr, map[string][]byte{docMain: []byte(b.String())})
	return out, 1, err
}

// wtElement is a <w:t> holding t, with each newline as a line break between two text elements of the same run.
func wtElement(t string) string {
	parts := strings.Split(strings.ReplaceAll(t, "\r\n", "\n"), "\n")
	for i, p := range parts {
		parts[i] = `<w:t xml:space="preserve">` + xmlText(p) + `</w:t>`
	}
	return strings.Join(parts, "<w:br/>")
}

// AppendDOCX adds Markdown at the end of the document's body, before its section settings, formatted directly so it
// doesn't depend on the document's own styles.
func AppendDOCX(data []byte, markdown string) ([]byte, error) {
	body, zr, err := docxMain(data)
	if err != nil {
		return nil, err
	}
	d := &docxBody{}
	for _, bl := range ParseMarkdown(markdown) {
		d.block(bl)
	}
	if d.b.Len() == 0 {
		return nil, errors.New("there is nothing to add: the Markdown has no content")
	}
	x := string(body)
	end := strings.LastIndex(x, "</w:body>")
	if end < 0 {
		return nil, errors.New("the document has no body to add to")
	}
	at := end
	// The body's last section settings (<w:sectPr> directly in the body) stay last.
	if s := strings.LastIndex(x[:end], "<w:sectPr"); s >= 0 && !strings.Contains(x[s:end], "</w:p>") {
		at = s
	}
	nx := x[:at] + d.b.String() + x[at:]
	return rezip(zr, map[string][]byte{docMain: []byte(nx)})
}

func docxMain(data []byte) ([]byte, *zip.Reader, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil, errNotZip("Word document")
	}
	body, err := zipFile(zr, docMain)
	if err != nil {
		return nil, nil, fmt.Errorf("not a Word document: it has no %s", docMain)
	}
	return body, zr, nil
}

// ---------------- zip helpers ----------------

const maxPart = 256 << 20 // the largest part of a document read into memory

func zipFile(zr *zip.Reader, name string) ([]byte, error) {
	for _, f := range zr.File {
		if f.Name == name {
			if f.UncompressedSize64 > maxPart {
				return nil, fmt.Errorf("%s is too large to read (%d MB)", name, f.UncompressedSize64>>20)
			}
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, maxPart+1))
		}
	}
	return nil, fmt.Errorf("%s: not in the file", name)
}

// zipNames is the names in the archive that start with prefix, sorted.
func zipNames(zr *zip.Reader, prefix string) []string {
	var out []string
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, prefix) {
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// rezip copies the archive with the named parts replaced, every other part copied as it was stored.
func rezip(zr *zip.Reader, replace map[string][]byte) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		if nb, ok := replace[f.Name]; ok {
			h := f.FileHeader
			h.Method = zip.Deflate
			h.Modified = time.Now()
			h.CompressedSize64, h.UncompressedSize64, h.CRC32 = 0, 0, 0
			h.Extra = nil
			w, err := zw.CreateHeader(&h)
			if err != nil {
				return nil, err
			}
			if _, err := w.Write(nb); err != nil {
				return nil, err
			}
			continue
		}
		if err := zw.Copy(f); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func errNotZip(what string) error {
	return fmt.Errorf("not a valid %s: the file isn't the zip package that format is stored in (it may be damaged, or an older binary format such as .doc or .xls)", what)
}
