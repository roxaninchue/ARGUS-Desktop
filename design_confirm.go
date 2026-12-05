package main

// 0.26.3 retest (the owner, 2026-11-30): Argus listed "Cash at the table" and "Iced, one each" in
// its reply as things to confirm, but the page showed them as plain fact. The rule says
// anything the user didn't give is a visible [… confirm] placeholder on the page. After a
// turn, any phrase the reply names as needing confirmation that still sits unmarked in a
// page the turn wrote is marked there, "[Cash at the table: confirm]", before the version is
// saved, so the page and the reply agree.

import (
	"os"
	"regexp"
	"strings"
)

var (
	confirmWord  = regexp.MustCompile(`(?i)\b(confirm|double-check|check with|assum|invent|placeholder|not sure|guess)`)
	quotedPhrase = regexp.MustCompile("\"([^\"\\n]{3,80})\"|“([^”\\n]{3,80})”|`([^`\\n]{3,80})`")
	bulletLine   = regexp.MustCompile(`^\s*([-*•]|\d+[.)])\s+`)
	skipBlock    = regexp.MustCompile(`(?is)<(script|style|title|head)\b.*?</(script|style|title|head)>|<!--.*?-->`)
)

// confirmPhrases are the quoted phrases the reply says need confirming: quoted on a line that
// mentions confirming, or in the bullets under a line like "To confirm:".
func confirmPhrases(reply string) []string {
	var out []string
	under := false
	for _, line := range strings.Split(reply, "\n") {
		t := strings.TrimSpace(line)
		if t == "" {
			under = false
			continue
		}
		hit := confirmWord.MatchString(t)
		if hit && strings.HasSuffix(t, ":") {
			under = true
		} else if under && !bulletLine.MatchString(line) {
			under = false
		}
		if !hit && !under {
			continue
		}
		for _, m := range quotedPhrase.FindAllStringSubmatch(t, -1) {
			p := strings.TrimSpace(m[1] + m[2] + m[3])
			p = strings.TrimRight(p, ".,;:")
			if len(p) < 3 || strings.Contains(strings.ToLower(p), "confirm") || strings.ContainsAny(p, "<>/") {
				continue
			}
			if !containsStr(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

// markUnconfirmed marks each phrase where it appears as page text (not in tags, scripts,
// styles or the title), unless the page already has it as a placeholder. It returns the page
// and the phrases it marked.
func markUnconfirmed(html string, phrases []string) (string, []string) {
	var marked []string
	for _, p := range phrases {
		if alreadyMarked(html, p) {
			continue
		}
		var hits []int
		for from := 0; ; {
			at := textIndex(html[from:], p)
			if at < 0 {
				break
			}
			hits = append(hits, from+at)
			from += at + len(p)
		}
		if len(hits) == 0 {
			continue
		}
		for i := len(hits) - 1; i >= 0; i-- { // from the end, so earlier offsets stay right
			at := hits[i]
			html = html[:at] + "[" + p + ": confirm]" + html[at+len(p):]
		}
		marked = append(marked, p)
	}
	return html, marked
}

// alreadyMarked: the page has p as a placeholder ("[p: confirm]", "[p - confirm]", "[p, confirm]").
func alreadyMarked(html, p string) bool {
	low, lp := strings.ToLower(html), strings.ToLower(p)
	for i := 0; ; {
		j := strings.Index(low[i:], "["+lp)
		if j < 0 {
			return false
		}
		rest := low[i+j+1+len(lp):]
		if k := strings.Index(rest, "]"); k >= 0 && k < 20 && strings.Contains(rest[:k], "confirm") {
			return true
		}
		i += j + 1
	}
}

// textIndex finds p in the page's visible text: outside tags, and outside head, script,
// style and comments.
func textIndex(html, p string) int {
	blocked := make([]bool, len(html))
	for _, r := range skipBlock.FindAllStringIndex(html, -1) {
		for i := r[0]; i < r[1]; i++ {
			blocked[i] = true
		}
	}
	inTag := false
	for i := 0; i < len(html); i++ {
		switch html[i] {
		case '<':
			inTag = true
			continue
		case '>':
			inTag = false
			continue
		}
		if inTag || blocked[i] {
			continue
		}
		if strings.HasPrefix(html[i:], p) {
			end := i + len(p)
			ok := true
			for j := i; j < end; j++ {
				if blocked[j] || html[j] == '<' || html[j] == '>' {
					ok = false
					break
				}
			}
			if ok {
				return i
			}
		}
	}
	return -1
}

// markTurnConfirms applies markUnconfirmed to the pages a turn wrote, using its reply. A
// phrase the user wrote themselves (in ask) is theirs and is never marked.
func markTurnConfirms(reply, ask string, changed []string) []string {
	var ph []string
	low := strings.ToLower(ask)
	for _, p := range confirmPhrases(reply) {
		if !strings.Contains(low, strings.ToLower(p)) {
			ph = append(ph, p)
		}
	}
	if len(ph) == 0 {
		return nil
	}
	var all []string
	for _, f := range changed {
		if !isPage(f) || strings.HasSuffix(strings.ToLower(f), ".svg") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil || len(b) > 2<<20 {
			continue
		}
		out, m := markUnconfirmed(string(b), ph)
		if len(m) == 0 {
			continue
		}
		if st, err := os.Stat(f); err == nil {
			if os.WriteFile(f, []byte(out), st.Mode().Perm()) == nil {
				all = append(all, m...)
			}
		}
	}
	return all
}
