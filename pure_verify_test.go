package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// ---------------- streaming ----------------

func TestPartialJSONString(t *testing.T) {
	cases := []struct {
		raw  string
		want string
		done bool
	}{
		{`{"path":"a.py","content":"print(1)\nprint(2)"}`, "print(1)\nprint(2)", true},
		{`{"path":"a.py","content":"print(1)\npri`, "print(1)\npri", false},
		{`{"path":"a.py","content":"x = \`, "x = ", false}, // a cut escape waits
		{`{"path":"a.py","content":"x = \"q\"`, `x = "q"`, false},
		{`{"path":"a.py","content":"tab\there\u00e9`, "tab\there\u00e9", false},
		{`{"path":"a.py","content":"emoji \ud83d`, "emoji ", false}, // half a surrogate pair waits
		{`{"path":"a.py","content":"emoji \ud83d\ude00!"}`, "emoji \U0001F600!", true},
		{`{"path":"a.py","contents":"alias key"}`, "alias key", true},
		{`{"path":"note \"content\": no","content":"real"}`, "real", true}, // a key-looking string inside a value
		{`{"path":"a.py"`, "", false},
		{`{"path":"a.py","content":`, "", false},
	}
	for _, c := range cases {
		got, done := partialJSONString(c.raw, contentKeys)
		if got != c.want || done != c.done {
			t.Errorf("%s: got %q %v, want %q %v", c.raw, got, done, c.want, c.done)
		}
	}
	if p, done := partialJSONString(`{"file_path":"sim/ball.py","content":"`, pathKeys); p != "sim/ball.py" || !done {
		t.Fatalf("path: %q %v", p, done)
	}
}

// The streamer sends the file text as it grows, in order, never taking text back, then a done event.
func TestFileStreamerAppends(t *testing.T) {
	var evs []map[string]any
	f := newFileStreamer(func(d map[string]any) { evs = append(evs, d) })
	clock := time.Unix(0, 0)
	f.now = func() time.Time { clock = clock.Add(time.Second); return clock } // every fragment past the throttle
	full := `{"path":"ball.py","content":"import math\ng = 9.81\nprint(g)\n"}`
	for i := 1; i <= len(full); i += 7 {
		f.delta(0, "write_file", full[:min(i, len(full))])
	}
	f.delta(0, "write_file", full)
	f.delta(1, "run_shell", `{"command":"ls"}`) // not a write: nothing
	f.finish()
	var text strings.Builder
	path := ""
	sawDone := false
	for _, e := range evs {
		if e["slot"] != 0 {
			t.Fatalf("slot: %v", e)
		}
		if s, _ := e["append"].(string); s != "" {
			text.WriteString(s)
		}
		if p, _ := e["path"].(string); p != "" {
			path = p
		}
		if e["done"] == true {
			sawDone = true
			if e["lines"] != 3 {
				t.Fatalf("lines: %v", e["lines"])
			}
		}
	}
	if text.String() != "import math\ng = 9.81\nprint(g)\n" || path != "ball.py" || !sawDone {
		t.Fatalf("text %q path %q done %v (%d events)", text.String(), path, sawDone, len(evs))
	}
}

// End to end: a write call that streams in pieces shows on screen as file_stream events before the file exists, and
// the file lands only after the whole call.
func TestPureWriteStreamsToScreen(t *testing.T) {
	a, s, _ := pureWriteApp(t, "ask")
	pureWriteHook = func(string, string) bool { return true }
	var mu sync.Mutex
	var streamed strings.Builder
	existedWhileStreaming := false
	target := filepath.Join(a.prefs.Folder, "orbit.py")
	old := eventTap
	eventTap = func(ev string, d any) {
		if ev == "file_stream" {
			m := d.(map[string]any)
			mu.Lock()
			if s, _ := m["append"].(string); s != "" {
				streamed.WriteString(s)
				if _, err := os.Stat(target); err == nil {
					existedWhileStreaming = true
				}
			}
			mu.Unlock()
		}
		old(ev, d)
	}
	t.Cleanup(func() { eventTap = old })
	body := "# orbit\nimport math\n" + strings.Repeat("x = 1\n", 200)
	args, _ := json.Marshal(map[string]string{"path": "orbit.py", "content": body})
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			cb := llm.ToolDeltaFrom(ctx)
			if cb == nil {
				t.Fatal("no tool delta hook on the call")
			}
			raw := string(args)
			for i := 0; i < len(raw); i += 300 {
				cb(0, "file_write", raw[:min(i+300, len(raw))])
			}
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "file_write", raw)}, Finish: "tool_calls"}, nil
		}
		o.OnText("Done.")
		return &llm.Result{Text: "Done.", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "write orbit.py"})
	a.run(context.Background(), s)
	if streamed.String() != body {
		t.Fatalf("streamed %d of %d chars", streamed.Len(), len(body))
	}
	if existedWhileStreaming {
		t.Fatal("the file was on disk before the call was whole")
	}
	if readF(t, target) != body {
		t.Fatal("file not written")
	}
}

