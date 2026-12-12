//go:build !windows

package tools

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// Unreleased: removing jobs from Background Tasks (jobs_dismiss.go).

func dismissShell(t *testing.T) *Shell {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}
	path, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no shell")
	}
	return NewShell("sh", path, t.TempDir())
}

func waitJob(t *testing.T, j *job) {
	t.Helper()
	if !j.waitDone(10 * time.Second) {
		t.Fatalf("job %d didn't end", j.ID)
	}
}

func jobIDs(js *Jobs) []int {
	var out []int
	for _, j := range js.List() {
		out = append(out, j.ID)
	}
	return out
}

// notes records every OnJobDone call by command. It is set once in TestMain, before any job starts, because a job's
// end reads the hook from its own goroutine.
var notes struct {
	mu   sync.Mutex
	cmds map[string]int
}

func TestMain(m *testing.M) {
	notes.cmds = map[string]int{}
	OnJobDone = func(id int, cmd, owner string, code int, took float64) {
		notes.mu.Lock()
		notes.cmds[cmd]++
		notes.mu.Unlock()
	}
	os.Exit(m.Run())
}

// uniq makes a command its own for this run (notes is keyed by command, and -count runs a test again).
func uniq(cmd string) string { return cmd + " # " + strconv.FormatInt(time.Now().UnixNano(), 36) }

func noted(cmd string) int { notes.mu.Lock(); defer notes.mu.Unlock(); return notes.cmds[cmd] }

// alive: the process exists and isn't a zombie waiting for a reaper.
func alive(pid int) bool {
	if b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat"); err == nil {
		if i := strings.LastIndexByte(string(b), ')'); i >= 0 && i+2 < len(b) && b[i+2] == 'Z' {
			return false
		}
	}
	return syscall.Kill(pid, 0) == nil
}

func TestDismissFinishedJobRemovesItAndItsOutput(t *testing.T) {
	sh := dismissShell(t)
	js := &Jobs{}
	j, err := js.Start(sh, "echo hello-from-job; exit 3")
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, j)
	stopped, err := js.Dismiss(j.ID, "")
	if err != nil || stopped {
		t.Fatalf("Dismiss = %v, %v; want false, nil", stopped, err)
	}
	if js.Get(j.ID) != nil || len(js.List()) != 0 || len(js.Owned("")) != 0 || len(js.Views("")) != 0 {
		t.Fatalf("job still listed: %v", jobIDs(js))
	}
	if strings.Contains(j.rawText(), "hello-from-job") {
		t.Fatal("a removed job's output is kept")
	}
	// The app's list (job_log with no id) and a poll after it don't bring it back.
	e := &Env{Jobs: js, Shell: sh}
	for i := 0; i < 3; i++ {
		if out := Run(e, "job_log", "{}"); out != "No background jobs." {
			t.Fatalf("poll %d: %q", i, out)
		}
	}
	if out := Run(e, "job_log", `{"id":`+strconv.Itoa(j.ID)+`}`); !strings.HasPrefix(out, "No job") {
		t.Fatalf("job_log of a removed job: %q", out)
	}
	if _, err := js.Dismiss(j.ID, ""); !errors.Is(err, ErrNoJob) {
		t.Fatalf("second Dismiss: %v, want ErrNoJob", err)
	}
}

func TestDismissRunningJobKillsItFirst(t *testing.T) {
	sh := dismissShell(t)
	js := &Jobs{}
	pidFile := sh.Cwd() + "/child.pid"
	// A shell with a grandchild: the whole tree has to end, not only the shell.
	cmd := "sleep 60 & echo $! > " + pidFile + "; wait"
	j, err := js.Start(sh, cmd)
	if err != nil {
		t.Fatal(err)
	}
	var child int
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && child == 0; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		child, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if child == 0 || !alive(child) {
		t.Fatal("the job's child didn't start")
	}
	start := time.Now()
	stopped, err := js.Dismiss(j.ID, "")
	if err != nil || !stopped {
		t.Fatalf("Dismiss = %v, %v; want true, nil", stopped, err)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("Dismiss took %s", d)
	}
	if js.Get(j.ID) != nil {
		t.Fatal("still listed")
	}
	j.mu.Lock()
	done, wasStopped := j.done, j.stopped
	j.mu.Unlock()
	if !done || !wasStopped {
		t.Fatalf("removed before it ended: done=%v stopped=%v", done, wasStopped)
	}
	gone := false
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if !alive(child) {
			gone = true
			break
		}
	}
	if !gone {
		_ = syscall.Kill(child, syscall.SIGKILL)
		t.Fatalf("child %d still running after Dismiss: an orphan", child)
	}
	time.Sleep(200 * time.Millisecond)
	if n := noted(cmd); n != 0 {
		t.Fatalf("a job removed while running posted its end note %d times", n)
	}
}

