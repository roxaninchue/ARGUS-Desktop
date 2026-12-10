package dockit

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/ledongthuc/pdf"

	"github.com/lacksonkapapahue/argus-desktop/internal/csvkit"
)

// PDF text is read from each page's glyphs and their positions: glyphs on one baseline make a line, a gap wider than
// a fifth of the font size between two of them is a space, and a gap of more than about two lines starts a new
// paragraph. A page whose content can't be laid out that way falls back to the text in drawing order.

// ErrNoText is a PDF with pages but no text on them: a scan or pictures of text.
var ErrNoText = errors.New("the PDF has no text layer (it is likely scanned or made of images)")

// pdfOpen opens a PDF for reading. A file encrypted only against editing (an empty user password) opens too.
func pdfOpen(data []byte) (r *pdf.Reader, err error) {
	data = pdfHeaderFix(data)
	defer func() {
		if x := recover(); x != nil {
			r, err = nil, fmt.Errorf("the PDF couldn't be read: %v", x)
		}
	}()
	r, err = pdf.NewReader(bytes.NewReader(data), int64(len(data))) // tries the empty user password itself
	if err != nil {
		msg := err.Error()
		if strings.Contains(strings.ToLower(msg), "encrypt") || strings.Contains(strings.ToLower(msg), "password") {
			return nil, errors.New("the PDF is password-protected, so its text can't be read")
		}
		return nil, fmt.Errorf("the PDF couldn't be read: %s", msg)
	}
	return r, nil
}

// pdfHeaderFix rewrites a header the reader doesn't accept ("%PDF-2.0", or a version not followed by a newline) to
// "%PDF-1.7" plus a newline, in place, so no byte offset in the file moves.
func pdfHeaderFix(data []byte) []byte {
	if len(data) < 9 || !bytes.HasPrefix(data, []byte("%PDF-")) {
		return data
	}
	ok := data[5] == '1' && data[6] == '.' && data[7] >= '0' && data[7] <= '7' && (data[8] == '\n' || data[8] == '\r')
	if ok {
		return data
	}
	out := append([]byte(nil), data...)
	copy(out, "%PDF-1.7")
	if out[8] != '\n' && out[8] != '\r' {
		out[8] = '\n'
	}
	return out
}

// PDFPageCount is how many pages a PDF has.
func PDFPageCount(data []byte) (n int, err error) {
	defer func() {
		if x := recover(); x != nil {
			n, err = 0, fmt.Errorf("the PDF couldn't be read: %v", x)
		}
	}()
	r, err := pdfOpen(data)
	if err != nil {
		return 0, err
	}
	return r.NumPage(), nil
}

// readPDF returns the text of the chosen pages (1-based, in order), each under a "--- Page N ---" line, and the
// number of pages in the file.
func readPDF(data []byte, pages []int) (text string, total int, err error) {
	defer func() {
		if x := recover(); x != nil {
			text, total, err = "", 0, fmt.Errorf("the PDF couldn't be read: %v", x)
		}
	}()
	r, err := pdfOpen(data)
	if err != nil {
		return "", 0, err
	}
	n := r.NumPage()
	if n == 0 {
		return "", 0, errors.New("the PDF has no pages")
	}
	if len(pages) == 0 {
		for i := 1; i <= n; i++ {
			pages = append(pages, i)
		}
	}
	var b strings.Builder
	any := false
	for _, pn := range pages {
		if pn < 1 || pn > n {
			continue
		}
		t := pdfPageText(r, pn)
		fmt.Fprintf(&b, "--- Page %d ---\n", pn)
		if strings.TrimSpace(t) == "" {
			b.WriteString("(no text on this page)\n\n")
			continue
		}
		any = true
		b.WriteString(t)
		b.WriteString("\n\n")
	}
	if !any {
		return strings.TrimSpace(b.String()), n, ErrNoText
	}
	return strings.TrimSpace(b.String()), n, nil
}

func pdfPageText(r *pdf.Reader, pn int) (out string) {
	defer func() {
		if recover() != nil {
			out = pdfPlain(r, pn)
		}
	}()
	p := r.Page(pn)
	if p.V.IsNull() {
		return ""
	}
	t := layoutGlyphs(p.Content().Text)
	if strings.TrimSpace(t) == "" {
		return pdfPlain(r, pn)
	}
	return t
}

