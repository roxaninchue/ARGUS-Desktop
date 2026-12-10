// Package dockit reads, writes and edits the documents people keep on their computer: PDF, Word (.docx), Excel
// (.xlsx, .xlsm), PowerPoint (.pptx, read only) and Markdown. Everything runs on this computer with no other program
// installed. Writers take Markdown (or rows, for a workbook); readers return plain text a model can work from.
package dockit

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Kind is a document format.
type Kind string

const (
	PDF  Kind = "pdf"
	DOCX Kind = "docx"
	XLSX Kind = "xlsx"
	PPTX Kind = "pptx"
	MD   Kind = "md"
)

// KindOf is the format a path's extension names, or "" when it isn't one of these.
func KindOf(path string) Kind {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".pdf":
		return PDF
	case ".docx":
		return DOCX
	case ".xlsx", ".xlsm":
		return XLSX
	case ".pptx":
		return PPTX
	case ".md", ".markdown":
		return MD
	}
	return ""
}

// Binary is whether the format is stored as a binary file (everything but Markdown).
func (k Kind) Binary() bool { return k != MD && k != "" }

// Label is the format as people name it.
func (k Kind) Label() string {
	switch k {
	case PDF:
		return "PDF"
	case DOCX:
		return "Word document"
	case XLSX:
		return "Excel workbook"
	case PPTX:
		return "PowerPoint deck"
	case MD:
		return "Markdown file"
	}
	return "file"
}

// Unsupported says what to do with a format that looks like a document but isn't handled here, or "".
func Unsupported(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".doc":
		return "the old Word format (.doc) isn't supported; save it as .docx"
	case ".xls":
		return "the old Excel format (.xls) isn't supported; save it as .xlsx"
	case ".ppt":
		return "the old PowerPoint format (.ppt) isn't supported; save it as .pptx"
	case ".odt", ".ods", ".odp":
		return "OpenDocument files aren't supported; save it as .docx, .xlsx or .pptx"
	case ".rtf", ".pages", ".numbers", ".key":
		return "this format isn't supported; export it as PDF, .docx or .xlsx"
	}
	return ""
}

// ReadOptions chooses part of a document.
type ReadOptions struct {
	Pages  string // PDF: pages like "1-3,7" (all when empty)
	Sheet  string // workbook: the sheet ("" = the active one)
	Offset int    // workbook: first row, from 1
	Limit  int    // workbook: rows
}

// Doc is what Read found.
type Doc struct {
	Kind  Kind
	Text  string
	Pages int // a PDF's pages or a deck's slides; 0 for other formats
}

// Read returns the text of a document. A PDF's pages, a deck's slides and a workbook's rows are labelled so a part
// can be found again.
func Read(path string, data []byte, opt ReadOptions) (*Doc, error) {
	k := KindOf(path)
	if k == "" {
		if why := Unsupported(path); why != "" {
			return nil, errors.New(why)
		}
		return nil, fmt.Errorf("%s is not a document this reads (PDF, .docx, .xlsx, .xlsm, .pptx or .md)", filepath.Base(path))
	}
	if err := checkMagic(k, data); err != nil {
		return nil, err
	}
	switch k {
	case PDF:
		n, err := PDFPageCount(data)
		if err != nil {
			return nil, err
		}
		pages, err := ParsePages(opt.Pages, n)
		if err != nil {
			return nil, err
		}
		t, n, err := readPDF(data, pages)
		if err != nil && !errors.Is(err, ErrNoText) {
			return nil, err
		}
		if errors.Is(err, ErrNoText) {
			return &Doc{Kind: k, Text: t, Pages: n}, err
		}
		return &Doc{Kind: k, Text: t, Pages: n}, nil
	case DOCX:
		t, err := readDOCX(data)
		if err != nil {
			return nil, err
		}
		return &Doc{Kind: k, Text: t}, nil
	case XLSX:
		t, err := readXLSX(data, opt.Sheet, opt.Offset, opt.Limit)
		if err != nil {
			return nil, err
		}
		return &Doc{Kind: k, Text: t}, nil
	case PPTX:
		t, n, err := readPPTX(data)
		if err != nil {
			return nil, err
		}
		return &Doc{Kind: k, Text: t, Pages: n}, nil
	case MD:
		if !utf8.Valid(data) {
			return nil, errors.New("the file isn't UTF-8 text")
		}
		return &Doc{Kind: k, Text: strings.TrimPrefix(string(data), "\uFEFF")}, nil
	}
	return nil, fmt.Errorf("unsupported format %q", k)
}

