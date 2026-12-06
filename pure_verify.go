package main

// Unreleased (the owner, 6 Dec 2026): the verify gate. "After the model writes the file, the tool must remind it to run
// appropriate tests based on the language for syntax errors, logic errors, to check if the code meets a certain
// standard, and does what was asked … the agent is not allowed to leave editing the file until everything is green.
// The app locks it there until the code is complete and tested at least once." The aim: physics that is right, 3D code
// that is right, from models that aren't frontier ones.
//
// Three layers, each a fact the model gets back, and one lock the app keeps:
//
//  1. Syntax, by the app, right after every write: the file goes through the checker for its language (py_compile,
//     node --check, gofmt -e, bash -n, gcc -fsyntax-only, JSON, the inline scripts of an HTML page …). The result is
//     part of the write's own result, so a broken file is known before anything else happens. Unfinished markers
//     (TODO, "implement this", a bare pass, …) are listed the same way.
//  2. A test, by the model: a run_shell or run_code that exits 0 after the file's last change and covers it (names
//     it, imports it, or is a test/build runner in its folder) marks it tested. One that fails keeps it red, with its
//     output.
//  3. The critic, by the app: once every changed file is green, one model call with no tools reads the request, the
//     files and the checks that ran, and lists concrete defects (wrong physics, wrong 3D math, a requirement missed,
//     a stub). Defects send the files back to red. At most pureCriticRounds rounds a turn.
//
// The lock: a reply with no tool call while any changed code file is red is not the answer. It leaves the screen, and
// the model gets one "[Argus check]" line naming each red file and why, then goes on. The lock lifts when every file is
// green, or at the turn's own limits (steps, the time budget, Stop): then the reply stands and the done event carries
// "unverified", so the screen says which files never passed. A lock that can never lift is worse than none.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

var (
	pureVerifyOn = true // the gate and the syntax checks
	pureCriticOn = true // the critic call once files are green
)

const (
	pureGateRounds   = 8  // "[Argus check]" lines a turn at most; past them the reply stands, marked unverified
	pureCriticRounds = 2  // critic calls a turn at most
	pureSyntaxSecs   = 30 // a syntax check's time limit
	pureCriticChars  = 60000
)

// gateMarker opens every line the gate adds to the history; the lines leave the history when the turn ends.
var gateMarker = "[" + brand.NAME + " check, not from the user]"

// vfile is one code file the turn changed.
type vfile struct {
	full, shown, lang string
	ver               int    // writes so far
	syntaxOK          bool   // the app's syntax check passed on the current version (true when no checker exists)
	syntaxOut         string // its output when it failed
	syntaxBy          string // the command that checked it ("" = no checker)
	stubs             []string
	testedVer         int    // the version a passing test last covered (0 = never)
	failOut           string // the last covering test that failed, on the current version
	failCmd           string
	criticIssues      []criticIssue
}

func (f *vfile) green() bool {
	return f.syntaxOK && len(f.stubs) == 0 && f.testedVer == f.ver && len(f.criticIssues) == 0
}

type criticIssue struct {
	File    string `json:"file"`
	Line    int    `json:"line,omitempty"`
	Problem string `json:"problem"`
	Fix     string `json:"fix,omitempty"`
}

// verifyGate is one turn's state.
type verifyGate struct {
	a       *App
	s       *session
	request string
	// env, cfg and emit are where the gate's files, critic model and events live: the chat's, or a background
	// verifier agent's (pure_handoff.go).
	env  func() *tools.Env
	cfg  func() *config.Config
	emit func(ev string, d any)

	mu      sync.Mutex
	files   map[string]*vfile
	order   []string
	rounds  int
	critics int
	critOK  map[string]int // file → version the critic passed
	pasted  bool           // the pasted-code nudge went out this turn
	ran     []string       // checks that ran this turn, for the critic: "exit 0 · go test ./..."
}

func newVerifyGate(a *App, s *session, request string) *verifyGate {
	return &verifyGate{a: a, s: s, request: request, files: map[string]*vfile{}, critOK: map[string]int{},
		env:  func() *tools.Env { return a.tenv(s) },
		cfg:  func() *config.Config { return a.turnCfg(s) },
		emit: func(ev string, d any) { a.temit(s, ev, d) },
	}
}

// ---------------- languages ----------------

