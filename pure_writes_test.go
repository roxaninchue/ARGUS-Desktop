package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureWriteApp is pureToolApp with the Stage 3 set sent: run_shell, the three readers and the two writers
// (pureWriteSet, the 0.34.0 candidate set; 0.35.0 adds the job tools on top in pureSet).
func pureWriteApp(t *testing.T, mode string) (*App, *session, *tap) {
	t.Helper()
	a, s, tp := pureToolApp(t, mode)
	pureToolsHook = func() []llm.Tool { return pureWriteSet() }
	old := pureWriteHook
	t.Cleanup(func() { pureWriteHook = old })
	noVerify(t) // these tests are about the write itself; the verify gate has its own (pure_verify_test.go)
	return a, s, tp
}

// noVerify turns the verify gate and the critic off for one test.
func noVerify(t *testing.T) {
	t.Helper()
	v, c := pureVerifyOn, pureCriticOn
	pureVerifyOn, pureCriticOn = false, false
	t.Cleanup(func() { pureVerifyOn, pureCriticOn = v, c })
}

type cardSeen struct{ path, diff string }

func readF(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// file_write (sent as write_file with other agents' keys) asks in Ask mode with the new file's lines all as +, writes
// it for real on a yes, and its result is a fact. The next turn keeps the call with its result, and the usage log
// has it.
func TestPureWriteCreatesWithDiffCard(t *testing.T) {
	a, s, _ := pureWriteApp(t, "ask")
	var cards []cardSeen
	pureWriteHook = func(p, d string) bool { cards = append(cards, cardSeen{p, d}); return true }
	n := 0
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "write_file", `{"file_path":"hello.go","contents":"package main\n\nfunc main() {}\n"}`)}, Finish: "tool_calls"}, nil
		}
		o.OnText("Created hello.go.")
		return &llm.Result{Text: "Created hello.go.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "create hello.go"})
	a.run(context.Background(), s)
	if got := readF(t, filepath.Join(a.prefs.Folder, "hello.go")); got != "package main\n\nfunc main() {}\n" {
		t.Fatalf("file: %q", got)
	}
	if len(cards) != 1 || !strings.HasSuffix(cards[0].path, "hello.go") {
		t.Fatalf("cards: %+v", cards)
	}
	d := cards[0].diff
	for _, want := range []string{"--- /dev/null", "+++ b/", "@@ -0,0 +1,3 @@", "+package main", "+func main() {}"} {
		if !strings.Contains(d, want) {
			t.Fatalf("diff lacks %q:\n%s", want, d)
		}
	}
	for _, l := range strings.Split(d, "\n")[3:] {
		if !strings.HasPrefix(l, "+") {
			t.Fatalf("a create's diff line isn't +: %q", l)
		}
	}
	if len(results) != 1 || results[0] != "Wrote 3 lines to hello.go (new file)." {
		t.Fatalf("results: %q", results)
	}
	h := pureHistory(s.hist, "run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit")
	kept := false
	for i, m := range h {
		if len(m.ToolCalls) == 1 && m.ToolCalls[0].Function.Name == "file_write" && i+1 < len(h) && h[i+1].ToolCallID == "w1" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("history lost the write: %+v", h)
	}
	b, _ := os.ReadFile(usageLogPath())
	var u toolUse
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(b))), &u); err != nil || len(u.Called) != 1 || u.Called[0] != "file_write" || len(u.Sent) != 7 { // + ask_user, the chat's question card (pure_ask.go)
		t.Fatalf("usage log: %v %+v", err, u)
	}
}

// file_edit replaces one exact match; 0 or several matches write nothing and show no card, and say so as a fact.
func TestPureEditOneMatch(t *testing.T) {
	a, s, _ := pureWriteApp(t, "ask")
	p := filepath.Join(a.prefs.Folder, "x.go")
	src := "package x\n\nfunc A() int {\n\treturn 1\n}\n\nvar b = 1\nvar c = 1\n"
	_ = os.WriteFile(p, []byte(src), 0o644)
	var cards []cardSeen
	pureWriteHook = func(p, d string) bool { cards = append(cards, cardSeen{p, d}); return true }
	ctx := withDeclines(context.Background())
	res := a.pureRun(ctx, s, fileCall("e1", "file_edit", `{"path":"x.go","old_text":"\treturn 1\n","new_text":"\tx := 2\n\treturn x\n"}`))
	if res != "Edited x.go: 1 line replaced with 2." {
		t.Fatalf("result: %q", res)
	}
	if got := readF(t, p); !strings.Contains(got, "\tx := 2\n\treturn x\n") || strings.Contains(got, "return 1") {
		t.Fatalf("file: %q", got)
	}
	if len(cards) != 1 || !strings.Contains(cards[0].diff, "-\treturn 1") || !strings.Contains(cards[0].diff, "+\treturn x") || !strings.Contains(cards[0].diff, "--- a/x.go") {
		t.Fatalf("card: %+v", cards)
	}
	before := readF(t, p)
	cases := map[string]string{
		`{"path":"x.go","old_text":"nothing like this","new_text":"y"}`: "Not written: old_text not found in x.go.",
		`{"path":"x.go","old_text":" = 1","new_text":" = 2"}`:           "Not written: old_text matches 2 places in x.go.",
		`{"path":"gone.go","old_text":"a","new_text":"b"}`:              "Not written: gone.go doesn't exist.",
		`{"path":"x.go","new_text":"b"}`:                                "Not run: the call had no old_text.",
	}
	for args, want := range cases {
		if res := a.pureRun(ctx, s, fileCall("e", "file_edit", args)); !strings.HasPrefix(res, want) {
			t.Fatalf("%s: %q, want %q", args, res, want)
		}
	}
	if len(cards) != 1 || readF(t, p) != before {
		t.Fatalf("a failed edit asked or wrote: %d cards", len(cards))
	}
}

