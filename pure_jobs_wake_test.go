package main

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Finn, 2026-12-14: a wait on a job ends the moment it exits, and the job's whole output comes back, not its last
// 40 lines.
func TestPureJobWaitEndsAtExitWithWholeOutput(t *testing.T) {
	a, s, _ := pureJobApp(t, "ask")
	pureConfirmHook = func(string) bool { return true }
	ctx := withDeclines(context.Background())
	id := startJob(t, a, s, "sleep 1.6; for i in $(seq 1 120); do echo row$i; done; exit 2")
	start := time.Now()
	res := a.pureRun(ctx, s, jobCall("1", "job_log", fmt.Sprintf(`{"id":%d,"wait":60}`, id)))
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("the wait ran on after the exit: %s", d)
	}
	if !strings.Contains(res, fmt.Sprintf("job %d exited with code 2", id)) {
		t.Fatalf("why the wait ended: %q", res[:min(len(res), 200)])
	}
	for _, w := range []string{"\nrow1\n", "\nrow60\n", "\nrow120"} {
		if !strings.Contains(res, w) {
			t.Fatalf("lacks %q: the ended job wasn't read whole:\n%s", w, res)
		}
	}
	// lines still means lines
	res = a.pureRun(ctx, s, jobCall("2", "job_log", fmt.Sprintf(`{"id":%d,"lines":2}`, id)))
	if !strings.HasSuffix(res, "Last 2 lines:\nrow119\nrow120") {
		t.Fatalf("lines 2: %q", res)
	}
}
