package main

// Documents in the pure chat: three tools beside the file tools for the formats people keep on their computer.
//
//	doc_read   reads a PDF, Word (.docx), Excel (.xlsx, .xlsm) or PowerPoint (.pptx) file as text;
//	doc_write  creates or replaces a PDF, Word, Excel or Markdown file from Markdown (or, for a workbook, rows);
//	doc_edit   changes a Word, Excel or Markdown file in place: one exact passage, Markdown added at the end, or cells.
//
// Everything runs on this computer (internal/dockit); nothing else has to be installed. Reads run without asking, as
// file_read does. Writes follow file_write exactly: Plan mode writes nothing, a file nobody asked for is held, and in
// Ask and Auto the card shows the change as a diff of the document's text before anything is saved. A call to
// file_read, file_write or file_edit on one of these formats is answered by the matching document tool, so a model
// that reaches for the text tools never gets binary output or writes Markdown into a .pdf.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/dockit"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureDocsOn switches the document tools on. Off, a document is reached through run_shell as before.
var pureDocsOn = true

const (
	pureDocReadName  = "doc_read"
	pureDocWriteName = "doc_write"
	pureDocEditName  = "doc_edit"

	pureDocMaxBytes = 100 << 20 // the largest document read into memory
)

// pureDocNames are the document tools in the order they are sent.
var pureDocNames = []string{pureDocReadName, pureDocWriteName, pureDocEditName}

func isPureDoc(name string) bool {
	return name == pureDocReadName || name == pureDocWriteName || name == pureDocEditName
}

// isPureDocWrite is a document tool that changes a file.
func isPureDocWrite(name string) bool { return name == pureDocWriteName || name == pureDocEditName }

// pureDocTools are the three schemas. Cell values are strings in the schema (every provider accepts that); numbers,
// booleans and null are taken as they come.
func pureDocTools() []llm.Tool {
	rows := map[string]any{"type": "array", "description": "Rows of cells; a number in text is stored as a number, text starting with = is a formula",
		"items": map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}
	return []llm.Tool{
		pureTool(pureDocReadName, "Read a PDF, Word (.docx), Excel (.xlsx, .xlsm) or PowerPoint (.pptx) file as text. PDF pages and slides are numbered; workbook rows come with their cell addresses.",
			map[string]any{"path": str("File path, relative to the working folder or absolute (~ allowed)"),
				"pages":  str("PDF only: pages to read, e.g. 2 or 1-3,7 (default: all)"),
				"sheet":  str("Workbook only: sheet name (default: the active sheet)"),
				"offset": num("Workbook: first row; other documents: first line. From 1"),
				"limit":  num("Workbook: how many rows; other documents: how many lines"),
				"wait":   num("Seconds to wait until it is fully written")}, "path"),
		pureTool(pureDocWriteName, "Create or replace a PDF, Word (.docx), Excel (.xlsx) or Markdown (.md) file the user asked for (folders are created). The format follows the path's extension. Returns what was written.",
			map[string]any{"path": str("File path ending in .pdf, .docx, .xlsx or .md"),
				"content": str("The document as Markdown (# headings, lists, | tables |, ``` code, **bold**, *italic*); for a workbook, each table becomes a sheet"),
				"title":   str("Title in the file's properties (default: the first heading)"),
				"sheets": map[string]any{"type": "array", "description": "Workbook only: the sheets in order",
					"items": map[string]any{"type": "object", "properties": map[string]any{"name": str("Sheet name"), "rows": rows}, "required": []string{"name", "rows"}}}},
			"path"),
		pureTool(pureDocEditName, "Change a Word (.docx), Excel (.xlsx, .xlsm) or Markdown (.md) file the user asked to change, keeping everything else as it is: replace one exact passage, add Markdown at the end, or set cells and add rows in a workbook.",
			map[string]any{"path": str("File path"),
				"old_text":    str("Word or Markdown: exact text to replace, within one paragraph and found once"),
				"new_text":    str("Text to put in its place (empty deletes it)"),
				"append":      str("Word or Markdown: Markdown to add at the end"),
				"cells":       map[string]any{"type": "object", "description": `Workbook: cell address to value, e.g. {"B2": "1200", "Summary!A1": "=SUM(B2:B9)"}; "" empties a cell`, "additionalProperties": true},
				"append_rows": rows,
				"sheet":       str("Workbook: the sheet for cells without a sheet name and for append_rows (default: the active sheet; created if missing)")},
			"path"),
	}
}

