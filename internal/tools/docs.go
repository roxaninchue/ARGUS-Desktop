package tools

// Clerk (admin) documents: read the PDFs, Word documents, Excel workbooks and
// scans people keep on this computer. Every one of them only reads, so they run
// without asking in Ask, Auto, Full access and Plan, and nothing leaves the
// computer (a PDF's text comes from its content streams, a .docx/.xlsx is a zip
// of XML, and a scan's text comes from the OS's own recognition in internal/ocr).
//
// The write side lives in docs_write.go (create a Word document, an Excel
// workbook, or fill a PDF's form fields). Each one changes a file, so each asks
// first with the change as a unified diff on the card, like every other write
// tool, and Plan mode refuses them.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/docs"
	"github.com/lacksonkapapahue/argus-desktop/internal/ocr"
)

func init() {
	register("pdf_read",
		"Read the text of a PDF on this computer page by page, with nothing sent anywhere. Use pages=\"2-5\" for a range, and it says when a page is a scan with no text. Read a contract, a report, a receipt, a form or slides exported as PDF with it.",
		[]prop{
			p("path", "string", "Path to the PDF (relative to the current folder, or absolute, ~ allowed)"),
			p("pages", "string", "Pages to read: \"all\" (default), \"3\" or \"2-5\""),
			p("max_chars", "integer", "Most characters returned, default 20000"),
		}, []string{"path"}, pdfRead)

	register("docx_read",
		"Read the text of a Word (.docx) document on this computer: paragraphs as lines, table rows with cells separated by tabs, and line breaks kept. Use it for a letter, a report, a CV or a plan someone wrote in Word.",
		[]prop{
			p("path", "string", "Path to the .docx (relative to the current folder, or absolute, ~ allowed)"),
			p("max_chars", "integer", "Most characters returned, default 16000"),
		}, []string{"path"}, docxRead)

	register("xlsx_read",
		"Read an Excel (.xlsx) workbook on this computer: list its sheets, or read a sheet's rows with cells separated by tabs, using the stored values and real dates. Use it for a spreadsheet of sales, stock, a budget or a list before answering with figures.",
		[]prop{
			p("path", "string", "Path to the .xlsx (relative to the current folder, or absolute, ~ allowed)"),
			p("sheet", "string", "Sheet name; empty reads the first sheet and lists the others"),
			p("rows", "integer", "Most rows returned, default 60"),
		}, []string{"path"}, xlsxRead)

	register("ocr",
		"Read the text in an image on this computer (a screenshot, a scan, a photo of a page) with the OS's own text recognition, and return the image's size and main colours with it. Nothing is uploaded. Use it when file_read says a file is binary or pdf_read finds no text on a page.",
		[]prop{
			p("path", "string", "Path to the image (png, jpg, gif, webp, bmp, tif; relative or absolute)"),
		}, []string{"path"}, ocrRead)
}

// docsPath resolves a document path the way the file tools do and says what it
// was when the call named no usable file.
func docsPath(e *Env, a args) (file, shown string, ok bool) {
	raw := strings.TrimSpace(a.s("path"))
	if raw == "" {
		return "", "", false
	}
	file = ArgPath(e, map[string]any(a), "path")
	shown = file
	if e != nil {
		shown = e.Shown(file)
	}
	return file, shown, true
}

