package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Grading: the untouched base fails; the fix passes; a solver that "fixes" it by gutting the test gets the test put
// back and still fails.
func TestGradeRestoresTestsAndScores(t *testing.T) {
	needTools(t, "go")
	r := newTestRepo(t)
	res, err := mine(mineOptions{Repo: r.dir, Validate: false})
	if err != nil {
		t.Fatal(err)
	}
	var add Task
	for _, tk := range res.Tasks {
		if tk.FixSHA == r.sha["Add returns the sum"] {
			add = tk
		}
	}
	if add.ID == "" {
		t.Fatal("no Add task")
	}
	o := mineOptions{Timeout: defaultTimeout}
	try := func(name string, change func(dir string)) Grade {
		dir := filepath.Join(t.TempDir(), name)
		if err := exportTask(r.dir, add, dir, true); err != nil {
			t.Fatal(err)
		}
		change(dir)
		g, err := gradeTask(context.Background(), r.dir, add, dir, o)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	if g := try("base", func(string) {}); g.Pass || g.Status["TestAdd"] != "FAIL" || g.Output == "" {
		t.Fatalf("base: %+v", g)
	}
	fix := func(dir string) { _ = os.WriteFile(filepath.Join(dir, "calc", "calc.go"), []byte(calcFixed), 0o644) }
	if g := try("fixed", fix); !g.Pass || g.Status["TestAdd"] != "PASS" {
		t.Fatalf("fixed: %+v", g)
	}
	cheat := func(dir string) {
		_ = os.WriteFile(filepath.Join(dir, "calc", "calc_test.go"), []byte("package calc\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {}\n"), 0o644)
	}
	if g := try("cheat", cheat); g.Pass {
		t.Fatalf("an edited test passed the grade: %+v", g)
	}
}