// ---------------- names and arguments ----------------

// pureDocAliases are the names other agents use for the three tools (normalised: lower case, letters and digits).
var pureDocAliases = map[string]string{
	"readpdf": pureDocReadName, "pdfread": pureDocReadName, "pdftotext": pureDocReadName, "extractpdf": pureDocReadName,
	"extractpdftext": pureDocReadName, "readpdffile": pureDocReadName, "readdocx": pureDocReadName, "readword": pureDocReadName,
	"readworddocument": pureDocReadName, "readexcel": pureDocReadName, "readxlsx": pureDocReadName, "readspreadsheet": pureDocReadName,
	"readworkbook": pureDocReadName, "readpptx": pureDocReadName, "readpowerpoint": pureDocReadName, "readdocument": pureDocReadName,
	"readdoc": pureDocReadName, "docread": pureDocReadName, "documentread": pureDocReadName, "extracttext": pureDocReadName,
	"extractdocumenttext": pureDocReadName, "parsedocument": pureDocReadName, "parsepdf": pureDocReadName,
	"createpdf": pureDocWriteName, "writepdf": pureDocWriteName, "makepdf": pureDocWriteName, "generatepdf": pureDocWriteName,
	"savepdf": pureDocWriteName, "exportpdf": pureDocWriteName, "createdocx": pureDocWriteName, "writedocx": pureDocWriteName,
	"createword": pureDocWriteName, "createworddocument": pureDocWriteName, "writeword": pureDocWriteName,
	"createexcel": pureDocWriteName, "writeexcel": pureDocWriteName, "createxlsx": pureDocWriteName, "writexlsx": pureDocWriteName,
	"createspreadsheet": pureDocWriteName, "writespreadsheet": pureDocWriteName, "createworkbook": pureDocWriteName,
	"createdocument": pureDocWriteName, "writedocument": pureDocWriteName, "docwrite": pureDocWriteName, "documentwrite": pureDocWriteName,
	"generatedocument": pureDocWriteName, "createmarkdown": pureDocWriteName,
	"editdocx": pureDocEditName, "editword": pureDocEditName, "editworddocument": pureDocEditName, "editexcel": pureDocEditName,
	"editxlsx": pureDocEditName, "editspreadsheet": pureDocEditName, "editworkbook": pureDocEditName, "updatespreadsheet": pureDocEditName,
	"updateexcel": pureDocEditName, "setcells": pureDocEditName, "updatecells": pureDocEditName, "setcellvalues": pureDocEditName,
	"editdocument": pureDocEditName, "updatedocument": pureDocEditName, "docedit": pureDocEditName, "documentedit": pureDocEditName,
	"appendtodocument": pureDocEditName, "appendrows": pureDocEditName,
}

// pureDocResolve maps an alias to a document tool ("" = not one).
func pureDocResolve(n string) string { return pureDocAliases[n] }

var (
	docContentKeys = append([]string{"markdown", "md"}, contentKeys...)
	docPagesKeys   = []string{"pages", "page", "page_range", "pageRange", "page_numbers", "range"}
	docSheetKeys   = []string{"sheet", "sheet_name", "sheetName", "worksheet", "tab"}
	docAppendKeys  = []string{"append", "append_text", "append_markdown", "add", "add_text", "append_content"}
	docCellKeys    = []string{"cells", "values", "updates", "cell_values", "cellValues", "set"}
	docRowsKeys    = []string{"append_rows", "appendRows", "add_rows", "new_rows", "rows_to_add"}
)

