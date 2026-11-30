package tools

// 0.26.2 (bake sale test, 2026-11-30): a page Argus wrote had `class` twice on one <section>.
// Browsers keep only the first, so that section's fade-in class was dropped and it never ran.
// After writing or editing an HTML page, file_write and file_edit now say so in their result,
// so the model fixes it in the same turn.

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	lintTagRe  = regexp.MustCompile(`(?s)<([a-zA-Z][a-zA-Z0-9-]*)(\s[^<>]*?)?/?>`)
	lintAttrRe = regexp.MustCompile(`([a-zA-Z_:@][a-zA-Z0-9_:.@-]*)(?:\s*=\s*(?:"[^"]*"|'[^']*'|[^\s"'=<>` + "`" + `]+))?`)
	lintSkipRe = regexp.MustCompile(`(?is)<(script|style|textarea|pre)\b[^>]*>.*?</(script|style|textarea|pre)>|<!--.*?-->`)
)

// htmlLint returns "" or a short note listing tags with the same attribute twice.
func htmlLint(path, src string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html", ".htm":
	default:
		return ""
	}
	issues := dupAttrs(src)
	if len(issues) == 0 {
		return ""
	}
	more := ""
	if len(issues) > 5 {
		more = fmt.Sprintf(" (and %d more)", len(issues)-5)
		issues = issues[:5]
	}
	return "\nWarning: an attribute appears twice on one tag, and the browser ignores the second one: " + strings.Join(issues, "; ") + more + ". Merge them (e.g. class=\"a b\") and write the file again."
}

// dupAttrs lists tags that carry the same attribute more than once, as `line N: <tag> has class twice`.
func dupAttrs(src string) []string {
	// Blank out scripts, styles and comments but keep line numbers.
	clean := lintSkipRe.ReplaceAllStringFunc(src, func(m string) string {
		return strings.Repeat("\n", strings.Count(m, "\n"))
	})
	var out []string
	for _, loc := range lintTagRe.FindAllStringSubmatchIndex(clean, -1) {
		if loc[4] < 0 {
			continue
		}
		attrs := clean[loc[4]:loc[5]]
		seen := map[string]int{}
		var dups []string
		for _, m := range lintAttrRe.FindAllStringSubmatch(attrs, -1) {
			n := strings.ToLower(m[1])
			seen[n]++
			if seen[n] == 2 {
				dups = append(dups, n)
			}
		}
		if len(dups) > 0 {
			line := strings.Count(clean[:loc[0]], "\n") + 1
			out = append(out, fmt.Sprintf("line %d: <%s> has %s twice", line, strings.ToLower(clean[loc[2]:loc[3]]), strings.Join(dups, ", ")))
		}
	}
	return out
}
