package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// The snapshot runs in the chat's own shell and folder: it names the repository's branch and its uncommitted files,
// and a second turn in the same folder reuses it rather than running the check again.
func TestEnvSnapshotNamesTheRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	for _, c := range [][]string{{"init", "-q", "-b", "trunk"}, {"-c", "user.name=a", "-c", "user.email=a@b.c", "commit", "-q", "--allow-empty", "-m", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	pureEnvSnaps = map[string]pureEnvSnap{}
	a := &App{}
	s := &session{id: "c1", env: &tools.Env{Shell: tools.NewShell("sh", "/bin/sh", dir)}}

	line := a.pureEnvLine(s, []string{pureShellName})
	if !strings.Contains(line, "git repository on branch trunk") || !strings.Contains(line, "1 file with uncommitted changes") {
		t.Fatalf("line = %q", line)
	}
	if _, err := exec.LookPath("git"); err == nil && !strings.Contains(line, "git ") {
		t.Fatalf("git is installed but not named: %q", line)
	}

	_ = os.WriteFile(filepath.Join(dir, "b.txt"), []byte("y"), 0o644)
	if again := a.pureEnvLine(s, []string{pureShellName}); again != line {
		t.Fatalf("second turn re-ran the check: %q", again)
	}
	if got := a.pureEnvLine(s, []string{pureReadName}); got != "" {
		t.Fatalf("a turn without a shell got %q", got)
	}
}
