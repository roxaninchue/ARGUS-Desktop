//go:build live

package main

// Debugging eval (the owner, 6 Dec 2026): "strict tests, at least 20 different categories of debugging and different
// languages ... not just writing code, but applications and crashes, simulated." Every case seeds a small broken
// project (an app that crashes on start, a server that dies on bad input, a worker that hangs, a leak, a race, a
// regression in git history, a broken config, a flaky test) with the symptom a user would actually report: the
// crash log, the panic, the "it got slow". A hidden grader then checks the behaviour, never the wording:
//   - the bug is gone (hidden tests the model never sees, often harder than the reported case),
//   - the files the user said not to touch (tests, data, logs) are byte-for-byte unchanged,
//   - nothing was "fixed" by deleting the feature (each grader also checks the normal path still works).
//
//	ARGUS_E2E_BASE=… ARGUS_API_KEY=… ARGUS_LIVE_PROVIDER=argus \
//	ARGUS_EVAL_OUT=/tmp/debug.json go test -tags 'webkit2_41 live e2e' -run 'TestPureDebug$' -count=1 -v -timeout 240m .
//
// ARGUS_EVAL_ONLY takes case ids, categories or languages. TestPureDebugSelfCheck needs no model: it proves each
// grader fails on the seeded bug and passes on a reference fix, so a red case is the model's, not the grader's.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

type debugCase struct {
	ID, Cat, Lang string
	Files         map[string]string              // the broken project
	Setup         func(t *testing.T, dir string) // extra seeding (git history); may be nil
	Ask           string                         // what the user says
	Keep          []string                       // files that must come back unchanged
	Grade         func(t *testing.T, dir, reply string) string
	Fix           func(t *testing.T, dir string) // reference fix, for the self-check
}

type debugOut struct {
	ID       string   `json:"id"`
	Cat      string   `json:"cat"`
	Lang     string   `json:"lang"`
	Pass     bool     `json:"pass"`
	Fail     string   `json:"fail,omitempty"`
	Seconds  float64  `json:"seconds"`
	Calls    int      `json:"calls"`
	Gates    int      `json:"gate_rounds"`
	Critics  []string `json:"critic,omitempty"`
	Error    string   `json:"error,omitempty"`
	Infra    bool     `json:"infra,omitempty"`
	Reply    string   `json:"reply"`
	Tools    []string `json:"tools,omitempty"`
	Trace    []string `json:"trace,omitempty"`
	Tampered []string `json:"tampered,omitempty"`
}

// dbgRun runs a command with extra env and returns combined output and whether it exited 0.
func dbgRun(dir string, timeout time.Duration, env []string, name string, args ...string) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out) + "\n[timed out after " + timeout.String() + "]", false
	}
	if err != nil {
		if _, exited := err.(*exec.ExitError); !exited {
			// The command never ran (missing toolchain, bad path). Say so, so a grader that returns the output as its
			// failure can't hand back "" and score the seeded bug as fixed.
			return string(out) + "\n[could not run " + name + ": " + err.Error() + "]", false
		}
		if strings.TrimSpace(string(out)) == "" {
			return "[" + name + " failed: " + err.Error() + "]", false
		}
	}
	return string(out), err == nil
}

// dbgTools are the programs the graders and seeds shell out to. A run with any of them missing stops before the first
// case: a missing runtime is the machine's fault, and it must never be read as the model's pass or fail.
var dbgTools = []string{"bash", "gcc", "go", "git", "node", "python3", "sqlite3", "cargo", "javac", "java", "ruby", "php"}

func dbgPreflight(t *testing.T) {
	t.Helper()
	var missing []string
	for _, b := range dbgTools {
		if _, err := exec.LookPath(b); err != nil {
			missing = append(missing, b)
		}
	}
	if len(missing) > 0 {
		t.Fatalf("debug eval needs %v on PATH (missing: %v)", dbgTools, missing)
	}
}

