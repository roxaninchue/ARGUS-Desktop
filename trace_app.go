package main

// "What happened" for each reply (v0.19.7): which model and service answered each step, the
// tools it called and how long each took, time to first word, errors, and the turn id that
// matches the gateway's logs (X-Blaze-Turn). Built while the turn runs, sent as one "trace"
// event when it ends, and shown only when the user opens it under the reply.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

type traceStep struct {
	N        int     `json:"n"`
	Route    string  `json:"route,omitempty"`
	Provider string  `json:"provider,omitempty"`
	Model    string  `json:"model,omitempty"`
	Seconds  float64 `json:"seconds"`
	TTFTms   int64   `json:"ttft_ms,omitempty"` // first streamed word, measured here
	Finish   string  `json:"finish,omitempty"`
	In       int     `json:"tokens_in,omitempty"`
	Out      int     `json:"tokens_out,omitempty"`
	Tools    int     `json:"tools_offered"`
	Messages int     `json:"messages"`
	// What the request was made of, in estimated tokens (bytes / 4): the system line, the chat so far and the tool
	// list. The 2026-12-15 recording had 12k input tokens on a mail check and couldn't say where they went (item 12).
	SystemTok  int    `json:"system_tokens,omitempty"`
	HistoryTok int    `json:"history_tokens,omitempty"`
	ToolsTok   int    `json:"tools_tokens,omitempty"`
	Note       string `json:"note,omitempty"`
	Error      string `json:"error,omitempty"`
}

type traceTool struct {
	Step    int     `json:"step"`
	Name    string  `json:"name"`
	Seconds float64 `json:"seconds"`
	Error   string  `json:"error,omitempty"`
	Blocked bool    `json:"blocked,omitempty"`
}

type turnTrace struct {
	mu   sync.Mutex
	Turn string `json:"turn"`
	// Weights is the ID of the harness settings this turn ran on (internal/weights), so a saved trace says exactly
	// which settings produced it. At is when the turn ended.
	Weights  string         `json:"weights"`
	At       string         `json:"at,omitempty"`
	Seconds  float64        `json:"seconds"`
	TTFTms   int64          `json:"ttft_ms,omitempty"` // first word of the whole reply
	Steps    []traceStep    `json:"steps"`
	Tools    []traceTool    `json:"tools"`
	Attempts []cloudai.Step `json:"attempts,omitempty"` // every Argus Cloud request, retries included
	Err      string         `json:"error,omitempty"`
}

// newTurnTrace starts a turn's trace, tagged with the weights it runs on.
func newTurnTrace(turn string) *turnTrace {
	return &turnTrace{Turn: turn, Weights: weights.Default.ID()}
}

