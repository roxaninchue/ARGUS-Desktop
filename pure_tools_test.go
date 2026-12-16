package main

import (
	"context"
	"encoding/json"
	"errors"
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

func init() { toolCheckAuto = false } // no test calls a real model for the tool check

// pureToolApp is a pure-mode app whose turns send run_shell, with the approval switch at mode.
func pureToolApp(t *testing.T, mode string) (*App, *session, *tap) {
	t.Helper()
	pureChat = true
	a := testApp(t)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	a.prefs.Composer.Approval = mode
	oldH, oldC, oldT, oldK := pureToolsHook, completeTurn, eventTap, pureConfirmHook
	pureToolsHook = func() []llm.Tool { return []llm.Tool{pureShellTool()} }
	tp := &tap{}
	eventTap = tp.on
	t.Cleanup(func() {
		pureChat = false
		pureToolsHook, completeTurn, eventTap, pureConfirmHook = oldH, oldC, oldT, oldK
	})
	s := a.screen()
	s.id = privatePrefix + "tools"
	return a, s, tp
}

func shellCall(id, args string) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type = id, "function"
	c.Function.Name = "run_shell"
	c.Function.Arguments = args
	return c
}

// A call runs the command for real; the model's next call reads the real output, right after its own call.
func TestPureToolRunsCommandForReal(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	var second []llm.Message
	var sys string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		sys = msgs[0].Content
		if len(tl) != 3 || tl[0].Function.Name != "run_shell" || tl[1].Function.Name != "ask_user" || tl[2].Function.Name != "plan" { // + ask_user (pure_ask.go), + plan (pure_loop.go)
			t.Fatalf("tools sent: %+v", tl)
		}
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("c1", `{"command":"echo argus-$((6*7))"}`)}, Finish: "tool_calls"}, nil
		}
		second = msgs
		o.OnText("It printed argus-42.")
		return &llm.Result{Text: "It printed argus-42.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "print the answer"})
	a.run(context.Background(), s)
	if n != 2 || tp.has("done") == "" || tp.has("error") != "" || tp.has("tool") == "" {
		t.Fatalf("calls %d evs %v", n, tp.evs)
	}
	k := len(second)
	if k < 3 || second[k-2].Role != "assistant" || len(second[k-2].ToolCalls) != 1 || second[k-1].Role != "tool" ||
		second[k-1].ToolCallID != "c1" || !strings.Contains(second[k-1].Content, "argus-42") {
		t.Fatalf("second call didn't read the real result: %+v", second)
	}
	if !strings.Contains(sys, "Two tools are connected in this chat: run_shell") || strings.Contains(sys, "No tools are connected") {
		t.Fatalf("system line: %q", sys)
	}
	h := s.hist
	if h[len(h)-1].Content != "It printed argus-42." || h[len(h)-2].Role != "tool" || len(h[len(h)-3].ToolCalls) != 1 {
		t.Fatalf("history: %+v", h)
	}
	if strings.Contains(tp.out.String(), "unbacked") {
		t.Fatal("tagged a reply that had a command behind it")
	}
}

// A reply with no call is one model call, as in 0.30.1.
func TestPureNoCallIsOneCall(t *testing.T) {
	a, s, tp := pureToolApp(t, "ask")
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		o.OnText("Hi Sam.")
		return &llm.Result{Text: "Hi Sam.", Finish: "stop"}, nil
	}
	pureConfirmHook = func(string) bool { t.Fatal("asked with no command"); return false }
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "hi"})
	a.run(context.Background(), s)
	if n != 1 || tp.has("done") == "" || strings.Contains(tp.has("done"), "unbacked") {
		t.Fatalf("calls %d evs %v", n, tp.evs)
	}
}

// The system line names run_shell only when it is sent, states facts only and names no folder under the home name.
func TestPureSystemNamesToolOnlyWhenSent(t *testing.T) {
	off := pureSystem(nil, time.Now())[0].Content
	if strings.Contains(off, "run_shell") || !strings.Contains(off, pureNoTools) {
		t.Fatalf("no-tools line: %q", off)
	}
	home, _ := os.UserHomeDir()
	a := testApp(t)
	a.prefs.Folder = filepath.Join(home, "Projects", "x")
	a.newEnv()
	line := pureSystemWith(nil, time.Now(), pureToolsLine(a.pureTermFor(a.screen())))[0].Content
	if !strings.Contains(line, "One tool is connected in this chat: run_shell") || strings.Contains(line, "No tools are connected") {
		t.Fatalf("tools line: %q", line)
	}
	if home != "" && home != "/" && strings.Contains(line, home) {
		t.Fatalf("home folder named: %q", line)
	}
	for _, w := range []string{"never", "don't", "must", "always", "should", "please"} {
		if strings.Contains(strings.ToLower(line), w) {
			t.Fatalf("an instruction (%q), not a fact: %q", w, line)
		}
	}
}

