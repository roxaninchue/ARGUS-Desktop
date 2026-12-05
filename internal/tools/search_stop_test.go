package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func searchDir(t *testing.T, n int) string {
	dir := t.TempDir()
	for i := 0; i < n; i++ {
		_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%03d.txt", i)), []byte("x\nNVIDIA_API_KEY=x\n"), 0o600)
	}
	return dir
}

// both runs a test with ripgrep (when this machine has it) and with the built-in walk.
func both(t *testing.T, f func(t *testing.T)) {
	old := rgPath
	defer func() { rgPath = old }()
	if old() != "" {
		t.Run("ripgrep", f)
	}
	rgPath = func() string { return "" }
	t.Run("walk", f)
}

// The owner, 2026-12-04: Stop didn't end a file_search of the whole home folder.
func TestFileSearchEndsWhenTheTurnIsStopped(t *testing.T) {
	both(t, func(t *testing.T) {
		dir := searchDir(t, 50)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		out := RunCtx(ctx, &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"NVIDIA_API_KEY","path":"`+dir+`"}`)
		if !strings.Contains(out, "stopped by the user") {
			t.Fatalf("want a stopped search, got %q", out)
		}
	})
}

func TestFileSearchFindsAndSaysWhatItDid(t *testing.T) {
	both(t, func(t *testing.T) {
		dir := searchDir(t, 50)
		out := RunCtx(context.Background(), &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"nvidia_api_key","path":"`+dir+`"}`)
		if strings.Count(out, "NVIDIA_API_KEY") != 50 || !strings.Contains(out, "f007.txt:2: NVIDIA_API_KEY=x") {
			t.Fatalf("want all 50 with file:line, got %q", out)
		}
		if !strings.Contains(out, "[searched ") || strings.Contains(out, "stopped") {
			t.Fatalf("want a finished receipt, got %q", out)
		}
		out = RunCtx(context.Background(), &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"(unclosed","path":"`+dir+`"}`)
		if !strings.HasPrefix(out, "No matches.") {
			t.Fatalf("a bad regex is searched as text, got %q", out)
		}
	})
}

func TestFileSearchHasATimeBudget(t *testing.T) {
	rgOld := rgPath
	rgPath = func() string { return "" }
	old := SearchBudget
	SearchBudget = time.Nanosecond
	defer func() { SearchBudget, rgPath = old, rgOld }()
	dir := searchDir(t, 20)
	out := RunCtx(context.Background(), &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"x","path":"`+dir+`"}`)
	if !strings.Contains(out, "limit, so it didn't finish") {
		t.Fatalf("want the time limit named, got %q", out)
	}
}

func TestFileSearchHasAFileBudget(t *testing.T) {
	rgOld := rgPath
	rgPath = func() string { return "" }
	old := SearchMaxFiles
	SearchMaxFiles = 5
	defer func() { SearchMaxFiles, rgPath = old, rgOld }()
	dir := searchDir(t, 20)
	out := RunCtx(context.Background(), &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"NVIDIA","path":"`+dir+`"}`)
	if strings.Count(out, "NVIDIA_API_KEY") != 5 || !strings.Contains(out, "stopped after 5 files") {
		t.Fatalf("want 5 files then a stop, got %q", out)
	}
}

// The search Argus ran live: every file under ~ for a key name. It now comes back at once with the folders to pick.
func TestFileSearchRefusesTheWholeHomeFolder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	_ = os.MkdirAll(filepath.Join(home, ".argus"), 0o700)
	_ = os.MkdirAll(filepath.Join(home, "code"), 0o700)
	e := &Env{Shell: NewShell("sh", "/bin/sh", home)}
	for _, args := range []string{`{"pattern":"NVIDIA_API_KEY","path":"~"}`, `{"pattern":"NVIDIA_API_KEY","path":"~","glob":"*"}`, `{"pattern":"x","path":"/"}`} {
		t0 := time.Now()
		out := RunCtx(context.Background(), e, "file_search", args)
		if !strings.HasPrefix(out, "Not run: the whole") || time.Since(t0) > time.Second {
			t.Fatalf("%s: want an instant too-broad answer, got %q", args, out)
		}
		if strings.Contains(args, "~") && !strings.Contains(out, "code, .argus") {
			t.Fatalf("want the folders named, visible first, got %q", out)
		}
	}
	if out := RunCtx(context.Background(), e, "file_search", `{"pattern":"x","path":"~","glob":"*.env"}`); strings.HasPrefix(out, "Not run") {
		t.Fatalf("a glob makes home fine, got %q", out)
	}
}
