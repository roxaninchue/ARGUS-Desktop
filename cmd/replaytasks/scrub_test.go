package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const scrubCalcTest = `package calc_test

import (
	"testing"

	"example.com/demo/calc"
)

func TestMulSmall(t *testing.T) {
	if calc.Mul(2, 3) != 6 {
		t.Fatal("2*3")
	}
}
`

const scrubAddTest = `package calc_test

import (
	"testing"

	"example.com/demo/calc"
)

// Zed, 2026-01-02: Add subtracted its second argument.
func TestAdd(t *testing.T) {
	if calc.Add(2, 3) != 5 {
		t.Fatalf("Add(2, 3) = %d", calc.Add(2, 3))
	}
}
`

// TestScrubbedPatchGradesAndExports: a name on an added test line is scrubbed and the module path stands in as
// a placeholder, the scrubbed tests are what validation grades, and export puts the module path back. A patch
// that names someone on a line the base already has is skipped.
func TestScrubbedPatchGradesAndExports(t *testing.T) {
	needTools(t, "git", "go")
	r := &testRepo{t: t, dir: t.TempDir(), sha: map[string]string{}}
	r.git("init", "-q")
	r.commit("Start the calculator", map[string]string{
		"go.mod":            "module example.com/demo\n\ngo 1.21\n",
		"calc/calc.go":      calcBuggy,
		"calc/calc_test.go": scrubCalcTest,
	})
	r.commit("Add returns the sum", map[string]string{"calc/calc.go": calcFixed, "calc/add_test.go": scrubAddTest})
	r.commit("Negate numbers", map[string]string{
		"calc/calc.go": calcFixed + "\nfunc Neg(a int) int { return -a }\n",
		"calc/add_test.go": strings.Replace(scrubAddTest, "// Zed, 2026-01-02: ", "// ", 1) +
			"\nfunc TestNeg(t *testing.T) {\n\tif calc.Neg(4) != -4 {\n\t\tt.Fatal(\"Neg(4)\")\n\t}\n}\n",
	})

	o := mineOptions{Repo: r.dir, Validate: true, Redact: []redaction{newRedaction("Zed", "The user")}}
	res, err := mine(o)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tasks) != 1 || res.Tasks[0].FixSHA != r.sha["Add returns the sum"] {
		t.Fatalf("tasks: %+v", res.Tasks)
	}
	if len(res.Skips) != 1 || res.Skips[0].SHA != r.sha["Negate numbers"] || res.Skips[0].Reason != namedReason || res.Skips[0].Detail != "Zed" {
		t.Fatalf("skips: %+v", res.Skips)
	}
	got := res.Tasks[0]
	if strings.Contains(got.TestPatch, "Zed") || strings.Contains(got.TestPatch, "example.com/demo") ||
		!strings.Contains(got.TestPatch, modulePlaceholder+"/calc") || !strings.Contains(got.TestPatch, "+// The user, 2026-01-02:") {
		t.Fatalf("test patch not scrubbed:\n%s", got.TestPatch)
	}
	if got.BaseResult != "build_fail" && got.BaseResult != "test_fail" {
		t.Fatalf("base result %q", got.BaseResult)
	}

	dir := filepath.Join(t.TempDir(), "task")
	if err := exportTask(r.dir, got, dir, true); err != nil {
		t.Fatal(err)
	}
	tests, _ := os.ReadFile(filepath.Join(dir, "calc", "add_test.go"))
	if !strings.Contains(string(tests), `"example.com/demo/calc"`) || strings.Contains(string(tests), "Zed") {
		t.Fatalf("exported tests:\n%s", tests)
	}
	grade := func() error {
		cmd := exec.Command("sh", "-c", got.Grader)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
		return cmd.Run()
	}
	if grade() == nil {
		t.Fatal("grader passes on the unsolved export")
	}
	if err := os.WriteFile(filepath.Join(dir, "calc", "calc.go"), []byte(calcFixed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := grade(); err != nil {
		t.Fatalf("grader fails on the solved export: %v", err)
	}
}

func TestScrubPatchLeavesBaseLinesAndDirectives(t *testing.T) {
	red := []redaction{newRedaction("Zed", "the user"), newRedaction("zed.example", "site.example")}
	patch := "--- a/x_test.go\n+++ b/x_test.go\n@@ -1,3 +1,4 @@\n //go:build zed\n-// Zed wrote this\n+//go:build Zed\n+u := \"https://zed.example/a\" // Zed\n \"example.com/owner/m/x\"\n"
	got := scrubPatch(patch, "example.com/owner/m", red)
	want := "--- a/x_test.go\n+++ b/x_test.go\n@@ -1,3 +1,4 @@\n //go:build zed\n-// Zed wrote this\n+//go:build Zed\n+u := \"https://site.example/a\" // the user\n \"{{module}}/x\"\n"
	if got != want {
		t.Fatalf("scrubPatch:\n got %q\nwant %q", got, want)
	}
	if left := namesLeft(got, red); len(left) != 1 || left[0] != "Zed" {
		t.Fatalf("namesLeft: %v", left)
	}
	if restoreModule(got, "example.com/owner/m") != strings.Replace(got, "{{module}}", "example.com/owner/m", 1) {
		t.Fatal("restoreModule")
	}
}
