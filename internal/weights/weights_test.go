package weights

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shipped file parses and holds the values the harness ran on before the file existed.
func TestDefaultWeightsMatchTheOldConstants(t *testing.T) {
	want := Weights{Version: 1, LoopSimilar: 0.85, LoopNoteAt: 3, LoopLevenMax: 2000, LoopSearchSimilar: 2.0 / 3,
		LoopWindow: 20, LoopMinRun: 1200, LoopMinReps: 12, LoopScreenNear: 12, NudgeStep: 8, ShellTimeoutSeconds: 60,
		OutputCapChars: 8000, TurnMinutes: 30, StallSteps: 15, WrapTries: 2}
	if Default != want {
		t.Fatalf("Default = %+v\nwant      %+v", Default, want)
	}
	if !strings.HasPrefix(Default.ID(), "v1-") || len(Default.ID()) != len("v1-")+12 {
		t.Fatalf("ID = %q", Default.ID())
	}
}

// A file with an unknown field, a missing field or a value out of range is refused, not run with a default.
func TestParseRefusesBadFiles(t *testing.T) {
	good := string(defaultJSON)
	cases := map[string]string{
		"unknown":  strings.Replace(good, `"wrap_tries": 2`, `"wrap_tries": 2, "wrap_trys": 3`, 1),
		"missing":  strings.Replace(good, `"loop_window": 20,`, ``, 1),
		"zero":     strings.Replace(good, `"stall_steps": 15`, `"stall_steps": 0`, 1),
		"over one": strings.Replace(good, `"loop_similar": 0.85`, `"loop_similar": 1.5`, 1),
		"version":  strings.Replace(good, `"version": 1`, `"version": 0`, 1),
		"not json": `{`,
	}
	for name, s := range cases {
		if s == good {
			t.Fatalf("%s: replacement did not apply", name)
		}
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("%s: parsed without error", name)
		}
	}
}

// The ID follows the values, not the layout: reformatting keeps it, changing one value changes it.
func TestIDFollowsValues(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "w.json")
	flat := strings.Join(strings.Fields(string(defaultJSON)), "")
	if err := os.WriteFile(p, []byte(flat), 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if w.ID() != Default.ID() {
		t.Fatalf("reformatted ID %s != %s", w.ID(), Default.ID())
	}
	w.StallSteps++
	if w.ID() == Default.ID() {
		t.Fatal("changed value kept the same ID")
	}
}

// ARGUS_WEIGHTS points a process at a candidate file, and Set makes one changed field at a time.
func TestOverrideAndSet(t *testing.T) {
	c, err := Default.Set("stall_steps", 9)
	if err != nil || c.StallSteps != 9 || c.ID() == Default.ID() {
		t.Fatalf("Set: %+v %v", c, err)
	}
	if _, err := Default.Set("version", 2); err == nil {
		t.Fatal("version must not be tunable")
	}
	if _, err := Default.Set("loop_similar", 1.5); err == nil {
		t.Fatal("out of range value accepted")
	}
	b, _ := json.Marshal(c)
	p := filepath.Join(t.TempDir(), "w.json")
	os.WriteFile(p, b, 0o644)
	t.Setenv(Env, p)
	if got := mustParse(override(defaultJSON)); got != c {
		t.Fatalf("override = %+v", got)
	}
}