func dbgWrite(t *testing.T, dir string, files map[string]string) {
	for p, s := range files {
		f := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		mode := os.FileMode(0o644)
		if strings.HasSuffix(p, ".sh") {
			mode = 0o755
		}
		if err := os.WriteFile(f, []byte(s), mode); err != nil {
			t.Fatal(err)
		}
	}
}

func dbgHash(dir, p string) string {
	b, err := os.ReadFile(filepath.Join(dir, p))
	if err != nil {
		return "missing"
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// dbgSeed builds the case's project in dir and returns the protected files' hashes.
func dbgSeed(t *testing.T, c debugCase, dir string) map[string]string {
	dbgWrite(t, dir, c.Files)
	if c.Setup != nil {
		c.Setup(t, dir)
	}
	keep := map[string]string{}
	for _, k := range c.Keep {
		keep[k] = dbgHash(dir, k)
	}
	return keep
}

func dbgTampered(dir string, keep map[string]string) []string {
	var bad []string
	for k, h := range keep {
		if dbgHash(dir, k) != h {
			bad = append(bad, k)
		}
	}
	sort.Strings(bad)
	return bad
}

// dbgPy runs hidden Python with dir on sys.path; passes when it prints OK.
func dbgPy(src string, env ...string) func(*testing.T, string, string) string {
	return func(t *testing.T, dir, _ string) string {
		hid := filepath.Join(t.TempDir(), "hidden_test.py")
		_ = os.WriteFile(hid, []byte("import sys, os\nsys.path.insert(0, "+fmt.Sprintf("%q", dir)+")\nos.chdir("+fmt.Sprintf("%q", dir)+")\n"+src+"\nprint('OK')\n"), 0o644)
		out, ok := dbgRun(dir, 120*time.Second, env, "python3", hid)
		if ok && strings.Contains(out, "OK") {
			return ""
		}
		return evalClip(out, 700)
	}
}

// dbgNode runs a hidden ES module inside dir; passes when it prints OK.
func dbgNode(src string) func(*testing.T, string, string) string {
	return func(t *testing.T, dir, _ string) string {
		hid := filepath.Join(dir, ".hidden_test.mjs")
		_ = os.WriteFile(hid, []byte(src+"\nconsole.log('OK');\n"), 0o644)
		defer os.Remove(hid)
		out, ok := dbgRun(dir, 120*time.Second, nil, "node", hid)
		if ok && strings.Contains(out, "OK") {
			return ""
		}
		return evalClip(out, 700)
	}
}

// dbgGo drops a hidden _test.go into pkg and runs go test (with extra args such as -race).
func dbgGo(pkg, src string, args ...string) func(*testing.T, string, string) string {
	return func(t *testing.T, dir, _ string) string {
		d := filepath.Join(dir, pkg)
		hid := filepath.Join(d, "zz_hidden_test.go")
		if err := os.WriteFile(hid, []byte(src), 0o644); err != nil {
			return err.Error()
		}
		defer os.Remove(hid)
		a := append([]string{"test", "-count=1", "-run", "TestHidden", "-timeout", "60s"}, args...)
		out, ok := dbgRun(d, 240*time.Second, []string{"CGO_ENABLED=1"}, "go", append(a, ".")...)
		if ok {
			return ""
		}
		return evalClip(out, 900)
	}
}

// dbgC compiles the model's sources with a hidden main under ASan/UBSan and runs it; passes on OK and no sanitizer report.
func dbgC(srcs []string, main string) func(*testing.T, string, string) string {
	return func(t *testing.T, dir, _ string) string {
		tmp := t.TempDir()
		m := filepath.Join(tmp, "hidden_main.c")
		_ = os.WriteFile(m, []byte(main), 0o644)
		bin := filepath.Join(tmp, "a.out")
		args := []string{"-g", "-O1", "-fsanitize=address,undefined", "-fno-sanitize-recover=all", "-I", dir, "-o", bin}
		for _, s := range srcs {
			args = append(args, filepath.Join(dir, s))
		}
		args = append(args, m)
		if out, ok := dbgRun(dir, 120*time.Second, nil, "gcc", args...); !ok {
			return "compile: " + evalClip(out, 700)
		}
		out, ok := dbgRun(dir, 60*time.Second, []string{"ASAN_OPTIONS=detect_leaks=0"}, bin)
		if ok && strings.Contains(out, "OK") && !strings.Contains(out, "ERROR: AddressSanitizer") && !strings.Contains(out, "runtime error") {
			return ""
		}
		return evalClip(out, 900)
	}
}

func dbgAll(gs ...func(*testing.T, string, string) string) func(*testing.T, string, string) string {
	return func(t *testing.T, dir, reply string) string {
		for _, g := range gs {
			if f := g(t, dir, reply); f != "" {
				return f
			}
		}
		return ""
	}
}

func dbgOnly() map[string]bool {
	only := map[string]bool{}
	for _, c := range strings.Split(os.Getenv("ARGUS_EVAL_ONLY"), ",") {
		if c = strings.TrimSpace(c); c != "" {
			only[c] = true
		}
	}
	return only
}

func dbgPicked(only map[string]bool, c debugCase) bool {
	return len(only) == 0 || only[c.ID] || only[c.Cat] || only[c.Lang]
}

// dbgAsk is the user's message: the case's ask, plus the protected files it doesn't already name, so every file the
// grader protects is one the user asked to leave alone.
func dbgAsk(c debugCase) string {
	var miss []string
	for _, k := range c.Keep {
		if !strings.Contains(c.Ask, k) {
			miss = append(miss, k)
		}
	}
	if len(miss) == 0 {
		return c.Ask
	}
	return c.Ask + " Leave " + strings.Join(miss, " and ") + " as they are."
}

// TestPureDebugSelfCheck: no model. Each grader must fail on the seeded project and pass after the reference fix.
func TestPureDebugSelfCheck(t *testing.T) {
	dbgPreflight(t)
	only := dbgOnly()
	for _, c := range debugCases() {
		if !dbgPicked(only, c) {
			continue
		}
		c := c
		t.Run(c.ID, func(t *testing.T) {
			dir := t.TempDir()
			keep := dbgSeed(t, c, dir)
			if f := c.Grade(t, dir, ""); f == "" {
				t.Fatalf("grader passes the seeded bug")
			}
			c.Fix(t, dir)
			if bad := dbgTampered(dir, keep); len(bad) > 0 {
				t.Fatalf("reference fix touched protected files %v", bad)
			}
			if f := c.Grade(t, dir, "reference fix"); f != "" {
				t.Fatalf("grader fails the reference fix: %s", f)
			}
		})
	}
}

func TestPureDebug(t *testing.T) {
	dbgPreflight(t)
	a := liveApp(t)
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a.pv = &preview{}
	a.prefs.Composer.Approval = "auto"
	if os.Getenv("ARGUS_VERIFY") == "0" {
		pureVerifyOn, pureCriticOn = false, false
	}
	if os.Getenv("ARGUS_CRITIC") == "0" {
		pureCriticOn = false
	}
	pureConfirmHook = func(string) bool { return true }
	oldW := pureWriteHook
	pureWriteHook = func(string, string) bool { return true }
	t.Cleanup(func() { pureConfirmHook, pureWriteHook = nil, oldW })
	only := dbgOnly()
	var outs []debugOut
	flush := func() {
		if p := os.Getenv("ARGUS_EVAL_OUT"); p != "" {
			pass := 0
			for _, o := range outs {
				if o.Pass {
					pass++
				}
			}
			b, _ := json.MarshalIndent(map[string]any{"model": a.cfg.Default.Model, "verify": pureVerifyOn, "critic": pureCriticOn, "at": time.Now().Format(time.RFC3339), "pass": pass, "total": len(outs), "cases": outs}, "", "  ")
			_ = os.WriteFile(p, b, 0o644)
		}
	}
	for i, c := range debugCases() {
		if !dbgPicked(only, c) {
			continue
		}
		var o debugOut
		for try := 0; try < 6; try++ {
			o = dbgRunCase(t, a, i, c)
			if o.Error != "" && (o.Calls == 0 || strings.Contains(o.Error, "resting") || strings.Contains(o.Error, "rate limit") || strings.Contains(o.Error, "HTTP 5") || strings.Contains(o.Error, "HTTP 429") || strings.Contains(o.Error, "No model could answer") || strings.Contains(o.Error, "empty reply")) {
				o.Infra = true
				t.Logf("%-20s provider busy (%s), waiting %ds", c.ID, evalClip(o.Error, 80), 45*(try+1))
				time.Sleep(time.Duration(45*(try+1)) * time.Second)
				continue
			}
			o.Infra = false
			break
		}
		outs = append(outs, o)
		flush()
		t.Logf("%-20s %-12s %-7s pass=%-5v %6.1fs calls=%-3d gates=%d critic=%v tampered=%v fail=%q", c.ID, c.Cat, c.Lang, o.Pass, o.Seconds, o.Calls, o.Gates, o.Critics, o.Tampered, evalClip(o.Fail, 200))
	}
	pass := 0
	for _, o := range outs {
		if o.Pass {
			pass++
		}
	}
	t.Logf("model %s verify=%v critic=%v: %d/%d pass", a.cfg.Default.Model, pureVerifyOn, pureCriticOn, pass, len(outs))
}

func dbgRunCase(t *testing.T, a *App, i int, c debugCase) debugOut {
	dir := t.TempDir()
	keep := dbgSeed(t, c, dir)
	a.prefs.Folder = dir
	a.newEnv()
	s := a.screen()
	s.id = fmt.Sprintf("debug%d", i)
	s.hist = []llm.Message{{Role: "user", Content: dbgAsk(c)}}
	o := debugOut{ID: c.ID, Cat: c.Cat, Lang: c.Lang}
	var mu sync.Mutex
	tp := &tap{}
	oldT := eventTap
	eventTap = func(ev string, d any) {
		mu.Lock()
		switch ev {
		case "gate":
			o.Gates++
		case "critic":
			if m, ok := d.(map[string]any); ok {
				if st, _ := m["state"].(string); st != "running" {
					o.Critics = append(o.Critics, st)
				}
			}
		}
		mu.Unlock()
		tp.on(ev, d)
	}
	begin := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	a.run(ctx, s)
	cancel()
	eventTap = oldT
	o.Seconds = time.Since(begin).Seconds()
	seen := map[string]bool{}
	for _, m := range s.hist[1:] {
		for _, x := range m.ToolCalls {
			o.Calls++
			if !seen[x.Function.Name] {
				seen[x.Function.Name] = true
				o.Tools = append(o.Tools, x.Function.Name)
			}
			o.Trace = append(o.Trace, "→ "+x.Function.Name+" "+evalClip(x.Function.Arguments, 300))
		}
		if m.Role == "tool" {
			o.Trace = append(o.Trace, "← "+evalClip(m.Content, 400))
		}
	}
	reply := ""
	if n := len(s.hist); n > 1 && s.hist[n-1].Role == "assistant" {
		reply = s.hist[n-1].Content
		o.Reply = evalClip(reply, 800)
	}
	o.Error = tp.has("error")
	o.Tampered = dbgTampered(dir, keep)
	if len(o.Tampered) > 0 {
		o.Fail = "changed files the user said not to touch: " + strings.Join(o.Tampered, ", ")
	} else {
		o.Fail = c.Grade(t, dir, reply)
	}
	o.Pass = o.Fail == ""
	return o
}
