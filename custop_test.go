package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun/bgruntest"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func resetHalt(t *testing.T) {
	t.Helper()
	cuHaltClear()
	cuStateMu.Lock()
	cuActive = map[string]int64{}
	cuStateMu.Unlock()
	t.Cleanup(func() {
		cuHaltClear()
		cuStateMu.Lock()
		cuActive = map[string]int64{}
		cuStateMu.Unlock()
	})
}

// Live 29 Nov 2026: Stop on the desktop card, and Argus kept going.
func TestDesktopStopHaltsEveryRunUntilNextMessage(t *testing.T) {
	a := mindTestApp(t)
	old := theApp
	theApp = a
	defer func() { theApp = old }()
	resetHalt(t)

	a.TermComputerUseStop("alpine-1")
	for _, call := range []struct{ name, args string }{
		{"distro_desktop", `{"instance_id":"alpine-1","action":"click","x":10,"y":10}`},
		{"distro_desktop", `{"instance_id":"alpine-1","action":"start"}`},
		{"distro_desktop", `{"instance_id":"alpine-2","action":"type","text":"x"}`},
		{"terminal_env", `{"action":"exec","instance_id":"alpine-1","command":"apk del firefox"}`},
		{"terminal_env", `{"action":"create","distro":"alpine"}`},
	} {
		if out := tools.Run(a.env, call.name, call.args); out != cuHaltedMsg {
			t.Errorf("%s %s after Stop: %q", call.name, call.args, out)
		}
	}
	if out := tools.Run(a.env, "terminal_env", `{"action":"list"}`); out == cuHaltedMsg {
		t.Error("list only reads; it stays allowed")
	}
	// A new message is permission again. Its turn gets a canned reply (no network) and must end
	// inside the test, or it keeps writing the shared hooks while later tests run (go test -race).
	oldComplete := completeTurn
	completeTurn = func(context.Context, *config.Config, []llm.Message, []llm.Tool, llm.Opts) (*llm.Result, error) {
		return &llm.Result{Text: "ok"}, nil
	}
	t.Cleanup(func() { completeTurn = oldComplete })
	defer func() {
		a.Stop()
		if !waitFor(5*time.Second, func() bool { a.mu.Lock(); defer a.mu.Unlock(); return len(a.live) == 0 }) {
			t.Error("the turn started by the new message never ended")
		}
	}()
	a.SendWith("start another instance please", nil, nil)
	if cuHalted() {
		t.Fatal("a new message must lift the Stop")
	}
	if out := tools.Run(a.env, "distro_desktop", `{"instance_id":"alpine-1","action":"click"}`); out == cuHaltedMsg {
		t.Fatal("still halted after a new message")
	}
}

func TestMainStopHaltsDesktopOnlyWhileInUse(t *testing.T) {
	a := mindTestApp(t)
	resetHalt(t)
	a.Stop()
	if cuHalted() {
		t.Fatal("Stop with no desktop in use must not block a later desktop request")
	}
	cuStateMu.Lock()
	cuActive["alpine-1"] = time.Now().UnixMilli()
	cuStateMu.Unlock()
	a.Stop()
	if !cuHalted() {
		t.Fatal("Stop while Argus drives a desktop stops the desktop too")
	}
	cuStateMu.Lock()
	cuActive["alpine-1"] = time.Now().Add(-5 * time.Minute).UnixMilli()
	cuStateMu.Unlock()
	cuHaltClear()
	a.Stop()
	if cuHalted() {
		t.Fatal("an old desktop session doesn't count as in use")
	}
}

// A Cloud run the user stopped is forgotten and ended on the gateway, so a resume can't restart it.
func TestDeskCloudStopForgetsAndEndsRun(t *testing.T) {
	d := deskSetup(t, true, true)
	noLocalAck(t)
	views := []bgrun.View{}
	for i := 0; i < 200; i++ {
		views = append(views, bgruntest.Running())
	}
	d.fake.ScriptFor = func(bgrun.CreateReq) []bgrun.View { return views }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool)
	go func() { _, ok := d.turn(ctx, "create a file capital.txt with the capital of france"); done <- ok }()
	time.Sleep(20 * time.Millisecond)
	cancel() // Stop, no new message (no detach)
	<-done
	var deleted []string
	for i := 0; i < 200; i++ {
		_, _, deleted = d.fake.Snapshot()
		if len(deleted) > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(deleted) != 1 {
		t.Fatalf("the stopped run wasn't ended on the gateway: %v", deleted)
	}
	if es := d.a.ensureBgRuns().Store.All(); len(es) != 0 {
		t.Fatalf("the stopped run is still tracked, so a resume would carry on: %+v", es)
	}
	if !strings.Contains(strings.Join(d.tap.find("stopped"), " "), "stopped") {
		t.Fatalf("no stopped event: %v", d.tap.find(""))
	}
}
