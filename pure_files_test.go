package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// pureFileApp is pureToolApp with the Stage 2 set sent: run_shell and the three file tools. (0.34.0: pureSet now
// adds the two write tools, so the Stage 2 set is pureReadSet.)
func pureFileApp(t *testing.T, mode string) (*App, *session, *tap) {
	t.Helper()
	a, s, tp := pureToolApp(t, mode)
	pureToolsHook = func() []llm.Tool { return pureReadSet() }
	return a, s, tp
}

func fileCall(id, name, args string) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type = id, "function"
	c.Function.Name = name
	c.Function.Arguments = args
	return c
}

// A file_read call (sent as read_file, as other agents name it) reads the real file; the next model call reads that
// result right after its own call; Auto doesn't ask, because file_read only reads.
func TestPureFileReadRunsForReal(t *testing.T) {
	a, s, tp := pureFileApp(t, "auto")
	if err := os.WriteFile(filepath.Join(a.prefs.Folder, "notes.txt"), []byte("first\nargus-stage-2\nthird\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pureConfirmHook = func(d string) bool { t.Fatalf("Auto asked before a read: %q", d); return false }
	n := 0
	var second []llm.Message
	var sent []string
	var sys string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		sys = msgs[0].Content
		sent = sent[:0]
		for _, x := range tl {
			sent = append(sent, x.Function.Name)
		}
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("r1", "read_file", `{"file_path":"notes.txt"}`)}, Finish: "tool_calls"}, nil
		}
		second = msgs
		o.OnText("Line 2 says argus-stage-2.")
		return &llm.Result{Text: "Line 2 says argus-stage-2.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "what's on line 2 of notes.txt?"})
	a.run(context.Background(), s)
	if n != 2 || tp.has("done") == "" || tp.has("error") != "" {
		t.Fatalf("calls %d evs %v", n, tp.evs)
	}
	if strings.Join(sent, ",") != "run_shell,file_read,file_list,file_search,ask_user,plan" { // + ask_user, the chat's question card (pure_ask.go), + plan (pure_loop.go)
		t.Fatalf("tools sent: %v", sent)
	}
	k := len(second)
	if k < 3 || len(second[k-2].ToolCalls) != 1 || second[k-2].ToolCalls[0].Function.Name != "file_read" ||
		second[k-1].Role != "tool" || second[k-1].ToolCallID != "r1" || !strings.Contains(second[k-1].Content, "2  argus-stage-2") {
		t.Fatalf("second call didn't read the real file: %+v", second)
	}
	if !strings.Contains(sys, "Five tools are connected in this chat: run_shell") || !strings.Contains(sys, "file_read") {
		t.Fatalf("system line: %q", sys)
	}
	if strings.Contains(tp.has("done"), "unbacked") {
		t.Fatal("tagged a reply that had a read behind it")
	}
	// The next turn keeps the read with its result (the keep-list has the file tools).
	h := pureHistory(s.hist, "run_shell", "file_read", "file_list", "file_search")
	found := false
	for i, m := range h {
		if len(m.ToolCalls) == 1 && m.ToolCalls[0].Function.Name == "file_read" && i+1 < len(h) && h[i+1].ToolCallID == "r1" {
			found = true
		}
	}
	if !found {
		t.Fatalf("history lost the read: %+v", h)
	}
}

