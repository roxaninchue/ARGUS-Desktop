package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The same call written the same way, or with other spacing and key order, is 100% alike.
func TestLoopGuardIdentical(t *testing.T) {
	g := &loopGuard{}
	for i, args := range []string{`{"path":"a.go","offset":1}`, `{"offset": 1, "path": "a.go"}`, `{ "path" : "A.go", "offset":1 }`} {
		n, sim := g.see("file_read", args)
		if n != i || (i > 0 && loopPct(sim) != 100) {
			t.Fatalf("call %d: n=%d sim=%.2f", i, n, sim)
		}
	}
}

// Near-identical arguments (one word apart in a command) count; the similarity is reported.
func TestLoopGuardNear(t *testing.T) {
	g := &loopGuard{}
	g.see("run_shell", `{"command":"go test ./internal/tools -run TestFoo -v"}`)
	n, sim := g.see("run_shell", `{"command":"go test ./internal/tools -run TestFoo -v -count=1"}`)
	if n != 1 || sim < loopSimilar || sim >= 1 {
		t.Fatalf("near: n=%d sim=%.3f", n, sim)
	}
	// Long arguments (a whole file) are compared by their word sets.
	body := strings.Repeat("alpha beta gamma delta epsilon ", 150)
	g.see("file_write", fmt.Sprintf(`{"path":"a.txt","content":%q}`, body+"one"))
	if n, _ := g.see("file_write", fmt.Sprintf(`{"path":"a.txt","content":%q}`, body+"two")); n != 1 {
		t.Fatalf("long near-identical writes: n=%d", n)
	}
}

// Different work doesn't count.
func TestLoopGuardDistinct(t *testing.T) {
	g := &loopGuard{}
	for _, p := range []string{"pure.go", "loopguard.go", "docs/PURE-MODELS.md", "frontend/dist/app.js", "CHANGELOG.md"} {
		if n, _ := g.see("file_read", `{"path":"`+p+`"}`); n != 0 {
			t.Fatalf("%s counted as a repeat (%d)", p, n)
		}
	}
	if n, _ := g.see("run_shell", `{"command":"ls"}`); n != 0 {
		t.Fatal("first command counted")
	}
	if n, _ := g.see("run_shell", `{"command":"git status"}`); n != 0 {
		t.Fatal("a different command counted")
	}
}

// The same arguments to a different tool are a different call.
func TestLoopGuardDifferentTool(t *testing.T) {
	g := &loopGuard{}
	g.see("file_read", `{"path":"a.go"}`)
	g.see("file_list", `{"path":"a.go"}`)
	if n, _ := g.see("file_search", `{"path":"a.go"}`); n != 0 {
		t.Fatalf("another tool counted: %d", n)
	}
	if n, _ := g.see("file_read", `{"path":"a.go"}`); n != 1 {
		t.Fatalf("same tool: %d", n)
	}
}

// loopGuardTurn plays one turn in which the model makes calls (one per step) and then answers. It returns each tool
// result the model read and the loopguard events shown.
func loopGuardTurn(t *testing.T, a *App, s *session, tp *tap, calls []llm.ToolCall) ([]string, []map[string]any) {
	t.Helper()
	return loopGuardTurnSay(t, a, s, tp, "go", calls)
}

// loopGuardTurnSay is loopGuardTurn with the user's message for the turn.
func loopGuardTurnSay(t *testing.T, a *App, s *session, tp *tap, say string, calls []llm.ToolCall) ([]string, []map[string]any) {
	t.Helper()
	var guards []map[string]any
	old := eventTap
	eventTap = func(ev string, d any) {
		tp.on(ev, d)
		if ev == "loopguard" {
			guards = append(guards, d.(map[string]any))
		}
	}
	defer func() { eventTap = old }()
	n := 0
	var results []string
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		if last := msgs[len(msgs)-1]; last.Role == "tool" {
			results = append(results, last.Content)
		}
		n++
		if n <= len(calls) {
			return &llm.Result{ToolCalls: []llm.ToolCall{calls[n-1]}, Finish: "tool_calls"}, nil
		}
		o.OnText("done")
		return &llm.Result{Text: "done", Finish: "stop"}, nil
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: say})
	a.run(context.Background(), s)
	return results, guards
}

