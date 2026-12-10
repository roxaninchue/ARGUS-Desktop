package dockit

import (
	"bytes"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/csvkit"
)

// A PDF writer for documents: Markdown laid out on A4 pages in the PDF base fonts (Helvetica in four styles and
// Courier), so nothing is embedded and every reader shows it the same. The base fonts cover Latin-1 and the
// WinAnsi punctuation; any other character is written as "?". BuildPDF reports how many it replaced.

const (
	pageW, pageH = 595.0, 842.0 // A4 in points
	margin       = 56.0
	bodySize     = 11.0
	codeSize     = 9.5
	lineGap      = 1.35 // line height as a multiple of the font size
)

type pdfFont int

const (
	fRegular pdfFont = iota
	fBold
	fItalic
	fBoldItalic
	fMono
)

var fontNames = []string{"Helvetica", "Helvetica-Bold", "Helvetica-Oblique", "Helvetica-BoldOblique", "Courier"}

func spanFont(s Span) pdfFont {
	switch {
	case s.Code:
		return fMono
	case s.Bold && s.Italic:
		return fBoldItalic
	case s.Bold:
		return fBold
	case s.Italic:
		return fItalic
	}
	return fRegular
}

func textWidth(s string, size float64, f pdfFont) float64 {
	if f == fMono {
		return float64(len([]rune(s))) * 0.6 * size
	}
	return csvkit.TextWidth(s, size, f == fBold || f == fBoldItalic)
}

// pdfDoc lays out text top-down; y is the distance from the top of the page to the next baseline's line top.
type pdfDoc struct {
	pages    []*bytes.Buffer
	cur      *bytes.Buffer
	y        float64
	replaced int // characters the base fonts can't show
}

func (d *pdfDoc) newPage() {
	d.cur = &bytes.Buffer{}
	d.pages = append(d.pages, d.cur)
	d.y = margin
}

// need starts a new page when h more points don't fit.
func (d *pdfDoc) need(h float64) {
	if d.cur == nil || d.y+h > pageH-margin {
		d.newPage()
	}
}

func f2(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if s == "-0" || s == "" {
		return "0"
	}
	return s
}

