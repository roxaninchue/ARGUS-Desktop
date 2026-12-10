//go:build !windows

package main

import (
	"os/exec"
	"syscall"
	"time"
)

// termKillTree (0.25.2): a cancelled or timed-out command in an instance takes everything it started
// with it. bwrap forks the shell, and the shell forks the server, so killing bwrap alone left "go run ."
// running and holding the output pipe: Run never returned, the bot sat on "Start server", and Stop
// couldn't end the run.
func termKillTree(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if c.Process == nil {
			return nil
		}
		_ = syscall.Kill(-c.Process.Pid, syscall.SIGKILL)
		termBoxReap(c) // macOS: the command's processes run in the Linux box
		return c.Process.Kill()
	}
	c.WaitDelay = 2 * time.Second
}
