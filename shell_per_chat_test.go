package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Two chats running at once each get their own shell: a bare `cd` in one
// moves only that chat, and a turn starting in one doesn't reset the other.
func TestChatsHaveSeparateShells(t *testing.T) {
	a, _, _ := pureFileApp(t, "autopilot")
	_ = os.MkdirAll(filepath.Join(a.prefs.Folder, "calc"), 0o755)

	one, two := &session{}, &session{}
	a.mu.Lock()
	a.startSession(one, func() {})
	a.startSession(two, func() {})
	a.mu.Unlock()
	if one.env == nil || two.env == nil {
		t.Fatal("a started chat has no env of its own")
	}
	if one.env.Shell == two.env.Shell || one.env.Shell == a.env.Shell {
		t.Fatal("chats share one shell")
	}

	a.pureTurnCwd(one)
	a.pureTurnCwd(two)
	if res := a.pureRun(context.Background(), one, shellCall("1", `{"command":"cd calc"}`)); !strings.HasPrefix(res, "exit 0") {
		t.Fatalf("cd: %q", res)
	}
	if got := one.env.Shell.Cwd(); filepath.Base(got) != "calc" {
		t.Fatalf("the chat that ran cd is in %q", got)
	}
	if got := two.env.Shell.Cwd(); filepath.Clean(got) != filepath.Clean(a.prefs.Folder) {
		t.Fatalf("the other chat moved to %q", got)
	}
	if res := a.pureRun(context.Background(), two, shellCall("2", `{"command":"pwd"}`)); strings.Contains(res, "/calc") {
		t.Fatalf("the other chat's command ran in calc: %q", res)
	}

	// A new turn in chat two resets only chat two.
	a.pureTurnCwd(two)
	if got := one.env.Shell.Cwd(); filepath.Base(got) != "calc" {
		t.Fatalf("a turn in another chat reset this one to %q", got)
	}
}
