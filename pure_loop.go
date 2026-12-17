package main

// The loop of Argus_Loop.md, kept as data for the main chat's turn (internal/loopplan).
//
// Before this, the loop lived only in the app's after-the-fact guards (the stall count, the loop guard, the verify
// gate, the answer review): the model doing the work was never told the stages, and only a "deep" request got a
// plan, written by a separate model call. Now every tool turn reads the loop in its system line and keeps its own
// plan with one tool: Done when, a few steps, a detour for a small side task and the way back to the step it left.
// Tool steps that move nothing in the plan are counted; the turn is told at loopplan.NudgeAfter and wraps up at
// loopplan.WrapAfter instead of circling until the stall count or the time budget.

import (
	"crypto/sha256"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/loopplan"
)

// pureLoopOn switches the plan tool and the loop line into the main chat's tool turns.
var pureLoopOn = true

// withPlanTool adds plan to a turn that has tools.
func withPlanTool(sent []llm.Tool) []llm.Tool {
	if !pureLoopOn || len(sent) == 0 || toolSent(sent, loopplan.Name) {
		return sent
	}
	return append(sent, loopplan.Tool())
}

// planLine is the loop's part of the system line: the loop itself, then this turn's plan once there is one.
// "" when the plan tool isn't sent (a bare hello, a chat with no tools).
func planLine(p *loopplan.Plan, names []string) string {
	if !toolNamed(names, loopplan.Name) {
		return ""
	}
	return p.Render()
}

// pureSendBacks is how many times a turn's reply may be held back and sent to the model again (the verify gate, the
// answer review, the hand-figure check). Each one is a full round trip written as a message from the user; before
// this a reply could go back up to about six times. A cut reply's continue isn't counted: it finishes, it doesn't
// redo.
var pureSendBacks = 2

// turnRubric is what a check judges the reply against: the task note when a separate pass wrote one, otherwise the
// turn's own plan (its Done when and steps).
func turnRubric(taskNote string, p *loopplan.Plan) string {
	if taskNote != "" {
		return taskNote
	}
	return p.Rubric()
}

// A background agent runs the same loop. Its runtime (internal/agents) calls one hook per tool call, not per step,
// so each tool call counts as a step here; a task's plan lives as long as its run.
type agentLoopState struct {
	plan    loopplan.Plan
	seen    map[[32]byte]bool
	wrapped bool
}

var agentLoops = struct {
	sync.Mutex
	m map[string]*agentLoopState
}{m: map[string]*agentLoopState{}}

func agentLoop(handle string) *agentLoopState {
	agentLoops.Lock()
	defer agentLoops.Unlock()
	st := agentLoops.m[handle]
	if st == nil {
		st = &agentLoopState{seen: map[[32]byte]bool{}}
		agentLoops.m[handle] = st
	}
	return st
}

// agentLoopPlan is the plan of a background task, for its system line.
func agentLoopPlan(handle string) *loopplan.Plan { return &agentLoop(handle).plan }

func dropAgentLoop(handle string) {
	agentLoops.Lock()
	delete(agentLoops.m, handle)
	agentLoops.Unlock()
}

// agentLoopExec answers a plan call, and any call after the loop wrapped the task up. ok is false for every other
// call, which runs as before.
func agentLoopExec(handle, name, args string) (res string, ok bool) {
	if !pureLoopOn {
		return "", false
	}
	st := agentLoop(handle)
	agentLoops.Lock()
	defer agentLoops.Unlock()
	if name == loopplan.Name {
		return st.plan.Apply(args), true
	}
	if st.wrapped && name != "ask_user" {
		return pureLimitNotRun, true
	}
	return "", false
}

// agentLoopAfter counts a background task's tool call that moved nothing in its plan, and adds the loop's nudge, a
// detour's return or the wrap-up line to its result.
func agentLoopAfter(handle, name, res string) string {
	if !pureLoopOn || name == loopplan.Name || pureNotRun(res) {
		return res
	}
	st := agentLoop(handle)
	agentLoops.Lock()
	defer agentLoops.Unlock()
	k := sha256.Sum256([]byte(name + "\x00" + res))
	fresh := !st.seen[k]
	st.seen[k] = true
	line, wrap := st.plan.Tick(false, fresh)
	if wrap {
		st.wrapped = true
		return strings.TrimRight(res, "\n") + "\n" + pureLastStepLine("no step of the plan moved for many tool steps")
	}
	if line != "" {
		return strings.TrimRight(res, "\n") + "\n" + line
	}
	return res
}