// pureDocArgsFor rewrites the arguments a model sent into the shape the tool takes. Missing fields stay missing, so
// the run can say which one it was.
func pureDocArgsFor(tool, raw string) string {
	m := map[string]any{}
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &m) != nil {
		if p, ok := llm.ParseArgs(raw); ok {
			m = p
		}
	}
	out := map[string]any{}
	if p := firstStr(m, pathKeys); p != "" {
		out["path"] = p
	}
	switch tool {
	case pureDocReadName:
		if w := fileWaitOf(m); w > 0 {
			out["wait"] = int(w / time.Second)
		}
		if v, ok := firstAny(m, docPagesKeys); ok {
			out["pages"] = strings.Trim(fmt.Sprint(v), "[] ")
		}
		if s := firstStr(m, docSheetKeys); s != "" {
			out["sheet"] = s
		}
		if n, ok := firstInt(m, offsetKeys); ok && n > 0 {
			out["offset"] = n
		}
		if n, ok := firstInt(m, limitKeys); ok && n > 0 {
			out["limit"] = n
		}
	case pureDocWriteName:
		if c, ok := rawStr(m, docContentKeys); ok {
			out["content"] = c
		}
		if t, ok := m["title"].(string); ok && strings.TrimSpace(t) != "" {
			out["title"] = t
		}
		if v, ok := firstAny(m, []string{"sheets", "worksheets", "tabs"}); ok {
			out["sheets"] = v
		} else if v, ok := firstAny(m, []string{"rows", "data", "table", "values"}); ok {
			if _, isStr := v.(string); !isStr {
				out["sheets"] = []any{map[string]any{"name": firstStr(m, docSheetKeys), "rows": v}}
			}
		}
	case pureDocEditName:
		if o, ok := rawStr(m, oldKeys); ok {
			out["old_text"] = o
		}
		if n, ok := rawStr(m, newKeys); ok {
			out["new_text"] = n
		}
		if a, ok := rawStr(m, docAppendKeys); ok {
			out["append"] = a
		}
		if v, ok := firstAny(m, docCellKeys); ok {
			out["cells"] = v
		}
		if v, ok := firstAny(m, docRowsKeys); ok {
			out["append_rows"] = v
		} else if v, ok := m["rows"]; ok {
			out["append_rows"] = v
		}
		if s := firstStr(m, docSheetKeys); s != "" {
			out["sheet"] = s
		}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func firstAny(m map[string]any, keys []string) (any, bool) {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			return v, true
		}
	}
	return nil, false
}

// pureDocFor is the document tool a text-file call on a document path is answered by ("" = not a document):
// file_read on a .pdf reads it, file_write on a .docx writes a Word document, file_edit on a .xlsx is refused by
// doc_edit with what it takes instead.
func pureDocFor(name, args string) string {
	if !pureDocsOn {
		return ""
	}
	m := parseArgsMap(args)
	p, _ := m["path"].(string)
	k := dockit.KindOf(p)
	if !k.Binary() {
		return ""
	}
	switch name {
	case pureReadName:
		return pureDocReadName
	case pureWriteName:
		return pureDocWriteName
	case pureEditName:
		return pureDocEditName
	}
	return ""
}

// ---------------- was a document asked for ----------------

// docWords are words that ask for a document, on top of fileWords.
var docWords = regexp.MustCompile(`(?i)\b(pdfs?|word (doc|document|file)s?|docx|excel|spreadsheets?|workbooks?|xlsx|sheets?|documents?|docs?|reports?|markdown|cv|resume|résumé|letter|invoice|memo|minutes)\b`)

// docAsked is whether the user asked for a document to be written or changed.
func docAsked(s *session) bool {
	if s == nil {
		return true
	}
	return fileAsked(s.hist) || docWords.MatchString(lastUserText(userWordsOnly(s.hist)))
}

