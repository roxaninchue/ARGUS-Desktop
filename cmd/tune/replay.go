package main

import (
	"context"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// replayRunner runs tasks with the real harness: the replay runner (TestReplayRun in replay_live_test.go) with
// ARGUS_WEIGHTS pointing at the settings under test. It appends every attempt to Raw; Run returns the one row that
// counts per task (the scored attempt, or the last lost one when every try was lost). A stopped Run continues where
// it was, since the replay runner skips attempts already in Raw for this model, weights and run.
type replayRunner struct {
	Repo     string // the repository root, where `go test` runs
	Dir      string // candidate files go in Dir/candidates
	Raw      string // the replay runner's results file
	Name     string // the pinned model, ARGUS_LIVE_MODEL
	Provider string // ARGUS_LIVE_PROVIDER; empty for the gateway
	Minutes  int    // cap on one attempt
	Stdout   *os.File

	// exec runs the replay runner with env added; tests swap it.
	exec func(ctx context.Context, env []string) error
}

func (r *replayRunner) Model() string { return r.Name }

func (r *replayRunner) Run(ctx context.Context, w weights.Weights, set string, tasks []string, run int) ([]Result, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	file := filepath.Join(r.Dir, "candidates", w.ID()+".json")
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return nil, err
	}
	if err := writeWeights(file, w); err != nil {
		return nil, err
	}
	env := []string{
		weights.Env + "=" + file,
		"ARGUS_REPLAY_OUT=" + r.Raw,
		"ARGUS_REPLAY_ONLY=" + strings.Join(tasks, ","),
		"ARGUS_REPLAY_RUN=" + strconv.Itoa(run),
		"ARGUS_REPLAY_MINUTES=" + strconv.Itoa(max(r.Minutes, 1)),
		"ARGUS_LIVE_MODEL=" + r.Name,
		"ARGUS_TEST_REAL_KEYS=1", // otherwise the test binary clears provider keys from its environment
	}
	if r.Provider != "" {
		env = append(env, "ARGUS_LIVE_PROVIDER="+r.Provider)
	}
	run1 := r.exec
	if run1 == nil {
		run1 = r.goTest
	}
	runErr := run1(ctx, env)
	rows, err := r.pick(w, tasks, run)
	if err != nil {
		return rows, err
	}
	if runErr != nil {
		return rows, fmt.Errorf("replay runner: %w", runErr)
	}
	if len(rows) < len(tasks) {
		return rows, fmt.Errorf("replay runner left %d of %d tasks without a result", len(tasks)-len(rows), len(tasks))
	}
	return rows, nil
}

// pick reads Raw for this model, weights and run, keeping the row that counts per task, in the order of tasks. A row
// tagged with other weights than asked for means ARGUS_WEIGHTS was not honored, which would void the experiment.
func (r *replayRunner) pick(w weights.Weights, tasks []string, run int) ([]Result, error) {
	all, err := readJSONL[Result](r.Raw)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, t := range tasks {
		want[t] = true
	}
	best := map[string]Result{}
	for _, row := range all {
		if row.Model != r.Name || row.Run != run || !want[row.Task] {
			continue
		}
		if row.Weights != w.ID() {
			// Another candidate's run of the same task and number is fine; only this call's rows matter. A row for
			// these tasks with no matching weights at all is caught below as a missing result.
			continue
		}
		if prev, ok := best[row.Task]; ok && !prev.Infra {
			continue // the scored attempt stands; later rows would be reruns that should not exist
		}
		best[row.Task] = row
	}
	var out []Result
	for _, t := range tasks {
		if row, ok := best[t]; ok {
			out = append(out, row)
		}
	}
	return out, nil
}

func (r *replayRunner) goTest(ctx context.Context, env []string) error {
	args := []string{"test", "-tags", "live webkit2_41", "-run", "^TestReplayRun$", "-count=1", "-v", "-timeout", "0", "."}
	name := "go"
	if _, err := exec.LookPath("xvfb-run"); err == nil && os.Getenv("DISPLAY") == "" {
		name, args = "xvfb-run", append([]string{"-a", "go"}, args...)
	}
	cmd := hidecmd.Hide(exec.CommandContext(ctx, name, args...))
	cmd.Dir, cmd.Env = r.Repo, append(os.Environ(), env...)
	cmd.Stdout, cmd.Stderr = r.Stdout, r.Stdout
	return cmd.Run()
}
