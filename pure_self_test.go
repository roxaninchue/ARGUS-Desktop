package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPureSelfKill(t *testing.T) {
	names := []string{"argus", "argus-desktop"}
	stop := []string{
		"kill 4242", "kill -9 4242", "taskkill /F /PID 4242", "Stop-Process -Id 4242 -Force",
		"pkill -f argus", "killall ARGUS-Desktop", "taskkill /IM argus-desktop.exe /F", "Stop-Process -Name argus",
		"pgrep -f argus | xargs kill -9", "kill $(pgrep argus)", "pkill -f 'wails dev'", "Get-Process argus* | Stop-Process",
		"cd ~/Projects/ARGUS-Desktop && pkill -f argus-desktop",
	}
	for _, c := range stop {
		if pureSelfKill(c, 4242, names) == "" {
			t.Errorf("%q stops the app but was let through", c)
		}
	}
	keep := []string{
		"kill 4243", "kill 42420", "cd ~/Projects/ARGUS-Desktop && kill 999", "pkill -f cargo", "ls argus",
		"go build ./... && echo kill", "grep -rn kill argus.go", "taskkill /IM node.exe /F", "ps aux | grep argus",
	}
	for _, c := range keep {
		if why := pureSelfKill(c, 4242, names); why != "" {
			t.Errorf("%q doesn't stop the app but was held: %s", c, why)
		}
	}
	why := pureSelfKill("pkill argus", 4242, names)
	for _, w := range []string{"should", "try", "must"} {
		if strings.Contains(strings.ToLower(why), w) {
			t.Errorf("the result tells the model what to do (%q): %s", w, why)
		}
	}
}

func TestUserAsksSelfStop(t *testing.T) {
	names := []string{"argus"}
	for _, m := range []string{"restart argus please", "kill Argus and rebuild", "quit the app"} {
		if !userAsksSelfStop(m, names) {
			t.Errorf("%q asks for Argus to stop", m)
		}
	}
	for _, m := range []string{"build completed?", "kill the cargo build", "where is forgejo running?", "argus desktop git pull"} {
		if userAsksSelfStop(m, names) {
			t.Errorf("%q doesn't ask for Argus to stop", m)
		}
	}
}

func TestPureSelfLine(t *testing.T) {
	if pureSelfLine("", false) != "" {
		t.Fatal("no shell, no line")
	}
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "go.mod"), []byte("module "+selfModule+"\n\ngo 1.22\n"), 0o600)
	sub := filepath.Join(src, "frontend")
	os.MkdirAll(sub, 0o755)
	l := pureSelfLine(sub, true)
	if !strings.Contains(l, "pid") || !strings.Contains(l, "own source code") {
		t.Fatalf("line: %s", l)
	}
	if strings.Contains(pureSelfLine(t.TempDir(), true), "own source code") {
		t.Fatal("another folder is not the app's source")
	}
	for _, w := range []string{"should", " try", "must", "never", "don't"} {
		if strings.Contains(strings.ToLower(l), w) {
			t.Errorf("the line says %q: %s", w, l)
		}
	}
}
