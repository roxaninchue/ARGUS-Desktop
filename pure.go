package main

// 0.29.0 Pure model replies (Finn, 2 Dec 2026): "Strip everything Argus in gateway and in app … Start now by removing
// all tools and leaving only the model replies." With pureChat on, a chat turn sends the conversation as the user and
// the model wrote it (user and assistant messages, nothing else) and shows the model's reply as it streams. No system
// prompt, no persona, no tools, no topic notes or memory lines, no retries that send the model back with an order,
// no rewriting of the reply, no memory or skill passes after the turn. The plan for what comes back, and in which
// order, is docs/PURE-MODELS.md.

import (
	"context"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureChat switches the main chat to plain model replies. Tests of the full agent loop switch it off (pure_test.go).
var pureChat = true

// pureHistory is what the model reads: the user's messages (with the files they attached) and the model's own
// earlier replies, in order. Tool calls, tool results, system text and the app's ack bubbles are left out; two
// messages in a row from the same side are joined so every provider accepts the list.
func pureHistory(h []llm.Message) []llm.Message {
	out := make([]llm.Message, 0, len(h))
	for _, m := range dropAcks(h) {
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		if m.Role == "user" && isAgentResult(m) {
			continue
		}
		if m.Role == "assistant" && len(m.ToolCalls) > 0 {
			// 0.30.1: the narration of a step that called a tool ("Let me write it.", "Reading it back…") is left
			// out with its call. Kept alone, the old turns read as the model doing work with nothing in between,
			// and the model copied it: "All four checks pass. The game is ready at ~/Projects/snake-game"
			// with no tool behind it (live, 2 Dec 2026). Each old turn keeps its final answer.
			continue
		}
		c := m.Content
		if m.Role == "user" && strings.HasPrefix(c, continueTag) {
			continue // the old loop's own "[Continue]" message, not the user's words
		}
		if strings.TrimSpace(c) == "" && len(m.Attach) == 0 {
			continue // a tool-call-only step of the old loop
		}
		if n := len(out); n > 0 && out[n-1].Role == m.Role {
			out[n-1].Content = strings.TrimSpace(out[n-1].Content + "\n\n" + c)
			out[n-1].Attach = append(out[n-1].Attach, m.Attach...)
			continue
		}
		out = append(out, llm.Message{Role: m.Role, Content: c, Attach: m.Attach})
	}
	// A list that starts with the model's words (an older chat window) starts at the first user message.
	for len(out) > 0 && out[0].Role != "user" {
		out = out[1:]
	}
	return out
}

// runPure is one chat turn in pure mode: one model call, its streamed reply, saved as the answer.
func (a *App) runPure(ctx context.Context, s *session, tr *turnTrace) {
	for shrink := 0; ; shrink++ {
		a.mu.Lock()
		from := s.ctxFrom // /clear: the model's context starts there (it was sent the whole chat before 0.30.1)
		if from < 0 || from > len(s.hist) {
			from = 0
		}
		msgs := pureHistory(s.hist[from:])
		a.mu.Unlock()
		if shrink > 0 {
			msgs = llm.Shrink(msgs, shrinkKeep[min(shrink, len(shrinkKeep))-1])
		}
		if len(msgs) == 0 {
			return
		}
		a.mu.Lock()
		pin := s.pin
		a.mu.Unlock()
		turn := cloudai.TurnFrom(ctx)
		turn.Seed(pin)
		msgs = pureSystem(msgs, time.Now())
		a.temit(s, "thinking", 0)
		var partial strings.Builder
		start, ttft := time.Now(), time.Duration(0)
		cctx, stopCall := context.WithCancel(ctx)
		loop := "" // the repeated tail, once the reply starts looping
		r, err := completeTurn(cctx, a.cfg, msgs, nil, llm.Opts{
			OnText: func(t string) {
				if loop != "" {
					return
				}
				if ttft == 0 {
					ttft = time.Since(start)
				}
				partial.WriteString(t)
				a.temit(s, "delta", t)
				if cut := runawayTail(partial.String()); cut > 0 {
					all := partial.String()
					loop = all[len(all)-cut:]
					stopCall()
				}
			},
			OnStatus:      func(t string) { a.temit(s, "status", t) },
			PlainFallback: true,
		})
		stopCall()
		if loop != "" && ctx.Err() == nil {
			// 0.29.1: the model got stuck repeating itself. The repeats leave the screen and the reply keeps what came
			// before them.
			a.temit(s, "retract", map[string]any{"text": loop})
			all := partial.String()
			r, err = &llm.Result{Text: strings.TrimRight(all[:len(all)-len(loop)], " \t\r\n"), Note: loopNote}, nil
		}
		tr.step(1, r, err, time.Since(start), ttft, 0, len(msgs))
		if err != nil && llm.TooLarge(err) && shrink < len(shrinkKeep) && partial.Len() == 0 && ctx.Err() == nil {
			continue // the chat outgrew the model's context: keep fewer older turns and ask again
		}
		if err != nil {
			kept := a.keepPartial(s, partial.String())
			if ctx.Err() != nil {
				a.temit(s, "stopped", map[string]any{"resumable": kept})
			} else {
				e := turnError(err)
				e["partial"] = kept
				a.temit(s, "error", e)
			}
			return
		}
		a.temit(s, "route", map[string]any{"route": r.Route, "note": r.Note, "keyless": r.Keyless})
		a.emitTokens(s, r, msgs)
		text := r.Text
		if strings.TrimSpace(text) == "" {
			text = partial.String()
		}
		if strings.TrimSpace(text) == "" {
			a.temit(s, "error", map[string]any{"message": "The model sent back an empty reply.", "kind": "model", "empty": true, "partial": false})
			return
		}
		a.mu.Lock()
		s.hist = append(s.hist, llm.Message{Role: "assistant", Content: text})
		if l := turn.Last(); l != "" {
			s.pin = l // the model that answered keeps the chat (a fallback that answered takes over)
		}
		a.mu.Unlock()
		done := map[string]any{"route": r.Route, "note": r.Note, "keyless": r.Keyless, "seconds": time.Since(start).Seconds()}
		if r.Truncated() {
			done["cut"] = true // offer Continue
		}
		a.temit(s, "done", done)
		return
	}
}

// loopNote is the note on a reply that was cut because it kept repeating itself.
const loopNote = "Stopped a reply that kept repeating itself"

// pureSystem puts the one system line before the conversation: the app's name, that the chat has no tools (0.30.1),
// then the current date and time. All three are facts, not instructions. The date (0.29.1): without it every model guessed the year from its training
// data ("the 2026 World Cup hasn't happened yet", live test 2 Dec 2026). The name (0.29.2): without it a new chat
// asked "what's your name" answered with the provider's identity ("I'm GLM, trained by Z.ai"). It names no person,
// provider or model, and says nothing about tone, length or refusals (docs/PURE-MODELS.md).
func pureSystem(msgs []llm.Message, now time.Time) []llm.Message {
	line := pureIdentity + " " + pureNoTools + " Current date and time: " + now.Format("Monday, 2 January 2006, 15:04 MST (UTC-07:00)") + "."
	return append([]llm.Message{{Role: "system", Content: line}}, msgs...)
}

// pureNoTools (0.30.1) says what the chat can't do, as a fact. Pure mode sends no tools, and models built to work as
// agents wrote their steps anyway ("Let me write it… Reading it back… All four checks pass") and claimed a file
// that was never written (live, 2 Dec 2026). It forbids nothing and asks nothing; it says what is there.
const pureNoTools = "No tools are connected in this chat: you can't run commands, read or write files, open websites or see the user's screen."

// pureIdentity is the identity sentence that leads the system line.
const pureIdentity = "You are " + brand.NAME + ", an AI assistant in the " + brand.NAME + " app."

// runawayTail is the length of a looping tail at the end of s (0 when s isn't looping): a block of 1 to 200
// characters repeated back to back over at least loopMinRun characters and loopMinReps times. A model that starts
// one of these never stops by itself ("\n   \t   " for thousands of characters, live test 2 Dec 2026).
func runawayTail(s string) int {
	if len(s) < loopMinRun {
		return 0
	}
	for p := 1; p <= 200; p++ {
		n := 0
		for i := len(s) - 1; i >= p && s[i] == s[i-p]; i-- {
			n++
		}
		run := n + p
		if run >= loopMinRun && run/p >= loopMinReps {
			return run - p // keep one copy of the block
		}
	}
	return 0
}

const (
	loopMinRun  = 1200
	loopMinReps = 12
)
