package dockit

import (
	"regexp"
	"strconv"
	"strings"
)

// The writers take their content as Markdown, the one format every model writes well. This is the subset they render:
// headings (# to ######), paragraphs, bullet and numbered lists (nested by indent), fenced code blocks, pipe tables,
// block quotes, horizontal rules, and inline **bold**, *italic*, `code` and [links](url).

// BlockKind is what a block of Markdown is.
type BlockKind int

const (
	BlockPara BlockKind = iota
	BlockHeading
	BlockList
	BlockCode
	BlockTable
	BlockQuote
	BlockRule
)

// Span is a run of text with one style.
type Span struct {
	Text   string
	Bold   bool
	Italic bool
	Code   bool
}

// ListItem is one item of a list: its text, its depth (0 at the left margin) and whether it is numbered.
type ListItem struct {
	Spans   []Span
	Depth   int
	Ordered bool
	Number  int // the number it shows, for a numbered item
}

// Block is one block of a document.
type Block struct {
	Kind   BlockKind
	Level  int    // a heading's level, 1 to 6
	Spans  []Span // a paragraph's, heading's or quote's text
	Items  []ListItem
	Lines  []string // a code block's lines, as written
	Rows   [][][]Span
	Header bool // a table whose first row is its header
}

var (
	headingRe = regexp.MustCompile(`^(#{1,6})[ \t]+(.*?)[ \t]*#*[ \t]*$`)
	bulletRe  = regexp.MustCompile(`^([ \t]*)([-*+])[ \t]+(.*)$`)
	orderedRe = regexp.MustCompile(`^([ \t]*)(\d{1,9})[.)][ \t]+(.*)$`)
	ruleRe    = regexp.MustCompile(`^[ \t]{0,3}((\*[ \t]*){3,}|(-[ \t]*){3,}|(_[ \t]*){3,})$`)
	fenceRe   = regexp.MustCompile("^[ \t]{0,3}(```+|~~~+)")
	tableSep  = regexp.MustCompile(`^[ \t]*\|?[ \t]*:?-{1,}:?[ \t]*(\|[ \t]*:?-{1,}:?[ \t]*)*\|?[ \t]*$`)
)

