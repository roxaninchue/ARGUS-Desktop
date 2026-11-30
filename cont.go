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

// 0.24.5: a reply that gives up on something the model doesn't know ("I don't know either of those", "aren't models
// I can place", "want me to search the web?") when it could have searched. Live 29 Nov 2026 on Muse Spark 1.3:
// "Which is the stronger model: Muse Spark 1.3 or Muse Wonder?" got "I don't know either of those… Want me to
// search the web?", and "How does Wonder do against Claude Fable" got "there's no model by that name I know of".
var (
	unknownRe = regexp.MustCompile(`(?i)\b(i (do not|don'?t) (know|recognize|recognise)\b|i'?m not (familiar|aware)|i (can'?t|cannot|couldn'?t) (place|tell what|identify|find any|verify)|(aren'?t|isn'?t|not) (a |an )?(models?|products?|names?|things?|something|anything|ones?) (that )?i (can )?(know|recognize|recognise|place|have)|no (\w+ )?(model|product|release|thing|one) (by|with|named|called) (that|this) name|(don'?t|do not) have (any )?(info|information|data|details) (on|about)|(after|beyond|past) my (training|knowledge)|my (training|knowledge) (data |cutoff )?(doesn'?t|does not|ends|stops)|i (can|could) search the web|want me to (search|look (it|them|that|this|those) up)|should i (search|look (it|them|that|this|those) up)|shall i (search|look (it|them|that|this|those) up))`)
)

// gaveUpUnknown is a reply that says the model doesn't know something, or offers to search instead of searching.
func gaveUpUnknown(text string) bool {
	t := followTailRe.ReplaceAllString(text, "")
	if len(t) > 1800 { // a long answer that mentions it once is an answer
		t = t[:1800]
	}
	return unknownRe.MatchString(t)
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
