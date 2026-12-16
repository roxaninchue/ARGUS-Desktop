package main

// Proof of work (plan step 4, the owner 2026-12-04: "work much smarter with proof of its work"). Two facts on every reply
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

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// receiptItem is one tool call as it happened.
type receiptItem struct {
	Tool    string  `json:"tool"`
	On      string  `json:"on,omitempty"` // what it was called on: the command, the file, the query, the page
	Outcome string  `json:"outcome"`      // "exit 0", "wrote 12 lines", "not run", "stopped", "job 3 running", …
	OK      bool    `json:"ok"`           // ran and didn't fail
	Seconds float64 `json:"seconds"`
	Digest  string  `json:"digest,omitempty"` // the result's SHA-256, first 16 bytes (pure_receipt_sign.go)
	At      int64   `json:"at,omitempty"`     // when it finished, Unix milliseconds
	Sig     string  `json:"sig,omitempty"`    // this computer's signature over the fields above
	ran     bool    // ran at all (not "Not run", not stopped before it started)
	alias   string  // a bot's tool: the Argus tool it does the job of (bots_pure.go), for the claim check
}

// k is the tool the claim check reads: the Argus tool a bot's tool matches, else the tool itself.
func (it receiptItem) k() string {
	if it.alias != "" {
		return it.alias
	}
	return it.Tool
}

const receiptOnMax = 90

// receiptFor reads one call and its result.
func receiptFor(c llm.ToolCall, res string, took time.Duration) receiptItem {
	it := receiptItem{Tool: c.Function.Name, On: receiptOn(c), Seconds: float64(took.Milliseconds()) / 1000, Digest: resultDigest(res), At: time.Now().UnixMilli()}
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
	writes   = map[string]bool{pureWriteName: true, pureEditName: true, pureShellName: true, pureCodeName: true, pureGitName: true, pureDocWriteName: true, pureDocEditName: true}
	webTools = map[string]bool{pureWebName: true, pureFetchName: true, pureBOpenName: true, pureBReadName: true, pureBAPIName: true}
)

func isBrowser(n string) bool { return strings.HasPrefix(n, "browser_") }

const iSaid = `(?i)\b(?:i(?:['’]ve| have| just| also)?|we(?:['’]ve| have)?)\s+(?:now\s+|just\s+|already\s+|successfully\s+|also\s+)?`

