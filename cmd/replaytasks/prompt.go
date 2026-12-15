package main

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

// redaction keeps a word out of prompts: every whole-word match becomes With. A word written all in lower case
// matches in any case; any other word matches only as written, so a name that is also a common word in lower
// case is left alone where it is the common word.
type redaction struct {
	Word string
	re   *regexp.Regexp
	With string
}

// loadRedactions reads one word or phrase per line, optionally `word => replacement`. Blank lines and lines
// starting with # are ignored. The list lives outside the repo so the repo itself never names anyone.
func loadRedactions(file string) ([]redaction, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []redaction
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		word, with := line, "[name]"
		if i := strings.Index(line, "=>"); i >= 0 {
			word, with = strings.TrimSpace(line[:i]), strings.TrimSpace(line[i+2:])
		}
		if word == "" {
			continue
		}
		out = append(out, newRedaction(word, with))
	}
	return out, sc.Err()
}

func newRedaction(word, with string) redaction {
	flags := ""
	if word == strings.ToLower(word) {
		flags = "(?i)"
	}
	return redaction{Word: word, re: regexp.MustCompile(flags + `\b` + regexp.QuoteMeta(word) + `\b`), With: with}
}

var (
	fenceRe    = regexp.MustCompile("(?s)```.*?(```|$)")
	urlRe      = regexp.MustCompile(`\bhttps?://\S+`)
	emailRe    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	handleRe   = regexp.MustCompile(`(^|\s)@[A-Za-z0-9_.-]+`)
	spanRe     = regexp.MustCompile("`[^`\n]+`")
	trailerRe  = regexp.MustCompile(`(?i)^(co-authored-by|signed-off-by|reviewed-by|acked-by|change-id|cc|reported-by|tested-by):`)
	diffLineRe = regexp.MustCompile(`^(diff --git |index [0-9a-f]+\.\.|@@ |\+\+\+ |--- a/)`)
	spacesRe   = regexp.MustCompile(`[ \t]+`)
	blanksRe   = regexp.MustCompile(`\n{3,}`)
)

// codeSpan reports whether an inline `span` holds code (a statement or an expression) rather than a name.
func codeSpan(s string) bool {
	inner := strings.Trim(s, "`")
	return len(inner) > 60 || strings.ContainsAny(inner, "{};") || strings.Contains(inner, ":=") ||
		strings.Contains(inner, "func ") || strings.Contains(inner, "return ")
}

// cleanMessage turns a commit message into issue text: no code, no diff, no links, no addresses, no trailers,
// and every redacted word replaced.
func cleanMessage(s string, red []redaction) string {
	s = fenceRe.ReplaceAllString(s, "")
	var lines []string
	for _, line := range strings.Split(s, "\n") {
		t := strings.TrimSpace(line)
		if trailerRe.MatchString(t) || diffLineRe.MatchString(t) {
			continue
		}
		lines = append(lines, strings.TrimRight(line, " \t"))
	}
	s = strings.Join(lines, "\n")
	s = spanRe.ReplaceAllStringFunc(s, func(m string) string {
		if codeSpan(m) {
			return "[code]"
		}
		return m
	})
	s = urlRe.ReplaceAllString(s, "[link]")
	s = emailRe.ReplaceAllString(s, "")
	s = handleRe.ReplaceAllString(s, "$1")
	for _, r := range red {
		s = r.re.ReplaceAllString(s, r.With)
	}
	var out []string
	for _, line := range strings.Split(s, "\n") {
		out = append(out, strings.TrimRight(spacesRe.ReplaceAllString(line, " "), " "))
	}
	s = blanksRe.ReplaceAllString(strings.Join(out, "\n"), "\n\n")
	return strings.TrimSpace(s)
}

// buildPrompt writes the task as an issue to solve, from the commit's subject and body.
func buildPrompt(subject, body string, tests, pkgs []string, red []redaction) string {
	var b strings.Builder
	b.WriteString("Solve this issue in the Go repository in the current directory.\n\n")
	b.WriteString("## " + cleanMessage(subject, red) + "\n")
	if body = cleanMessage(body, red); body != "" {
		b.WriteString("\n" + body + "\n")
	}
	b.WriteString("\nChange the code, not the tests. These tests check the result and must pass: ")
	b.WriteString(strings.Join(tests, ", "))
	b.WriteString(" (in " + strings.Join(pkgs, ", ") + ").\n")
	return b.String()
}
