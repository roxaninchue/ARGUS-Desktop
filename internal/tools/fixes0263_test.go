package tools

// 0.26.3: the Downloads tidy-up on 0.26.1 (the owner, 2026-11-30). See organize0263.go.

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func randBytes(t *testing.T, n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return b
}

// Random bytes are "random-looking, no file format", never a type a `file` guess names.
func TestRandomBytesAreNotKeys(t *testing.T) {
	r := randBytes(t, 512)
	if k := sniff(r); k != "random" {
		t.Fatalf("random bytes sniffed as %q", k)
	}
	for _, b := range [][]byte{[]byte(strings.Repeat("hello world, plain text. ", 30)), bytes.Repeat([]byte{0x13, 0x99, 0x42}, 200)} {
		if sniff(b) == "random" {
			t.Fatalf("not random: %q…", b[:12])
		}
	}
	if v := verdict("key1", 512, "random"); !strings.HasPrefix(v, "unidentified") || !strings.Contains(v, "random-looking") {
		t.Fatalf("verdict: %s", v)
	}
	if v := verdict("bill.pdf", 512, "random"); !strings.HasPrefix(v, "unreadable") {
		t.Fatalf("verdict: %s", v)
	}
}

// The tidy fixture: three random-byte stubs, an "untitled" just like them, two junk files.
func tidyDir(t *testing.T) string {
	d := t.TempDir()
	for _, n := range []string{"key1", "key2", "key3", "untitled"} {
		put(t, filepath.Join(d, n), randBytes(t, 700))
	}
	put(t, filepath.Join(d, "bill.pdf"), []byte("%PDF-1.7 a bill"))
	put(t, filepath.Join(d, "photo.jpg"), append([]byte("\xFF\xD8\xFF\xE0"), bytes.Repeat([]byte{9}, 400)...))
	put(t, filepath.Join(d, "empty.txt"), nil)
	put(t, filepath.Join(d, "setup.part"), []byte("half"))
	return d
}

