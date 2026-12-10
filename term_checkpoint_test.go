package main

// Terminal checkpoints and rollback. A checkpoint copies at most 4000 files / 64 MB and nothing over 8 MB, and
// rollback used to delete every file the checkpoint hadn't copied: a big file that was already there (a video, a
// database) was deleted by "Rollback to here", and the safety checkpoint taken first skipped it too, so it was gone.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeSized(t *testing.T, p string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(int64(n)); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestRollbackKeepsBigFilesTheCheckpointCouldNotCopy(t *testing.T) {
	work := t.TempDir()
	a := &App{}
	big := filepath.Join(work, "data", "video.mp4")
	writeSized(t, big, 9<<20) // over the 8 MB copy limit
	if err := os.WriteFile(filepath.Join(work, "notes.txt"), []byte("v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	cp := a.TermCheckpointCreate(work, "before")
	if cp.ID == "" || !cp.Manifest || cp.NotSaved != 1 {
		t.Fatalf("checkpoint: %+v", cp)
	}
	_ = os.WriteFile(filepath.Join(work, "notes.txt"), []byte("v2"), 0o644)
	_ = os.WriteFile(filepath.Join(work, "new.txt"), []byte("new"), 0o644)

	rb := a.TermCheckpointRollback(cp.ID)
	if !rb.OK {
		t.Fatalf("rollback: %+v", rb)
	}
	if _, err := os.Stat(big); err != nil {
		t.Fatalf("rollback deleted a file that existed when the checkpoint was taken: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(work, "notes.txt")); string(b) != "v1" {
		t.Fatalf("notes.txt not restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(work, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("a file created after the checkpoint should be removed, err=%v", err)
	}
	if rb.RemovedFiles != 1 || rb.KeptFiles != 0 {
		t.Fatalf("counts: %+v", rb)
	}
}

func TestRollbackKeepsNewFilesTheSafetyCheckpointCouldNotCopy(t *testing.T) {
	work := t.TempDir()
	a := &App{}
	cp := a.TermCheckpointCreate(work, "empty")
	if cp.ID == "" {
		t.Fatalf("checkpoint: %+v", cp)
	}
	newBig := filepath.Join(work, "dump.bin")
	writeSized(t, newBig, 9<<20)
	rb := a.TermCheckpointRollback(cp.ID)
	if !rb.OK || rb.SafetyID == "" {
		t.Fatalf("rollback: %+v", rb)
	}
	if _, err := os.Stat(newBig); err != nil {
		t.Fatalf("a newer file the safety checkpoint couldn't copy must stay (removing it can't be undone): %v", err)
	}
	if rb.KeptFiles != 1 || rb.RemovedFiles != 0 {
		t.Fatalf("counts: %+v", rb)
	}
}

func TestRollbackFilesPastTheCapSurvive(t *testing.T) {
	work := t.TempDir()
	a := &App{}
	for i := 0; i < termMaxCheckpointFiles+5; i++ {
		writeSized(t, filepath.Join(work, "f", strings.Repeat("x", 1+i%7)+"-"+strconv.Itoa(i)), 1)
	}
	cp := a.TermCheckpointCreate(work, "many")
	if cp.FileCount != termMaxCheckpointFiles || cp.NotSaved != 5 || !cp.Manifest {
		t.Fatalf("checkpoint: count=%d notSaved=%d manifest=%v", cp.FileCount, cp.NotSaved, cp.Manifest)
	}
	rb := a.TermCheckpointRollback(cp.ID)
	if !rb.OK || rb.RemovedFiles != 0 {
		t.Fatalf("rollback removed files that existed at checkpoint time: %+v", rb)
	}
	n := 0
	_ = filepath.WalkDir(filepath.Join(work, "f"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	if n != termMaxCheckpointFiles+5 {
		t.Fatalf("files after rollback = %d, want %d", n, termMaxCheckpointFiles+5)
	}
}

func TestRollbackLegacyCheckpointRemovesOnlyNewerFiles(t *testing.T) {
	work := t.TempDir()
	a := &App{}
	old := filepath.Join(work, "old-big.bin")
	writeSized(t, old, 9<<20)
	past := time.Now().Add(-time.Hour)
	_ = os.Chtimes(old, past, past)
	cp := a.TermCheckpointCreate(work, "legacy")
	// Turn it into a checkpoint from before manifests: no seen.txt, no flag.
	dir := filepath.Join(termCheckpointsRoot(), cp.ID)
	_ = os.Remove(filepath.Join(dir, "seen.txt"))
	cp.Manifest = false
	b, _ := json.Marshal(cp)
	_ = os.WriteFile(filepath.Join(dir, "meta.json"), b, 0o644)
	time.Sleep(20 * time.Millisecond)
	_ = os.WriteFile(filepath.Join(work, "new.txt"), []byte("n"), 0o644)

	rb := a.TermCheckpointRollback(cp.ID)
	if !rb.OK {
		t.Fatalf("rollback: %+v", rb)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatalf("legacy rollback deleted a file older than the checkpoint: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "new.txt")); !os.IsNotExist(err) {
		t.Fatalf("legacy rollback should still remove a newer file, err=%v", err)
	}
}

func TestRollbackRejectsIDsOutsideTheCheckpointsFolder(t *testing.T) {
	a := &App{}
	for _, id := range []string{"", ".", "..", "../x", "a/b", `a\b`, "/etc", "C:x"} {
		if rb := a.TermCheckpointRollback(id); rb.OK || !strings.Contains(rb.Error, "not found") {
			t.Fatalf("TermCheckpointRollback(%q) = %+v, want refused", id, rb)
		}
	}
	if !termCheckpointID(termNextID("cp")) {
		t.Fatal("a real checkpoint id must be accepted")
	}
}
