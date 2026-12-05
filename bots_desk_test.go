package main

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// fakeBotComputer writes an instance that belongs to a bot (no rootfs: control state only).
func fakeBotComputer(t *testing.T, a *App, id, owner, name string) {
	t.Helper()
	if err := a.termWriteInstanceMeta(TermInstance{ID: id, Name: name + "'s computer", Owner: owner, OwnerName: name, OwnerColor: "#06B6D4", State: "stopped"}); err != nil {
		t.Fatal(err)
	}
}

func resetBotHalt() {
	cuHalt.Lock()
	cuHalt.on, cuHalt.insts = false, nil
	cuHalt.Unlock()
	cuStateMu.Lock()
	cuActive = map[string]int64{}
	cuTaken = map[string]bool{}
	cuStateMu.Unlock()
}

// Stop on a bot's computer stops that bot there and nothing else; the main Stop doesn't reach it; a new
// message to the bot clears only its own halt.
func TestBotComputerStopIsItsOwn(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp; resetBotHalt() })
	resetBotHalt()
	a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Kits: []string{"terminal"}, Color: "#06B6D4"})
	fakeBotComputer(t, a, "alpine-vega", "vega", "Vega")
	_ = a.termWriteInstanceMeta(TermInstance{ID: "alpine-1", Name: "Alpine #1", State: "stopped"})

	// The main chat's Stop: Argus's own desktops halt, Vega's computer doesn't.
	cuHaltSet()
	if !cuHaltedFor("") || !cuHaltedFor("alpine-1") || cuHaltedFor("alpine-vega") {
		t.Fatalf("main stop: own=%v inst=%v bot=%v", cuHaltedFor(""), cuHaltedFor("alpine-1"), cuHaltedFor("alpine-vega"))
	}
	if cuHaltBlocksFor("run", "alpine-vega") || !cuHaltBlocksFor("run", "alpine-1") || cuHaltBlocksFor("list", "alpine-1") {
		t.Fatal("terminal_env halt scope")
	}
	cuHaltClear()

	// Stop on Vega's desktop: only Vega's computer halts.
	a.TermComputerUseStop("alpine-vega")
	if !cuHaltedFor("alpine-vega") || cuHaltedFor("") || cuHaltedFor("alpine-1") {
		t.Fatal("bot stop leaked or missed")
	}
	if st := a.TermOwnerState("alpine-vega"); !st.Stopped || st.Owner != "vega" || st.OwnerName != "Vega" {
		t.Fatalf("owner state: %+v", st)
	}

	// A message to Vega is permission again, for Vega's computer only (Argus's stays halted).
	cuHaltSet()
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, _ []llm.Message, _ []llm.Tool, _ llm.Opts) (*llm.Result, error) {
		return &llm.Result{Text: "ok"}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	a.BotSend("vega", "carry on")
	if cuHaltedFor("alpine-vega") || !cuHaltedFor("") {
		t.Fatalf("after message: bot=%v own=%v", cuHaltedFor("alpine-vega"), cuHaltedFor(""))
	}
	for i := 0; i < 100 && botIsRunning("vega"); i++ {
		time.Sleep(20 * time.Millisecond)
	}
}

// A bot driving its own computer isn't "Argus in use" (the main Stop shouldn't halt Argus's desktop for
// it), and Argus's turn ending doesn't mark the bot's desktop done; the bot's own run end does.
func TestBotComputerActivityIsSeparate(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp; resetBotHalt() })
	resetBotHalt()
	fakeBotComputer(t, a, "alpine-vega", "vega", "Vega")
	cuStateMu.Lock()
	cuActive["alpine-vega"] = time.Now().UnixMilli()
	cuStateMu.Unlock()
	if cuInUse() {
		t.Fatal("a bot's desktop counted as Argus's")
	}
	a.clearComputerUseActive()
	cuStateMu.Lock()
	_, still := cuActive["alpine-vega"]
	cuStateMu.Unlock()
	if !still {
		t.Fatal("Argus's turn end cleared the bot's desktop")
	}
	a.clearBotComputerActive("vega")
	cuStateMu.Lock()
	_, still = cuActive["alpine-vega"]
	cuStateMu.Unlock()
	if still {
		t.Fatal("the bot's run end left its desktop active")
	}
}

// Take over and hand back on a bot's computer: the owner state says who has control, and handing back
// names the bot, not Argus.
func TestBotComputerTakeOverHandBack(t *testing.T) {
	if _, err := exec.LookPath("bwrap"); err != nil || runtime.GOOS != "linux" {
		t.Skip("needs Linux with bubblewrap (bwrap)")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp; resetBotHalt() })
	resetBotHalt()
	a.BotSave(BotSaveReq{Name: "Atlas", Label: "Web errands", Kits: []string{"desktop"}, Color: "#F59E0B"})
	fakeBotComputer(t, a, "alpine-atlas", "atlas", "Atlas")
	if r := a.TermComputerUseTakeOver("alpine-atlas", true); !r.OK {
		t.Fatalf("take over: %+v", r)
	}
	if st := a.TermOwnerState("alpine-atlas"); !st.TakenOver || st.OwnerColor != "#F59E0B" {
		t.Fatalf("taken: %+v", st)
	}
	// The bot waits while you have control, and goes on when you hand it back.
	done := make(chan error, 1)
	go func() { done <- a.waitWhileTakenOver(context.Background(), "alpine-atlas") }()
	select {
	case <-done:
		t.Fatal("bot didn't wait")
	case <-time.After(150 * time.Millisecond):
	}
	r := a.TermComputerUseTakeOver("alpine-atlas", false)
	if r.Msg != "Control handed back to Atlas" {
		t.Fatalf("hand back: %q", r.Msg)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("bot still waiting after hand back")
	}
	if st := a.TermOwnerState("alpine-1"); st.Owner != "" {
		t.Fatalf("not a bot's: %+v", st)
	}
}

// Deleting a bot deletes its computer, unless you keep it: then it stays as an ordinary instance.
func TestBotDeleteKeepsOrRemovesComputer(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp; resetBotHalt() })
	resetBotHalt()
	a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Kits: []string{"terminal"}, Color: "#06B6D4"})
	a.BotSave(BotSaveReq{Name: "Sol", Label: "Data", Kits: []string{"terminal"}, Color: "#7C5CFF"})
	fakeBotComputer(t, a, "alpine-vega", "vega", "Vega")
	fakeBotComputer(t, a, "alpine-sol", "sol", "Sol")
	cuHaltInstance("alpine-vega")

	if r := a.BotDeleteKeep("vega", true); !r.OK {
		t.Fatalf("delete keep: %+v", r)
	}
	inst, ok := a.termReadInstanceMeta("alpine-vega")
	if !ok || inst.Owner != "" || inst.Name != "Vega's computer" {
		t.Fatalf("kept computer: %+v ok=%v", inst, ok)
	}
	if cuHaltedFor("alpine-vega") {
		t.Fatal("kept computer still halted")
	}
	if r := a.BotDelete("sol"); !r.OK {
		t.Fatalf("delete: %+v", r)
	}
	if _, err := os.Stat(termInstanceDir("alpine-sol")); err == nil {
		t.Fatal("Sol's computer outlived it")
	}
}
