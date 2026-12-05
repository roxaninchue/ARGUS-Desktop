package main

// Startup timing (perf, Dec 2026). Set ARGUS_STARTUP_TRACE to a file path and Argus appends one
// line per startup stage: "<stage> <unix-nanoseconds>". The page reports its own stages through
// StartupMark. Off (and free) when the variable is unset. ci/startup/measure.sh reads the file.

import (
	"fmt"
	"os"
	"sync"
	"time"
)

var (
	traceFile = os.Getenv("ARGUS_STARTUP_TRACE")
	traceMu   sync.Mutex
)

func traceMark(stage string) {
	if traceFile == "" {
		return
	}
	now := time.Now().UnixNano()
	traceMu.Lock()
	defer traceMu.Unlock()
	f, err := os.OpenFile(traceFile, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	fmt.Fprintf(f, "%s %d\n", stage, now)
	f.Close()
}

// StartupMark records a startup stage the page reached (js_start, ui_visible, boot_done).
func (a *App) StartupMark(stage string) {
	if len(stage) > 40 {
		return
	}
	traceMark("page_" + stage)
}
