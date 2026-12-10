package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// Two chats in one folder each get a shell of their own: one chat's `cd sub` and the other's turn-start reset
// don't move each other's commands.
func TestChatsInOneFolderHaveTheirOwnShell(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	a := NewApp()
	a.prefs.Folder = dir
	a.env = &tools.Env{Root: dir, Shell: tools.NewShell("", "", dir), Jobs: &tools.Jobs{}}

	one, two := &session{id: "one"}, &session{id: "two"}
	a.mu.Lock()
	a.startSession(one, func() {})
	a.startSession(two, func() {})
	e1, e2 := a.tenv(one), a.tenv(two)
	a.mu.Unlock()
	if e1.Shell == e2.Shell || e1.Shell == a.env.Shell {
		t.Fatal("chats share one shell")
	}
	a.pureTurnCwd(one)
	e1.Shell.SetCwd(sub) // chat one's `cd sub`
	a.pureTurnCwd(two)   // chat two starts a turn
	if got := e1.Shell.Cwd(); got != sub {
		t.Fatalf("chat two's turn start moved chat one's shell to %q", got)
	}
	if got := e2.Shell.Cwd(); got != dir {
		t.Fatalf("chat one's cd moved chat two's shell to %q", got)
	}
}