func pdfRead(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. pdf_read takes {"path": "…"}.`
	}
	doc, err := docs.ReadPDF(file)
	if err != nil {
		return "Error: " + err.Error()
	}
	from, to := pageRange(a.s("pages"), doc.Pages)
	if from > doc.Pages {
		return fmt.Sprintf("Error: %s has %d page%s, so there is no page %d.", shown, doc.Pages, plural(doc.Pages, false), from)
	}
	if to > doc.Pages {
		to = doc.Pages
	}
	var b strings.Builder
	fmt.Fprintf(&b, "PDF: %s · %d page%s", shown, doc.Pages, plural(doc.Pages, false))
	if from > 1 || to < doc.Pages {
		fmt.Fprintf(&b, " · reading pages %d–%d", from, to)
	}
	b.WriteString("\n")
	for n := from; n <= to; n++ {
		text := ""
		if n-1 < len(doc.Text) {
			text = doc.Text[n-1]
		}
		fmt.Fprintf(&b, "\nPage %d\n", n)
		if strings.TrimSpace(text) == "" {
			b.WriteString("(no text on this page: it is a picture, like a scan; ocr reads it from a screenshot of it, or from a copy exported with text)\n")
			continue
		}
		b.WriteString(text + "\n")
	}
	if doc.Note != "" {
		b.WriteString("\nNote: " + doc.Note + ".\n")
	}
	next := ""
	if to < doc.Pages {
		next = fmt.Sprintf("Read pages %d-%d next (pages=\"%d-%d\").", to+1, min(doc.Pages, to+5), to+1, min(doc.Pages, to+5))
	} else {
		next = "Read a shorter range of pages next (pages)."
	}
	return cutDoc(b.String(), a.i("max_chars", 20000), next)
}

// pageRange reads pages "3", "2-5", "4-" or "all" and returns a 1-based range.
func pageRange(s string, pages int) (from, to int) {
	if pages < 1 {
		pages = 1
	}
	s = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "–", "-")))
	if s == "" || s == "all" {
		return 1, pages
	}
	part := strings.SplitN(s, "-", 2)
	from, _ = strconv.Atoi(strings.TrimSpace(part[0]))
	if from < 1 {
		from = 1
	}
	to = from
	if len(part) == 2 {
		if t := strings.TrimSpace(part[1]); t == "" {
			to = pages
		} else if n, err := strconv.Atoi(t); err == nil && n >= from {
			to = n
		}
	}
	if to > pages {
		to = pages
	}
	return from, to
}

func docxRead(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. docx_read takes {"path": "…"}.`
	}
	text, err := docs.ReadDOCX(file)
	if err != nil {
		return "Error: " + err.Error()
	}
	if strings.TrimSpace(text) == "" {
		return "Word document: " + shown + "\n\n(no text in the body: it may hold only images; converting it to PDF and using pdf_read, or ocr on a screenshot, reads it)"
	}
	out := "Word document: " + shown + "\n\n" + text
	return cutDoc(out, a.i("max_chars", 16000), "Read it in parts with file_read: a .docx is a zip, and word/document.xml holds the whole text.")
}

func xlsxRead(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. xlsx_read takes {"path": "…"}.`
	}
	sheet := strings.TrimSpace(a.s("sheet"))
	rows := a.i("rows", 60)
	if rows < 1 {
		rows = 60
	}
	text, err := docs.ReadXLSX(file, sheet, rows)
	if err != nil {
		return "Error: " + err.Error() + "\nWorkbook: " + shown
	}
	out := "Workbook: " + shown + "\n" + text
	if !strings.Contains(text, "\n") {
		return out
	}
	return cutDoc(out, 20000, "Read fewer rows next (rows), or another sheet (sheet).")
}

func ocrRead(e *Env, a args) string {
	file, shown, ok := docsPath(e, a)
	if !ok {
		return `Error: the call had no path. ocr takes {"path": "…"}.`
	}
	if ext := strings.ToLower(filepath.Ext(file)); ext == ".pdf" {
		return "Error: ocr reads images, not PDFs; pdf_read reads the text in " + shown + ", and ocr reads a screenshot of a page it finds no text on."
	}
	if st, err := os.Stat(file); err != nil {
		return "Error: " + err.Error()
	} else if st.IsDir() {
		return "Error: " + shown + " is a folder, not an image."
	}
	ctx := e.ctx()
	text, err := ocr.Text(ctx, file)
	if err != nil {
		if errors.Is(err, ocr.ErrNoEngine) {
			name, note := ocr.Engine()
			if name == "" && note != "" {
				return "Not run: this computer has no text recognition yet. " + note + ".\nImage: " + shown
			}
			return "Not run: this computer's text recognition isn't available (" + note + ").\nImage: " + shown
		}
		return "Error: " + err.Error() + "\nImage: " + shown
	}
	var b strings.Builder
	b.WriteString("Image: " + shown)
	if s := ocr.Summary(file); s != "" {
		b.WriteString(" · " + s)
	}
	if strings.TrimSpace(text) == "" {
		b.WriteString("\n\n(no text found in the image; for what the image shows, use see_screen or ask a vision model)")
		return b.String()
	}
	b.WriteString("\n\n" + text)
	return cutDoc(b.String(), 16000, "Read a smaller image, or ask about one part of it.")
}

// cutDoc caps a document readout at the last whole line before n and says how
// to read on (a fact about the file, not a rule).
func cutDoc(s string, n int, next string) string {
	if n < 1000 {
		n = 1000
	}
	if len(s) <= n {
		return s
	}
	head := s[:n]
	if i := strings.LastIndexByte(head, '\n'); i > n/2 {
		head = head[:i]
	}
	if next == "" {
		next = "Read a narrower part next."
	}
	return head + fmt.Sprintf("\n[… cut at %d characters. %s]", n, next)
}
