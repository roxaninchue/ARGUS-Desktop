package tools

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The Downloads test from 2026-11-30, in miniature.
func TestDeletesAskFirst(t *testing.T) {
	ask := []string{
		"rm -f untitled",
		`rm -f "IMG_20261102_141240 (1).jpg"`,
		"cd ~/Downloads && rm invoice_old.pdf",
		"rm -- notes.txt",
		"find . -name '*.tmp' -delete",
		"ls | xargs rm",
		`python3 -c "import os; os.remove('cv (1).pdf')"`,
		"Remove-Item .\\photo.jpg",
		"del report.docx",
		"unlink song.mp3",
	}
	for _, c := range ask {
		if !risky(c) {
			t.Errorf("should ask first: %s", c)
		}
	}
	quiet := []string{
		"rm -rf node_modules",
		"rm -rf dist build",
		"rm -f build/app.o",
		"rm -f /tmp/argus-test.txt",
		"rm src/__pycache__/x.pyc",
		"mv a.txt b.txt",
		"echo rm is a command",
		"cat > page.html <<'EOF'\nrm -f nothing\nEOF",
	}
	for _, c := range quiet {
		if risky(c) {
			t.Errorf("should not ask: %s", c)
		}
	}
}

func put(t *testing.T, p string, b []byte) string {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestInventoryOneRuleForEveryFile(t *testing.T) {
	d := t.TempDir()
	jpeg := append([]byte("\xFF\xD8\xFF\xE0"), bytes.Repeat([]byte{7}, 900)...)
	junk := bytes.Repeat([]byte{0x13, 0x99, 0x42}, 300) // not a known format
	put(t, filepath.Join(d, "IMG_1.jpg"), jpeg)
	put(t, filepath.Join(d, "IMG_1 (1).jpg"), jpeg)
	put(t, filepath.Join(d, "cv.pdf"), []byte("%PDF-1.7 aaaa"))
	put(t, filepath.Join(d, "cv (1).pdf"), []byte("%PDF-1.7 bbbb")) // same size, different
	put(t, filepath.Join(d, "invoice.pdf"), append([]byte{1}, junk...))
	put(t, filepath.Join(d, "birthday.jpg"), append([]byte{2}, junk...))
	put(t, filepath.Join(d, "untitled"), junk)
	put(t, filepath.Join(d, "empty.txt"), nil)
	put(t, filepath.Join(d, "setup.exe.crdownload"), []byte("MZ...."))
	put(t, filepath.Join(d, "page.pdf"), []byte("<!doctype html><html>404</html>"))
	inv, err := Inventory(d, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(inv.Files) != 10 {
		t.Fatalf("files: %d", len(inv.Files))
	}
	if len(inv.Dups) != 1 {
		t.Fatalf("only the two identical photos are duplicates: %+v", inv.Dups)
	}
	v := map[string]string{}
	for _, f := range inv.Files {
		v[f.Rel] = f.Verdict
	}
	for _, n := range []string{"invoice.pdf", "birthday.jpg"} {
		if !strings.HasPrefix(v[n], "unreadable") {
			t.Errorf("%s: %s", n, v[n])
		}
	}
	if !strings.HasPrefix(v["untitled"], "unidentified") || !strings.HasPrefix(v["empty.txt"], "empty") ||
		!strings.HasPrefix(v["setup.exe.crdownload"], "partial") || !strings.HasPrefix(v["page.pdf"], "mismatch") || v["IMG_1.jpg"] != "ok" {
		t.Errorf("verdicts: %+v", v)
	}
	r := inv.Report()
	for _, want := range []string{"DUPLICATES (identical content", "IMG_1 (1).jpg", "cv (1).pdf differs from cv.pdf", "NEEDS A LOOK", "no recognisable content (3): birthday.jpg, invoice.pdf, untitled"} {
		if !strings.Contains(r, want) {
			t.Errorf("report misses %q:\n%s", want, r)
		}
	}
	if copyBase("Report (final)(2).docx") != "Report.docx" || copyBase("cv (1).pdf") != "cv.pdf" || copyBase("notes.txt") != "" {
		t.Errorf("copyBase: %q %q", copyBase("Report (final)(2).docx"), copyBase("cv (1).pdf"))
	}
}

func TestMoveNeverOverwritesAndUndoes(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	d := t.TempDir()
	a := put(t, filepath.Join(d, "a.txt"), []byte("new a"))
	put(t, filepath.Join(d, "Notes", "a.txt"), []byte("old a, different"))
	same := put(t, filepath.Join(d, "b.txt"), []byte("same"))
	put(t, filepath.Join(d, "Notes", "b.txt"), []byte("same"))
	c := put(t, filepath.Join(d, "c.pdf"), []byte("%PDF"))
	b := MoveFiles([]Move{{a, filepath.Join(d, "Notes") + "/"}, {same, filepath.Join(d, "Notes")}, {c, filepath.Join(d, "Documents", "Finance") + "/"}}, "test")
	if old, _ := os.ReadFile(filepath.Join(d, "Notes", "a.txt")); string(old) != "old a, different" {
		t.Fatal("overwrote a file")
	}
	if got, _ := os.ReadFile(filepath.Join(d, "Notes", "a (2).txt")); string(got) != "new a" {
		t.Fatal("clash not renamed")
	}
	if _, err := os.Stat(same); err != nil {
		t.Fatal("an identical copy should stay where it was")
	}
	if _, err := os.Stat(filepath.Join(d, "Documents", "Finance", "c.pdf")); err != nil {
		t.Fatal("folder not made")
	}
	r := b.Report()
	if !strings.Contains(r, "Moved: 2") || !strings.Contains(r, "Renamed to avoid overwriting") || !strings.Contains(r, "Skipped") {
		t.Fatalf("report: %s", r)
	}
	if u := UndoBatch("last"); !strings.Contains(u, "Put back 2") {
		t.Fatalf("undo: %s", u)
	}
	if _, err := os.Stat(a); err != nil {
		t.Fatal("a.txt not back")
	}
	if _, err := os.Stat(c); err != nil {
		t.Fatal("c.pdf not back")
	}
	if _, err := os.Stat(filepath.Join(d, "Documents", "Finance")); err == nil {
		t.Fatal("an empty folder the batch made should go")
	}
}

func TestTrashIsReversible(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("freedesktop Trash")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	d := t.TempDir()
	f := put(t, filepath.Join(d, "untitled"), []byte("x"))
	b := TrashFiles([]string{f}, "junk")
	if len(b.Done) != 1 || len(b.Info) != 1 {
		t.Fatalf("trash: %s", b.Report())
	}
	if _, err := os.Stat(f); err == nil {
		t.Fatal("still there")
	}
	info, _ := os.ReadFile(b.Info[0])
	if !strings.Contains(string(info), "Path="+trashEscape(f)) {
		t.Fatalf("trashinfo: %s", info)
	}
	if u := UndoBatch(b.ID); !strings.Contains(u, "Put back 1") {
		t.Fatal(u)
	}
	if _, err := os.Stat(f); err != nil {
		t.Fatal("not restored")
	}
	if _, err := os.Stat(b.Info[0]); err == nil {
		t.Fatal("trashinfo left behind")
	}
}
