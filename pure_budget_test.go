package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A long job is not cut at 20 steps any more: 60 steps that each run something new go on, and the answer after them
// ends the turn (the owner, 5 Dec 2026: users shouldn't have to keep saying continue).
func TestPureLongTurnRuns(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n <= 60 {
			if len(tl) == 0 {
				t.Fatalf("tools withheld at step %d", n)
			}
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", distinctCmd(n))}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "Built all 60 parts."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "build the game"})
	a.run(context.Background(), s)
	if n != 61 || s.hist[len(s.hist)-1].Content != "Built all 60 parts." || strings.Contains(tp.has("done"), "steps_cap") {
		t.Fatalf("n %d last %+v", n, s.hist[len(s.hist)-1])
	}
}

// A turn that keeps repeating itself wraps up after pureStallSteps steps with nothing new, and answers.
func TestPureStallWrapUp(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	n := 0
	var seen string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if len(tl) > 0 {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", `{"command":"echo same"}`)}, Finish: "tool_calls"}, nil
		}
		seen = msgs[len(msgs)-1].Content
		return &llm.Result{Text: "It keeps printing the same thing; here is what I have."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "x"})
	a.run(context.Background(), s)
	// step 1 is new; steps 2.. repeat it, so the stall count reaches pureStallSteps at step 1+pureStallSteps.
	if n != 1+pureStallSteps+1 || !strings.Contains(seen, "ran nothing new") || !strings.HasPrefix(s.hist[len(s.hist)-1].Content, "It keeps") {
		t.Fatalf("n %d seen %q last %+v", n, seen, s.hist[len(s.hist)-1])
	}
}

// Past the turn's time budget the next result says tools are over, and the model answers with no tools sent.
func TestPureTimeBudgetWrapUp(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	old := pureTurnMinutes
	pureTurnMinutes = 0 // a zero budget: the first step is the last
	t.Cleanup(func() { pureTurnMinutes = old })
	n := 0
	var seen string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if len(tl) > 0 {
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("", fmt.Sprintf(`{"command":"echo %d"}`, n))}, Finish: "tool_calls"}, nil
		}
		seen = msgs[len(msgs)-1].Content
		return &llm.Result{Text: "Done so far: one step. Left: the rest."}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "x"})
	a.run(context.Background(), s)
	if n != 2 || !strings.Contains(seen, "budget") || !strings.Contains(seen, "what is left") {
		t.Fatalf("n %d seen %q", n, seen)
	}
}

// distinctCmd is a command unlike any other step's, so the loop guard never counts it as a repeat.
func distinctCmd(n int) string {
	return fmt.Sprintf(`{"command":"echo %x"}`, sha256.Sum256([]byte(fmt.Sprint(n))))
}
