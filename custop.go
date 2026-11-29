package main

import (
	"sync"
	"time"
)

// 0.24.3: Stop on the desktop card stops computer use, whoever is driving it. Live 29 Nov 2026:
// Stop only cancelled the chat turn on screen, so a Cloud run moved to the background (a new
// message detaches it), or picked up again by a resume, kept clicking and typing on the desktop.
// Now Stop halts every desktop and Linux-instance action until the user sends a new message:
// whatever run asks next gets cuHaltedMsg back and ends.

var cuHalt struct {
	sync.Mutex
	on bool
}

// cuHaltedMsg is the tool result every halted desktop / instance action returns.
const cuHaltedMsg = "Stopped: the user pressed Stop on the desktop. Don't use the desktop or the Linux instance again in this task. End now with one short line saying you stopped."

func cuHaltSet() {
	cuHalt.Lock()
	cuHalt.on = true
	cuHalt.Unlock()
}

// cuHaltClear runs on every new user message: asking again is permission again.
func cuHaltClear() {
	cuHalt.Lock()
	cuHalt.on = false
	cuHalt.Unlock()
}

func cuHalted() bool {
	cuHalt.Lock()
	defer cuHalt.Unlock()
	return cuHalt.on
}

// cuHaltBlocks says whether a terminal_env action is refused while halted: everything that acts,
// not "list".
func cuHaltBlocks(act string) bool {
	return cuHalted() && act != "" && act != "list"
}

// cuInUse: Argus is driving a desktop right now (a computer-use step in the last two minutes).
func cuInUse() bool {
	cuStateMu.Lock()
	defer cuStateMu.Unlock()
	cutoff := time.Now().Add(-2 * time.Minute).UnixMilli()
	for _, ts := range cuActive {
		if ts > cutoff {
			return true
		}
	}
	return false
}
