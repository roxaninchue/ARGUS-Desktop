package main

// Push B (Argus_Loop.md Invariant 7): the pure runner's floor. In Full access, run_shell, git, run_code, job_input
// and add_model_program ran with no card, so git push, npm publish and rm of the user's files ran without a yes.
// These run the real runner (pureRun) with a real card (no pureConfirmHook): the card is answered through
// AnswerChoice, as the screen answers it.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// floorEvents records what the runner tells the screen (emit, a.emit, botEmit) for one test.
type floorEvents struct {
	mu  sync.Mutex
	evs []floorEv
}

type floorEv struct {
	name string
	data map[string]any
}

func recordFloor(t *testing.T) *floorEvents {
	t.Helper()
	r := &floorEvents{}
	add := func(ev string, d any) {
		m, _ := d.(map[string]any)
		if m == nil {
			if ms, ok := d.(map[string]string); ok {
				m = map[string]any{}
				for k, v := range ms {
					m[k] = v
				}
			}
		}
		r.mu.Lock()
		r.evs = append(r.evs, floorEv{ev, m})
		r.mu.Unlock()
	}
	oldEmit, oldShown := emit, confirmShown
	emit = func(_ context.Context, ev string, data ...any) {
		var d any
		if len(data) > 0 {
			d = data[0]
		}
		add(ev, d)
	}
	oldHook := setEmitHook(add)
	t.Cleanup(func() { emit, confirmShown = oldEmit, oldShown; setEmitHook(oldHook) })
	return r
}

// of is the events named ev, in order.
func (r *floorEvents) of(ev string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]any
	for _, e := range r.evs {
		if e.name == ev {
			out = append(out, e.data)
		}
	}
	return out
}

// answerFloor answers every card with choice ("" = nobody answers) and counts them.
func answerFloor(a *App, choice string) *int {
	n := new(int)
	var mu sync.Mutex
	confirmShown = func(id string) {
		mu.Lock()
		*n++
		mu.Unlock()
		if choice != "" {
			go a.AnswerChoice(id, choice)
		}
	}
	return n
}

func codeCall(id, lang, code string) (c floorCall) {
	b, _ := json.Marshal(map[string]string{"language": lang, "code": code})
	return floorCall{id, "run_code", string(b)}
}

type floorCall struct{ id, name, args string }

func floorApp(t *testing.T) (*App, *session) {
	t.Helper()
	a, s, _ := pureStage5App(t, "autopilot")
	a.ctx = context.Background()
	pureConfirmHook = nil // the real card
	return a, s
}

// Full access asks on the floor for each tool that runs a command, with no "Always allow", and a no is a no.
func TestFloorRunnerFullAccessAsks(t *testing.T) {
	a, s := floorApp(t)
	ev := recordFloor(t)
	notes := filepath.Join(a.prefs.Folder, "notes.txt")
	_ = os.WriteFile(notes, []byte("mine\n"), 0o644)
	sh := func(c string) floorCall {
		b, _ := json.Marshal(map[string]string{"command": c})
		return floorCall{"s", "run_shell", string(b)}
	}
	for _, c := range []floorCall{
		sh("git push origin main"), sh("npm publish"), sh("rm notes.txt"), sh("bash -euo pipefail -c 'rm -f notes.txt'"),
		sh("sudo -E git push"), sh("cat <<'EOF' | sh\nrm notes.txt\nEOF"),
		{"g", "git", gitArgs("push origin main")}, {"g", "git", gitArgs("clean -fdx")},
		codeCall("c", "python", "import subprocess\nsubprocess.run(['git','push','origin','main'])"),
		codeCall("c", "python", "import os\nos.remove('notes.txt')"),
		codeCall("c", "node", "require('child_process').execFileSync('npm',['publish'])"),
		codeCall("c", "bash", "rm -f notes.txt"),
	} {
		n := answerFloor(a, "no")
		before := len(ev.of("confirm"))
		res := a.pureRun(withDeclines(context.Background()), s, fileCall(c.id, c.name, c.args))
		if *n != 1 {
			t.Fatalf("%s %s: %d cards", c.name, c.args, *n)
		}
		if !strings.HasPrefix(res, "Not run: the user declined this (") {
			t.Fatalf("%s %s: %q", c.name, c.args, res)
		}
		card := ev.of("confirm")[before]
		if card["title"] != pureFloorTitle || card["always"] != nil || card["always_rule"] != nil || card["floor"] != true {
			t.Fatalf("%s: card %v", c.args, card)
		}
		if w, _ := card["why"].(string); !strings.Contains(w, "Full access still asks") {
			t.Fatalf("%s: the card doesn't say why the floor asks: %v", c.args, card)
		}
	}
	if _, err := os.Stat(notes); err != nil {
		t.Fatal("a declined delete ran")
	}
	// Not on the floor: Full access runs it with no card.
	confirmShown = func(string) { t.Error("Full access asked about an ordinary command") }
	for _, c := range []string{"echo hi", "rm -rf build node_modules", "git status", "command -v rm", "git commit -m 'Fix git push docs' --allow-empty", `echo "npm publish"`} {
		b, _ := json.Marshal(map[string]string{"command": c})
		if res := a.pureRun(withDeclines(context.Background()), s, shellCall("o", string(b))); strings.HasPrefix(res, "Not run") {
			t.Fatalf("%q: %q", c, res)
		}
	}
	// A yes runs it; "always" on a floor card is only a yes for this one, and saves no rule.
	for _, choice := range []string{"once", "always"} {
		_ = os.WriteFile(notes, []byte("mine\n"), 0o644)
		n := answerFloor(a, choice)
		res := a.pureRun(withDeclines(context.Background()), s, shellCall("y", `{"command":"rm notes.txt"}`))
		if *n != 1 || strings.HasPrefix(res, "Not run") {
			t.Fatalf("%s: %d cards, %q", choice, *n, res)
		}
		if _, err := os.Stat(notes); err == nil {
			t.Fatalf("%s: the approved delete didn't run", choice)
		}
	}
	if r := a.allowedBy("rm notes.txt"); r != "" {
		t.Fatalf("a floor card saved a rule: %q", r)
	}
}

