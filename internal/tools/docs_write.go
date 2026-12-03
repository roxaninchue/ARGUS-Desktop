package tools

// Clerk (admin) documents, the writing side: create a Word document or an Excel
// workbook, and fill a PDF's form fields. Every one of them changes a file, so
// each asks first with the change as a unified diff on the card (Ask, Auto and
// Full access alike, like every other write tool) and Plan mode refuses them.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/docs"
	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
)

// docDiffCap is how many diff lines a document card shows.
const docDiffCap = 200

func init() {
	register("docx_write",
		"Create or replace a Word (.docx) document on this computer: each line of text becomes a paragraph, blank lines keep the spacing, and title is a heading at the top. Returns the path and how many paragraphs it wrote. Replacing an existing file shows the text change on the approval card first.",
		[]prop{
			p("path", "string", "Path for the .docx (relative to the current folder, or absolute, ~ allowed)"),
			p("title", "string", "Heading for the top of the document (optional)"),
			p("text", "string", "The document's text: one paragraph per line"),
		}, []string{"path", "text"}, docxWrite)

	register("xlsx_write",
		"Create or replace an Excel (.xlsx) workbook on this computer with one sheet: rows is the sheet's cells as lines, cells separated by tabs (or commas when there are no tabs), and a cell that is a number is stored as a number. Returns the path, sheet and how many rows it wrote.",
		[]prop{
			p("path", "string", "Path for the .xlsx (relative to the current folder, or absolute, ~ allowed)"),
			p("sheet", "string", "Sheet name, default Sheet1"),
			p("rows", "string", "The sheet as lines of tab-separated cells (the first line is usually the header row)"),
		}, []string{"path", "rows"}, xlsxWrite)

	register("pdf_fill",
		"Fill a PDF's text form fields on this computer and save the file, with the new values drawn by the viewer (/NeedAppearances). values is one field per line as name=value; it returns the fields it set and any names the form doesn't have. Use pdf_read first to see the form's text, and pdf_fill only on a copy when the original must stay blank.",
		[]prop{
			p("path", "string", "Path to the PDF form (relative to the current folder, or absolute, ~ allowed)"),
			p("values", "string", "Field values, one per line: \"Name=Luke\" or \"Date: 3 Dec 2026\""),
		}, []string{"path", "values"}, pdfFill)
}

// docConfirm shows a document's change as a card with its unified diff.
func docConfirm(e *Env, title, shown, diff string) bool {
	detail := shown
	if strings.TrimSpace(diff) != "" {
		detail += "\n\n" + capDiff(diff, docDiffCap)
	}
	return e.Confirm(title, detail)
}

// capDiff cuts a diff to n lines and says how many more there were.
func capDiff(diff string, n int) string {
	lines := strings.Split(strings.TrimSuffix(diff, "\n"), "\n")
	if len(lines) <= n {
		return diff
	}
	return strings.Join(lines[:n], "\n") + fmt.Sprintf("\n… %d more lines", len(lines)-n)
}