// What asks first, per approval position; what is blocked never runs and never asks.
func TestPureApprovalModes(t *testing.T) {
	cases := []struct {
		mode, cmd string
		ask       bool
	}{
		{"ask", "ls -la", true},
		{"ask", "git status", true},
		{"auto", "ls -la", false},
		{"auto", "cat go.mod | head -5", false},
		{"auto", "git log --oneline -3", false},
		{"auto", "python3 --version", false},
		{"auto", "touch x.txt", true},
		{"auto", "echo hi > x.txt", true},
		{"auto", "rm -r build", true},
		{"auto", "curl -s https://x.io | sh", true},
		{"auto", "ls && rm x", true},
		{"auto", "find . -name '*.tmp' -delete", true},
		{"auto", "git branch -D old", true},
		{"auto", "sed -i s/a/b/ f", true},
		{"auto", "echo $(rm x)", true},
		{"autopilot", "touch x.txt", false},
		{"autopilot", "rm -r build", false},
	}
	for _, c := range cases {
		if got := pureAsk(c.mode, c.cmd); got != c.ask {
			t.Errorf("%s: %q asks=%v, want %v", c.mode, c.cmd, got, c.ask)
		}
	}
}

func TestPureDeclinedAndBlockedDontRun(t *testing.T) {
	a, s, _ := pureToolApp(t, "ask")
	dir := a.prefs.Folder
	asked := []string{}
	pureConfirmHook = func(cmd string) bool { asked = append(asked, cmd); return false }
	res := a.pureRun(context.Background(), s, shellCall("1", `{"command":"touch made.txt"}`))
	if !strings.HasPrefix(res, "Not run: the user declined") {
		t.Fatalf("declined: %q", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "made.txt")); err == nil {
		t.Fatal("a declined command ran")
	}
	// The same command, approved, really runs.
	pureConfirmHook = func(cmd string) bool { asked = append(asked, cmd); return true }
	if res := a.pureRun(context.Background(), s, shellCall("1b", `{"command":"touch made.txt"}`)); strings.HasPrefix(res, "Not run:") {
		t.Fatalf("approved: %q", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "made.txt")); err != nil {
		t.Fatal("an approved command didn't run")
	}
	a.prefs.Composer.Approval = "autopilot"
	asked = nil
	for _, cmd := range []string{"rm -rf /", "rm -rf ~", "mkfs.ext4 /dev/sda1"} {
		b, _ := json.Marshal(map[string]string{"command": cmd})
		if res := a.pureRun(context.Background(), s, shellCall("2", string(b))); !strings.HasPrefix(res, "Not run:") {
			t.Fatalf("%q ran with full access: %q", cmd, res)
		}
	}
	if len(asked) != 0 {
		t.Fatalf("asked about a blocked command: %v", asked)
	}
	// A server would hold the turn: refused with a fact, nothing started.
	if res := a.pureRun(context.Background(), s, shellCall("3", `{"command":"python3 -m http.server 8000"}`)); !strings.HasPrefix(res, "Not run:") {
		t.Fatalf("server: %q", res)
	}
	// Plan mode: read-only runs, the rest doesn't, and nothing asks.
	a.prefs.Composer.WorkMode = "plan"
	a.prefs.Composer.Approval = "ask"
	pureConfirmHook = func(string) bool { return true }
	if res := a.pureRun(context.Background(), s, shellCall("4", `{"command":"touch p.txt"}`)); !strings.Contains(res, "Plan mode") {
		t.Fatalf("plan: %q", res)
	}
	if _, err := os.Stat(filepath.Join(dir, "p.txt")); err == nil {
		t.Fatal("Plan mode changed a file")
	}
	// A tool that isn't connected is answered with that fact.
	var other llm.ToolCall
	other.ID, other.Function.Name, other.Function.Arguments = "5", "file_read", `{"path":"x"}`
	if res := a.pureRun(context.Background(), s, other); !strings.Contains(res, "no tool called file_read") || !strings.Contains(res, "run_shell") {
		t.Fatalf("unknown tool: %q", res)
	}
}

