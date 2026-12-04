package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Finn, 2026-12-04: Stop didn't end a file_search of the whole home folder.
func TestFileSearchEndsWhenTheTurnIsStopped(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 50; i++ {
		_ = os.WriteFile(filepath.Join(dir, "f"+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt"), []byte("NVIDIA_API_KEY=x\n"), 0o600)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	out := RunCtx(ctx, &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"NVIDIA_API_KEY","path":"`+dir+`"}`)
	if !strings.Contains(out, "Stopped by the user") {
		t.Fatalf("want a stopped search, got %q", out)
	}
	out = RunCtx(context.Background(), &Env{Shell: NewShell("sh", "/bin/sh", dir)}, "file_search", `{"pattern":"NVIDIA_API_KEY","path":"`+dir+`"}`)
	if strings.Count(out, "NVIDIA_API_KEY") != 50 {
		t.Fatalf("an unstopped search should find all 50, got %q", out)
	}
}
