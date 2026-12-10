package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// Unreleased (the owner, 7 Dec 2026): the commands that would delete a file are read, whatever shell writes them.
func TestKeepDeleteTargets(t *testing.T) {
	for cmd, want := range map[string]string{
		"rm app.py":                            "app.py",
		"rm -f app.py && python -c 'print(1)'": "app.py",
		`cd x; rm -rf "build dir" src/app.py`:  "x/build dir|x/src/app.py", // QA 2026-12-10: in the folder cd moved to
		"sudo rm -- app.py 2>/dev/null":        "app.py",
		"Remove-Item -Path app.py -Force":      "app.py",
		"del /f app.py":                        "app.py",
		"git rm --cached app.py":               "app.py",
		"gio trash app.py":                     "app.py",
		"unlink app.py | cat":                  "app.py",
		"python -m pytest -q":                  "",
		"echo rm app.py":                       "",
		"grep -n rm app.py":                    "",
		"gio open app.py":                      "",
	} {
		if got := strings.Join(deleteTargets(cmd), "|"); got != want {
			t.Errorf("%q: %q, want %q", cmd, got, want)
		}
	}
}

func TestKeepHit(t *testing.T) {
	cwd := filepath.FromSlash("/home/luke/Projects/TmailyWRAPPER")
	full := filepath.Join(cwd, "app.py")
	for target, want := range map[string]bool{
		"app.py": true, "./app.py": true, full: true, "*.py": true, ".": true, "../TmailyWRAPPER": true,
		"test_app.py": false, "__pycache__": false, "*.pyc": false, "../other/app.py": false,
	} {
		if got := keepHit(target, cwd, full); got != want {
			t.Errorf("%q: %v, want %v", target, got, want)
		}
	}
}

// The line is a fact: nothing was deleted, what the file holds, which tools change part of it.
func TestKeepLine(t *testing.T) {
	got := keepLine([]string{"app.py"}, []int{662})
	if got != "Not run: app.py (662 lines) was written in this turn, and this command would delete it. Nothing was deleted. file_edit changes lines in place; file_read shows any part." {
		t.Fatal(got)
	}
	if !pureNotRun(got) {
		t.Fatal("not a Not run line")
	}
	two := keepLine([]string{"a.py", "b.py"}, []int{50, 60})
	if !strings.Contains(two, "a.py (50 lines), b.py (60 lines) were written") || !strings.Contains(two, "delete them") {
		t.Fatal(two)
	}
	if !keepAskedFor("Please delete app.py and start over", "app.py") || keepAskedFor("Build a temp mail app in app.py", "app.py") {
		t.Fatal("asked")
	}
	_ = fmt.Sprint
}