var langByExt = map[string]string{
	".go": "Go", ".py": "Python", ".js": "JavaScript", ".mjs": "JavaScript", ".cjs": "JavaScript", ".jsx": "JavaScript",
	".ts": "TypeScript", ".tsx": "TypeScript", ".sh": "Shell", ".bash": "Shell", ".json": "JSON", ".rs": "Rust",
	".c": "C", ".h": "C", ".cc": "C++", ".cpp": "C++", ".cxx": "C++", ".hpp": "C++", ".java": "Java", ".kt": "Kotlin",
	".rb": "Ruby", ".php": "PHP", ".lua": "Lua", ".cs": "C#", ".swift": "Swift", ".html": "HTML", ".htm": "HTML",
	".glsl": "GLSL", ".vert": "GLSL", ".frag": "GLSL", ".wgsl": "WGSL", ".scad": "OpenSCAD", ".dart": "Dart",
	".r": "R", ".jl": "Julia", ".zig": "Zig", ".ps1": "PowerShell", ".sql": "SQL",
}

// codeLang is the language of a file the gate watches ("" = not code: notes, CSS, data, images).
func codeLang(path string) string {
	return langByExt[strings.ToLower(filepath.Ext(path))]
}

// checksFor names the checks that fit a language, for the gate's line.
func checksFor(lang string) string {
	switch lang {
	case "Go":
		return "go vet ./..., go build ./..., go test ./... (add a _test.go with table cases for the logic)"
	case "Python":
		return "python -m py_compile, pytest (or a test script with asserts on known values), running the script on a short case"
	case "JavaScript":
		return "node --check, node --test or npm test, running it on a short case with asserts"
	case "TypeScript":
		return "tsc --noEmit, the project's test runner (npm test, vitest, jest)"
	case "Rust":
		return "cargo check, cargo test"
	case "C", "C++":
		return "compile with -Wall -Wextra, run a test binary with asserts"
	case "HTML":
		return "node --check on its scripts, opening it in the browser tool and reading the console, or a headless test that loads it"
	case "Shell":
		return "bash -n, shellcheck if installed, a dry run"
	case "JSON":
		return "parsing it"
	case "SQL":
		return "running it in sqlite3 (or the target database) on a few sample rows whose answer you know"
	}
	return "compiling or running it with a test case"
}

// ---------------- after each call ----------------

var vgExitLine = regexp.MustCompile(`(?m)^exit (-?\d+)\b`)

// testRunner is a command that runs a folder's tests or builds it (covers every changed file under its folder).
var testRunner = regexp.MustCompile(`(?i)(^|[\s;&|(])(go (test|vet|build|run)|pytest|python3? -m (pytest|unittest|py_compile|compileall)|npm (test|run (test|build|check|lint))|npx (tsc|vitest|jest|mocha|eslint)|yarn (test|build)|pnpm (test|build)|node --test|deno (test|check)|bun test|cargo (test|check|build|clippy|run)|make( test| check|$|\s)|ctest|mvn (test|verify)|gradle(w)? test|tsc\b|jest\b|vitest\b|mocha\b|shellcheck|ruff|mypy|flake8|pylint|eslint)`)

// after reads one call and its result. A write gets the syntax check and the gate's status line appended; a command
// that ran may mark files tested. It returns the result the model sees.
func (g *verifyGate) after(ctx context.Context, c llm.ToolCall, res string) string {
	if g == nil || !pureVerifyOn || pureNotRun(res) {
		return res
	}
	name := c.Function.Name
	switch {
	case isPureWrite(name):
		if !strings.HasPrefix(res, "Wrote ") && !strings.HasPrefix(res, "Edited ") {
			return res
		}
		return g.afterWrite(ctx, c, res)
	case name == pureShellName || name == pureCodeName:
		g.afterRun(c, res)
	case name == pureBOpenName:
		g.afterOpen(c, res)
	}
	return res
}

func (g *verifyGate) afterWrite(ctx context.Context, c llm.ToolCall, res string) string {
	m := parseArgsMap(c.Function.Arguments)
	p, _ := m["path"].(string)
	env := *g.env()
	full, ok := env.LocalPath(p)
	if !ok {
		return res
	}
	lang := codeLang(full)
	if lang == "" {
		return res
	}
	g.mu.Lock()
	f := g.files[full]
	if f == nil {
		f = &vfile{full: full, shown: pureShown(&env, full), lang: lang}
		g.files[full] = f
		g.order = append(g.order, full)
	}
	f.ver++
	f.failOut, f.failCmd, f.criticIssues = "", "", nil
	g.mu.Unlock()

	by, out, okSyntax := syntaxCheck(ctx, full, lang)
	body, _ := os.ReadFile(full)
	stubs := findStubs(string(body), lang)

	g.mu.Lock()
	f.syntaxBy, f.syntaxOut, f.syntaxOK, f.stubs = by, out, okSyntax, stubs
	line := g.statusLocked(f)
	g.mu.Unlock()
	return strings.TrimRight(res, "\n") + "\n" + line
}

