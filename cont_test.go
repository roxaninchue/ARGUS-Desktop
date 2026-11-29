package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func TestUnfinishedAnnouncement(t *testing.T) {
	for _, c := range []struct {
		in   string
		want bool
	}{
		{"Done ✓ I've got the extension built. Now the other half: a small bridge server.\n\nLet me create the", true},
		{"I'll write the server in", true},
		{"Let me create the server.", false},
		{"Want me to wire it up?", false},
		{"Here's the summary of the file", false},
		{"```js\nconsole.log(1)\n```", false},
		{"", false},
	} {
		if got := unfinishedAnnouncement(c.in); got != c.want {
			t.Errorf("unfinishedAnnouncement(%q) = %v, want %v", c.in, got, c.want)
		}
	}
}

// A stream that stops with neither a finish_reason nor [DONE] is a cut reply, not a finished one.
func TestStreamWithoutFinishIsCut(t *testing.T) {
	body := `data: {"choices":[{"delta":{"content":"Let me create the"}}]}` + "\n\n"
	r, err := llm.ParseStream(strings.NewReader(body), nil, nil)
	if err != nil || r == nil || !r.Truncated() {
		t.Fatalf("want a truncated result, got %+v, %v", r, err)
	}
	done := body + `data: {"choices":[{"delta":{},"finish_reason":"stop"}]}` + "\n\ndata: [DONE]\n\n"
	r, err = llm.ParseStream(strings.NewReader(done), nil, nil)
	if err != nil || r.Truncated() {
		t.Fatalf("a finished stream must not be truncated: %+v, %v", r, err)
	}
}

// The bug from the screenshot (28 Nov 2026): the model ends its turn on "Let me create the" with no
// tool call. The loop goes on (once, with the continue note) and the file gets written, instead of
// ending the turn on the half sentence.
func TestRunContinuesUnfinishedAnnouncement(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bridge.js")
	args, _ := json.Marshal(map[string]string{"path": p, "content": "// bridge\n"})
	tc := llm.ToolCall{ID: "w1", Type: "function"}
	tc.Function.Name, tc.Function.Arguments = "file_write", string(args)
	sc, tp, _ := runScript(t, "build the local bridge server in "+dir,
		&llm.Result{Text: "Done with the extension. Now the other half: a small bridge server.\n\nLet me create the", Finish: "stop"},
		&llm.Result{ToolCalls: []llm.ToolCall{tc}, Finish: "tool_calls"},
		&llm.Result{Text: "The bridge server is written to bridge.js.", Finish: "stop"})
	if sc.calls < 3 {
		t.Fatalf("the turn ended on the half sentence: %d requests, evs %v", sc.calls, tp.evs)
	}
	if len(sc.sys) < 2 || !strings.Contains(sc.sys[1], continueNote) {
		t.Fatalf("second request should carry the continue note")
	}
	if tp.has("tool ") == "" {
		t.Fatalf("the tool call never ran: %v", tp.evs)
	}
}

// A reply cut by the output limit (or a stream that broke) also goes on, at most maxContinue times.
func TestRunContinuesCutReply(t *testing.T) {
	sc, tp, _ := runScript(t, "explain how the bridge works",
		&llm.Result{Text: "The bridge listens on 127.0.0.1:8765 and", Finish: "length"},
		&llm.Result{Text: " forwards each command", Cut: true},
		&llm.Result{Text: " to the extension", Finish: "length"},
		&llm.Result{Text: " never reached", Finish: "stop"})
	if sc.calls != 1+maxContinue {
		t.Fatalf("requests = %d, want %d", sc.calls, 1+maxContinue)
	}
	if d := tp.has("done"); d == "" || !strings.Contains(d, `"cut":true`) {
		t.Fatalf("after %d continuations the reply is offered Continue: %v", maxContinue, tp.evs)
	}
}

// A chat that outgrew the model's context is trimmed and sent again, never "start a new chat".
func TestRunTooLargeShrinksAndRetries(t *testing.T) {
	a := testApp(t)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	n, sizes := 0, []int{}
	oldC, oldT := completeTurn, eventTap
	tp := &tap{}
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		sizes = append(sizes, len(msgs))
		if n == 1 {
			return nil, &llm.HTTPError{Code: 400, Body: "This model's maximum context length is 32768 tokens"}
		}
		return &llm.Result{Text: "All good.", Finish: "stop"}, nil
	}
	eventTap = tp.on
	t.Cleanup(func() { completeTurn, eventTap = oldC, oldT })
	s := a.screen()
	s.id = privatePrefix + "big"
	for i := 0; i < 40; i++ {
		s.hist = append(s.hist, llm.Message{Role: "user", Content: "question " + strconv.Itoa(i)}, llm.Message{Role: "assistant", Content: "answer"})
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "and now?"})
	a.run(context.Background(), s)
	if n != 2 || tp.has("error") != "" || tp.has("done") == "" {
		t.Fatalf("requests %d evs %v", n, tp.evs)
	}
	if sizes[1] >= sizes[0] {
		t.Fatalf("the retry must be smaller: %v", sizes)
	}
}

// 0.24.5: a reply that gives up on a name it doesn't know (or offers to search) is sent back to search.
func TestGaveUpUnknown(t *testing.T) {
	yes := []string{
		`I don't know either of those, and I'd rather not guess. "Muse Spark 1.3" and "Muse Wonder" aren't models I can place — could be new. Want me to search the web for both?`,
		`I can't tell what "Claude Fable" refers to — there's no model by that name I know of, and I don't want to guess.`,
		"I'm not familiar with that library. Should I look it up?",
		"That release is after my training data, so I don't have details on it.",
	}
	no := []string{
		"Muse Wonder is Meta's newer frontier model; Spark 1.3 is the cheaper tier below it.",
		"All 42 tests pass now.",
		"Yes, homeglow-db (postgres:16) is up 3 days on port 5432.",
	}
	for _, s := range yes {
		if !gaveUpUnknown(s) {
			t.Errorf("should search: %q", s)
		}
	}
	for _, s := range no {
		if gaveUpUnknown(s) {
			t.Errorf("a real answer: %q", s)
		}
	}
}
