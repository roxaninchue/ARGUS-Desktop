package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/loopplan"
	"github.com/lacksonkapapahue/argus-desktop/internal/notepad"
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

// With the plan tool sent, a deep request gets no separate task note pass: the model doing the work writes the
// plan. A reply whose plan was checked against the live result stands without the answer review.
func TestRunPureSelfPlanSkipsTheSecondPlanner(t *testing.T) {
	var sides []string
	a, s, _, wait := notesApp(t, "loop-selfplan", func(sys, user string) (string, error) {
		sides = append(sides, sys)
		if sys == notepad.SessionSystem {
			return "Topics: a parity proof", nil
		}
		return `{"verdict":"fix","issues":[{"problem":"never reached","serious":true}]}`, nil
	})
	pureLoopOn = true
	n := 0
	var firstSys string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			firstSys = sysOf(msgs)
			return &llm.Result{ToolCalls: []llm.ToolCall{call("p1", loopplan.Name, `{"action":"set","done_when":"the proof holds for every integer","steps":["check n in -5..5"]}`)}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r1", `{"command":"echo all even"}`)}, Finish: "tool_calls"}, nil
		case 3:
			return &llm.Result{ToolCalls: []llm.ToolCall{
				call("p2", loopplan.Name, `{"action":"step","step":1,"state":"done","evidence":"all even for -5..5"}`),
				call("p3", loopplan.Name, `{"action":"check","evidence":"echo printed all even"}`),
			}, Finish: "tool_calls"}, nil
		default:
			o.OnText(fixedProof)
			return &llm.Result{Text: fixedProof, Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Prove that n^2 - n is even for every integer n"})
	a.run(context.Background(), s)
	wait()
	for _, sys := range sides {
		if sys == notepad.TaskNoteSystem {
			t.Fatal("a task note pass ran beside the turn's own plan")
		}
		if strings.HasPrefix(sys, "You are a strict reviewer") {
			t.Fatal("a checked plan's reply was reviewed again")
		}
	}
	if strings.Contains(firstSys, "Task note") || !strings.Contains(firstSys, "Argus works in one loop") {
		t.Fatalf("system line:\n%s", firstSys)
	}
	if n != 4 || s.hist[len(s.hist)-1].Content != fixedProof {
		t.Fatalf("model calls %d, answer %q", n, s.hist[len(s.hist)-1].Content)
	}
}

// A background agent keeps its plan through the runtime's hooks: plan calls are answered by the app, a call that
// moves nothing is counted, repeats wrap the task up, and every later call is not run.
func TestAgentLoopHooks(t *testing.T) {
	h := "loop-agent"
	t.Cleanup(func() { dropAgentLoop(h) })
	if res, ok := agentLoopExec(h, loopplan.Name, `{"action":"set","done_when":"d","steps":["a"]}`); !ok || !strings.HasPrefix(res, "Plan set") {
		t.Fatalf("plan call: %v %q", ok, res)
	}
	if !strings.Contains(planLine(agentLoopPlan(h), []string{loopplan.Name}), "Done when: d") {
		t.Fatal("the agent's system line lost its plan")
	}
	if _, ok := agentLoopExec(h, pureShellName, `{"command":"ls"}`); ok {
		t.Fatal("an ordinary call was taken by the loop")
	}
	var last string
	for i := 0; i < loopplan.WrapAfter; i++ {
		last = agentLoopAfter(h, pureShellName, "same output")
		if strings.Contains(last, "last tool step") {
			break
		}
	}
	if !strings.Contains(last, "last tool step") {
		t.Fatalf("repeats never wrapped the task up: %q", last)
	}
	if res, ok := agentLoopExec(h, pureShellName, `{"command":"ls"}`); !ok || res != pureLimitNotRun {
		t.Fatalf("a call after the wrap-up ran: %v %q", ok, res)
	}
}