// statusLocked is the write result's added lines: the syntax check, unfinished markers, what is left.
func (g *verifyGate) statusLocked(f *vfile) string {
	var w strings.Builder
	switch {
	case f.syntaxBy == "":
		w.WriteString("Syntax: no checker for " + f.lang + " on this computer.")
	case f.syntaxOK:
		w.WriteString("Syntax (" + f.syntaxBy + "): passed.")
	default:
		w.WriteString("Syntax (" + f.syntaxBy + "): failed:\n" + vgClip(f.syntaxOut, 1500))
	}
	if len(f.stubs) > 0 {
		w.WriteString("\nUnfinished: " + strings.Join(f.stubs, "; ") + ".")
	}
	w.WriteString("\nTested: not yet on this version. Checks that fit " + f.lang + ": " + checksFor(f.lang) + ". ")
	w.WriteString("The turn ends once every changed file has passed a test run after its last change.")
	return w.String()
}

func (g *verifyGate) afterRun(c llm.ToolCall, res string) {
	m := parseArgsMap(c.Function.Arguments)
	text := ""
	if c.Function.Name == pureShellName {
		text = pureCommand(c.Function.Arguments)
	} else {
		if s, ok := rawStr(m, []string{"code", "source", "script", "program"}); ok {
			text = s
		}
	}
	mm := vgExitLine.FindStringSubmatch(res)
	if mm == nil {
		return // a job that keeps running, or a result with no exit code: not a check
	}
	code, _ := strconv.Atoi(mm[1])
	cwd := ""
	if e := g.env(); e != nil && e.Shell != nil {
		cwd = e.Shell.Cwd()
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ran = append(g.ran, fmt.Sprintf("exit %d · %s", code, vgClip(vgOneLine(text), 160)))
	runner := c.Function.Name == pureShellName && testRunner.MatchString(text)
	for _, full := range g.order {
		f := g.files[full]
		if !covers(text, full, cwd, runner) {
			continue
		}
		if code == 0 {
			if f.syntaxOK {
				f.testedVer = f.ver
				f.failOut, f.failCmd = "", ""
			}
		} else {
			f.failOut, f.failCmd = vgClip(res, 1500), vgClip(vgOneLine(text), 160)
			if f.testedVer == f.ver {
				f.testedVer = 0
			}
		}
	}
}

// afterOpen: an HTML page opened in the browser tool counts as its test when the open didn't fail.
func (g *verifyGate) afterOpen(c llm.ToolCall, res string) {
	m := parseArgsMap(c.Function.Arguments)
	u, _ := m["url"].(string)
	if u == "" {
		return
	}
	low := strings.ToLower(res)
	failed := strings.Contains(low, "error") || strings.Contains(low, "not found") || strings.Contains(low, "couldn't")
	g.mu.Lock()
	defer g.mu.Unlock()
	for _, full := range g.order {
		f := g.files[full]
		if f.lang != "HTML" || !strings.Contains(filepath.ToSlash(u), filepath.ToSlash(filepath.Base(full))) {
			continue
		}
		if !failed && f.syntaxOK {
			f.testedVer = f.ver
		} else if failed {
			f.failOut, f.failCmd = vgClip(res, 800), "browser_open "+u
		}
	}
}

// covers is whether a command (or a snippet's code) exercises a file: it names the file or imports its module, or it
// is a test/build runner run from a folder that holds the file.
func covers(text, full, cwd string, runner bool) bool {
	base := filepath.Base(full)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if strings.Contains(text, base) {
		return true
	}
	if len(stem) >= 3 {
		imp := regexp.MustCompile(`(?m)(\bimport\s+` + regexp.QuoteMeta(stem) + `\b|\bfrom\s+\.?` + regexp.QuoteMeta(stem) + `\s+import\b|require\(\s*['"]\./` + regexp.QuoteMeta(stem) + `|from\s+['"]\./` + regexp.QuoteMeta(stem) + `)`)
		if imp.MatchString(text) {
			return true
		}
	}
	if runner && cwd != "" {
		dir := filepath.Dir(full)
		if r, err := filepath.Rel(cwd, dir); err == nil && !strings.HasPrefix(r, "..") {
			return true // the file sits in the folder the runner ran in, or under it
		}
		if r, err := filepath.Rel(dir, cwd); err == nil && !strings.HasPrefix(r, "..") && strings.Count(r, string(os.PathSeparator)) <= 2 {
			return true // the runner ran a little below the file's folder (go test ./... from a module's subfolder)
		}
	}
	return false
}

// ---------------- the lock ----------------

// red is the files that aren't green, in the order they were first written.
func (g *verifyGate) redLocked() []*vfile {
	var out []*vfile
	for _, full := range g.order {
		if f := g.files[full]; !f.green() {
			out = append(out, f)
		}
	}
	return out
}

// Unverified is what the done event carries when a turn ends with files still red.
func (g *verifyGate) Unverified() []map[string]any {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []map[string]any
	for _, f := range g.redLocked() {
		out = append(out, map[string]any{"path": f.shown, "why": f.why()})
	}
	return out
}

// mark puts the per-file state on a done event: "verify" for every changed code file, "unverified" for those that
// never went green.
func (g *verifyGate) mark(done map[string]any) {
	if v := g.Summary(); len(v) > 0 {
		done["verify"] = v
	}
	if u := g.Unverified(); len(u) > 0 {
		done["unverified"] = u
	}
}

// Summary is the done event's per-file state: path, language, green, why not.
func (g *verifyGate) Summary() []map[string]any {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []map[string]any
	for _, full := range g.order {
		f := g.files[full]
		it := map[string]any{"path": f.shown, "lang": f.lang, "green": f.green()}
		if !f.green() {
			it["why"] = f.why()
		}
		out = append(out, it)
	}
	return out
}

func (f *vfile) why() string {
	switch {
	case !f.syntaxOK:
		return "syntax check failed (" + f.syntaxBy + ")"
	case len(f.stubs) > 0:
		return "unfinished: " + strings.Join(f.stubs, "; ")
	case f.failOut != "":
		return "last test failed: " + f.failCmd
	case f.testedVer != f.ver:
		return "not tested since its last change"
	case len(f.criticIssues) > 0:
		return fmt.Sprintf("%d review issue%s open", len(f.criticIssues), plural(len(f.criticIssues)))
	}
	return ""
}

// block decides whether a reply with no tool call may be the answer. It returns the line for the model when the turn
// must go on ("" = the reply stands). canGo is false at the turn's limits (the wrap-up step, a stopped turn): then
// nothing blocks.
func (g *verifyGate) block(ctx context.Context, canGo bool, reply string) string {
	if g == nil || !pureVerifyOn || !canGo || ctx.Err() != nil {
		return ""
	}
	g.mu.Lock()
	if len(g.order) == 0 && !g.pasted {
		// The coding eval (6 Dec 2026): asked to "write csvsum.sh", the model pasted the script into the reply and
		// wrote nothing, so no check ever ran. Code the user asked to have in a named file goes in that file.
		if miss := g.pastedLocked(reply); len(miss) > 0 {
			g.pasted = true
			g.rounds++
			g.mu.Unlock()
			return gateMarker + " Not finished: the request asks for " + strings.Join(miss, ", ") + ", but the reply pastes code instead of writing " + map[bool]string{true: "it", false: "them"}[len(miss) == 1] + ", so it wasn't shown. Write each file with the write tool, then run the checks that fit (the app holds the reply until a check passes)."
		}
	}
	if len(g.order) == 0 || g.rounds >= pureGateRounds {
		g.mu.Unlock()
		return ""
	}
	red := g.redLocked()
	if len(red) > 0 {
		g.rounds++
		line := gateLine(red)
		g.mu.Unlock()
		return line
	}
	critic := pureCriticOn && g.critics < pureCriticRounds && g.needsCriticLocked()
	g.mu.Unlock()
	if !critic {
		return ""
	}
	issues, ran := g.runCritic(ctx)
	if !ran || len(issues) == 0 {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rounds++
	return g.applyCriticLocked(issues)
}

func (g *verifyGate) needsCriticLocked() bool {
	for _, full := range g.order {
		if g.critOK[full] != g.files[full].ver {
			return true
		}
	}
	return false
}

func gateLine(red []*vfile) string {
	var w strings.Builder
	w.WriteString(gateMarker + " Not finished: ")
	if len(red) == 1 {
		w.WriteString("this changed file has")
	} else {
		w.WriteString(fmt.Sprintf("these %d changed files have", len(red)))
	}
	w.WriteString(" no passing check since its last change, so the reply wasn't shown.\n")
	for _, f := range red {
		w.WriteString("- " + f.shown + " (" + f.lang + "): " + f.why())
		switch {
		case !f.syntaxOK:
			w.WriteString("\n  " + strings.ReplaceAll(vgClip(f.syntaxOut, 800), "\n", "\n  "))
		case f.failOut != "":
			w.WriteString("\n  " + strings.ReplaceAll(vgClip(f.failOut, 800), "\n", "\n  "))
		case len(f.criticIssues) > 0:
			for _, is := range f.criticIssues {
				w.WriteString("\n  • " + is.String())
			}
		}
		w.WriteString("\n  Checks that fit: " + checksFor(f.lang) + ".\n")
	}
	w.WriteString("Fix what failed, run a check that exercises each file (syntax, a test with known expected values, and the behaviour that was asked for), and answer once every file passes.")
	return w.String()
}

func (is criticIssue) String() string {
	s := is.Problem
	if is.Line > 0 {
		s = fmt.Sprintf("line %d: %s", is.Line, s)
	}
	if is.Fix != "" {
		s += " (fix: " + is.Fix + ")"
	}
	return s
}

// ---------------- the critic ----------------

// criticSystem is the reviewer's brief. Unlike the chat's own system line it is an instruction: the critic is a
// separate call whose only job is to judge, and the chat model never sees this text.
const criticSystem = `You review code an assistant just wrote for a user. Judge it only against the user's request and what the code is plainly meant to do. Be strict about correctness and silent about style.

Look for, in this order:
1. The request: every behaviour asked for is implemented and reachable; nothing is a stub, placeholder, TODO or fake output.
2. Logic: off-by-one, wrong conditions, unhandled edge cases that the request implies, state that never updates, results that cannot be right.
3. Physics and numerics (when the code simulates anything): consistent SI units; gravity sign and magnitude (9.81 m/s^2 down); a stable integrator for the job (semi-implicit Euler or Verlet over explicit Euler for springs and orbits); a fixed or clamped timestep, not raw frame time; energy and momentum behave as they should (elastic collisions conserve them, damping only removes energy); collision detection and response (penetration correction, restitution, mass-weighted impulses); no division by zero at contact.
4. 3D and geometry (when it has any): coordinate handedness and up-axis used consistently; radians vs degrees; matrix multiplication order (projection*view*model) and row vs column major; quaternions normalised; normals unit length and pointing outward; winding order matching culling; camera aspect updated on resize; transforms applied in the intended space.
5. Robustness: inputs the request implies, errors surfaced instead of swallowed, resources released.
6. Bug fixes (when the user reported a crash, an error, a log or wrong output): the root cause is fixed, not hidden (no blanket except/catch, no returning a constant, no deleting the code path); every case the user listed is handled; type checks are exact: in JSON and Python a boolean is not a number (isinstance(True, int) is true, so check bool first), a numeric string is not a number, null is not zero; the normal case still gives the same result as before; files the user said not to touch (logs, tests, data) were not edited.

Only report a problem you can point to in the code. Do not report missing features nobody asked for, naming, formatting or comments.

Answer with JSON only, no prose and no code fence:
{"verdict":"pass"|"fail","issues":[{"file":"path as given","line":123,"problem":"what is wrong and why it matters","fix":"the concrete change"}]}
Use "pass" with an empty list when nothing real is wrong.`

// criticHook replaces the critic's model call in tests (nil = completeTurn).
var criticHook func(msgs []llm.Message) (string, error)

// runCritic asks the reviewer about every changed file. ran is false when the call failed (the turn then goes on as
// if the critic had passed: a broken reviewer must not lock a turn).
func (g *verifyGate) runCritic(ctx context.Context) (issues []criticIssue, ran bool) {
	g.mu.Lock()
	g.critics++
	round := g.critics
	type fv struct {
		full, shown string
		ver         int
	}
	var fs []fv
	for _, full := range g.order {
		f := g.files[full]
		fs = append(fs, fv{full, f.shown, f.ver})
	}
	ranLines := append([]string(nil), g.ran...)
	g.mu.Unlock()

	g.emit("critic", map[string]any{"state": "running", "round": round})
	var w strings.Builder
	w.WriteString("The user's request:\n" + vgClip(g.request, 4000) + "\n\nFiles written (line numbers added):\n")
	left := pureCriticChars
	for _, f := range fs {
		b, err := os.ReadFile(f.full)
		if err != nil {
			continue
		}
		body := vgNumbered(string(b))
		if len(body) > left {
			body = body[:max(0, left)] + "\n… (cut)"
		}
		left -= len(body)
		w.WriteString("\n=== " + f.shown + " ===\n" + body + "\n")
		if left <= 0 {
			break
		}
	}
	if len(ranLines) > 0 {
		w.WriteString("\nChecks that ran this turn (exit code · command):\n")
		for _, l := range ranLines[max(0, len(ranLines)-12):] {
			w.WriteString("- " + l + "\n")
		}
	}
	msgs := []llm.Message{{Role: "system", Content: criticSystem}, {Role: "user", Content: w.String()}}
	var out string
	var err error
	if criticHook != nil {
		out, err = criticHook(msgs)
	} else {
		cctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		var r *llm.Result
		r, err = completeTurn(cctx, g.cfg(), msgs, nil, llm.Opts{})
		cancel()
		if r != nil {
			out = r.Text
		}
	}
	if err != nil || strings.TrimSpace(out) == "" {
		g.emit("critic", map[string]any{"state": "skipped", "round": round})
		return nil, false
	}
	verdict, issues, ok := parseCritic(out)
	if !ok {
		g.emit("critic", map[string]any{"state": "skipped", "round": round})
		return nil, false
	}
	g.mu.Lock()
	if verdict == "pass" || len(issues) == 0 {
		for _, f := range fs {
			g.critOK[f.full] = f.ver
		}
		g.mu.Unlock()
		g.emit("critic", map[string]any{"state": "pass", "round": round})
		return nil, true
	}
	g.mu.Unlock()
	g.emit("critic", map[string]any{"state": "fail", "round": round, "issues": issues})
	return issues, true
}

// applyCriticLocked hangs each issue on its file (sending it back to red) and returns the gate line.
func (g *verifyGate) applyCriticLocked(issues []criticIssue) string {
	byShown := map[string]*vfile{}
	for _, full := range g.order {
		f := g.files[full]
		byShown[filepath.ToSlash(f.shown)] = f
		byShown[filepath.Base(f.full)] = f
	}
	var red []*vfile
	seen := map[*vfile]bool{}
	for _, is := range issues {
		f := byShown[filepath.ToSlash(strings.TrimSpace(is.File))]
		if f == nil {
			f = byShown[filepath.Base(strings.TrimSpace(is.File))]
		}
		if f == nil && len(g.order) > 0 {
			f = g.files[g.order[len(g.order)-1]]
		}
		f.criticIssues = append(f.criticIssues, is)
		if !seen[f] {
			seen[f] = true
			red = append(red, f)
		}
	}
	line := gateLine(red)
	return strings.Replace(line, "no passing check since its last change", "open problems from a review of the code", 1)
}

var fenceStrip = regexp.MustCompile("(?s)^\\s*```(?:json)?\\s*(.*?)\\s*```\\s*$")

// parseCritic reads the reviewer's JSON, forgiving a code fence or prose around the object.
func parseCritic(out string) (verdict string, issues []criticIssue, ok bool) {
	s := strings.TrimSpace(out)
	if m := fenceStrip.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		s = s[i : j+1]
	}
	var v struct {
		Verdict string        `json:"verdict"`
		Issues  []criticIssue `json:"issues"`
	}
	if json.Unmarshal([]byte(s), &v) != nil {
		return "", nil, false
	}
	v.Verdict = strings.ToLower(strings.TrimSpace(v.Verdict))
	var keep []criticIssue
	for _, is := range v.Issues {
		if strings.TrimSpace(is.Problem) != "" {
			keep = append(keep, is)
		}
	}
	if len(keep) > 8 {
		keep = keep[:8]
	}
	if v.Verdict != "pass" && v.Verdict != "fail" {
		if len(keep) > 0 {
			v.Verdict = "fail"
		} else {
			v.Verdict = "pass"
		}
	}
	return v.Verdict, keep, true
}

// ---------------- syntax checks ----------------

// syntaxHook replaces the checker in tests (nil = the real one).
var syntaxHook func(full, lang string) (by, out string, ok bool)

// syntaxCheck runs the checker for a file's language. by is the command ("" = none available, which counts as ok).
func syntaxCheck(ctx context.Context, full, lang string) (by, out string, ok bool) {
	if syntaxHook != nil {
		return syntaxHook(full, lang)
	}
	dir := filepath.Dir(full)
	run := func(label string, name string, args ...string) (string, string, bool) {
		bin, err := exec.LookPath(name)
		if err != nil {
			return "", "", true
		}
		cctx, cancel := context.WithTimeout(ctx, pureSyntaxSecs*time.Second)
		defer cancel()
		cmd := hidecmd.Hide(exec.CommandContext(cctx, bin, args...))
		cmd.Dir = dir
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		err = cmd.Run()
		o := strings.TrimSpace(buf.String())
		if cctx.Err() == context.DeadlineExceeded {
			return label, "", true // too slow to tell: the test run decides
		}
		if err != nil {
			if o == "" {
				o = err.Error()
			}
			return label, o, false
		}
		return label, "", true
	}
	first := func(names ...string) string {
		for _, n := range names {
			if _, err := exec.LookPath(n); err == nil {
				return n
			}
		}
		return ""
	}
	switch lang {
	case "Python":
		if py := first("python3", "python", "py"); py != "" {
			return run("py_compile", py, "-m", "py_compile", full)
		}
	case "JavaScript":
		if strings.HasSuffix(strings.ToLower(full), ".jsx") {
			return "", "", true
		}
		return run("node --check", "node", "--check", full)
	case "Go":
		by, out, ok := run("gofmt -e", "gofmt", "-e", "-l", full)
		return by, out, ok
	case "Shell":
		return run("bash -n", "bash", "-n", full)
	case "C":
		if cc := first("cc", "gcc", "clang"); cc != "" {
			return run(cc+" -fsyntax-only", cc, "-fsyntax-only", full)
		}
	case "C++":
		if cc := first("c++", "g++", "clang++"); cc != "" {
			return run(cc+" -fsyntax-only", cc, "-fsyntax-only", "-std=c++17", full)
		}
	case "Ruby":
		return run("ruby -c", "ruby", "-c", full)
	case "PHP":
		return run("php -l", "php", "-l", full)
	case "JSON":
		b, err := os.ReadFile(full)
		if err != nil {
			return "", "", true
		}
		if !json.Valid(b) {
			var v any
			e := json.Unmarshal(b, &v)
			return "JSON parse", e.Error(), false
		}
		return "JSON parse", "", true
	case "HTML":
		return htmlScriptCheck(ctx, full)
	}
	return "", "", true
}

var scriptTag = regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)

