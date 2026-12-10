package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFMListAndOperations(t *testing.T) {
	tmp := t.TempDir()
	// FMDelete now always goes to a Trash: keep it and the undo log out of the real home.
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	// Populate test directory
	if err := os.Mkdir(filepath.Join(tmp, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "index.html"), []byte("<h1>Hi</h1>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".secret"), []byte("hidden"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "bin.dat"), []byte{0x00, 0x01, 0x02, 0xff}, 0o644); err != nil {
		t.Fatal(err)
	}

	app := &App{}

	// 1. Listing hides dotfiles by default and puts folders first
	lst := app.FMList(tmp, false)
	if lst.Error != "" {
		t.Fatalf("FMList error: %s", lst.Error)
	}
	if len(lst.Entries) != 3 {
		t.Fatalf("want 3 visible entries, got %d", len(lst.Entries))
	}
	if !lst.Entries[0].IsDir || lst.Entries[0].Name != "docs" {
		t.Fatalf("want docs dir first, got %+v", lst.Entries[0])
	}
	if len(lst.Crumbs) == 0 || lst.Crumbs[len(lst.Crumbs)-1].Path != tmp {
		t.Fatalf("unexpected crumbs: %+v", lst.Crumbs)
	}

	// 2. Listing with showHidden=true includes .secret
	lstAll := app.FMList(tmp, true)
	if len(lstAll.Entries) != 4 {
		t.Fatalf("want 4 entries with hidden, got %d", len(lstAll.Entries))
	}

	// 3. Preview text, binary, and folder
	prevText := app.FMPreview(filepath.Join(tmp, "index.html"))
	if prevText.Kind != "text" || !strings.Contains(prevText.Text, "<h1>Hi</h1>") {
		t.Fatalf("unexpected text preview: %+v", prevText)
	}
	prevBin := app.FMPreview(filepath.Join(tmp, "bin.dat"))
	if prevBin.Kind != "binary" {
		t.Fatalf("want binary preview, got %+v", prevBin)
	}
	prevDir := app.FMPreview(filepath.Join(tmp, "docs"))
	if prevDir.Kind != "folder" {
		t.Fatalf("want folder preview, got %+v", prevDir)
	}

	// 4. Mkdir + Rename + validation
	created, err := app.FMMkdir(tmp, "New Folder")
	if err != nil {
		t.Fatalf("FMMkdir failed: %v", err)
	}
	if _, err := app.FMMkdir(tmp, "../bad"); err == nil {
		t.Fatalf("expected error on path traversal mkdir")
	}
	renamed, err := app.FMRename(created, "Renamed")
	if err != nil {
		t.Fatalf("FMRename failed: %v", err)
	}
	if filepath.Base(renamed) != "Renamed" {
		t.Fatalf("unexpected renamed path: %s", renamed)
	}
	if _, err := os.Stat(renamed); err != nil {
		t.Fatalf("renamed dir missing: %v", err)
	}

	// 5. Delete safely removes entry (or moves to Trash)
	if err := app.FMDelete(renamed); err != nil {
		t.Fatalf("FMDelete failed: %v", err)
	}
	if _, err := os.Stat(renamed); !os.IsNotExist(err) {
		t.Fatalf("expected deleted dir to be gone")
	}
	if err := app.FMDelete("/"); err == nil {
		t.Fatalf("expected refusal when deleting /")
	}
}

func TestFMChangesAndDiff(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", tmp}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, out)
		}
	}
	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	if err := os.WriteFile(filepath.Join(tmp, "app.txt"), []byte("line1\nline2\nline3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", "app.txt")
	run("commit", "-m", "initial")

	// Modify tracked file + add untracked new file
	if err := os.WriteFile(filepath.Join(tmp, "app.txt"), []byte("line1\nline2-edited\nline3\nline4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "new.html"), []byte("<h1>Hello</h1>\n<p>World</p>\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	app := &App{}
	ch := app.FMChanges(tmp)
	if !ch.IsRepo {
		t.Fatalf("expected IsRepo=true")
	}
	if len(ch.Files) != 2 {
		t.Fatalf("want 2 changed files, got %d: %+v", len(ch.Files), ch.Files)
	}
	if ch.TotalAdded != 4 || ch.TotalRemoved != 1 {
		t.Fatalf("want +4 -1, got +%d -%d", ch.TotalAdded, ch.TotalRemoved)
	}

	single := app.FMFileDiff(filepath.Join(tmp, "app.txt"))
	if single.Status != "M" || single.Added != 2 || single.Removed != 1 {
		t.Fatalf("unexpected single diff: %+v", single)
	}
	if len(single.Lines) == 0 {
		t.Fatalf("expected parsed diff lines")
	}
}
