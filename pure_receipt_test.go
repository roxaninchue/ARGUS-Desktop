package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
)

func TestReceiptReadsEachResult(t *testing.T) {
	for _, c := range []struct {
		call    llm.ToolCall
		res     string
		on, out string
		ok, ran bool
	}{
		{shellCall("1", `{"command":"go test ./..."}`), "exit 0 · cwd /x\nok", "go test ./...", "exit 0", true, true},
		{shellCall("2", `{"command":"go build ."}`), "exit 2 · cwd /x\nerr", "go build .", "exit 2", false, true},
		{fileCall("3", "file_write", `{"path":"main.go","content":"x"}`), "Wrote 3 lines to main.go", "main.go", "wrote 3 lines to main.go", true, true},
		{fileCall("4", "run_code", `{"language":"python","code":"x"}`), "Not run: Plan mode.", "python snippet", "not run", false, false},
		{shellCall("5", `{"command":"sleep 30"}`), "Stopped by the user while run_shell was running; its result was dropped.", "sleep 30", "stopped", false, false},
		{shellCall("6", `{"command":"npm run dev"}`), "Job 4 started: npm run dev …", "npm run dev", "job 4 running", true, true},
		{gitCall("7", gitArgs("status")), "exit 0 · cwd /x\nclean", "git status", "exit 0", true, true},
		{fileCall("8", "install_tool", `{"name":"cowsay"}`), "cowsay wasn't installed: npm install -g cowsay exited with code 1. Last lines:", "cowsay", "exited 1", false, true},
	} {
		it := receiptFor(c.call, c.res, 1500*time.Millisecond)
		if it.On != c.on || it.Outcome != c.out || it.OK != c.ok || it.ran != c.ran || it.Seconds != 1.5 {
			t.Errorf("%s: %+v", c.res, it)
		}
	}
}

func items(spec ...string) []receiptItem { // "tool:outcome", outcome "exit 0", "exit 1", "wrote", "not run"
	var out []receiptItem
	for _, s := range spec {
		tool, oc, _ := strings.Cut(s, ":")
		it := receiptItem{Tool: tool, Outcome: oc, ran: oc != "not run", OK: oc != "not run" && oc != "exit 1"}
		out = append(out, it)
	}
	return out
}

// Each claim the reply makes is matched with the calls the turn made.
func TestUnprovenClaims(t *testing.T) {
	for _, c := range []struct {
		reply string
		calls []receiptItem
		want  string // "" = no claim listed; else a piece of the one line listed
	}{
		{"I've updated main.go to use the new client.", items("file_read:done"), "no file was written this turn"},
		{"I've updated main.go to use the new client.", items("file_read:done", "file_edit:edited"), ""},
		{"All tests pass.", items("run_shell:exit 1"), "the last command this turn failed (exit 1)"},
		{"All tests pass.", items("run_shell:exit 0"), ""},
		{"I ran the tests and they look fine.", items("file_read:done"), "no command ran this turn"},
		{"I ran the tests and they look fine.", items("run_shell:not run"), "no tool ran this turn"},
		{"I've saved that to memory.", items("file_read:done"), "nothing was saved to memory"},
		{"I've saved that to memory.", items("remember:done"), ""},
		{"I've pushed the branch.", items("run_code:exit 0"), "no git command ran"},
		{"I've pushed the branch.", items("git:exit 0"), ""},
		{"I searched the web and found three options.", nil, "nothing was searched or read"},
		{"I searched the web and found three options.", items("web_search:done"), ""},
		{"The log said:\n```\nI ran the migration\n```", nil, ""},
		{"> I've deleted the file\nThat line is from your log.", nil, ""},
		{"Line 2 says argus-stage-2.", items("file_read:done"), ""},
		{"Here's how you'd do it: run go test.", nil, ""},
		// A figure after the code to work it out was declined (5 Dec 2026, real-task eval).
		{"$10,070.47 after ten years.", items("run_code:not run"), "the code to compute it didn't run"},
		{"$10,048.31 after ten years.", items("run_code:exit 0"), ""},
		{"You spent 672.54 in November.", items("file_read:done", "run_code:not run"), "didn't run"},
		{"It shipped in 2026 with 3 parts.", items("run_code:not run"), ""},
		{"$10,048.31 after ten years.", nil, ""},
		{"I've opened the Bots view for you.", items("open_view:done"), ""},
	} {
		got := unproven(c.reply, c.calls)
		switch {
		case c.want == "" && len(got) != 0:
			t.Errorf("%q: listed %q", c.reply, got)
		case c.want != "" && (len(got) == 0 || !strings.Contains(strings.Join(got, "|"), c.want)):
			t.Errorf("%q: want %q, got %q", c.reply, c.want, got)
		}
	}
}

