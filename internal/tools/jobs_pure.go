package tools

// 0.35.0 candidate, Stage 4 (docs/PURE-MODELS.md): the pure chat's long jobs. The pure chat (package main) reads and
// steers the same background jobs the old loop's run_shell / job_log / job_input / job_stop use (shell.go): one list
// (Env.Jobs), the same start, stop and stdin. What is new here is a way to read a job as data instead of as the old
// handlers' text, and RunOrKeep: a command that runs in the foreground and, when it is still running after a wait,
// keeps running as a job instead of being killed (the old loop's server-to-job move, made general).

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
)

// JobView is one job as a caller outside this package reads it.
type JobView struct {
	ID      int
	Cmd     string
	Owner   string
	Running bool
	Stopped bool // ended by a stop, not by itself
	Code    int
	Started time.Time
	Ended   time.Time
	Output  string // everything kept of its output, the cwd marker of a RunOrKeep job taken off
}

// URL is the local address the job's output says it serves on ("" if none).
func (v JobView) URL() string { return ServerURL(v.Output) }

func (j *job) view() JobView {
	t := j.text()
	j.mu.Lock()
	defer j.mu.Unlock()
	return JobView{ID: j.ID, Cmd: j.Cmd, Owner: j.Owner, Running: !j.done, Stopped: j.stopped, Code: j.code,
		Started: j.Started, Ended: j.ended, Output: t}
}

// View returns job id when owner may see it (owner "" sees every job).
func (js *Jobs) View(id int, owner string) (JobView, bool) {
	j := js.Get(id)
	if j == nil || (owner != "" && j.Owner != owner) {
		return JobView{}, false
	}
	return j.view(), true
}

// Views lists owner's jobs, oldest first (owner "" = every job).
func (js *Jobs) Views(owner string) []JobView {
	var out []JobView
	for _, j := range js.List() {
		if owner == "" || j.Owner == owner {
			out = append(out, j.view())
		}
	}
	return out
}

var (
	ErrNoJob   = errors.New("no such job")
	ErrJobDone = errors.New("job has ended")
)

// Input writes text and a newline to job id's stdin, as job_input does.
func (js *Jobs) Input(id int, owner, text string) error {
	j := js.Get(id)
	if j == nil || (owner != "" && j.Owner != owner) {
		return ErrNoJob
	}
	j.mu.Lock()
	done, in := j.done, j.stdin
	j.mu.Unlock()
	if done || in == nil {
		return ErrJobDone
	}
	_, err := io.WriteString(in, strings.TrimSuffix(text, "\n")+"\n")
	return err
}

// StopWait stops job id (as job_stop does) and waits up to d for it to end. ok is false for a job owner can't see;
// stopped is false when it had already ended.
func (js *Jobs) StopWait(id int, owner string, d time.Duration) (stopped, ok bool) {
	j := js.Get(id)
	if j == nil || (owner != "" && j.Owner != owner) {
		return false, false
	}
	if !j.stop() {
		return false, true
	}
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		j.mu.Lock()
		done := j.done
		j.mu.Unlock()
		if done {
			break
		}
	}
	return true, true
}

// RunOrKeep runs cmd in sh like Shell.RunCtx (cd sticks, the same "exit N · cwd X" result), with two differences:
// its stdin stays open, and when it is still running after wait it isn't killed but becomes job id in js, tagged
// owner, and RunOrKeep returns ("", id). until, when set, ends the wait early once it is true for the output so far
// (a server that printed its address). ctx is the turn: Stop during the wait kills the command, as RunCtx does.
func (js *Jobs) RunOrKeep(ctx context.Context, sh *Shell, cmd, owner string, wait time.Duration, until func(out string) bool) (string, int) {
	if ctx == nil {
		ctx = context.Background()
	}
	j := &job{Cmd: cmd, Owner: owner, Started: time.Now()}
	c := sh.command(context.Background(), cmd, true)
	c.Env = append(append(os.Environ(), brand.UPPER+"=1", "GIT_TERMINAL_PROMPT=0", "PAGER=cat", "GIT_PAGER=cat", "DEBIAN_FRONTEND=noninteractive", "PYTHONUNBUFFERED=1"), EnvFrom(ctx)...)
	c.Stdout = j
	c.Stderr = j
	in, _ := c.StdinPipe()
	j.stdin = in
	j.proc = c
	if err := c.Start(); err != nil {
		return "Error: couldn't start the shell: " + err.Error(), 0
	}
	ended := make(chan struct{})
	go func() {
		_ = c.Wait()
		j.mu.Lock()
		j.done = true
		j.ended = time.Now()
		if c.ProcessState != nil {
			j.code = c.ProcessState.ExitCode()
		}
		j.mu.Unlock()
		close(ended)
		jobsKick()
	}()
	finished := func() string {
		j.mu.Lock()
		code := j.code
		j.mu.Unlock()
		return sh.finish(j.rawText(), code, cmd)
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	tick := time.NewTicker(time.Second) // a safety net: new output wakes the wait at once (JobsChanged)
	defer tick.Stop()
	nudge := Nudged(ctx) // Unreleased (nudge.go): a new message keeps the command running, as a job
	for {
		var printed <-chan struct{}
		if until != nil {
			printed = JobsChanged() // taken before the look, so output printed after it still wakes the wait
			if until(j.text()) {
				break
			}
		}
		select {
		case <-printed:
			continue
		case <-ended:
			return finished(), 0
		case <-nudge:
			// A command about to finish gets NudgeGrace to do so; one that runs on after it becomes a job.
			nudge = nil
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			timer.Reset(NudgeGrace)
			continue
		case <-ctx.Done():
			j.stop()
			select {
			case <-ended:
			case <-time.After(3 * time.Second):
			}
			return "exit 130 · stopped by the user\n" + tail(j.text(), 2000), 0
		case <-tick.C:
			continue // the look at the top of the loop
		case <-timer.C:
		}
		break
	}
	// One last look: it may have ended in the same moment.
	select {
	case <-ended:
		return finished(), 0
	default:
	}
	js.mu.Lock()
	js.next++
	j.mu.Lock()
	j.ID = js.next
	j.mu.Unlock()
	js.all = append(js.all, j)
	js.mu.Unlock()
	go func() {
		<-ended
		if OnJobDone != nil && j.noteDone() {
			j.mu.Lock()
			code := j.code
			j.mu.Unlock()
			OnJobDone(j.ID, j.Cmd, j.Owner, code, time.Since(j.Started).Seconds())
		}
	}()
	return "", j.ID
}