// ---------------- the gate ----------------

// gateApp is pureWriteApp with the gate on, the critic off and a fake syntax checker (so tests need no toolchains).
func gateApp(t *testing.T) (*App, *session, *tap) {
	a, s, tp := pureWriteApp(t, "ask")
	pureWriteHook = func(string, string) bool { return true }
	pureConfirmHook = func(string) bool { return true } // shell commands, asked in Ask mode
	pureToolsHook = func() []llm.Tool { return append(pureWriteSet(), pureStage5Tools()...) }
	pureVerifyOn, pureCriticOn = true, false
	oh, oc := syntaxHook, criticHook
	syntaxHook = func(full, lang string) (string, string, bool) {
		b, _ := os.ReadFile(full)
		if strings.Contains(string(b), "SYNTAX ERROR") {
			return "fake", "line 1: invalid syntax", false
		}
		return "fake", "", true
	}
	t.Cleanup(func() { syntaxHook, criticHook = oh, oc })
	return a, s, tp
}

func lastTool(msgs []llm.Message) string {
	if l := msgs[len(msgs)-1]; l.Role == "tool" {
		return l.Content
	}
	return ""
}

func lastUser(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "user" {
			return msgs[i].Content
		}
	}
	return ""
}

// A write's result carries its syntax check and what's left; an answer before any test is held back with the facts;
// a passing test lifts the lock; the gate's lines leave the history when the turn ends.
func TestGateHoldsAnswerUntilTested(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	a, s, tp := gateApp(t)
	n := 0
	var writeRes, gateMsg string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "file_write", `{"path":"calc.py","content":"def add(a, b):\n    return a + b\n"}`)}, Finish: "tool_calls"}, nil
		case 2:
			writeRes = lastTool(msgs)
			o.OnText("All done, calc.py is ready.")
			return &llm.Result{Text: "All done, calc.py is ready.", Finish: "stop"}, nil
		case 3:
			gateMsg = lastUser(msgs)
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r1", `{"command":"echo testing calc.py && true"}`)}, Finish: "tool_calls"}, nil
		default:
			o.OnText("Tested and done.")
			return &llm.Result{Text: "Tested and done.", Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "write calc.py with an add function"})
	a.run(context.Background(), s)
	if !strings.Contains(writeRes, "Syntax (fake): passed.") || !strings.Contains(writeRes, "Tested: not yet") {
		t.Fatalf("write result: %q", writeRes)
	}
	if !strings.HasPrefix(gateMsg, gateMarker) || !strings.Contains(gateMsg, "calc.py") || !strings.Contains(gateMsg, "not tested") {
		t.Fatalf("gate line: %q", gateMsg)
	}
	if n != 4 {
		t.Fatalf("calls: %d", n)
	}
	for _, m := range s.hist {
		if strings.HasPrefix(m.Content, gateMarker) || m.Content == "All done, calc.py is ready." {
			t.Fatalf("gate line or held reply left in the history: %q", m.Content)
		}
	}
	last := s.hist[len(s.hist)-1]
	if last.Content != "Tested and done." {
		t.Fatalf("answer: %q", last.Content)
	}
	done := tp.last("done")
	if !strings.Contains(done, `"green":true`) || strings.Contains(done, "unverified") {
		t.Fatalf("done: %s", done)
	}
	if !tp.saw("gate") {
		t.Fatal("no gate event")
	}
}

