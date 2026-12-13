package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// agentApp is a pure app with a real agents.Manager whose model waits until release is closed (or the agent stops).
func agentApp(t *testing.T, mode string, cap int) (*App, *session, chan struct{}) {
	t.Helper()
	a, s, _ := pureWriteApp(t, mode)
	s.id = "chat-agents" // a normal chat: agent tools are sent
	a.envs = map[string]*tools.Env{}
	a.questions = map[string]chan string{}
	release := make(chan struct{})
	a.agents = agents.New(agents.Runtime{
		Complete: func(ctx context.Context, msgs []llm.Message, _ []llm.Tool) (*llm.Result, error) {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
			return &llm.Result{Text: "done"}, nil
		},
		Tools:  a.agentTools,
		Exec:   a.agentExec,
		System: func(ag *agents.Agent) string { return a.agentSystemLine(ag, time.Now()) },
		Check:  agentCheck,
	}, "", cap)
	m := a.agents
	t.Cleanup(func() {
		select {
		case <-release:
		default:
			close(release)
		}
		// Cleanups run last-registered first, so this ends the agents before pureToolApp's Cleanup puts the
		// shared hooks back; an agent still running would read them (go test -race).
		if !waitFor(3*time.Second, func() bool { r, q := m.Running(); return r == 0 && q == 0 }) {
			m.StopAll() // one parked on purpose (a question, a wait): cancel it and give it a moment to return
			time.Sleep(200 * time.Millisecond)
		}
	})
	return a, s, release
}

func waitUntil(t *testing.T, what string, cond func() bool) {
	t.Helper()
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func acall(name, args string) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type, c.Function.Name, c.Function.Arguments = "c1", "function", name, args
	return c
}

// ---------------- Step A ----------------

// An agent's system line is facts, like a bot's: Argus, a background task on a card, its folder, the OS, the tools,
// the date. None of the old rules prompts.
func TestAgentSystemLineIsPure(t *testing.T) {
	a, _, _ := agentApp(t, "auto", 2)
	dir := a.prefs.Folder
	for _, ag := range []*agents.Agent{
		{Handle: "fix", Task: "fix it", Folder: dir},
		{Handle: "scout", Task: "look", Folder: dir, Kind: agents.Specialist, Mode: "plan", Workdir: dir},
	} {
		line := a.agentSystemLine(ag, time.Now())
		low := strings.ToLower(line)
		for _, w := range []string{"never", "don't", "must", "always", "should", "please", "only when", "start your first reply", "work the task through", "finish with"} {
			if strings.Contains(low, w) {
				t.Errorf("an instruction (%q), not a fact: %q", w, line)
			}
		}
		for _, w := range []string{"You are " + "Argus", "background task", dir, osName(""), "ask_user", "Current date and time", pureDataFact} {
			if !strings.Contains(line, w) {
				t.Errorf("missing %q: %q", w, line)
			}
		}
		if strings.Contains(line, pureAgentStartName) || strings.Contains(line, "YOU ARE A") {
			t.Errorf("agent tools or old prompt in an agent's line: %q", line)
		}
	}
}

// An agent gets the pure chat's tools (no agent tools) plus ask_user; Plan narrows them to reads.
func TestAgentGetsPureTools(t *testing.T) {
	a, _, _ := agentApp(t, "auto", 2)
	pureToolsHook = func() []llm.Tool { return append(append(pureWriteSet(), pureStatusTools()...), pureAgentTools()...) }
	names := a.agentToolNames(&agents.Agent{Handle: "x", Folder: a.prefs.Folder})
	want := []string{pureShellName, pureReadName, pureWriteName, pureEditName, pureStatusName, "ask_user"}
	for _, w := range want {
		if !toolNamed(names, w) {
			t.Errorf("missing %s in %v", w, names)
		}
	}
	if toolNamed(names, pureAgentStartName) || toolNamed(names, pureAgentName) || toolNamed(names, "dispatch_agent") || toolNamed(names, "find_tools") {
		t.Errorf("agent or old tools: %v", names)
	}
	plan := a.agentToolNames(&agents.Agent{Handle: "p", Mode: "plan"})
	if toolNamed(plan, pureWriteName) || toolNamed(plan, pureShellName) || !toolNamed(plan, pureReadName) || !toolNamed(plan, pureStatusName) {
		t.Errorf("plan tools: %v", plan)
	}
}

