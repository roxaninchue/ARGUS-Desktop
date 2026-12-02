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
		msgs := pureHistory(s.hist)
		a.mu.Unlock()
		if shrink > 0 {
			msgs = llm.Shrink(msgs, shrinkKeep[min(shrink, len(shrinkKeep))-1])
		}
		if len(msgs) == 0 {
			return
		}
		a.temit(s, "thinking", 0)
		var partial strings.Builder
		start, ttft := time.Now(), time.Duration(0)
		r, err := completeTurn(ctx, a.cfg, msgs, nil, llm.Opts{
			OnText: func(t string) {
				if ttft == 0 {
					ttft = time.Since(start)
				}
				partial.WriteString(t)
				a.temit(s, "delta", t)
			},
			OnStatus:      func(t string) { a.temit(s, "status", t) },
			PlainFallback: true,
		})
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
		a.mu.Unlock()
		done := map[string]any{"route": r.Route, "note": r.Note, "keyless": r.Keyless, "seconds": time.Since(start).Seconds()}
		if r.Truncated() {
			done["cut"] = true // offer Continue
		}
		a.temit(s, "done", done)
		return
	}
}