// A syntax error stays red even after a command that exits 0; a failing test keeps the file red with its output.
func TestGateSyntaxAndFailingTest(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	a, s, _ := gateApp(t)
	n := 0
	var gates []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if u := lastUser(msgs); strings.HasPrefix(u, gateMarker) && (len(gates) == 0 || gates[len(gates)-1] != u) {
			gates = append(gates, u)
		}
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "file_write", `{"path":"sim.py","content":"SYNTAX ERROR\n"}`)}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r1", `{"command":"echo sim.py"}`)}, Finish: "tool_calls"}, nil
		case 3:
			return &llm.Result{Text: "done", Finish: "stop"}, nil // held: syntax still fails
		case 4:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w2", "file_write", `{"path":"sim.py","content":"x = 1\n"}`)}, Finish: "tool_calls"}, nil
		case 5:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r2", `{"command":"echo sim.py failed; exit 3"}`)}, Finish: "tool_calls"}, nil
		case 6:
			return &llm.Result{Text: "done", Finish: "stop"}, nil // held: the test failed
		case 7:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r3", `{"command":"echo sim.py ok"}`)}, Finish: "tool_calls"}, nil
		default:
			return &llm.Result{Text: "really done", Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "write sim.py"})
	a.run(context.Background(), s)
	if len(gates) != 2 {
		t.Fatalf("gates: %d %q", len(gates), gates)
	}
	if !strings.Contains(gates[0], "syntax check failed") || !strings.Contains(gates[0], "invalid syntax") {
		t.Fatalf("first gate: %q", gates[0])
	}
	if !strings.Contains(gates[1], "last test failed") || !strings.Contains(gates[1], "exit 3") {
		t.Fatalf("second gate: %q", gates[1])
	}
	if s.hist[len(s.hist)-1].Content != "really done" {
		t.Fatalf("answer: %q", s.hist[len(s.hist)-1].Content)
	}
}

// The lock lifts at its cap: a model that never tests still ends the turn, and done says what never passed.
func TestGateCapMarksUnverified(t *testing.T) {
	a, s, tp := gateApp(t)
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "file_write", `{"path":"a.go","content":"package a\n"}`)}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "done", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "write a.go"})
	a.run(context.Background(), s)
	if n != 2+min(pureGateRounds, pureSendBacks) { // the turn's send-back cap (pure_loop.go) comes first
		t.Fatalf("calls: %d", n)
	}
	if d := tp.last("done"); !strings.Contains(d, `"unverified"`) || !strings.Contains(d, "a.go") {
		t.Fatalf("done: %s", d)
	}
}

// Files that aren't code (notes, CSS) never lock a turn.
func TestGateIgnoresNonCode(t *testing.T) {
	a, s, _ := gateApp(t)
	n := 0
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "file_write", `{"path":"notes.md","content":"# hi\n"}`)}, Finish: "tool_calls"}, nil
		}
		return &llm.Result{Text: "done", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "save notes.md"})
	a.run(context.Background(), s)
	if n != 2 {
		t.Fatalf("calls: %d", n)
	}
}

// The critic runs once files are green; its issues send the file back to red with the problems listed, and a later
// pass lets the answer stand.
func TestGateCritic(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	a, s, tp := gateApp(t)
	pureCriticOn = true
	crit := 0
	criticHook = func(msgs []llm.Message) (string, error) {
		crit++
		if !strings.Contains(msgs[1].Content, "ball.py") || !strings.Contains(msgs[1].Content, "bouncing ball") {
			t.Fatalf("critic input: %q", msgs[1].Content)
		}
		if crit == 1 {
			return "```json\n{\"verdict\":\"fail\",\"issues\":[{\"file\":\"ball.py\",\"line\":2,\"problem\":\"gravity points up (+9.81)\",\"fix\":\"use -9.81\"}]}\n```", nil
		}
		return `{"verdict":"pass","issues":[]}`, nil
	}
	n := 0
	var critGate string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w1", "file_write", `{"path":"ball.py","content":"y = 0\ng = 9.81\n"}`)}, Finish: "tool_calls"}, nil
		case 2:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r1", `{"command":"echo ball.py"}`)}, Finish: "tool_calls"}, nil
		case 3:
			return &llm.Result{Text: "done", Finish: "stop"}, nil // green → critic fails it
		case 4:
			critGate = lastUser(msgs)
			return &llm.Result{ToolCalls: []llm.ToolCall{fileCall("w2", "file_edit", `{"path":"ball.py","old_text":"g = 9.81","new_text":"g = -9.81"}`)}, Finish: "tool_calls"}, nil
		case 5:
			return &llm.Result{ToolCalls: []llm.ToolCall{shellCall("r2", `{"command":"echo ball.py again"}`)}, Finish: "tool_calls"}, nil
		default:
			return &llm.Result{Text: "fixed gravity", Finish: "stop"}, nil
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "write ball.py, a bouncing ball sim"})
	a.run(context.Background(), s)
	if crit != 2 {
		t.Fatalf("critic calls: %d", crit)
	}
	if !strings.Contains(critGate, "gravity points up") || !strings.Contains(critGate, "line 2") {
		t.Fatalf("critic gate: %q", critGate)
	}
	if s.hist[len(s.hist)-1].Content != "fixed gravity" {
		t.Fatalf("answer: %q", s.hist[len(s.hist)-1].Content)
	}
	if !tp.saw("critic") {
		t.Fatal("no critic event")
	}
}

