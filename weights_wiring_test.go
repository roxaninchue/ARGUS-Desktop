package main

import (
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// The loop guard and the tool loop run on the numbers in weights.json, not on copies of their own.
func TestHarnessRunsOnTheWeightsFile(t *testing.T) {
	w := weights.Default
	got := map[string][2]float64{
		"loop_similar":          {loopSimilar, w.LoopSimilar},
		"loop_note_at":          {float64(loopNoteAt), float64(w.LoopNoteAt)},
		"loop_leven_max":        {float64(loopLevenMax), float64(w.LoopLevenMax)},
		"loop_search_similar":   {loopSearchSimilar, w.LoopSearchSimilar},
		"loop_window":           {float64(loopWindow), float64(w.LoopWindow)},
		"loop_min_run":          {float64(loopMinRun), float64(w.LoopMinRun)},
		"loop_min_reps":         {float64(loopMinReps), float64(w.LoopMinReps)},
		"loop_screen_near":      {loopScreenNear, float64(w.LoopScreenNear)},
		"nudge_step":            {float64(pureNudgeStep), float64(w.NudgeStep)},
		"shell_timeout_seconds": {float64(pureShellTimeout), float64(w.ShellTimeoutSeconds)},
		"output_cap_chars":      {float64(pureOutCap), float64(w.OutputCapChars)},
		"turn_minutes":          {float64(pureTurnMinutes), float64(w.TurnMinutes)},
		"stall_steps":           {float64(pureStallSteps), float64(w.StallSteps)},
		"wrap_tries":            {float64(pureWrapTries), float64(w.WrapTries)},
	}
	if len(got) != len(weights.Fields())-1 { // every field but version
		t.Fatalf("checked %d settings, the file has %d", len(got), len(weights.Fields())-1)
	}
	for name, v := range got {
		if v[0] != v[1] {
			t.Errorf("%s: harness uses %v, weights.json says %v", name, v[0], v[1])
		}
	}
}