// An agent's call runs through the chat's runner: a write is written for real with the chat's result; a tool it
// doesn't have and the agent tools get facts; nothing is told what to do.
func TestAgentCallsRunThroughPureRunner(t *testing.T) {
	a, _, _ := agentApp(t, "autopilot", 2)
	ag := &agents.Agent{Handle: "w", Folder: a.prefs.Folder}
	res := a.agentExec(context.Background(), ag, pureWriteName, `{"path":"note.txt","content":"hi\n"}`)
	if !strings.HasPrefix(res, "Wrote ") {
		t.Fatalf("write: %q", res)
	}
	if b, _ := os.ReadFile(filepath.Join(a.prefs.Folder, "note.txt")); string(b) != "hi\n" {
		t.Fatalf("file: %q", b)
	}
	if r := a.agentExec(context.Background(), ag, "dispatch_agent", `{}`); !strings.HasPrefix(r, "Not run:") {
		t.Fatalf("depth: %q", r)
	}
	if r := a.agentExec(context.Background(), ag, pureAgentStartName, `{"brief":"x"}`); !strings.HasPrefix(r, "Not run:") {
		t.Fatalf("depth: %q", r)
	}
	if r := a.agentExec(context.Background(), ag, "teleport", `{}`); !strings.HasPrefix(r, "Not run: there is no tool called teleport") {
		t.Fatalf("unknown: %q", r)
	}
	for _, r := range []string{res} {
		if strings.Contains(strings.ToLower(r), "you should") {
			t.Fatalf("instruction in a result: %q", r)
		}
	}
}

// Stop ends an agent's tool within the grace, even when the tool ignores ctx.
func TestAgentStopWithinGrace(t *testing.T) {
	a, _, _ := agentApp(t, "autopilot", 2)
	oldG, oldH := pureStopGrace, pureRunHook
	pureStopGrace = 50 * time.Millisecond
	pureRunHook = func(ctx context.Context, s *session, c llm.ToolCall) string {
		time.Sleep(3 * time.Second)
		return "late"
	}
	t.Cleanup(func() { pureStopGrace, pureRunHook = oldG, oldH })
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	t0 := time.Now()
	r := a.agentExec(ctx, &agents.Agent{Handle: "s", Folder: a.prefs.Folder}, pureShellName, `{"command":"sleep 5"}`)
	if !strings.HasPrefix(r, "Stopped by the user") || time.Since(t0) > time.Second {
		t.Fatalf("%q after %v", r, time.Since(t0))
	}
}

// An approval an agent's command needs shows on the agent's card (a.pending, agent waiting), not the chat's.
func TestAgentApprovalOnItsCard(t *testing.T) {
	a, _, release := agentApp(t, "ask", 2)
	pureConfirmHook = nil
	h, _, err := a.agents.Dispatch("asker", "run echo", nil, "chat-agents", a.prefs.Folder)
	if err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "running", func() bool { v, _ := a.agents.Get(h); return v.Status == agents.Running })
	ag := &agents.Agent{Handle: h, Folder: a.prefs.Folder}
	out := make(chan string, 1)
	go func() {
		out <- a.agentExec(context.Background(), ag, pureShellName, `{"command":"echo approved-here"}`)
	}()
	var ch chan int
	waitUntil(t, "a card", func() bool {
		a.mu.Lock()
		defer a.mu.Unlock()
		for _, c := range a.pending {
			ch = c
			return true
		}
		return false
	})
	if v, _ := a.agents.Get(h); v.Status != agents.Waiting {
		t.Fatalf("agent not waiting on its card: %s", v.Status)
	}
	ch <- 1
	if r := <-out; !strings.Contains(r, "approved-here") {
		t.Fatalf("result %q", r)
	}
	close(release)
}

