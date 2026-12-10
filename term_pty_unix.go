//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

func termStartPTY(cmd *exec.Cmd, cols, rows int) (termPTY, error) {
	if cols < 20 {
		cols = 80
	}
	if rows < 5 {
		rows = 24
	}
	f, err := pty.StartWithSize(cmd, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
	if err != nil {
		return nil, err // a nil interface, not a typed nil *os.File
	}
	return f, nil
}

func termResizePTY(p termPTY, cols, rows int) error {
	ptmx, ok := p.(*os.File)
	if !ok || ptmx == nil {
		return nil
	}
	if cols < 20 {
		cols = 80
	}
	if rows < 5 {
		rows = 24
	}
	return pty.Setsize(ptmx, &pty.Winsize{
		Rows: uint16(rows),
		Cols: uint16(cols),
	})
}

// termLiveHostCwd reads the real current working directory of a running shell process on Linux.
func termLiveHostCwd(pid int, fallback string) string {
	if pid <= 0 || runtime.GOOS != "linux" {
		return fallback
	}
	if target, err := os.Readlink(fmt.Sprintf("/proc/%d/cwd", pid)); err == nil && target != "" {
		if st, err := os.Stat(target); err == nil && st.IsDir() {
			return target
		}
	}
	return fallback
}

// termForegroundBusy reports whether a child process (like vim, nano, htop, python)
// currently owns the PTY foreground process group rather than the shell itself.
func termForegroundBusy(p termPTY, shellPID int) bool {
	ptmx, ok := p.(*os.File)
	if !ok || ptmx == nil || shellPID <= 0 {
		return false
	}
	fg, err := unix.IoctlGetInt(int(ptmx.Fd()), unix.TIOCGPGRP)
	if err != nil || fg <= 0 {
		return false
	}
	if fg == shellPID {
		return false
	}
	if runtime.GOOS == "linux" {
		childrenPath := fmt.Sprintf("/proc/%d/task/%d/children", shellPID, shellPID)
		if b, err := os.ReadFile(childrenPath); err == nil {
			fields := strings.Fields(string(b))
			if len(fields) == 1 {
				if childPID, err := strconv.Atoi(fields[0]); err == nil && fg == childPID {
					return false
				}
			}
		}
	}
	return true
}

func termKillPTYProcess(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	pids := termTreePIDs(pid)
	for i := len(pids) - 1; i >= 0; i-- {
		_ = syscall.Kill(pids[i], syscall.SIGCONT)
	}
	if pgid, err := syscall.Getpgid(pid); err == nil && pgid == pid {
		_ = syscall.Kill(-pid, syscall.SIGHUP)
		_ = syscall.Kill(-pid, syscall.SIGTERM)
	}
	for i := len(pids) - 1; i >= 0; i-- {
		_ = syscall.Kill(pids[i], syscall.SIGTERM)
	}
	for i := len(pids) - 1; i >= 0; i-- {
		_ = syscall.Kill(pids[i], syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
	termBoxReap(cmd) // macOS: the command's processes run in the Linux box
}

// termKillProcessTreeHard immediately terminates cmd and all its descendants with SIGKILL.
// Used for stateless sandbox daemons (like fluxbox) whose SIGTERM handlers are not
// async-signal-safe and crash with SIGSEGV/SIGABRT when Xvfb shuts down concurrently.
func termKillProcessTreeHard(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := cmd.Process.Pid
	pids := termTreePIDs(pid)
	for i := len(pids) - 1; i >= 0; i-- {
		_ = syscall.Kill(pids[i], syscall.SIGCONT)
		_ = syscall.Kill(pids[i], syscall.SIGKILL)
	}
	_ = cmd.Process.Kill()
	termBoxReap(cmd) // macOS: the command's processes run in the Linux box
}

// termTreePIDs returns rootPID plus all descendant PIDs on Linux by walking /proc/<pid>/task/*/children.
func termTreePIDs(rootPID int) []int {
	if rootPID <= 0 {
		return nil
	}
	if runtime.GOOS != "linux" {
		return []int{rootPID}
	}
	seen := map[int]bool{rootPID: true}
	queue := []int{rootPID}
	out := []int{rootPID}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		tasksDir := fmt.Sprintf("/proc/%d/task", cur)
		tents, err := os.ReadDir(tasksDir)
		if err != nil {
			continue
		}
		for _, te := range tents {
			b, err := os.ReadFile(fmt.Sprintf("%s/%s/children", tasksDir, te.Name()))
			if err != nil {
				continue
			}
			for _, f := range strings.Fields(string(b)) {
				cpid, err := strconv.Atoi(f)
				if err == nil && cpid > 0 && !seen[cpid] {
					seen[cpid] = true
					queue = append(queue, cpid)
					out = append(out, cpid)
				}
			}
		}
	}
	return out
}

// termProcessTreeRSSKB sums VmRSS (kB) across a process tree on Linux.
func termProcessTreeRSSKB(rootPID int) int64 {
	if rootPID <= 0 || runtime.GOOS != "linux" {
		return 0
	}
	var total int64
	for _, pid := range termTreePIDs(rootPID) {
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			continue
		}
		for _, ln := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(ln, "VmRSS:") {
				fields := strings.Fields(strings.TrimPrefix(ln, "VmRSS:"))
				if len(fields) >= 1 {
					if v, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
						total += v
					}
				}
				break
			}
		}
	}
	return total
}

// termSignalProcessTree sends a POSIX signal to rootPID and all its descendants (reverse order on STOP/TERM).
func termSignalProcessTree(rootPID int, sig syscall.Signal) {
	pids := termTreePIDs(rootPID)
	for i := len(pids) - 1; i >= 0; i-- {
		_ = syscall.Kill(pids[i], sig)
	}
}

// v0.23.1: termPauseTree / termResumeTree keep SIGSTOP/SIGCONT out of the shared files so the Windows build
// (which has neither) compiles; an idle instance is a Linux-only state anyway.
func termPauseTree(rootPID int)  { termSignalProcessTree(rootPID, syscall.SIGSTOP) }
func termResumeTree(rootPID int) { termSignalProcessTree(rootPID, syscall.SIGCONT) }