func docxWrite(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. docx_write takes {"path": "…", "text": "…"}.`
	}
	if ext := strings.ToLower(filepath.Ext(file)); ext != ".docx" {
		return fmt.Sprintf("Error: docx_write writes .docx files, and %s ends in %q.", shown, ext)
	}
	title, text := a.s("title"), a.s("text")
	if strings.TrimSpace(text) == "" {
		return "Error: text was empty, so there was nothing to write."
	}
	before, exists := "", false
	if _, err := os.Stat(file); err == nil {
		exists = true
		if t, err := docs.ReadDOCX(file); err == nil {
			before = t
		}
	}
	after := strings.TrimSpace(text)
	if strings.TrimSpace(title) != "" {
		after = strings.TrimSpace(title) + "\n" + after
	}
	diff := studio.Diff(shown, before, after)
	if exists && !docConfirm(e, "Replace this Word document?", shown, diff) {
		return "The user did NOT approve writing it."
	}
	if !exists && !docConfirm(e, "Write this Word document?", shown, diff) {
		return "The user did NOT approve writing it."
	}
	if err := docs.WriteDOCX(file, title, text); err != nil {
		return "Error: " + err.Error()
	}
	e.status("Wrote " + rel(e, file))
	paras := 0
	for _, _ = range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		paras++
	}
	if strings.TrimSpace(title) != "" {
		paras++
	}
	return fmt.Sprintf("Wrote %s: %d paragraph%s.", shown, paras, plural(paras, false))
}

// sheetRows reads rows as lines of tab-separated cells, or commas when the text
// has no tabs (a comma inside quotes is kept as part of the cell).
func sheetRows(s string) [][]string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	tabbed := strings.Contains(s, "\t")
	out := make([][]string, 0, len(lines))
	for _, line := range lines {
		if tabbed {
			out = append(out, strings.Split(line, "\t"))
			continue
		}
		out = append(out, splitCSVLine(line))
	}
	return out
}

// splitCSVLine splits one comma-separated line, keeping commas inside quotes.
func splitCSVLine(line string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for i := 0; i < len(line); i++ {
		switch ch := line[i]; {
		case ch == '"':
			if quoted && i+1 < len(line) && line[i+1] == '"' {
				cur.WriteByte('"')
				i++
			} else {
				quoted = !quoted
			}
		case ch == ',' && !quoted:
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(ch)
		}
	}
	return append(out, cur.String())
}

func xlsxWrite(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. xlsx_write takes {"path": "…", "rows": "…"}.`
	}
	if ext := strings.ToLower(filepath.Ext(file)); ext != ".xlsx" {
		return fmt.Sprintf("Error: xlsx_write writes .xlsx files, and %s ends in %q.", shown, ext)
	}
	rows := sheetRows(a.s("rows"))
	if len(rows) == 0 {
		return "Error: rows was empty, so there was nothing to write."
	}
	sheet := strings.TrimSpace(a.s("sheet"))
	before, exists := "", false
	if _, err := os.Stat(file); err == nil {
		exists = true
		if t, err := docs.ReadXLSX(file, sheet, 200); err == nil {
			before = t
		}
	}
	var after strings.Builder
	for _, r := range rows {
		after.WriteString(strings.Join(r, "\t") + "\n")
	}
	diff := studio.Diff(shown, before, after.String())
	if exists && !docConfirm(e, "Replace this Excel workbook?", shown, diff) {
		return "The user did NOT approve writing it."
	}
	if !exists && !docConfirm(e, "Write this Excel workbook?", shown, diff) {
		return "The user did NOT approve writing it."
	}
	if err := docs.WriteXLSX(file, sheet, rows); err != nil {
		return "Error: " + err.Error()
	}
	e.status("Wrote " + rel(e, file))
	name := sheet
	if name == "" {
		name = "Sheet1"
	}
	return fmt.Sprintf("Wrote %s: sheet %q, %d row%s.", shown, name, len(rows), plural(len(rows), false))
}

// fieldValues reads pdf_fill's values: one field per line, "name=value" or
// "name: value".
func fieldValues(s string) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if i := strings.IndexByte(line, '='); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
			continue
		}
		if i := strings.IndexByte(line, ':'); i > 0 {
			out[strings.TrimSpace(line[:i])] = strings.TrimSpace(line[i+1:])
		}
	}
	return out
}

func pdfFill(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. pdf_fill takes {"path": "…", "values": "Name=Luke"}.`
	}
	values := fieldValues(a.s("values"))
	if len(values) == 0 {
		return `Error: values had no "name=value" lines, so there was nothing to fill.`
	}
	before, err := docs.PDFFields(file)
	if err != nil {
		return "Error: " + err.Error() + "\nPDF: " + shown
	}
	names := make([]string, 0, len(before))
	for n := range before {
		names = append(names, n)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, n := range names {
		fmt.Fprintf(&b, "%s = %s\n", n, before[n])
	}
	beforeText := strings.TrimRight(b.String(), "\n")
	after := strings.Split(beforeText, "\n")
	filledNames := make([]string, 0, len(values))
	for n := range values {
		filledNames = append(filledNames, n)
	}
	sort.Strings(filledNames)
	for _, n := range filledNames {
		newline := n + " = " + values[n]
		replaced := false
		for i, old := range after {
			if strings.HasPrefix(old, n+" = ") {
				after[i], replaced = newline, true
				break
			}
		}
		if !replaced {
			after = append(after, newline)
		}
	}
	diff := studio.Diff(shown, beforeText, strings.Join(after, "\n"))
	if !docConfirm(e, "Fill this PDF's form?", shown, diff) {
		return "The user did NOT approve filling it."
	}
	filled, missing, err := docs.FillPDF(file, values)
	if err != nil {
		msg := "Error: " + err.Error() + "\nPDF: " + shown
		if len(missing) > 0 {
			msg += "\nFields the form doesn't have: " + strings.Join(missing, ", ") + ". Its fields are: " + strings.Join(names, ", ") + "."
		}
		return msg
	}
	e.status("Filled " + rel(e, file))
	var out strings.Builder
	fmt.Fprintf(&out, "Filled %s: %d field%s", shown, len(filled), plural(len(filled), false))
	if len(filled) > 0 {
		out.WriteString(" (" + strings.Join(filled, ", ") + ")")
	}
	out.WriteString(".")
	if len(missing) > 0 {
		out.WriteString("\nNot in the form: " + strings.Join(missing, ", ") + ". Its fields are: " + strings.Join(names, ", ") + ".")
	}
	out.WriteString("\nSaved the same file; open it in a viewer to see the values.")
	return out.String()
}