// untitled and the three stubs are one group: removing only untitled is sent back.
func TestSameCheckSameDecision(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d := tidyDir(t)
	inv, err := Inventory(d, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	r := inv.Report()
	if !strings.Contains(r, "no recognisable content (4): key1, key2, key3, untitled") {
		t.Fatalf("grouped report:\n%s", r)
	}
	e, cards := pickedEnv(t, d, d, true)
	out := Run(e, "file_trash", jargs(map[string]any{"paths": []string{"untitled", "empty.txt"}}))
	if !strings.Contains(out, "untitled has the check") || len(*cards) != 0 {
		t.Fatalf("split group should come back unasked: %q %+v", out, *cards)
	}
	if _, err := os.Stat(filepath.Join(d, "untitled")); err != nil {
		t.Fatal("untitled was removed")
	}
	// The whole junk set, one call, one card, honest title.
	out = Run(e, "file_trash", jargs(map[string]any{"paths": []string{"empty.txt", "setup.part"}}))
	if len(*cards) != 1 || (*cards)[0].title != "Move 2 items to the Trash?" || !strings.Contains(out, "Moved to the Trash: 2") {
		t.Fatalf("one card for the list: %q %+v", out, *cards)
	}
	// With a real reason, a split is allowed.
	out = Run(e, "file_trash", jargs(map[string]any{"paths": []string{"untitled"}, "differs": "the user said untitled is a scratch file"}))
	if !strings.Contains(out, "Moved to the Trash: 1") {
		t.Fatalf("differs: %q", out)
	}
}

// A second file_delete in a row is sent back to be batched; never four cards.
func TestDeleteOneAtATimeIsBatched(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d := t.TempDir()
	for _, n := range []string{"a.tmp", "b.tmp", "c.tmp"} {
		put(t, filepath.Join(d, n), []byte(n))
	}
	e, cards := pickedEnv(t, d, d, true)
	conv := "chat-" + t.Name()
	e.Conv = func() string { return conv }
	if out := Run(e, "file_delete", jargs(map[string]any{"path": "a.tmp"})); !strings.Contains(out, "Moved to the Trash: 1") {
		t.Fatal(out)
	}
	if (*cards)[0].title != "Move to the Trash?" {
		t.Fatalf("title: %+v", *cards)
	}
	out := Run(e, "file_delete", jargs(map[string]any{"path": "b.tmp"}))
	if !strings.Contains(out, "ONE file_trash call") || len(*cards) != 1 {
		t.Fatalf("second delete should be batched, unasked: %q %+v", out, *cards)
	}
	if _, err := os.Stat(filepath.Join(d, "b.tmp")); err != nil {
		t.Fatal("b.tmp went without a question")
	}
	out = Run(e, "file_trash", jargs(map[string]any{"paths": []string{"b.tmp", "c.tmp"}}))
	if len(*cards) != 2 || !strings.Contains(out, "Moved to the Trash: 2") {
		t.Fatalf("the rest in one card: %q %+v", out, *cards)
	}
}

// Several file_delete calls in one reply become one file_trash call.
func TestMergeDeletes(t *testing.T) {
	names := []string{"file_read", "file_delete", "file_delete", "file_delete", "file_delete"}
	args := []string{`{"path":"x"}`, `{"path":"a"}`, `{"path":"b"}`, `{"path":"c"}`, `{"path":"d"}`}
	at, m := MergeDeletes(names, args)
	if at != 1 || m != `{"paths":["a","b","c","d"]}` {
		t.Fatalf("merge: %d %s", at, m)
	}
	if at, _ := MergeDeletes([]string{"file_delete", "file_read"}, []string{`{"path":"a"}`, `{}`}); at != -1 {
		t.Fatal("one delete needs no merge")
	}
}

// Sorting a folder into its own subfolders never asks "outside this project?".
func TestMovesInsideOneFolderDontAskOutside(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	dl := t.TempDir()
	design := t.TempDir() // the chat was left in the bake sale design's folder
	put(t, filepath.Join(dl, "bill.pdf"), []byte("%PDF"))
	put(t, filepath.Join(dl, "photo.jpg"), []byte("\xFF\xD8\xFF"))
	e, cards := pickedEnv(t, design, design, true)
	out := Run(e, "file_move", jargs(map[string]any{"moves": []map[string]string{
		{"from": filepath.Join(dl, "bill.pdf"), "to": filepath.Join(dl, "Documents", "Finance") + "/"},
		{"from": filepath.Join(dl, "photo.jpg"), "to": filepath.Join(dl, "Images") + "/"},
	}}))
	if len(*cards) != 0 || !strings.Contains(out, "Moved: 2") {
		t.Fatalf("asked or failed: %q %+v", out, *cards)
	}
	// Out of that folder into another one still asks.
	other := t.TempDir()
	_ = Run(e, "file_move", jargs(map[string]any{"moves": []map[string]string{{"from": filepath.Join(dl, "Images", "photo.jpg"), "to": other + "/"}}}))
	if len(*cards) != 1 {
		t.Fatalf("moving out of the folder should ask: %+v", *cards)
	}
	if withinOneFolder([]Move{{"/a/x", "/b/x"}}) || !withinOneFolder([]Move{{"/a/b/x", "/a/b/c/x"}}) {
		t.Fatal("withinOneFolder")
	}
}

// Undo removes every folder the batch made, parents included: no empty Documents/.
func TestUndoLeavesNoEmptyFolders(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	d := t.TempDir()
	keep := filepath.Join(d, "Music") // was there before: stays
	_ = os.MkdirAll(keep, 0o755)
	f := put(t, filepath.Join(d, "bill.pdf"), []byte("%PDF"))
	MoveFiles([]Move{{f, filepath.Join(d, "Documents", "Finance") + "/"}}, "tidy")
	if u := UndoBatch("last"); !strings.Contains(u, "Put back 1") {
		t.Fatal(u)
	}
	if _, err := os.Stat(filepath.Join(d, "Documents")); err == nil {
		t.Fatal("undo left an empty Documents folder")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Fatal("undo removed a folder it didn't make")
	}
	// A batch logged before 0.26.3 (no Made list) still cleans up to the source folder.
	f = put(t, filepath.Join(d, "cv.pdf"), []byte("%PDF"))
	b := MoveFiles([]Move{{f, filepath.Join(d, "Documents", "Resumes") + "/"}}, "old")
	b.Made = nil
	b.save()
	if u := UndoBatch(b.ID); !strings.Contains(u, "Put back 1") {
		t.Fatal(u)
	}
	if _, err := os.Stat(filepath.Join(d, "Documents")); err == nil {
		t.Fatal("old batch: undo left an empty Documents folder")
	}
	if _, err := os.Stat(d); err != nil {
		t.Fatal("removed the source folder")
	}
}

// file_plan's numbers add up to the inventory, and it catches doubles and strays.
func TestPlanCountsAddUp(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	d := tidyDir(t)
	e, _ := pickedEnv(t, d, d, true)
	out := Run(e, "file_plan", jargs(map[string]any{"path": d,
		"moves": []map[string]string{{"from": "bill.pdf", "to": "Documents/Finance/"}, {"from": "photo.jpg", "to": "Images/"}},
		"trash": []string{"empty.txt", "setup.part"}}))
	for _, want := range []string{"PLAN for", "8 files", "Documents/Finance (1): bill.pdf", "Images (1): photo.jpg", "To the Trash (2)", "Stay where they are (4)", "TOTAL: 8 = 2 moved + 2 to the Trash + 4 staying", "Use these numbers"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan misses %q:\n%s", want, out)
		}
	}
	out = Run(e, "file_plan", jargs(map[string]any{"path": d,
		"moves": []map[string]string{{"from": "bill.pdf", "to": "Documents/"}, {"from": "nothere.doc", "to": "Documents/"}},
		"trash": []string{"bill.pdf", "untitled"}}))
	for _, want := range []string{"FIX BEFORE ASKING", "bill.pdf is planned twice", "nothere.doc isn't in the folder's inventory", "untitled has the check"} {
		if !strings.Contains(out, want) {
			t.Fatalf("plan misses %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(d, "bill.pdf")); err != nil {
		t.Fatal("file_plan moved something")
	}
}

func TestTrashTitles(t *testing.T) {
	if trashTitle(1) != "Move to the Trash?" || trashTitle(4) != "Move 4 items to the Trash?" {
		t.Fatal(trashTitle(1), trashTitle(4))
	}
}

// 0.26.3 retest: a page opened in Design counts as its test, so the run isn't sent back to
// try the built-in browser and send its answer again.
func TestOpenViewDesignTestsAPage(t *testing.T) {
	p := &Proof{}
	p.Note("file_write", `{"path":"/home/u/Documents/Argus-Designs/bake/index.html"}`, "Wrote 2.1 KB")
	if !p.Untested() {
		t.Fatal("a written page should need a check")
	}
	p.Note("open_view", `{"view":"design","path":"/home/u/Documents/Argus-Designs/bake/index.html"}`, `Opened "Bake sale" in Design with its own chat (/x). The preview hasn't reported drawing it yet.`)
	if p.Untested() {
		t.Fatal("open_view design should count as the check")
	}
	p.Note("file_edit", `{"path":"/home/u/bake/index.html"}`, "Edited")
	p.Note("open_view", `{"view":"design"}`, `Opened "Bake sale" in Design with its own chat (/x). But the preview drew a blank page`)
	if !p.Untested() {
		t.Fatal("a blank preview is a failed check")
	}
	q := &Proof{}
	q.Note("file_write", `{"path":"/x/index.html"}`, "Wrote")
	q.Note("open_view", `{"view":"design"}`, "Opened Design. No design is on screen yet")
	if !q.Untested() {
		t.Fatal("the gallery isn't a check")
	}
}

// 0.26.3 retest: untested web pages alone are something the app can check itself (it draws them
// in Design); anything else still goes back to be tested.
func TestPagesOnlyIsJustWebPages(t *testing.T) {
	p := &Proof{}
	p.Note("file_write", `{"path":"/h/bake-sale/index.html"}`, "Wrote")
	p.Note("file_edit", `{"path":"/h/bake-sale/style.css"}`, "Edited")
	if !p.Untested() || !p.PagesOnly() {
		t.Fatal("pages only")
	}
	p.Checked()
	if p.Untested() {
		t.Fatal("Checked clears it")
	}
	p.Note("file_write", `{"path":"/h/bake-sale/index.html"}`, "Wrote")
	p.Note("file_write", `{"path":"/h/tool.py"}`, "Wrote")
	if p.PagesOnly() {
		t.Fatal("a script is not a page")
	}
}