// A job that won't end in time stays on the list: no process without a row.
func TestDismissRunningJobThatWontStopStaysListed(t *testing.T) {
	sh := dismissShell(t)
	js := &Jobs{}
	cmd := uniq("sleep 61")
	j, err := js.Start(sh, cmd)
	if err != nil {
		t.Fatal(err)
	}
	realCancel := j.proc.Cancel
	j.proc.Cancel = func() error { return nil } // a stop that doesn't take
	old := dismissWait
	dismissWait = 200 * time.Millisecond
	defer func() { dismissWait = old }()
	stopped, err := js.Dismiss(j.ID, "")
	if !errors.Is(err, ErrJobStillRunning) || !stopped {
		t.Fatalf("Dismiss = %v, %v; want true, ErrJobStillRunning", stopped, err)
	}
	if js.Get(j.ID) == nil {
		t.Fatal("a job that is still running left the list")
	}
	if v, _ := js.View(j.ID, ""); !v.Running {
		t.Fatal("want it shown as running")
	}
	_ = realCancel()
	waitJob(t, j)
	// Now it has ended it can go.
	if stopped, err := js.Dismiss(j.ID, ""); err != nil || stopped {
		t.Fatalf("second Dismiss = %v, %v", stopped, err)
	}
	time.Sleep(200 * time.Millisecond)
	if n := noted(cmd); n != 0 {
		t.Fatalf("note posted %d times", n)
	}
}

func TestDismissRespectsOwner(t *testing.T) {
	sh := dismissShell(t)
	js := &Jobs{}
	j, err := js.StartAs(sh, "true", "true", "chat:a")
	if err != nil {
		t.Fatal(err)
	}
	waitJob(t, j)
	if _, err := js.Dismiss(j.ID, "chat:b"); !errors.Is(err, ErrNoJob) {
		t.Fatalf("another chat removed it: %v", err)
	}
	if js.Get(j.ID) == nil {
		t.Fatal("gone after a refused Dismiss")
	}
	if _, err := js.Dismiss(j.ID, "chat:a"); err != nil {
		t.Fatal(err)
	}
	if _, err := js.Dismiss(999, ""); !errors.Is(err, ErrNoJob) {
		t.Fatalf("unknown id: %v", err)
	}
}

func TestClearFinishedKeepsRunningJobs(t *testing.T) {
	sh := dismissShell(t)
	js := &Jobs{}
	ca, cb, cc := uniq("echo clear-a"), uniq("echo clear-b; exit 1"), uniq("echo clear-c")
	a, _ := js.Start(sh, ca)
	b, _ := js.Start(sh, cb)
	run, err := js.Start(sh, "sleep 62")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { run.stop(); run.waitDone(5 * time.Second) }()
	c, _ := js.StartAs(sh, cc, cc, "chat:x")
	waitJob(t, a)
	waitJob(t, b)
	waitJob(t, c)

	// Owner-scoped: only chat:x's finished job goes.
	if n := js.ClearFinished("chat:x"); n != 1 {
		t.Fatalf("ClearFinished(chat:x) = %d, want 1", n)
	}
	if js.Get(c.ID) != nil || js.Get(a.ID) == nil || js.Get(b.ID) == nil {
		t.Fatalf("owner scope wrong: %v", jobIDs(js))
	}
	if n := js.ClearFinished(""); n != 2 {
		t.Fatalf("ClearFinished = %d, want 2", n)
	}
	if ids := jobIDs(js); len(ids) != 1 || ids[0] != run.ID {
		t.Fatalf("left %v, want only the running job %d", ids, run.ID)
	}
	if v, _ := js.View(run.ID, ""); !v.Running {
		t.Fatal("Clear stopped a running job")
	}
	if n := js.ClearFinished(""); n != 0 {
		t.Fatalf("second Clear = %d", n)
	}
	// Finished jobs that ended by themselves still posted their notes (Clear came after).
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if noted(ca)+noted(cb)+noted(cc) == 3 {
			break
		}
	}
	for _, cmd := range []string{ca, cb, cc} {
		if n := noted(cmd); n != 1 {
			t.Fatalf("%q ended by itself and posted its note %d times, want 1", cmd, n)
		}
	}
	// Numbers aren't reused: a stale row's id can't reach a new job.
	d, _ := js.Start(sh, "true")
	if d.ID <= c.ID {
		t.Fatalf("new job got id %d, want > %d", d.ID, c.ID)
	}
	waitJob(t, d)
}

// A job a pure chat kept running (RunOrKeep) can be removed the same way.
func TestDismissRunOrKeepJob(t *testing.T) {
	sh := dismissShell(t)
	js := &Jobs{}
	out, id := js.RunOrKeep(nil, sh, "sleep 60", "chat:p", 300*time.Millisecond, nil)
	if id == 0 {
		t.Fatalf("not kept as a job: %q", out)
	}
	stopped, err := js.Dismiss(id, "")
	if err != nil || !stopped {
		t.Fatalf("Dismiss = %v, %v", stopped, err)
	}
	if _, ok := js.View(id, ""); ok {
		t.Fatal("still listed")
	}
}