// htmlScriptCheck runs node --check over each inline script of a page (modules as .mjs). No node: no checker.
func htmlScriptCheck(ctx context.Context, full string) (string, string, bool) {
	node, err := exec.LookPath("node")
	if err != nil {
		return "", "", true
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return "", "", true
	}
	ms := scriptTag.FindAllStringSubmatch(string(b), -1)
	if len(ms) == 0 {
		return "", "", true
	}
	tmp, err := os.MkdirTemp("", "argus-html-check-")
	if err != nil {
		return "", "", true
	}
	defer os.RemoveAll(tmp)
	var fails []string
	checked := 0
	for i, m := range ms {
		attrs, code := strings.ToLower(m[1]), m[2]
		if strings.Contains(attrs, "src=") || strings.TrimSpace(code) == "" {
			continue
		}
		if strings.Contains(attrs, "type=") && !strings.Contains(attrs, "module") && !strings.Contains(attrs, "javascript") {
			continue // importmap, JSON, shaders in script tags
		}
		ext := ".js"
		if strings.Contains(attrs, "module") {
			ext = ".mjs"
		}
		p := filepath.Join(tmp, fmt.Sprintf("script%d%s", i+1, ext))
		if os.WriteFile(p, []byte(code), 0o600) != nil {
			continue
		}
		checked++
		cctx, cancel := context.WithTimeout(ctx, pureSyntaxSecs*time.Second)
		cmd := hidecmd.Hide(exec.CommandContext(cctx, node, "--check", p))
		var buf bytes.Buffer
		cmd.Stdout, cmd.Stderr = &buf, &buf
		if cmd.Run() != nil && cctx.Err() == nil {
			fails = append(fails, fmt.Sprintf("<script> #%d:\n%s", i+1, strings.ReplaceAll(strings.TrimSpace(buf.String()), p, "script")))
		}
		cancel()
	}
	if checked == 0 {
		return "", "", true
	}
	if len(fails) > 0 {
		return "node --check on inline scripts", strings.Join(fails, "\n"), false
	}
	return "node --check on inline scripts", "", true
}

