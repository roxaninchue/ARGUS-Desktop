// Package loopplan is one turn's place in the fixed loop of Argus_Loop.md, kept as data by the app.
//
// The working model keeps it with one tool, plan: it writes the goal as a checkable Done when and the steps to get
// there, marks each step as it lands, and may step out on a detour (one small side task, such as a lookup or a quick
// fix the main step needs) and come back to the step it left. The app renders the state into every step's system
// line, so the model always sees which stage it is in, what is left, and where it is in a detour.
//
// The app also counts tool steps that moved nothing in the plan. A turn that keeps calling tools without a step
// landing gets told so, then is wrapped up: the loop answers from what it has instead of circling.
package loopplan

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Name is the tool's name.
const Name = "plan"

// Limits. Budgets are hard (Argus_Loop.md, Invariant 6).
const (
	MaxSteps       = 8  // steps in one plan: a bigger task is split, not listed
	MaxReplans     = 2  // plan set again after the first (Budgets: 2 replans per run)
	DetourSteps    = 3  // tool steps a detour may take before the loop brings it back
	NudgeAfter     = 5  // tool steps with no plan progress before the model is told
	WrapAfter      = 15 // idle weight with no plan progress before the turn wraps up (a repeat weighs 2)
	maxText        = 240
	maxEvidenceLen = 160
)

// Step states.
const (
	Todo    = "todo"
	Doing   = "doing"
	Done    = "done"
	Failed  = "failed"
	Skipped = "skipped"
)

// Stage names, as Argus_Loop.md calls them.
const (
	StageUnderstand = "Understand"
	StageAct        = "Act"
	StageCheck      = "Check"
	StageReport     = "Report"
)

// Step is one step of the plan.
type Step struct {
	What     string `json:"what"`
	State    string `json:"state"`
	Evidence string `json:"evidence,omitempty"`
}

// Detour is a small side task taken from one step, with the step to return to.
type Detour struct {
	What  string `json:"what"`
	From  int    `json:"from"` // 1-based step it left
	Steps int    `json:"steps"`
}

// Plan is one turn's loop state. The zero value is a turn with no plan yet.
type Plan struct {
	DoneWhen string  `json:"done_when,omitempty"`
	Steps    []Step  `json:"steps,omitempty"`
	Detour   *Detour `json:"detour,omitempty"`
	Replans  int     `json:"replans"`
	Idle     int     `json:"idle"`    // tool steps in a row that moved nothing in the plan
	Checked  bool    `json:"checked"` // Done when was checked after the last step landed
	active   bool
}

// args is what the model sends.
type args struct {
	Action   string   `json:"action"`
	DoneWhen string   `json:"done_when"`
	Steps    []string `json:"steps"`
	Step     int      `json:"step"`
	State    string   `json:"state"`
	Evidence string   `json:"evidence"`
	What     string   `json:"what"`
}

// Tool is the plan tool's schema.
func Tool() llm.Tool {
	var t llm.Tool
	t.Type = "function"
	t.Function.Name = Name
	t.Function.Description = "Keep this turn's plan, the loop's state. action set: the goal as a checkable done_when and up to " +
		fmt.Sprint(MaxSteps) + " short steps (cheapest safe path; reads before writes). action step: mark step n doing, done, failed or skipped, " +
		"with evidence for done (the file, output or number that shows it). action detour: step out for one small side task the current step needs " +
		"(what), then action back to return to the step you left; a detour gets " + fmt.Sprint(DetourSteps) + " tool steps. " +
		"action check: Done when was checked against the live result (evidence). A one-step question needs no plan."
	t.Function.Parameters = map[string]any{
		"type": "object",
		"properties": map[string]any{
			"action":    map[string]any{"type": "string", "enum": []string{"set", "step", "detour", "back", "check"}},
			"done_when": map[string]any{"type": "string", "description": "set: what is true when the task is finished, checkable"},
			"steps":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "set: the steps, in order"},
			"step":      map[string]any{"type": "integer", "description": "step: the step's number, from 1"},
			"state":     map[string]any{"type": "string", "enum": []string{Doing, Done, Failed, Skipped}},
			"evidence":  map[string]any{"type": "string", "description": "step done / check: what shows it"},
			"what":      map[string]any{"type": "string", "description": "detour: the small side task"},
		},
		"required": []string{"action"},
	}
	return t
}