// File tools never ask, in any mode: they only read. Plan mode reads too.
func TestPureFileToolsApproval(t *testing.T) {
	a, s, _ := pureFileApp(t, "ask")
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "a.txt"), []byte("hello\n"), 0o644)
	var asked []string
	pureConfirmHook = func(d string) bool { asked = append(asked, d); return false }
	for _, mode := range []string{"ask", "auto", "autopilot"} {
		a.prefs.Composer.Approval = mode
		for _, c := range []llm.ToolCall{
			fileCall("2", "file_read", `{"path":"a.txt"}`),
			fileCall("3", "file_list", `{}`),
			fileCall("4", "file_search", `{"pattern":"hello"}`),
		} {
			if res := a.pureRun(context.Background(), s, c); strings.HasPrefix(res, "Not run:") {
				t.Fatalf("%s %s: %q", mode, c.Function.Name, res)
			}
		}
	}
	if len(asked) != 0 {
		t.Fatalf("a read asked: %v", asked)
	}
	// Commands still ask in Ask mode.
	a.prefs.Composer.Approval = "ask"
	if res := a.pureRun(context.Background(), s, shellCall("c", `{"command":"ls"}`)); !strings.HasPrefix(res, "Not run: the user declined") || len(asked) != 1 {
		t.Fatalf("command in Ask: %q %v", res, asked)
	}
	a.prefs.Composer.WorkMode = "plan"
	a.prefs.Composer.Approval = "auto"
	if res := a.pureRun(context.Background(), s, fileCall("5", "file_search", `{"pattern":"hello"}`)); !strings.Contains(res, "a.txt:1: hello") {
		t.Fatalf("plan: %q", res)
	}
	// Missing arguments are answered with what the tool takes.
	if res := a.pureRun(context.Background(), s, fileCall("6", "file_read", `{}`)); !strings.HasPrefix(res, "Not run: the call had no path") {
		t.Fatalf("no path: %q", res)
	}
	if res := a.pureRun(context.Background(), s, fileCall("7", "file_search", `{"path":"."}`)); !strings.HasPrefix(res, "Not run: the call had no pattern") {
		t.Fatalf("no pattern: %q", res)
	}
	// Read-only file tools never write: the folder holds only what the test put there.
	ents, _ := os.ReadDir(a.prefs.Folder)
	if len(ents) != 1 {
		t.Fatalf("a read changed the folder: %v", ents)
	}
}

// With the file tools off (or a model sent run_shell alone) a file call is still the 0.31.0 fact.
func TestPureFilesOffIsStage1(t *testing.T) {
	old := pureFilesOn
	pureFilesOn = false
	defer func() { pureFilesOn = old }()
	if got := pureSet(); len(got) != 1 || got[0].Function.Name != "run_shell" {
		t.Fatalf("off sends %v", got)
	}
	a, s, _ := pureToolApp(t, "autopilot")
	if res := a.pureRun(context.Background(), s, fileCall("1", "file_read", `{"path":"x"}`)); !strings.Contains(res, "no tool called file_read") {
		t.Fatalf("off: %q", res)
	}
	if line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}); !strings.HasPrefix(line, "One tool is connected in this chat: run_shell") {
		t.Fatalf("off line: %q", line)
	}
}

// Names and argument shapes other agents use reach the three tools as {path, offset, limit}, {path, depth, glob} and
// {pattern, path, glob}.
func TestPureFileAliasesAndArgs(t *testing.T) {
	sent := []string{"run_shell", "file_read", "file_list", "file_search"}
	cases := []struct{ name, args, want, wantArgs string }{
		{"read_file", `{"file_path":"a.go"}`, "file_read", `{"path":"a.go"}`},
		{"functions.read_file", `{"target_file":"a.go","start_line":10,"end_line":19}`, "file_read", `{"limit":10,"offset":10,"path":"a.go"}`},
		{"view", `{"path":"a.go","view_range":[5,9]}`, "file_read", `{"limit":5,"offset":5,"path":"a.go"}`},
		{"cat", `{"command":"cat -n main.go"}`, "file_read", `{"path":"main.go"}`},
		{"ReadFile", `"main.go"`, "file_read", `{"path":"main.go"}`},
		{"ls", `{"dir":"src","max_depth":3}`, "file_list", `{"depth":3,"path":"src"}`},
		{"list_dir", `{"relative_workspace_path":"."}`, "file_list", `{"path":"."}`},
		{"glob", `{"pattern":"**/*.go"}`, "file_list", `{"glob":"**/*.go"}`},
		{"grep", `{"query":"TODO","include":"*.js","path":"web"}`, "file_search", `{"glob":"*.js","path":"web","pattern":"TODO"}`},
		{"grep_search", `{"regex":"func main"}`, "file_search", `{"pattern":"func main"}`},
		{"search_files", `{"command":"grep TODO src"}`, "file_search", `{"path":"src","pattern":"TODO"}`},
		{"bash", `{"cmd":"ls"}`, "run_shell", `{"command":"ls"}`},
		{"file_read", `{"path":"x"}`, "file_read", `{"path":"x"}`},
	}
	for _, c := range cases {
		got, _ := pureFixCalls([]llm.ToolCall{fileCall("", c.name, c.args)}, sent...)
		if len(got) != 1 || got[0].Function.Name != c.want || got[0].Function.Arguments != c.wantArgs {
			t.Errorf("%s %s: got %s %s, want %s %s", c.name, c.args, got[0].Function.Name, got[0].Function.Arguments, c.want, c.wantArgs)
		}
	}
	// Sent run_shell alone, a read_file call stays what it is (and is answered as not connected).
	got, _ := pureFixCalls([]llm.ToolCall{fileCall("x", "read_file", `{"path":"a"}`)})
	if got[0].Function.Name != "read_file" {
		t.Fatalf("stage 1 mapped read_file: %+v", got)
	}
}