// ---------------- unfinished markers ----------------

var stubRes = []struct {
	re   *regexp.Regexp
	what string
}{
	{regexp.MustCompile(`(?im)^\s*(//|#|/\*|\*|--)\s*(TODO|FIXME|XXX)\b`), "a TODO/FIXME comment"},
	{regexp.MustCompile(`(?i)\b(implement (this|me|here)|your code here|add (your )?(logic|code) here|placeholder (code|logic|implementation)|rest of (the )?(code|implementation)|\.\.\. ?existing code ?\.\.\.)\b`), "placeholder text"},
	{regexp.MustCompile(`(?m)raise NotImplementedError|throw new Error\(\s*['"]not implemented|panic\(\s*"(TODO|not implemented|unimplemented)|unimplemented!\(\)|todo!\(\)`), "a not-implemented stub"},
}

// pyBarePass is a Python def whose whole body is pass or ... .
var pyBarePass = regexp.MustCompile(`(?m)^[ \t]*def [A-Za-z_]\w*\([^)]*\)[^:\n]*:[ \t]*(\n[ \t]*("""[^"]*"""|'''[^']*'''))?\n[ \t]*(pass|\.\.\.)[ \t]*$`)

func findStubs(body, lang string) []string {
	var out []string
	for _, s := range stubRes {
		if loc := s.re.FindStringIndex(body); loc != nil {
			out = append(out, fmt.Sprintf("%s at line %d", s.what, strings.Count(body[:loc[0]], "\n")+1))
		}
	}
	if lang == "Python" {
		if loc := pyBarePass.FindStringIndex(body); loc != nil {
			out = append(out, fmt.Sprintf("an empty function at line %d", strings.Count(body[:loc[0]], "\n")+1))
		}
	}
	sort.Strings(out)
	return out
}

