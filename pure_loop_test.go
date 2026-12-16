package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/loopplan"
)

// The main chat's tool turn reads the loop and keeps its plan. A turn that keeps calling tools while no step of its
// plan moves is told so at loopplan.NudgeAfter and wrapped up at loopplan.WrapAfter, instead of circling until the
// stall count or the time budget.
func TestRunPureKeepsTheLoop(t *testing.T) {
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a := testApp(t)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	pureToolsHook = func() []llm.Tool { return pureWriteSet() }
	t.Cleanup(func() { pureToolsHook = nil })
	oldC, oldT := completeTurn, eventTap
	tp := &tap{}
	eventTap = tp.on
	t.Cleanup(func() { completeTurn, eventTap = oldC, oldT })

	n, wrapAt := 0, -1
	var firstSystem string
	var offered []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		defer func() { n++ }()
		if n == 0 {
			firstSystem = msgs[0].Content
			for _, x := range tl {
				offered = append(offered, x.Function.Name)
			}
			return &llm.Result{ToolCalls: []llm.ToolCall{call("p1", loopplan.Name,
				`{"action":"set","done_when":"the bridge's port is named","steps":["find the config","read the port"]}`)}, Finish: "tool_calls"}, nil
		}
		if len(tl) == 0 {
			if wrapAt < 0 {
				wrapAt = n
			}
			o.OnText("The config wasn't found in this folder.")
			return &llm.Result{Text: "The config wasn't found in this folder.", Finish: "stop"}, nil
		}
		return &llm.Result{ToolCalls: []llm.ToolCall{call(fmt.Sprint("c", n), pureListName, `{"path":"."}`)}, Finish: "tool_calls"}, nil
	}
	s := a.screen()
	s.id = privatePrefix + "loop"
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Find the port the bridge in this folder listens on."})
	a.run(context.Background(), s)

	if !strings.Contains(firstSystem, "Argus works in one loop") {
		t.Fatalf("the loop isn't in the system line: %q", firstSystem)
	}
	if !toolNamed(offered, loopplan.Name) {
		t.Fatalf("plan not offered: %v", offered)
	}
	nudged := false
	for _, m := range s.hist {
		if m.Role == "tool" && strings.Contains(m.Content, "no step of the plan moved") {
			nudged = true
		}
	}
	if !nudged {
		t.Fatal("no loop nudge in any result")
	}
	// The plan call, one fresh listing (idle 1), then the same listing again (2 each): 15 on the 8th listing.
	if want := 9; wrapAt != want {
		t.Fatalf("wrapped up at request %d, want %d", wrapAt, want)
	}
	if last := s.hist[len(s.hist)-1]; last.Role != "assistant" || !strings.Contains(last.Content, "wasn't found") {
		t.Fatalf("kept %+v", last)
	}
}
