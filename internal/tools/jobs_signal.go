package tools

// Jobs that wake their waiters (Finn, 2026-12-14: "run_shell and run_code should return immediately when a job
// exits, not when a timeout hits"). A wait on a job used to look at it on a ticker (every 200-250 ms), so an exit or
// the text it waited for was seen up to a tick late, and a wait with nothing to tick on ran its whole timer. Now every
// job's new output and its end close JobsChanged's channel, and a waiter selects on it: it wakes the moment something
// happens and looks again. A waiter still keeps a slow ticker as a safety net.

import "sync"

var jobSig struct {
	mu sync.Mutex
	ch chan struct{}
}

// JobsChanged is closed the next time any job prints or ends. Take a fresh one after each wake.
func JobsChanged() <-chan struct{} {
	jobSig.mu.Lock()
	defer jobSig.mu.Unlock()
	if jobSig.ch == nil {
		jobSig.ch = make(chan struct{})
	}
	return jobSig.ch
}

// jobsKick wakes everyone waiting on JobsChanged.
func jobsKick() {
	jobSig.mu.Lock()
	if jobSig.ch != nil {
		close(jobSig.ch)
		jobSig.ch = nil
	}
	jobSig.mu.Unlock()
}
