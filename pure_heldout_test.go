package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// file_read takes several paths in one call: each file under its own line, and the files whose bytes match.
func TestPureReadMany(t *testing.T) {
	a, s, _ := pureFileApp(t, "auto")
	root := a.prefs.Folder
	for p, b := range map[string]string{"d/a.md": "same\n", "d/b.md": "other\n", "d/old/c.md": "same\n"} {
		_ = os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755)
		_ = os.WriteFile(filepath.Join(root, p), []byte(b), 0o644)
	}
	calls, _ := pureFixCalls([]llm.ToolCall{fileCall("m", "read_file", `{"file_paths":["d/a.md","d/b.md","d/old/c.md","d/none.md"]}`)}, pureFileNames...)
	if calls[0].Function.Name != "file_read" || !strings.Contains(calls[0].Function.Arguments, `"paths":["d/a.md"`) {
		t.Fatalf("args: %s", calls[0].Function.Arguments)
	}
	res := a.pureRun(context.Background(), s, calls[0])
	for _, want := range []string{"== d/a.md ==\n    1  same", "== d/b.md ==", "== d/none.md ==\nError", "[same bytes: d/a.md = d/old/c.md]", "[whole file: 1 lines"} {
		if !strings.Contains(res, want) {
			t.Fatalf("missing %q in %q", want, res)
		}
	}
	res = a.pureRun(context.Background(), s, fileCall("n", "file_read", `{"paths":["d/a.md","d/b.md"]}`))
	if !strings.Contains(res, "[same bytes: none of these files]") {
		t.Fatalf("no-dupes line: %q", res)
	}
	// One path still reads as before, with no same-bytes line.
	res = a.pureRun(context.Background(), s, fileCall("o", "file_read", `{"path":"d/a.md"}`))
	if strings.Contains(res, "==") || strings.Contains(res, "same bytes") {
		t.Fatalf("single read changed: %q", res)
	}
}

// handFigure flags a worked-out figure that nothing in the chat shows, from a turn where no code ran.
func TestHandFigure(t *testing.T) {
	user := []llm.Message{{Role: "user", Content: "If I put $5,000 in at 7% compounded monthly, what after 10 years?"}}
	ran := []receiptItem{{ran: true}}
	ran[0].Tool = pureCodeName
	cases := []struct {
		reply string
		items []receiptItem
		hist  []llm.Message
		want  string
	}{
		{"$5,000 × (1.005833)^120 ≈ **$10,066.58**", nil, user, "$10,066.58"},
		{"$5,000 × (1.005833)^120 ≈ **$10,066.58**", ran, user, ""},                                    // code ran
		{"You'll have about $10,067.", nil, user, ""},                                                  // no working shown, no decimals
		{"The total is $5,000 plus interest.", nil, user, ""},                                          // the user's own figure
		{"Mount Everest is 8,849 m tall.", nil, user, ""},                                              // a fact, no working
		{"Sum = 1,234.50", nil, append(user, llm.Message{Role: "tool", Content: "total 1234.50"}), ""}, // a result shows it
		{"Start with **Genymotion Cloud**, pay-per-minute (around $0.04/min).", nil, user, ""},         // bold is not working
	}
	for _, c := range cases {
		if got := handFigure(c.reply, c.items, c.hist); got != c.want {
			t.Errorf("%q: got %q want %q", c.reply, got, c.want)
		}
	}
}

// A hand-worked figure goes back to the model once with the check line; the user sees only the answer after it, and
// the check leaves the history when the turn ends.
func TestHandFigureCheckLoop(t *testing.T) {
	a, s, tp := pureFileApp(t, "auto")
	pureToolsHook = func() []llm.Tool { return append(pureReadSet(), pureStage5Tools()...) }
	n := 0
	var second []llm.Message
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			o.OnText("$5,000 × 1.0058^120 ≈ $10,066.58")
			return &llm.Result{Text: "$5,000 × 1.0058^120 ≈ $10,066.58", Finish: "stop"}, nil
		}
		second = msgs
		o.OnText("About $10,048.31.")
		return &llm.Result{Text: "About $10,048.31.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "What's $5,000 at 7% monthly after 10 years?"})
	a.run(context.Background(), s)
	if n != 2 || tp.has("retract") == "" || tp.has("check") == "" {
		t.Fatalf("calls %d evs %v", n, tp.evs)
	}
	last := second[len(second)-1]
	if last.Role != "user" || !strings.Contains(last.Content, "$10,066.58, worked out by hand") {
		t.Fatalf("check line: %+v", last)
	}
	for _, m := range s.hist {
		if strings.Contains(m.Content, "check, not from the user") || strings.Contains(m.Content, "10,066.58") {
			t.Fatalf("history kept the check: %+v", s.hist)
		}
	}
	if s.hist[len(s.hist)-1].Content != "About $10,048.31." {
		t.Fatalf("answer: %+v", s.hist[len(s.hist)-1])
	}
}