// pdfString encodes s for a WinAnsi base font as a PDF literal string, counting what it can't show.
func (d *pdfDoc) pdfString(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, r := range s {
		var c byte
		switch {
		case r >= 32 && r <= 126:
			c = byte(r)
		case r >= 0xA0 && r <= 0xFF:
			c = byte(r)
		case r == '\t':
			c = ' '
		default:
			c = winAnsiExtra[r]
			if c == 0 {
				c = '?'
				d.replaced++
			}
		}
		switch {
		case c == '(' || c == ')' || c == '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		case c < 32 || c > 126:
			fmt.Fprintf(&b, "\\%03o", c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteByte(')')
	return b.String()
}

var winAnsiExtra = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A,
	'‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97,
	'˜': 0x98, '™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

func (d *pdfDoc) text(x, top, size float64, f pdfFont, s string) {
	base := pageH - top - size*0.8 // baseline of a line whose top is at top
	fmt.Fprintf(d.cur, "BT /F%d %s Tf %s %s Td %s Tj ET\n", int(f)+1, f2(size), f2(x), f2(base), d.pdfString(s))
}

func (d *pdfDoc) rect(x, top, w, h float64, gray float64) {
	fmt.Fprintf(d.cur, "%s g %s %s %s %s re f 0 g\n", f2(gray), f2(x), f2(pageH-top-h), f2(w), f2(h))
}

func (d *pdfDoc) line(x1, top1, x2, top2, w, gray float64) {
	fmt.Fprintf(d.cur, "%s G %s w %s %s m %s %s l S 0 G\n", f2(gray), f2(w), f2(x1), f2(pageH-top1), f2(x2), f2(pageH-top2))
}

// word is a piece of a line with one font; space is whether a space comes before it.
type word struct {
	text  string
	font  pdfFont
	space bool
}

// words splits spans into words, keeping each word's style.
func words(spans []Span) []word {
	var out []word
	space := false
	for _, s := range spans {
		f := spanFont(s)
		var cur strings.Builder
		for _, r := range s.Text {
			if unicode.IsSpace(r) {
				if cur.Len() > 0 {
					out = append(out, word{cur.String(), f, space})
					cur.Reset()
				}
				space = true
				continue
			}
			cur.WriteRune(r)
		}
		if cur.Len() > 0 {
			out = append(out, word{cur.String(), f, space})
			space = false
		}
	}
	if len(out) > 0 {
		out[0].space = false
	}
	return out
}

// wrapWords breaks words into lines no wider than width. A word wider than a line is cut by characters.
func wrapWords(ws []word, size, width float64) [][]word {
	var lines [][]word
	var cur []word
	x := 0.0
	for _, w := range ws {
		sp := 0.0
		if w.space && len(cur) > 0 {
			sp = textWidth(" ", size, w.font)
		}
		ww := textWidth(w.text, size, w.font)
		if len(cur) > 0 && x+sp+ww > width {
			lines = append(lines, cur)
			cur, x, sp = nil, 0, 0
		}
		for ww > width && len(cur) == 0 { // one word longer than the line
			rs := []rune(w.text)
			n := len(rs)
			for n > 1 && textWidth(string(rs[:n]), size, w.font) > width {
				n--
			}
			lines = append(lines, []word{{string(rs[:n]), w.font, false}})
			w.text = string(rs[n:])
			ww = textWidth(w.text, size, w.font)
		}
		if w.text == "" {
			continue
		}
		w2 := w
		if len(cur) == 0 {
			w2.space = false
		}
		cur = append(cur, w2)
		x += sp + ww
	}
	if len(cur) > 0 {
		lines = append(lines, cur)
	}
	return lines
}

func (d *pdfDoc) drawLine(ln []word, x, top, size float64) {
	for _, w := range ln {
		if w.space {
			x += textWidth(" ", size, w.font)
		}
		d.text(x, top, size, w.font, w.text)
		x += textWidth(w.text, size, w.font)
	}
}

// paragraph lays out spans from x to the right margin and returns nothing; y moves past it.
func (d *pdfDoc) paragraph(spans []Span, x, size float64, forceBold bool) {
	ws := words(spans)
	if forceBold {
		for i := range ws {
			switch ws[i].font {
			case fRegular:
				ws[i].font = fBold
			case fItalic:
				ws[i].font = fBoldItalic
			}
		}
	}
	lh := size * lineGap
	for _, ln := range wrapWords(ws, size, pageW-margin-x) {
		d.need(lh)
		d.drawLine(ln, x, d.y, size)
		d.y += lh
	}
}

var headingSizes = []float64{22, 17, 14, 12.5, 11.5, 11}

// BuildPDF lays out Markdown as a PDF. title, when not empty, is the document's title in its properties.
// replaced is how many characters the base fonts couldn't show (written as "?").
func BuildPDF(markdown, title string) (data []byte, pages, replaced int) {
	d := &pdfDoc{}
	d.newPage()
	blocks := ParseMarkdown(markdown)
	for bi, b := range blocks {
		first := bi == 0
		switch b.Kind {
		case BlockHeading:
			size := headingSizes[b.Level-1]
			if !first {
				d.y += size * 0.6
			}
			d.need(size*lineGap*2 + bodySize*lineGap) // keep a heading with the line after it
			d.paragraph(b.Spans, margin, size, true)
			if b.Level <= 2 {
				d.line(margin, d.y+1, pageW-margin, d.y+1, 0.6, 0.75)
				d.y += 4
			}
			d.y += size * 0.25
		case BlockPara:
			d.paragraph(b.Spans, margin, bodySize, false)
			d.y += bodySize * 0.6
		case BlockQuote:
			start := d.y
			startPage := len(d.pages)
			d.paragraph(italicize(b.Spans), margin+14, bodySize, false)
			if len(d.pages) == startPage {
				d.rect(margin+2, start, 2.5, d.y-start, 0.7)
			}
			d.y += bodySize * 0.6
		case BlockList:
			counters := map[int]int{}
			for _, it := range b.Items {
				for k := range counters {
					if k > it.Depth {
						delete(counters, k)
					}
				}
				indent := margin + 14 + float64(it.Depth)*18
				var marker string
				if it.Ordered {
					n, ok := counters[it.Depth]
					if !ok {
						n = it.Number - 1
						if it.Number <= 0 {
							n = 0
						}
					}
					n++
					counters[it.Depth] = n
					marker = fmt.Sprintf("%d.", n)
				} else {
					marker = []string{"•", "–", "·"}[it.Depth%3]
					delete(counters, it.Depth)
				}
				lh := bodySize * lineGap
				d.need(lh)
				d.text(indent-textWidth(marker, bodySize, fRegular)-5, d.y, bodySize, fRegular, marker)
				d.paragraph(it.Spans, indent, bodySize, false)
				d.y += 1.5
			}
			d.y += bodySize * 0.5
		case BlockCode:
			lh := codeSize * lineGap
			maxChars := int(math.Floor((pageW - 2*margin - 16) / (0.6 * codeSize)))
			var lines []string
			for _, l := range b.Lines {
				l = strings.ReplaceAll(l, "\t", "    ")
				rs := []rune(l)
				if len(rs) == 0 {
					lines = append(lines, "")
				}
				for len(rs) > 0 {
					n := min(len(rs), maxChars)
					lines = append(lines, string(rs[:n]))
					rs = rs[n:]
				}
			}
			if len(lines) == 0 {
				lines = []string{""}
			}
			for i := 0; i < len(lines); {
				d.need(lh + 8)
				room := int((pageH - margin - d.y - 8) / lh)
				n := max(1, min(room, len(lines)-i))
				d.rect(margin, d.y, pageW-2*margin, float64(n)*lh+8, 0.95)
				d.y += 4
				for _, l := range lines[i : i+n] {
					if l != "" {
						d.text(margin+8, d.y, codeSize, fMono, l)
					}
					d.y += lh
				}
				d.y += 4
				i += n
			}
			d.y += bodySize * 0.6
		case BlockTable:
			d.table(b)
			d.y += bodySize * 0.6
		case BlockRule:
			d.need(12)
			d.y += 4
			d.line(margin, d.y, pageW-margin, d.y, 0.8, 0.6)
			d.y += 10
		}
	}
	replaced = d.replaced // counted before the title, which is not part of the text
	return d.bytes(title), len(d.pages), replaced
}

func italicize(sp []Span) []Span {
	out := make([]Span, len(sp))
	for i, s := range sp {
		s.Italic = true
		out[i] = s
	}
	return out
}

// table draws a table with columns sized to their content, its header row shaded and repeated on each new page.
func (d *pdfDoc) table(b Block) {
	cols := 0
	for _, r := range b.Rows {
		cols = max(cols, len(r))
	}
	if cols == 0 {
		return
	}
	size := bodySize - 1
	pad := 4.0
	avail := pageW - 2*margin
	want := make([]float64, cols)
	for _, r := range b.Rows {
		for c, cell := range r {
			w := 0.0
			for _, wd := range words(cell) {
				w += textWidth(wd.text+" ", size, wd.font)
			}
			want[c] = max(want[c], w+2*pad)
		}
	}
	widths := make([]float64, cols)
	total := 0.0
	for _, w := range want {
		total += w
	}
	if total <= avail {
		copy(widths, want)
	} else {
		// every column gets at least an even share's floor, the rest goes by what each asks for
		floor := min(avail/float64(cols), 60)
		rest := avail - floor*float64(cols)
		extra := 0.0
		for _, w := range want {
			extra += max(0, w-floor)
		}
		for c, w := range want {
			widths[c] = floor
			if extra > 0 {
				widths[c] += rest * max(0, w-floor) / extra
			}
		}
	}
	lh := size * lineGap
	type laid struct {
		lines [][][]word
		h     float64
	}
	layRow := func(r [][]Span, header bool) laid {
		out := laid{lines: make([][][]word, cols)}
		rows := 1
		for c := 0; c < cols; c++ {
			var cell []Span
			if c < len(r) {
				cell = r[c]
			}
			ws := words(cell)
			if header {
				for i := range ws {
					if ws[i].font == fRegular {
						ws[i].font = fBold
					}
				}
			}
			out.lines[c] = wrapWords(ws, size, widths[c]-2*pad)
			rows = max(rows, len(out.lines[c]))
		}
		out.h = float64(rows)*lh + 2*pad
		return out
	}
	var head laid
	if b.Header && len(b.Rows) > 0 {
		head = layRow(b.Rows[0], true)
	}
	drawRow := func(l laid, header bool) {
		x := margin
		if header {
			d.rect(margin, d.y, sumF(widths), l.h, 0.9)
		}
		for c := 0; c < cols; c++ {
			for i, ln := range l.lines[c] {
				d.drawLine(ln, x+pad, d.y+pad+float64(i)*lh, size)
			}
			x += widths[c]
		}
		// borders
		x = margin
		for c := 0; c <= cols; c++ {
			d.line(x, d.y, x, d.y+l.h, 0.5, 0.6)
			if c < cols {
				x += widths[c]
			}
		}
		d.line(margin, d.y, margin+sumF(widths), d.y, 0.5, 0.6)
		d.line(margin, d.y+l.h, margin+sumF(widths), d.y+l.h, 0.5, 0.6)
		d.y += l.h
	}
	start := 0
	if b.Header && len(b.Rows) > 0 {
		d.need(head.h + lh + 2*pad)
		drawRow(head, true)
		start = 1
	}
	for _, r := range b.Rows[start:] {
		l := layRow(r, false)
		if d.y+l.h > pageH-margin {
			d.newPage()
			if b.Header && len(b.Rows) > 0 {
				drawRow(head, true)
			}
		}
		drawRow(l, false)
	}
}

func sumF(v []float64) float64 {
	t := 0.0
	for _, x := range v {
		t += x
	}
	return t
}

func (d *pdfDoc) bytes(title string) []byte {
	var out bytes.Buffer
	var offs []int
	obj := func(body string) {
		offs = append(offs, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", len(offs), body)
	}
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	n := len(d.pages)
	nf := len(fontNames)
	// 1 catalog, 2 pages, 3 info, 4.. fonts, then a page and its content for each page.
	firstPage := 4 + nf
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	var kids []string
	for i := 0; i < n; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", firstPage+2*i))
	}
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), n))
	info := "<< /Producer " + d.pdfString(brand.NAME) + " /Creator " + d.pdfString(brand.NAME) +
		" /CreationDate (D:" + time.Now().UTC().Format("20060102150405") + "Z)"
	if t := strings.TrimSpace(title); t != "" {
		info += " /Title " + d.pdfString(t)
	}
	obj(info + " >>")
	var fonts []string
	for i, name := range fontNames {
		obj("<< /Type /Font /Subtype /Type1 /BaseFont /" + name + " /Encoding /WinAnsiEncoding >>")
		fonts = append(fonts, fmt.Sprintf("/F%d %d 0 R", i+1, 4+i))
	}
	res := "<< /Font << " + strings.Join(fonts, " ") + " >> >>"
	for i, pg := range d.pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %s %s] /Resources %s /Contents %d 0 R >>",
			f2(pageW), f2(pageH), res, firstPage+2*i+1))
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", pg.Len(), pg.String()))
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&out, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 3 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	return out.Bytes()
}
