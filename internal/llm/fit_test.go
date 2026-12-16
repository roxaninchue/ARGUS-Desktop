package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// The overflow wordings providers and gateways use are all recognised, through the router's error too, and the limit
// they name is read (the smaller of the two numbers).
func TestTooLargeAndLimit(t *testing.T) {
	cases := []struct {
		body  string
		limit int
	}{
		{`{"error":{"code":400,"message":"The input token count (1203311) exceeds the maximum number of tokens allowed (1048576).","status":"INVALID_ARGUMENT"}}`, 1048576},
		{`This model's maximum context length is 128000 tokens. However, your messages resulted in 131,442 tokens.`, 128000},
		{`prompt is too long: 210417 tokens > 200000 maximum`, 200000},
		{`{"error":"max input tokens exceeded: limit 131072"}`, 131072},
		{`context_window_exceeded`, 0},
	}
	for _, c := range cases {
		he := &HTTPError{Code: 400, Body: c.body}
		if !TooLarge(he) {
			t.Errorf("not too large: %s", c.body)
		}
		if got := LimitFrom(he); got != c.limit {
			t.Errorf("limit %d, want %d: %s", got, c.limit, c.body)
		}
		re := &RouteError{Failures: []Failure{{Name: "Groq", Code: 401, Raw: "HTTP 401: bad key"}, {Name: "Argus", Code: 400, Raw: he.Error()}}}
		if !TooLarge(fmt.Errorf("turn: %w", re)) || LimitFrom(re) != c.limit {
			t.Errorf("through the router: %s", c.body)
		}
	}
	if TooLarge(&HTTPError{Code: 400, Body: "max_tokens must be at most 8192"}) || TooLarge(errors.New("boom")) || TooLarge(nil) {
		t.Error("false positives")
	}
}

// Benchmark 2026-12-15 #11: 56,561 prompt tokens against a 32,768 limit failed the turn with a 400 in wording the
// list did not have, and a gateway's long JSON error can put the wording past the 300 characters Raw keeps. Both are
// overflows now, and the limit is read; a tokens-per-minute rate limit and a max_tokens setting are not.
func TestTooLargeInAnyWording(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":"prompt has 56,561 tokens against a limit of 32,768","type":"invalid_request_error"}}`,
		"Input validation error: `inputs` tokens + `max_new_tokens` must be <= 32768. Given: 56561 `inputs` tokens and 1024 `max_new_tokens`",
		`{"error":{"code":"bad_request","message":"Requested 56561 tokens, model accepts 32768 tokens at most"}}`,
	} {
		he := &HTTPError{Code: 400, Body: body}
		if !TooLarge(he) || LimitFrom(he) != 32768 {
			t.Errorf("overflow not seen (limit %d): %s", LimitFrom(he), body)
		}
	}
	long := &HTTPError{Code: 400, Body: `{"error":{"provider":"` + big(400) + `","message":"prompt has 56561 tokens, the limit is 32768"}}`}
	f := failure(Target{Provider: config.ArgusID, Model: "argus-auto", Name: "Argus"}, long)
	re := &RouteError{Failures: []Failure{f}}
	if !TooLarge(re) || LimitFrom(re) != 32768 {
		t.Errorf("a long gateway error: too large %v, limit %d", TooLarge(re), LimitFrom(re))
	}
	for _, c := range []struct {
		code int
		body string
	}{
		{429, "Rate limit reached for tokens per minute: Limit 6000, Used 5900, Requested 1200"},
		{400, "Limit 6000 tokens per minute, used 5900, requested 1200"},
		{400, "max_tokens must be at most 8192"},
		{500, "upstream sent 56561 tokens, limit 32768"},
	} {
		if TooLarge(&HTTPError{Code: c.code, Body: c.body}) {
			t.Errorf("false positive: %d %s", c.code, c.body)
		}
	}
}

func call(id string) []ToolCall {
	c := ToolCall{ID: id, Type: "function"}
	c.Function.Name, c.Function.Arguments = "run_shell", "{}"
	return []ToolCall{c}
}

func big(n int) string { return strings.Repeat("x", n) }