// ---------------- running a call ----------------

// pureDocRun answers one document call: what was read or written, or why nothing was. Every answer is a fact.
func (a *App) pureDocRun(ctx context.Context, s *session, c llm.ToolCall) string {
	m := parseArgsMap(c.Function.Arguments)
	p, _ := m["path"].(string)
	if strings.TrimSpace(p) == "" {
		return "Not run: the call had no path. " + c.Function.Name + " takes {\"path\": \"…\", …}."
	}
	switch c.Function.Name {
	case pureDocReadName:
		return a.pureDocRead(ctx, s, p, m)
	case pureDocWriteName, pureDocEditName:
		return a.pureDocChange(ctx, s, c.Function.Name, p, m)
	}
	return "Not run: there is no tool called " + c.Function.Name + "."
}

// pureDocRead reads one document.
func (a *App) pureDocRead(ctx context.Context, s *session, p string, m map[string]any) string {
	env := *a.tenv(s)
	full, ok := env.LocalPath(p)
	if !ok {
		return "Not read: no working folder."
	}
	shown := pureShown(&env, full)
	k := dockit.KindOf(full)
	if k == "" {
		if why := dockit.Unsupported(full); why != "" {
			return "Not read: " + shown + ": " + why + "."
		}
		return "Not read: " + shown + " isn't a PDF, Word, Excel, PowerPoint or Markdown file; " + pureReadName + " reads text files."
	}
	waited := ""
	if w := fileWaitOf(m); w > 0 {
		took, ready := waitDocReady(ctx, full, k, w)
		if ctx.Err() != nil {
			return "Not run: the turn was stopped."
		}
		switch {
		case !ready && snapFile(full).ok:
			waited = "Waited " + jobDur(took) + "; it was still being written, so this is what it holds so far. "
		case !ready:
			return "Not read: " + shown + " doesn't exist (waited " + jobDur(took) + ")."
		case took >= fileLook:
			waited = "Waited " + jobDur(took) + " for it. "
		}
	}
	st, err := os.Stat(full)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "Not read: " + shown + " doesn't exist."
	case err != nil:
		return "Not read: " + err.Error() + "."
	case st.IsDir():
		return "Not read: " + shown + " is a folder."
	case st.Size() > pureDocMaxBytes:
		return fmt.Sprintf("Not read: %s is %d MB; documents up to %d MB are read.", shown, st.Size()>>20, pureDocMaxBytes>>20)
	}
	if ctx.Err() != nil {
		return "Not run: the turn was stopped."
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "Not read: " + err.Error() + "."
	}
	opt := dockit.ReadOptions{}
	opt.Pages, _ = m["pages"].(string)
	if v, ok := m["pages"].(float64); ok {
		opt.Pages = strconv.Itoa(int(v))
	}
	opt.Sheet, _ = m["sheet"].(string)
	offset, _ := firstInt(m, []string{"offset"})
	limit, _ := firstInt(m, []string{"limit"})
	if k == dockit.XLSX {
		opt.Offset, opt.Limit = offset, limit
	}
	d, err := dockit.Read(full, data, opt)
	if errors.Is(err, dockit.ErrNoText) {
		return fmt.Sprintf("Read %s (PDF, %d page%s): %v, so there is no text to quote. Its pages are pictures.", shown, d.Pages, plural(d.Pages), err)
	}
	if err != nil {
		return "Not read: " + shown + ": " + err.Error() + "."
	}
	head := waited + shown + " (" + k.Label()
	switch {
	case k == dockit.PDF:
		head += fmt.Sprintf(", %d page%s", d.Pages, plural(d.Pages))
	case k == dockit.PPTX:
		head += fmt.Sprintf(", %d slide%s", d.Pages, plural(d.Pages))
	}
	head += "):\n"
	text := d.Text
	if k != dockit.XLSX && k != dockit.PDF {
		text = pureDocLines(text, offset, limit)
	}
	return head + pureDocCap(text, k)
}

