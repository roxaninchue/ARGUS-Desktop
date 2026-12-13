package main

// 0.27.0 async tool calls (Mark, 2026-11-30): "Some commands take longer to get a terminal reply
// and we don't want Argus stuck waiting until each command runs." Every call of one reply that
// can run beside the others starts at once (llm.RunAsync). After llm.Settle the results that are
// in go back to the model; a call still running keeps going, and the model decides whether to go
// on with what it has or to wait (wait_for_calls). When a late result comes in, it reaches the
// model with what this turn changed since that call started, so the model can check whether the
// new result undoes or changes any of it. Nothing here decides for the model: the only structure
// is that a turn doesn't end while one of its calls is still running.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

const waitCallsName = "wait_for_calls"

// lateResultMax is how much of a late result rides in the note (the whole result is in its
// tool message).
const lateResultMax = 4000

// lateCall is a call of this turn that was still running when its reply's results went back.
type lateCall struct {
	p                  *llm.Pending
	id, name, args     string
	callName, callArgs string // what actually ran (merged deletes run as file_trash)
	step               int
	t0                 time.Time
	delivered          bool
}

// act is one change this turn made, for the review note.
type act struct {
	at   time.Time
	line string
	read bool // a command that only reads (ls, git status) or a GET: not a change for the stop handoff
}

// asyncCalls is one turn's still-running calls and the changes it made.
type asyncCalls struct {
	mu    sync.Mutex
	calls []*lateCall
	acts  []act
}

func (c *asyncCalls) add(l *lateCall) {
	c.mu.Lock()
	c.calls = append(c.calls, l)
	c.mu.Unlock()
}

// open is every call not yet delivered.
func (c *asyncCalls) open() []*lateCall {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []*lateCall
	for _, l := range c.calls {
		if !l.delivered {
			out = append(out, l)
		}
	}
	return out
}

// running reports whether a call of this turn hasn't been delivered yet.
func (c *asyncCalls) running() bool { return len(c.open()) > 0 }

func (c *asyncCalls) firstRunning() string {
	for _, l := range c.open() {
		if !l.p.Done() {
			return friendlyTool(l.callName, l.callArgs)
		}
	}
	return "a call to finish"
}

// waitAny blocks until a call not yet delivered has finished (or ctx ends).
func (c *asyncCalls) waitAny(ctx context.Context) {
	var ps []*llm.Pending
	for _, l := range c.open() {
		ps = append(ps, l.p)
	}
	llm.WaitAny(ctx, ps, 0)
}

// did records a change (a write, a command, an install) for the review note. Reads change
// nothing and aren't listed.
func (c *asyncCalls) did(name, args string) { c.didRes(name, args, "") }

// didRes records a call with its result: one that was refused or never ran ("Not run: …") changed nothing.
func (c *asyncCalls) didRes(name, args, res string) {
	if tools.ParallelSafe(name) || name == waitCallsName {
		return
	}
	line, read := actLine(name, args), readOnlyCall(name, args)
	if strings.HasPrefix(strings.TrimSpace(res), "Stopped by the user") {
		// Stop or a new message landed while it ran: it may have done part of its work, and may still be going.
		line += " (still running when it stopped)"
	} else if notRan(res) {
		read = true
	}
	c.mu.Lock()
	c.acts = append(c.acts, act{at: time.Now(), line: line, read: read})
	c.mu.Unlock()
}

// actLine is how a call reads in a list of what a turn did: "Running a command (npm run build)".
func actLine(name, args string) string {
	line := friendlyTool(name, args)
	if line == "" {
		line = name
	}
	if d := actDetail(args); d != "" {
		line += " (" + d + ")"
	}
	return line
}

// notRan is a result saying the call didn't happen: refused at a gate, declined, blocked or stopped first.
func notRan(res string) bool {
	r := strings.TrimSpace(res)
	if pureNotRun(r) {
		return true
	}
	for _, p := range []string{"Not handed off:"} {
		if strings.HasPrefix(r, p) {
			return true
		}
	}
	return false
}

// readTools are tools that only look and that pureChanges doesn't name: search, tool lookup, status, skills, logs.
// pureChanges covers the rest.
var readTools = map[string]bool{
	"file_search": true, pureFindName: true, pureStatusName: true, "job_log": true, "get_weather": true,
	"load_skill": true, "use_skill": true,
}

// readOnlyCall is a call that changes nothing: a command that only reads, or an HTTP GET or HEAD.
func readOnlyCall(name, raw string) bool {
	var a map[string]any
	if json.Unmarshal([]byte(raw), &a) != nil {
		return false
	}
	if readTools[name] || !pureChanges(name, raw) { // pureChanges: the chat's own list of read-only tools (pure_stage5.go)
		return true
	}
	switch name {
	case "run_shell":
		cmd, _ := a["command"].(string)
		return cmd != "" && readOnlyCmd(cmd)
	case "http_request":
		m, _ := a["method"].(string)
		m = strings.ToUpper(strings.TrimSpace(m))
		return m == "" || m == "GET" || m == "HEAD"
	}
	return false
}

// changes lists the calls that changed something, in order (Stopping partway, stoppartway.go).
func (c *asyncCalls) changes() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, a := range c.acts {
		if !a.read {
			out = append(out, a.line)
		}
	}
	return out
}

// actDetail is the one argument that says what a change touched: its path or command.
func actDetail(raw string) string {
	var a map[string]any
	if json.Unmarshal([]byte(raw), &a) != nil {
		return ""
	}
	for _, k := range []string{"path", "command", "url", "name"} {
		if v, ok := a[k].(string); ok && strings.TrimSpace(v) != "" {
			v = strings.TrimSpace(strings.SplitN(v, "\n", 2)[0])
			if len(v) > 120 {
				v = v[:120] + "…"
			}
			return v
		}
	}
	return ""
}

