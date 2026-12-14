package tools

import (
	"context"
	"strings"
	"testing"
	"time"
)

// A job's output and its end wake JobsChanged's waiters at once.
func TestJobsChangedWakesOnOutputAndExit(t *testing.T) {
	sh := NewShell("sh", "/bin/sh", t.TempDir())
	var js Jobs
	ch := JobsChanged()
	j, err := js.Start(sh, "sleep 0.3; echo hi; sleep 0.3")
	if err != nil {
		t.Fatal(err)
	}
	defer js.StopAll()
	select {
	case <-ch:
	case <-time.After(5 * time.Second):
		t.Fatal("no wake on output")
	}
	for end := time.Now().Add(5 * time.Second); ; {
		ch = JobsChanged()
		if v := j.view(); !v.Running {
			break
		}
		select {
		case <-ch:
		case <-time.After(time.Until(end)):
			t.Fatal("no wake on exit")
		}
	}
}

// RunOrKeep's until is seen the moment the output shows it, not on the next tick of a slow ticker.
func TestRunOrKeepUntilWakesAtOnce(t *testing.T) {
	sh := NewShell("sh", "/bin/sh", t.TempDir())
	var js Jobs
	defer js.StopAll()
	start := time.Now()
	out, id := js.RunOrKeep(context.Background(), sh, "sleep 0.2; echo READY; sleep 30", "", 20*time.Second, func(s string) bool { return strings.Contains(s, "READY") })
	if id == 0 {
		t.Fatalf("not kept as a job: %q", out)
	}
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Fatalf("until seen after %s (the safety ticker is 1s)", d)
	}
	// and a command that exits returns at once with its whole output
	start = time.Now()
	out, id = js.RunOrKeep(context.Background(), sh, "seq 1 300; sleep 0.1", "", 20*time.Second, nil)
	if id != 0 || time.Since(start) > 3*time.Second || !strings.Contains(out, "\n1\n") || !strings.Contains(out, "\n300") {
		t.Fatalf("id %d after %s: %q", id, time.Since(start), out[:min(len(out), 80)])
	}
}

// A foreground command that times out keeps as much of its output as one that finished.
func TestRunCtxTimeoutKeepsOutput(t *testing.T) {
	sh := NewShell("sh", "/bin/sh", t.TempDir())
	out := sh.Run("for i in $(seq 1 1500); do echo line-$i-xxxxx; done; sleep 30", 2*time.Second)
	if !strings.HasPrefix(out, "exit 124 · timed out") || !strings.Contains(out, "line-1500-") || !strings.Contains(out, "line-1000-") {
		t.Fatalf("%q", out[:min(len(out), 200)])
	}
	if strings.Contains(out, cwdMark) {
		t.Fatal("cwd marker left in")
	}
}