// pureDocLines is lines offset to offset+limit-1 of text (both from 1; 0 = from the start, to the end), with a
// fact line when part of the text is left out.
func pureDocLines(text string, offset, limit int) string {
	if offset <= 1 && limit <= 0 {
		return text
	}
	lines := strings.Split(text, "\n")
	if offset < 1 {
		offset = 1
	}
	if offset > len(lines) {
		return fmt.Sprintf("[The document has %d lines; there are none from line %d on.]", len(lines), offset)
	}
	end := len(lines)
	if limit > 0 {
		end = min(len(lines), offset+limit-1)
	}
	out := strings.Join(lines[offset-1:end], "\n")
	if end < len(lines) {
		out += fmt.Sprintf("\n[Lines %d-%d of %d shown; offset %d reads on.]", offset, end, len(lines), end+1)
	} else if offset > 1 {
		out += fmt.Sprintf("\n[Lines %d-%d of %d shown.]", offset, end, len(lines))
	}
	return out
}

var pdfPageMark = regexp.MustCompile(`(?m)^--- Page ([0-9]+) ---$`)

// pureDocCap keeps the start of a long document and says, as a fact, how to read the rest: the next pages of a PDF,
// the next lines of anything else. A workbook's rows are already paged by dockit.
func pureDocCap(text string, k dockit.Kind) string {
	if len(text) <= pureFileCap {
		return text
	}
	cut := text[:pureFileCap]
	if i := strings.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i]
	}
	if k == dockit.PDF {
		marks := pdfPageMark.FindAllStringSubmatchIndex(cut, -1)
		if len(marks) > 1 { // end at the last whole page
			last := marks[len(marks)-1]
			next := cut[last[2]:last[3]]
			return strings.TrimRight(cut[:last[0]], "\n") + fmt.Sprintf("\n[Cut here: the text is %d characters. Pages from %s on aren't shown; pages \"%s-\" reads on.]", len(text), next, next)
		}
		if len(marks) == 1 {
			page := cut[marks[0][2]:marks[0][3]]
			n, _ := strconv.Atoi(page)
			return cut + fmt.Sprintf("\n[Cut here: page %s is longer than one read; pages \"%d-\" reads on from the page after it.]", page, n+1)
		}
	}
	shown := strings.Count(cut, "\n") + 1
	total := strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
	if k == dockit.XLSX {
		return cut + fmt.Sprintf("\n[Cut here: %d of %d lines shown; a smaller limit, or offset with the next row, reads the rest.]", shown, total)
	}
	return cut + fmt.Sprintf("\n[Cut here: lines 1-%d of %d shown; offset %d reads on.]", shown, total, shown+1)
}