// Fit keeps the system messages, the newest user message and the step in progress; old tool output shrinks first,
// then the oldest whole turns go (never a call without its result), then the current step's long results.
func TestFit(t *testing.T) {
	var msgs []Message
	msgs = append(msgs, Message{Role: "system", Content: "persona"}, Message{Role: "system", Content: "desk"})
	for i := 0; i < 30; i++ {
		id := fmt.Sprint("c", i)
		msgs = append(msgs,
			Message{Role: "user", Content: fmt.Sprint("ask ", i)},
			Message{Role: "assistant", ToolCalls: call(id)},
			Message{Role: "tool", ToolCallID: id, Content: big(20000)},
			Message{Role: "assistant", Content: fmt.Sprint("done ", i)})
	}
	msgs = append(msgs, Message{Role: "user", Content: "now this"},
		Message{Role: "assistant", ToolCalls: call("z")},
		Message{Role: "tool", ToolCallID: "z", Content: big(60000)})
	orig := len(msgs[4].Content)
	budget := 15000
	out, cut := Fit(msgs, nil, budget)
	if !cut || EstTokens(out, nil) > budget {
		t.Fatalf("cut %v, %d tokens", cut, EstTokens(out, nil))
	}
	if out[0].Content != "persona" || !strings.HasPrefix(out[1].Content, "desk") || !strings.Contains(out[1].Content, "left out") {
		t.Fatalf("system: %q / %q", out[0].Content, out[1].Content)
	}
	if out[2].Role != "user" {
		t.Fatalf("starts with %s", out[2].Role)
	}
	last := out[len(out)-3:]
	if last[0].Content != "now this" || last[2].ToolCallID != "z" || !strings.Contains(last[2].Content, "left out to fit") {
		t.Fatalf("the current step: %+v", last[0])
	}
	calls := map[string]bool{}
	for _, m := range out {
		for _, c := range m.ToolCalls {
			calls[c.ID] = true
		}
		if m.Role == "tool" && !calls[m.ToolCallID] {
			t.Fatalf("result %s without its call", m.ToolCallID)
		}
	}
	if len(msgs[4].Content) != orig {
		t.Fatal("Fit changed the history")
	}
	if same, cut := Fit(msgs[:6], nil, 1_000_000); cut || len(same) != 6 {
		t.Fatal("a request that fits was changed")
	}
}

// The window is the model's, a learned limit lowers it, and an unknown model gets the default.
func TestWindowFor(t *testing.T) {
	learned.mu.Lock()
	old := learned.m
	learned.m = nil
	learned.mu.Unlock()
	t.Cleanup(func() { learned.mu.Lock(); learned.m = old; learned.mu.Unlock() })
	gem := &config.Config{Default: &config.Entry{Provider: "gemini", Model: "gemini-3.8-flash"}}
	if w := WindowFor(gem, true); w != 1048576 {
		t.Fatalf("gemini window %d", w)
	}
	grp := &config.Config{Default: &config.Entry{Provider: "argus", Model: "3.8"}}
	if w := WindowFor(grp, true); w != DefaultWindow {
		t.Fatalf("group window %d", w)
	}
	Learn(grp, 65536)
	Learn(grp, 200000) // only ever lowers
	if w := WindowFor(grp, true); w != 65536 {
		t.Fatalf("learned %d", w)
	}
	if b := BudgetFor(65536); b <= 40000 || b >= 65536 {
		t.Fatalf("budget %d", b)
	}
}

// A long agent turn on its own outgrows a small window (16 Dec 2026: 105,156 tokens of file edits against a 32,768
// model). The turn's earlier call arguments shrink to valid JSON, then its oldest steps go, and the newest two steps,
// the user's message and every call's result stay paired.
func TestFitLongTurn(t *testing.T) {
	msgs := []Message{{Role: "system", Content: "persona"}, {Role: "user", Content: "build the adapter"}}
	for i := 0; i < 120; i++ {
		id := fmt.Sprint("e", i)
		c := call(id)
		args, _ := json.Marshal(map[string]string{"path": "adapter.py", "content": big(9000)})
		c[0].Function.Arguments = string(args)
		msgs = append(msgs,
			Message{Role: "assistant", Content: fmt.Sprint("step ", i), ToolCalls: c},
			Message{Role: "tool", ToolCallID: id, Content: "Edited adapter.py"})
	}
	orig := msgs[2].ToolCalls[0].Function.Arguments
	budget := BudgetFor(32768) * 60 / 100
	out, cut := Fit(msgs, nil, budget)
	if !cut || EstTokens(out, nil) > budget {
		t.Fatalf("cut %v, %d tokens over %d", cut, EstTokens(out, nil), budget)
	}
	if msgs[2].ToolCalls[0].Function.Arguments != orig {
		t.Fatal("Fit changed the history's call arguments")
	}
	if out[1].Role != "user" || out[1].Content != "build the adapter" {
		t.Fatalf("the user's message: %+v", out[1])
	}
	n := len(out)
	if out[n-2].Content != "step 119" || out[n-4].Content != "step 118" {
		t.Fatalf("the newest steps: %q, %q", out[n-4].Content, out[n-2].Content)
	}
	if len(out[n-2].ToolCalls[0].Function.Arguments) < 9000 {
		t.Fatal("the newest call's arguments were cut")
	}
	calls := map[string]bool{}
	for _, m := range out {
		for _, c := range m.ToolCalls {
			calls[c.ID] = true
			var v map[string]any
			if json.Unmarshal([]byte(c.Function.Arguments), &v) != nil {
				t.Fatalf("call %s arguments are not JSON: %.80s", c.ID, c.Function.Arguments)
			}
		}
		if m.Role == "tool" && !calls[m.ToolCallID] {
			t.Fatalf("result %s without its call", m.ToolCallID)
		}
	}
	if !strings.Contains(out[0].Content, "left out") {
		t.Fatal("no note that earlier steps were left out")
	}
}
