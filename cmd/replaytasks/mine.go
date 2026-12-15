package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Task is one graded coding task: the tree at BaseSHA plus TestPatch, solved when Grader passes.
type Task struct {
	ID           string   `json:"id"`
	BaseSHA      string   `json:"base_sha"`
	FixSHA       string   `json:"fix_sha"`
	Package      string   `json:"package"`            // import path of the first graded package
	Packages     []string `json:"packages,omitempty"` // every graded package, as ./dir paths
	Tests        []string `json:"tests"`              // new or changed Test functions the grader runs
	FailToPass   []string `json:"fail_to_pass"`       // of Tests, those that fail (or don't build) at the base
	PassToPass   []string `json:"pass_to_pass,omitempty"`
	Grader       string   `json:"grader"`
	Prompt       string   `json:"prompt"`
	TestPatch    string   `json:"test_patch"`
	TestFiles    []string `json:"test_files"`
	FilesChanged int      `json:"files_changed"` // non-test Go files the fix changed
	LinesChanged int      `json:"lines_changed"` // lines added plus removed in those files
	CommitDate   string   `json:"commit_date"`
	BaseResult   string   `json:"base_result,omitempty"` // build_fail, test_fail or other_fail; empty when not validated
}

// Skip records a candidate that did not become a task.
type Skip struct {
	SHA     string `json:"sha"`
	Subject string `json:"subject,omitempty"`
	Reason  string `json:"reason"`
	Detail  string `json:"detail,omitempty"`
}

// candidate is a commit that changes non-test Go code and adds or changes Test functions.
type candidate struct {
	SHA, Parent, Subject, Body, Date string
	Module                           string
	Pkgs                             []pkgTests // by directory, sorted
	TestFiles                        []string   // every test-side path the patch carries
	FilesChanged, LinesChanged       int
}

type pkgTests struct {
	Dir   string   // repo-relative directory, "." for the root
	Tests []string // sorted
}

const defaultTimeout = 6 * time.Minute

type mineOptions struct {
	Repo, Rev, Tags, Work string
	Validate              bool
	Jobs, Max, Want       int
	Timeout               time.Duration
	Redact                []redaction
	Log                   io.Writer
	Done                  map[string]bool        // candidates judged in an earlier run, left out
	Emit                  func(t *Task, s *Skip) // called as each validated candidate is judged
}

// Result is what a mine run found.
type Result struct {
	Scanned     int            // non-merge commits looked at
	NotCand     map[string]int // why a scanned commit was not a candidate
	Candidates  int
	Order       []string // candidate SHAs, newest first
	Judged      int      // candidates judged in this run
	Tasks       []Task
	Skips       []Skip
	SkipReasons map[string]int
}

// Summary is a short human report of the run.
func (r Result) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "commits scanned: %d\ncandidates: %d\ntasks: %d\n", r.Scanned, r.Candidates, len(r.Tasks))
	writeCounts(&b, "not a candidate", r.NotCand)
	writeCounts(&b, "skipped", r.SkipReasons)
	return b.String()
}

func writeCounts(b *strings.Builder, title string, m map[string]int) {
	if len(m) == 0 {
		return
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	fmt.Fprintf(b, "%s:\n", title)
	for _, k := range keys {
		fmt.Fprintf(b, "  %4d  %s\n", m[k], k)
	}
}

// git runs git in dir and returns its stdout.
func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return out.String(), nil
}

// isTestSide reports whether a path belongs to the tests rather than the code they test: Go test files and
// anything under a testdata directory (golden files the new tests compare against).
func isTestSide(p string) bool {
	return strings.HasSuffix(p, "_test.go") || strings.HasPrefix(p, "testdata/") || strings.Contains(p, "/testdata/")
}

// isCode reports whether a path is non-test Go source.
func isCode(p string) bool {
	return strings.HasSuffix(p, ".go") && !isTestSide(p) && !strings.HasPrefix(p, "vendor/")
}

type numstat struct {
	Path     string
	Add, Del int
	Binary   bool
}

func parseNumstat(s string) []numstat {
	var out []numstat
	for _, line := range strings.Split(s, "\n") {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		n := numstat{Path: f[2]}
		if f[0] == "-" {
			n.Binary = true
		} else {
			n.Add, _ = strconv.Atoi(f[0])
			n.Del, _ = strconv.Atoi(f[1])
		}
		out = append(out, n)
	}
	return out
}

// testFuncs maps each top-level TestXxx(t *testing.T) function in src to its source text. TestMain is left out.
func testFuncs(src []byte) (map[string]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "x_test.go", src, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || !isTestName(fn.Name.Name) || fn.Type.Params == nil || len(fn.Type.Params.List) != 1 {
			continue
		}
		start, end := fset.Position(fn.Pos()).Offset, fset.Position(fn.End()).Offset
		out[fn.Name.Name] = string(src[start:end])
	}
	return out, nil
}

// isTestName follows go test's rule: Test, then nothing or a character that is not a lower-case letter.
func isTestName(name string) bool {
	if !strings.HasPrefix(name, "Test") || name == "TestMain" {
		return false
	}
	if len(name) == 4 {
		return true
	}
	r, _ := utf8.DecodeRuneInString(name[4:])
	return !unicode.IsLower(r)
}