// pureDocChange answers doc_write and doc_edit.
func (a *App) pureDocChange(ctx context.Context, s *session, name, p string, m map[string]any) string {
	env := *a.tenv(s)
	full, ok := env.LocalPath(p)
	if !ok {
		return "Not written: no working folder."
	}
	shown := pureShown(&env, full)
	k := dockit.KindOf(full)
	if k == "" || k == dockit.PPTX {
		why := dockit.Unsupported(full)
		if k == dockit.PPTX {
			why = "PowerPoint decks can be read but not written or edited; a PDF or a Word document can hold the same content"
		}
		if why == "" {
			why = "the path must end in .pdf, .docx, .xlsx or .md"
			if name == pureDocEditName {
				why = "the path must end in .docx, .xlsx, .xlsm or .md"
			}
		}
		return "Not written: " + shown + ": " + why + "."
	}
	if a.workMode() == "plan" {
		return "Not written: Plan mode."
	}
	st, statErr := os.Stat(full)
	if statErr == nil && st.IsDir() {
		return "Not written: " + shown + " is a folder."
	}
	exists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return "Not written: " + statErr.Error() + "."
	}
	if exists && st.Size() > pureDocMaxBytes {
		return fmt.Sprintf("Not written: %s is %d MB; documents up to %d MB are changed.", shown, st.Size()>>20, pureDocMaxBytes>>20)
	}
	var before []byte
	if exists {
		b, err := os.ReadFile(full)
		if err != nil {
			return "Not written: " + err.Error() + "."
		}
		before = b
	}
	if a.approval() != "autopilot" && !docAsked(s) { // Full access holds nothing as unasked (pure_writes.go)
		if d := turnDeclines(ctx); d != nil && d.declined == "" {
			d.declined, d.what, d.unasked = shown, "a file", true
		}
		return "Not written: the user didn't ask for a file, so nothing was saved and no card was shown. " +
			"Give the content in your answer; offer to save it if it would help."
	}
	var after []byte
	var summary, title string
	switch name {
	case pureDocWriteName:
		content, _ := m["content"].(string)
		sheets, err := pureDocSheets(m["sheets"])
		if err != nil {
			return "Not written: " + err.Error() + "."
		}
		if strings.TrimSpace(content) == "" && len(sheets) == 0 {
			if k == dockit.XLSX {
				return "Not written: the call had no sheets or content. " + pureDocWriteName + " takes {\"path\": \"….xlsx\", \"sheets\": [{\"name\": \"…\", \"rows\": [[\"…\"]]}]}."
			}
			return "Not written: the call had no content. " + pureDocWriteName + " takes {\"path\": \"…\", \"content\": \"Markdown\"}."
		}
		t, _ := m["title"].(string)
		built, err := dockit.Build(full, dockit.Content{Markdown: content, Title: t, Sheets: sheets})
		if err != nil {
			return "Not written: " + err.Error() + "."
		}
		after, summary = built.Data, built.Summary
		title = "Create this " + k.Label() + "?"
		if exists {
			title = "Replace this " + k.Label() + "?"
		}
	case pureDocEditName:
		if !exists {
			return "Not written: " + shown + " doesn't exist. " + pureDocWriteName + " creates a new document."
		}
		e, err := pureDocEditArgs(m)
		if err != nil {
			return "Not written: " + err.Error() + "."
		}
		out, sum, err := dockit.Apply(full, before, e)
		if errors.Is(err, dockit.ErrNotFound) {
			return "Not written: old_text not found in " + shown + ". " + pureDocReadName + " shows its text as it is now."
		}
		if err != nil {
			return "Not written: " + shown + ": " + err.Error() + "."
		}
		after, summary = out, sum
		title = "Edit this " + k.Label() + "?"
	}
	beforeText, afterText := pureDocText(full, before), pureDocText(full, after)
	if exists && (string(before) == string(after) || (k.Binary() && beforeText == afterText && name == pureDocWriteName)) {
		return "Not written: " + shown + " already has this content."
	}
	diff := pureDiff(filepath.ToSlash(shown), beforeText, afterText, exists)
	if a.approval() != "autopilot" {
		d := turnDeclines(ctx)
		if d != nil && d.declined != "" {
			return d.heldLine("Not written:")
		}
		if !a.pureWriteConfirm(ctx, title, shown, diff) {
			if ctx.Err() != nil {
				return "Not run: the turn was stopped."
			}
			if d != nil {
				d.declined, d.what = shown, "a file change"
			}
			return "Not written: the user declined this change."
		}
	}
	if ctx.Err() != nil {
		return "Not run: the turn was stopped."
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "Not written: " + err.Error() + "."
	}
	perm := os.FileMode(0o644)
	if exists {
		perm = st.Mode().Perm()
	}
	if err := writeFileAtomic(full, after, perm); err != nil {
		return "Not written: " + err.Error() + "."
	}
	s.noteWrite(full, string(before), exists) // Changes lists it and can put it back (pure_changes.go)
	if name == pureDocEditName {
		return "Edited " + filepath.ToSlash(shown) + ": " + summary + "."
	}
	res := "Wrote " + filepath.ToSlash(shown) // "out/report.pdf" on every OS
	if exists {
		res += " (replaced the old one)"
	} else {
		res += " (new file)"
	}
	if summary != "" {
		res += ": " + summary
	}
	return res + "."
}