// checkMagic makes sure the bytes are the format the name says, so a renamed file gets a clear answer.
func checkMagic(k Kind, data []byte) error {
	if len(data) == 0 {
		return fmt.Errorf("the file is empty, so it isn't a %s yet", k.Label())
	}
	switch k {
	case PDF:
		head := data[:min(len(data), 1024)]
		if !bytes.Contains(head, []byte("%PDF-")) {
			return errors.New("not a PDF: the file doesn't start with a PDF header")
		}
		if i := bytes.Index(head, []byte("%PDF-")); i > 0 {
			return errors.New("the PDF has extra bytes before its header, so its contents can't be located")
		}
	case DOCX, XLSX, PPTX:
		if !bytes.HasPrefix(data, []byte("PK")) {
			if bytes.HasPrefix(data, []byte{0xD0, 0xCF, 0x11, 0xE0}) {
				return fmt.Errorf("this is an older binary Office file or a password-protected one, not a %s; save it in the newer format", k.Label())
			}
			return errNotZip(k.Label())
		}
	}
	return nil
}

// Content is what to write: Markdown for a PDF, a Word document or a Markdown file; sheets for a workbook.
type Content struct {
	Markdown string
	Title    string
	Sheets   []Sheet
}

// Built is a document Build made and what is in it.
type Built struct {
	Data    []byte
	Summary string // "3 pages, 2 tables" and the like
}

// Build makes a new document of the kind path names.
func Build(path string, c Content) (*Built, error) {
	k := KindOf(path)
	switch k {
	case PDF, DOCX, MD:
		if strings.TrimSpace(c.Markdown) == "" {
			if len(c.Sheets) > 0 {
				c.Markdown = sheetsMarkdown(c.Sheets)
			} else {
				return nil, fmt.Errorf("there is no content to write: a %s takes content (Markdown)", k.Label())
			}
		}
	case XLSX:
		if len(c.Sheets) == 0 {
			if t := tablesOf(c.Markdown); len(t) > 0 {
				c.Sheets = t
			} else {
				return nil, errors.New("there is nothing to write: a workbook takes sheets (each a name and rows), or Markdown with a table")
			}
		}
	case PPTX:
		return nil, errors.New("PowerPoint decks can be read but not written; write a PDF or a Word document instead")
	default:
		if why := Unsupported(path); why != "" {
			return nil, errors.New(why)
		}
		return nil, fmt.Errorf("%s is not a format this writes (.pdf, .docx, .xlsx or .md)", filepath.Base(path))
	}
	blocks := ParseMarkdown(c.Markdown)
	title := strings.TrimSpace(c.Title)
	if title == "" {
		for _, b := range blocks {
			if b.Kind == BlockHeading {
				title = PlainText(b.Spans)
				break
			}
		}
	}
	switch k {
	case PDF:
		data, pages, replaced := BuildPDF(c.Markdown, title)
		s := fmt.Sprintf("%d page%s", pages, plural(pages)) + blockSummary(blocks)
		if replaced > 0 {
			s += fmt.Sprintf("; %d character%s outside the PDF fonts' Latin set shown as \"?\"", replaced, plural(replaced))
		}
		return &Built{Data: data, Summary: s}, nil
	case DOCX:
		data, err := BuildDOCX(c.Markdown, title)
		if err != nil {
			return nil, err
		}
		return &Built{Data: data, Summary: strings.TrimPrefix(blockSummary(blocks), ", ")}, nil
	case MD:
		md := c.Markdown
		if !strings.HasSuffix(md, "\n") {
			md += "\n"
		}
		return &Built{Data: []byte(md), Summary: strings.TrimPrefix(blockSummary(blocks), ", ")}, nil
	case XLSX:
		data, err := BuildXLSX(c.Sheets)
		if err != nil {
			return nil, err
		}
		var parts []string
		for i, s := range c.Sheets {
			name := s.Name
			if strings.TrimSpace(name) == "" {
				name = fmt.Sprintf("Sheet%d", i+1)
			}
			parts = append(parts, fmt.Sprintf("%q (%d row%s)", name, len(s.Rows), plural(len(s.Rows))))
		}
		return &Built{Data: data, Summary: fmt.Sprintf("%d sheet%s: %s", len(c.Sheets), plural(len(c.Sheets)), strings.Join(parts, ", "))}, nil
	}
	return nil, fmt.Errorf("unsupported format %q", k)
}

