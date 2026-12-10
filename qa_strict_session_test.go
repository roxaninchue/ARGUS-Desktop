package main

import (
	"context"
	"testing"
)

// QA 2026-12-10 (GC-13): ending a turn releases its context.
func TestEndSessionCancelsTurnContext(t *testing.T) {
	a := &App{live: map[string]*session{}}
	s := &session{id: "qa-gc13"}
	ctx, cancel := context.WithCancel(context.Background())
	a.live[s.id] = s
	s.cancel = cancel
	a.endSession(s)
	if ctx.Err() == nil {
		t.Fatal("turn context still live after endSession")
	}
	if s.cancel != nil {
		t.Fatal("cancel kept")
	}
}
