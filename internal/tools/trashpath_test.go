package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// QA-polish QP-01/02: the Files app's "Move to Trash" goes through TrashPath. It must move the
// item (never delete it), keep the original path restorable, and report a missing item.
func TestTrashPathMovesNeverDeletes(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("freedesktop Trash layout is Linux-only")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	data := t.TempDir()
	t.Setenv("XDG_DATA_HOME", data)
	dir := filepath.Join(t.TempDir(), "my docs")
	if err := os.MkdirAll(filepath.Join(dir, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "inner", "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := TrashPath(dir, "test"); err != nil {
		t.Fatalf("TrashPath: %v", err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Fatalf("source still there: %v", err)
	}
	moved := filepath.Join(data, "Trash", "files", "my docs", "inner", "keep.txt")
	if b, err := os.ReadFile(moved); err != nil || string(b) != "keep" {
		t.Fatalf("contents not in the Trash at %s: %v", moved, err)
	}
	info, err := os.ReadFile(filepath.Join(data, "Trash", "info", "my docs.trashinfo"))
	if err != nil {
		t.Fatal(err)
	}
	// The spec keeps "/" as is; %2F made GNOME Files and Dolphin unable to restore the item.
	if strings.Contains(string(info), "%2F") || !strings.Contains(string(info), "Path="+strings.ReplaceAll(dir, " ", "%20")+"\n") {
		t.Fatalf("trashinfo Path not restorable:\n%s", info)
	}
}

func TestTrashPathMissing(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	err := TrashPath(filepath.Join(t.TempDir(), "nope"), "test")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("want a not-found error, got %v", err)
	}
}
