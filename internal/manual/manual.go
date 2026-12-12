// Package manual is Argus's user guide, built into the app so Argus can look up how it works instead of searching
// the user's files (the owner, 2026-12-12: asked about itself, Argus read toolcheck.json for a minute). The pages are
// plain Markdown under pages/, written for users: no service addresses, tokens or internal plans. A page is split
// into sections at "## "; Search ranks sections by the query's words, and the host can add live pages (the chat's
// tools) with Extra.
package manual

import (
	"embed"
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode"
)

//go:embed pages/*.md
var files embed.FS

// Page is one guide page: an id (its file name without the number and .md), a title, a one-line summary and sections.
type Page struct {
	ID       string
	Title    string
	Summary  string
	Sections []Section
}

// Section is one "## " part of a page.
type Section struct {
	Heading string
	Body    string
}

var pages = load()

func load() []Page {
	ents, err := files.ReadDir("pages")
	if err != nil {
		return nil
	}
	var out []Page
	for _, e := range ents {
		b, err := files.ReadFile(path.Join("pages", e.Name()))
		if err != nil {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".md")
		if i := strings.IndexByte(id, '-'); i > 0 && strings.Trim(id[:i], "0123456789") == "" {
			id = id[i+1:]
		}
		out = append(out, Parse(id, string(b)))
	}
	sort.SliceStable(out, func(i, j int) bool { return false }) // ReadDir is already in file-name order
	return out
}

// Parse reads one page: "# Title", an optional summary line, then "## " sections.
func Parse(id, md string) Page {
	p := Page{ID: id}
	var cur *Section
	var pre []string
	for _, ln := range strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(ln, "# ") && p.Title == "":
			p.Title = strings.TrimSpace(ln[2:])
		case strings.HasPrefix(ln, "## "):
			p.Sections = append(p.Sections, Section{Heading: strings.TrimSpace(ln[3:])})
			cur = &p.Sections[len(p.Sections)-1]
		case cur != nil:
			cur.Body += ln + "\n"
		default:
			pre = append(pre, ln)
		}
	}
	for i := range p.Sections {
		p.Sections[i].Body = strings.TrimSpace(p.Sections[i].Body)
	}
	p.Summary = strings.TrimSpace(strings.Join(pre, " "))
	if p.Title == "" {
		p.Title = id
	}
	return p
}

// Pages is the built-in guide followed by extra (live) pages.
func Pages(extra ...Page) []Page { return append(append([]Page{}, pages...), extra...) }

// Index lists every page: id, title and summary, one per line.
func Index(extra ...Page) string {
	var b strings.Builder
	for _, p := range Pages(extra...) {
		fmt.Fprintf(&b, "- %s: %s", p.ID, p.Title)
		if p.Summary != "" {
			b.WriteString(". " + p.Summary)
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Find is one page by id or title (case-insensitive), whole.
func Find(name string, extra ...Page) (string, bool) {
	n := norm(name)
	for _, p := range Pages(extra...) {
		if norm(p.ID) == n || norm(p.Title) == n {
			return render(p), true
		}
	}
	return "", false
}

func render(p Page) string {
	var b strings.Builder
	b.WriteString("# " + p.Title + "\n")
	if p.Summary != "" {
		b.WriteString(p.Summary + "\n")
	}
	for _, s := range p.Sections {
		b.WriteString("\n## " + s.Heading + "\n" + s.Body + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// Search returns the best sections for query, at most max, as "Page › Section" blocks, or "" when nothing matches.
// A word in a heading counts three times one in the body; a page title counts twice.
func Search(query string, max int, extra ...Page) string {
	words := terms(query)
	if len(words) == 0 {
		return ""
	}
	type hit struct {
		p     Page
		s     Section
		score int
		order int
	}
	var hits []hit
	n := 0
	for _, p := range Pages(extra...) {
		title := terms(p.Title + " " + p.ID)
		for _, s := range p.Sections {
			n++
			head, body := terms(s.Heading), terms(s.Body)
			sc, matched := 0, 0
			for _, w := range words {
				c := 3*count(head, w) + 2*count(title, w) + count(body, w)
				if c > 0 {
					matched++
				}
				sc += c
			}
			if sc == 0 {
				continue
			}
			sc += 4 * matched // sections that match more of the words win over one word repeated
			hits = append(hits, hit{p, s, sc, n})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].order < hits[j].order
	})
	if max <= 0 {
		max = 3
	}
	if len(hits) > max {
		hits = hits[:max]
	}
	var b strings.Builder
	for i, h := range hits {
		if i > 0 {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "## %s › %s (page %s)\n%s", h.p.Title, h.s.Heading, h.p.ID, h.s.Body)
	}
	return b.String()
}

var stop = map[string]bool{"a": true, "an": true, "the": true, "and": true, "or": true, "to": true, "of": true, "in": true, "on": true, "is": true, "it": true, "i": true, "my": true, "me": true, "do": true, "does": true, "how": true, "can": true, "what": true, "where": true, "why": true, "for": true, "with": true, "argus": true, "you": true, "your": true, "be": true, "are": true}

func terms(s string) []string {
	f := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	out := f[:0]
	for _, w := range f {
		if !stop[w] && len(w) > 1 {
			out = append(out, stem(w))
		}
	}
	return out
}

// stem drops a plural or -ing/-ed ending, enough that "tabs" finds "tab" and "closing" finds "close".
func stem(w string) string {
	for _, suf := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(suf)+2 && strings.HasSuffix(w, suf) {
			w = strings.TrimSuffix(w, suf)
			break
		}
	}
	return strings.TrimSuffix(w, "e")
}

func count(ws []string, w string) int {
	n := 0
	for _, x := range ws {
		if x == w {
			n++
		}
	}
	return n
}

func norm(s string) string { return strings.Join(terms(s), " ") }