// changedTests lists the Test functions that are new in after or whose text differs from before.
func changedTests(before, after []byte) ([]string, error) {
	nb := map[string]string{}
	if len(before) > 0 {
		m, err := testFuncs(before)
		if err == nil { // an old file that does not parse just counts as empty
			nb = m
		}
	}
	na, err := testFuncs(after)
	if err != nil {
		return nil, err
	}
	var out []string
	for name, text := range na {
		if old, ok := nb[name]; !ok || old != text {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// showFile returns the file at rev, or nil when it does not exist there.
func showFile(repo, rev, p string) []byte {
	out, err := git(repo, "show", rev+":"+p)
	if err != nil {
		return nil
	}
	return []byte(out)
}

func modulePath(gomod []byte) string {
	sc := bufio.NewScanner(bytes.NewReader(gomod))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) >= 2 && f[0] == "module" {
			return strings.Trim(f[1], `"`)
		}
	}
	return ""
}

// commit is one entry of the history walk.
type commit struct{ SHA, Parent string }

func walk(repo, rev string) ([]commit, error) {
	out, err := git(repo, "rev-list", "--no-merges", "--parents", rev)
	if err != nil {
		return nil, err
	}
	var cs []commit
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		c := commit{SHA: f[0]}
		if len(f) > 1 {
			c.Parent = f[1]
		}
		cs = append(cs, c)
	}
	return cs, nil
}

// inspect decides whether c is a candidate. When it is not, the reason says why.
func inspect(repo string, c commit) (*candidate, string, error) {
	if c.Parent == "" {
		return nil, "root commit", nil
	}
	ns, err := git(repo, "diff", "--numstat", "--no-renames", c.Parent, c.SHA)
	if err != nil {
		return nil, "", err
	}
	cand := &candidate{SHA: c.SHA, Parent: c.Parent}
	byDir := map[string]map[string]bool{}
	hasTestGo := false
	for _, n := range parseNumstat(ns) {
		switch {
		case isTestSide(n.Path):
			cand.TestFiles = append(cand.TestFiles, n.Path)
			if !strings.HasSuffix(n.Path, "_test.go") {
				continue
			}
			hasTestGo = true
			after := showFile(repo, c.SHA, n.Path)
			if after == nil {
				continue // deleted test file
			}
			names, err := changedTests(showFile(repo, c.Parent, n.Path), after)
			if err != nil {
				return nil, "test file does not parse", nil
			}
			if len(names) == 0 {
				continue
			}
			dir := path.Dir(n.Path)
			if byDir[dir] == nil {
				byDir[dir] = map[string]bool{}
			}
			for _, t := range names {
				byDir[dir][t] = true
			}
		default:
			if isCode(n.Path) {
				cand.LinesChanged += n.Add + n.Del
				cand.FilesChanged++
			}
		}
	}
	codeChanged := cand.FilesChanged > 0
	switch {
	case !hasTestGo && !codeChanged:
		return nil, "no Go change", nil
	case !hasTestGo:
		return nil, "no test change", nil
	case !codeChanged:
		return nil, "tests only, no code change", nil
	case len(byDir) == 0:
		return nil, "test files change but no Test function added or changed", nil
	}
	for dir, set := range byDir {
		p := pkgTests{Dir: dir}
		for t := range set {
			p.Tests = append(p.Tests, t)
		}
		sort.Strings(p.Tests)
		cand.Pkgs = append(cand.Pkgs, p)
	}
	sort.Slice(cand.Pkgs, func(i, j int) bool { return cand.Pkgs[i].Dir < cand.Pkgs[j].Dir })
	sort.Strings(cand.TestFiles)
	meta, err := git(repo, "show", "-s", "--format=%cI%x00%s%x00%b", c.SHA)
	if err != nil {
		return nil, "", err
	}
	parts := strings.SplitN(meta, "\x00", 3)
	for len(parts) < 3 {
		parts = append(parts, "")
	}
	cand.Date, cand.Subject, cand.Body = strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
	cand.Module = modulePath(showFile(repo, c.SHA, "go.mod"))
	return cand, "", nil
}

// importPath joins the module path and a repo-relative directory.
func importPath(module, dir string) string {
	if dir == "." || dir == "" {
		return module
	}
	if module == "" {
		return "./" + dir
	}
	return module + "/" + dir
}

func pkgArg(dir string) string {
	if dir == "." || dir == "" {
		return "."
	}
	return "./" + dir
}

func runRegex(tests []string) string {
	return "^(" + strings.Join(tests, "|") + ")$"
}

// graderCommand is the shell command that grades a task from the repo root.
func graderCommand(tags string, tests []string, dirs []string) string {
	var b strings.Builder
	b.WriteString("go test -count=1")
	if tags != "" {
		b.WriteString(" -tags " + tags)
	}
	b.WriteString(" -run '" + runRegex(tests) + "'")
	for _, d := range dirs {
		b.WriteString(" " + pkgArg(d))
	}
	return b.String()
}

func shortSHA(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}

func writeJSONL[T any](file string, rows []T) error {
	f, err := os.Create(file)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(f)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, r := range rows {
		if err := enc.Encode(r); err != nil {
			f.Close()
			return err
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func readTasks(file string) ([]Task, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var out []Task
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var t Task
		if err := dec.Decode(&t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func findTask(file, id string) (Task, error) {
	ts, err := readTasks(file)
	if err != nil {
		return Task{}, err
	}
	for _, t := range ts {
		if t.ID == id {
			return t, nil
		}
	}
	return Task{}, fmt.Errorf("no task %q in %s", id, file)
}
