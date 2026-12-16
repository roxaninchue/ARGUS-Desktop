package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// mine walks the history, picks candidates and, with Validate, keeps those whose tests fail at the base and
// pass at the fix. Tasks come out newest first.
func mine(o mineOptions) (Result, error) {
	if o.Jobs < 1 {
		o.Jobs = 1
	}
	if o.Timeout <= 0 {
		o.Timeout = defaultTimeout
	}
	if o.Rev == "" {
		o.Rev = "HEAD"
	}
	logf := func(format string, a ...any) {
		if o.Log != nil {
			fmt.Fprintf(o.Log, format+"\n", a...)
		}
	}
	res := Result{NotCand: map[string]int{}, SkipReasons: map[string]int{}}
	commits, err := walk(o.Repo, o.Rev)
	if err != nil {
		return res, err
	}
	var cands []*candidate
	for _, c := range commits {
		res.Scanned++
		cand, why, err := inspect(o.Repo, c)
		if err != nil {
			return res, err
		}
		if cand == nil {
			res.NotCand[why]++
			continue
		}
		cands = append(cands, cand)
		if o.Max > 0 && len(cands) >= o.Max {
			break
		}
	}
	res.Candidates = len(cands)
	for _, c := range cands {
		res.Order = append(res.Order, c.SHA)
	}
	if len(o.Done) > 0 {
		var todo []*candidate
		for _, c := range cands {
			if !o.Done[c.SHA] {
				todo = append(todo, c)
			}
		}
		logf("%d already judged in an earlier run", len(cands)-len(todo))
		cands = todo
	}
	logf("%d commits scanned, %d candidates", res.Scanned, res.Candidates)

	type outcome struct {
		task *Task
		skip *Skip
	}
	outs := make([]outcome, len(cands))
	if !o.Validate {
		for i, c := range cands {
			if _, _, left, err := taskPatch(o, c); err == nil && len(left) > 0 {
				outs[i].skip = &Skip{SHA: c.SHA, Subject: c.Subject, Reason: namedReason, Detail: strings.Join(left, ", ")}
				continue
			}
			t, err := buildTask(o, c, c.Pkgs, nil)
			if err != nil {
				outs[i].skip = &Skip{SHA: c.SHA, Subject: c.Subject, Reason: "test patch unavailable", Detail: err.Error()}
				continue
			}
			outs[i].task = &t
		}
	} else {
		work := o.Work
		if work == "" {
			work, err = os.MkdirTemp("", "replaytasks-")
			if err != nil {
				return res, err
			}
			defer os.RemoveAll(work)
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var mu sync.Mutex
		kept := 0
		next := 0
		var wg sync.WaitGroup
		var firstErr error
		for w := 0; w < o.Jobs; w++ {
			wk, err := newWorker(o, filepath.Join(work, fmt.Sprintf("w%d", w)))
			if err != nil {
				return res, err
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer wk.close()
				for {
					mu.Lock()
					if ctx.Err() != nil || next >= len(cands) {
						mu.Unlock()
						return
					}
					i := next
					next++
					mu.Unlock()
					t, sk, err := wk.validate(ctx, cands[i])
					mu.Lock()
					switch {
					case err != nil:
						if firstErr == nil && ctx.Err() == nil {
							firstErr = err
						}
						cancel()
					case t != nil:
						outs[i].task = t
						if o.Emit != nil {
							o.Emit(t, nil)
						}
						kept++
						logf("[%d/%d] kept %s (%d tasks)", i+1, len(cands), shortSHA(cands[i].SHA), kept)
						if o.Want > 0 && kept >= o.Want {
							cancel()
						}
					case sk.Reason == "cancelled":
						// Stopped because enough tasks were found; this candidate was never judged.
					default:
						outs[i].skip = sk
						if o.Emit != nil {
							o.Emit(nil, sk)
						}
						logf("[%d/%d] skip %s: %s", i+1, len(cands), shortSHA(cands[i].SHA), sk.Reason)
					}
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if firstErr != nil {
			return res, firstErr
		}
	}
	for _, out := range outs {
		if out.task != nil || out.skip != nil {
			res.Judged++
		}
		switch {
		case out.task != nil:
			res.Tasks = append(res.Tasks, *out.task)
		case out.skip != nil:
			res.Skips = append(res.Skips, *out.skip)
			res.SkipReasons[out.skip.Reason]++
		}
	}
	return res, nil
}

// buildTask fills a task from a candidate and the packages that passed validation. results is nil when the
// candidate was not validated.
func buildTask(o mineOptions, c *candidate, pkgs []pkgTests, results map[string]pkgResult) (Task, error) {
	_, patch, _, err := taskPatch(o, c)
	if err != nil {
		return Task{}, err
	}
	t := Task{
		ID:           shortSHA(c.SHA),
		BaseSHA:      c.Parent,
		FixSHA:       c.SHA,
		TestPatch:    patch,
		TestFiles:    c.TestFiles,
		FilesChanged: c.FilesChanged,
		LinesChanged: c.LinesChanged,
		CommitDate:   c.Date,
	}
	var dirs []string
	seen := map[string]bool{}
	baseResult := ""
	for _, p := range pkgs {
		dirs = append(dirs, p.Dir)
		r, validated := results[p.Dir]
		for _, name := range p.Tests {
			if !seen[name] {
				seen[name] = true
				t.Tests = append(t.Tests, name)
			}
			if !validated || r.failAtBase[name] {
				t.FailToPass = append(t.FailToPass, name)
			} else {
				t.PassToPass = append(t.PassToPass, name)
			}
		}
		if validated && (baseResult == "" || r.baseResult == "build_fail") {
			baseResult = r.baseResult
		}
	}
	sort.Strings(t.Tests)
	sort.Strings(t.FailToPass)
	sort.Strings(t.PassToPass)
	t.BaseResult = baseResult
	t.Package = pkgArg(pkgs[0].Dir)
	for _, d := range dirs {
		t.Packages = append(t.Packages, pkgArg(d))
	}
	t.Grader = graderCommand(o.Tags, t.Tests, dirs)
	t.Prompt = buildPrompt(c.Subject, c.Body, t.Tests, t.Packages, o.Redact)
	return t, nil
}

// testPatch is the fix commit's change to its test-side files only.
func testPatch(repo string, c *candidate) (string, error) {
	args := append([]string{"diff", "--binary", "--no-renames", "--full-index", c.Parent, c.SHA, "--"}, c.TestFiles...)
	return git(repo, args...)
}

// worker owns two detached worktrees, one at the fix and one at the base, reused across candidates.
type worker struct {
	o         mineOptions
	fix, base string
}

func newWorker(o mineOptions, dir string) (*worker, error) {
	w := &worker{o: o, fix: filepath.Join(dir, "fix"), base: filepath.Join(dir, "base")}
	for _, d := range []string{w.fix, w.base} {
		if _, err := git(o.Repo, "worktree", "add", "--detach", "-f", d, "HEAD"); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func (w *worker) close() {
	for _, d := range []string{w.fix, w.base} {
		git(w.o.Repo, "worktree", "remove", "--force", d)
	}
	git(w.o.Repo, "worktree", "prune")
}

// checkout puts dir at rev with nothing left over from the last candidate.
func checkout(dir, rev string) error {
	if _, err := git(dir, "checkout", "-q", "--force", "--detach", rev); err != nil {
		return err
	}
	_, err := git(dir, "clean", "-q", "-f", "-d", "-x")
	return err
}

type pkgResult struct {
	baseResult string
	failAtBase map[string]bool
}

func (w *worker) validate(ctx context.Context, c *candidate) (*Task, *Skip, error) {
	skip := func(reason, detail string) (*Task, *Skip, error) {
		return nil, &Skip{SHA: c.SHA, Subject: c.Subject, Reason: reason, Detail: trimDetail(detail)}, nil
	}
	// The tests a task ships are the scrubbed ones, so they are what is graded at the fix and at the base. A
	// patch that still names someone after scrubbing (in a line the base already has) makes no task.
	orig, scrubbed, left, err := taskPatch(w.o, c)
	if err != nil {
		return nil, nil, err
	}
	if len(left) > 0 {
		return skip(namedReason, strings.Join(left, ", "))
	}
	module := modulePath(w.o.Repo, c.Parent)
	patch := restoreModule(scrubbed, module)

	// The fix first: a package that can't build or pass here can't make a task, whatever the base does.
	if err := checkout(w.fix, c.SHA); err != nil {
		return nil, nil, err
	}
	if patch != orig && strings.TrimSpace(orig) != "" {
		if err := applyPatchArgs(w.fix, orig, "-R"); err != nil {
			return skip("scrubbed test patch does not apply at fix", err.Error())
		}
		if err := applyPatch(w.fix, patch); err != nil {
			return skip("scrubbed test patch does not apply at fix", err.Error())
		}
	}
	var good []pkgTests
	var lastReason, lastDetail string
	for _, p := range c.Pkgs {
		run := goTest(ctx, w.fix, w.o, p)
		if ctx.Err() != nil {
			return skip("cancelled", "")
		}
		if reason, detail := fixProblem(run, p.Tests); reason != "" {
			lastReason, lastDetail = reason, detail
			continue
		}
		good = append(good, p)
	}
	if len(good) == 0 {
		return skip(lastReason, lastDetail)
	}

	if err := checkout(w.base, c.Parent); err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(patch) != "" {
		if err := applyPatch(w.base, patch); err != nil {
			return skip("test patch does not apply at base", err.Error())
		}
	}
	results := map[string]pkgResult{}
	var kept []pkgTests
	lastReason, lastDetail = "", ""
	for _, p := range good {
		run := goTest(ctx, w.base, w.o, p)
		if ctx.Err() != nil {
			return skip("cancelled", "")
		}
		switch {
		case run.timedOut:
			lastReason, lastDetail = "timeout at base", ""
			continue
		case run.exit == 0:
			lastReason, lastDetail = "tests pass at base", ""
			continue
		}
		r := pkgResult{failAtBase: map[string]bool{}}
		if run.buildFailed {
			r.baseResult = "build_fail"
			for _, t := range p.Tests {
				r.failAtBase[t] = true
			}
		} else {
			for _, t := range p.Tests {
				if run.status[t] == "FAIL" {
					r.failAtBase[t] = true
				}
			}
			r.baseResult = "test_fail"
			if len(r.failAtBase) == 0 {
				// Nothing named failed but the run did: a vet error, a panic in init or another package-level
				// failure the fix clears. Every test counts as failing.
				r.baseResult = "other_fail"
				for _, t := range p.Tests {
					r.failAtBase[t] = true
				}
			}
		}
		results[p.Dir] = r
		kept = append(kept, p)
	}
	if len(kept) == 0 {
		return skip(lastReason, lastDetail)
	}
	t, err := buildTask(w.o, c, kept, results)
	if err != nil {
		return nil, nil, err
	}
	return &t, nil, nil
}

func applyPatch(dir, patch string) error {
	return applyPatchArgs(dir, patch)
}

func applyPatchArgs(dir, patch string, extra ...string) error {
	cmd := hidecmd.Hide(exec.Command("git", append(append([]string{"apply", "--binary", "--whitespace=nowarn"}, extra...), "-")...))
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(patch)
	var errb bytes.Buffer
	cmd.Stderr = &errb
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(errb.String()))
	}
	return nil
}

type testRun struct {
	exit        int
	timedOut    bool
	buildFailed bool
	status      map[string]string // top-level test name -> PASS, FAIL or SKIP
	output      string
}

var resultLine = regexp.MustCompile(`(?m)^\s*--- (PASS|FAIL|SKIP): (\S+)`)

func goTest(ctx context.Context, dir string, o mineOptions, p pkgTests) testRun {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	args := []string{"test", "-count=1", "-v"}
	if o.Tags != "" {
		args = append(args, "-tags", o.Tags)
	}
	args = append(args, "-run", runRegex(p.Tests), pkgArg(p.Dir))
	cmd := hidecmd.Hide(exec.CommandContext(ctx, "go", args...))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if os.Getenv("GOFLAGS") == "" {
		cmd.Env = append(cmd.Env, "GOFLAGS=-mod=mod")
	}
	cmd.WaitDelay = 10 * 1e9
	out, err := cmd.CombinedOutput()
	r := testRun{output: string(out), status: map[string]string{}}
	if ctx.Err() == context.DeadlineExceeded {
		r.timedOut = true
	}
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		r.exit = ee.ExitCode()
		if r.exit == 0 {
			r.exit = 1
		}
	default:
		r.exit = 1
	}
	for _, m := range resultLine.FindAllStringSubmatch(r.output, -1) {
		if !strings.Contains(m[2], "/") {
			r.status[m[2]] = m[1]
		}
	}
	r.buildFailed = strings.Contains(r.output, "[build failed]") || strings.Contains(r.output, "[setup failed]") ||
		(r.exit != 0 && len(r.status) == 0 && strings.Contains(r.output, "cannot find package"))
	return r
}

// fixProblem says why the tests can't grade at the fix state, or "" when every named test passed.
func fixProblem(r testRun, tests []string) (string, string) {
	switch {
	case r.timedOut:
		return "timeout at fix", ""
	case r.buildFailed || (r.exit != 0 && len(r.status) == 0):
		return classifyBuildFailure(r.output), firstErrorLine(r.output)
	}
	for _, t := range tests {
		switch r.status[t] {
		case "PASS":
		case "SKIP":
			return "test skips at fix", t
		case "FAIL":
			return "test fails at fix", t
		default:
			return "test does not run at fix (build constraint or not found)", t
		}
	}
	if r.exit != 0 {
		return "go test fails at fix after the tests pass", firstErrorLine(r.output)
	}
	return "", ""
}

// classifyBuildFailure names what kept the package from building at the fix commit.
func classifyBuildFailure(out string) string {
	lo := strings.ToLower(out)
	switch {
	case strings.Contains(lo, "pkg-config") || strings.Contains(lo, "cgo") || strings.Contains(lo, "gcc") ||
		strings.Contains(lo, "fatal error:") && strings.Contains(lo, ".h"):
		return "build fails at fix: cgo or system libraries missing"
	case strings.Contains(lo, "dial tcp") || strings.Contains(lo, "proxy.golang.org") || strings.Contains(lo, "verifying module") ||
		strings.Contains(lo, "missing go.sum entry") || strings.Contains(lo, "no required module"):
		return "build fails at fix: modules unavailable"
	case strings.Contains(lo, "pattern ") && strings.Contains(lo, "no matching files"):
		return "build fails at fix: embedded files missing"
	case strings.Contains(lo, "requires go") || strings.Contains(lo, "go.mod requires"):
		return "build fails at fix: toolchain version"
	default:
		return "build fails at fix: compile error"
	}
}

func firstErrorLine(out string) string {
	for _, line := range strings.Split(out, "\n") {
		l := strings.TrimSpace(line)
		if l == "" || strings.HasPrefix(l, "#") || strings.HasPrefix(l, "=== ") || strings.HasPrefix(l, "go: downloading") {
			continue
		}
		return l
	}
	return ""
}

func trimDetail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[:300]
	}
	return s
}
