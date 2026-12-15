package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// testRepo builds a tiny module with one commit per kind of change the factory must tell apart.
type testRepo struct {
	t   *testing.T
	dir string
	sha map[string]string // commit subject -> sha
}

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s not on PATH", tool)
		}
	}
}

func (r *testRepo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=tester", "-c", "user.email=tester@example.invalid",
		"-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=2026-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2026-01-02T03:04:05Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *testRepo) write(files map[string]string) {
	r.t.Helper()
	for name, body := range files {
		p := filepath.Join(r.dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *testRepo) commit(msg string, files map[string]string) {
	r.t.Helper()
	r.write(files)
	r.git("add", "-A")
	r.git("commit", "-q", "-m", msg)
	r.sha[strings.SplitN(msg, "\n", 2)[0]] = r.git("rev-parse", "HEAD")
}

const calcBuggy = `package calc

func Add(a, b int) int { return a - b }

func Mul(a, b int) int { return a * b }
`

const calcFixed = `package calc

func Add(a, b int) int { return a + b }

func Mul(a, b int) int { return a * b }
`

const calcRefactored = `package calc

func Add(a, b int) int { return a + b }

func Mul(a, b int) int {
	out := a * b
	return out
}
`

const calcNeg = calcRefactored + `
func Neg(a int) int { return -a }
`

const testsBase = `package calc

import "testing"

func TestMulSmall(t *testing.T) {
	if Mul(2, 3) != 6 {
		t.Fatal("2*3")
	}
}
`

const testsAdd = testsBase + `
func TestAdd(t *testing.T) {
	if Add(2, 3) != 5 {
		t.Fatalf("Add(2, 3) = %d", Add(2, 3))
	}
}
`

const testsMul = testsAdd + `
func TestMulZero(t *testing.T) {
	if Mul(7, 0) != 0 {
		t.Fatal("7*0")
	}
}
`

const testsNeg = testsMul + `
func TestNeg(t *testing.T) {
	if Neg(4) != -4 {
		t.Fatal("Neg(4)")
	}
}
`

func newTestRepo(t *testing.T) *testRepo {
	t.Helper()
	needTools(t, "git")
	r := &testRepo{t: t, dir: t.TempDir(), sha: map[string]string{}}
	r.git("init", "-q")
	r.commit("Start the calculator", map[string]string{
		"go.mod":            "module example.com/demo\n\ngo 1.21\n",
		"calc/calc.go":      calcBuggy,
		"calc/calc_test.go": testsBase,
	})
	r.commit("Add returns the sum\n\nAdd subtracted its second argument. See https://example.invalid/issue/1.\n\nCo-authored-by: someone <someone@example.invalid>", map[string]string{
		"calc/calc.go":      calcFixed,
		"calc/calc_test.go": testsAdd,
	})
	r.commit("Write the readme", map[string]string{"README.md": "calc\n"})
	r.commit("Comment the package", map[string]string{"calc/doc.go": "// Package calc adds and multiplies.\npackage calc\n"})
	r.commit("Name the small case", map[string]string{"calc/calc_test.go": strings.Replace(testsAdd, `"2*3"`, `"two times three"`, 1)})
	r.commit("Mul keeps its result in a variable", map[string]string{
		"calc/calc.go":      calcRefactored,
		"calc/calc_test.go": testsMul,
	})
	r.commit("Negate numbers", map[string]string{
		"calc/calc.go":      calcNeg,
		"calc/calc_test.go": testsNeg,
	})
	r.commit("Share a helper", map[string]string{
		"calc/calc.go":        calcNeg + "\nfunc Zero() int { return 0 }\n",
		"calc/helper_test.go": "package calc\n\nfunc two() int { return 2 }\n",
	})
	return r
}

func TestIsTestName(t *testing.T) {
	for name, want := range map[string]bool{
		"Test": true, "TestAdd": true, "Test_add": true, "Test2": true,
		"Testing": false, "TestMain": false, "BenchmarkAdd": false, "testAdd": false,
	} {
		if got := isTestName(name); got != want {
			t.Errorf("isTestName(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestChangedTestsFindsNewAndEditedTests(t *testing.T) {
	before := []byte("package p\n\nimport \"testing\"\n\nfunc TestKeep(t *testing.T) {}\n\nfunc TestEdit(t *testing.T) { t.Log(1) }\n\nfunc TestMain(m *testing.M) {}\n")
	after := []byte("package p\n\nimport \"testing\"\n\n// A new comment does not change a test.\nfunc TestKeep(t *testing.T) {}\n\nfunc TestEdit(t *testing.T) { t.Log(2) }\n\nfunc TestNew(t *testing.T) {}\n\nfunc helper(t *testing.T) {}\n\nfunc TestMain(m *testing.M) { m.Run() }\n")
	got, err := changedTests(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"TestEdit", "TestNew"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("changedTests = %v, want %v", got, want)
	}
	got, _ = changedTests(nil, after)
	if want := []string{"TestEdit", "TestKeep", "TestNew"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("changedTests on a new file = %v, want %v", got, want)
	}
	if _, err := changedTests(before, []byte("package p\nfunc (")); err == nil {
		t.Fatal("a test file that does not parse should be an error")
	}
}

func TestInspectSelectsFixCommits(t *testing.T) {
	r := newTestRepo(t)
	commits, err := walk(r.dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if len(commits) != 8 {
		t.Fatalf("walked %d commits, want 8", len(commits))
	}
	want := map[string]string{
		"Start the calculator":               "root commit",
		"Add returns the sum":                "",
		"Write the readme":                   "no Go change",
		"Comment the package":                "no test change",
		"Name the small case":                "tests only, no code change",
		"Mul keeps its result in a variable": "",
		"Negate numbers":                     "",
		"Share a helper":                     "test files change but no Test function added or changed",
	}
	bySHA := map[string]string{}
	for subj, sha := range r.sha {
		bySHA[sha] = subj
	}
	for _, c := range commits {
		subj := bySHA[c.SHA]
		cand, why, err := inspect(r.dir, c)
		if err != nil {
			t.Fatal(err)
		}
		if why != want[subj] {
			t.Errorf("%q: reason %q, want %q", subj, why, want[subj])
		}
		if (cand != nil) != (want[subj] == "") {
			t.Errorf("%q: candidate = %v", subj, cand != nil)
		}
	}
	cand, _, _ := inspect(r.dir, commit{SHA: r.sha["Negate numbers"], Parent: r.sha["Mul keeps its result in a variable"]})
	if len(cand.Pkgs) != 1 || cand.Pkgs[0].Dir != "calc" || !reflect.DeepEqual(cand.Pkgs[0].Tests, []string{"TestNeg"}) {
		t.Fatalf("Negate numbers: packages %+v, want calc with TestNeg", cand.Pkgs)
	}
	if cand.FilesChanged != 1 || cand.LinesChanged != 2 || cand.Module != "example.com/demo" {
		t.Fatalf("Negate numbers: files %d lines %d module %q", cand.FilesChanged, cand.LinesChanged, cand.Module)
	}
}

func TestMineValidatesFailThenPass(t *testing.T) {
	needTools(t, "go")
	r := newTestRepo(t)
	res, err := mine(mineOptions{Repo: r.dir, Validate: true, Jobs: 2})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scanned != 8 || res.Candidates != 3 {
		t.Fatalf("scanned %d, candidates %d; want 8 and 3", res.Scanned, res.Candidates)
	}
	if len(res.Tasks) != 2 {
		t.Fatalf("got %d tasks, want 2: %+v\nskips %+v", len(res.Tasks), res.Tasks, res.Skips)
	}
	neg, add := res.Tasks[0], res.Tasks[1] // newest first
	if neg.FixSHA != r.sha["Negate numbers"] || neg.BaseResult != "build_fail" || !reflect.DeepEqual(neg.FailToPass, []string{"TestNeg"}) {
		t.Errorf("Negate numbers task: %+v", neg)
	}
	if add.FixSHA != r.sha["Add returns the sum"] || add.BaseSHA != r.sha["Start the calculator"] || add.BaseResult != "test_fail" {
		t.Errorf("Add returns the sum task: %+v", add)
	}
	if want := "go test -count=1 -run '^(TestAdd)$' ./calc"; add.Grader != want {
		t.Errorf("grader %q, want %q", add.Grader, want)
	}
	if add.Package != "example.com/demo/calc" || add.FilesChanged != 1 || add.LinesChanged != 2 || add.CommitDate == "" {
		t.Errorf("task fields: %+v", add)
	}
	if !strings.Contains(add.TestPatch, "+func TestAdd") || strings.Contains(add.TestPatch, "a + b") {
		t.Errorf("test patch should carry the test and none of the fix:\n%s", add.TestPatch)
	}
	for _, leak := range []string{"https://", "example.invalid", "Co-authored-by", "a + b"} {
		if strings.Contains(add.Prompt, leak) {
			t.Errorf("prompt leaks %q:\n%s", leak, add.Prompt)
		}
	}
	if !strings.Contains(add.Prompt, "Add returns the sum") || !strings.Contains(add.Prompt, "TestAdd") {
		t.Errorf("prompt misses the issue or the test:\n%s", add.Prompt)
	}
	if len(res.Skips) != 1 || res.Skips[0].Reason != "tests pass at base" || res.Skips[0].SHA != r.sha["Mul keeps its result in a variable"] {
		t.Errorf("skips %+v, want the refactor as tests pass at base", res.Skips)
	}
	if res.NotCand["no Go change"] != 1 || res.NotCand["root commit"] != 1 {
		t.Errorf("not-candidate reasons %v", res.NotCand)
	}
	if out, _ := exec.Command("git", "-C", r.dir, "worktree", "list").Output(); strings.Count(string(out), "\n") != 1 {
		t.Errorf("worktrees left behind:\n%s", out)
	}

	// -want stops early with the newest task only.
	res, err = mine(mineOptions{Repo: r.dir, Validate: true, Want: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tasks) != 1 || res.Tasks[0].FixSHA != r.sha["Negate numbers"] {
		t.Errorf("with Want 1: %+v", res.Tasks)
	}
}

func TestExportIsPlainBaseTree(t *testing.T) {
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
		t.Fatalf("no task for the Add fix in %+v", res.Tasks)
	}
	tasks := filepath.Join(t.TempDir(), "tasks.jsonl")
	if err := writeJSONL(tasks, res.Tasks); err != nil {
		t.Fatal(err)
	}
	got, err := findTask(tasks, add.ID)
	if err != nil || got.FixSHA != add.FixSHA {
		t.Fatalf("findTask: %v %+v", err, got)
	}

	dir := filepath.Join(t.TempDir(), "task")
	if err := exportTask(r.dir, got, dir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git")); !os.IsNotExist(err) {
		t.Fatal("exported tree has a .git")
	}
	code, _ := os.ReadFile(filepath.Join(dir, "calc", "calc.go"))
	tests, _ := os.ReadFile(filepath.Join(dir, "calc", "calc_test.go"))
	if string(code) != calcBuggy || string(tests) != testsAdd {
		t.Fatalf("exported tree is not base plus tests:\n%s\n%s", code, tests)
	}
	if _, err := os.Stat(filepath.Join(dir, "README.md")); !os.IsNotExist(err) {
		t.Fatal("a file from a later commit leaked into the export")
	}
	cmd := exec.Command("sh", "-c", got.Grader)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("grader passes on the unsolved export:\n%s", out)
	}
	if err := os.WriteFile(filepath.Join(dir, "calc", "calc.go"), []byte(calcFixed), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd = exec.Command("sh", "-c", got.Grader)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("grader fails on the solved export: %v\n%s", err, out)
	}

	hidden := filepath.Join(t.TempDir(), "hidden")
	if err := exportTask(r.dir, got, hidden, false); err != nil {
		t.Fatal(err)
	}
	if tests, _ := os.ReadFile(filepath.Join(hidden, "calc", "calc_test.go")); string(tests) != testsBase {
		t.Fatalf("with hidden tests the test file should be the base one:\n%s", tests)
	}
	if err := exportTask(r.dir, got, hidden, false); err == nil {
		t.Fatal("export into a non-empty directory should fail")
	}
}

func TestCleanMessageDropsCodeLinksAndNames(t *testing.T) {
	red := []redaction{newRedaction("Acme Cloud", "a provider"), newRedaction("zed", "[name]"), newRedaction("Cursor", "an editor")}
	msg := "The acme cloud cursor stays; the Acme Cloud upload failed for Zed (see https://example.invalid/x, mail zed@example.invalid).\n\n" +
		"```go\nfunc fix() { return }\n```\n\nThe `upload` call now waits; was `if err != nil { return err }`.\n" +
		"diff --git a/x.go b/x.go\n\nSigned-off-by: zed <zed@example.invalid>\n"
	got := cleanMessage(msg, red)
	want := "The acme cloud cursor stays; the a provider upload failed for [name] (see [link] mail ).\n\nThe `upload` call now waits; was [code]."
	if got != want {
		t.Fatalf("cleanMessage:\n got %q\nwant %q", got, want)
	}
}

func TestGraderCommand(t *testing.T) {
	if got, want := graderCommand("", []string{"TestA", "TestB"}, []string{"."}), "go test -count=1 -run '^(TestA|TestB)$' ."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := graderCommand("gui", []string{"TestA"}, []string{"internal/x", "internal/y"}), "go test -count=1 -tags gui -run '^(TestA)$' ./internal/x ./internal/y"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFixProblemNamesWhyATestCantGrade(t *testing.T) {
	ok := testRun{status: map[string]string{"TestA": "PASS"}}
	if r, _ := fixProblem(ok, []string{"TestA"}); r != "" {
		t.Errorf("passing run: %q", r)
	}
	if r, _ := fixProblem(testRun{exit: 1, buildFailed: true, output: "# pkg\nPackage gtk+-3.0 was not found in the pkg-config search path"}, []string{"TestA"}); r != "build fails at fix: cgo or system libraries missing" {
		t.Errorf("cgo failure: %q", r)
	}
	if r, _ := fixProblem(testRun{status: map[string]string{"TestA": "SKIP"}}, []string{"TestA"}); r != "test skips at fix" {
		t.Errorf("skip: %q", r)
	}
	if r, _ := fixProblem(testRun{status: map[string]string{}}, []string{"TestA"}); !strings.HasPrefix(r, "test does not run at fix") {
		t.Errorf("not run: %q", r)
	}
}

func TestMineToFilesKeepsResultsAndResumes(t *testing.T) {
	needTools(t, "go")
	r := newTestRepo(t)
	dir := t.TempDir()
	out, skips := filepath.Join(dir, "tasks.jsonl"), filepath.Join(dir, "skips.jsonl")

	// A run that stops after the first task has already written it.
	if _, err := mineToFiles(mineOptions{Repo: r.dir, Validate: true, Want: 1}, out, skips, false); err != nil {
		t.Fatal(err)
	}
	first, _ := readJSONL[Task](out)
	if len(first) != 1 || first[0].FixSHA != r.sha["Negate numbers"] {
		t.Fatalf("after the first run: %+v", first)
	}

	// Resuming judges only the rest and ends with everything, newest first.
	res, err := mineToFiles(mineOptions{Repo: r.dir, Validate: true}, out, skips, true)
	if err != nil {
		t.Fatal(err)
	}
	tasks, _ := readJSONL[Task](out)
	sk, _ := readJSONL[Skip](skips)
	if len(tasks) != 2 || tasks[0].FixSHA != r.sha["Negate numbers"] || tasks[1].FixSHA != r.sha["Add returns the sum"] {
		t.Fatalf("after resuming: %+v", tasks)
	}
	if len(sk) != 1 || sk[0].Reason != "tests pass at base" || res.SkipReasons["tests pass at base"] != 1 || len(res.Tasks) != 2 {
		t.Fatalf("skips after resuming: %+v, summary %v", sk, res.SkipReasons)
	}
	if res.Judged != 2 {
		t.Fatalf("resume should judge the 2 candidates left, judged %d", res.Judged)
	}

	// A line cut short by a crash is dropped, not fatal.
	f, _ := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0o644)
	f.WriteString(`{"id":"cut`)
	f.Close()
	if got, err := readJSONL[Task](out); err != nil || len(got) != 2 {
		t.Fatalf("reading a cut file: %v, %d tasks", err, len(got))
	}
}
