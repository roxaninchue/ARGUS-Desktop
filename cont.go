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

// 0.26.7 (Mark, 1 Dec 2026: "…straight copies)SkipLet me…", "…each real factache."): the reply after a
// continue note used to stream straight onto the cut text. Models seldom really continue: most start the
// answer over, and some write junk "next characters". A reply cut by the output limit still continues, but
// its first words are held until it is clear whether they carry on (joined, with a space at a sentence end)
// or start over (the cut text is taken back and the new reply stands alone). A reply cut any other way, or
// one that ended mid-announcement, is asked for again in full (redoNote) and the cut text is taken back.

// redoNote replaces continueNote when the cut text was taken back.
const redoNote = "Your last reply broke off and was discarded; the user doesn't see it. Give your whole reply again from the start. If you were about to call a tool, call it now."

// contJoinHold is how much of a continuation is held before deciding.
const contJoinHold = 48

// contJoin decides how a continuation meets the cut text it follows.
type contJoin struct {
	prev    string // the cut text already on screen
	head    strings.Builder
	decided bool
	restart bool
	emit    func(string)      // shows text
	retract func(prev string) // takes the cut text back
}

func (c *contJoin) write(t string) {
	if c.decided {
		c.emit(t)
		return
	}
	c.head.WriteString(t)
	h := c.head.String()
	if len(h) < contJoinHold && !strings.Contains(h, "\n") {
		return
	}
	c.decide()
}

// flush decides with whatever arrived (the step ended).
func (c *contJoin) flush() {
	if !c.decided {
		c.decide()
	}
}

func (c *contJoin) decide() {
	c.decided = true
	h := c.head.String()
	c.head.Reset()
	if strings.TrimSpace(h) == "" {
		c.emit(h)
		return
	}
	if startsOver(c.prev, h) {
		c.restart = true
		if c.retract != nil {
			c.retract(c.prev)
		}
		c.emit(strings.TrimLeft(h, " \t\r\n"))
		return
	}
	c.emit(joinSep(c.prev, h) + h)
}

var (
	sentEndRe  = regexp.MustCompile("[.!?:;)\\]\"'`*_”’…]\\s*$")
	wordHeadRe = regexp.MustCompile(`^[\p{L}\p{N}]`)
	capHeadRe  = regexp.MustCompile(`^\s*(\p{Lu}|[#>*|\-•]|\d+[.)]\s|` + "```" + `)`)
)

// joinSep is the space a continuation needs: one after a finished sentence, none mid-word.
func joinSep(prev, head string) string {
	if prev == "" || strings.HasSuffix(prev, " ") || strings.HasSuffix(prev, "\n") || !wordHeadRe.MatchString(head) {
		return ""
	}
	if sentEndRe.MatchString(prev) {
		return " "
	}
	return ""
}

// startsOver: the continuation repeats the cut text's opening, or opens like a new answer (a capital,
// a heading, a list or a table) right after an unfinished word or clause.
func startsOver(prev, head string) bool {
	p := strings.TrimSpace(prev)
	h := strings.TrimSpace(head)
	if p == "" || h == "" {
		return false
	}
	n := min(16, len(p), len(h))
	if n >= 8 && strings.EqualFold(p[:n], h[:n]) {
		return true
	}
	if !sentEndRe.MatchString(prev) && capHeadRe.MatchString(head) {
		// "…straight copies" + "Most of what's stored…" / "Skip…"
		return true
	}
	return false
}