func (t *turnTrace) step(n int, r *llm.Result, err error, took, ttft time.Duration, tools, msgs int) {
	st := traceStep{N: n, Seconds: took.Seconds(), Tools: tools, Messages: msgs}
	if ttft > 0 {
		st.TTFTms = ttft.Milliseconds()
	}
	if r != nil {
		st.Route, st.Provider, st.Model, st.Finish, st.Note = r.Route, r.Provider, r.Model, r.Finish, r.Note
		if r.Usage != nil {
			st.In, st.Out = r.Usage.Prompt, r.Usage.Completion
		}
	}
	if err != nil {
		st.Error = clip(err.Error(), 400)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.TTFTms == 0 && st.TTFTms > 0 {
		// Time to first word of the reply: earlier steps' time plus this step's TTFT.
		var before float64
		for _, p := range t.Steps {
			before += p.Seconds
		}
		t.TTFTms = int64(before*1000) + st.TTFTms
	}
	if err != nil && t.Err == "" {
		t.Err = st.Error
	}
	if len(t.Steps) < 100 {
		t.Steps = append(t.Steps, st)
	}
}

// promptParts estimates what one request is made of: the system messages, the rest of the chat, and the tool list,
// each in tokens at four bytes a token (the same rule as longchat.Tokens).
func promptParts(tools []llm.Tool, msgs []llm.Message) (system, history, toolsTok int) {
	for _, m := range msgs {
		n := len(m.Content)
		for _, c := range m.ToolCalls {
			n += len(c.Function.Name) + len(c.Function.Arguments)
		}
		if m.Role == "system" {
			system += n
		} else {
			history += n
		}
	}
	if len(tools) > 0 {
		b, _ := json.Marshal(tools)
		toolsTok = len(b)
	}
	return system / 4, history / 4, toolsTok / 4
}

// sizes records promptParts on step n (the step just added by step).
func (t *turnTrace) sizes(n int, tools []llm.Tool, msgs []llm.Message) {
	sys, hist, tl := promptParts(tools, msgs)
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := len(t.Steps) - 1; i >= 0; i-- {
		if t.Steps[i].N == n {
			t.Steps[i].SystemTok, t.Steps[i].HistoryTok, t.Steps[i].ToolsTok = sys, hist, tl
			return
		}
	}
}

func (t *turnTrace) tool(step int, name string, start time.Time, res string, blocked bool) {
	tt := traceTool{Step: step, Name: name, Blocked: blocked}
	if !start.IsZero() {
		tt.Seconds = time.Since(start).Seconds()
	}
	if looksFailed(res) {
		tt.Error = clip(firstLine(strings.TrimSpace(res)), 200)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.Tools) < 300 {
		t.Tools = append(t.Tools, tt)
	}
}

// looksFailed: tool results that report an error start with one of these.
func looksFailed(res string) bool {
	l := strings.ToLower(strings.TrimSpace(res))
	for _, p := range []string{"error", "failed", "couldn't", "could not", "not allowed", "refused", "timed out", "not in a private chat"} {
		if strings.HasPrefix(l, p) {
			return true
		}
	}
	return false
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

func (a *App) emitTrace(s *session, t *turnTrace, turn *cloudai.Turn, started time.Time) {
	t.mu.Lock()
	t.Seconds = time.Since(started).Seconds()
	raw := turn.Steps()
	t.Attempts = scrubAttempts(raw)
	t.At = time.Now().UTC().Format(time.RFC3339)
	t.mu.Unlock()
	if traceHook != nil {
		traceHook(t.Turn, raw)
	}
	if s == nil || !isPrivate(s.id) {
		saveTrace(t) // a private chat keeps nothing, its trace included
	}
	a.temit(s, "trace", t)
}

// traceLogPath is where every turn's trace is kept, one JSON line each: the run record a scorecard or a tuning run
// reads back, each line tagged with the weights ID it ran on. It holds what "What happened" shows (models, tools,
// timings, token counts, errors), never the chat's words.
func traceLogPath() string { return filepath.Join(config.Dir(), "traces", "turns.jsonl") }

var traceLogMu sync.Mutex

// saveTrace appends one turn's trace to traceLogPath. Past 20 MB the file moves to .1 (one old file kept), like the
// tool-usage log. A failure to write never touches the turn.
func saveTrace(t *turnTrace) {
	t.mu.Lock()
	b, err := json.Marshal(t)
	t.mu.Unlock()
	if err != nil {
		return
	}
	traceLogMu.Lock()
	defer traceLogMu.Unlock()
	p := traceLogPath()
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if st, err := os.Stat(p); err == nil && st.Size() > 20<<20 {
		_ = os.Rename(p, p+".1")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(b, '\n'))
}

// traceHook, when set (tests only), sees each turn's unscrubbed gateway attempts. Nil in the app.
var traceHook func(turn string, raw []cloudai.Step)

// scrubAttempts (v0.19.13): Argus Cloud is one model to the user. The gateway's X-Blaze-Provider /
// X-Blaze-Model headers name the upstream that answered; they stay in the gateway's own logs
// (matched by request id) and never reach the "What happened" view.
//
// QA 2026-12-10: the same names also reached the view through the attempt's error (the gateway's
// error body, e.g. "HTTP 503: groq: over capacity") and its Server-Timing header. Those fields are
// now scrubbed too: the attempt's own provider and model, and every known upstream brand.
func scrubAttempts(in []cloudai.Step) []cloudai.Step {
	out := make([]cloudai.Step, len(in))
	for i, st := range in {
		st.Error = scrubUpstream(st.Error, st.Provider, st.Model)
		st.ServerTiming = scrubUpstream(st.ServerTiming, st.Provider, st.Model)
		st.Provider, st.Model = cloudai.Name, cloudai.Model
		out[i] = st
	}
	return out
}

var upstreamRe = regexp.MustCompile(`(?i)\b(?:google|gemini|gemma|anthropic|claude|openai|chatgpt|gpt-[\w.-]+|o[134](?:-mini)?|groq|cerebras|openrouter|mistral|mixtral|codestral|nvidia|nemotron|nim|deepseek|moonshot|kimi|xai|grok|llama[\w.-]*|meta-llama|qwen[\w.-]*|pollinations|together|fireworks|sambanova|workers-ai|@cf/[\w./-]+)\b`)

func scrubUpstream(s, prov, model string) string {
	if s == "" {
		return s
	}
	for _, n := range []string{model, model[strings.LastIndexByte(model, '/')+1:], prov} {
		if len(n) >= 3 {
			s = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n)).ReplaceAllString(s, "upstream")
		}
	}
	return upstreamRe.ReplaceAllString(s, "upstream")
}