// The third similar call runs and its result gets one fact line; the first two are untouched.
func TestLoopGuardNoteAtThree(t *testing.T) {
	a, s, tp := pureFileApp(t, "ask")
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "a.txt"), []byte("hello\n"), 0o644)
	calls := []llm.ToolCall{
		fileCall("r1", "file_read", `{"path":"a.txt"}`),
		fileCall("r2", "file_read", `{"path":"a.txt"}`),
		fileCall("r3", "file_read", `{"path":"a.txt"}`),
	}
	res, guards := loopGuardTurn(t, a, s, tp, calls)
	if len(res) != 3 {
		t.Fatalf("results: %q", res)
	}
	for i := 0; i < 2; i++ {
		if strings.Contains(res[i], "[Same as") {
			t.Fatalf("call %d noted: %q", i+1, res[i])
		}
	}
	if !strings.Contains(res[2], "1  hello") || !strings.HasSuffix(res[2], "\n[Same as 2 earlier calls this turn (identical).]") {
		t.Fatalf("third: %q", res[2])
	}
	if len(guards) != 1 || guards[0]["count"] != 3 || guards[0]["ran"] != true || guards[0]["name"] != "file_read" || guards[0]["id"] != "r3" {
		t.Fatalf("events: %+v", guards)
	}
	if got := loopNoteLine(2, 0.886); got != "[Same as 2 earlier calls this turn (~89% alike).]" {
		t.Fatalf("near line: %q", got)
	}
}

// The guard never holds a call (9 Dec 2026): the sixth similar call runs too, with its "Same as" line.
func TestLoopGuardNeverHolds(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	var calls []llm.ToolCall
	for i := 0; i < 6; i++ {
		calls = append(calls, shellCall(fmt.Sprintf("c%d", i+1), fmt.Sprintf(`{"command":"echo run >> log%d.txt"}`, i%2)))
	}
	res, guards := loopGuardTurn(t, a, s, tp, calls)
	if len(res) != 6 {
		t.Fatalf("results: %q", res)
	}
	for i := 2; i < 6; i++ {
		if !strings.Contains(res[i], fmt.Sprintf("[Same as %d earlier calls this turn (", i)) {
			t.Fatalf("call %d: %q", i+1, res[i])
		}
	}
	lines := 0
	for _, f := range []string{"log0.txt", "log1.txt"} {
		b, _ := os.ReadFile(filepath.Join(a.prefs.Folder, f))
		lines += strings.Count(string(b), "\n")
	}
	if lines != 6 {
		t.Fatalf("%d commands ran, want 6", lines)
	}
	if len(guards) != 4 || guards[3]["ran"] != true || guards[3]["count"] != 6 || guards[3]["sim"].(int) < 85 {
		t.Fatalf("events: %+v", guards)
	}
	// A new turn starts with no record.
	res, _ = loopGuardTurn(t, a, s, tp, calls[:1])
	if len(res) != 1 || pureNotRun(res[0]) || strings.Contains(res[0], "[Same as") {
		t.Fatalf("next turn: %q", res)
	}
}

// Every text the guard writes is a fact: no instruction words.
func TestLoopGuardTextHasNoInstructions(t *testing.T) {
	texts := []string{loopNoteLine(2, 0.89), loopNoteLine(4, 1), loopNoteLine(1, 0.9)}
	for _, x := range texts {
		l := strings.ToLower(x)
		for _, w := range []string{"verify", "should", "must", "do not", "don't", "try", "instead", "please", "avoid", "stop "} {
			if strings.Contains(l, w) {
				t.Fatalf("%q has %q", x, w)
			}
		}
	}
	if loopNoteAt != 3 || loopSimilar != 0.85 {
		t.Fatal("thresholds changed")
	}
}

