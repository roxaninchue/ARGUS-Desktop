package llm

import (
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
