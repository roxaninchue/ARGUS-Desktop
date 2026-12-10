package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A cd in one turn's command doesn't move the next turn: file tools and commands start in the working folder again.
func TestPureTurnStartsInWorkingFolder(t *testing.T) {
	a, s, _ := pureFileApp(t, "autopilot")
	sub := filepath.Join(a.prefs.Folder, "calc")
	_ = os.MkdirAll(sub, 0o755)
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "essay.md"), []byte("one two three\n"), 0o644)
	if res := a.pureRun(context.Background(), s, shellCall("1", `{"command":"cd calc && pwd"}`)); !strings.Contains(res, "calc") {
		t.Fatalf("cd: %q", res)
	}
	if got := a.env.Shell.Cwd(); filepath.Base(got) != "calc" {
		t.Fatalf("within the turn the cd holds: %q", got)
	}
	a.pureTurnCwd(nil) // the next turn
	if got := a.env.Shell.Cwd(); filepath.Clean(got) != filepath.Clean(a.prefs.Folder) {
		t.Fatalf("next turn starts in %q, want %q", got, a.prefs.Folder)
	}
	if res := a.pureRun(context.Background(), s, fileCall("2", "file_read", `{"path":"essay.md"}`)); !strings.Contains(res, "one two three") {
		t.Fatalf("relative read after the reset: %q", res)
	}
}

// A read that shows the whole file ends with its lines, words and bytes (as wc counts them); a partial read doesn't.
func TestPureReadWholeFileCounts(t *testing.T) {
	a, s, _ := pureFileApp(t, "auto")
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "e.md"), []byte("# Title\n\nSmall tools win.\nKeep it small.\n"), 0o644)
	res := a.pureRun(context.Background(), s, fileCall("1", "file_read", `{"path":"e.md"}`))
	if !strings.HasSuffix(res, "[whole file: 4 lines, 8 words, 41 bytes]") {
		t.Fatalf("whole read: %q", res)
	}
	if res := a.pureRun(context.Background(), s, fileCall("2", "file_read", `{"path":"e.md","offset":2}`)); strings.Contains(res, "whole file") {
		t.Fatalf("partial read counted: %q", res)
	}
	if res := a.pureRun(context.Background(), s, fileCall("3", "file_read", `{"path":"e.md","limit":2}`)); strings.Contains(res, "whole file") {
		t.Fatalf("limited read counted: %q", res)
	}
}

// A command that prints nothing says so, for git too (an empty `git show -- f` read as a failed call).
func TestPureEmptyOutputSaysSo(t *testing.T) {
	a, s, _ := pureFileApp(t, "autopilot")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	if res := a.pureRun(context.Background(), s, shellCall("1", `{"command":"true"}`)); !strings.HasSuffix(res, "\n(no output)") {
		t.Fatalf("shell: %q", res)
	}
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "f.txt"), []byte("x\n"), 0o644)
	a.pureRun(context.Background(), s, shellCall("2", `{"command":"git init -q && git -c user.email=e@x -c user.name=e add -A && git -c user.email=e@x -c user.name=e commit -qm one"}`))
	if res := a.pureRun(context.Background(), s, gitCall("3", gitArgs("diff HEAD -- f.txt"))); !strings.HasSuffix(res, "(no output)") {
		t.Fatalf("git: %q", res)
	}
}

// In a chat turn only a bare `cd DIR` moves the shell: "cd calc && …" runs in calc and leaves the shell where it was,
// so the next "cd calc && …" still works.
func TestPureOnlyBareCdMoves(t *testing.T) {
	a, s, _ := pureFileApp(t, "autopilot")
	_ = os.MkdirAll(filepath.Join(a.prefs.Folder, "calc"), 0o755)
	a.pureTurnCwd(nil)
	for i := 0; i < 2; i++ {
		if res := a.pureRun(context.Background(), s, shellCall("1", `{"command":"cd calc && pwd"}`)); !strings.HasPrefix(res, "exit 0") || !strings.Contains(res, "/calc") {
			t.Fatalf("run %d: %q", i, res)
		}
	}
	if got := a.env.Shell.Cwd(); filepath.Clean(got) != filepath.Clean(a.prefs.Folder) {
		t.Fatalf("cd && moved the shell: %q", got)
	}
	a.pureRun(context.Background(), s, shellCall("2", `{"command":"cd calc"}`))
	if got := a.env.Shell.Cwd(); filepath.Base(got) != "calc" {
		t.Fatalf("bare cd didn't move the shell: %q", got)
	}
}