// since lists the changes made after t.
func (c *asyncCalls) since(t time.Time) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, a := range c.acts {
		if a.at.After(t) {
			out = append(out, a.line)
		}
	}
	return out
}

// reviewLines is the part of a late result that asks the model to look back at what it did
// while the call ran. It describes; the model decides.
func (c *asyncCalls) reviewLines(t time.Time) string {
	did := c.since(t)
	if len(did) == 0 {
		return "Nothing was changed while it ran."
	}
	return "While it ran, you went on with the other results and did:\n- " + strings.Join(did, "\n- ") +
		"\nRead this result against those steps. If it changes or cancels any of them, put that right before you go on; if it doesn't, carry on."
}

// lateNote delivers every call that finished since the last step and returns the note that
// brings them to the model ("" when none did). Its tool message gets the real result.
func (c *asyncCalls) lateNote(deliver func(l *lateCall, res, content string)) string {
	var parts []string
	for _, l := range c.open() {
		if !l.p.Done() {
			continue
		}
		res := l.p.Result()
		c.mu.Lock()
		l.delivered = true
		c.mu.Unlock()
		deliver(l, res, asideResult(l.name, res))
		review := c.reviewLines(l.p.Started)
		parts = append(parts, fmt.Sprintf("LATE RESULT: %s (%s) finished after %s, after the other results of its step had gone back to you. Its tool result (id %s) now holds the full result instead of \"still running\":\n%s\n\n%s",
			friendlyTool(l.callName, l.callArgs), l.name, roundDur(l.p.Took()), l.id, clipLate(res, lateResultMax), review))
	}
	if len(parts) == 0 {
		return ""
	}
	if still := c.open(); len(still) > 0 {
		parts = append(parts, fmt.Sprintf("Still running: %d call(s). wait_for_calls waits for them.", len(still)))
	}
	return strings.Join(parts, "\n\n")
}

// wait is wait_for_calls: it waits for the calls still running (all, or the ids asked for) up to
// seconds, and returns their results with what was done since they started.
func (c *asyncCalls) wait(ctx context.Context, raw string, deliver func(l *lateCall, res, content string)) string {
	var a struct {
		Seconds int      `json:"seconds"`
		IDs     []string `json:"ids"`
	}
	_ = json.Unmarshal([]byte(raw), &a)
	if a.Seconds <= 0 {
		a.Seconds = 120
	}
	if a.Seconds > 900 {
		a.Seconds = 900
	}
	want := map[string]bool{}
	for _, id := range a.IDs {
		want[id] = true
	}
	var ls []*lateCall
	for _, l := range c.open() {
		if len(want) == 0 || want[l.id] {
			ls = append(ls, l)
		}
	}
	if len(ls) == 0 {
		return "No calls are still running: every result is already with you."
	}
	end := time.Now().Add(time.Duration(a.Seconds) * time.Second)
	for _, l := range ls {
		l.p.Wait(ctx, time.Until(end))
	}
	var b strings.Builder
	earliest := time.Now()
	for _, l := range ls {
		if !l.p.Done() {
			fmt.Fprintf(&b, "%s (%s, id %s): still running after %s.\n\n", friendlyTool(l.callName, l.callArgs), l.name, l.id, roundDur(time.Since(l.p.Started)))
			continue
		}
		if l.p.Started.Before(earliest) {
			earliest = l.p.Started
		}
		res := l.p.Result()
		c.mu.Lock()
		l.delivered = true
		c.mu.Unlock()
		deliver(l, res, fmt.Sprintf("Finished after %s; its result came back in wait_for_calls.", roundDur(l.p.Took())))
		fmt.Fprintf(&b, "%s (%s, id %s) finished after %s:\n%s\n\n", friendlyTool(l.callName, l.callArgs), l.name, l.id, roundDur(l.p.Took()), res)
	}
	if !earliest.Equal(time.Time{}) && earliest.Before(time.Now()) {
		b.WriteString(c.reviewLines(earliest))
	}
	return strings.TrimSpace(b.String())
}

// stillRunning is the tool result a call gets while it keeps running.
func stillRunning(p *llm.Pending) string {
	return fmt.Sprintf("Still running after %s; the other calls of this step have their results. It keeps running: when it finishes, its result comes to you with what you did meanwhile, and wait_for_calls waits for it. Go on with what you have when that is safe, or wait when the next step depends on it.",
		roundDur(time.Since(p.Started)))
}

// setToolResult replaces the content of the tool message for call id. Call with a.mu held.
func setToolResult(h []llm.Message, id, content string) {
	for i := len(h) - 1; i >= 0; i-- {
		if h[i].Role == "tool" && h[i].ToolCallID == id {
			h[i].Content = content
			return
		}
	}
}

func roundDur(d time.Duration) string {
	if d < time.Second {
		return "under a second"
	}
	return d.Round(time.Second).String()
}

func clipLate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "\n… (the rest is in its tool result)"
}

// waitCallsTool is sent only while calls of this turn are still running.
func waitCallsTool() llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = waitCallsName
	t.Function.Description = "Wait for calls from earlier steps that are still running (a long command, a slow page) and get their results, with what you did while they ran. Use it when your next step depends on them; otherwise go on and their results come to you when they finish."
	t.Function.Parameters = map[string]any{"type": "object", "properties": map[string]any{
		"seconds": map[string]any{"type": "integer", "description": "Longest wait, default 120, max 900"},
		"ids":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Only these call ids; empty waits for all"},
	}}
	return t
}