func TestFindStubs(t *testing.T) {
	if got := findStubs("def step(dt):\n    pass\n", "Python"); len(got) != 1 || !strings.Contains(got[0], "empty function") {
		t.Fatalf("pass: %q", got)
	}
	if got := findStubs("// TODO: collisions\nfunction f(){}\n", "JavaScript"); len(got) != 1 {
		t.Fatalf("todo: %q", got)
	}
	if got := findStubs("x = 1  # todo-list app\nprint('pass')\n", "Python"); len(got) != 0 {
		t.Fatalf("false positive: %q", got)
	}
}

func TestCoversAndRunner(t *testing.T) {
	dir := filepath.Join(string(os.PathSeparator), "w", "proj")
	f := filepath.Join(dir, "phys", "body.py")
	if !covers("python -c 'from body import step'", f, dir, false) {
		t.Fatal("import")
	}
	if !covers("pytest -q", f, dir, testRunner.MatchString("pytest -q")) {
		t.Fatal("runner in a parent folder")
	}
	if covers("ls -la", f, dir, testRunner.MatchString("ls -la")) {
		t.Fatal("ls covers nothing")
	}
}

// Real checkers, where installed: a Python syntax error and a broken inline module script are caught.
func TestSyntaxCheckReal(t *testing.T) {
	dir := t.TempDir()
	if _, err := exec.LookPath("python3"); err == nil {
		p := filepath.Join(dir, "bad.py")
		os.WriteFile(p, []byte("def f(:\n  pass\n"), 0o644)
		if by, out, ok := syntaxCheck(context.Background(), p, "Python"); ok || by == "" || out == "" {
			t.Fatalf("python: %q %q %v", by, out, ok)
		}
	}
	if _, err := exec.LookPath("node"); err == nil {
		p := filepath.Join(dir, "page.html")
		os.WriteFile(p, []byte(`<script type="importmap">{"imports":{}}</script><script type="module">import * as T from 'three'; const a = ;</script>`), 0o644)
		if _, out, ok := syntaxCheck(context.Background(), p, "HTML"); ok || !strings.Contains(out, "#2") {
			t.Fatalf("html: %q %v", out, ok)
		}
		os.WriteFile(p, []byte(`<script type="module">import * as T from 'three'; const a = 1;</script>`), 0o644)
		if _, out, ok := syntaxCheck(context.Background(), p, "HTML"); !ok {
			t.Fatalf("good html failed: %q", out)
		}
	}
}

func TestParseCritic(t *testing.T) {
	if v, is, ok := parseCritic("Here you go:\n{\"verdict\":\"fail\",\"issues\":[{\"file\":\"a\",\"problem\":\"p\"}]}"); !ok || v != "fail" || len(is) != 1 {
		t.Fatalf("%v %v %v", v, is, ok)
	}
	if _, _, ok := parseCritic("looks fine to me"); ok {
		t.Fatal("prose parsed")
	}
}

// last is the newest event named ev, with its payload when the tap keeps one ("" = none).
func (t *tap) last(ev string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := len(t.evs) - 1; i >= 0; i-- {
		if t.evs[i] == ev || strings.HasPrefix(t.evs[i], ev+" ") {
			return t.evs[i]
		}
	}
	return ""
}

func (t *tap) saw(ev string) bool { return t.last(ev) != "" }

