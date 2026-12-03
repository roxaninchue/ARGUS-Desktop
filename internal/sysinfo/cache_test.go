package sysinfo

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 0.39.0: the second start uses the saved profile (no version probes), with tool presence checked live.
func TestDetectCached(t *testing.T) {
	dir := t.TempDir()
	t1 := time.Now()
	first, ok := DetectCached(dir)
	t.Logf("full Detect %v", time.Since(t1).Round(time.Millisecond))
	if ok {
		t.Fatal("no saved profile yet, want a full Detect")
	}
	if _, err := os.Stat(filepath.Join(dir, cacheFile)); err != nil {
		t.Fatal("profile not saved:", err)
	}
	t0 := time.Now()
	second, ok := DetectCached(dir)
	took := time.Since(t0)
	t.Logf("cached start %v", took.Round(time.Microsecond))
	if !ok {
		t.Fatal("saved profile not used")
	}
	if second.OS != first.OS || second.Shell != first.Shell || len(second.Tools) != len(first.Tools) {
		t.Fatalf("cached profile differs: %+v vs %+v", second, first)
	}
	if took > 200*time.Millisecond {
		t.Fatalf("cached start took %v", took)
	}
	t.Setenv("PATH", t.TempDir()) // a different PATH is a different profile
	if _, ok := DetectCached(dir); ok {
		t.Fatal("profile reused after PATH changed")
	}
}