// pdfPlain is the page's text in the order it is drawn, for pages layoutGlyphs can't read.
func pdfPlain(r *pdf.Reader, pn int) (out string) {
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	t, err := r.Page(pn).GetPlainText(nil)
	if err != nil {
		return ""
	}
	return collapseBlank(t)
}

// layoutGlyphs turns positioned glyphs into lines of text.
func layoutGlyphs(gs []pdf.Text) string {
	var cs []pdf.Text
	for _, g := range gs {
		if g.S == "" || math.IsNaN(g.X) || math.IsNaN(g.Y) || math.IsInf(g.X, 0) || math.IsInf(g.Y, 0) {
			continue
		}
		if g.FontSize <= 0 || math.IsNaN(g.FontSize) {
			g.FontSize = 10
		}
		cs = append(cs, g)
	}
	if len(cs) == 0 {
		return ""
	}
	sort.SliceStable(cs, func(i, j int) bool {
		if math.Abs(cs[i].Y-cs[j].Y) > 0.01 {
			return cs[i].Y > cs[j].Y
		}
		return cs[i].X < cs[j].X
	})
	type line struct {
		y, size float64
		g       []pdf.Text
	}
	var lines []*line
	for _, c := range cs {
		if n := len(lines); n > 0 {
			l := lines[n-1]
			if math.Abs(l.y-c.Y) <= 0.45*math.Max(l.size, c.FontSize) {
				l.g = append(l.g, c)
				continue
			}
		}
		lines = append(lines, &line{y: c.Y, size: c.FontSize, g: []pdf.Text{c}})
	}
	var b strings.Builder
	for li, l := range lines {
		sort.SliceStable(l.g, func(i, j int) bool { return l.g[i].X < l.g[j].X })
		if li > 0 {
			prev := lines[li-1]
			if prev.y-l.y > 2.0*math.Max(prev.size, l.size) {
				b.WriteString("\n")
			}
		}
		var lb strings.Builder
		var last *chunk
		for _, c := range chunks(l.g) {
			if last != nil {
				// the same text drawn twice in nearly the same place (fake bold, shadows) is drawn once
				if c.s == last.s && math.Abs(c.x-last.x) < 0.15*c.size {
					continue
				}
				gap := c.x - (last.x + last.w)
				if gap > 0.2*math.Max(c.size, last.size) && !strings.HasSuffix(last.s, " ") && !strings.HasPrefix(c.s, " ") {
					lb.WriteByte(' ')
				}
			}
			lb.WriteString(c.s)
			cc := c
			last = &cc
		}
		b.WriteString(strings.TrimRight(collapseSpaces(lb.String()), " "))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// chunk is a piece of a line drawn as one: glyphs a font gives no widths for share their string's position, so a
// run of them is one chunk whose width is estimated from Helvetica's metrics.
type chunk struct {
	x, w, size float64
	s          string
}

// chunks merges a line's glyphs (sorted by x, in drawing order where x ties) into chunks.
func chunks(gs []pdf.Text) []chunk {
	var out []chunk
	for _, g := range gs {
		if n := len(out); n > 0 && g.W <= 0 && math.Abs(g.X-out[n-1].x) < 0.01 {
			out[n-1].s += g.S
			out[n-1].w = csvkit.TextWidth(out[n-1].s, out[n-1].size, false)
			continue
		}
		w := g.W
		if w <= 0 {
			w = csvkit.TextWidth(g.S, g.FontSize, false)
		}
		out = append(out, chunk{x: g.X, w: w, size: g.FontSize, s: g.S})
	}
	return out
}

// collapseSpaces turns runs of spaces into one, keeping leading indentation out.
func collapseSpaces(s string) string {
	var b strings.Builder
	sp := false
	for _, r := range s {
		if r == ' ' || r == '\u00a0' {
			if !sp && b.Len() > 0 {
				b.WriteByte(' ')
			}
			sp = true
			continue
		}
		sp = false
		b.WriteRune(r)
	}
	return b.String()
}