// 0.37.0: web_search rewordings count as repeats; different subjects don't (the owner: "moderate and fair").
func TestLoopGuardSearchRewordings(t *testing.T) {
	q := func(s string) string { b, _ := json.Marshal(map[string]any{"query": s, "count": 10}); return string(b) }
	run := func(qs ...string) []string {
		g := &loopGuard{}
		var v []string
		for _, s := range qs {
			n, _ := g.see(pureWebName, q(s))
			v = append(v, loopVerdict(n))
		}
		return v
	}
	same := run("Zambia passport cost 2024", "Zambia passport cost 2023", "Zambian passport fee", "Zambia passport price", "\"Zambia\" passport \"K500\" cost", "Zambia passports fees")
	if want := []string{"", "", "note", "note", "note", "note"}; fmt.Sprint(same) != fmt.Sprint(want) {
		t.Fatalf("rewordings %q", same)
	}
	fair := run("Mike's Kitchen Lusaka opening hours menu prices", "Ocean Basket Lusaka trading hours menu prices",
		"Flame restaurant Lusaka Zambia opening hours menu prices", "Latitude 15 Lusaka restaurant opening hours menu prices",
		"Marble restaurant Lusaka opening hours", "Piatto Lusaka menu price")
	for i, v := range fair {
		if v != "" {
			t.Fatalf("search %d about a different restaurant counted: %q", i, fair)
		}
	}
	// The counting is per tool: a fetch_page isn't compared with searches.
	g := &loopGuard{}
	g.see(pureWebName, q("go release"))
	if n, _ := g.see("fetch_page", q("go release")); n != 0 {
		t.Fatal("fetch counted against a search")
	}
}

// Unreleased (the owner, 7 Dec 2026): reading a long file a section at a time is work, not a loop. The live run read
// animate_starship_launch.py from line 580, 720, 860 … and every read from the 6th on was "Not run".
func TestLoopGuardPagingAFile(t *testing.T) {
	g := &loopGuard{}
	for i := 0; i < 12; i++ {
		args := fmt.Sprintf(`{"path":"rocket_design/animate_starship_launch.py","offset":%d,"limit":140}`, 580+140*i)
		n, _ := g.see(pureReadName, args)
		if n != 0 {
			t.Fatalf("section %d counted as a repeat of %d", i+1, n)
		}
	}
	// The shapes other models send (start_line/end_line, view_range) are read the same way.
	g = &loopGuard{}
	g.see(pureReadName, `{"file_path":"a.py","start_line":1,"end_line":100}`)
	if n, _ := g.see(pureReadName, `{"path":"a.py","view_range":[101,200]}`); n != 0 {
		t.Fatalf("next section by view_range counted: %d", n)
	}
	if n, _ := g.see(pureReadName, `{"path":"./a.py","offset":1,"limit":100}`); n != 1 {
		t.Fatalf("the same lines again: %d", n)
	}
	// Mostly the same lines count; a little overlap doesn't.
	if s := readSimilarity(`{"path":"a.py","offset":1,"limit":100}`, `{"path":"a.py","offset":5,"limit":100}`); s < loopSimilar {
		t.Fatalf("near-same range: %.2f", s)
	}
	if s := readSimilarity(`{"path":"a.py","offset":1,"limit":100}`, `{"path":"a.py","offset":90,"limit":100}`); s >= loopSimilar {
		t.Fatalf("small overlap: %.2f", s)
	}
	if s := readSimilarity(`{"path":"a.py"}`, `{"path":"b.py"}`); s != 0 {
		t.Fatalf("other file: %.2f", s)
	}
	if s := readSimilarity(`{"paths":["a.py","b.py"]}`, `{"paths":["b.py","a.py"]}`); s != 1 {
		t.Fatalf("same files in another order: %.2f", s)
	}
}

