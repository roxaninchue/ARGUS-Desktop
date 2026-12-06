package main

import (
	"regexp"
	"strings"
)

// 0.24.2: a turn never ends on a reply the model didn't finish (Argus Desktop, 28 Nov 2026: "…Now the
// other half. Let me create the" was the whole answer). Both the classic loop (app.go) and the Cloud
// runs (the gateway, 0.9.45) go on from where the reply stopped, up to maxContinue times a turn.

const maxContinue = 2

// shrinkKeep is how many recent messages a request keeps after the model said it was too long:
// first a fold plus 12, then 6.
var shrinkKeep = []int{12, 6}

// continueNote is the one-step note for the model after a reply that stopped early.
const continueNote = "Your last reply stopped before it was finished. Continue exactly where you stopped, starting with the next character: no repetition, no preamble. If you were about to call a tool, call it now."

var (
	followTailRe = regexp.MustCompile(`(?s)<<.*?>>`)
	closedEndRe  = regexp.MustCompile("[.!?:;)\\]\"'`*_>»”’…]$")
	sentenceRe   = regexp.MustCompile(`[.!?:]\s+|\n+`)
	announceRe   = regexp.MustCompile(`(?i)^(ok(ay)?,?\s+)?(now,?\s+|next,?\s+|then,?\s+|first,?\s+)?(let me|let's|i'll|i will|i'm going to|i am going to|i'm now|going to)\b`)
)

// unfinishedAnnouncement is a reply that ends mid-sentence while announcing its next step: no closing
// punctuation, and its last sentence says what it is about to do. Same rule as the gateway's.
func unfinishedAnnouncement(text string) bool {
	t := strings.TrimRight(followTailRe.ReplaceAllString(text, ""), " \t\r\n")
	if t == "" || closedEndRe.MatchString(t) || strings.HasSuffix(t, "```") {
		return false
	}
	parts := sentenceRe.Split(t, -1)
	return announceRe.MatchString(strings.TrimSpace(parts[len(parts)-1]))
}

// pureContinueNote sends the model back after a reply that broke off. The reply has left the screen, so the model
// redoes the rest of the task and writes the whole answer, rather than continuing a fragment.
const pureContinueNote = "Your last reply broke off mid-sentence and was not shown to the user. Finish the task: call the tools you still need (edits, checks), then give the complete answer."

var (
	openEndRe     = regexp.MustCompile("(^|[\\s:(\\[])[\"'“‘(\\[`]$")
	danglingWords = map[string]bool{"the": true, "a": true, "an": true, "to": true, "and": true, "or": true, "of": true, "is": true, "are": true, "was": true, "says": true, "with": true, "for": true, "that": true, "because": true, "from": true, "in": true, "into": true, "but": true, "so": true, "which": true, "where": true, "when": true, "by": true}
	lastWordRe    = regexp.MustCompile(`([A-Za-z]+)$`)
)

// unfinishedReply is unfinishedAnnouncement, or a reply that plainly stops mid-sentence: it ends on an opening
// quote or bracket, or on a word a sentence cannot end with ("the", "to", "says").
func unfinishedReply(text string) bool {
	if unfinishedAnnouncement(text) {
		return true
	}
	t := strings.TrimRight(followTailRe.ReplaceAllString(text, ""), " \t\r\n")
	if t == "" || strings.HasSuffix(t, "```") {
		return false
	}
	if openEndRe.MatchString(t) {
		return true
	}
	if closedEndRe.MatchString(t) {
		return false
	}
	m := lastWordRe.FindStringSubmatch(t)
	return m != nil && danglingWords[strings.ToLower(m[1])]
}

func hasTool(names []string, want string) bool {
	for _, n := range names {
		if n == want {
			return true
		}
	}
	return false
}

// searchFirstNote sends the model to search instead of giving up.
const searchFirstNote = "Don't give up on it and don't ask the user: what you don't recognize is most likely newer than your training. Search the web now (web_search; several queries in one reply if there are several names), fetch_page the best sources, then answer the user's question from what you found. Only if the search finds nothing, say so and say what you searched."

// retractLast takes back the reply the model just gave (the user saw it stream): it leaves the chat's history and
// the chat view drops it ("retract"), so only the answer after the search stays.
func (a *App) retractLast(s *session, text string) {
	a.mu.Lock()
	if k := len(s.hist) - 1; k >= 0 && s.hist[k].Role == "assistant" && len(s.hist[k].ToolCalls) == 0 && s.hist[k].Content == text {
		s.hist = s.hist[:k]
	}
	a.mu.Unlock()
	a.temit(s, "retract", map[string]any{"text": text})
}

// contTrim drops what a continuation repeats of the reply it continues (0.27.2, live test 1 Dec
// 2026: "Kitwe now, not Ndola — gotKitwe now, not Ndola — got it…"). Models asked to "continue
// exactly where you stopped" often start the reply over. The first words of the continuation are
// held while they are still inside the earlier reply; then whatever it repeats is cut.
type contTrim struct {
	prev    string
	out     func(string)
	buf     strings.Builder
	decided bool
	cut     string // the repeated text that was dropped
}

const contHoldMax = 600

func newContTrim(prev string, out func(string)) *contTrim {
	return &contTrim{prev: prev, out: out, decided: strings.TrimSpace(prev) == ""}
}

func (c *contTrim) Write(t string) {
	if c.decided {
		c.out(t)
		return
	}
	c.buf.WriteString(t)
	b := c.buf.String()
	if len(b) < contHoldMax && strings.Contains(c.prev, b) {
		return // still repeating, or too early to tell
	}
	c.decide()
}

func (c *contTrim) decide() {
	c.decided = true
	b := c.buf.String()
	k := repeatLen(c.prev, b)
	c.cut = b[:k]
	if rest := b[k:]; rest != "" {
		c.out(rest)
	}
}

// Flush ends the hold when the stream is over.
func (c *contTrim) Flush() {
	if !c.decided {
		c.decide()
	}
}

// TrimResult cuts the same repeated start from the step's full text.
func (c *contTrim) TrimResult(text string) string {
	if c.cut != "" && strings.HasPrefix(text, c.cut) {
		return text[len(c.cut):]
	}
	return text
}

// repeatLen is how much of the start of next repeats prev: prev's whole text when next starts it
// over, or the longest end of prev that next starts with (8+ characters).
func repeatLen(prev, next string) int {
	if p := strings.TrimSpace(prev); p != "" && strings.HasPrefix(next, p) {
		return len(p) // started over and went on past it
	}
	if strings.HasPrefix(prev, next) {
		return len(next) // everything so far is the old start again
	}
	for k := min(len(prev), len(next)); k >= 8; k-- {
		if strings.HasSuffix(prev, next[:k]) {
			return k // repeated the last words before going on
		}
	}
	return 0
}
