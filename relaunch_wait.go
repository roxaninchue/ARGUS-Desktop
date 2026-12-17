package main

import "time"

// pidAlive says whether process pid is still running (relaunch_wait_unix.go, relaunch_wait_windows.go; swappable in tests).
var pidAlive = processAlive

// waitForExit blocks until process pid has exited, checking every 100 ms, for at most limit. With no pid it waits
// fallback, the fixed pause a relaunch used before it knew which process it replaced.
func waitForExit(pid int, fallback, limit time.Duration) {
	if pid <= 0 {
		time.Sleep(fallback)
		return
	}
	deadline := time.Now().Add(limit)
	for pidAlive(pid) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
}