// Apply runs one plan call and returns its result line. It never fails the turn: a bad call gets a fact back.
func (p *Plan) Apply(raw string) string {
	var a args
	if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &a); err != nil {
		return "Plan not changed: the arguments aren't valid JSON."
	}
	switch strings.ToLower(strings.TrimSpace(a.Action)) {
	case "set":
		return p.set(a)
	case "step":
		return p.mark(a)
	case "detour":
		return p.detour(a)
	case "back":
		return p.back("")
	case "check":
		if !p.active {
			return "No plan to check: set one first, or answer if the task needed none."
		}
		if open := p.open(); open > 0 {
			return fmt.Sprintf("Not checked: %d step(s) still open. Finish or mark them first.", open)
		}
		p.Checked, p.Idle = true, 0
		return "Checked: " + clip(a.Evidence, maxEvidenceLen) + ". Report now."
	}
	return "Plan not changed: action is one of set, step, detour, back, check."
}

func (p *Plan) set(a args) string {
	dw := clip(a.DoneWhen, maxText)
	if dw == "" {
		return "Plan not set: done_when is empty. Write what is true when the task is finished."
	}
	var steps []Step
	for _, s := range a.Steps {
		if s = clip(s, maxText); s != "" {
			steps = append(steps, Step{What: s, State: Todo})
		}
	}
	if len(steps) == 0 {
		return "Plan not set: no steps."
	}
	if len(steps) > MaxSteps {
		return fmt.Sprintf("Plan not set: %d steps, the most is %d. Merge steps, or do the smallest part that works first.", len(steps), MaxSteps)
	}
	if p.active {
		if p.Replans >= MaxReplans {
			return fmt.Sprintf("Plan not changed: the turn has replanned %d times, its limit. Finish what you can and report what is left.", MaxReplans)
		}
		p.Replans++
		// Steps already done keep their state when the new plan names them again.
		for i := range steps {
			for _, old := range p.Steps {
				if old.State == Done && strings.EqualFold(old.What, steps[i].What) {
					steps[i] = old
				}
			}
		}
	}
	p.DoneWhen, p.Steps, p.Detour, p.active, p.Checked, p.Idle = dw, steps, nil, true, false, 0
	return fmt.Sprintf("Plan set: %d steps. Start step 1.", len(steps))
}

func (p *Plan) mark(a args) string {
	if !p.active {
		return "No plan yet: set one first."
	}
	n := a.Step
	if n < 1 || n > len(p.Steps) {
		return fmt.Sprintf("No step %d: the plan has %d.", n, len(p.Steps))
	}
	st := strings.ToLower(strings.TrimSpace(a.State))
	switch st {
	case Doing, Done, Failed, Skipped:
	default:
		return "Step not marked: state is doing, done, failed or skipped."
	}
	if st == Done && strings.TrimSpace(a.Evidence) == "" {
		return "Step not marked done: give the evidence (the file, output or number that shows it)."
	}
	if p.Detour != nil && st != Doing {
		p.back("")
	}
	s := &p.Steps[n-1]
	moved := s.State != st
	s.State, s.Evidence = st, clip(a.Evidence, maxEvidenceLen)
	if moved && st != Doing {
		p.Idle, p.Checked = 0, false
	}
	if st == Failed {
		return fmt.Sprintf("Step %d failed. Retry it once with a change, skip it, or replan.", n)
	}
	if open := p.open(); open == 0 {
		return "Every step is settled. Check Done when against the live result, then report."
	}
	return fmt.Sprintf("Step %d %s. Next: step %d.", n, st, p.next())
}

func (p *Plan) detour(a args) string {
	w := clip(a.What, maxText)
	if w == "" {
		return "No detour: say what the small side task is."
	}
	if p.Detour != nil {
		return "Already on a detour (" + p.Detour.What + "). Finish it and go back first."
	}
	from := p.next()
	if !p.active {
		from = 0
	}
	p.Detour = &Detour{What: w, From: from}
	p.Idle = 0
	return fmt.Sprintf("Detour: %s. You have %d tool steps, then go back.", w, DetourSteps)
}

func (p *Plan) back(why string) string {
	if p.Detour == nil {
		return "Not on a detour."
	}
	from := p.Detour.From
	p.Detour = nil
	p.Idle = 0
	line := "Back from the detour"
	if why != "" {
		line += " (" + why + ")"
	}
	if from > 0 {
		return fmt.Sprintf("%s. Continue step %d: %s.", line, from, p.Steps[from-1].What)
	}
	return line + "."
}

// open is how many steps are not yet settled.
func (p *Plan) open() int {
	n := 0
	for _, s := range p.Steps {
		if s.State == Todo || s.State == Doing {
			n++
		}
	}
	return n
}

// next is the 1-based number of the step to work on (the one doing, else the first todo), 0 when none.
func (p *Plan) next() int {
	for i, s := range p.Steps {
		if s.State == Doing {
			return i + 1
		}
	}
	for i, s := range p.Steps {
		if s.State == Todo {
			return i + 1
		}
	}
	return 0
}