// 9 Dec 2026: no similar call is held, whether its results moved or came back the same.
func TestLoopGuardLetsEveryCallRun(t *testing.T) {
	cmd := func(i int) string { return fmt.Sprintf(`{"command":"go test ./internal/tools -run TestFoo%d -v"}`, i) }
	g := &loopGuard{}
	var v []string
	for i := 0; i < 13; i++ {
		n, _ := g.see("run_shell", cmd(i%10))
		v = append(v, loopVerdict(n))
	}
	want := []string{"", "", "note", "note", "note", "note", "note", "note", "note", "note", "note", "note", "note"}
	if fmt.Sprint(v) != fmt.Sprint(want) {
		t.Fatalf("verdicts: %q", v)
	}
}

// Unreleased: reading a file again after writing it is a new read, end to end.
func TestLoopGuardReadAfterWrite(t *testing.T) {
	// The write-capable set (pureFileApp sends no file_write), and a message that asks for the edit: an unasked write
	// is held ("Not written: the user didn't ask for a file"), which would leave three identical reads.
	a, s, tp := pureWriteApp(t, "autopilot")
	_ = os.WriteFile(filepath.Join(a.prefs.Folder, "a.txt"), []byte("hello\n"), 0o644)
	calls := []llm.ToolCall{
		fileCall("r1", "file_read", `{"path":"a.txt"}`),
		fileCall("r2", "file_read", `{"path":"a.txt"}`),
		fileCall("w1", "file_write", `{"path":"a.txt","content":"bye\n"}`),
		fileCall("r3", "file_read", `{"path":"a.txt"}`),
	}
	res, _ := loopGuardTurnSay(t, a, s, tp, "Read a.txt, then put bye in a.txt and read it again", calls)
	if len(res) != 4 || !strings.HasPrefix(res[2], "Wrote") || !strings.Contains(res[3], "bye") || strings.Contains(res[3], "[Same as") {
		t.Fatalf("read after write: %q", res)
	}
}

// Unreleased (the owner, 7 Dec 2026): a long build turn reads, edits and tests the same file many times. Calls far
// back in the turn don't count (loopWindow), and a test run after a fix isn't a repeat of the run before it.
func TestLoopGuardRecentOnly(t *testing.T) {
	g := &loopGuard{}
	for i := 0; i < 4; i++ {
		g.see("run_shell", `{"command":"python test_app.py"}`)
	}
	for i := 0; i < loopWindow; i++ {
		g.see("file_list", fmt.Sprintf(`{"path":"dir%d"}`, i))
	}
	if n, _ := g.see("run_shell", `{"command":"python test_app.py"}`); n != 0 {
		t.Fatalf("calls from long ago counted: %d", n)
	}
	// The same test command with a different edit count is a different call (pure.go passes edits as the state).
	g = &loopGuard{}
	for e := 0; e < 8; e++ {
		if n, _ := g.seeState("run_shell", `{"command":"python test_app.py"}`, fmt.Sprint(e)); n != 0 {
			t.Fatalf("test run after edit %d counted: %d", e, n)
		}
	}
}