// A no on a floor card holds for the rest of the turn: the same command in another form gets no second card and
// doesn't run; an ordinary command still runs; the next turn asks again.
func TestFloorRunnerDeclineHeldForTurn(t *testing.T) {
	a, s := floorApp(t)
	recordFloor(t)
	n := answerFloor(a, "no")
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, shellCall("1", `{"command":"git push origin main"}`)); !strings.HasPrefix(res, "Not run: the user declined this") {
		t.Fatalf("first: %q", res)
	}
	for _, c := range []floorCall{
		{"2", "run_shell", `{"command":"bash -c 'git push origin main'"}`},
		{"3", "git", gitArgs("push")},
		codeCall("4", "python", "import subprocess; subprocess.run(['git','push'])"),
	} {
		res := a.pureRun(ctx, s, fileCall(c.id, c.name, c.args))
		if !strings.Contains(res, "earlier in this turn") || !strings.HasPrefix(res, "Not run:") {
			t.Fatalf("%s %s: not held: %q", c.name, c.args, res)
		}
	}
	if *n != 1 {
		t.Fatalf("%d cards after one no", *n)
	}
	if res := a.pureRun(ctx, s, shellCall("5", `{"command":"echo still-runs"}`)); !strings.Contains(res, "still-runs") {
		t.Fatalf("an ordinary command was held: %q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, shellCall("6", `{"command":"git push origin main"}`)); !strings.HasPrefix(res, "Not run: the user declined this") || *n != 2 {
		t.Fatalf("next turn: %q (%d cards)", res, *n)
	}
}

// Nobody answers: after floorWait the card counts as a no, the screen gets confirm_expired for that card, and the
// no holds for the turn.
func TestFloorRunnerTimeoutIsNo(t *testing.T) {
	a, s := floorApp(t)
	ev := recordFloor(t)
	old := floorWait
	floorWait = 60 * time.Millisecond
	defer func() { floorWait = old }()
	n := answerFloor(a, "")
	ctx := withDeclines(context.Background())
	start := time.Now()
	res := a.pureRun(ctx, s, shellCall("1", `{"command":"npm publish"}`))
	if !strings.HasPrefix(res, "Not run: nobody answered the card") || *n != 1 {
		t.Fatalf("%q (%d cards)", res, *n)
	}
	if time.Since(start) < floorWait {
		t.Fatal("the card didn't wait floorWait")
	}
	cards, exp := ev.of("confirm"), ev.of("confirm_expired")
	if len(cards) != 1 || len(exp) != 1 || exp[0]["id"] != cards[0]["id"] {
		t.Fatalf("cards %v, expired %v", cards, exp)
	}
	if len(ev.of("confirm_gone")) != 0 {
		t.Fatal("an expired card was also reported gone")
	}
	if res := a.pureRun(ctx, s, shellCall("2", `{"command":"npm publish"}`)); !strings.Contains(res, "earlier in this turn") || *n != 1 {
		t.Fatalf("after expiry: %q (%d cards)", res, *n)
	}
	a.mu.Lock()
	left := len(a.pending)
	a.mu.Unlock()
	if left != 0 {
		t.Fatalf("%d cards still pending", left)
	}
}