// ParseMarkdown splits Markdown into blocks.
func ParseMarkdown(src string) []Block {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")
	lines := strings.Split(src, "\n")
	var out []Block
	var para []string
	flush := func() {
		if len(para) > 0 {
			out = append(out, Block{Kind: BlockPara, Spans: ParseInline(strings.Join(para, " "))})
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trim := strings.TrimSpace(line)
		switch {
		case trim == "":
			flush()
		case fenceRe.MatchString(line):
			flush()
			fence := fenceRe.FindStringSubmatch(line)[1]
			var code []string
			i++
			for ; i < len(lines); i++ {
				t := strings.TrimSpace(lines[i])
				if strings.HasPrefix(t, fence[:3]) && strings.Trim(t, fence[:1]) == "" && len(t) >= len(fence) {
					break
				}
				code = append(code, strings.TrimRight(lines[i], " \t"))
			}
			out = append(out, Block{Kind: BlockCode, Lines: code})
		case headingRe.MatchString(line) && !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t"):
			flush()
			m := headingRe.FindStringSubmatch(line)
			out = append(out, Block{Kind: BlockHeading, Level: len(m[1]), Spans: ParseInline(m[2])})
		case ruleRe.MatchString(line):
			flush()
			out = append(out, Block{Kind: BlockRule})
		case strings.HasPrefix(trim, ">"):
			flush()
			var q []string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">"); i++ {
				q = append(q, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
			}
			i--
			out = append(out, Block{Kind: BlockQuote, Spans: ParseInline(strings.Join(q, " "))})
		case strings.Contains(trim, "|") && i+1 < len(lines) && tableSep.MatchString(lines[i+1]) && strings.Contains(lines[i+1], "-"):
			flush()
			rows := [][][]Span{tableCells(line)}
			i += 2
			for ; i < len(lines) && strings.Contains(lines[i], "|") && strings.TrimSpace(lines[i]) != ""; i++ {
				rows = append(rows, tableCells(lines[i]))
			}
			i--
			out = append(out, Block{Kind: BlockTable, Rows: rows, Header: true})
		case bulletRe.MatchString(line) || orderedRe.MatchString(line):
			flush()
			var items []ListItem
			var indents []int // the indent of each depth seen so far
			for ; i < len(lines); i++ {
				l := lines[i]
				var ind, num int
				var text string
				ordered := false
				if m := bulletRe.FindStringSubmatch(l); m != nil && !ruleRe.MatchString(l) {
					ind, text = indentWidth(m[1]), m[3]
				} else if m := orderedRe.FindStringSubmatch(l); m != nil {
					ind, text, ordered = indentWidth(m[1]), m[3], true
					num, _ = strconv.Atoi(m[2])
				} else if strings.TrimSpace(l) != "" && len(items) > 0 && indentWidth(leading(l)) > 0 {
					// a continuation line of the item above
					last := &items[len(items)-1]
					last.Spans = append(last.Spans, Span{Text: " "})
					last.Spans = append(last.Spans, ParseInline(strings.TrimSpace(l))...)
					continue
				} else {
					break
				}
				depth := 0
				for depth < len(indents) && ind > indents[depth] {
					depth++
				}
				if depth == len(indents) {
					indents = append(indents, ind)
				} else {
					indents = indents[:depth+1]
					indents[depth] = min(indents[depth], ind)
				}
				if depth > 0 && len(items) > 0 && depth > items[len(items)-1].Depth+1 {
					depth = items[len(items)-1].Depth + 1
				}
				if len(items) == 0 {
					depth = 0
				}
				items = append(items, ListItem{Spans: ParseInline(text), Depth: depth, Ordered: ordered, Number: num})
			}
			i--
			out = append(out, Block{Kind: BlockList, Items: items})
		default:
			para = append(para, trim)
		}
	}
	flush()
	return out
}

func leading(s string) string { return s[:len(s)-len(strings.TrimLeft(s, " \t"))] }

func indentWidth(s string) int {
	n := 0
	for _, r := range s {
		if r == '\t' {
			n += 4
		} else {
			n++
		}
	}
	return n
}

// tableCells splits one pipe-table row into its cells. A pipe escaped as \| stays in the cell.
func tableCells(line string) [][]Span {
	t := strings.TrimSpace(line)
	t = strings.TrimPrefix(t, "|")
	if strings.HasSuffix(t, "|") && !strings.HasSuffix(t, `\|`) {
		t = t[:len(t)-1]
	}
	var cells [][]Span
	var cur strings.Builder
	for i := 0; i < len(t); i++ {
		switch {
		case t[i] == '\\' && i+1 < len(t) && t[i+1] == '|':
			cur.WriteByte('|')
			i++
		case t[i] == '|':
			cells = append(cells, ParseInline(strings.TrimSpace(cur.String())))
			cur.Reset()
		default:
			cur.WriteByte(t[i])
		}
	}
	return append(cells, ParseInline(strings.TrimSpace(cur.String())))
}

// ParseInline reads **bold**, __bold__, *italic*, _italic_, `code`, [text](url) and backslash escapes.
// An underscore inside a word (snake_case) is a letter, not emphasis.
func ParseInline(s string) []Span {
	var out []Span
	var cur strings.Builder
	bold, italic := false, false
	emit := func() {
		if cur.Len() > 0 {
			out = append(out, Span{Text: cur.String(), Bold: bold, Italic: italic})
			cur.Reset()
		}
	}
	rs := []rune(s)
	alnum := func(i int) bool {
		if i < 0 || i >= len(rs) {
			return false
		}
		r := rs[i]
		return r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127
	}
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\\' && i+1 < len(rs) && strings.ContainsRune("\\`*_{}[]()#+-.!|>~", rs[i+1]):
			cur.WriteRune(rs[i+1])
			i++
		case r == '`':
			j := i + 1
			for j < len(rs) && rs[j] != '`' {
				j++
			}
			if j >= len(rs) {
				cur.WriteRune(r)
				continue
			}
			emit()
			out = append(out, Span{Text: string(rs[i+1 : j]), Bold: bold, Italic: italic, Code: true})
			i = j
		case r == '[':
			// [text](url)
			end := indexRune(rs, i+1, ']')
			if end > 0 && end+1 < len(rs) && rs[end+1] == '(' {
				if close := indexRune(rs, end+2, ')'); close > 0 {
					text := string(rs[i+1 : end])
					url := strings.TrimSpace(string(rs[end+2 : close]))
					emit()
					for _, sp := range ParseInline(text) {
						sp.Bold, sp.Italic = sp.Bold || bold, sp.Italic || italic
						out = append(out, sp)
					}
					if url != "" && url != text && !strings.HasPrefix(url, "#") {
						cur.WriteString(" (" + url + ")")
					}
					i = close
					continue
				}
			}
			cur.WriteRune(r)
		case (r == '*' || r == '_') && i+1 < len(rs) && rs[i+1] == r:
			if r == '_' && (alnum(i-1) && alnum(i+2)) {
				cur.WriteString("__")
				i++
				continue
			}
			if !bold && !hasCloser(rs, i+2, string([]rune{r, r})) {
				cur.WriteString(string([]rune{r, r}))
				i++
				continue
			}
			emit()
			bold = !bold
			i++
		case r == '*' || r == '_':
			if r == '_' && alnum(i-1) && alnum(i+1) {
				cur.WriteRune(r)
				continue
			}
			if !italic && (i+1 >= len(rs) || rs[i+1] == ' ' || !hasCloser(rs, i+1, string(r))) {
				cur.WriteRune(r)
				continue
			}
			emit()
			italic = !italic
		default:
			cur.WriteRune(r)
		}
	}
	emit()
	return mergeSpans(out)
}

func indexRune(rs []rune, from int, r rune) int {
	for j := from; j < len(rs); j++ {
		if rs[j] == r {
			return j
		}
	}
	return -1
}

// hasCloser is whether the marker appears again after from (so an opening marker has something to close it).
func hasCloser(rs []rune, from int, marker string) bool {
	return from < len(rs) && strings.Contains(string(rs[from:]), marker)
}

func mergeSpans(in []Span) []Span {
	var out []Span
	for _, s := range in {
		if s.Text == "" {
			continue
		}
		if n := len(out); n > 0 && out[n-1].Bold == s.Bold && out[n-1].Italic == s.Italic && out[n-1].Code == s.Code {
			out[n-1].Text += s.Text
			continue
		}
		out = append(out, s)
	}
	return out
}

// PlainText is the spans' text with no styling.
func PlainText(sp []Span) string {
	var b strings.Builder
	for _, s := range sp {
		b.WriteString(s.Text)
	}
	return b.String()
}