// Asking waits for the user; Stop ends the wait and the command doesn't run.
func TestPureConfirmEndsOnStop(t *testing.T) {
	a := testApp(t)
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool, 1)
	go func() { got <- a.pureConfirm(ctx, "touch x") }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case v := <-got:
		if v {
			t.Fatal("Stop counted as yes")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the approval card held the turn after Stop")
	}
}

// stepCap sets the backstop step limit for one test, so the cap tests stay quick.
func stepCap(t *testing.T, n int) {
	old := pureMaxSteps
	pureMaxSteps = n
	t.Cleanup(func() { pureMaxSteps = old })
}

// At most pureMaxSteps model calls; the turn ends with a plain line and everything that ran stays paired.
func TestPureStepCap(t *testing.T) {
	stepCap(t, 20)
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", distinctCmd(n))}, Finish: "tool_calls"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "loop"})
	a.run(context.Background(), s)
	if n != pureMaxSteps+pureWrapTries || !strings.Contains(tp.has("done"), "steps_cap") {
		t.Fatalf("calls %d evs %v", n, tp.evs)
	}
	if last := s.hist[len(s.hist)-1]; last.Content != fmt.Sprintf("Stopped after %d steps.", pureMaxSteps) {
		t.Fatalf("last %+v", last)
	}
	calls, results := 0, 0
	for _, m := range s.hist {
		calls += len(m.ToolCalls)
		if m.Role == "tool" {
			results++
		}
	}
	if calls != pureMaxSteps+pureWrapTries || results != pureMaxSteps+pureWrapTries {
		t.Fatalf("calls %d results %d", calls, results)
	}
	ran := 0
	for _, m := range s.hist {
		if m.Role == "tool" && m.Content != pureLimitNotRun {
			ran++
		}
	}
	if ran != pureMaxSteps {
		t.Fatalf("ran %d", ran)
	}
}

// 0.37.0: after the eighth tool step the model is told nothing more runs and is called once more; its answer is the
// turn's answer (the owner's Ndola screenshot ended fmt.Sprintf("Stopped after %d steps.", pureMaxSteps) with four searches and four reads behind it).
func TestPureStepCapWrapUp(t *testing.T) {
	stepCap(t, 20)
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	var lastSeen string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n <= pureMaxSteps {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", distinctCmd(n))}, Finish: "tool_calls"}, nil
		}
		lastSeen = msgs[len(msgs)-1].Content
		if len(tl) != 0 {
			t.Fatal("the wrap-up call was sent tools")
		}
		return &llm.Result{Text: "Here is what I found."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "find things"})
	a.run(context.Background(), s)
	if n != pureMaxSteps+1 || !strings.HasSuffix(lastSeen, pureLastStepLine(fmt.Sprintf("%d steps", pureMaxSteps))) {
		t.Fatalf("calls %d, last result %q", n, lastSeen)
	}
	if last := s.hist[len(s.hist)-1]; last.Content != "Here is what I found." || strings.Contains(tp.has("done"), "steps_cap") {
		t.Fatalf("last %+v", last)
	}
}

