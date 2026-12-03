package docs

// A PDF reader for the files people actually ask about: the pages in reading
// order (the page tree, with pages packed inside compressed object streams the
// way PDF 1.5 writes them), each page's content streams and Form XObjects, and
// the text itself through each font's ToUnicode CMap and Differences, so a
// modern file (Chrome, Word, LaTeX, Ghostscript) reads as words instead of
// bytes.
//
// What it does not do, said plainly: it doesn't decrypt (an encrypted PDF says
// so), it doesn't run LZW or JPEG streams, and a page that is only an image is
// a picture, not text, so ocr reads it from a screenshot or a converted copy.

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// PDF is one PDF's text: how many pages it has, the text of each page ("" for a
// page whose content is an image, like a scan) and a Note when some of it could
// not be read cleanly.
type PDF struct {
	Pages int
	Text  []string
	Note  string
}

// pdfObj is one indirect object: its dictionary (or its whole body when it has
// no stream) and the raw bytes after "stream".
type pdfObj struct {
	dict []byte
	raw  []byte
}

// pdfDoc is a parsed PDF: its objects and its page order.
type pdfDoc struct {
	objs  map[int]*pdfObj
	pages []int
	enc   bool // "/Encrypt" in the trailer: the text is encrypted
	loose int  // characters shown from fonts with no character map
}

var (
	objKw = regexp.MustCompile(`(\d+)\s+(\d+)\s+obj\b`)
	// An object header at the start of a line, with either line ending: some
	// writers end their lines with a bare carriage return.
	objLineK  = regexp.MustCompile(`(?:^|\n|\r)[ \t]*(\d+)[ \t]+\d+[ \t]+obj\b`)
	lengthK   = regexp.MustCompile(`/Length\s+(\d+)`)
	refK      = regexp.MustCompile(`(\d+)\s+\d+\s+R`)
	kidsK     = regexp.MustCompile(`/Kids\s*\[([^\]]*)\]`)
	rootK     = regexp.MustCompile(`/Root\s+(\d+)\s+\d+\s+R`)
	pageK     = regexp.MustCompile(`/Type\s*/Page\b`)
	pagesK    = regexp.MustCompile(`/Type\s*/Pages\b`)
	countK    = regexp.MustCompile(`/Count\s+(\d+)`)
	contentsK = regexp.MustCompile(`/Contents\s*(?:(\d+)\s+\d+\s+R|\[([^\]]*)\])`)
	diffK     = regexp.MustCompile(`/[-A-Za-z0-9._]+|\d+`)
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
	lengths := objLengths(data)
	d := &pdfDoc{objs: scanPDF(data, lengths)}
	d.expandObjStm()
	// A stream's /Length can itself be packed inside an object stream: with the
	// objects now known, read the file again so those streams aren't cut short.
	if len(d.objs) > 0 {
		for n, o := range d.objs {
			if o.raw == nil && len(bytes.TrimSpace(o.dict)) <= 12 {
				if v, err := strconv.Atoi(strings.TrimSpace(string(o.dict))); err == nil && v > 0 {
					lengths[n] = v
				}
			}
		}
		d.objs = scanPDF(data, lengths)
		d.expandObjStm()
	}
	tail := data[max(0, len(data)-4096):]
	d.enc = bytes.Contains(tail, []byte("/Encrypt"))
	if d.enc {
		return out, fmt.Errorf("%s is encrypted, so Argus can't read its text; a copy saved without the password reads it", filepath.Base(path))
	}
	d.pages = d.pageOrder(data)
	out.Pages = len(d.pages)
	for _, n := range d.pages {
		out.Text = append(out.Text, d.pageText(n))
	}
	if len(d.pages) == 0 {
		// No page tree at all (a damaged file): the /Count of pages, with every
		// readable stream in file order standing in for a page.
		if m := countK.FindSubmatch(data); m != nil {
			out.Pages, _ = strconv.Atoi(string(m[1]))
		}
		for _, n := range d.streamObjs() {
			if t := d.textOf(d.objs[n], nil, 0, map[int]bool{n: true}); strings.TrimSpace(t) != "" {
				out.Text = append(out.Text, t)
			}
		}
		out.Pages = max(out.Pages, len(out.Text))
	}
	out.Note = pdfNote(out.Text)
	chars := 0
	for _, p := range out.Text {
		chars += len(p)
	}
	if chars > 0 && d.loose*5 > chars {
		out.Note = "most of this file's text comes from embedded fonts that carry no character map, so it can't be turned back into words; ocr reads a screenshot of a page, and a PDF exported with text (or printed to PDF from a browser) reads cleanly"
	}
	return out, nil
}

