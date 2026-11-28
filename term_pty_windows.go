//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

func termStartPTY(cmd *exec.Cmd, cols, rows int) (*os.File, error) {
	return nil, fmt.Errorf("interactive PTY requires unix; use host shell")
}

func termResizePTY(ptmx *os.File, cols, rows int) error { return nil }

func termLiveHostCwd(pid int, fallback string) string { return fallback }

func termForegroundBusy(ptmx *os.File, shellPID int) bool { return false }

func termKillPTYProcess(cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func termKillProcessTreeHard(cmd *exec.Cmd) {
	termKillPTYProcess(cmd)
}

func termProcessTreeRSSKB(rootPID int) int64 { return 0 }

func termSignalProcessTree(rootPID int, sig syscall.Signal) {}

// v0.23.1: idle (pause) / resume of instance processes is Linux-only; no-ops here keep the Windows build green.
func termPauseTree(rootPID int)  {}
func termResumeTree(rootPID int) {}