// pureDocText is a document's text for the approval card's diff; a file that can't be read shows its size.
func pureDocText(full string, data []byte) string {
	if data == nil {
		return ""
	}
	k := dockit.KindOf(full)
	opt := dockit.ReadOptions{}
	if k == dockit.XLSX {
		// each sheet's name, then its rows: the counts and column letters doc_read adds would change with every row
		// added and turn the whole sheet into one change on the card
		opt.Limit = 1 << 20
		var b strings.Builder
		for _, sheet := range pureDocSheetNames(data) {
			opt.Sheet = sheet
			d, err := dockit.Read(full, data, opt)
			if err != nil {
				continue
			}
			fmt.Fprintf(&b, "Sheet %q:\n", sheet)
			for _, l := range strings.Split(d.Text, "\n") {
				if strings.HasPrefix(l, "Workbook sheets: ") || strings.HasPrefix(l, "Sheet ") || strings.HasPrefix(l, "row | ") {
					continue
				}
				b.WriteString(l + "\n")
			}
		}
		if b.Len() > 0 {
			return b.String()
		}
	}
	d, err := dockit.Read(full, data, opt)
	if err != nil && (d == nil || d.Text == "") {
		return fmt.Sprintf("(%s, %d bytes, unreadable as text: %v)\n", k.Label(), len(data), err)
	}
	return d.Text + "\n"
}

// pureDocSheetNames is the workbook's sheet names, from the first line doc_read gives ("Workbook sheets: "A", "B".").
func pureDocSheetNames(data []byte) []string {
	d, err := dockit.Read("x.xlsx", data, dockit.ReadOptions{Limit: 1})
	if err != nil {
		return nil
	}
	first, _, _ := strings.Cut(d.Text, "\n")
	first = strings.TrimSuffix(strings.TrimPrefix(first, "Workbook sheets: "), ".")
	var out []string
	for len(first) > 0 {
		q, err := strconv.QuotedPrefix(first)
		if err != nil {
			break
		}
		name, _ := strconv.Unquote(q)
		out = append(out, name)
		first = strings.TrimPrefix(strings.TrimPrefix(first[len(q):], ","), " ")
	}
	return out
}

// pureDocSheets reads the sheets argument: [{"name": …, "rows": [[…]]}], {"Name": [[…]]}, or either as a JSON string.
func pureDocSheets(v any) ([]dockit.Sheet, error) {
	if v == nil {
		return nil, nil
	}
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "" {
			return nil, nil
		}
		var x any
		if err := json.Unmarshal([]byte(s), &x); err != nil {
			return nil, errors.New("sheets is text, not a list of sheets")
		}
		v = x
	}
	var out []dockit.Sheet
	switch x := v.(type) {
	case []any:
		if len(x) > 0 {
			if _, isRow := x[0].([]any); isRow { // rows given straight away: one sheet
				rows, err := pureDocRows(x, "sheets")
				if err != nil {
					return nil, err
				}
				return []dockit.Sheet{{Rows: rows}}, nil
			}
		}
		for i, it := range x {
			o, ok := it.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("sheet %d is not an object with a name and rows", i+1)
			}
			name := firstStr(o, []string{"name", "title", "sheet", "sheet_name"})
			rv, _ := firstAny(o, []string{"rows", "data", "values", "cells"})
			rows, err := pureDocRows(rv, fmt.Sprintf("sheet %q", name))
			if err != nil {
				return nil, err
			}
			out = append(out, dockit.Sheet{Name: name, Rows: rows})
		}
	case map[string]any:
		names := make([]string, 0, len(x))
		for n := range x {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			rows, err := pureDocRows(x[n], fmt.Sprintf("sheet %q", n))
			if err != nil {
				return nil, err
			}
			out = append(out, dockit.Sheet{Name: n, Rows: rows})
		}
	default:
		return nil, errors.New("sheets is not a list of sheets")
	}
	return out, nil
}

