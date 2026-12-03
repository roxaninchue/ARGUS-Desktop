// Package docs reads the documents people keep on this computer without sending
// them anywhere: the text of a PDF page by page (pdf.go), of a Word (.docx)
// document and of an Excel (.xlsx) workbook. Only the standard library is used:
// a PDF's text sits in its page content streams (usually zlib-compressed), and a
// .docx/.xlsx is a zip of XML.
//
// Limits, stated honestly. PDF text comes from each page's content stream, so a
// scan (an image inside a PDF) has no text and needs internal/ocr on a converted
// copy; a PDF whose fonts carry no ToUnicode or Differences can come out
// garbled, and the Note says so instead of pretending. Word text is
// word/document.xml (body paragraphs, tables and line breaks, not headers,
// footnotes or comments). Excel cells use the stored values, with styled dates
// shown as dates.
package docs

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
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
				col := 0
				for _, a := range tok.Attr {
					switch a.Name.Local {
					case "t":
						kind = a.Value
					case "s":
						style, _ = strconv.Atoi(a.Value)
					case "r":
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
