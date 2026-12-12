//go:build !windows

package main

import (
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// Unreleased: removing jobs from Background Tasks through the app's bindings (jobs_dismiss_app.go). What the
// Overview and the Jobs page read is App.Jobs(), so that is what is checked.

func dismissApp(t *testing.T) (*App, *tools.Env) {
	t.Helper()
	path, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no shell")
	}
	e := &tools.Env{Shell: tools.NewShell("sh", path, t.TempDir()), Jobs: &tools.Jobs{}}
	return &App{env: e}, e
}

func waitEnded(t *testing.T, e *tools.Env, id int) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if v, ok := e.Jobs.View(id, ""); ok && !v.Running {
			return
		}
	}
	t.Fatalf("job %d didn't end", id)
}

func TestAppJobDismissFinishedAndRunning(t *testing.T) {
	a, e := dismissApp(t)
	done, err := e.Jobs.Start(e.Shell, "perch login github 2>&1; exit 0")
	if err != nil {
		t.Fatal(err)
	}
	run, err := e.Jobs.Start(e.Shell, "sleep 60")
	if err != nil {
		t.Fatal(err)
	}
	waitEnded(t, e, done.ID)
	if list := a.Jobs(); !strings.Contains(list, "[exited ") || !strings.Contains(list, "[running ") {
		t.Fatalf("setup: %q", list)
	}

	r := a.JobDismiss(done.ID)
	if !r.Removed || r.Stopped || r.Error != "" {
		t.Fatalf("finished: %+v", r)
	}
	r = a.JobDismiss(run.ID)
	if !r.Removed || !r.Stopped || r.Error != "" {
		t.Fatalf("running: %+v", r)
	}
	// Polls (the Overview every 15 s, the job count every 4 s) read the same list: nothing comes back.
	for i := 0; i < 3; i++ {
		if got := a.Jobs(); got != "No background jobs." {
			t.Fatalf("poll %d after removing both: %q", i, got)
		}
	}
	if r := a.JobDismiss(done.ID); r.Removed || !strings.HasPrefix(r.Error, "No job") {
		t.Fatalf("again: %+v", r)
	}
	if r := a.JobDismiss(42); r.Removed || r.Error == "" {
		t.Fatalf("unknown: %+v", r)
	}
}

func TestAppJobsClearTakesOnlyFinished(t *testing.T) {
	a, e := dismissApp(t)
	var ids []int
	for _, c := range []string{"exit 0", "exit 255", "echo hi"} {
		j, err := e.Jobs.Start(e.Shell, c)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, j.ID)
	}
	bot, err := e.Jobs.StartAs(e.Shell, "true", "true", "bot:b1")
	if err != nil {
		t.Fatal(err)
	}
	run, err := e.Jobs.Start(e.Shell, "sleep 60")
	if err != nil {
		t.Fatal(err)
	}
	defer e.Jobs.Stop(run.ID, "")
	for _, id := range append(ids, bot.ID) {
		waitEnded(t, e, id)
	}
	if n := a.JobsClear(); n != 4 {
		t.Fatalf("JobsClear = %d, want 4", n)
	}
	got := a.Jobs()
	if rows := regexp.MustCompile(`(?m)^Job \d+ \[`).FindAllString(got, -1); len(rows) != 1 || !strings.Contains(got, "[running ") || !strings.Contains(got, "sleep 60") {
		t.Fatalf("left %q, want only the running job", got)
	}
	if n := a.JobsClear(); n != 0 {
		t.Fatalf("second Clear = %d", n)
	}
}

// With no env (before startup) the bindings answer instead of panicking.
func TestAppJobDismissBeforeStartup(t *testing.T) {
	a := &App{}
	if r := a.JobDismiss(1); r.Removed || r.Error == "" {
		t.Fatalf("%+v", r)
	}
	if n := a.JobsClear(); n != 0 {
		t.Fatal(n)
	}
}