// pureDocRows reads rows: an array of arrays of cell values. A row given as a lone value is a one-cell row.
func pureDocRows(v any, what string) ([][]any, error) {
	if v == nil {
		return nil, nil
	}
	if s, ok := v.(string); ok {
		var x any
		if json.Unmarshal([]byte(s), &x) != nil {
			return nil, fmt.Errorf("%s: rows is text, not a list of rows", what)
		}
		v = x
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("%s: rows is not a list of rows", what)
	}
	rows := make([][]any, 0, len(arr))
	for _, r := range arr {
		switch rr := r.(type) {
		case []any:
			row := make([]any, len(rr))
			for i, c := range rr {
				row[i] = pureDocCell(c)
			}
			rows = append(rows, row)
		default:
			rows = append(rows, []any{pureDocCell(rr)})
		}
	}
	return rows, nil
}

// pureDocCell keeps a JSON number, bool, string or null as it is; anything nested is written as its JSON.
func pureDocCell(c any) any {
	switch c.(type) {
	case nil, string, float64, bool:
		return c
	}
	b, _ := json.Marshal(c)
	return string(b)
}

// pureDocEditArgs reads doc_edit's arguments into an edit.
func pureDocEditArgs(m map[string]any) (dockit.Edit, error) {
	var e dockit.Edit
	if o, ok := m["old_text"].(string); ok {
		if o == "" {
			return e, errors.New("old_text is empty")
		}
		n, hasNew := m["new_text"].(string)
		if !hasNew {
			return e, errors.New("the call had old_text but no new_text (an empty new_text deletes the passage)")
		}
		e.Replace, e.OldText, e.NewText = true, o, n
	} else if _, ok := m["new_text"]; ok {
		return e, errors.New("the call had new_text but no old_text to replace")
	}
	e.Append, _ = m["append"].(string)
	e.Cells.Sheet, _ = m["sheet"].(string)
	switch cv := m["cells"].(type) {
	case nil:
	case map[string]any:
		e.Cells.Cells = map[string]any{}
		for k, v := range cv {
			e.Cells.Cells[k] = pureDocCell(v)
		}
	case []any: // [{"cell": "B2", "value": 10}]
		e.Cells.Cells = map[string]any{}
		for _, it := range cv {
			o, ok := it.(map[string]any)
			if !ok {
				return e, errors.New(`cells is not a map of address to value (like {"B2": "10"})`)
			}
			ref := firstStr(o, []string{"cell", "address", "ref", "range", "a1"})
			if ref == "" {
				return e, errors.New(`a cell in cells has no address (like {"B2": "10"})`)
			}
			v, _ := firstAny(o, []string{"value", "val", "v", "formula", "text"})
			e.Cells.Cells[ref] = pureDocCell(v)
		}
	case string:
		var x map[string]any
		if json.Unmarshal([]byte(cv), &x) != nil {
			return e, errors.New(`cells is text, not a map of address to value (like {"B2": "10"})`)
		}
		e.Cells.Cells = x
	default:
		return e, errors.New(`cells is not a map of address to value (like {"B2": "10"})`)
	}
	if rv, ok := m["append_rows"]; ok && rv != nil {
		rows, err := pureDocRows(rv, "append_rows")
		if err != nil {
			return e, err
		}
		e.Cells.AppendRows = rows
	}
	if !e.Replace && strings.TrimSpace(e.Append) == "" && len(e.Cells.Cells) == 0 && len(e.Cells.AppendRows) == 0 {
		return e, errors.New("the call changes nothing. " + pureDocEditName + " takes old_text and new_text, append, or (for a workbook) cells and append_rows")
	}
	return e, nil
}
