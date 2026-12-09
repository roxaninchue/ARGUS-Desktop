package main

import (
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
)

// In Desktop mode with the shell on screen, a notification is shown by the shell (osnotify.js) only, never by the
// system as well; hidden, outside Desktop mode, or a Settings test, it goes to the system as before.
func TestNotifyInShell(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	was := launchDesktop
	t.Cleanup(func() { launchDesktop = was })

	a := &App{}
	launchDesktop = true
	a.sh.visible = true
	e, err := a.send(notify.Note{Title: "Argus finished", Body: "All tests pass.", Kind: "task", Chat: "c1"})
	if err != nil || e.Method != "shell" || e.ID == "" {
		t.Fatalf("desktop mode, on screen: want the shell to show it, got method %q err %v", e.Method, err)
	}
	if h := notify.History(); len(h) == 0 || h[0].ID != e.ID || h[0].Method != "shell" {
		t.Fatalf("it should still be in the history: %+v", h)
	}
	if !a.inShellNotify(notify.Note{Kind: "job"}) {
		t.Fatal("jobs too")
	}
	if a.inShellNotify(notify.Note{Kind: "test"}) {
		t.Fatal(`"Send a test" must reach the system`)
	}
	a.sh.visible = false
	if a.inShellNotify(notify.Note{Kind: "task"}) {
		t.Fatal("window hidden: the system shows it")
	}
	a.sh.visible = true
	launchDesktop = false
	if a.inShellNotify(notify.Note{Kind: "task"}) {
		t.Fatal("not the desktop shell: the system shows it")
	}
}
