package main

// Push B (Argus_Loop.md Invariant 7): background agents and bots in Full access. Their askers approved every card
// themselves, so an agent's or a bot's git push, npm publish and rm of the user's files ran with no yes, and a
// legacy agent card waited on context.Background, so Stop never released it.

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func floorAgentApp(t *testing.T) *App {
	t.Helper()
	a := modeApp(t, "build", "autopilot")
	a.ctx = context.Background()
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	a.agents = agents.New(agents.Runtime{}, t.TempDir(), 1)
	old := pureConfirmHook
	pureConfirmHook = nil // the real card
	t.Cleanup(func() { pureConfirmHook = old })
	return a
}

// An agent in Full access approves ordinary cards itself, and asks on floor cards: the pure runner's (withFloor) and
// a legacy tool's (a risky command that publishes, a permanent delete). The card is on the agent's card and says why.
func TestFloorAgentAsksInFullAccess(t *testing.T) {
	a := floorAgentApp(t)
	ev := recordFloor(t)
	confirmShown = func(string) { t.Error("Full access asked about an ordinary card") }
	if !a.agentGateCtx(context.Background(), "h1", "Run a risky command?", "chmod -R 755 dist") {
		t.Fatal("an ordinary risky command was refused")
	}
	for _, c := range []struct {
		ctx           context.Context
		title, detail string
	}{
		{withFloor(context.Background(), "it publishes outside this computer"), pureFloorTitle, "git push origin main"},
		{context.Background(), "Run a risky command?", "npm publish"},
		{context.Background(), "Run risky code?", "subprocess.run(['git','push'])"},
		{context.Background(), "Delete Linux instance abc?", "Its files and installed programs are removed for good."},
	} {
		n := answerFloor(a, "no")
		before := len(ev.of("confirm"))
		if a.agentGateCtx(c.ctx, "h1", c.title, c.detail) || *n != 1 {
			t.Fatalf("%q %q: approved in Full access (asked %d)", c.title, c.detail, *n)
		}
		card := ev.of("confirm")[before]
		if card["agent"] != "h1" || card["floor"] != true {
			t.Fatalf("%q: card %v", c.detail, card)
		}
		if w, _ := card["why"].(string); !strings.Contains(w, "Full access still asks for this: it ") {
			t.Fatalf("%q: the card doesn't say why the floor asked: %v", c.detail, card)
		}
	}
	// The legacy entry point (no run) asks too.
	if n := answerFloor(a, "once"); !a.agentGate("h1", "Run a risky command?", "git push") || *n != 1 {
		t.Fatalf("agentGate: a yes didn't approve (asked %d)", *n)
	}
}

// Stop on the agent ends a floor card's wait: the card is reported gone with the agent's handle, and nothing is
// left pending. Nobody answering by floorWait is a no and reports confirm_expired.
func TestFloorAgentStopReleasesCard(t *testing.T) {
	a := floorAgentApp(t)
	ev := recordFloor(t)
	answerFloor(a, "")
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool, 1)
	go func() {
		got <- a.agentGateCtx(withFloor(ctx, "it publishes outside this computer"), "h1", pureFloorTitle, "npm publish")
	}()
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case v := <-got:
		if v {
			t.Fatal("Stop counted as a yes")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop didn't end the agent's floor card")
	}
	if g := ev.of("confirm_gone"); len(g) != 1 || g[0]["agent"] != "h1" || g[0]["id"] != ev.of("confirm")[0]["id"] {
		t.Fatalf("confirm_gone: %v", g)
	}
	old := floorWait
	floorWait = 50 * time.Millisecond
	defer func() { floorWait = old }()
	if a.agentGateCtx(context.Background(), "h1", "Run a risky command?", "git push") {
		t.Fatal("an unanswered floor card counted as a yes")
	}
	if e := ev.of("confirm_expired"); len(e) != 1 || e[0]["agent"] != "h1" {
		t.Fatalf("confirm_expired: %v", e)
	}
	a.mu.Lock()
	left := len(a.pending)
	a.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d cards still pending", left)
	}
}