// Stage is where the turn stands in the loop.
func (p *Plan) Stage() string {
	switch {
	case p == nil || !p.active:
		return StageUnderstand
	case p.open() > 0:
		return StageAct
	case !p.Checked:
		return StageCheck
	}
	return StageReport
}

// Tick is called once after each tool step. planCalled says whether the step called the plan tool; fresh whether
// it brought back a result the turn hadn't seen. It returns a line to add to the step's last result ("" for none)
// and whether the turn should wrap up now.
//
// Before a plan, the turn gets one nudge to set one and is never wrapped here (a long turn that keeps making
// progress runs on; the stall count still ends one that doesn't). With a plan, each tool step that moves no plan
// step adds 1 to Idle, 2 when it also brought back nothing new, so circling on the same call reaches the limit
// twice as fast as slow honest work. The turn is told at NudgeAfter and again at twice that, and wraps up at
// WrapAfter.
func (p *Plan) Tick(planCalled, fresh bool) (line string, wrap bool) {
	if p == nil {
		return "", false
	}
	if p.Detour != nil && !planCalled {
		p.Detour.Steps++
		if p.Detour.Steps >= DetourSteps {
			return "[Loop] " + p.back("its tool steps are used"), false
		}
		return "", false
	}
	if planCalled {
		return "", false
	}
	before := p.Idle
	if !p.active {
		p.Idle++
		if p.Idle == NudgeAfter {
			return fmt.Sprintf("[Loop] %d tool steps and no plan. If this needs more than one step, set the plan now; if you have the answer, give it.", p.Idle), false
		}
		return "", false
	}
	p.Idle++
	if !fresh {
		p.Idle++
	}
	switch {
	case p.Idle >= WrapAfter:
		return "", true
	case before < 2*NudgeAfter && p.Idle >= 2*NudgeAfter:
		return fmt.Sprintf("[Loop] Still no step of the plan moved. Mark step %d done, failed or skipped now, or replan; the turn wraps up soon.", max(p.next(), 1)), false
	case before < NudgeAfter && p.Idle >= NudgeAfter:
		return fmt.Sprintf("[Loop] %d tool steps and no step of the plan moved. Mark step %d done, failed or skipped, take a detour for what blocks it, or replan.", p.Idle, max(p.next(), 1)), false
	}
	return "", false
}

// Render is the plan's part of the system line: the stage, Done when, each step, and the detour. "" before a plan,
// except the loop's one line, which every tool turn gets.
func (p *Plan) Render() string {
	var w strings.Builder
	w.WriteString(" " + LoopLine)
	if p == nil || !p.active {
		return w.String()
	}
	w.WriteString("\n\nThis turn's plan (kept by the app from your plan calls; internal, never write it in a reply). Stage: " + p.Stage() + ".")
	w.WriteString("\nDone when: " + p.DoneWhen)
	for i, s := range p.Steps {
		mark := map[string]string{Todo: "[ ]", Doing: "[>]", Done: "[x]", Failed: "[!]", Skipped: "[-]"}[s.State]
		w.WriteString(fmt.Sprintf("\n  %s %d. %s", mark, i+1, s.What))
		if s.Evidence != "" {
			w.WriteString(" (" + s.Evidence + ")")
		}
	}
	if d := p.Detour; d != nil {
		w.WriteString(fmt.Sprintf("\nOn a detour: %s (%d of %d tool steps). Then back to step %d.", d.What, d.Steps, DetourSteps, d.From))
	}
	return w.String()
}

// Rubric is the plan as a checker reads it: Done when and each step with its state. "" before a plan.
func (p *Plan) Rubric() string {
	if p == nil || !p.active {
		return ""
	}
	var w strings.Builder
	w.WriteString("Done when:\n- " + p.DoneWhen + "\nPlan:")
	for i, s := range p.Steps {
		w.WriteString(fmt.Sprintf("\n%d. %s (%s)", i+1, s.What, s.State))
	}
	return w.String()
}

// LoopLine is the fixed loop, as the working model reads it on every tool turn.
const LoopLine = "Argus works in one loop: Understand (the goal as a checkable Done when), Plan (a few steps, kept with the plan tool), " +
	"Act (one step or one batch of independent steps), Check (the live result, by a path other than the tool that acted), Report (whether Done when was met, with the evidence, and what is left). " +
	"A question one step answers skips the plan. A small thing the current step needs is a detour, and the loop comes back to the step it left. " +
	"Each step either lands or is marked failed; the same call again with nothing changed is not a step. A small result that works beats a big one that doesn't."

func clip(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n]
	}
	return s
}