// A call written as text to read_file is recovered and runs as file_read.
func TestPureFileTextCallRuns(t *testing.T) {
	a, s, tp := pureFileApp(t, "auto")
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "t.md"), []byte("# from the text call\n"), 0o644)
	n := 0
	var last []llm.Message
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			txt := `<tool_call>{"name":"read_file","arguments":{"path":"t.md"}}</tool_call>`
			o.OnText(txt)
			return &llm.Result{Text: txt, Finish: "stop"}, nil
		}
		last = msgs
		o.OnText("It's a heading.")
		return &llm.Result{Text: "It's a heading.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "read t.md"})
	a.run(context.Background(), s)
	if n != 2 || strings.Contains(tp.out.String(), "tool_call") {
		t.Fatalf("calls %d out %q", n, tp.out.String())
	}
	if r := last[len(last)-1]; r.Role != "tool" || !strings.Contains(r.Content, "# from the text call") {
		t.Fatalf("text call didn't read the file: %+v", r)
	}
}

// glob finds files by name across folders; ** matches any depth.
func TestPureGlob(t *testing.T) {
	a, s, _ := pureFileApp(t, "auto")
	root := a.prefs.Folder
	for _, p := range []string{"main.go", "web/app.js", "internal/x/y.go", "node_modules/z.go", "docs/README.md"} {
		_ = os.MkdirAll(filepath.Join(root, filepath.Dir(p)), 0o755)
		_ = os.WriteFile(filepath.Join(root, p), []byte("x"), 0o644)
	}
	calls, _ := pureFixCalls([]llm.ToolCall{fileCall("g", "glob", `{"pattern":"**/*.go"}`)}, pureFileNames...)
	res := a.pureRun(context.Background(), s, calls[0])
	for _, want := range []string{"main.go", "internal/x/y.go"} {
		if !strings.Contains(res, want) {
			t.Fatalf("glob missed %s: %q", want, res)
		}
	}
	if strings.Contains(res, "node_modules") || strings.Contains(res, "app.js") {
		t.Fatalf("glob matched too much: %q", res)
	}
	res = a.pureRun(context.Background(), s, fileCall("g2", "file_list", `{"glob":"*.{md,js}"}`))
	if !strings.Contains(res, "docs/README.md") || !strings.Contains(res, "web/app.js") {
		t.Fatalf("brace glob: %q", res)
	}
	if res := a.pureRun(context.Background(), s, fileCall("g3", "file_list", `{"glob":"*.rs"}`)); !strings.HasPrefix(res, "No files match *.rs") {
		t.Fatalf("no match: %q", res)
	}
}

// A long file comes back from the top, cut at a line, with the next offset stated as a fact; the old loop's hint
// text never reaches the model.
func TestPureFileCapKeepsTheStart(t *testing.T) {
	a, s, _ := pureFileApp(t, "auto")
	var b strings.Builder
	for i := 1; i <= 150; i++ {
		fmt.Fprintf(&b, "line %d %s\n", i, strings.Repeat("x", 120))
	}
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "big.txt"), []byte(b.String()), 0o644)
	res := a.pureRun(context.Background(), s, fileCall("b", "file_read", `{"path":"big.txt"}`))
	if len(res) > pureFileCap+100 || !strings.Contains(res, "    1  line 1 ") || !strings.Contains(res, "[result cut after line ") {
		t.Fatalf("cap: %d chars, end %q", len(res), res[max(0, len(res)-120):])
	}
	res = a.pureRun(context.Background(), s, fileCall("m", "file_read", `{"path":"missing.txt"}`))
	if strings.Contains(res, "hint") || !strings.Contains(res, "Error") {
		t.Fatalf("missing: %q", res)
	}
	// Without a limit a read returns pureReadLines lines and says where the rest starts.
	var c strings.Builder
	for i := 1; i <= 300; i++ {
		fmt.Fprintf(&c, "%d\n", i)
	}
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "long.txt"), []byte(c.String()), 0o644)
	res = a.pureRun(context.Background(), s, fileCall("l", "file_read", `{"path":"long.txt"}`))
	if !strings.Contains(res, "  200  200") || strings.Contains(res, "  201  201") || !strings.Contains(res, "offset=201") {
		t.Fatalf("default limit: %q", res[max(0, len(res)-200):])
	}
}