// A legacy tool in an agent's run asks with the run's context (ConfirmCtx): Stop ends the wait.
func TestFloorAgentLegacyToolUsesRunContext(t *testing.T) {
	a := floorAgentApp(t)
	ev := recordFloor(t)
	answerFloor(a, "")
	e := a.agentEnv(&agents.Agent{Handle: "h2", Folder: a.prefs.Folder})
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan string, 1)
	go func() { got <- tools.RunCtx(ctx, e, "run_shell", `{"command":"git push origin main"}`) }()
	time.Sleep(80 * time.Millisecond)
	cancel()
	select {
	case res := <-got:
		if !strings.Contains(res, "did NOT approve") {
			t.Fatalf("%q", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop didn't end a legacy tool's floor card in an agent's run")
	}
	if g := ev.of("confirm_gone"); len(g) != 1 || g[0]["agent"] != "h2" {
		t.Fatalf("confirm_gone: %v", g)
	}
}

// The pure runner in an agent's run (its asker): Full access shows the floor card on the agent's card.
func TestFloorAgentPureRunner(t *testing.T) {
	a, s := floorApp(t)
	a.agents = agents.New(agents.Runtime{}, t.TempDir(), 1)
	ev := recordFloor(t)
	n := answerFloor(a, "no")
	ctx := withAsker(withDeclines(context.Background()), func(c context.Context, title, detail string) bool { return a.agentGateCtx(c, "h3", title, detail) })
	res := a.pureRun(ctx, s, shellCall("1", `{"command":"git push origin main"}`))
	if *n != 1 || !strings.HasPrefix(res, "Not run: the user declined this (") {
		t.Fatalf("%q (%d cards)", res, *n)
	}
	if c := ev.of("confirm"); len(c) != 1 || c[0]["agent"] != "h3" || c[0]["floor"] != true {
		t.Fatalf("cards: %v", c)
	}
	confirmShown = func(string) { t.Error("an ordinary command asked") }
	if res := a.pureRun(withAsker(withDeclines(context.Background()), func(c context.Context, title, detail string) bool { return a.agentGateCtx(c, "h3", title, detail) }), s, shellCall("2", `{"command":"echo ok"}`)); !strings.Contains(res, "ok") {
		t.Fatalf("ordinary: %q", res)
	}
}

// A bot in Full access: ordinary cards approved, floor cards asked on its thread; Stop and expiry fold the card.
func TestFloorBotAsks(t *testing.T) {
	a := floorAgentApp(t)
	ev := recordFloor(t)
	confirmShown = func(string) { t.Error("Full access asked about an ordinary card") }
	if !a.botGate(context.Background(), "b1", "Run a risky command?", "chmod -R 755 dist") {
		t.Fatal("an ordinary risky command was refused")
	}
	n := answerFloor(a, "no")
	if a.botGate(context.Background(), "b1", "Run a risky command?", "git push origin main") || *n != 1 {
		t.Fatalf("bot approved git push in Full access (asked %d)", *n)
	}
	if a.botGate(withFloor(context.Background(), "it permanently deletes files that may be yours"), "b1", pureFloorTitle, "rm notes.txt") || *n != 2 {
		t.Fatalf("bot approved a floor card (asked %d)", *n)
	}
	c := ev.of("confirm")
	if len(c) != 2 || c[0]["bot"] != "b1" || c[0]["floor"] != true || !strings.Contains(c[0]["why"].(string), "publishes") {
		t.Fatalf("cards: %v", c)
	}
	// Stop on the bot.
	answerFloor(a, "")
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan bool, 1)
	go func() { got <- a.botGate(ctx, "b1", "Run a risky command?", "npm publish") }()
	time.Sleep(60 * time.Millisecond)
	cancel()
	select {
	case v := <-got:
		if v {
			t.Fatal("Stop counted as a yes")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop didn't end the bot's floor card")
	}
	if g := ev.of("confirm_gone"); len(g) != 1 || g[0]["bot"] != "b1" {
		t.Fatalf("confirm_gone: %v", g)
	}
	// Nobody answers.
	old := floorWait
	floorWait = 50 * time.Millisecond
	defer func() { floorWait = old }()
	if a.botGate(context.Background(), "b1", "Run a risky command?", "npm publish") {
		t.Fatal("an unanswered floor card counted as a yes")
	}
	if e := ev.of("confirm_expired"); len(e) != 1 || e[0]["bot"] != "b1" {
		t.Fatalf("confirm_expired: %v", e)
	}
	// Auto: an ordinary bot card still asks and Stop folds it too.
	a.prefs.Composer.Approval = "auto"
	answerFloor(a, "")
	ctx, cancel = context.WithCancel(context.Background())
	go func() { got <- a.botGate(ctx, "b1", "Write a file outside this project?", "/x/y") }()
	time.Sleep(60 * time.Millisecond)
	cancel()
	<-got
	if g := ev.of("confirm_gone"); len(g) != 2 {
		t.Fatalf("Stop didn't fold an ordinary bot card: %v", g)
	}
}