var claimKinds = []claimKind{
	{"memory", regexp.MustCompile(iSaid + `(?:saved|stored|noted|added)\b[^.\n]{0,40}\b(?:memory|remember)` + `|(?i)\bi(?:['’]ll| will) remember\b|(?i)\bgot it\W{1,4}(?:saved|noted)\b|(?i)\bnoted for (?:next time|later|the future|future|this and future)|(?i)\bi(?:['’]ve| have) (?:forgotten|removed)\b[^.\n]{0,30}\bmemory`),
		func(it receiptItem) bool { return it.k() == pureRememberName || it.k() == pureForgetName }},
	{"tests pass", regexp.MustCompile(`(?i)\b(?:all\s+)?(?:\d+\s+)?(?:the\s+)?tests?\s+(?:now\s+)?(?:pass(?:ed|es)?|are passing|succeed(?:ed)?|(?:are|is) green)\b|\bbuild (?:succeeded|passes|passed|is green)\b`),
		func(it receiptItem) bool { return runs[it.k()] && it.OK }},
	{"ran", regexp.MustCompile(iSaid + `(?:ran|run|executed|tested|built|compiled|launched|started|installed)\b`),
		func(it receiptItem) bool { return runs[it.k()] || it.k() == pureStatusName }},
	{"pushed", regexp.MustCompile(iSaid + `(?:committed|pushed|cloned)\b|\bhas been (?:committed|pushed)\b`),
		func(it receiptItem) bool { return it.k() == pureGitName || it.k() == pureShellName }},
	{"changed a file", regexp.MustCompile(iSaid + `(?:created|wrote|written|updated|edited|modified|changed|deleted|removed|renamed|moved|copied|fixed|saved)\b|\b(?:has|have) been (?:successfully )?(?:created|saved|written|updated|deleted|removed|fixed)\b`),
		func(it receiptItem) bool {
			return writes[it.k()] || it.k() == pureRememberName || it.k() == pureForgetName || isBrowser(it.k())
		}},
	{"looked it up", regexp.MustCompile(iSaid + `(?:searched|looked (?:it )?up|checked (?:the )?(?:web|site|page|docs)|browsed|visited|fetched|read (?:the )?(?:page|article|site|docs))\b`),
		func(it receiptItem) bool {
			return webTools[it.k()] || isBrowser(it.k()) || it.k() == pureSearchName || it.k() == pureReadName || it.k() == pureListName || it.k() == pureDocReadName
		}},
	{"opened", regexp.MustCompile(iSaid + `opened\b`),
		func(it receiptItem) bool {
			// open_view opens a view or a design: "I've opened the Bots view" is backed by it (Dec 2026).
			return isBrowser(it.k()) || it.k() == pureReadName || it.k() == pureShellName || it.k() == pureDocReadName || it.k() == pureViewName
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
	if f := unrunFigure(plain, items); f != "" {
		out = append(out, f)
	}
	return out
}

// figureRe is a worked-out figure: a number with a thousands comma, two or more decimals, or five or more digits
// ("$10,070.47", "672.54", "48271"). Years and small counts don't match.
var figureRe = regexp.MustCompile(`\$?\b\d{1,3}(?:,\d{3})+(?:\.\d+)?\b|\$?\b\d+\.\d{2,}\b|\b\d{5,}\b`)

// unrunFigure flags a figure in the reply when the turn tried to compute it and nothing ran: run_code or run_shell was
// called, every such call was declined or stopped, and none ran. 5 Dec 2026 (real-task eval, every card declined):
// after "Not run: the user declined this code" Nemotron 3 Ultra answered "$10,070.47" (right: $10,048.31) and
// "$672.54" (right: $792.54) as if the code had run.
func unrunFigure(text string, items []receiptItem) string {
	tried := false
	for _, it := range items {
		if it.k() == pureCodeName || it.k() == pureShellName {
			if it.ran {
				return ""
			}
			tried = true
		}
	}
	if !tried {
		return ""
	}
	if m := figureRe.FindString(text); m != "" {
		return fmt.Sprintf("%q: worked out by hand; the code to compute it didn't run this turn", m)
	}
	return ""
}

// workedRe marks a reply that shows working: an operator, a formula, or words for working a figure out.
// 6 Dec 2026 (the owner): a bare "**" was read as an exponent, so any reply with Markdown bold counted as working,
// and a price quoted from a search ("$0.04/min") sent the reply back. Only "2**8"-style powers count now.
var workedRe = regexp.MustCompile(`(?i)[×÷^≈]|\d\s*\*\*\s*\(?\d|\d\s*[+*/×]\s*\(?\d|=\s*\$?\d|\b(?:calculat|comput|formula|works? out|compound|interest rate|per cent|percent|squared|sqrt)`)

// handFigure returns the last worked-out figure in a final reply when the turn ran no code (run_code or run_shell)
// and no message or tool result in the chat shows the figure: arithmetic done by eye. "" when there is none.
// 5 Dec 2026 (real-task eval, Nemotron 3 Ultra): asked what $5,000 at 7% compounded monthly is after 10 years, the
// model made no call and answered "$10,066.58" (right: $10,048.31), with run_code sent.
func handFigure(text string, items []receiptItem, hist []llm.Message) string {
	for _, it := range items {
		if (it.k() == pureCodeName || it.k() == pureShellName) && it.ran {
			return ""
		}
	}
	plain := fenceRe.ReplaceAllString(text, " ")
	plain = quoteRe.ReplaceAllString(plain, " ")
	if !workedRe.MatchString(plain) {
		return ""
	}
	var seen strings.Builder
	for _, m := range hist {
		if m.Role != "assistant" {
			seen.WriteString(m.Content)
			seen.WriteString("\n")
		}
	}
	src := strings.ReplaceAll(seen.String(), ",", "")
	figs := figureRe.FindAllString(plain, -1)
	for i := len(figs) - 1; i >= 0; i-- { // the last one: the answer comes after the working
		bare := strings.TrimPrefix(strings.ReplaceAll(figs[i], ",", ""), "$")
		if !strings.Contains(src, bare) {
			return figs[i]
		}
	}
	return ""
}

// handFigureLine is the fact the model gets back with its reply (a line from the app, not from the user).
func handFigureLine(f string) string {
	return "[" + brand.NAME + " check, not from the user] Your reply gives " + f + ", worked out by hand: no code ran this turn and no result shows it. " +
		"Compute it with " + pureCodeName + " and answer from what it prints. If it is a known or quoted fact rather than a calculation, " +
		"send the same reply again, word for word. The user never sees this check: never mention it, answer it or defend the figure."
}

// keepsFigure: the reply after a hand-figure check ran no code and still gives the same figure, so the model is
// standing by it (a quoted price, a known fact). The app then keeps the first reply as the user saw it, instead of
// the model's answer to the check ("That pricing I quoted is from provider pages … the answer stands").
func keepsFigure(f, reply string, items []receiptItem) bool {
	for _, it := range items {
		if (it.k() == pureCodeName || it.k() == pureShellName) && it.ran {
			return false
		}
	}
	bare := func(x string) string { return strings.TrimPrefix(strings.ReplaceAll(x, ",", ""), "$") }
	return strings.Contains(strings.ReplaceAll(reply, ",", ""), bare(f))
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
			if it.ran && runs[it.k()] && !it.OK {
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

// receiptHas reports whether the turn called one of these tools, run or not (a declined card counts: the user
// answered it).
func receiptHas(items []receiptItem, names ...string) bool {
	for _, it := range items {
		for _, n := range names {
			if it.Tool == n || it.alias == n {
				return true
			}
		}
	}
	return false
}

// memoryAskRe matches an explicit ask to keep something: "remember that …", "please remember: …", "note that …",
// "keep in mind …", "from now on …". A question ("do you remember …?") isn't one.
var memoryAskRe = regexp.MustCompile(`(?is)^\s*(?:please\s+|ok(?:ay)?[,.]?\s+|also[,.]?\s+)?(?:remember|note|keep in mind|don['’]t forget|for future reference)(?:\s+that)?\s*[:,-]?\s+(.{3,300}?)\s*[.!]?\s*$|^\s*from now on[,:]?\s+(.{3,300}?)\s*[.!]?\s*$`)

// memoryAsk is the line to keep when the message asks to keep something, written about the user ("I prefer tabs
// over spaces" → "The user prefers tabs over spaces."), or "" when it doesn't ask.
func memoryAsk(msg string) string {
	msg = strings.TrimSpace(msg)
	if msg == "" || strings.HasSuffix(msg, "?") {
		return ""
	}
	m := memoryAskRe.FindStringSubmatch(msg)
	if m == nil {
		return ""
	}
	line := strings.TrimSpace(m[1] + m[2])
	if line == "" {
		return ""
	}
	for _, r := range [][2]string{{"I'm ", "The user is "}, {"I am ", "The user is "}, {"I’m ", "The user is "}, {"I prefer ", "The user prefers "}, {"I like ", "The user likes "},
		{"I use ", "The user uses "}, {"I want ", "The user wants "}, {"I live ", "The user lives "}, {"I work ", "The user works "}, {"I have ", "The user has "},
		{"I ", "The user "}, {"my ", "The user's "}, {"My ", "The user's "}} {
		if strings.HasPrefix(line, r[0]) {
			line = r[1] + line[len(r[0]):]
			break
		}
	}
	line = strings.ToUpper(line[:1]) + line[1:]
	if !strings.HasSuffix(line, ".") {
		line += "."
	}
	return line
}

// appRememberCall is the remember call the app makes for an explicit ask the model left unsaved.
func appRememberCall(line string) llm.ToolCall {
	args, _ := json.Marshal(map[string]string{"text": line, "kind": appRememberKind(line), "source": "user"})
	c := llm.ToolCall{ID: "app-remember", Type: "function"}
	c.Function.Name = pureRememberName
	c.Function.Arguments = string(args)
	return c
}

// appRememberKind is "preference" for a line about what the user prefers or wants, else "fact".
func appRememberKind(line string) string {
	if preferRe.MatchString(line) {
		return "preference"
	}
	return "fact"
}

var preferRe = regexp.MustCompile(`(?i)\b(prefers?|likes?|wants?|rather)\b`)
