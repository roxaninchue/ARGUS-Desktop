package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// The real runner hands the replay runner the candidate file, the tasks and the run number, and keeps one row per
// task: the scored attempt over a lost one, and never another candidate's row.
func TestReplayRunnerPicksItsRows(t *testing.T) {
	dir := t.TempDir()
	raw := filepath.Join(dir, "raw.jsonl")
	cand, _ := weights.Default.Set("output_cap_chars", 16000)
	other, _ := weights.Default.Set("stall_steps", 20)
	appendJSONL(raw, []Result{{Task: "a", Model: "m", Weights: other.ID(), Run: 1, Pass: true}})
	var got map[string]string
	r := &replayRunner{Dir: dir, Raw: raw, Name: "m", Minutes: 10, exec: func(_ context.Context, env []string) error {
		got = map[string]string{}
		for _, kv := range env {
			k, v, _ := strings.Cut(kv, "=")
			got[k] = v
		}
		b, err := os.ReadFile(got[weights.Env])
		if err != nil {
			return err
		}
		var w weights.Weights
		json.Unmarshal(b, &w)
		id := w.ID()
		return appendJSONL(raw, []Result{
			{Task: "a", Model: "m", Weights: id, Run: 2, Infra: true, Error: "gateway 502"},
			{Task: "a", Model: "m", Weights: id, Run: 2, Pass: false, Steps: 9},
			{Task: "b", Model: "m", Weights: id, Run: 2, Pass: true},
			{Task: "b", Model: "other", Weights: id, Run: 2, Pass: false},
		})
	}}
	rows, err := r.Run(context.Background(), cand, "train", []string{"a", "b"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got["ARGUS_REPLAY_ONLY"] != "a,b" || got["ARGUS_REPLAY_RUN"] != "2" || got["ARGUS_LIVE_MODEL"] != "m" || got["ARGUS_TEST_REAL_KEYS"] != "1" ||
		got["ARGUS_REPLAY_OUT"] != raw || !strings.HasSuffix(got[weights.Env], cand.ID()+".json") {
		t.Fatalf("env %v", got)
	}
	if len(rows) != 2 || rows[0].Task != "a" || rows[0].Infra || rows[0].Steps != 9 || !rows[1].Pass {
		t.Fatalf("rows %+v", rows)
	}
	if _, err := r.Run(context.Background(), cand, "train", []string{"a", "c"}, 2); err == nil {
		t.Fatal("a task with no result went unnoticed")
	}
}
