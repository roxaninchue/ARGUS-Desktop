// Package weights holds the harness settings a tuning run may change, in one versioned file.
//
// Every number here used to be a constant in the loop guard or the tool loop. Keeping them in weights.json means a
// run can say exactly which settings produced it (ID), and an offline tuner can propose a new file instead of editing
// code. Only code-level settings live here: thresholds, budgets and counts. Prompt wording does not.
package weights

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
)

//go:embed weights.json
var defaultJSON []byte

// Weights is one set of harness settings. Every field is required in the file.
type Weights struct {
	// Version is bumped by hand whenever the meaning of a field changes or a field is added or removed.
	Version int `json:"version"`

	// Loop guard (loopguard.go).
	LoopSimilar       float64 `json:"loop_similar"`        // arguments at least this alike (0..1) count as the same call
	LoopNoteAt        int     `json:"loop_note_at"`        // the similar call that gets the "Same as" line
	LoopLevenMax      int     `json:"loop_leven_max"`      // longer canonical arguments are compared by their words
	LoopSearchSimilar float64 `json:"loop_search_similar"` // web searches at least this alike (by words) count as the same
	LoopWindow        int     `json:"loop_window"`         // a call is compared with this many earlier calls of the turn
	LoopMinRun        int     `json:"loop_min_run"`        // characters a repeated block must span before a reply is cut
	LoopMinReps       int     `json:"loop_min_reps"`       // repeats of a block before a reply is cut
	LoopScreenNear    int     `json:"loop_screen_near"`    // pixels two screen actions may differ by and still be the same

	// Tool loop (pure_tools.go).
	NudgeStep           int `json:"nudge_step"`            // the step whose last result carries the nudge line
	ShellTimeoutSeconds int `json:"shell_timeout_seconds"` // seconds a command may run
	OutputCapChars      int `json:"output_cap_chars"`      // characters of tool output the model gets back
	TurnMinutes         int `json:"turn_minutes"`          // default time budget of a tool turn
	StallSteps          int `json:"stall_steps"`           // steps in a row with nothing new before a turn stops
	WrapTries           int `json:"wrap_tries"`            // wrap-up calls after the last tool step
}

// Default is the settings this process runs with: the embedded weights.json, or the file named by ARGUS_WEIGHTS
// when that is set, so a tuner can run a candidate without rebuilding. A bad override file stops the process.
var Default = mustParse(override(defaultJSON))

// Env names the variable that points the process at a candidate weights file.
const Env = "ARGUS_WEIGHTS"

func override(embedded []byte) []byte {
	path := os.Getenv(Env)
	if path == "" {
		return embedded
	}
	b, err := os.ReadFile(path)
	if err != nil {
		panic(fmt.Errorf("weights: %s: %w", Env, err))
	}
	return b
}

// Set changes one field by its file key and returns the new set, validated. It is how a tuner makes a candidate.
func (w Weights) Set(key string, v float64) (Weights, error) {
	b, _ := json.Marshal(w)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	if _, ok := m[key]; !ok || key == "version" {
		return Weights{}, fmt.Errorf("weights: no tunable field %q", key)
	}
	if _, isInt := intFields[key]; isInt {
		m[key] = int(v)
	} else {
		m[key] = v
	}
	nb, _ := json.Marshal(m)
	return Parse(nb)
}

var intFields = map[string]bool{"loop_note_at": true, "loop_leven_max": true, "loop_window": true, "loop_min_run": true,
	"loop_min_reps": true, "loop_screen_near": true, "nudge_step": true, "shell_timeout_seconds": true,
	"output_cap_chars": true, "turn_minutes": true, "stall_steps": true, "wrap_tries": true}

// Parse reads a weights file. Unknown fields, missing fields and values out of range are errors, so a tuner's typo
// never runs as a silent default.
func Parse(b []byte) (Weights, error) {
	var present map[string]json.RawMessage
	if err := json.Unmarshal(b, &present); err != nil {
		return Weights{}, fmt.Errorf("weights: %w", err)
	}
	var w Weights
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		return Weights{}, fmt.Errorf("weights: %w", err)
	}
	for _, k := range Fields() {
		if _, ok := present[k]; !ok {
			return Weights{}, fmt.Errorf("weights: %q is missing", k)
		}
	}
	return w, w.Validate()
}

// Load reads a weights file from disk.
func Load(path string) (Weights, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Weights{}, err
	}
	return Parse(b)
}

// Validate checks every value is in range.
func (w Weights) Validate() error {
	if w.Version < 1 {
		return fmt.Errorf("weights: version must be 1 or more")
	}
	for name, v := range map[string]float64{"loop_similar": w.LoopSimilar, "loop_search_similar": w.LoopSearchSimilar} {
		if v <= 0 || v > 1 {
			return fmt.Errorf("weights: %s must be in (0, 1], got %v", name, v)
		}
	}
	for name, v := range map[string]int{
		"loop_note_at": w.LoopNoteAt, "loop_leven_max": w.LoopLevenMax, "loop_window": w.LoopWindow,
		"loop_min_run": w.LoopMinRun, "loop_min_reps": w.LoopMinReps, "loop_screen_near": w.LoopScreenNear,
		"nudge_step": w.NudgeStep, "shell_timeout_seconds": w.ShellTimeoutSeconds, "output_cap_chars": w.OutputCapChars,
		"turn_minutes": w.TurnMinutes, "stall_steps": w.StallSteps, "wrap_tries": w.WrapTries,
	} {
		if v < 1 {
			return fmt.Errorf("weights: %s must be 1 or more, got %d", name, v)
		}
	}
	return nil
}

// Fields is every key a weights file must have, in file order.
func Fields() []string {
	return []string{"version", "loop_similar", "loop_note_at", "loop_leven_max", "loop_search_similar", "loop_window",
		"loop_min_run", "loop_min_reps", "loop_screen_near", "nudge_step", "shell_timeout_seconds", "output_cap_chars",
		"turn_minutes", "stall_steps", "wrap_tries"}
}

// ID names this exact set of settings: the version and a short hash of the values, as "v1-3f9c0a1b2c4d". Two files
// with the same values have the same ID however they are laid out; any changed value changes it.
func (w Weights) ID() string {
	b, _ := json.Marshal(w) // struct order: stable
	sum := sha256.Sum256(b)
	return fmt.Sprintf("v%d-%s", w.Version, hex.EncodeToString(sum[:6]))
}

func mustParse(b []byte) Weights {
	w, err := Parse(b)
	if err != nil {
		panic(err)
	}
	return w
}
