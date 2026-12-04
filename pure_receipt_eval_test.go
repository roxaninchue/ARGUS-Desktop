package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The claim check on the 4 Dec eval replies (docs/testing/eval-runs): every reply the eval graded a pass must list no
// unproven claim (no false alarms on good answers). Each call is taken as having run and succeeded, since the runs
// kept only the tool names.
func TestClaimCheckOnEvalReplies(t *testing.T) {
	files, _ := filepath.Glob("docs/testing/eval-runs/*.json")
	if len(files) == 0 {
		t.Skip("no eval runs")
	}
	total, flagged := 0, 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var run struct {
			Cases []struct {
				ID     string   `json:"id"`
				Called []string `json:"called"`
				Reply  string   `json:"reply"`
				Pass   bool     `json:"pass"`
			} `json:"cases"`
		}
		if err := json.Unmarshal(b, &run); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		for _, c := range run.Cases {
			var its []receiptItem
			for _, n := range c.Called {
				its = append(its, receiptItem{Tool: n, Outcome: "exit 0", OK: true, ran: true})
			}
			u := unproven(c.Reply, its)
			total++
			if len(u) > 0 {
				flagged++
				t.Logf("%s %s (pass=%v): %q", filepath.Base(f), c.ID, c.Pass, u)
				if c.Pass {
					t.Errorf("false alarm on a passing reply: %s %s %q", filepath.Base(f), c.ID, u)
				}
			}
		}
	}
	t.Logf("%d replies checked, %d with an unproven claim", total, flagged)
}