// The receipt and the claim check ride on the result for the user; the message to the chat's model has neither.
func TestAgentReceiptOnResult(t *testing.T) {
	steps := []agents.Step{{Name: pureReadName, Args: `{"path":"a.go"}`, Result: "a.go (3 lines)", Done: true, Ms: 40}}
	c := agentCheck(steps, "I ran the tests and all tests pass.")
	if c == nil || !strings.HasPrefix(c.Line, "1 tool call") || len(c.Unproven) == 0 || len(c.Items) == 0 {
		t.Fatalf("check: %+v", c)
	}
	v := agents.View{Handle: "r", Status: agents.Done, Result: "I ran the tests.", ReceiptLine: c.Line, Unproven: c.Unproven, Receipt: c.Items}
	msg := agents.ResultMessage(v)
	if strings.Contains(msg, c.Line) || strings.Contains(msg, "Not backed") || strings.Contains(msg, "unproven") {
		t.Fatalf("receipt sent to the model: %s", msg)
	}
	b, _ := json.Marshal(v)
	if !strings.Contains(string(b), `"receipt_line"`) || !strings.Contains(string(b), `"unproven"`) {
		t.Fatalf("view json: %s", b)
	}
}

// ---------------- Step B ----------------

// agent_start and agent ride on a normal chat's tool turn; not a private chat, not a chat-only model, not an agent.
func TestAgentToolsOnPureTurns(t *testing.T) {
	a, s, _ := agentApp(t, "auto", 2)
	base := []llm.Tool{pureShellTool()}
	if got := a.withAgentTools(s, base); !toolSent(got, pureAgentStartName) || !toolSent(got, pureAgentName) {
		t.Fatal("normal chat: no agent tools")
	}
	if got := a.withAgentTools(&session{id: privatePrefix + "x"}, base); toolSent(got, pureAgentStartName) {
		t.Fatal("private chat got agent tools")
	}
	if got := a.withAgentTools(s, nil); len(got) != 0 {
		t.Fatal("chat-only model got agent tools")
	}
	if got := a.withAgentTools(&session{id: agentConv("x")}, base); toolSent(got, pureAgentStartName) {
		t.Fatal("an agent got agent tools")
	}
	for _, tl := range pureAgentTools() {
		low := strings.ToLower(tl.Function.Description)
		for _, w := range []string{"only when", "never", "should", "must", "always", "don't"} {
			if strings.Contains(low, w) {
				t.Errorf("%s description has %q: %s", tl.Function.Name, w, tl.Function.Description)
			}
		}
	}
}

// agent_start starts an agent that shows in the chat, echoes its brief, says queued with the position at the cap,
// and fails at once on a missing folder.
func TestAgentStartFacts(t *testing.T) {
	a, s, release := agentApp(t, "auto", 1)
	r := a.pureRun(context.Background(), s, acall(pureAgentStartName, `{"brief":"Count the lines of every Go file here"}`))
	if !strings.HasPrefix(r, `Started background agent "count-the-lines"`) || !strings.Contains(r, "Brief it got: Count the lines") {
		t.Fatalf("start: %q", r)
	}
	r2 := a.pureRun(context.Background(), s, acall(pureAgentStartName, `{"brief":"Count the lines again"}`))
	if !strings.Contains(r2, "Queued background agent") || !strings.Contains(r2, "number 1 in the queue") {
		t.Fatalf("queued: %q", r2)
	}
	if vs := a.agents.List(s.id); len(vs) != 2 {
		t.Fatalf("agents in the chat: %d", len(vs))
	}
	r3 := a.pureRun(context.Background(), s, acall(pureAgentStartName, `{"brief":"x","folder":"nope/here"}`))
	if !strings.HasPrefix(r3, "Not started: the folder ") || !strings.Contains(r3, filepath.Join("nope", "here")) {
		t.Fatalf("missing folder: %q", r3)
	}
	l := a.pureRun(context.Background(), s, acall(pureAgentName, `{"action":"list"}`))
	if !strings.Contains(l, "count-the-lines · running") || !strings.Contains(l, "queued") {
		t.Fatalf("list: %q", l)
	}
	if r := a.pureRun(context.Background(), s, acall(pureAgentName, `{"action":"stop","handle":"count-the-lines"}`)); r != `Stopped "count-the-lines".` {
		t.Fatalf("stop: %q", r)
	}
	if r := a.pureRun(context.Background(), s, acall(pureAgentName, `{"action":"message","handle":"nobody","text":"hi"}`)); !strings.HasPrefix(r, "Not run: no agent called") {
		t.Fatalf("message nobody: %q", r)
	}
	if r := a.pureRun(context.Background(), &session{id: privatePrefix + "p"}, acall(pureAgentStartName, `{"brief":"x"}`)); !strings.HasPrefix(r, "Not run:") {
		t.Fatalf("private: %q", r)
	}
	close(release)
}