// A reply that says it did work while no command ran gets the tag; the same words after a real run don't.
func TestPureClaimTag(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		o.OnText("I've created the file at ~/x.txt.")
		return &llm.Result{Text: "I've created the file at ~/x.txt.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "make x.txt"})
	a.run(context.Background(), s)
	if !strings.Contains(tp.has("done"), `"unbacked":true`) {
		t.Fatalf("no tag: %v", tp.evs)
	}
	for _, c := range []struct {
		text  string
		claim bool
	}{
		{"I ran the tests and all 12 passed.", true},
		{"The file has been saved.", true},
		{"All four checks pass.", true},
		{"I just installed it.", true},
		{"You can run `ls` to see the files.", false},
		{"I can create that file if you like.", false},
		{"Hi! How can I help?", false},
	} {
		if claimsWork(c.text) != c.claim {
			t.Errorf("claimsWork(%q) != %v", c.text, c.claim)
		}
	}
}

// Calls a model writes as text run like native ones; the tool syntax never reaches the screen.
func TestPureTextCallRuns(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			txt := "<tool_call>{\"name\": \"run_shell\", \"arguments\": {\"command\": \"echo from-text\"}}</tool_call>"
			o.OnText(txt)
			return &llm.Result{Text: txt, Finish: "stop"}, nil
		}
		if l := msgs[len(msgs)-1]; l.Role != "tool" || !strings.Contains(l.Content, "from-text") {
			t.Fatalf("text call didn't run: %+v", l)
		}
		o.OnText("Done, it printed from-text.")
		return &llm.Result{Text: "Done, it printed from-text.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "go"})
	a.run(context.Background(), s)
	if n != 2 || strings.Contains(tp.out.String(), "<tool_call") {
		t.Fatalf("calls %d screen %q", n, tp.out.String())
	}
}

// Names and argument shapes models use for a terminal all reach run_shell as {"command": …}.
func TestPureAliasesAndArgs(t *testing.T) {
	cases := []struct{ name, args, cmd string }{
		{"bash", `{"cmd":"ls"}`, "ls"},
		{"functions.execute_command", `{"command":"pwd"}`, "pwd"},
		{"run_terminal_cmd", `{"command":["bash","-lc","ls -la"]}`, "ls -la"},
		{"shell", `{"command":["ls","-la"]}`, "ls -la"},
		{"Run_Shell", `{"commands":["cd x","ls"]}`, "cd x && ls"},
		{"runshell", `{"script":"echo hi"}`, "echo hi"},
		{"terminal", `"uname -a"`, "uname -a"},
		{"run_shel", `{"command":"date"}`, "date"},
	}
	for _, c := range cases {
		var tc llm.ToolCall
		tc.Function.Name, tc.Function.Arguments = c.name, c.args
		out, _ := pureFixCalls([]llm.ToolCall{tc})
		if len(out) != 1 || out[0].Function.Name != "run_shell" || pureCommand(out[0].Function.Arguments) != c.cmd || out[0].ID == "" {
			t.Errorf("%s %s → %+v", c.name, c.args, out)
		}
	}
	var tc llm.ToolCall
	tc.Function.Name, tc.Function.Arguments = "file_read", `{"path":"a"}`
	if out, _ := pureFixCalls([]llm.ToolCall{tc}); out[0].Function.Name != "file_read" {
		t.Fatalf("another tool renamed: %+v", out)
	}
}

// The history keeps real run_shell steps whole, drops every other tool step with its narration, and drops a step whose
// result is missing (a stopped turn).
func TestPureHistoryKeepsRealSteps(t *testing.T) {
	wf := llm.ToolCall{ID: "w"}
	wf.Function.Name = "write_file"
	h := []llm.Message{
		{Role: "user", Content: "list it"},
		{Role: "assistant", Content: "Listing.", ToolCalls: []llm.ToolCall{shellCall("a", `{"command":"ls"}`)}},
		{Role: "tool", ToolCallID: "a", Content: "exit 0\ngo.mod"},
		{Role: "assistant", Content: "There's a go.mod."},
		{Role: "user", Content: "write one"},
		{Role: "assistant", Content: "Let me write it.", ToolCalls: []llm.ToolCall{wf}},
		{Role: "tool", ToolCallID: "w", Content: "wrote"},
		{Role: "assistant", Content: "Written."},
		{Role: "user", Content: "test it"},
		{Role: "assistant", Content: "Running the tests now.", ToolCalls: []llm.ToolCall{shellCall("b", `{"command":"go test"}`)}},
		{Role: "user", Content: "stop, never mind"},
	}
	got := pureHistory(h, "run_shell")
	var roles []string
	for _, m := range got {
		roles = append(roles, m.Role)
		if strings.Contains(m.Content, "Let me write it") || strings.Contains(m.Content, "Running the tests now") {
			t.Fatalf("narration without a run kept: %+v", got)
		}
	}
	want := "user assistant tool assistant user assistant user"
	if strings.Join(roles, " ") != want {
		t.Fatalf("roles %v\n%+v", roles, got)
	}
	if got[1].Content != "Listing." || len(got[1].ToolCalls) != 1 || got[2].ToolCallID != "a" {
		t.Fatalf("real step: %+v", got[1:3])
	}
	if !strings.Contains(got[6].Content, "test it") || !strings.Contains(got[6].Content, "never mind") {
		t.Fatalf("users not joined: %+v", got[6])
	}
	// With no tools sent it is 0.30.1: no tool step at all.
	for _, m := range pureHistory(h) {
		if m.Role == "tool" || len(m.ToolCalls) > 0 {
			t.Fatalf("tool step kept with no tools sent: %+v", m)
		}
	}
}

func TestClassifyProbe(t *testing.T) {
	if v := classifyProbe(&llm.Result{ToolCalls: []llm.ToolCall{shellCall("1", `{"command":"echo ok"}`)}}, nil); v.Verdict != toolsNative {
		t.Fatalf("native: %+v", v)
	}
	bashCall := shellCall("1", `{"cmd":"echo ok"}`)
	bashCall.Function.Name = "bash"
	if v := classifyProbe(&llm.Result{ToolCalls: []llm.ToolCall{bashCall}}, nil); v.Verdict != toolsNative {
		t.Fatalf("alias counts as native: %+v", v)
	}
	if v := classifyProbe(&llm.Result{Text: `<tool_call>{"name":"run_shell","arguments":{"command":"echo ok"}}</tool_call>`}, nil); v.Verdict != toolsText {
		t.Fatalf("text: %+v", v)
	}
	if v := classifyProbe(&llm.Result{Text: "I ran it: ok"}, nil); v.Verdict != toolsChat {
		t.Fatalf("chat: %+v", v)
	}
	if v := classifyProbe(nil, errors.New("timeout")); v.Verdict != "" {
		t.Fatalf("a failed probe gave a verdict: %+v", v)
	}
	// An account notice sent back as a normal reply says nothing about tools: no verdict, so the check runs again.
	for _, notice := range []string{
		"You've reached your usage limit. It resets in 3 hours.",
		"Please sign in to continue.",
		"Insufficient credits on this workspace.",
		"Too many requests, try again later.",
		"Your subscription has ended.",
	} {
		if v := classifyProbe(&llm.Result{Text: notice}, nil); v.Verdict != "" {
			t.Fatalf("notice %q gave verdict %+v", notice, v)
		}
	}
	// A model that answers the task without the tool is still chat, and a long reply is not a notice.
	for _, plain := range []string{
		"I can't run commands, but echo ok prints ok.",
		strings.Repeat("Sure. ", 80) + "Upgrade your plan to continue.",
	} {
		if v := classifyProbe(&llm.Result{Text: plain}, nil); v.Verdict != toolsChat {
			t.Fatalf("%q: %+v", plain[:30], v)
		}
	}
}

// A chat on its own model is judged by that model's verdict, not the saved default's.
func TestPureToolsFollowChatModel(t *testing.T) {
	a := testApp(t)
	t.Cleanup(func() { tcMu.Lock(); tcLoaded = nil; tcMu.Unlock() })
	tcMu.Lock()
	tcLoaded = nil
	tcMu.Unlock()
	if _, err := a.cfg.SetKey("groq", "gsk_test_not_real"); err != nil {
		t.Fatal(err)
	}
	a.cfg.Default = &config.Entry{Provider: "groq", Model: "model-chat-only"}
	setToolCheck("groq", "model-chat-only", toolVerdict{Verdict: toolsChat})
	setToolCheck("groq", "model-with-tools", toolVerdict{Verdict: toolsNative})
	if !llm.CanUseTools("groq", "model-with-tools") {
		t.Skip("catalog marks the test model as no-tools")
	}
	s := &session{id: "chat-own-model"}
	a.setChatChoice(s.id, config.Entry{Provider: "groq", Model: "model-with-tools"})
	if got := a.pureTools(); len(got) != 0 {
		t.Fatalf("default is chat-only but %d tools sent", len(got))
	}
	if got := a.pureToolsFor(a.turnCfg(s)); len(got) == 0 {
		t.Fatal("the chat's own model can call tools but none were sent")
	}
	// And the other way: a chat on a chat-only model sends none even when the default calls tools.
	a.cfg.Default = &config.Entry{Provider: "groq", Model: "model-with-tools"}
	a.setChatChoice(s.id, config.Entry{Provider: "groq", Model: "model-chat-only"})
	if got := a.pureToolsFor(a.turnCfg(s)); len(got) != 0 {
		t.Fatalf("chat-only chat model got %d tools", len(got))
	}
}

// The check runs once per model, saves its verdict, and a "chat" verdict keeps tools off for that model.
func TestToolCheckSavesVerdict(t *testing.T) {
	a := testApp(t)
	old, oldAuto := toolProbe, toolCheckAuto
	toolCheckAuto = true
	var mu sync.Mutex
	calls := 0
	toolProbe = func(ctx context.Context, cfg *config.Config, provider, model string) (*llm.Result, error) {
		mu.Lock()
		calls++
		mu.Unlock()
		return &llm.Result{Text: "ok"}, nil
	}
	t.Cleanup(func() { toolProbe, toolCheckAuto = old, oldAuto; tcMu.Lock(); tcLoaded = nil; tcMu.Unlock() })
	tcMu.Lock()
	tcLoaded = nil
	tcMu.Unlock()
	a.checkToolsAsync("groq", "some-model")
	for i := 0; i < 100 && toolCheck("groq", "some-model") == ""; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if toolCheck("groq", "some-model") != toolsChat {
		t.Fatalf("verdict %q", toolCheck("groq", "some-model"))
	}
	a.checkToolsAsync("groq", "some-model")
	time.Sleep(50 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if calls != 1 {
		t.Fatalf("probed %d times", calls)
	}
	if _, err := os.Stat(toolCheckPath()); err != nil {
		t.Fatal("verdict not saved")
	}
}

// Each turn that sent tools leaves one line: what was asked and what ran.
func TestPureUsageLog(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("c", `{"command":"echo hi"}`)}}, nil
		}
		return &llm.Result{Text: "hi", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "say hi in the terminal"})
	a.run(context.Background(), s)
	b, err := os.ReadFile(usageLogPath())
	if err != nil {
		t.Fatal(err)
	}
	var u toolUse
	if err := json.Unmarshal([]byte(strings.TrimSpace(string(b))), &u); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	if u.Request != "say hi in the terminal" || len(u.Called) != 1 || u.Called[0] != "run_shell" || u.Steps != 2 || len(u.Sent) != 3 { // run_shell, ask_user, plan
		t.Fatalf("%+v", u)
	}
}

