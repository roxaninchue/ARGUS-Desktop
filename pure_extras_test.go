package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtrasCheckpointTakeAndRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		c := exec.Command("git", append([]string{"-C", dir}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run("init", "-q")
	f := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(f, []byte("one\n"), 0o644)
	run("add", ".")
	run("commit", "-qm", "one")
	_ = os.WriteFile(f, []byte("two\n"), 0o644) // uncommitted work the checkpoint must keep

	id := checkpointTake(dir, "rm -rf stuff")
	if id == "" {
		t.Fatal("no checkpoint in a repo")
	}
	if b, _ := os.ReadFile(f); string(b) != "two\n" {
		t.Fatalf("taking a checkpoint changed the work tree: %q", b)
	}
	if out, _ := gitIn(dir, "stash", "list"); out != "" {
		t.Fatalf("a checkpoint must not touch the stash list: %q", out)
	}
	if l := checkpointList(dir); !strings.Contains(l, id) || !strings.Contains(l, "rm -rf stuff") {
		t.Fatalf("list: %s", l)
	}
	_ = os.WriteFile(f, []byte("broken\n"), 0o644)
	sha, _ := checkpointFind(dir, id)
	if sha == "" {
		t.Fatal("checkpoint not found")
	}
	if out, err := gitIn(dir, "checkout", sha, "--", "."); err != nil {
		t.Fatal(out)
	}
	if b, _ := os.ReadFile(f); string(b) != "two\n" {
		t.Fatalf("restore gave %q", b)
	}
	if out, _ := gitIn(dir, "branch", "--show-current"); out == "" {
		t.Fatal("restore detached HEAD")
	}
}

func TestExtrasNoCheckpointOutsideRepo(t *testing.T) {
	dir := t.TempDir()
	if id := checkpointTake(dir, "x"); id != "" {
		t.Fatalf("checkpoint outside a repo: %s", id)
	}
	if l := checkpointList(dir); !strings.Contains(l, "isn't a git repo") {
		t.Fatal(l)
	}
}

func TestExtrasOneToolInTheSet(t *testing.T) {
	n := 0
	for _, tl := range pureSet() {
		if tl.Function.Name == pureExtrasName {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("extras sent %d times", n)
	}
	if line := pureToolsLine(pureTerm{Shell: "sh", OS: "Linux"}, pureShellName, pureExtrasName); strings.Contains(line, "can't see the user's screen") {
		t.Fatalf("the line still says no screen: %s", line)
	}
}
