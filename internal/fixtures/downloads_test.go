package fixtures

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadsFixture(t *testing.T) {
	d := filepath.Join(t.TempDir(), "Downloads")
	files, err := Downloads(d)
	if err != nil {
		t.Fatal(err)
	}
	n := Count(files)
	if len(files) != 40 || n[Real] != 8 || n[Duplicate] != 1 || n[Stub] != 27 || n[Junk] != 4 {
		t.Fatalf("counts: %d %v", len(files), n)
	}
	ents, _ := os.ReadDir(d)
	if len(ents) != 40 {
		t.Fatalf("on disk: %d", len(ents))
	}
	a, _ := os.ReadFile(filepath.Join(d, "holiday.jpg"))
	b, _ := os.ReadFile(filepath.Join(d, "holiday (1).jpg"))
	if string(a) != string(b) {
		t.Fatal("the duplicate isn't identical")
	}
	// Same bytes every time.
	d2 := filepath.Join(t.TempDir(), "again")
	if _, err := Downloads(d2); err != nil {
		t.Fatal(err)
	}
	x, _ := os.ReadFile(filepath.Join(d, "untitled"))
	y, _ := os.ReadFile(filepath.Join(d2, "untitled"))
	if string(x) != string(y) {
		t.Fatal("not repeatable")
	}
	if _, err := Downloads(d); err == nil {
		t.Fatal("wrote into a folder that already has files")
	}
}
