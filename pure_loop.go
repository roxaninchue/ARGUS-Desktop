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
