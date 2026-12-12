// Package cloudai is the desktop's client for the Argus gateway: the signed-in account's standing,
// plan, usage and weather, the plain lines for its errors, and the task hint and turn headers.
// Until 0.30 it also routed every model call through the gateway (Argus Cloud mode); that path and
// its Direct lane, live model list and failover were removed with the mode.
package cloudai

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Model is the gateway's "pick for me" model; the task hint does the real choosing.
const Model = "blaze-auto"

// Tasks the gateway knows.
var Tasks = []string{"chat", "quick", "code", "vision", "long", "agent"}

// LongChars is about 12k tokens, the gateway's own "long" cut-off (gateway/src/router.ts LONG_CHARS).
const LongChars = 48_000

// MaxTries per request: the first + two quiet retries.
const MaxTries = 3

// The lines a person sees. Same words as the phone.
const (
	SignedOut   = "Sign in to your " + brand.NAME + " account and I'm ready to go."
	Expired     = "Your " + brand.NAME + " sign-in has expired. Sign in again and I'll carry on."
	Unreachable = "I couldn't reach " + brand.NAME + " Cloud just now. Check your internet connection, then Retry."
	Busy        = brand.NAME + " Cloud is busy right now. Retry in a moment."
	Waitlisted  = "You're on the " + brand.NAME + " waiting list. You'll get access as soon as you're approved."
	Rejected    = "Your " + brand.NAME + " account doesn't have access to " + brand.NAME + " AI. If you think this is a mistake, contact the " + brand.NAME + " team."
	Allowance   = "You've used today's free messages. They come back tomorrow."
	EmptyFailed = "The AI came back without an answer, a few times in a row. Retry and I'll ask again."
)

// Error is an Argus Cloud failure: Line is what the chat shows, Raw is the gateway's own text (details).
type Error struct {
	Line       string
	Code       int
	RetryAfter int
	Raw        string
}

// Access is the waiting-list line for a gateway 403 (by error code, or a line already made plain), else "".
func Access(code int, text string) string {
	if code != 403 {
		return ""
	}
	t := strings.ToLower(text)
	switch {
	case strings.Contains(t, "access_rejected") || strings.Contains(t, "doesn't have access to argus"):
		return Rejected
	case strings.Contains(t, "waitlisted") || strings.Contains(t, "waiting list"):
		return Waitlisted
	}
	return ""
}

var codeCue = regexp.MustCompile("(?i)(```|\\b(code|coding|function|bug|stack ?trace|compile|kotlin|python|javascript|typescript|java|rust|golang|sql|regex|script|refactor|debug)\\b)")

func lastUserText(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i].Content
		}
	}
	return ""
}

func userImages(msgs []llm.Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			n := 0
			for _, a := range msgs[i].Attach {
				if a.Kind == "image" {
					n++
				}
			}
			return n
		}
	}
	return 0
}

// TaskOf is the gateway task for a request whose wire messages are raw:
// vision > long > agent (tools) > code > quick (lite) > chat.
func TaskOf(raw []byte, lastUser string, hasTools, lite bool) string {
	switch {
	case hasImagePart(raw):
		return "vision"
	case len(raw) > LongChars:
		return "long"
	case hasTools:
		return "agent"
	case codeCue.MatchString(lastUser):
		return "code"
	case lite:
		return "quick"
	}
	return "chat"
}

func hasImagePart(raw []byte) bool {
	var arr []struct {
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &arr) != nil {
		return false
	}
	for _, m := range arr {
		var parts []struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(m.Content, &parts) != nil {
			continue
		}
		for _, p := range parts {
			if p.Type == "image_url" {
				return true
			}
		}
	}
	return false
}

// Task is the task hint for one request. quickCall marks the small background calls
// (titles, learning, summaries: mobile's liteTurn); for a plain chat turn without tools
// the phone's adaptive think budget decides whether it is "quick".
func Task(msgs []llm.Message, tools []llm.Tool, quickCall bool) string {
	raw := llm.Wire(msgs, true, false)
	last := lastUserText(msgs)
	lite := quickCall || (len(tools) == 0 && Level(last, userImages(msgs)) == Quick)
	return TaskOf(raw, last, len(tools) > 0, lite)
}

// ---------------- retry policy ----------------

var goneCues = []string{"not found", "model_not_found", "no longer available", "decommissioned", "unknown model",
	"invalid model", "doesn't offer that model", "isn't available", "paid_model", "paid-only"}

// Gone: the model went away or was refused; the gateway re-routes on the next try.
func Gone(t string) bool {
	t = strings.ToLower(t)
	for _, c := range goneCues {
		if strings.Contains(t, c) {
			return true
		}
	}
	return false
}

func allowance(t string) bool {
	t = strings.ToLower(t)
	return strings.Contains(t, "allowance") || strings.Contains(t, "quota_exceeded")
}

// Friendly is the one line a person sees when every try failed: no model names, no settings.
func Friendly(code int, text string) string {
	if a := Access(code, text); a != "" {
		return a
	}
	switch {
	case code == 401 || code == 403:
		return Expired
	case code == 429 && allowance(text):
		return Allowance
	case code == 429 || (code >= 500 && code <= 599) || Gone(text) || code == 404:
		return Busy
	}
	return Unreachable
}

// ---------------- empty replies (EmptyReply.kt) ----------------

var ()
