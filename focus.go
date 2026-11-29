package main

import (
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// 0.24.3: the newest message is the task. A request left unfinished earlier (an error, Stop, a cut
// reply, a Cloud run that couldn't finish) is not picked up on its own. Live 29 Nov 2026: after a
// coffee-site build broke off on "couldn't reach Argus Cloud", "Please use your desktop and open
// github.com" got two more index.html writes for the coffee site and nothing else.
// Argus does what the newest message asks, and only then offers, in one line, to finish the old one.
// [Continue] (or the user saying so) is the only thing that resumes it.

// focusLine is the standing rule in the system prompt (stable part, so prompt caches keep hitting).
const focusLine = "- The user's newest message is the task. If an earlier request was left unfinished (an error, Stop, a cut-off reply), do NOT resume it on your own: no tool calls, files or commands for it. Do exactly what the newest message asks; when that is done, offer the unfinished one in one short line, once. Only a [Continue] message or the user asking for it resumes it.\n"

// focusTurns is how many earlier turns are looked at for an unfinished request.
const focusTurns = 6

// unfinishedEarlier returns the ask of the most recent earlier request that never got a finished
// reply, when the newest message is a new request (not [Continue]). "" when there is none.
func unfinishedEarlier(hist []llm.Message) string {
	var starts []int // real user messages, oldest first
	for i, m := range hist {
		if m.Role == "user" && !isAgentResult(m) && !strings.HasPrefix(m.Content, "[Autopilot]") {
			starts = append(starts, i)
		}
	}
	if len(starts) < 2 {
		return ""
	}
	newest := starts[len(starts)-1]
	if strings.HasPrefix(hist[newest].Content, continueTag) {
		return ""
	}
	from := 0
	if len(starts)-1 > focusTurns {
		from = len(starts) - 1 - focusTurns
	}
	pending := ""
	for k := from; k < len(starts)-1; k++ {
		u, end := starts[k], starts[k+1]
		done := turnFinished(hist[u+1 : end])
		if strings.HasPrefix(hist[u].Content, continueTag) {
			if done {
				pending = "" // the Continue finished it
			}
			continue
		}
		if !done {
			pending = askOf(hist[u].Content)
		}
	}
	return pending
}

// turnFinished: the turn's last word is a complete answer from Argus (not a tool call, not a
// reply cut off or stopped, not a "Couldn't finish" final).
func turnFinished(turn []llm.Message) bool {
	for i := len(turn) - 1; i >= 0; i-- {
		m := turn[i]
		if m.Role != "assistant" {
			return false // ended on a tool result (stopped or errored mid-work) or no reply at all
		}
		if len(m.ToolCalls) > 0 {
			return false
		}
		t := strings.TrimSpace(m.Content)
		if t == "" || t == "…" {
			continue // an empty bubble: look at what came before it
		}
		switch {
		case strings.HasSuffix(t, "(cut off here)"),
			strings.HasSuffix(t, strings.TrimSpace(bgrun.CutLine)),
			strings.HasPrefix(t, "Couldn't finish"),
			unfinishedAnnouncement(t):
			return false
		}
		return true
	}
	return false
}

// askOf is the request as one short line for the note.
func askOf(content string) string {
	t := strings.TrimSpace(firstLine(stripAttached(content)))
	t = strings.TrimPrefix(t, "[Design edit] ")
	if r := []rune(t); len(r) > 120 {
		t = string(r[:119]) + "…"
	}
	return t
}

// focusNote is the per-turn reminder that goes at the end of the system prompt.
func focusNote(hist []llm.Message) string {
	ask := unfinishedEarlier(hist)
	if ask == "" {
		return ""
	}
	return "\nCURRENT TASK\nAn earlier request was left unfinished: \"" + ask + "\". It is NOT the current task. Do only what the user's newest message asks, with no steps for the earlier request. When the newest request is done, end with one short line offering to finish the earlier one (skip it if you already offered and the user didn't take it up).\n"
}