// continue_stopped with nothing stopped is a fact; a stopped turn's stub goes to the agent with its history, files
// and the verifier's checks (the verifier stops); it expires after the next turn or 30 minutes.
func TestContinueStopped(t *testing.T) {
	a, s, release := agentApp(t, "auto", 3)
	// Gates are keyed by handle in a package-wide map; a gate left by an earlier run (go test -count=2) under the
	// same handle would stand in for this run's taken-over one.
	clearGates := func() { agentGates.Range(func(k, _ any) bool { agentGates.Delete(k); return true }) }
	clearGates()
	t.Cleanup(clearGates)
	if r := a.pureRun(context.Background(), s, acall(pureAgentStartName, `{"continue_stopped":true}`)); r != "Not started: there is no stopped work in this chat." {
		t.Fatalf("none: %q", r)
	}
	full := filepath.Join(a.prefs.Folder, "game.py")
	_ = os.WriteFile(full, []byte("print(1)\n"), 0o644)
	vg := newVerifyGate(a, s, "write game.py")
	vg.files[full] = &vfile{full: full, shown: "game.py", lang: "Python", ver: 1, syntaxOK: true, syntaxBy: "fake"}
	vg.order = append(vg.order, full)
	w := acall(pureWriteName, `{"path":"game.py","content":"print(1)\n"}`)
	a.turnStarted(s)
	s.hist = []llm.Message{{Role: "user", Content: "older"}, {Role: "assistant", Content: "ok"},
		{Role: "user", Content: "write game.py"}, {Role: "assistant", ToolCalls: []llm.ToolCall{w}},
		{Role: "tool", ToolCallID: w.ID, Name: pureWriteName, Content: "Wrote game.py (1 line)"}}
	vh, _, err := a.agents.Dispatch(VerifierPrefix, "check game.py", nil, s.id, a.prefs.Folder)
	if err != nil {
		t.Fatal(err)
	}
	a.keepStub(s, vg, vh)
	a.turnStarted(s) // the next turn: it can take the stub
	r := a.pureRun(context.Background(), s, acall(pureAgentStartName, `{"continue_stopped":true}`))
	if !strings.HasPrefix(r, "Started background agent") || !strings.Contains(r, "1 step(s) so far") || !strings.Contains(r, "game.py") || !strings.Contains(r, `verifier "`+vh+`" was stopped`) {
		t.Fatalf("continue: %q", r)
	}
	if v, _ := a.agents.Get(vh); v.Status != agents.Cancelled {
		t.Fatalf("verifier %s", v.Status)
	}
	var h string
	for _, v := range a.agents.List(s.id) {
		if v.Handle != vh {
			h = v.Handle
		}
	}
	v, _ := a.agents.Get(h)
	if len(v.Claims) != 1 || v.Claims[0] != full || v.Task != "write game.py" {
		t.Fatalf("stub agent: %+v", v)
	}
	if g, ok := agentGates.Load(h); !ok || len(g.(*verifyGate).files) != 1 {
		t.Fatal("gate state not taken over")
	}
	// A chat write to the claimed file doesn't run, and names the agent.
	if r := a.pureRun(context.Background(), s, acall(pureWriteName, `{"path":"game.py","content":"x"}`)); !strings.HasPrefix(r, `Not written: background agent "`+h+`"`) {
		t.Fatalf("claim: %q", r)
	}
	// The stub was taken: there is none now.
	if a.takeStub(s) != nil {
		t.Fatal("stub taken twice")
	}
	// Expiry: a turn that doesn't take it, or 30 minutes.
	a.keepStub(s, nil, "")
	a.turnStarted(s)
	a.turnStarted(s)
	if a.takeStub(s) != nil {
		t.Fatal("stub outlived the next turn")
	}
	a.keepStub(s, nil, "")
	old := stubClock
	stubClock = func() time.Time { return time.Now().Add(31 * time.Minute) }
	t.Cleanup(func() { stubClock = old })
	if a.takeStub(s) != nil {
		t.Fatal("stub outlived 30 minutes")
	}
	close(release)
	waitUntil(t, "agent done", func() bool { v, _ := a.agents.Get(h); return !agents.Active(v.Status) })
	// Claims end with the agent.
	if a.agents.ClaimedBy(full, "") != "" {
		t.Fatal("claim outlived the agent")
	}
}

