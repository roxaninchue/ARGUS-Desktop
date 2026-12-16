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