func blockSummary(bs []Block) string {
	count := map[BlockKind]int{}
	for _, b := range bs {
		count[b.Kind]++
	}
	var parts []string
	for _, x := range []struct {
		k    BlockKind
		name string
	}{{BlockHeading, "heading"}, {BlockPara, "paragraph"}, {BlockList, "list"}, {BlockTable, "table"}, {BlockCode, "code block"}} {
		if n := count[x.k]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s%s", n, x.name, plural(n)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return ", " + strings.Join(parts, ", ")
}

// tablesOf turns the Markdown tables in md into sheets, one per table, for a workbook asked for in Markdown.
func tablesOf(md string) []Sheet {
	var out []Sheet
	heading := ""
	for _, b := range ParseMarkdown(md) {
		if b.Kind == BlockHeading {
			heading = PlainText(b.Spans)
		}
		if b.Kind != BlockTable {
			continue
		}
		var rows [][]any
		for _, r := range b.Rows {
			row := make([]any, len(r))
			for i, c := range r {
				row[i] = PlainText(c)
			}
			rows = append(rows, row)
		}
		name := sheetName(heading, len(out)+1)
		for _, s := range out {
			if strings.EqualFold(s.Name, name) {
				name = sheetName("", len(out)+1)
			}
		}
		out = append(out, Sheet{Name: name, Rows: rows})
	}
	return out
}

var badSheetChars = regexp.MustCompile(`[\[\]:*?/\\]`)

func sheetName(s string, n int) string {
	s = strings.TrimSpace(badSheetChars.ReplaceAllString(s, " "))
	s = strings.Trim(s, "'")
	if r := []rune(s); len(r) > 31 {
		s = strings.TrimSpace(string(r[:31]))
	}
	if s == "" || strings.EqualFold(s, "history") {
		s = "Sheet" + strconv.Itoa(n)
	}
	return s
}

// sheetsMarkdown writes sheets as Markdown tables, for a PDF or Word document asked for with rows.
func sheetsMarkdown(sheets []Sheet) string {
	var b strings.Builder
	for _, s := range sheets {
		if len(sheets) > 1 && s.Name != "" {
			b.WriteString("## " + s.Name + "\n\n")
		}
		cols := 0
		for _, r := range s.Rows {
			cols = max(cols, len(r))
		}
		if cols == 0 {
			continue
		}
		for i, r := range s.Rows {
			cells := make([]string, cols)
			for c := range cells {
				if c < len(r) && r[c] != nil {
					cells[c] = strings.ReplaceAll(fmt.Sprint(r[c]), "|", `\|`)
				}
			}
			b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
			if i == 0 {
				b.WriteString("|" + strings.Repeat(" --- |", cols) + "\n")
			}
		}
		b.WriteString("\n")
	}
	return b.String()
}

// Edit is one change to an existing document.
type Edit struct {
	OldText, NewText string // replace the one place old_text appears (Word, Markdown)
	Replace          bool   // OldText/NewText are set
	Append           string // Markdown to add at the end (Word, Markdown)
	Cells            CellEdit
}

// Apply edits a document and returns its new bytes and what changed.
func Apply(path string, data []byte, e Edit) ([]byte, string, error) {
	k := KindOf(path)
	if k == "" {
		if why := Unsupported(path); why != "" {
			return nil, "", errors.New(why)
		}
		return nil, "", fmt.Errorf("%s is not a document this edits (.docx, .xlsx, .xlsm or .md)", filepath.Base(path))
	}
	if err := checkMagic(k, data); err != nil {
		return nil, "", err
	}
	hasCells := len(e.Cells.Cells) > 0 || len(e.Cells.AppendRows) > 0
	switch k {
	case PDF:
		return nil, "", errors.New("a PDF can't be edited in place: read it, then write the changed document as a new PDF")
	case PPTX:
		return nil, "", errors.New("PowerPoint decks can be read but not edited")
	case XLSX:
		if e.Replace || strings.TrimSpace(e.Append) != "" {
			return nil, "", errors.New("a workbook is edited by cell: give cells (like {\"B2\": 10}) or append_rows")
		}
		return EditXLSX(data, e.Cells)
	case DOCX, MD:
		if hasCells {
			return nil, "", fmt.Errorf("a %s has no cells: give old_text and new_text, or append", k.Label())
		}
		if !e.Replace && strings.TrimSpace(e.Append) == "" {
			return nil, "", errors.New("the edit changes nothing: give old_text and new_text, or append")
		}
		out := data
		var did []string
		if e.Replace {
			if e.OldText == e.NewText {
				return nil, "", errors.New("old_text and new_text are the same")
			}
			if k == DOCX {
				b, n, err := ReplaceDOCX(out, e.OldText, e.NewText)
				if err != nil {
					if errors.Is(err, ErrAmbiguous) {
						return nil, "", fmt.Errorf("old_text matches %d places; include more of the surrounding text so it matches one", n)
					}
					return nil, "", err
				}
				out = b
			} else {
				s := string(out)
				switch n := strings.Count(s, e.OldText); {
				case e.OldText == "":
					return nil, "", errors.New("old_text is empty")
				case n == 0:
					return nil, "", ErrNotFound
				case n > 1:
					return nil, "", fmt.Errorf("old_text matches %d places; include more of the surrounding text so it matches one", n)
				}
				out = []byte(strings.Replace(s, e.OldText, e.NewText, 1))
			}
			did = append(did, "replaced 1 passage")
		}
		if strings.TrimSpace(e.Append) != "" {
			if k == DOCX {
				b, err := AppendDOCX(out, e.Append)
				if err != nil {
					return nil, "", err
				}
				out = b
			} else {
				s := string(out)
				if s != "" && !strings.HasSuffix(s, "\n") {
					s += "\n"
				}
				if s != "" && !strings.HasSuffix(s, "\n\n") {
					s += "\n"
				}
				add := e.Append
				if !strings.HasSuffix(add, "\n") {
					add += "\n"
				}
				out = []byte(s + add)
			}
			did = append(did, "added "+strings.TrimPrefix(blockSummary(ParseMarkdown(e.Append)), ", ")+" at the end")
		}
		return out, strings.Join(did, "; "), nil
	}
	return nil, "", fmt.Errorf("unsupported format %q", k)
}

// ParsePages reads "3", "1-4", "2,5-7" or "8-" against a document of n pages, in order and without repeats.
func ParsePages(spec string, n int) ([]int, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.EqualFold(spec, "all") {
		return nil, nil
	}
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi := 0, 0
		var err error
		if i := strings.IndexAny(part, "-–"); i >= 0 {
			a, b := strings.TrimSpace(part[:i]), strings.TrimSpace(part[i+len(string([]rune(part[i:])[0])):])
			if a == "" {
				lo = 1
			} else if lo, err = strconv.Atoi(a); err != nil {
				return nil, fmt.Errorf("pages %q: %q is not a page number", spec, a)
			}
			if b == "" {
				hi = n
			} else if hi, err = strconv.Atoi(b); err != nil {
				return nil, fmt.Errorf("pages %q: %q is not a page number", spec, b)
			}
		} else {
			if lo, err = strconv.Atoi(part); err != nil {
				return nil, fmt.Errorf("pages %q: %q is not a page number", spec, part)
			}
			hi = lo
		}
		if lo < 1 || hi < lo {
			return nil, fmt.Errorf("pages %q: %q is not a page range", spec, part)
		}
		if lo > n {
			return nil, fmt.Errorf("pages %q: the document has %d page%s", spec, n, plural(n))
		}
		for p := lo; p <= min(hi, n); p++ {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Ints(out)
	return out, nil
}