// An agent's write claims the file: another agent's write to it isn't run; an isolated agent claims nothing.
func TestAgentWriteClaims(t *testing.T) {
	a, _, release := agentApp(t, "autopilot", 3)
	h1, _, _ := a.agents.Dispatch("one", "first", nil, "chat-agents", a.prefs.Folder)
	h2, _, _ := a.agents.Dispatch("two", "second", nil, "chat-agents", a.prefs.Folder)
	waitUntil(t, "running", func() bool { v, _ := a.agents.Get(h2); return v.Status == agents.Running })
	ag1 := &agents.Agent{Handle: h1, Folder: a.prefs.Folder}
	ag2 := &agents.Agent{Handle: h2, Folder: a.prefs.Folder}
	if r := a.agentExec(context.Background(), ag1, pureWriteName, `{"path":"shared.txt","content":"one\n"}`); !strings.HasPrefix(r, "Wrote ") {
		t.Fatalf("first write: %q", r)
	}
	if r := a.agentExec(context.Background(), ag2, pureWriteName, `{"path":"shared.txt","content":"two\n"}`); !strings.HasPrefix(r, `Not written: background agent "one"`) {
		t.Fatalf("second write: %q", r)
	}
	if r := a.agentExec(context.Background(), ag1, pureEditName, `{"path":"shared.txt","old_text":"one","new_text":"uno"}`); !strings.HasPrefix(r, "Edited ") {
		t.Fatalf("owner edit: %q", r)
	}
	close(release)
}

// Agents plan, step B3: "Run in background" starts one agent with the message as its brief, and adds nothing to the
// chat's history; a private chat gets none.
func TestSendBackground(t *testing.T) {
	a, s, release := agentApp(t, "autopilot", 3)
	a.cur = s
	n := len(s.hist)
	r := a.SendBackground("  tidy the README  ", nil)
	if !strings.HasPrefix(r, "Started background agent") {
		t.Fatalf("start: %q", r)
	}
	l := a.agents.List(s.id)
	if len(l) != 1 || l[0].Task != "tidy the README" {
		t.Fatalf("agents: %+v", l)
	}
	if len(s.hist) != n {
		t.Fatal("history changed")
	}
	if r := a.SendBackground("   ", nil); !strings.HasPrefix(r, "Not started") {
		t.Fatalf("empty: %q", r)
	}
	close(release)
	a.agents = nil
	if r := a.SendBackground("x", nil); !strings.HasPrefix(r, "Not started") {
		t.Fatalf("no manager: %q", r)
	}
}

// Step D: a second agent started in a folder where one of the chat's agents is still working gets its own copy, so a
// split never puts two writers in one folder; isolated false keeps the folder, and so does an agent once the first ended.
func TestAgentSecondInFolderIsolated(t *testing.T) {
	a, s, release := agentApp(t, "autopilot", 3)
	one := a.agentStart(s, agentArgs{Brief: "edit a"})
	two := a.agentStart(s, agentArgs{Brief: "edit b"})
	three := a.agentStart(s, agentArgs{Brief: "edit c", Isolated: false})
	if strings.Contains(one, "own copy") {
		t.Fatalf("first: %q", one)
	}
	if !strings.Contains(two, "already working") {
		t.Fatalf("second: %q", two)
	}
	if strings.Contains(three, "own copy") {
		t.Fatalf("isolated false: %q", three)
	}
	iso := 0
	for _, v := range a.agents.List(s.id) {
		if v.Isolated {
			iso++
		}
	}
	if iso != 1 {
		t.Fatalf("isolated agents: %d", iso)
	}
	// A folder inside the busy one overlaps it too.
	sub := filepath.Join(a.chatFolder(s), "sub")
	_ = os.MkdirAll(sub, 0o755)
	if r := a.agentStart(s, agentArgs{Brief: "edit d", Folder: "sub"}); !strings.Contains(r, "already working") {
		t.Fatalf("nested: %q", r)
	}
	if nestedIn("/a/bc", "/a/b") || !nestedIn("/a/b/c", "/a/b") || !nestedIn("/a/b", "/a/b") {
		t.Fatal("nestedIn")
	}
	close(release)
}
