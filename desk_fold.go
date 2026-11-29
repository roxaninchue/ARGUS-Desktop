package main

// Older page and desktop views shrink to one line in what the model is sent (0.24.3).
//
// Live 29 Nov 2026: a desktop task ran 25 steps, each request carried every earlier result in full
// (~16.6k tokens in), and the wait between actions grew with every step. Only the newest views say
// what's on the screen now; the older ones only matter for what was done. So each request keeps the
// last deskKeepFull results of distro_desktop / distro_browser whole and folds the rest to their
// first line ("OK (1.2s) · Clicked [4]"). The chat itself keeps every result: this is per request.

import (
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const deskKeepFull = 2

var deskFoldTools = map[string]bool{"distro_desktop": true, "distro_browser": true, "browser": true}

func foldDeskResults(hist []llm.Message) []llm.Message {
	names := map[string]string{}
	for _, m := range hist {
		for _, c := range m.ToolCalls {
			names[c.ID] = c.Function.Name
		}
	}
	isDesk := func(m llm.Message) bool {
		if m.Role != "tool" {
			return false
		}
		n := m.Name
		if n == "" {
			n = names[m.ToolCallID]
		}
		return deskFoldTools[n]
	}
	seen, fold := 0, false
	for i := len(hist) - 1; i >= 0; i-- {
		if isDesk(hist[i]) {
			if seen++; seen > deskKeepFull {
				fold = true
				break
			}
		}
	}
	if !fold {
		return hist
	}
	out := make([]llm.Message, len(hist))
	copy(out, hist)
	seen = 0
	for i := len(out) - 1; i >= 0; i-- {
		if !isDesk(out[i]) {
			continue
		}
		if seen++; seen <= deskKeepFull {
			continue
		}
		out[i].Content = deskFoldLine(out[i].Content)
	}
	return out
}

// deskFoldLine keeps what was done (the first line, and a "Did:" line when there is one) and drops
// what the screen or page showed then.
func deskFoldLine(s string) string {
	lines := strings.SplitN(s, "\n", 3)
	keep := strings.TrimSpace(lines[0])
	if len(lines) > 1 {
		if l := strings.TrimSpace(lines[1]); strings.HasPrefix(l, "Page: ") || strings.HasPrefix(l, "BLOCKED") || strings.HasPrefix(l, "Step ") {
			keep += " · " + l
		}
	}
	if strings.Contains(s, "\nBLOCKED:") && !strings.Contains(keep, "BLOCKED") {
		keep += " · BLOCKED (the site refused the browser)"
	}
	if len(keep) > 240 {
		keep = keep[:240] + "…"
	}
	if keep == strings.TrimSpace(s) {
		return keep
	}
	return keep + " [older view folded: the newest results show the screen now]"
}
