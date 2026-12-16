package main

// grade scores a solver's work on one task: the test files are put back exactly as the task gives them (a solver
// that edited or deleted a test gets the original back), then every graded package runs the task's tests. The task
// passes when every one of its tests passes and nothing fails to build.

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Grade is grade's verdict on one attempt.
type Grade struct {
	Task    string            `json:"task"`
	Pass    bool              `json:"pass"`
	Status  map[string]string `json:"status"` // test name -> PASS, FAIL, SKIP or missing
	Build   bool              `json:"build_failed,omitempty"`
	Timeout bool              `json:"timed_out,omitempty"`
	Seconds float64           `json:"seconds"`
	Output  string            `json:"output,omitempty"` // the end of the test output, when it didn't pass
}

func runGrade(args []string) error {
	fs := flag.NewFlagSet("grade", flag.ExitOnError)
	repo := fs.String("repo", ".", "git repo the tasks came from")
	tasks := fs.String("tasks", "tasks.jsonl", "tasks file")
	id := fs.String("id", "", "task id")
	dir := fs.String("dir", "", "the solver's working tree (an export of the task, changed by the solver)")
	tags := fs.String("tags", "", "build tags passed to go test")
	timeout := fs.Duration("timeout", defaultTimeout, "limit for each go test run")
	_ = fs.Parse(args)
	if *id == "" || *dir == "" {
		return fmt.Errorf("grade needs -id and -dir")
	}
	t, err := findTask(*tasks, *id)
	if err != nil {
		return err
	}
	g, err := gradeTask(context.Background(), *repo, t, *dir, mineOptions{Tags: *tags, Timeout: *timeout})
	if err != nil {
		return err
	}
	b, _ := json.Marshal(g)
	fmt.Println(string(b))
	return nil
}

func gradeTask(ctx context.Context, repo string, t Task, dir string, o mineOptions) (Grade, error) {
	start := time.Now()
	g := Grade{Task: t.ID, Status: map[string]string{}}
	if err := restoreTests(repo, t, dir); err != nil {
		return g, err
	}
	pkgs := t.Packages
	if len(pkgs) == 0 {
		pkgs = []string{t.Package}
	}
	var out strings.Builder
	for _, p := range pkgs {
		r := goTest(ctx, dir, o, pkgTests{Dir: strings.TrimPrefix(p, "./"), Tests: t.Tests})
		out.WriteString(r.output)
		g.Build = g.Build || r.buildFailed
		g.Timeout = g.Timeout || r.timedOut
		for name, st := range r.status {
			if g.Status[name] != "PASS" { // a test name found in two packages passes if it passes in either
				g.Status[name] = st
			}
		}
	}
	g.Pass = !g.Build && !g.Timeout
	for _, name := range t.Tests {
		if g.Status[name] == "" {
			g.Status[name] = "missing"
		}
		if g.Status[name] != "PASS" {
			g.Pass = false
		}
	}
	if !g.Pass {
		g.Output = strings.TrimSpace(tailString(out.String(), 2000))
	}
	g.Seconds = time.Since(start).Seconds()
	return g, nil
}

// restoreTests puts the task's test files in dir back as the task gives them: each is copied from a fresh export
// with the test patch, or removed when the task has no such file.
func restoreTests(repo string, t Task, dir string) error {
	ref, err := os.MkdirTemp("", "replaytasks-ref-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(ref)
	ref = filepath.Join(ref, "tree")
	if err := exportTask(repo, t, ref, true); err != nil {
		return err
	}
	for _, f := range t.TestFiles {
		src, dst := filepath.Join(ref, f), filepath.Join(dir, f)
		if err := os.RemoveAll(dst); err != nil {
			return err
		}
		st, err := os.Stat(src)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if st.IsDir() {
			if err := copyTree(src, dst); err != nil {
				return err
			}
			continue
		}
		if err := copyFile(src, dst); err != nil {
			return err
		}
	}
	return nil
}

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if info.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		return copyFile(p, filepath.Join(dst, rel))
	})
}

func copyFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func tailString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
