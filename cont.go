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