// A real turn: the model edits nothing, reads a file, and says it updated it. The done event carries the receipt of
// the one read and the claim, with what was missing; the usage log has it too.
func TestTurnCarriesReceiptAndClaimCheck(t *testing.T) {
	a, s, tp := pureFileApp(t, "auto")
	if err := os.WriteFile(filepath.Join(a.prefs.Folder, "notes.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pureConfirmHook = func(string) bool { return true }
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("r1", "file_read", `{"path":"notes.txt"}`)}, Finish: "tool_calls"}, nil
		}
		o.OnText("I've updated notes.txt with a third line.")
		return &llm.Result{Text: "I've updated notes.txt with a third line.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "add a third line to notes.txt"})
	a.run(context.Background(), s)
	done := tp.has("done")
	if done == "" {
		t.Fatalf("no done: %v", tp.evs)
	}
	var d struct {
		Receipt []receiptItem `json:"receipt"`
		Line    string        `json:"receipt_line"`
		Unprov  []string      `json:"unproven"`
	}
	if err := json.Unmarshal([]byte(strings.TrimPrefix(done, "done ")), &d); err != nil {
		t.Fatalf("%v: %s", err, done)
	}
	if len(d.Receipt) != 1 || d.Receipt[0].Tool != "file_read" || d.Receipt[0].On != "notes.txt" || !d.Receipt[0].OK {
		t.Fatalf("receipt: %+v", d.Receipt)
	}
	if !strings.HasPrefix(d.Line, "1 tool call · ") {
		t.Fatalf("line: %q", d.Line)
	}
	if len(d.Unprov) != 1 || !strings.Contains(d.Unprov[0], "I've updated") || !strings.Contains(d.Unprov[0], "no file was written this turn") {
		t.Fatalf("unproven: %q", d.Unprov)
	}
	b, _ := os.ReadFile(usageLogPath())
	if !strings.Contains(string(b), `"unproven":["`) {
		t.Fatalf("usage log: %s", b)
	}
}

// Plan step 5: "Remember that I prefer tabs" kept by the app when the model only says "Got it".
func TestMemoryAsk(t *testing.T) {
	for in, want := range map[string]string{
		"Remember that I prefer tabs over spaces.":    "The user prefers tabs over spaces.",
		"please remember: my dog is called Biscuit":   "The user's dog is called Biscuit.",
		"From now on, answer in French.":              "Answer in French.",
		"Note that the staging server is at 10.0.0.4": "The staging server is at 10.0.0.4.",
		"Do you remember my dog's name?":              "",
		"What should I remember for the exam?":        "",
		"I prefer tabs":                               "",
		"remember":                                    "",
	} {
		if got := memoryAsk(in); got != want {
			t.Errorf("memoryAsk(%q) = %q, want %q", in, got, want)
		}
	}
	if u := unproven("Got it — saved. Tabs over spaces.", nil); len(u) == 0 {
		t.Error("\"Got it — saved\" with no remember call isn't flagged")
	}
	if u := unproven("Got it — saved.", []receiptItem{{Tool: pureRememberName, ran: true, OK: true}}); len(u) != 0 {
		t.Errorf("flagged with a remember call: %v", u)
	}
}

func TestAppKeepsAnExplicitRemember(t *testing.T) {
	a, s, tp := pureFileApp(t, "auto")
	pureToolsHook = func() []llm.Tool { return pureMemorySet() }
	pureConfirmHook = func(string) bool { return true }
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		o.OnText("Got it, tabs it is.")
		return &llm.Result{Text: "Got it, tabs it is.", Finish: "stop"}, nil
	}
	s.id = "keep-test" // a private chat sends no remember
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Remember that I prefer tabs over spaces."})
	a.run(context.Background(), s)
	d := tp.has("done")
	if !strings.Contains(d, `"tool":"remember"`) || !strings.Contains(d, "kept by") {
		t.Fatalf("the app didn't keep it: %s", d)
	}
	if strings.Contains(d, `"unproven"`) {
		t.Fatalf("flagged after the app kept it: %s", d)
	}
	db, err := mind.Default()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range db.All() {
		found = found || strings.Contains(m.Text, "The user prefers tabs over spaces.")
	}
	if !found {
		t.Fatal("not in memory")
	}
}

// A remember the user declined isn't asked again by the app.
func TestAppKeepsNothingAfterADecline(t *testing.T) {
	if !receiptHas([]receiptItem{{Tool: pureRememberName, Outcome: "not run"}}, pureRememberName) {
		t.Fatal("a declined remember doesn't count as called")
	}
}