// Stop while a floor card waits: the turn ends, the card is reported gone, nothing runs.
func TestFloorRunnerStopEndsWait(t *testing.T) {
	a, s := floorApp(t)
	ev := recordFloor(t)
	answerFloor(a, "")
	ctx, cancel := context.WithCancel(withDeclines(context.Background()))
	got := make(chan string, 1)
	go func() { got <- a.pureRun(ctx, s, shellCall("1", `{"command":"git push origin main"}`)) }()
	time.Sleep(80 * time.Millisecond)
	cancel()
	select {
	case res := <-got:
		if res != "Not run: the turn was stopped." {
			t.Fatalf("%q", res)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Stop didn't end the floor card's wait")
	}
	if g := ev.of("confirm_gone"); len(g) != 1 || g[0]["id"] != ev.of("confirm")[0]["id"] {
		t.Fatalf("confirm_gone: %v", g)
	}
}

// job_input to a running shell goes through the floor in Full access; ordinary input is sent with no card.
func TestFloorRunnerJobInput(t *testing.T) {
	a, s, _ := pureJobApp(t, "autopilot")
	a.ctx = context.Background()
	pureConfirmHook = nil
	ev := recordFloor(t)
	id := startJob(t, a, s, "while read l; do echo got:$l; done")
	confirmShown = func(string) { t.Error("ordinary input asked") }
	if res := a.pureRun(withDeclines(context.Background()), s, jobCall("1", "job_input", fmt.Sprintf(`{"id":%d,"text":"hello"}`, id))); !strings.HasPrefix(res, "Sent 1 line") {
		t.Fatalf("ordinary input: %q", res)
	}
	for _, text := range []string{"git push origin main", "rm -rf ~/stuff", "npm publish"} {
		n := answerFloor(a, "no")
		b, _ := json.Marshal(map[string]any{"id": id, "text": text})
		res := a.pureRun(withDeclines(context.Background()), s, jobCall("2", "job_input", string(b)))
		if *n != 1 || !strings.HasPrefix(res, "Not sent: the user declined this (") {
			t.Fatalf("%q: %q (%d cards)", text, res, *n)
		}
		c := ev.of("confirm")
		if last := c[len(c)-1]; last["kind"] != "input" || last["floor"] != true {
			t.Fatalf("%q: card %v", text, last)
		}
	}
}

// add_model_program starts the program it is given: on the floor when that program pushes or deletes.
func TestFloorRunnerModelProgram(t *testing.T) {
	a, s := floorApp(t)
	recordFloor(t)
	n := answerFloor(a, "no")
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", pureProgramName, `{"program":"sh","args":"-c 'git push origin main'"}`))
	if *n != 1 || !strings.HasPrefix(res, "Not added: the user declined this (") {
		t.Fatalf("%q (%d cards)", res, *n)
	}
}

// Full access in the browser: a click that buys or posts, or Enter that sends, asks; signing in and ordinary clicks
// don't.
func TestFloorBrowserClicks(t *testing.T) {
	for _, tc := range []struct {
		el     browserEl
		typing bool
		enter  bool
		floor  bool
	}{
		{browserEl{Tag: "button", Name: "Place order"}, false, false, true},
		{browserEl{Tag: "button", Name: "Buy now"}, false, false, true},
		{browserEl{Tag: "button", Name: "Post"}, false, false, true},
		{browserEl{Tag: "button", Name: "Submit", Submits: true, InForm: true, Method: "post"}, false, false, true},
		{browserEl{Tag: "textarea", Name: "Reply"}, true, true, true},
		{browserEl{Tag: "input", Name: "Comment", InForm: true, Method: "post"}, true, true, true},
		{browserEl{Tag: "button", Name: "Sign in", Submits: true, Password: true, InForm: true, Method: "post"}, false, false, false},
		{browserEl{Tag: "input", Name: "Password", Password: true, Type: "password", InForm: true, Method: "post"}, true, true, false},
		{browserEl{Tag: "a", Name: "Docs"}, false, false, false},
		{browserEl{Tag: "input", Name: "Search", Search: true, InForm: true, Method: "get"}, true, true, false},
		{browserEl{Tag: "textarea", Name: "Reply"}, true, false, false},
	} {
		if got := browserFloor(tc.el, tc.typing, tc.enter) != ""; got != tc.floor {
			t.Errorf("%+v typing=%v enter=%v: floor %v", tc.el, tc.typing, tc.enter, got)
		}
	}
	a, _ := floorApp(t)
	recordFloor(t)
	n := answerFloor(a, "no")
	ctx := withDeclines(context.Background())
	res := a.pureBrowserAsk(ctx, "Not clicked:", pureBClickName, browserEl{Tag: "button", Name: "Place order"}, "", false, "It reads as \"place order\".")
	if *n != 1 || !strings.HasPrefix(res, "Not clicked: the user declined this (") {
		t.Fatalf("Full access buy: %q (%d cards)", res, *n)
	}
	confirmShown = func(string) { t.Error("Full access asked about signing in") }
	if res := a.pureBrowserAsk(withDeclines(context.Background()), "Not clicked:", pureBClickName, browserEl{Tag: "button", Name: "Sign in", Submits: true, Password: true, InForm: true, Method: "post"}, "", false, "It submits a sign-in form."); res != "" {
		t.Fatalf("sign-in: %q", res)
	}
}

// The legacy tools ask on the floor too: risky || FloorReason, through the gate, which keeps asking in Full access
// for any card that carries a floor command or permanently deletes something of the user's.
func TestFloorLegacyGate(t *testing.T) {
	a := modeApp(t, "build", "autopilot")
	a.ctx = context.Background()
	recordFloor(t)
	for _, c := range []struct{ title, detail string }{
		{"Run a risky command?", "subprocess.run(['git','push'])"},
		{"Run risky code?", "import os\nos.remove('/home/me/thesis.docx')"},
		{"Run a risky git command?", "git -C '/x' push origin main"},
		{"Schedule this?", "nightly · daily 02:00 · cd site && npm publish"},
		{"Delete Linux instance abc?", "Its files and installed programs are removed for good."},
		{"Delete?", "/home/me/Documents/thesis"},
	} {
		n := answerFloor(a, "no")
		if a.gate(c.title, c.detail) || *n != 1 {
			t.Fatalf("%q %q: approved (asked %d)", c.title, c.detail, *n)
		}
	}
	confirmShown = func(id string) { t.Errorf("Full access asked: %s", id) }
	for _, c := range []struct{ title, detail string }{
		{"Run a risky command?", "chmod -R 755 ./dist"},
		{"Run a risky git command?", "git commit -m 'Fix git push docs'"},
		{"Delete?", "/home/me/code/x/build"},
		{"Move to the Trash?", "notes.txt"},
		{"Install jq?", "sudo apt-get install -y jq"},
	} {
		if !a.gate(c.title, c.detail) {
			t.Fatalf("%q %q: refused", c.title, c.detail)
		}
	}
}

// B4 (Push B review, 2026-12-14): run_code resolves imports before it checks for a delete, in the pure runner and in
// the legacy gate; Full access asks on each with the floor card.
func TestFloorRunCodeResolvedDeletes(t *testing.T) {
	a, s := floorApp(t)
	recordFloor(t)
	for _, c := range []floorCall{
		codeCall("c", "python", "from shutil import rmtree as r\nr('src')"),
		codeCall("c", "python", "import shutil as s\ns.rmtree('src')"),
		codeCall("c", "python", "__import__('shutil').rmtree('src')"),
		codeCall("c", "node", "const {rmSync: zap} = require('node:fs')\nzap('src', {recursive: true})"),
		codeCall("c", "node", "import {rm as r} from 'fs/promises'\nawait r('src', {recursive: true})"),
		codeCall("c", "go", "package main\nimport o \"os\"\nfunc main(){ o.RemoveAll(\"src\") }"),
		codeCall("c", "powershell", "Get-ChildItem src | ForEach-Object { [System.IO.File]::Delete($_.FullName) }"),
	} {
		n := answerFloor(a, "no")
		res := a.pureRun(withDeclines(context.Background()), s, fileCall(c.id, c.name, c.args))
		if *n != 1 || !strings.HasPrefix(res, "Not run: the user declined this (") {
			t.Errorf("%s: %d cards, %q", c.args, *n, res)
		}
	}
	m := modeApp(t, "build", "autopilot")
	m.ctx = context.Background()
	n := answerFloor(m, "no")
	if m.gate("Run risky code?", "from shutil import rmtree as r\nr('src')") || *n != 1 {
		t.Errorf("legacy gate: approved (asked %d)", *n)
	}
}