// ---------------- history ----------------

// dropGateLines takes the gate's lines out of a history when the turn ends: each "[Argus check]" user line and the
// reply it held back. What the model did after them (calls, results, the answer) stays.
func dropGateLines(h []llm.Message) []llm.Message {
	out := h[:0:0]
	for i := 0; i < len(h); i++ {
		m := h[i]
		if m.Role == "assistant" && len(m.ToolCalls) == 0 && i+1 < len(h) && h[i+1].Role == "user" && strings.HasPrefix(h[i+1].Content, gateMarker) {
			i++ // the held reply and its check
			continue
		}
		if m.Role == "user" && strings.HasPrefix(m.Content, gateMarker) {
			continue
		}
		out = append(out, m)
	}
	return out
}

// ---------------- small helpers ----------------

func vgClip(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

func vgOneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

func vgNumbered(s string) string {
	ls := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	var w strings.Builder
	for i, l := range ls {
		fmt.Fprintf(&w, "%4d  %s\n", i+1, l)
	}
	return w.String()
}

// requestFile is a file name with a code extension in the user's words ("Write csvsum.sh", "ring/ring.go").
var requestFile = regexp.MustCompile(`[A-Za-z0-9_\-./]+\.[A-Za-z0-9]{1,5}\b`)

// pastedLocked names the code files the request asks for that don't exist yet, when the reply carries a fenced code
// block (the model answered with the code instead of writing it). Nil otherwise.
func (g *verifyGate) pastedLocked(reply string) []string {
	if !strings.Contains(reply, "```") {
		return nil
	}
	env := *g.env()
	seen := map[string]bool{}
	var miss []string
	for _, f := range requestFile.FindAllString(g.request, -1) {
		f = strings.TrimRight(f, ".")
		if codeLang(f) == "" || seen[f] || strings.Contains(f, "://") {
			continue
		}
		seen[f] = true
		full, ok := env.LocalPath(f)
		if !ok {
			continue
		}
		if _, err := os.Stat(full); err == nil {
			continue
		}
		miss = append(miss, f)
	}
	return miss
}
