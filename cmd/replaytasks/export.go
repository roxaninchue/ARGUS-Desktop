package main

import (
	"bytes"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// exportTask writes the task's base state into dir as a plain tree: the files of the base commit, plus the test
// patch when withTests is set. Nothing of the repo comes along: no .git, no history, no later commit.
func exportTask(repo string, t Task, dir string, withTests bool) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if entries, err := os.ReadDir(abs); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty", abs)
	}
	if err := os.MkdirAll(abs, 0o755); err != nil {
		return err
	}
	// A throwaway index, so the repo's own index and worktree are never touched.
	idx, err := os.CreateTemp("", "replaytasks-index-")
	if err != nil {
		return err
	}
	idx.Close()
	os.Remove(idx.Name()) // git wants to create it itself
	defer os.Remove(idx.Name())
	env := append(os.Environ(), "GIT_INDEX_FILE="+idx.Name())
	for _, args := range [][]string{
		{"read-tree", t.BaseSHA},
		{"checkout-index", "-a", "-f", "--prefix=" + abs + string(filepath.Separator)},
	} {
		// core.autocrlf=false: Git for Windows turns LF into CRLF on checkout by default, and the export must be the
		// commit's bytes exactly.
		cmd := hidecmd.Hide(exec.Command("git", append([]string{"-c", "core.autocrlf=false"}, args...)...))
		cmd.Dir = repo
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
		}
	}
	if withTests && strings.TrimSpace(t.TestPatch) != "" {
		cmd := hidecmd.Hide(exec.Command("git", "-c", "core.autocrlf=false", "apply", "--binary", "--whitespace=nowarn", "-"))
		cmd.Dir = abs
		// Keep git from finding a repo above dir, so the patch applies to the plain tree.
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(abs))
		cmd.Stdin = strings.NewReader(restoreModule(t.TestPatch, modulePath(repo, t.BaseSHA)))
		var errb bytes.Buffer
		cmd.Stderr = &errb
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("test patch: %v: %s", err, strings.TrimSpace(errb.String()))
		}
	}
	if _, err := os.Stat(filepath.Join(abs, ".git")); err == nil {
		return fmt.Errorf("%s has a .git after export", abs)
	}
	return nil
}