// streamObjs lists the objects that have a stream, in object order.
func (d *pdfDoc) streamObjs() []int {
	var out []int
	for n, o := range d.objs {
		if o.raw != nil && !bytes.Contains(o.dict, []byte("/ObjStm")) && !bytes.Contains(o.dict, []byte("/XRef")) {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

// ---------------- objects ----------------

// scanPDF reads every indirect object. Object headers are found at the start of
// a line, so a stream's bytes are never taken for objects: a compressed file's
// binary is full of chance parentheses and words, and skipping streams by their
// length alone loses every object after a stream whose length reads wrong.
func scanPDF(data []byte, lengths map[int]int) map[int]*pdfObj {
	objs := map[int]*pdfObj{}
	for _, m := range objLineK.FindAllSubmatchIndex(data, -1) {
		num, err := strconv.Atoi(string(data[m[2]:m[3]]))
		if err != nil {
			continue
		}
		body := m[1]
		window := data[body:min(len(data), body+4096)]
		endObj := bytes.Index(window, []byte("endobj"))
		streamAt := streamKeyword(window)
		if endObj >= 0 && (streamAt < 0 || streamAt > endObj) {
			if _, seen := objs[num]; !seen {
				objs[num] = &pdfObj{dict: data[body : body+endObj]}
			}
			continue
		}
		if streamAt < 0 {
			continue
		}
		dict := data[body : body+streamAt]
		start := body + streamAt + len("stream")
		switch {
		case bytes.HasPrefix(data[start:], []byte("\r\n")):
			start += 2
		case bytes.HasPrefix(data[start:], []byte("\n")), bytes.HasPrefix(data[start:], []byte("\r")):
			start++
		}
		raw, _ := streamBytes(data, start, dict, lengths)
		if _, seen := objs[num]; !seen {
			objs[num] = &pdfObj{dict: dict, raw: raw}
		}
	}
	return objs
}

// streamKeyword is where a stream's data starts: the word "stream" as a token of
// its own (a font name like BitstreamVeraSans contains it, and "endstream"
// ends with it), followed by a line break.
func streamKeyword(b []byte) int {
	for i := 0; ; {
		j := bytes.Index(b[i:], []byte("stream"))
		if j < 0 {
			return -1
		}
		j += i
		prev := j == 0 || space(b[j-1]) || b[j-1] == '>'
		next := j+6 < len(b) && (b[j+6] == '\r' || b[j+6] == '\n')
		if prev && next {
			return j
		}
		i = j + len("stream")
	}
}

// streamBytes reads a stream's raw bytes: exactly /Length when that is a direct
// number that lands on "endstream", otherwise up to "endstream". next is the
// position after "endstream".
func streamBytes(data []byte, start int, dict []byte, lengths map[int]int) (raw []byte, next int) {
	if n := lengthOf(dict, lengths); n > 0 && start+n <= len(data) {
		// The declared length has to be followed by "endstream" (after at most a
		// line break): a wrong /Length would cut the stream short.
		j := start + n
		for k := 0; k < 3 && j < len(data) && space(data[j]); k++ {
			j++
		}
		if bytes.HasPrefix(data[j:], []byte("endstream")) {
			return data[start : start+n], j + len("endstream")
		}
	}
	// Without a usable /Length, the stream ends at an "endstream" that closes
	// the whole object (followed by "endobj"): compressed bytes can hold the
	// word "endstream" by chance, but not followed by "endobj".
	for from := 0; ; {
		i := bytes.Index(data[start+from:], []byte("endstream"))
		if i < 0 {
			break
		}
		j := start + from + i + len("endstream")
		k := j
		for k < len(data) && space(data[k]) {
			k++
		}
		if bytes.HasPrefix(data[k:], []byte("endobj")) {
			return data[start : start+from+i], k + len("endobj")
		}
		from += i + len("endstream")
	}
	i := bytes.Index(data[start:], []byte("endstream"))
	if i < 0 {
		return nil, len(data)
	}
	return data[start : start+i], start + i + len("endstream")
}

// lengthOf is a stream's /Length when it is a direct number (0 for an indirect
// reference, where "endstream" is the reliable end).
func lengthOf(dict []byte, lengths map[int]int) int {
	loc := lengthK.FindSubmatchIndex(dict)
	if loc == nil {
		return 0
	}
	rest := bytes.TrimLeft(dict[loc[1]:], " \r\n\t")
	if len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9' {
		// "/Length 12 0 R" is an indirect reference, not 12: the number is
		// the object that holds it.
		j := 0
		for j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			j++
		}
		after := bytes.TrimLeft(rest[j:], " \r\n\t")
		if len(after) > 0 && after[0] == 'R' {
			if ref, err := strconv.Atoi(string(rest[:j])); err == nil {
				return lengths[ref]
			}
			return 0
		}
	}
	n, _ := strconv.Atoi(string(dict[loc[2]:loc[3]]))
	return n
}

// objLengths maps the objects that hold a lone number (a stream's indirect
// /Length) to that number, so a stream is skipped by its real length instead
// of a chance "endstream" inside its compressed bytes.
func objLengths(data []byte) map[int]int {
	re := regexp.MustCompile(`(?s)(\d+)\s+\d+\s+obj\s+(\d+)\s*endobj`)
	out := map[int]int{}
	for _, m := range re.FindAllSubmatch(data, -1) {
		num, err1 := strconv.Atoi(string(m[1]))
		n, err2 := strconv.Atoi(string(m[2]))
		if err1 == nil && err2 == nil {
			out[num] = n
		}
	}
	return out
}

// expandObjStm adds the objects packed inside each compressed object stream:
// the stream starts with /N pairs of "object number, offset" before /First.
func (d *pdfDoc) expandObjStm() {
	var streams []int
	for n, o := range d.objs {
		if o.raw != nil && bytes.Contains(o.dict, []byte("/ObjStm")) {
			streams = append(streams, n)
		}
	}
	sort.Ints(streams)
	for _, n := range streams {
		o := d.objs[n]
		buf := streamText(o)
		if len(buf) == 0 {
			continue
		}
		count, first := dictInt(o.dict, "/N"), dictInt(o.dict, "/First")
		if count <= 0 || first <= 0 || first > len(buf) {
			continue
		}
		var pairs []int
		for _, f := range strings.Fields(string(buf[:first])) {
			if v, err := strconv.Atoi(f); err == nil {
				pairs = append(pairs, v)
			}
		}
		for i := 0; i+1 < len(pairs) && i/2 < count; i += 2 {
			num, off := pairs[i], pairs[i+1]
			start := first + off
			if start < first || start > len(buf) {
				continue
			}
			end := len(buf)
			if i+3 < len(pairs) {
				if e := first + pairs[i+3]; e > start && e < end {
					end = e
				}
			}
			if _, seen := d.objs[num]; !seen {
				d.objs[num] = &pdfObj{dict: bytes.TrimSpace(buf[start:end])}
			}
		}
	}
}

var intK = map[string]*regexp.Regexp{}

var trace string

// dictInt reads a direct number from a dictionary ("/N 12").
func dictInt(dict []byte, key string) int {
	re, ok := intK[key]
	if !ok {
		re = regexp.MustCompile(regexp.QuoteMeta(key) + `\s+(\d+)`)
		intK[key] = re
	}
	m := re.FindSubmatch(dict)
	if m == nil {
		return 0
	}
	n, _ := strconv.Atoi(string(m[1]))
	return n
}

// ---------------- pages ----------------

// pageOrder follows the page tree from the trailer's /Root. When the tree can't
// be read (a damaged file), the page objects are taken in object order.
func (d *pdfDoc) pageOrder(data []byte) []int {
	var out []int
	if root := d.rootNum(data); root != 0 {
		if o := d.objs[root]; o != nil {
			d.walkPages(refOf(o.dict, "/Pages"), 0, &out)
		}
	}
	if len(out) > 0 {
		return out
	}
	for n, o := range d.objs {
		if pageK.Match(o.dict) && !pagesK.Match(o.dict) {
			out = append(out, n)
		}
	}
	sort.Ints(out)
	return out
}

// rootNum is the catalog's object number from the trailer (a classic file) or
// from an XRef stream's dictionary (PDF 1.5+).
func (d *pdfDoc) rootNum(data []byte) int {
	var cands []int
	for _, m := range rootK.FindAllSubmatch(data, -1) {
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			cands = append(cands, n)
		}
	}
	for i := len(cands) - 1; i >= 0; i-- {
		if o := d.objs[cands[i]]; o != nil && bytes.Contains(o.dict, []byte("/Pages")) {
			return cands[i]
		}
	}
	if len(cands) > 0 {
		return cands[len(cands)-1]
	}
	return 0
}

