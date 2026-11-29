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
	on    bool
	insts map[string]bool // 0.25.1: bots' computers stopped one by one (Stop on that bot's desktop)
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

// 0.25.1: a bot's own computer has its own Stop. Stop on Vega's desktop stops Vega there and nothing
// else; the main chat's Stop doesn't reach a bot working on its own computer, and a message to a bot
// clears only that bot's halt (before, sending a bot anything un-stopped Argus's own desktop too).
var cuBotOwned = func(instID string) bool {
	if instID == "" || theApp == nil {
		return false
	}
	inst, ok := theApp.termReadInstanceMeta(instID)
	return ok && inst.Owner != ""
}

func cuHaltInstance(instID string) {
	cuHalt.Lock()
	if cuHalt.insts == nil {
		cuHalt.insts = map[string]bool{}
	}
	cuHalt.insts[instID] = true
	cuHalt.Unlock()
}

func cuHaltClearInstance(instID string) {
	cuHalt.Lock()
	delete(cuHalt.insts, instID)
	cuHalt.Unlock()
}

// cuHaltedFor: is an action on this computer refused? A bot's computer answers to its own Stop;
// every other target (This Computer, the user's instances, "" for the current target) to the main one.
func cuHaltedFor(instID string) bool {
	if cuBotOwned(instID) {
		cuHalt.Lock()
		defer cuHalt.Unlock()
		return cuHalt.insts[instID]
	}
	return cuHalted()
}

// cuHaltBlocks says whether a terminal_env action is refused while halted: everything that acts,
// not "list".
func cuHaltBlocks(act string) bool {
	return cuHalted() && act != "" && act != "list"
}

func cuHaltBlocksFor(act, instID string) bool {
	return cuHaltedFor(instID) && act != "" && act != "list"
}

// cuInUse: Argus is driving a desktop right now (a computer-use step in the last two minutes).
// A bot driving its own computer doesn't count (0.25.1): that has its own Stop.
func cuInUse() bool {
	cuStateMu.Lock()
	cutoff := time.Now().Add(-2 * time.Minute).UnixMilli()
	var ids []string
	for id, ts := range cuActive {
		if ts > cutoff {
			ids = append(ids, id)
		}
	}
	cuStateMu.Unlock()
	for _, id := range ids {
		if !cuBotOwned(id) {
			return true
		}
	}
	return false
}
