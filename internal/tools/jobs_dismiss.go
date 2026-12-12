package tools

// Unreleased (Finn, 12 Dec 2026: "let me remove jobs from Background Tasks"): a job can be taken off the list.
//
// Dismiss takes one job off the list. A job that is still running is stopped first (its whole process group, as
// job_stop does) and leaves the list only once it has ended, so removing a row never leaves a process running that
// no list shows. ClearFinished takes every job that has ended off the list and leaves running ones alone.
//
// Jobs live in memory only (the list, and each job's output buffer). Taking a job off the list drops its output too,
// so nothing of it is kept; there are no log files on disk to clean up. The list doesn't outlive the app (StopAll on
// quit), so a removed job can't come back after a restart, and no refresh or poll brings it back: they all read the
// same list. Job numbers are never reused, so a removed job's number stays unknown to job_log / job_stop.
//
// A job removed while it ran doesn't post the "Background job failed" note when it ends: ending it was the point.

import (
	"bytes"
	"errors"
	"time"
)

// ErrJobStillRunning is Dismiss's answer when a running job was told to stop but hadn't ended within the wait. It
// stays on the list (shown as running) so its process isn't left without a row.
var ErrJobStillRunning = errors.New("job is still running")

// dismissWait is how long Dismiss waits for a stopped job to end (killTree's WaitDelay is 2 s).
var dismissWait = 4 * time.Second

// Dismiss takes job id off the list when owner may (owner "" may take any). A running job is stopped first and
// removed once it has ended. stopped reports whether it was running.
func (js *Jobs) Dismiss(id int, owner string) (stopped bool, err error) {
	j := js.Get(id)
	if j == nil || (owner != "" && j.Owner != owner) {
		return false, ErrNoJob
	}
	j.mu.Lock()
	running := !j.done
	if running {
		j.dismissed = true // set before the stop, so the job's end posts no note
	}
	j.mu.Unlock()
	if running {
		if j.proc == nil || j.proc.Process == nil {
			// Not started by this package's starts (can't happen today): no way to end it, so it stays listed.
			j.mu.Lock()
			j.dismissed = false
			j.mu.Unlock()
			return false, ErrJobStillRunning
		}
		j.stop()
		if !j.waitDone(dismissWait) {
			return true, ErrJobStillRunning
		}
	}
	js.drop(j)
	return running, nil
}

// ClearFinished takes every ended job of owner ("" = every owner) off the list and returns how many. Running jobs
// stay.
func (js *Jobs) ClearFinished(owner string) int {
	js.mu.Lock()
	keep := js.all[:0]
	var gone []*job
	for _, j := range js.all {
		j.mu.Lock()
		done := j.done
		j.mu.Unlock()
		if done && (owner == "" || j.Owner == owner) {
			gone = append(gone, j)
			continue
		}
		keep = append(keep, j)
	}
	for i := len(keep); i < len(js.all); i++ {
		js.all[i] = nil // let the dropped jobs' buffers go
	}
	js.all = keep
	js.mu.Unlock()
	for _, j := range gone {
		j.release()
	}
	return len(gone)
}

// drop takes j off the list and lets its output go.
func (js *Jobs) drop(j *job) {
	js.mu.Lock()
	for i, x := range js.all {
		if x == j {
			copy(js.all[i:], js.all[i+1:])
			js.all[len(js.all)-1] = nil
			js.all = js.all[:len(js.all)-1]
			break
		}
	}
	js.mu.Unlock()
	j.release()
}

// release drops what a removed job kept: its output and its stdin.
func (j *job) release() {
	j.mu.Lock()
	j.dismissed = true
	j.log = bytes.Buffer{}
	in := j.stdin
	j.stdin = nil
	j.mu.Unlock()
	if in != nil {
		_ = in.Close()
	}
}

func (j *job) waitDone(d time.Duration) bool {
	for end := time.Now().Add(d); ; time.Sleep(25 * time.Millisecond) {
		j.mu.Lock()
		done := j.done
		j.mu.Unlock()
		if done {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

// noteDone is whether a job's end should post its note (OnJobDone): not when it was removed from the list.
func (j *job) noteDone() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return !j.dismissed
}