// walkPages recurses the page tree: /Kids lists page and /Pages nodes.
func (d *pdfDoc) walkPages(num, depth int, out *[]int) {
	if num == 0 || depth > 64 {
		return
	}
	o := d.objs[num]
	if o == nil {
		return
	}
	if pageK.Match(o.dict) && !pagesK.Match(o.dict) {
		*out = append(*out, num)
		return
	}
	m := kidsK.FindSubmatch(o.dict)
	if m == nil {
		return
	}
	for _, r := range refK.FindAllSubmatch(m[1], -1) {
		if n, err := strconv.Atoi(string(r[1])); err == nil {
			d.walkPages(n, depth+1, out)
		}
	}
}

// ---------------- text ----------------

// pageText is one page's text from its /Contents streams and Form XObjects.
func (d *pdfDoc) pageText(num int) string {
	o := d.objs[num]
	if o == nil {
		return ""
	}
	var parts []string
	res := d.resources(o, o.dict)
	for _, n := range contentsRefs(o.dict) {
		if c := d.objs[n]; c != nil {
			if t := d.textOf(c, res, 0, map[int]bool{n: true}); strings.TrimSpace(t) != "" {
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// resources is an object's /Resources (a page's inline or indirect, a Form's
// own or the one it inherits), falling back to the caller's.
func (d *pdfDoc) resources(o *pdfObj, parent []byte) []byte {
	if o == nil {
		return parent
	}
	if r := refOf(o.dict, "/Resources"); r != 0 {
		if ro := d.objs[r]; ro != nil {
			return ro.dict
		}
	}
	if sub := subdict(o.dict, "/Resources"); sub != nil {
		return sub
	}
	return parent
}

// contentsRefs is a page's /Contents objects: one ref or a list of them.
func contentsRefs(dict []byte) []int {
	m := contentsK.FindSubmatch(dict)
	if m == nil {
		return nil
	}
	var out []int
	if len(m[1]) > 0 {
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			return []int{n}
		}
		return nil
	}
	for _, r := range refK.FindAllSubmatch(m[2], -1) {
		if n, err := strconv.Atoi(string(r[1])); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// textOf reads a content stream (a page's or a Form XObject's) with its fonts.
func (d *pdfDoc) textOf(o *pdfObj, res []byte, depth int, seen map[int]bool) string {
	if o == nil || depth > 4 || o.raw == nil {
		return ""
	}
	content := streamText(o)
	if len(content) == 0 {
		return ""
	}
	res = d.resources(o, res)
	return d.run(content, res, d.fonts(res), d.forms(res), depth, seen)
}

// run extracts one content stream's shown text: Tj and TJ strings, a line at
// Td/TD/T*/'/"/Tm/ET, fonts from Tf, Form XObjects from Do, and inline images
// skipped whole.
func (d *pdfDoc) run(c, res []byte, fonts map[string]*pdfFont, forms map[string]int, depth int, seen map[int]bool) string {
	var b, pending strings.Builder
	cur := &pdfFont{codes: 1}
	// The text position, so runs on one line are joined and a new line breaks:
	// a great many writers place every word (sometimes every glyph) with its
	// own Td or Tm, and breaking at each would scatter a sentence over lines.
	var x, y, lastX, lastY, size float64 = 0, 0, 0, 0, 12
	// The translation of the current transformation matrix (q/Q save and
	// restore it): labels placed by "cm" rather than by the text matrix still
	// land on their own lines.
	var ctmX, ctmY float64
	var saved [][2]float64
	placed := false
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
		placed = false
	}
	// sep starts a run: a new line when the text moved down (or up) a line's
	// worth, a space when it moved right by more than half a glyph.
	sep := func() {
		flush()
		s := b.String()
		if s == "" || strings.HasSuffix(s, "\n") {
			return
		}
		if !placed {
			return
		}
		py, px := ctmY+y, ctmX+x
		if d := py - lastY; d > size*0.7 || d < -size*0.7 {
			b.WriteByte('\n')
			return
		}
		if px-lastX > size*0.2 && !strings.HasSuffix(s, " ") {
			b.WriteByte(' ')
		}
	}
	// show adds one shown string: s is the font's own bytes (which decide the
	// advance) and its text goes through the font's map.
	show := func(s string) {
		t := cur.text(s)
		if t == "" {
			return
		}
		if cur.loose {
			d.loose += len(t)
		}
		sep()
		pending.WriteString(t)
		lastX = ctmX + x + cur.advance(s, size)
		lastY = ctmY + y
		placed = true
	}
	var ops []pdfOperand
	for i := 0; i < len(c); {
		ch := c[i]
		switch {
		case ch == '(':
			s, n := literal(c[i:])
			ops = append(ops, pdfOperand{kind: 's', s: s})
			i += n
		case ch == '<' && i+1 < len(c) && c[i+1] == '<':
			i = skipDict(c, i)
		case ch == '<':
			s, n := hexString(c[i:])
			ops = append(ops, pdfOperand{kind: 's', s: s})
			i += n
		case ch == '[':
			ops = append(ops, pdfOperand{kind: '['})
			i++
		case ch == ']':
			ops = append(ops, pdfOperand{kind: ']', num: -1})
			i++
		case ch == '/':
			j := i + 1
			for j < len(c) && !delim(c[j]) && !space(c[j]) {
				j++
			}
			ops = append(ops, pdfOperand{kind: 'n', s: string(c[i+1 : j])})
			i = j
		case ch == '-' || ch == '+' || ch == '.' || ch >= '0' && ch <= '9':
			f, n := number(c[i:])
			ops = append(ops, pdfOperand{kind: '#', num: f})
			i += n
		case ch == '%':
			for i < len(c) && c[i] != '\n' && c[i] != '\r' {
				i++
			}
		case ch == '\'' || ch == '"':
			nl()
			if s := lastString(ops); s != "" {
				show(s)
			}
			ops = ops[:0]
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
			if os.Getenv("PDFDEBUG") != "" {
				trace += "op:" + op + "\n"
			}
			switch op {
			case "Tf":
				f := &pdfFont{codes: 1}
				if name := lastName(ops); name != "" {
					if nf, ok := fonts[name]; ok {
						f = nf
					}
				}
				if v := lastNumber(ops); v > 0 {
					size = v
				}
				if os.Getenv("PDFDEBUG") != "" {
					trace += fmt.Sprintf("Tf %q -> codes=%d table=%d typed=%v\n", lastName(ops), f.codes, len(f.table), f.typed)
				}
				cur = f
			case "Tj":
				if s := lastString(ops); s != "" {
					show(s)
				}
			case "TJ":
				sep()
				var run strings.Builder
				var adv float64
				for _, o := range ops {
					switch o.kind {
					case 's':
						run.WriteString(cur.text(o.s))
						adv += cur.advance(o.s, size)
					case '#':
						if o.num <= -100 {
							run.WriteByte(' ')
						}
					}
				}
				if run.Len() > 0 {
					if cur.loose {
						d.loose += run.Len()
					}
					pending.WriteString(run.String())
					lastX = ctmX + x + adv
					lastY = ctmY + y
					placed = true
				}
			case "Td", "TD":
				if a, c := lastNumbers(ops); true {
					x += a
					y += c
				}
			case "Tm":
				if a, c := lastNumbers(ops); true {
					x, y = a, c
				}
			case "T*":
				nl()
			case "ET":
				flush()
			case "cm":
				if a, c := lastNumbers(ops); true {
					ctmX += a
					ctmY += c
				}
			case "q":
				saved = append(saved, [2]float64{ctmX, ctmY})
			case "Q":
				if n := len(saved); n > 0 {
					ctmX, ctmY = saved[n-1][0], saved[n-1][1]
					saved = saved[:n-1]
				}
			case "Do":
				if name := lastName(ops); name != "" {
					if n, ok := forms[name]; ok && !seen[n] && depth < 4 {
						seen[n] = true
						flush()
						if s := d.textOf(d.objs[n], res, depth+1, seen); s != "" {
							if t := b.String(); t != "" && !strings.HasSuffix(t, "\n") {
								b.WriteByte('\n')
							}
							b.WriteString(s)
							b.WriteByte('\n')
						}
						delete(seen, n)
					}
				}
			case "BI":
				if j := inlineImageEnd(c, i); j > i {
					i = j
				} else {
					i = len(c)
				}
			}
			ops = ops[:0]
		}
	}
	flush()
	return cleanText(b.String())
}

// inlineImageEnd finds the EI that closes an inline image (its bytes are binary,
// so they are skipped whole).
func inlineImageEnd(c []byte, i int) int {
	for j := i; j+1 < len(c); j++ {
		if c[j] == 'E' && c[j+1] == 'I' && (j == 0 || space(c[j-1])) && (j+2 == len(c) || space(c[j+2])) {
			return j + 2
		}
	}
	return 0
}

// pdfOperand is one operand before an operator.
type pdfOperand struct {
	kind byte // s string, n name, # number, [ array start, ] array end
	s    string
	num  float64
}

func lastString(ops []pdfOperand) string {
	for i := len(ops) - 1; i >= 0; i-- {
		if ops[i].kind == 's' {
			return ops[i].s
		}
	}
	return ""
}

// lastNumber is the last number among an operator's operands (a font's size).
func lastNumber(ops []pdfOperand) float64 {
	for i := len(ops) - 1; i >= 0; i-- {
		if ops[i].kind == '#' {
			return ops[i].num
		}
	}
	return 0
}

// lastNumbers is the last two numbers among an operator's operands (a text
// position or offset).
func lastNumbers(ops []pdfOperand) (float64, float64) {
	var got []float64
	for i := len(ops) - 1; i >= 0 && len(got) < 2; i-- {
		if ops[i].kind == '#' {
			got = append(got, ops[i].num)
		}
	}
	for len(got) < 2 {
		got = append(got, 0)
	}
	return got[1], got[0]
}

func lastName(ops []pdfOperand) string {
	for i := len(ops) - 1; i >= 0; i-- {
		if ops[i].kind == 'n' {
			return ops[i].s
		}
	}
	return ""
}

// ---------------- fonts ----------------

// pdfFont is one font as the text needs it: how many bytes a code takes and
// what each code means (from ToUnicode, then Differences).
type pdfFont struct {
	codes int // 1 for a simple font, 2 for a Type0 (Identity-H) font
	table map[int]string
	typed bool // from ToUnicode: a Type0 code it doesn't map shows nothing
	// loose is an embedded font with no character map at all (no ToUnicode, no
	// Differences, no named encoding): its codes are shown as bytes, which are
	// not the document's words, so the Note says the text may be garbled.
	loose bool
	// widths is a simple font's /Widths array (/1000 em), starting at first:
	// exact advances keep words from being split and separate words spaced.
	first  int
	widths []float64
}

// width is one code's advance width in 1/1000 em (500 when the font doesn't
// say).
func (f *pdfFont) width(code int) float64 {
	i := code - f.first
	if i < 0 || i >= len(f.widths) || f.widths[i] <= 0 {
		return 500
	}
	return f.widths[i]
}

// advance is how far showing s moves the text position.
func (f *pdfFont) advance(s string, size float64) float64 {
	b := []byte(s)
	if f == nil || len(f.widths) == 0 {
		if f != nil && f.codes == 2 {
			return float64(len(b)/2) * size * 0.5
		}
		return float64(len(b)) * size * 0.5
	}
	var w float64
	if f.codes == 2 {
		for i := 0; i+1 < len(b); i += 2 {
			w += f.width(int(b[i])<<8 | int(b[i+1]))
		}
	} else {
		for _, c := range b {
			w += f.width(int(c))
		}
	}
	return w * size / 1000
}

// text turns a shown string's bytes into text through this font.
func (f *pdfFont) text(s string) string {
	b := []byte(s)
	if f == nil {
		return latin1(b)
	}
	if f.codes == 2 {
		var out strings.Builder
		for i := 0; i+1 < len(b); i += 2 {
			code := int(b[i])<<8 | int(b[i+1])
			if t, ok := f.table[code]; ok {
				out.WriteString(t)
			}
		}
		return out.String()
	}
	var out strings.Builder
	for _, c := range b {
		if t, ok := f.table[int(c)]; ok {
			out.WriteString(t)
			continue
		}
		if c < 0x20 && c != '\t' && c != '\n' {
			continue
		}
		out.WriteRune(rune(c))
	}
	return out.String()
}

// resDict is a name in a resource dictionary that is either a dictionary
// itself or a reference to one (/Font << … >> or /Font 12 0 R).
func (d *pdfDoc) resDict(res []byte, key string) []byte {
	if sub := subdict(res, key); sub != nil {
		return sub
	}
	if r := refOf(res, key); r != 0 {
		if o := d.objs[r]; o != nil {
			return o.dict
		}
	}
	return nil
}

// fonts maps a resource dictionary's /Font names to their parsed fonts.
func (d *pdfDoc) fonts(res []byte) map[string]*pdfFont {
	out := map[string]*pdfFont{}
	dict := d.resDict(res, "/Font")
	if dict == nil {
		return out
	}
	for _, m := range refK.FindAllSubmatch(dict, -1) {
		name := nameBefore(dict, string(m[0]))
		if name == "" {
			continue
		}
		if n, err := strconv.Atoi(string(m[1])); err == nil {
			out[name] = d.font(n)
		}
	}
	return out
}

// font parses one font: its codes' meanings from ToUnicode, then Differences.
func (d *pdfDoc) font(num int) *pdfFont {
	f := &pdfFont{codes: 1}
	o := d.objs[num]
	if o == nil {
		return f
	}
	if bytes.Contains(o.dict, []byte("/Type0")) {
		f.codes = 2
	}
	if r := refOf(o.dict, "/ToUnicode"); r != 0 {
		if u := d.objs[r]; u != nil {
			cmap := streamText(u)
			if m := parseCMap(cmap); len(m) > 0 {
				f.table = m
				f.typed = true
				if n := cmapCodes(cmap); n > 0 {
					f.codes = n
				}
			}
		}
	}
	if len(f.table) == 0 {
		enc := o.dict
		if r := refOf(o.dict, "/Encoding"); r != 0 {
			if eo := d.objs[r]; eo != nil {
				enc = eo.dict
			}
		}
		if m := differences(enc); len(m) > 0 {
			f.table = m
		}
	}
	f.first = dictInt(o.dict, "/FirstChar")
	if i := bytes.Index(o.dict, []byte("/Widths")); i >= 0 {
		if j := bytes.IndexByte(o.dict[i:], '['); j >= 0 {
			body := o.dict[i+j+1:]
			if k := bytes.IndexByte(body, ']'); k >= 0 {
				body = body[:k]
			}
			for _, v := range strings.Fields(string(body)) {
				if w, err := strconv.ParseFloat(v, 64); err == nil {
					f.widths = append(f.widths, w)
				}
			}
		}
	}
	if len(f.table) == 0 && !bytes.Contains(o.dict, []byte("Encoding")) {
		// An embedded font program with no encoding: its codes are the font's
		// own glyph numbers, so they can't be turned back into words.
		desc := o.dict
		if r := refOf(o.dict, "/FontDescriptor"); r != 0 {
			if do := d.objs[r]; do != nil {
				desc = do.dict
			}
		}
		f.loose = bytes.Contains(desc, []byte("/FontFile"))
	}
	return f
}

// differences reads /Encoding /Differences [ 1 /fi 2 /fl … ] as code → text.
func differences(dict []byte) map[int]string {
	i := bytes.Index(dict, []byte("/Differences"))
	if i < 0 {
		return nil
	}
	start := bytes.IndexByte(dict[i:], '[')
	if start < 0 {
		return nil
	}
	start += i
	body := dict[start+1:]
	if end := bytes.IndexByte(body, ']'); end >= 0 {
		body = body[:end]
	}
	out := map[int]string{}
	code := 0
	// A writer may run a number and the next name together ("1/dotaccent"),
	// so numbers and names are picked out rather than split on spaces.
	for _, f := range diffK.FindAllString(string(body), -1) {
		if strings.HasPrefix(f, "/") {
			if u, ok := glyphText(f[1:]); ok {
				out[code] = u
			}
			code++
			continue
		}
		if n, err := strconv.Atoi(f); err == nil {
			code = n
		}
	}
	return out
}

// glyphText is a glyph name as text: the common names, uniXXXX and uXXXX.
func glyphText(name string) (string, bool) {
	if v, ok := glyphNames[name]; ok {
		return v, true
	}
	if strings.HasPrefix(name, "uni") && len(name) >= 7 {
		var out strings.Builder
		for k := 3; k+4 <= len(name); k += 4 {
			if n, err := strconv.ParseUint(name[k:k+4], 16, 32); err == nil && n != 0 {
				out.WriteRune(rune(n))
			}
		}
		if out.Len() > 0 {
			return out.String(), true
		}
	}
	if strings.HasPrefix(name, "u") && len(name) >= 5 {
		if n, err := strconv.ParseUint(name[1:], 16, 32); err == nil && n < 0x110000 {
			return string(rune(n)), true
		}
	}
	if len(name) == 1 {
		return name, true
	}
	return "", false
}

var glyphNames = map[string]string{
	"space": " ", "exclam": "!", "quotedbl": "\"", "numbersign": "#", "dollar": "$", "percent": "%",
	"ampersand": "&", "quotesingle": "'", "quoteright": "’", "quoteleft": "‘", "parenleft": "(",
	"parenright": ")", "asterisk": "*", "plus": "+", "comma": ",", "hyphen": "-", "period": ".",
	"slash": "/", "zero": "0", "one": "1", "two": "2", "three": "3", "four": "4", "five": "5",
	"six": "6", "seven": "7", "eight": "8", "nine": "9", "colon": ":", "semicolon": ";", "less": "<",
	"equal": "=", "greater": ">", "question": "?", "at": "@", "bracketleft": "[", "backslash": "\\",
	"bracketright": "]", "asciicircum": "^", "underscore": "_", "grave": "`", "braceleft": "{", "bar": "|",
	"braceright": "}", "asciitilde": "~", "bullet": "•", "endash": "–", "emdash": "—",
	"quotedblleft": "“", "quotedblright": "”", "quotesinglbase": "‚", "ellipsis": "…", "dagger": "†",
	"daggerdbl": "‡", "perthousand": "‰", "fi": "fi", "fl": "fl", "ff": "ff", "ffi": "ffi", "ffl": "ffl",
	"germandbls": "ß", "section": "§", "paragraph": "¶", "degree": "°", "plusminus": "±", "multiply": "×",
	"divide": "÷", "minus": "−", "copyright": "©", "registered": "®", "trademark": "™", "euro": "€",
	"sterling": "£", "yen": "¥", "cent": "¢", "nbspace": " ", "nonbreakingspace": " ", "periodcentered": "·",
	"middot": "·", "AE": "Æ", "ae": "æ", "OE": "Œ", "oe": "œ", "Oslash": "Ø", "oslash": "ø", "Lslash": "Ł",
	"lslash": "ł", "Thorn": "Þ", "thorn": "þ", "Eth": "Ð", "eth": "ð", "dotlessi": "ı", "acute": "´",
	"dieresis": "¨", "cedilla": "¸", "circumflex": "ˆ", "tilde": "˜", "macron": "¯", "breve": "˘",
	"ring": "˚", "ogonek": "˛", "caron": "ˇ", "florin": "ƒ", "fraction": "⁄", "guillemotleft": "«",
	"guillemotright": "»", "guilsinglleft": "‹", "guilsinglright": "›", "exclamdown": "¡", "questiondown": "¿",
	"onehalf": "½", "onequarter": "¼", "threequarters": "¾", "onesuperior": "¹", "twosuperior": "²",
	"threesuperior": "³", "mu": "µ", "brokenbar": "¦", "currency": "¤", "ordfeminine": "ª",
	"ordmasculine": "º", "logicalnot": "¬", "softhyphen": "­", "arrowright": "→", "arrowleft": "←",
	"arrowup": "↑", "arrowdown": "↓", "notequal": "≠", "lessequal": "≤", "greaterequal": "≥",
	"infinity": "∞", "summation": "∑", "radical": "√", "integral": "∫", "partialdiff": "∂", "Delta": "Δ",
	"Omega": "Ω", "pi": "π", "alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ε",
	"lambda": "λ", "sigma": "σ", "tau": "τ", "phi": "φ", "omega": "ω",
}

// ---------------- ToUnicode CMaps ----------------

// parseCMap reads a ToUnicode CMap's bfchar and bfrange sections as code → text.
func parseCMap(b []byte) map[int]string {
	out := map[int]string{}
	section := ""
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "%") {
			continue
		}
		switch {
		case strings.HasSuffix(line, "beginbfchar"):
			section = "char"
			continue
		case strings.HasSuffix(line, "endbfchar"):
			section = ""
			continue
		case strings.HasSuffix(line, "beginbfrange"):
			section = "range"
			continue
		case strings.HasSuffix(line, "endbfrange"):
			section = ""
			continue
		case strings.HasSuffix(line, "begincodespacerange"):
			section = "space"
			continue
		case strings.HasSuffix(line, "endcodespacerange"):
			section = ""
			continue
		}
		args := hexArgs(line)
		switch section {
		case "char":
			// <0003> <0020>  or  <0003> <00660066>
			if len(args) >= 2 && len(args[1]) > 0 {
				out[hexInt(args[0])] = utf16be(args[1])
			}
		case "range":
			if len(args) < 2 {
				continue
			}
			lo, hi := hexInt(args[0]), hexInt(args[1])
			if hi < lo || hi-lo > 65535 {
				continue
			}
			if bracket := strings.IndexByte(line, '['); bracket >= 0 {
				// <lo> <hi> [<0001> <0002> …]
				for k, dst := range hexArgs(line[bracket:]) {
					if lo+k > hi {
						break
					}
					out[lo+k] = utf16be(dst)
				}
				continue
			}
			if len(args) < 3 {
				continue
			}
			base := hexRunes(args[2])
			if len(base) == 0 {
				continue
			}
			for code := lo; code <= hi; code++ {
				r := append([]rune{}, base...)
				r[len(r)-1] += rune(code - lo)
				out[code] = string(r)
			}
		}
	}
	return out
}

// cmapCodes is how many bytes a code takes in a CMap's code space ranges.
func cmapCodes(b []byte) int {
	text := string(b)
	i := strings.Index(text, "begincodespacerange")
	if i < 0 {
		return 0
	}
	end := strings.Index(text[i:], "endcodespacerange")
	if end < 0 {
		return 0
	}
	args := hexArgs(text[i : i+end])
	if len(args) == 0 || len(args[0]) == 0 {
		return 0
	}
	if len(args[0]) >= 2 {
		return 2
	}
	return 1
}

// hexArgs is the <…> strings of a CMap line.
func hexArgs(line string) [][]byte {
	var out [][]byte
	for i := 0; i < len(line); i++ {
		if line[i] != '<' {
			continue
		}
		end := strings.IndexByte(line[i:], '>')
		if end < 0 {
			break
		}
		if b, ok := hexBytes(line[i+1 : i+end]); ok {
			out = append(out, b)
		}
		i += end
	}
	return out
}

func hexBytes(s string) ([]byte, bool) {
	var out []byte
	hi := -1
	for i := 0; i < len(s); i++ {
		v, ok := hexVal(s[i])
		if !ok {
			continue
		}
		if hi < 0 {
			hi = v
			continue
		}
		out = append(out, byte(hi<<4|v))
		hi = -1
	}
	if hi >= 0 {
		out = append(out, byte(hi<<4))
	}
	return out, len(out) > 0
}

func hexInt(b []byte) int {
	n := 0
	for _, c := range b {
		n = n<<8 | int(c)
	}
	return n
}

// utf16be is a CMap destination string (UTF-16BE) as text.
func utf16be(b []byte) string {
	if len(b) < 2 {
		return ""
	}
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, uint16(b[i])<<8|uint16(b[i+1]))
	}
	return string(utf16.Decode(u))
}

