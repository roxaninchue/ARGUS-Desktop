package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func TestWantsInterrupt(t *testing.T) {
	stop := []string{"stop", "Stop!", "STOP.", "wait", "wait!", "wait, use the other branch", "hold on", "hang on a sec, wrong folder",
		"no stop", "no, stop", "cancel that", "never mind", "nevermind", "nvm", "scratch that", "forget it", "abort",
		"stop the build", "stop, that's the wrong repo", "please stop", "stop what you're doing and look at this",
		"can you stop the build and rebuild with release", "interrupt and check git status", "don't do that", "stop it please",
		"> earlier answer\n\nstop"}
	for _, m := range stop {
		if !wantsInterrupt(m) {
			t.Errorf("%q asks to stop", m)
		}
	}
	join := []string{"build completed?", "Also where is forgejo running?", "wait for the build then run the tests",
		"waiting on you", "check gitlab for changes", "don't stop the build, just tell me where forgejo is",
		"no need to stop, also check the logs", "stopwatch feature next", "make the stop button red", "cancellation tokens in rust",
		"how do I stop a docker container?", "the bus stop page is broken", "> stop\n\nwhat does this mean?", ""}
	for _, m := range join {
		if wantsInterrupt(m) {
			t.Errorf("%q joins the running turn", m)
		}
	}
}

// A message sent while a command runs in the foreground joins the turn: the command keeps running as a job (no exit
// 130), the next step reads the message right after the tool result, and the turn goes on.
func TestSteerJoinsRunningTurn(t *testing.T) {
	a, s, tp := pureJobApp(t, "autopilot")
	pureJobAfter = 60 * time.Second // the nudge, not the 60 s, moves the command to a job
	var mu sync.Mutex
	var seen [][]llm.Message
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		n++
		k := n
		seen = append(seen, append([]llm.Message(nil), msgs...))
		mu.Unlock()
		if k == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("c1", `{"command":"sleep 20; echo built"}`)}, Finish: "tool_calls"}, nil
		}
		o.OnText("Forgejo is on port 2222; the build is still running.")
		return &llm.Result{Text: "Forgejo is on port 2222; the build is still running.", Finish: "stop"}, nil
	}
	if r := a.sendOn("build it", nil, false); r != "ok" {
		t.Fatalf("first send: %q", r)
	}
	if !waitFor(5*time.Second, func() bool {
		a.mu.Lock() // the turn sets s.env under a.mu (startSession); read it the same way
		running := a.pureRunningJobs(s, 0)
		a.mu.Unlock()
		return running || strings.Contains(strings.Join(tp.events(), ","), "tool")
	}) {
		t.Fatalf("the command never started: %v", tp.events())
	}
	time.Sleep(300 * time.Millisecond)
	t0 := time.Now()
	if r := a.sendOn("where is forgejo running?", nil, false); r != "steered" {
		t.Fatalf("mid-turn send: %q", r)
	}
	if !waitFor(10*time.Second, func() bool { return !s.main().Busy() }) {
		t.Fatal("the turn didn't end")
	}
	if time.Since(t0) > 8*time.Second {
		t.Fatalf("the message waited %s for the command", time.Since(t0))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("%d model calls, want 2 (one turn)", len(seen))
	}
	last := seen[1]
	if m := last[len(last)-1]; m.Role != "user" || m.Content != "where is forgejo running?" {
		t.Fatalf("the message isn't the last thing the model read: %+v", m)
	}
	if m := last[len(last)-2]; m.Role != "tool" || strings.Contains(m.Content, "exit 130") || !strings.Contains(m.Content, "Job ") {
		t.Fatalf("the command was stopped or lost: %q", m.Content)
	}
	if !a.pureRunningJobs(s, 0) {
		t.Fatal("the build doesn't run on as a job")
	}
	if ev := strings.Join(tp.events(), ","); !strings.Contains(ev, "steer_queued") || !strings.Contains(ev, "steer_read") || strings.Contains(ev, "stopped") {
		t.Fatalf("events: %s", ev)
	}
}

// "stop" still stops; a message the turn never read (its last reply was already streaming) starts the next turn.
func TestSteerStopAndLateMessage(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	release := make(chan struct{})
	var mu sync.Mutex
	var users []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		users = append(users, lastUserText(msgs))
		k := len(users)
		mu.Unlock()
		if k == 1 {
			select { // the final reply is streaming when the next message arrives
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		o.OnText("ok")
		return &llm.Result{Text: "ok", Finish: "stop"}, nil
	}
	a.sendOn("first", nil, false)
	waitFor(2*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(users) == 1 })
	if r := a.sendOn("and second", nil, false); r != "steered" {
		t.Fatalf("late send: %q", r)
	}
	close(release)
	if !waitFor(5*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(users) == 2 && !s.main().Busy() }) {
		mu.Lock()
		t.Fatalf("the late message never got its turn: %q", users)
	}
	mu.Lock()
	if users[1] != "and second" {
		t.Fatalf("second turn read %q", users[1])
	}
	users = nil
	mu.Unlock()

	// stop: the running turn ends and the stop message is answered on its own.
	block := make(chan struct{})
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		users = append(users, lastUserText(msgs))
		k := len(users)
		mu.Unlock()
		if k == 1 {
			select {
			case <-block:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return &llm.Result{Text: "stopped", Finish: "stop"}, nil
	}
	a.sendOn("long job", nil, false)
	waitFor(2*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(users) == 1 })
	if r := a.sendOn("also this", nil, false); r != "steered" {
		t.Fatalf("join: %q", r)
	}
	if r := a.sendOn("stop", nil, false); r == "steered" {
		t.Fatal("stop joined the turn")
	}
	if !waitFor(5*time.Second, func() bool { mu.Lock(); defer mu.Unlock(); return len(users) == 2 && !s.main().Busy() }) {
		mu.Lock()
		t.Fatalf("after stop: %q", users)
	}
	mu.Lock()
	defer mu.Unlock()
	if !strings.HasSuffix(users[1], "also this\n\nstop") { // pureHistory joins user messages in a row
		t.Fatalf("the stop turn read %q (the unread message goes in front of the stop)", users[1])
	}
	close(block)
}

func TestNudgeEndsWaits(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	ch := make(chan struct{})
	ctx := tools.WithNudge(context.Background(), func() <-chan struct{} { return ch })
	id := startJob(t, a, s, "sleep 30")
	go func() { time.Sleep(300 * time.Millisecond); close(ch) }()
	t0 := time.Now()
	w := a.pureJobWait(ctx, s, id, 20*time.Second, "", false)
	if time.Since(t0) > 3*time.Second || w.why != steerWhy {
		t.Fatalf("job wait: %+v after %s", w, time.Since(t0))
	}
	a.env.Jobs.StopAll()
	waitFor(5*time.Second, func() bool { return !a.pureRunningJobs(s, 0) })
	if r := a.pureSleepRun(ctx, s, 30*time.Second); !strings.Contains(r, steerWhy) {
		t.Fatalf("sleep: %q", r)
	}
}

// events is a copy of the event names seen so far (the tap is written from the turn's goroutine).
func (t *tap) events() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]string, len(t.evs))
	for i, e := range t.evs {
		out[i], _, _ = strings.Cut(e, " ")
	}
	return out
}