// The system line names every tool sent, one clause each, states facts only and names no home folder.
func TestPureSystemListsFileTools(t *testing.T) {
	home, _ := os.UserHomeDir()
	a := testApp(t)
	a.prefs.Folder = filepath.Join(home, "Projects", "x")
	a.newEnv()
	line := pureToolsLine(a.pureTermFor(a.screen()), "run_shell", "file_read", "file_list", "file_search")
	for _, want := range []string{"Four tools are connected in this chat: run_shell, which runs a command", "file_read, which returns", "file_list, which lists", "and file_search, which searches", "Nothing else is connected"} {
		if !strings.Contains(line, want) {
			t.Fatalf("missing %q: %q", want, line)
		}
	}
	if home != "" && home != "/" && strings.Contains(line, home) {
		t.Fatalf("home folder named: %q", line)
	}
	for _, w := range []string{"never", "don't", "must", "always", "should", "please", "use "} {
		if strings.Contains(strings.ToLower(line), w) {
			t.Fatalf("an instruction (%q), not a fact: %q", w, line)
		}
	}
	// The schemas stay short: every word is sent on every call.
	b, _ := json.Marshal(pureReadSet())
	if len(b) > 1880 { // 1800 until file_search's wait (Dec 2026)
		t.Fatalf("tool schemas are %d bytes", len(b))
	}
	for _, tl := range pureSet() {
		d := strings.ToLower(tl.Function.Description)
		for _, w := range []string{"never", "must", "always", "should", "use this", "prefer"} {
			if strings.Contains(d, w) {
				t.Fatalf("%s description gives an instruction (%q): %q", tl.Function.Name, w, d)
			}
		}
	}
}

// Stop while an approval card waits: the card is told it's gone (the screen folds it to "Stopped").
func TestPureConfirmGoneOnStop(t *testing.T) {
	a := testApp(t)
	a.ctx = context.Background()
	var mu sync.Mutex
	var evs []string
	old := emit
	emit = func(_ context.Context, ev string, data ...any) { mu.Lock(); evs = append(evs, ev); mu.Unlock() }
	defer func() { emit = old }()
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool, 1)
	go func() { got <- a.pureConfirmCard(ctx, "Read this file?", "a.txt", "") }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	if v := <-got; v {
		t.Fatal("Stop counted as yes")
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Join(evs, ",") != "confirm,confirm_gone" {
		t.Fatalf("events: %v", evs)
	}
}

// 0.32.2: once the user declines a command, the rest of the turn shows no more command cards (a retry as sh -c gets
// the fact instead); reads still run; the next turn asks again.
func TestPureDeclineHoldsForTheTurn(t *testing.T) {
	a, s, _ := pureFileApp(t, "ask")
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "a.txt"), []byte("hello\n"), 0o644)
	var asked []string
	pureConfirmHook = func(d string) bool { asked = append(asked, d); return false }
	n := 0
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("c1", `{"command":"echo hi > hello.txt"}`)}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("c2", `{"command":"sh -c 'echo hi > hello.txt'"}`)}, Finish: "tool_calls"}, nil
		case 3:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("r1", "file_read", `{"path":"a.txt"}`)}, Finish: "tool_calls"}, nil
		}
		o.OnText("I didn't create it.")
		return &llm.Result{Text: "I didn't create it.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "create hello.txt"})
	a.run(context.Background(), s)
	if len(asked) != 1 || asked[0] != "echo hi > hello.txt" {
		t.Fatalf("cards shown: %v", asked)
	}
	if len(results) != 3 || !strings.HasPrefix(results[0], "Not run: the user declined this command") ||
		!strings.HasPrefix(results[1], "Not run: the user declined a command earlier in this turn") || !strings.Contains(results[2], "hello") {
		t.Fatalf("results: %q", results)
	}
	if _, err := os.Stat(filepath.Join(a.prefs.Folder, "hello.txt")); err == nil {
		t.Fatal("a declined command ran")
	}
	// A new turn asks again.
	asked = nil
	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("c3", `{"command":"echo hi > hello.txt"}`)); !strings.HasPrefix(res, "Not run: the user declined this command") || len(asked) != 1 {
		t.Fatalf("next turn: %q %v", res, asked)
	}
}