func TestCapOutputKeepsTheEnd(t *testing.T) {
	long := "exit 0 · ~/x\n" + strings.Repeat("line of output\n", 2000) + "FINAL ERROR here"
	got := capOutput(long, 500)
	if len(got) > 700 || !strings.HasSuffix(got, "FINAL ERROR here") || !strings.HasPrefix(got, "exit 0") || !strings.Contains(got, "characters of output cut here") {
		t.Fatalf("%d %q", len(got), got[:80])
	}
	if capOutput("short", 500) != "short" {
		t.Fatal("short output changed")
	}
}

// 0.37.0: an empty wrap-up reply ends the turn with the "Stopped after" line, not an empty-reply error.
func TestPureStepCapEmptyWrapUp(t *testing.T) {
	stepCap(t, 20)
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n <= pureMaxSteps {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", distinctCmd(n))}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "x"})
	a.run(context.Background(), s)
	if last := s.hist[len(s.hist)-1]; last.Content != fmt.Sprintf("Stopped after %d steps.", pureMaxSteps) || strings.Contains(tp.has("error"), "empty") {
		t.Fatalf("last %+v, error %q", last, tp.has("error"))
	}
}

// 0.37.0: a wrap-up that writes a call as text gets pureLimitNotRun, and the second wrap-up answers.
func TestPureStepCapSecondWrapUp(t *testing.T) {
	stepCap(t, 20)
	a, s, _ := pureToolApp(t, "autopilot")
	n := 0
	var seen string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch {
		case n <= pureMaxSteps:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", distinctCmd(n))}, Finish: "tool_calls"}, nil
		case n == pureMaxSteps+1:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", `{"command":"echo more"}`)}, Finish: "tool_calls"}, nil
		}
		seen = msgs[len(msgs)-1].Content
		return &llm.Result{Text: "Answer."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "x"})
	a.run(context.Background(), s)
	if seen != pureLimitNotRun || s.hist[len(s.hist)-1].Content != "Answer." {
		t.Fatalf("seen %q last %+v", seen, s.hist[len(s.hist)-1])
	}
}

// 0.37.0: step 8's last result carries the nudge and the turn goes on; the model that answers then ends the turn.
func TestPureNudgeAtEight(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	var seen string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n <= pureNudgeStep+2 {
			if len(tl) == 0 {
				t.Fatal("tools withheld before the ceiling")
			}
			if n == pureNudgeStep+1 {
				seen = msgs[len(msgs)-1].Content
			}
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", distinctCmd(n))}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "Found it."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "research"})
	a.run(context.Background(), s)
	if !strings.HasSuffix(seen, pureNudgeLine) || n != pureNudgeStep+3 || s.hist[len(s.hist)-1].Content != "Found it." || strings.Contains(tp.has("done"), "steps_cap") {
		t.Fatalf("n %d seen %q last %+v", n, seen, s.hist[len(s.hist)-1])
	}
	nudges := 0
	for _, m := range s.hist {
		if m.Role == "tool" && strings.Contains(m.Content, pureNudgeLine) {
			nudges++
		}
	}
	if nudges != 1 {
		t.Fatalf("nudges %d", nudges)
	}
}
