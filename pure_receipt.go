package main

// Proof of work (plan step 4, Finn 2026-12-04: "work much smarter with proof of its work"). Two facts on every reply
// of a turn that had tools:
//
//   - The receipt: each tool call the turn made, what it was called on, how it came out (exit code, file written,
//     not run, stopped) and how long it took. Built from the calls themselves, never from the reply's words.
//   - The claim check: each thing the reply says it did ("I ran the tests", "I've updated main.go", "all tests
//     pass", "saved to memory") is matched against the receipt. A claim with no call behind it is listed on screen
//     as unproven. 0.31.0 tagged only a reply whose turn ran nothing; this catches "I edited the file" on a turn
//     that only read it.
//
// Both are shown with the reply and logged in tool-usage.jsonl. Neither is sent to the model: it is a fact for the
// user, not a prompt rule (docs/PURE-MODELS.md).

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// receiptItem is one tool call as it happened.
type receiptItem struct {
	Tool    string  `json:"tool"`
	On      string  `json:"on,omitempty"` // what it was called on: the command, the file, the query, the page
	Outcome string  `json:"outcome"`      // "exit 0", "wrote 12 lines", "not run", "stopped", "job 3 running", …
	OK      bool    `json:"ok"`           // ran and didn't fail
	Seconds float64 `json:"seconds"`
	ran     bool    // ran at all (not "Not run", not stopped before it started)
}

const receiptOnMax = 90

// receiptFor reads one call and its result.
func receiptFor(c llm.ToolCall, res string, took time.Duration) receiptItem {
	it := receiptItem{Tool: c.Function.Name, On: receiptOn(c), Seconds: float64(took.Milliseconds()) / 1000}
	first := strings.TrimSpace(res)
	if i := strings.IndexByte(first, '\n'); i >= 0 {
		first = first[:i]
	}
	switch {
	case strings.HasPrefix(res, "Stopped by the user"):
		it.Outcome = "stopped"
	case pureNotRun(res):
		it.Outcome = "not run"
	default:
		it.ran = true
		it.OK = true
		if m := exitRe.FindStringSubmatch(first); m != nil {
			it.Outcome = "exit " + m[1]
			it.OK = m[1] == "0"
		} else if m := jobRe.FindStringSubmatch(first); m != nil {
			it.Outcome = "job " + m[1] + " running"
		} else if strings.HasPrefix(first, "Wrote ") || strings.HasPrefix(first, "Edited ") {
			it.Outcome = strings.ToLower(first[:1]) + first[1:]
		} else if m := codeRe.FindStringSubmatch(first); m != nil {
			it.Outcome = "exited " + m[1]
			it.OK = m[1] == "0"
		} else if m := httpRe.FindStringSubmatch(first); m != nil {
			it.Outcome = "HTTP " + m[1]
			it.OK = m[1] < "400"
		} else {
			it.Outcome = "done"
		}
	}
	if len(it.Outcome) > 80 {
		it.Outcome = it.Outcome[:77] + "…"
	}
	return it
}

var (
	exitRe = regexp.MustCompile(`^exit (-?\d+)\b`)
	jobRe  = regexp.MustCompile(`^Job (\d+) started`)
	codeRe = regexp.MustCompile(`exited with code (-?\d+)`)
	httpRe = regexp.MustCompile(`^HTTP (\d{3})\b`)
)

// receiptOn is the one argument that says what a call was on.
func receiptOn(c llm.ToolCall) string {
	var m map[string]any
	_ = json.Unmarshal([]byte(c.Function.Arguments), &m)
	pick := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := m[k]; ok {
				if s := strings.TrimSpace(fmt.Sprint(v)); s != "" && s != "<nil>" {
					return s
				}
			}
		}
		return ""
	}
	on := ""
	switch c.Function.Name {
	case pureGitName:
		on = "git " + pick("args")
	case pureCodeName:
		on = pick("language")
		if on == "" {
			on = "snippet"
		} else {
			on += " snippet"
		}
	case pureRememberName, pureForgetName:
		on = pick("text", "id", "source")
	case pureBClickName, pureBTypeName:
		if r := pick("ref"); r != "" {
			on = "element " + r
		}
	default:
		on = pick("command", "path", "file_path", "query", "pattern", "url", "name", "id")
	}
	on = strings.Join(strings.Fields(on), " ")
	if r := []rune(on); len(r) > receiptOnMax {
		on = string(r[:receiptOnMax-1]) + "…"
	}
	return on
}

// receiptLine is the one-line summary shown under a reply: "4 tools · 3.2s · exit 0 · wrote 12 lines to main.go".
func receiptLine(items []receiptItem) string {
	if len(items) == 0 {
		return ""
	}
	total := 0.0
	failed, notRun := 0, 0
	for _, it := range items {
		total += it.Seconds
		if !it.ran {
			notRun++
		} else if !it.OK {
			failed++
		}
	}
	parts := []string{fmt.Sprintf("%d tool call%s", len(items), plural(len(items))), fmt.Sprintf("%.1fs", total)}
	if failed > 0 {
		parts = append(parts, fmt.Sprintf("%d failed", failed))
	}
	if notRun > 0 {
		parts = append(parts, fmt.Sprintf("%d not run", notRun))
	}
	return strings.Join(parts, " · ")
}