// The coding eval (6 Dec 2026): asked for csvsum.sh, the model pasted the script in the reply and wrote nothing. The
// gate sends it back once to write the file; a reply that names no missing file stands.
func TestGatePastedCode(t *testing.T) {
	a, s, _ := gateApp(t)
	n := 0
	var nudge string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		n++
		switch n {
		case 1:
			return &llm.Result{Text: "**csvsum.sh**\n```bash\necho hi\n```", Finish: "stop"}, nil
		case 2:
			nudge = msgs[len(msgs)-1].Content
			return &llm.Result{Text: "Here it is again:\n```bash\necho hi\n```", Finish: "stop"}, nil
		}
		return &llm.Result{Text: "extra", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Write csvsum.sh, a bash script that sums a column."})
	a.run(context.Background(), s)
	if n != 2 || !strings.Contains(nudge, "csvsum.sh") || !strings.Contains(nudge, "pastes code") {
		t.Fatalf("calls %d nudge %q", n, nudge)
	}
	// No file named: a pasted snippet answers a question and stands.
	n = 0
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "how do I reverse a list in python?"})
	a.run(context.Background(), s)
	if n != 1 {
		t.Fatalf("question got held: %d calls", n)
	}
}

// Unreleased (the owner, 9 Dec 2026): a cargo build kept as a job counts as the files' check when the job exits,
// for the versions they had when it started; until then the gate says it is being checked.
func TestVerifyCheckJob(t *testing.T) {
	root := t.TempDir()
	env := &tools.Env{Shell: tools.NewShell("bash", "bash", root)}
	g := &verifyGate{files: map[string]*vfile{}, critOK: map[string]int{}, env: func() *tools.Env { return env }}
	full := filepath.Join(root, "src", "page_assist.rs")
	g.files[full] = &vfile{full: full, shown: "src/page_assist.rs", lang: "Rust", ver: 1, syntaxOK: true}
	g.order = []string{full}
	build := fileCall("b", pureShellName, `{"command":"cargo build -p zephium-desktop 2>&1 | tail -20"}`)
	g.afterCall(context.Background(), build, "Job 3 started: cargo build -p zephium-desktop 2>&1 | tail -20 was still running after 60 seconds, so it keeps running. No output yet.")
	if w := g.files[full].why(); w != "being checked: job 3 is still running" {
		t.Fatalf("while running: %q", w)
	}
	g.afterCall(context.Background(), fileCall("l", pureLogName, `{"id":3}`), "Job 3 exited with code 0. Last line:\nFinished")
	if f := g.files[full]; !f.green() || f.checkJob != 0 {
		t.Fatalf("after exit 0: %q", f.why())
	}
	// A file changed while the build ran isn't covered by it; a failed build marks the file it covered.
	g.files[full].ver = 2
	g.afterCall(context.Background(), build, "Job 4 started: cargo build. No output yet.")
	g.files[full].ver = 3
	g.afterCall(context.Background(), fileCall("l", pureLogName, `{"id":4}`), "Job 4 exited with code 101. Last line:\nerror[E0412]")
	if f := g.files[full]; f.failOut != "" || f.why() != "not tested since its last change" {
		t.Fatalf("changed meanwhile: %q / %q", f.why(), f.failOut)
	}
	g.afterCall(context.Background(), build, "Job 5 started: cargo build. No output yet.")
	g.afterCall(context.Background(), fileCall("s", pureShellName, `{"command":"sleep 300"}`), "Slept 40s of 5m0s; job 5 exited with code 101.")
	if f := g.files[full]; !strings.HasPrefix(f.why(), "last test failed: cargo build") {
		t.Fatalf("failed build: %q", f.why())
	}
}

// Unreleased: rustfmt's parse errors fail a Rust file; a formatting difference or an error in another file doesn't.
func TestRustfmtErrors(t *testing.T) {
	out := "error: expected one of `,`, `::`, `as`, or `}`, found `WorkModelError`\n --> /p/src/page_assist.rs:3:40\n  |\n3 | use a::{B C};\n\nwarning: something\n --> /p/src/page_assist.rs:9:1\n"
	if by, o, ok := rustfmtErrors("rustfmt --check", out, "page_assist.rs"); ok || by == "" || !strings.Contains(o, "page_assist.rs:3:40") || strings.Contains(o, "warning") {
		t.Fatalf("parse error: %v %q", ok, o)
	}
	if _, _, ok := rustfmtErrors("rustfmt --check", out, "lib.rs"); !ok {
		t.Fatal("another file's error failed this one")
	}
	if _, _, ok := rustfmtErrors("rustfmt --check", "", "lib.rs"); !ok {
		t.Fatal("formatting diff only failed")
	}
}