// hexRunes is a CMap destination string as runes, for a bfrange sequence.
func hexRunes(b []byte) []rune {
	if len(b) < 2 {
		return nil
	}
	out := make([]rune, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		out = append(out, rune(uint16(b[i])<<8|uint16(b[i+1])))
	}
	return out
}

// ---------------- streams, dictionaries ----------------

// streamText decodes a stream's bytes by its filter: Flate (zlib, then raw
// deflate, with a PNG predictor when the file asks for one), ASCIIHex, or the
// bytes as they are (an uncompressed stream).
func streamText(o *pdfObj) []byte {
	if o == nil || len(o.raw) == 0 {
		return nil
	}
	// Never trim the raw bytes before decoding: a compressed stream's last byte
	// is routinely 0x0A or 0x0D, and dropping it makes the zlib reader fail.
	plain := bytes.TrimRight(o.raw, "\r\n")
	if bytes.Contains(o.dict, []byte("/ASCIIHexDecode")) {
		if b, _ := hexBytes(string(plain)); len(b) > 0 {
			return b
		}
	}
	var b []byte
	if bytes.Contains(o.dict, []byte("/FlateDecode")) {
		b = inflate(o.raw)
		if b == nil {
			b = inflate(plain)
		}
	} else if b = inflate(o.raw); b == nil && bytes.IndexByte(plain, 0) < 0 {
		b = plain
	}
	if b == nil {
		b = plain
	}
	if bytes.Contains(o.dict, []byte("/Predictor")) {
		b = unpredict(b, o.dict)
	}
	return b
}

