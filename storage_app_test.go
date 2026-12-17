package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Checkpoints are trimmed to the newest five per folder, and the newest one always stays.
func TestCheckpointPrunePerFolder(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	root := termCheckpointsRoot()
	mk := func(id, dir string, at, size int64) {
		p := filepath.Join(root, id)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(TermCheckpoint{ID: id, Dir: dir, CreatedAt: at, SizeBytes: size})
		_ = os.WriteFile(filepath.Join(p, "meta.json"), b, 0o644)
	}
	for i := 0; i < 8; i++ {
		mk(fmt.Sprintf("a%d", i), "/work/a", int64(100+i), 10)
	}
	for i := 0; i < 3; i++ {
		mk(fmt.Sprintf("b%d", i), "/work/b", int64(200+i), 10)
	}
	freed, n := termPruneCheckpointsKeep(5)
	if n != 3 || freed != 30 {
		t.Fatalf("removed %d (%d bytes), want 3 (30 bytes)", n, freed)
	}
	for _, gone := range []string{"a0", "a1", "a2"} {
		if _, err := os.Stat(filepath.Join(root, gone)); err == nil {
			t.Errorf("%s should be pruned", gone)
		}
	}
	for _, kept := range []string{"a3", "a7", "b0", "b2"} {
		if _, err := os.Stat(filepath.Join(root, kept)); err != nil {
			t.Errorf("%s should be kept", kept)
		}
	}
}

// A checkpoint over the total size cap goes, unless it's the newest.
func TestCheckpointPruneSizeCap(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	root := termCheckpointsRoot()
	for i, size := range []int64{termMaxCheckpointsBytes, termMaxCheckpointsBytes} {
		p := filepath.Join(root, fmt.Sprint("c", i))
		_ = os.MkdirAll(p, 0o755)
		b, _ := json.Marshal(TermCheckpoint{Dir: fmt.Sprint("/d", i), CreatedAt: int64(i), SizeBytes: size})
		_ = os.WriteFile(filepath.Join(p, "meta.json"), b, 0o644)
	}
	if _, n := termPruneCheckpointsKeep(5); n != 1 {
		t.Fatalf("removed %d, want 1", n)
	}
	if _, err := os.Stat(filepath.Join(root, "c1")); err != nil {
		t.Fatal("the newest checkpoint must stay")
	}
}
