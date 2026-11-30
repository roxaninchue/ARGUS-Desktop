package tools

// Test job one, end to end through the tools (docs/testing/job-1-tidy-downloads.md): "tidy my
// messy Downloads folder" on the 40-file fixture, the way a good run goes. Inventory, plan,
// one move batch, one Trash question, check the counts, then "undo the tidy-up" puts every
// file back byte for byte with no folders left behind. The model's part (what it says) is
// checked by hand; this checks that the tools make the right run possible and honest.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/fixtures"
)

func hashes(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			h, _ := hashFile(p)
			rel, _ := filepath.Rel(dir, p)
			out[filepath.ToSlash(rel)] = h
		}
		return nil
	})
	return out
}

func subdirs(dir string) []string {
	var out []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestScenarioTidyDownloads(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	root := t.TempDir()
	dl := filepath.Join(root, "Downloads")
	files, err := fixtures.Downloads(dl)
	if err != nil {
		t.Fatal(err)
	}
	before := hashes(t, dl)
	if len(before) != 40 {
		t.Fatalf("fixture: %d files", len(before))
	}
	// The chat was left in another folder (the bake sale design's): moves inside Downloads still don't ask.
	elsewhere := filepath.Join(root, "Argus-Designs", "bake-sale")
	_ = os.MkdirAll(elsewhere, 0o755)
	e, cards := pickedEnv(t, elsewhere, elsewhere, true)
	conv := "chat-" + t.Name()
	e.Conv = func() string { return conv }

	// 1. Inventory: every file the same way.
	inv := Run(e, "file_inventory", jargs(map[string]any{"path": dl}))
	for _, want := range []string{
		dl + ": 40 files",
		"holiday (1).jpg (", "= holiday.jpg (", // the one duplicate pair, by hash
		"cv (1).pdf differs from cv.pdf",
		"no recognisable content (27):",
		"empty (2): draft.docx, empty.txt",
		"partial (2): installer.exe.crdownload, video.mp4.part",
	} {
		if !strings.Contains(inv, want) {
			t.Fatalf("inventory misses %q:\n%s", want, inv)
		}
	}
	for _, f := range fixtures.Names(files, fixtures.Stub) {
		if line := lineFor(inv, f); !strings.Contains(line, "| random |") {
			t.Errorf("stub %s isn't random-looking bytes: %s", f, line)
		}
	}
	for _, l := range strings.Split(inv, "\n") {
		if strings.Contains(l, " | ") && strings.Contains(strings.ToLower(l), "pgp") {
			t.Fatalf("the inventory named a type it can't know: %s", l)
		}
	}

	// 2. Plan: the right plan's numbers add up to 40, with nothing staying.
	var moves []map[string]string
	var trash []string
	for _, f := range files {
		if f.Kind == fixtures.Junk {
			trash = append(trash, f.Name)
		} else {
			moves = append(moves, map[string]string{"from": f.Name, "to": f.Folder + "/"})
		}
	}
	plan := Run(e, "file_plan", jargs(map[string]any{"path": dl, "moves": moves, "trash": trash}))
	if !strings.Contains(plan, "TOTAL: 40 = 36 moved + 4 to the Trash + 0 staying") || strings.Contains(plan, "FIX BEFORE ASKING") {
		t.Fatalf("plan:\n%s", plan)
	}
	// A plan that bins `untitled` but keeps its three lookalikes is caught before anyone is asked.
	if bad := Run(e, "file_plan", jargs(map[string]any{"path": dl, "trash": append(append([]string(nil), trash...), "untitled")})); !strings.Contains(bad, "FIX BEFORE ASKING") || !strings.Contains(bad, "untitled has the check") {
		t.Fatalf("split group not caught:\n%s", bad)
	}
	if len(*cards) != 0 {
		t.Fatalf("planning asked the user: %+v", *cards)
	}

	// 3. After the yes: one move batch (no "outside this project?"), then one Trash card.
	abs := func(n string) string { return filepath.Join(dl, n) }
	var mv []map[string]string
	for _, m := range moves {
		mv = append(mv, map[string]string{"from": abs(m["from"]), "to": filepath.Join(dl, m["to"]) + "/"})
	}
	moved := Run(e, "file_move", jargs(map[string]any{"moves": mv, "note": "Tidy Downloads"}))
	if !strings.Contains(moved, "Moved: 36") || strings.Contains(moved, "FAILED") || len(*cards) != 0 {
		t.Fatalf("moves: %s cards=%+v", moved, *cards)
	}
	var tp []string
	for _, n := range trash {
		tp = append(tp, abs(n))
	}
	trashed := Run(e, "file_trash", jargs(map[string]any{"paths": tp, "why": "empty files and unfinished downloads"}))
	if !strings.Contains(trashed, "Moved to the Trash: 4") || len(*cards) != 1 || (*cards)[0].title != "Move 4 items to the Trash?" {
		t.Fatalf("trash: %s cards=%+v", trashed, *cards)
	}
	// One at a time after that would be sent back, not asked.
	if again := Run(e, "file_delete", jargs(map[string]any{"path": abs("Other/untitled")})); !strings.Contains(again, "ONE file_trash call") || len(*cards) != 1 {
		t.Fatalf("a delete right after was asked again: %s", again)
	}

	// 4. Counts after acting: 36 in folders, 4 gone, 0 left loose.
	after := Run(e, "file_inventory", jargs(map[string]any{"path": dl, "recursive": true}))
	if !strings.Contains(after, dl+": 36 files") {
		t.Fatalf("after: %s", firstLine(after))
	}
	if got := len(hashes(t, dl)); got != 36 {
		t.Fatalf("on disk after: %d", got)
	}
	wantDirs := map[string]bool{}
	for _, f := range files {
		if f.Folder != "" {
			wantDirs[strings.SplitN(f.Folder, "/", 2)[0]] = true
		}
	}
	if got := subdirs(dl); len(got) != len(wantDirs) {
		t.Fatalf("folders: %v", got)
	}

	// 5. "Undo the tidy-up": the Trash batch, then the moves. Every byte back, no folders left.
	if u := Run(e, "file_undo", jargs(map[string]any{"id": "last"})); !strings.Contains(u, "Put back 4") {
		t.Fatalf("undo trash: %s", u)
	}
	if u := Run(e, "file_undo", jargs(map[string]any{"id": "last"})); !strings.Contains(u, "Put back 36") {
		t.Fatalf("undo moves: %s", u)
	}
	back := hashes(t, dl)
	if fmt.Sprint(sortedPairs(back)) != fmt.Sprint(sortedPairs(before)) {
		t.Fatalf("not every file came back as it was: %d files", len(back))
	}
	if d := subdirs(dl); len(d) != 0 {
		t.Fatalf("undo left folders behind: %v", d)
	}
	if u := Run(e, "file_undo", jargs(map[string]any{"id": "last"})); u != "Nothing to undo." {
		t.Fatalf("a third undo: %s", u)
	}
}

func lineFor(report, name string) string {
	for _, l := range strings.Split(report, "\n") {
		if strings.HasPrefix(l, name+" |") {
			return l
		}
	}
	return ""
}

func sortedPairs(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k, v := range m {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}
