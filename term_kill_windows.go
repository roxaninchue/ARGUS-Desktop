package main

import (
	"os/exec"
	"time"
)

// termKillTree: instances don't run on Windows; the wait limit still applies.
func termKillTree(c *exec.Cmd) { c.WaitDelay = 2 * time.Second }
