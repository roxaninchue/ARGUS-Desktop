//go:build windows

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTermWindowsConPTY: This Computer's terminal on Windows is a live ConPTY shell. It runs a command
// in the tab's folder, takes a resize, and reports the exit when the shell ends.
func TestTermWindowsConPTY(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "marker.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := &App{}
	tab := a.TermOpen("host", work, 100, 24)
	defer a.TermClose(tab.ID)
	if !tab.Alive {
		snap := a.TermSnapshot(tab.ID)
		t.Fatalf("expected a live ConPTY tab, got %+v (%s)", tab, snap.DataB64)
	}
	time.Sleep(800 * time.Millisecond) // PowerShell's first prompt
	// Works in pwsh, powershell and cmd alike.
	if !a.TermInput(tab.ID, "echo ARGUS_WIN_OK\r", false) {
		t.Fatal("TermInput failed")
	}
	waitForPTYContains(t, a, tab.ID, "ARGUS_WIN_OK", 15*time.Second)
	a.TermInput(tab.ID, "dir\r", false)
	waitForPTYContains(t, a, tab.ID, "marker.txt", 15*time.Second)
	if !a.TermResize(tab.ID, 132, 40) {
		t.Fatal("TermResize failed")
	}
	a.TermInput(tab.ID, "exit\r", false)
	out := waitForPTYContains(t, a, tab.ID, "[Process exited with code", 15*time.Second)
	if !strings.Contains(out, "ARGUS_WIN_OK") {
		t.Fatalf("lost earlier output: %s", out)
	}
}