// 11 Dec 2026: browser actions are compared by what they do. A sign-in that clicks through numbered elements, pages
// through a list or types two codes into one field isn't a loop; the same click on the same page is.
func TestLoopGuardBrowserActions(t *testing.T) {
	g := &loopGuard{}
	for _, ref := range []int{5, 7, 12, 15, 21, 23} {
		if n, _ := g.seeState(pureBClickName, fmt.Sprintf(`{"ref":%d}`, ref), "https://gitlab.com/users/sign_in"); n != 0 {
			t.Fatalf("click on [%d] counted as a repeat (%d)", ref, n)
		}
	}
	for i := 2; i < 6; i++ {
		if n, _ := g.seeState(pureBOpenName, fmt.Sprintf(`{"url":"https://gitlab.com/explore/projects?page=%d"}`, i), ""); n != 0 {
			t.Fatalf("page %d counted (%d)", i, n)
		}
	}
	if n, _ := g.seeState(pureBOpenName, `{"url":"https://gitlab.com/users/sign_up"}`, ""); n != 0 {
		t.Fatal("sign_up counted as sign_in")
	}
	g.seeState(pureBTypeName, `{"ref":7,"text":"123456","submit":true}`, "u")
	if n, _ := g.seeState(pureBTypeName, `{"ref":7,"text":"654321","submit":true}`, "u"); n != 0 {
		t.Fatal("a second code counted")
	}
	if n, _ := g.seeState(pureBTypeName, `{"ref":7,"text":"654321"}`, "u"); n != 0 {
		t.Fatal("the same text without Enter counted")
	}
	// The same click on the same page is a repeat; on another page it isn't.
	h := &loopGuard{}
	h.seeState(pureBClickName, `{"ref":9}`, "https://a.test/x")
	if n, _ := h.seeState(pureBClickName, `{"ref": 9}`, "https://a.test/x"); n != 1 {
		t.Fatalf("same click, same page: n=%d", n)
	}
	if n, _ := h.seeState(pureBClickName, `{"ref":9}`, "https://a.test/y"); n != 0 {
		t.Fatalf("same click, other page: n=%d", n)
	}
	if n, _ := h.seeState(pureBOpenName, `{"url":"https://www.A.test/x/#top"}`, ""); n != 0 {
		t.Fatal("first open counted")
	}
	if n, _ := h.seeState(pureBOpenName, `{"url":"http://a.test/x"}`, ""); n != 1 {
		t.Fatal("the same address written another way didn't count")
	}
}

// 11 Dec 2026: a repeat that brings back something new is progress; one that brings back the same thing isn't.
// Timings don't make a result new.
func TestLoopGuardProgress(t *testing.T) {
	g := &loopGuard{}
	g.see("job_log", `{"id":3}`)
	if !g.done("building… 10%") {
		t.Fatal("first result not new")
	}
	g.see("job_log", `{"id":3}`)
	if !g.done("building… 40%") {
		t.Fatal("output that moved read as no progress")
	}
	g.see("job_log", `{"id":3}`)
	if g.done("building… 40%") {
		t.Fatal("the same output read as progress")
	}
	h := &loopGuard{}
	h.see("browser_read", `{}`)
	h.done("OK (1.2s) · Page: \"Sign in\" · https://x.test took 3.4s at 10:41:07")
	h.see("browser_read", `{}`)
	if h.done("OK (0.7s) · Page: \"Sign in\" · https://x.test took 0.9s at 10:41:19") {
		t.Fatal("only the timings changed, read as progress")
	}
	// Results are only compared with the calls the newest one was alike.
	k := &loopGuard{}
	k.see("run_shell", `{"command":"go test ./..."}`)
	k.done("ok")
	k.see("run_shell", `{"command":"ls"}`)
	if !k.done("ok") {
		t.Fatal("a different call with the same result read as no progress")
	}
}

// 11 Dec 2026: in a turn, the third alike call whose result changed each time gets no "Same as" line and no row.
func TestLoopGuardNoNoteWhenResultsMove(t *testing.T) {
	a, s, tp := pureToolApp(t, "autopilot")
	var calls []llm.ToolCall
	for i := 0; i < 4; i++ {
		calls = append(calls, shellCall(fmt.Sprintf("c%d", i+1), `{"command":"echo x >> grow.txt; wc -c < grow.txt"}`))
	}
	res, guards := loopGuardTurn(t, a, s, tp, calls)
	if len(res) != 4 {
		t.Fatalf("results: %q", res)
	}
	for i, r := range res {
		if strings.Contains(r, "[Same as") {
			t.Fatalf("call %d noted though its output moved: %q", i+1, r)
		}
	}
	if len(guards) != 0 {
		t.Fatalf("events: %+v", guards)
	}
}