// ---------------- the claim check ----------------

// A claim kind and the calls that can back it. A call backs a claim only when it ran.
type claimKind struct {
	name string
	re   *regexp.Regexp
	by   func(it receiptItem) bool
}

var (
	runs     = map[string]bool{pureShellName: true, pureCodeName: true, pureGitName: true, pureInputName: true, pureInstallName: true}
	writes   = map[string]bool{pureWriteName: true, pureEditName: true, pureShellName: true, pureCodeName: true, pureGitName: true}
	webTools = map[string]bool{pureWebName: true, pureFetchName: true, pureBOpenName: true, pureBReadName: true, pureBAPIName: true}
)

func isBrowser(n string) bool { return strings.HasPrefix(n, "browser_") }

const iSaid = `(?i)\b(?:i(?:['’]ve| have| just| also)?|we(?:['’]ve| have)?)\s+(?:now\s+|just\s+|already\s+|successfully\s+|also\s+)?`

var claimKinds = []claimKind{
	{"memory", regexp.MustCompile(iSaid + `(?:saved|stored|noted|added)\b[^.\n]{0,40}\b(?:memory|remember)` + `|(?i)\bi(?:['’]ll| will) remember\b|(?i)\bi(?:['’]ve| have) (?:forgotten|removed)\b[^.\n]{0,30}\bmemory`),
		func(it receiptItem) bool { return it.Tool == pureRememberName || it.Tool == pureForgetName }},
	{"tests pass", regexp.MustCompile(`(?i)\b(?:all\s+)?(?:\d+\s+)?(?:the\s+)?tests?\s+(?:now\s+)?(?:pass(?:ed|es)?|are passing|succeed(?:ed)?|(?:are|is) green)\b|\bbuild (?:succeeded|passes|passed|is green)\b`),
		func(it receiptItem) bool { return runs[it.Tool] && it.OK }},
	{"ran", regexp.MustCompile(iSaid + `(?:ran|run|executed|tested|built|compiled|launched|started|installed)\b`),
		func(it receiptItem) bool { return runs[it.Tool] || it.Tool == pureStatusName }},
	{"pushed", regexp.MustCompile(iSaid + `(?:committed|pushed|cloned)\b|\bhas been (?:committed|pushed)\b`),
		func(it receiptItem) bool { return it.Tool == pureGitName || it.Tool == pureShellName }},
	{"changed a file", regexp.MustCompile(iSaid + `(?:created|wrote|written|updated|edited|modified|changed|deleted|removed|renamed|moved|copied|fixed|saved)\b|\b(?:has|have) been (?:successfully )?(?:created|saved|written|updated|deleted|removed|fixed)\b`),
		func(it receiptItem) bool {
			return writes[it.Tool] || it.Tool == pureRememberName || it.Tool == pureForgetName || isBrowser(it.Tool)
		}},
	{"looked it up", regexp.MustCompile(iSaid + `(?:searched|looked (?:it )?up|checked (?:the )?(?:web|site|page|docs)|browsed|visited|fetched|read (?:the )?(?:page|article|site|docs))\b`),
		func(it receiptItem) bool {
			return webTools[it.Tool] || isBrowser(it.Tool) || it.Tool == pureSearchName || it.Tool == pureReadName || it.Tool == pureListName
		}},
	{"opened", regexp.MustCompile(iSaid + `opened\b`),
		func(it receiptItem) bool {
			return isBrowser(it.Tool) || it.Tool == pureReadName || it.Tool == pureShellName
		}},
}

// unproven returns each claim in the reply that no call of the turn backs: the words, and what was missing.
// Quoted or fenced text is skipped (a reply quoting a log isn't claiming it).
func unproven(text string, items []receiptItem) []string {
	plain := fenceRe.ReplaceAllString(text, " ")
	plain = quoteRe.ReplaceAllString(plain, " ")
	var out []string
	seen := map[string]bool{}
	for _, k := range claimKinds {
		loc := k.re.FindStringIndex(plain)
		if loc == nil {
			continue
		}
		backed := false
		for _, it := range items {
			if it.ran && k.by(it) {
				backed = true
				break
			}
		}
		if backed {
			continue
		}
		words := strings.TrimSpace(plain[loc[0]:loc[1]])
		key := strings.ToLower(words)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, fmt.Sprintf("%q: %s", words, claimMissing(k.name, items)))
	}
	return out
}

var (
	fenceRe = regexp.MustCompile("(?s)```.*?```")
	quoteRe = regexp.MustCompile(`(?m)^>.*$`)
)

func claimMissing(kind string, items []receiptItem) string {
	ranAny := false
	for _, it := range items {
		if it.ran {
			ranAny = true
		}
	}
	switch kind {
	case "tests pass":
		for _, it := range items {
			if it.ran && runs[it.Tool] && !it.OK {
				return "the last command this turn failed (" + it.Outcome + ")"
			}
		}
		return "no command with exit 0 ran this turn"
	case "memory":
		return "nothing was saved to memory this turn"
	case "pushed":
		return "no git command ran this turn"
	case "changed a file":
		return "no file was written this turn"
	case "looked it up":
		return "nothing was searched or read this turn"
	}
	if !ranAny {
		return "no tool ran this turn"
	}
	return "no command ran this turn"
}