// inflate is zlib, then raw deflate, then nothing.
func inflate(raw []byte) []byte {
	if r, err := zlib.NewReader(bytes.NewReader(raw)); err == nil {
		if b, err := io.ReadAll(r); err == nil {
			_ = r.Close()
			return b
		}
		_ = r.Close()
	}
	if b, err := io.ReadAll(flate.NewReader(bytes.NewReader(raw))); err == nil && len(b) > 0 {
		return b
	}
	return nil
}

// unpredict undoes a PNG predictor on an inflated stream (/Predictor 12), which
// some writers use for their content streams as well as for xref streams.
func unpredict(b []byte, dict []byte) []byte {
	columns := dictInt(dict, "/Columns")
	if columns <= 0 {
		columns = 1
	}
	colors := dictInt(dict, "/Colors")
	if colors <= 0 {
		colors = 1
	}
	bpc := dictInt(dict, "/BitsPerComponent")
	if bpc <= 0 {
		bpc = 8
	}
	rowLen := (columns*colors*bpc + 7) / 8
	if rowLen <= 0 || len(b) < rowLen+1 {
		return b
	}
	var out []byte
	prev := make([]byte, rowLen)
	for i := 0; i+1 <= len(b); i += rowLen + 1 {
		kind := b[i]
		row := append([]byte{}, b[i+1:min(i+1+rowLen, len(b))]...)
		for len(row) < rowLen {
			row = append(row, 0)
		}
		for j := 0; j < rowLen; j++ {
			left, up, upLeft := byte(0), prev[j], byte(0)
			if j > 0 {
				left = row[j-1]
				upLeft = prev[j-1]
			}
			switch kind {
			case 1:
				row[j] += left
			case 2:
				row[j] += up
			case 3:
				row[j] += byte((int(left) + int(up)) / 2)
			case 4:
				row[j] += paeth(left, up, upLeft)
			}
		}
		out = append(out, row...)
		prev = row
	}
	return out
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	if pa <= pb && pa <= pc {
		return a
	}
	if pb <= pc {
		return b
	}
	return c
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// subdict is the << … >> after a key in a resource dictionary ("/Font 12 0 R"
// gives that object's dictionary, which this doesn't follow).
func subdict(res []byte, key string) []byte {
	i := bytes.Index(res, []byte(key))
	if i < 0 {
		return nil
	}
	rest := bytes.TrimLeft(res[i+len(key):], " \r\n\t")
	if len(rest) == 0 || rest[0] != '<' {
		return nil
	}
	if end := skipDict(rest, 0); end > 0 && end <= len(rest) {
		return rest[:end]
	}
	return nil
}

// nameBefore is the /Name whose reference starts at ref in a dictionary
// ("/F1 12 0 R" gives "F1").
func nameBefore(dict []byte, ref string) string {
	i := bytes.Index(dict, []byte(ref))
	if i < 0 {
		return ""
	}
	j := i
	for j > 0 && space(dict[j-1]) {
		j--
	}
	k := j
	for k > 0 && dict[k-1] != '/' && !space(dict[k-1]) && dict[k-1] != '<' && dict[k-1] != '[' && dict[k-1] != '(' {
		k--
	}
	if k == 0 || dict[k-1] != '/' {
		return ""
	}
	return string(dict[k:j])
}

// refOf is the object number after a key ("/Resources 12 0 R" → 12).
func refOf(dict []byte, key string) int {
	i := 0
	if key != "" {
		j := bytes.Index(dict, []byte(key))
		if j < 0 {
			return 0
		}
		i = j + len(key)
	}
	rest := bytes.TrimLeft(dict[i:], " \r\n\t")
	if len(rest) == 0 || rest[0] < '0' || rest[0] > '9' {
		return 0
	}
	loc := refK.FindSubmatchIndex(rest)
	if loc == nil || loc[0] != 0 {
		return 0
	}
	n, _ := strconv.Atoi(string(rest[loc[2]:loc[3]]))
	return n
}

// forms maps a resource dictionary's /XObject Form names to their objects.
func (d *pdfDoc) forms(res []byte) map[string]int {
	out := map[string]int{}
	dict := d.resDict(res, "/XObject")
	if dict == nil {
		return out
	}
	for _, m := range refK.FindAllSubmatch(dict, -1) {
		name := nameBefore(dict, string(m[0]))
		if name == "" {
			continue
		}
		n, err := strconv.Atoi(string(m[1]))
		if err != nil {
			continue
		}
		if o := d.objs[n]; o != nil && bytes.Contains(o.dict, []byte("/Form")) {
			out[name] = n
		}
	}
	return out
}

// ---------------- strings, numbers, text ----------------

// literal reads a PDF string in parentheses, with its escapes, and returns its
// bytes and how many bytes it used.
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
				return string(b), i + 1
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
				return string(b), i + 1
			}
			b = append(b, ')')
		default:
			b = append(b, c[i])
		}
	}
	return string(b), len(c)
}

// hexString reads a PDF string in angle brackets (<48656c6c6f>) as bytes.
func hexString(c []byte) (string, int) {
	end := bytes.IndexByte(c, '>')
	if end < 0 {
		return "", len(c)
	}
	b, _ := hexBytes(string(c[1:end]))
	return string(b), end + 1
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

// latin1 is bytes as text, one rune per byte (PDF's default encoding).
func latin1(b []byte) string {
	var out strings.Builder
	for _, c := range b {
		out.WriteRune(rune(c))
	}
	return out.String()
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
