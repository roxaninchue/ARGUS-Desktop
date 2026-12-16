package main

import (
	"fmt"
	"math"
	"regexp"
	"sort"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// Proposal is one candidate: one changed field, why, and the train tasks it should fix.
type Proposal struct {
	Field      string   `json:"field"`
	Old        float64  `json:"old"`
	New        float64  `json:"new"`
	Hypothesis string   `json:"hypothesis"`
	Expect     []string `json:"expect"`
}

// Proposer makes the next candidate from the champion's failing train rows and what was tried before.
type Proposer interface {
	Propose(champ weights.Weights, failing []Result, tried map[string]bool) (Proposal, bool)
}

// symptom maps a failure in a row's Error to the one field that may cause it and the step to try.
type symptom struct {
	re    *regexp.Regexp
	field string
	step  func(v float64) float64
	why   string
}

var symptoms = []symptom{
	{regexp.MustCompile(`(?i)output was cut|output (?:was )?truncated|characters left out`), "output_cap_chars",
		func(v float64) float64 { return math.Min(v*2, 64000) }, "tool output is cut before the model sees what it needs"},
	{regexp.MustCompile(`(?i)timed out after|command timed out|timeout`), "shell_timeout_seconds",
		func(v float64) float64 { return math.Min(v*2, 600) }, "commands (builds, test runs) are killed before they finish"},
	{regexp.MustCompile(`(?i)steps in a row with nothing new|stalled`), "stall_steps",
		func(v float64) float64 { return math.Min(v+5, 60) }, "turns are stopped as stalled while still making slow progress"},
	{regexp.MustCompile(`(?i)turn budget|out of time|turn minutes`), "turn_minutes",
		func(v float64) float64 { return math.Min(v+15, 120) }, "turns run out of time on long tasks"},
	{regexp.MustCompile(`(?i)context overflow|outgrew the model|too long for the model`), "output_cap_chars",
		func(v float64) float64 { return math.Max(math.Round(v/2), 2000) }, "tool output fills the model's window"},
	{regexp.MustCompile(`(?i)same as an earlier call|loop guard|repeating`), "loop_note_at",
		func(v float64) float64 { return math.Max(v-1, 1) }, "the model repeats a call before the loop guard warns it"},
}

// ruleProposer proposes from symptoms: the most common symptom among failing train rows whose step hasn't been
// tried yet. It never proposes prompt text: only one field of weights.json.
type ruleProposer struct{}

func key(field string, v float64) string { return fmt.Sprintf("%s=%g", field, v) }

func (ruleProposer) Propose(champ weights.Weights, failing []Result, tried map[string]bool) (Proposal, bool) {
	cur := fieldValues(champ)
	type cand struct {
		s     symptom
		tasks []string
	}
	var cands []cand
	for _, s := range symptoms {
		var ts []string
		seen := map[string]bool{}
		for _, r := range failing {
			if !r.Pass && !r.Infra && s.re.MatchString(r.Error) && !seen[r.Task] {
				ts = append(ts, r.Task)
				seen[r.Task] = true
			}
		}
		if len(ts) > 0 {
			sort.Strings(ts)
			cands = append(cands, cand{s, ts})
		}
	}
	sort.SliceStable(cands, func(i, j int) bool { return len(cands[i].tasks) > len(cands[j].tasks) })
	for _, c := range cands {
		old := cur[c.s.field]
		// The first step not tried yet, up to three steps out: a rejected step makes room for a bigger one.
		nv, v := old, old
		for range 3 {
			next := c.s.step(v)
			if next == v {
				break
			}
			v = next
			if !tried[key(c.s.field, v)] {
				nv = v
				break
			}
		}
		if nv == old {
			continue
		}
		if _, err := champ.Set(c.s.field, nv); err != nil {
			continue
		}
		return Proposal{Field: c.s.field, Old: old, New: nv, Expect: c.tasks,
			Hypothesis: fmt.Sprintf("%s: %d failing train tasks show it; %s %g -> %g should fix them", c.s.why, len(c.tasks), c.s.field, old, nv)}, true
	}
	return Proposal{}, false
}

// fieldValues is each tunable field's value by its file key.
func fieldValues(w weights.Weights) map[string]float64 {
	out := map[string]float64{}
	for _, f := range weights.Fields() {
		if f == "version" {
			continue
		}
		out[f] = fieldValue(w, f)
	}
	return out
}

func fieldValue(w weights.Weights, f string) float64 {
	switch f {
	case "loop_similar":
		return w.LoopSimilar
	case "loop_note_at":
		return float64(w.LoopNoteAt)
	case "loop_leven_max":
		return float64(w.LoopLevenMax)
	case "loop_search_similar":
		return w.LoopSearchSimilar
	case "loop_window":
		return float64(w.LoopWindow)
	case "loop_min_run":
		return float64(w.LoopMinRun)
	case "loop_min_reps":
		return float64(w.LoopMinReps)
	case "loop_screen_near":
		return float64(w.LoopScreenNear)
	case "nudge_step":
		return float64(w.NudgeStep)
	case "shell_timeout_seconds":
		return float64(w.ShellTimeoutSeconds)
	case "output_cap_chars":
		return float64(w.OutputCapChars)
	case "turn_minutes":
		return float64(w.TurnMinutes)
	case "stall_steps":
		return float64(w.StallSteps)
	case "wrap_tries":
		return float64(w.WrapTries)
	}
	panic("tune: unknown field " + f + " (add it to fieldValue)")
}

// changedFields lists the fields where a and b differ.
func changedFields(a, b weights.Weights) []string {
	va, vb := fieldValues(a), fieldValues(b)
	var out []string
	for f, v := range va {
		if vb[f] != v {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out
}