// Ask and Auto ask before any write; Full access writes without a card; Plan mode never writes. A no holds for the
// rest of the turn: the next write and the next command that would ask get no card.
func TestPureWriteApprovalModes(t *testing.T) {
	a, s, _ := pureWriteApp(t, "ask")
	asked := 0
	pureWriteHook = func(p, d string) bool { asked++; return true }
	pureConfirmHook = func(string) bool { t.Fatal("a command card in a write test"); return false }
	for i, mode := range []string{"ask", "auto"} {
		a.prefs.Composer.Approval = mode
		if res := a.pureRun(withDeclines(context.Background()), s, fileCall("w", "file_write", `{"path":"m.txt","content":"`+mode+`\n"}`)); !strings.HasPrefix(res, "Wrote 1 line to m.txt") || asked != i+1 {
			t.Fatalf("%s: %q asked %d", mode, res, asked)
		}
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("w", "file_write", `{"path":"m.txt","content":"x\ny\n"}`)); res != "Wrote 2 lines to m.txt (it had 1)." {
		t.Fatalf("replace: %q", res)
	}
	a.prefs.Composer.Approval = "autopilot"
	asked = 0
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("w", "file_write", `{"path":"full.txt","content":"ok"}`)); !strings.HasPrefix(res, "Wrote 1 line to full.txt") || asked != 0 {
		t.Fatalf("full access: %q asked %d", res, asked)
	}
	a.prefs.Composer.WorkMode = "plan"
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("w", "file_write", `{"path":"plan.txt","content":"no"}`)); res != "Not written: Plan mode." {
		t.Fatalf("plan: %q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("w", "file_edit", `{"path":"full.txt","old_text":"ok","new_text":"no"}`)); res != "Not written: Plan mode." || readF(t, filepath.Join(a.prefs.Folder, "full.txt")) != "ok" {
		t.Fatalf("plan edit: %q", res)
	}
	if _, err := os.Stat(filepath.Join(a.prefs.Folder, "plan.txt")); err == nil {
		t.Fatal("Plan mode wrote a file")
	}
	// A decline holds for the turn.
	a.prefs.Composer.WorkMode = "build"
	a.prefs.Composer.Approval = "ask"
	asked = 0
	pureWriteHook = func(p, d string) bool { asked++; return false }
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, fileCall("w", "file_write", `{"path":"no.txt","content":"x"}`)); res != "Not written: the user declined this change." {
		t.Fatalf("decline: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("w", "file_write", `{"path":"no2.txt","content":"x"}`)); !strings.HasPrefix(res, "Not written: the user declined a file change earlier in this turn (no.txt)") {
		t.Fatalf("held write: %q", res)
	}
	if res := a.pureRun(ctx, s, shellCall("c", `{"command":"touch no3.txt"}`)); !strings.HasPrefix(res, "Not run: the user declined a file change earlier in this turn") {
		t.Fatalf("held command: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("r", "file_read", `{"path":"m.txt"}`)); pureNotRun(res) {
		t.Fatalf("a read after the no: %q", res)
	}
	if asked != 1 {
		t.Fatalf("cards after the no: %d", asked)
	}
	for _, f := range []string{"no.txt", "no2.txt", "no3.txt"} {
		if _, err := os.Stat(filepath.Join(a.prefs.Folder, f)); err == nil {
			t.Fatalf("%s was written after a no", f)
		}
	}
}

// The card carries the diff, offers no "Always allow", and folds on Stop like the others.
func TestPureWriteCardPayload(t *testing.T) {
	a := testApp(t)
	a.ctx = context.Background()
	var mu sync.Mutex
	var got map[string]any
	old := emit
	emit = func(_ context.Context, ev string, data ...any) {
		mu.Lock()
		defer mu.Unlock()
		if ev == "confirm" && len(data) > 0 {
			got, _ = data[0].(map[string]any)
		}
	}
	defer func() { emit = old }()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	go func() {
		done <- a.pureWriteConfirm(ctx, "Create this file?", "a.txt", "--- /dev/null\n+++ b/a.txt\n@@ -0,0 +1,1 @@\n+hi")
	}()
	for i := 0; i < 200; i++ {
		mu.Lock()
		ok := got != nil
		mu.Unlock()
		if ok {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if <-done {
		t.Fatal("Stop counted as yes")
	}
	mu.Lock()
	defer mu.Unlock()
	if got == nil || got["diff"] == nil || got["kind"] != "file" || got["always"] != nil || got["detail"] != "a.txt" {
		t.Fatalf("payload: %+v", got)
	}
}

// Other agents' names and argument keys reach file_write and file_edit; str_replace_editor goes by its command.
func TestPureWriteAliasesAndArgs(t *testing.T) {
	sent := []string{"run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit"}
	cases := []struct{ name, args, tool, want string }{
		{"write_file", `{"file_path":"a.txt","contents":"x"}`, "file_write", `{"content":"x","path":"a.txt"}`},
		{"create_file", `{"path":"a.txt","text":"x"}`, "file_write", `{"content":"x","path":"a.txt"}`},
		{"writeFile", `{"filePath":"a.txt","content":""}`, "file_write", `{"content":"","path":"a.txt"}`},
		{"functions.file_write", `{"path":"a.txt","content":"x"}`, "file_write", `{"content":"x","path":"a.txt"}`},
		{"edit_file", `{"file_path":"a.go","old_string":"a","new_string":"b"}`, "file_edit", `{"new_text":"b","old_text":"a","path":"a.go"}`},
		{"str_replace", `{"path":"a.go","old_str":"a","new_str":"b"}`, "file_edit", `{"new_text":"b","old_text":"a","path":"a.go"}`},
		{"replace_in_file", `{"path":"a.go","old_text":"a","new_text":"b"}`, "file_edit", `{"new_text":"b","old_text":"a","path":"a.go"}`},
		{"apply_edit", `{"path":"a.go","old_str":"a","new_str":""}`, "file_edit", `{"new_text":"","old_text":"a","path":"a.go"}`},
		{"search_replace", `{"file_path":"a.go","old_string":"a","new_string":"b"}`, "file_edit", `{"new_text":"b","old_text":"a","path":"a.go"}`},
		{"str_replace_editor", `{"command":"str_replace","path":"a.go","old_str":"a","new_str":"b"}`, "file_edit", `{"new_text":"b","old_text":"a","path":"a.go"}`},
		{"str_replace_editor", `{"command":"create","path":"a.go","file_text":"x"}`, "file_write", `{"content":"x","path":"a.go"}`},
		{"str_replace_editor", `{"command":"view","path":"a.go"}`, "file_read", `{"path":"a.go"}`},
	}
	for _, c := range cases {
		out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", c.name, c.args)}, sent...)
		if len(out) != 1 || out[0].Function.Name != c.tool || out[0].Function.Arguments != c.want {
			t.Fatalf("%s %s → %s %s, want %s %s", c.name, c.args, out[0].Function.Name, out[0].Function.Arguments, c.tool, c.want)
		}
	}
	// Without the write tools sent (Stage 2), write_file is not one of ours.
	out, _ := pureFixCalls([]llm.ToolCall{fileCall("x", "write_file", `{"path":"a"}`)}, "run_shell", "file_read", "file_list", "file_search")
	if out[0].Function.Name == "file_write" {
		t.Fatal("write_file mapped with no write tool sent")
	}
}

// pureWritesOn = false is the 0.32.x set exactly; on, the two schemas stay short and give no instruction.
func TestPureWritesOffIsStage2(t *testing.T) {
	names := func() string {
		var n []string
		for _, t := range pureWriteSet() {
			n = append(n, t.Function.Name)
		}
		return strings.Join(n, ",")
	}
	if got := names(); got != "run_shell,file_read,file_list,file_search,file_write,file_edit" {
		t.Fatalf("on: %s", got)
	}
	old := pureWritesOn
	pureWritesOn = false
	defer func() { pureWritesOn = old }()
	if got := names(); got != "run_shell,file_read,file_list,file_search" {
		t.Fatalf("off: %s", got)
	}
	pureWritesOn = old
	b, _ := json.Marshal(pureWriteTools())
	if len(b) > 900 {
		t.Fatalf("write schemas are %d bytes", len(b))
	}
	for _, tl := range pureWriteTools() {
		d := strings.ToLower(tl.Function.Description)
		for _, w := range []string{"never", "must", "always", "should", "use this", "prefer", "when to", "don't"} {
			if strings.Contains(d, w) {
				t.Fatalf("%s description gives an instruction (%q): %q", tl.Function.Name, w, d)
			}
		}
	}
}

// The system line names the six tools sent, one clause each, as facts.
func TestPureSystemListsWriteTools(t *testing.T) {
	a := testApp(t)
	a.newEnv()
	line := pureToolsLine(a.pureTermFor(a.screen()), "run_shell", "file_read", "file_list", "file_search", "file_write", "file_edit")
	for _, want := range []string{"Six tools are connected in this chat: run_shell, which runs a command", "file_write, which creates or replaces a text file", "and file_edit, which replaces one exact piece of text in a file", "Nothing else is connected"} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q: %q", want, line)
		}
	}
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "use "} {
		if strings.Contains(strings.ToLower(line), w) {
			t.Fatalf("an instruction (%q), not a fact: %q", w, line)
		}
	}
}
