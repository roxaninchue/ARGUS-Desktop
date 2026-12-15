package main

import (
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
)

// A finished chat kept spinning under Running in the sidebar. Its turn ended while a report waited behind it (a
// job's end, an agent's result), so endSession kept it in the live list; the turn then read that report itself and
// the queued copy was dropped (jobSeen), so no turn ran to take the chat out again. The Mainline going idle does now.
func TestChatLeavesRunningWhenItsLineGoesIdle(t *testing.T) {
	a := &App{live: map[string]*session{}}
	s := &session{id: "c1"}
	release, ended, dropped := make(chan struct{}), make(chan struct{}), make(chan struct{})
	a.mu.Lock()
	a.arm(s)
	a.mu.Unlock()
	s.ml.Run = func(in agents.Input) {
		a.mu.Lock()
		a.live[s.id], a.busy = s, true // startSession
		a.mu.Unlock()
		if in.Kind != "user" {
			t.Errorf("the dropped report ran a turn: %+v", in)
			return
		}
		<-release
		a.endSession(s) // ends while the report still waits behind it, so the chat stays live
		close(ended)
		<-dropped
	}
	s.ml.Submit(agents.Input{Kind: "user", Text: "hi"})
	s.ml.Submit(agents.Input{Kind: "job", Handle: "job:1", Conv: s.id})
	close(release)
	<-ended
	if len(a.Live()) != 1 {
		t.Fatal("a chat with input waiting behind its turn should still be listed")
	}
	s.ml.Drop(func(agents.Input) bool { return false }) // the turn read the job's end itself
	close(dropped)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if len(a.Live()) == 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if ids := a.Live(); len(ids) != 0 {
		t.Fatalf("still listed as running after its turn ended: %v", ids)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.busy {
		t.Fatal("the app still says it is busy")
	}
}
