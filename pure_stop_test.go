package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The owner, 2026-12-04: "Hitting stop didn't stop the command or the agent". A tool that ignores ctx no longer
// holds the turn past pureStopGrace.
func TestStopEndsATurnWhoseToolIgnoresIt(t *testing.T) {
	oldHook, oldGrace := pureRunHook, pureStopGrace
	defer func() { pureRunHook, pureStopGrace = oldHook, oldGrace }()
	pureStopGrace = 50 * time.Millisecond
	release := make(chan struct{})
	defer close(release)
	pureRunHook = func(ctx context.Context, s *session, c llm.ToolCall) string { <-release; return "late" }
	a := &App{}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	t0 := time.Now()
	var c llm.ToolCall
	c.Function.Name = "file_search"
	res := a.pureRunStoppable(ctx, nil, c)
	if !strings.HasPrefix(res, "Stopped by the user while file_search was running") || !pureNotRun(res) {
		t.Fatalf("got %q", res)
	}
	if d := time.Since(t0); d > time.Second {
		t.Fatalf("Stop took %v", d)
	}
}

func TestStoppableKeepsAToolThatFinishes(t *testing.T) {
	old := pureRunHook
	defer func() { pureRunHook = old }()
	pureRunHook = func(ctx context.Context, s *session, c llm.ToolCall) string { return "exit 0" }
	if res := (&App{}).pureRunStoppable(context.Background(), nil, llm.ToolCall{}); res != "exit 0" {
		t.Fatalf("got %q", res)
	}
}
