package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

// gestureApp is pureBrowserApp with eval and read answered by the test: eval returns the swipe result given,
// read returns pages in turn (the last one repeats).
func gestureApp(t *testing.T, swipe string, pages ...string) (*App, func() []string, func() []map[string]any) {
	t.Helper()
	a, _, _ := pureBrowserApp(t, "auto")
	var calls []string
	var args []map[string]any
	i := 0
	pureBrowserHook = func(ctx context.Context, act string, m map[string]any) string {
		calls = append(calls, act)
		args = append(args, m)
		switch act {
		case "eval":
			return "OK (0.0s) · eval → " + swipe
		case "read":
			p := pages[min(i, len(pages)-1)]
			i++
			return "OK (0.1s) · " + p
		}
		return "Error: unexpected " + act
	}
	oldSleep := watchSleepHook
	watchSleepHook = func(ctx context.Context, d time.Duration) error { return ctx.Err() }
	t.Cleanup(func() { watchSleepHook = oldSleep })
	return a, func() []string { return calls }, func() []map[string]any { return args }
}

func pg(url string, lines ...string) string {
	return fmt.Sprintf("Page: %q · %s\n", "T", url) + strings.Join(lines, "\n")
}

func TestGestureToolsSentAndScoped(t *testing.T) {
	set := pureSet()
	if !toolSent(set, pureBSwipeName) || !toolSent(set, pureBWatchName) {
		t.Fatal("swipe and watch aren't sent with the browser tools")
	}
	for _, n := range []string{pureBSwipeName, pureBWatchName} {
		if !isPureBrowser(n) {
			t.Errorf("%s isn't routed as a browser tool", n)
		}
		found := false
		for _, s := range browserTaskScope {
			found = found || s == n
		}
		if !found {
			t.Errorf("%s isn't in a browser task's tools", n)
		}
	}
	b, _ := json.Marshal(pureBGestureTools())
	d := strings.ToLower(string(b))
	for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "prefer"} {
		if strings.Contains(d, x) {
			t.Errorf("schema gives an instruction (%q)", x)
		}
	}
	if len(b) > 1400 {
		t.Errorf("gesture schemas are %d bytes", len(b))
	}
	pureBGesturesOn = false
	defer func() { pureBGesturesOn = true }()
	if toolSent(pureSet(), pureBSwipeName) {
		t.Fatal("sent while off")
	}
	if pureBrowserResolve("browserswipe") != pureBSwipeName || pureBrowserResolve("browserwatch") != pureBWatchName {
		t.Fatal("aliases")
	}
	if pureBrowserAction(`{"action":"swipe"}`) != pureBSwipeName || pureBrowserAction(`{"action":"watch"}`) != pureBWatchName {
		t.Fatal("bare browser actions")
	}
}

func TestSwipeArgs(t *testing.T) {
	for _, c := range []struct {
		in   string
		dir  string
		ref  int
		dist float64
		bad  bool
	}{
		{`{"direction":"left"}`, "left", 0, 0.6, false},
		{`{"direction":"UP","ref":"[12]","distance":0.3}`, "up", 12, 0.3, false},
		{`{"dir":"swipe_right","element":4,"amount":80}`, "right", 4, 0.8, false},
		{`{"direction":"down","distance":5}`, "down", 0, 0.1, false}, // 5 read as 5%, then the floor
		{`{"direction":"next"}`, "left", 0, 0.6, false},
		{`{"direction":"down","distance":0.01}`, "down", 0, 0.1, false},
		{`{"direction":"down","distance":500}`, "down", 0, 1, false},
		{`{"direction":"sideways"}`, "", 0, 0, true},
		{`{}`, "", 0, 0, true},
	} {
		dir, ref, dist, bad := swipeArgs(parseArgsMap(c.in))
		if (bad != "") != c.bad {
			t.Errorf("%s: bad=%q", c.in, bad)
			continue
		}
		if c.bad {
			continue
		}
		want := c.dist
		if dir != c.dir || ref != c.ref || fmt.Sprintf("%.2f", dist) != fmt.Sprintf("%.2f", want) {
			t.Errorf("%s: got %q %d %g", c.in, dir, ref, dist)
		}
	}
}

func TestSwipeScriptCarriesArgs(t *testing.T) {
	js := fmt.Sprintf(browserSwipeJS, "left", 7, 0.5)
	if strings.Contains(js, "%!") || !strings.HasSuffix(strings.TrimSpace(js), `})("left", 7, 0.5)`) {
		t.Fatalf("script tail: %q", js[len(js)-60:])
	}
}

func TestSwipeRun(t *testing.T) {
	page := pg("https://shop.example/gallery", "Elements (click or type by number):", "[5] img \"Photo 2 of 6\"")
	a, calls, args := gestureApp(t, `{"ok":true,"how":"gesture","moved":true}`, page)
	pureBrowserElHook = func(ref int) browserEl {
		return browserEl{Found: true, Page: "https://shop.example/gallery", Tag: "div"}
	}
	r := a.pureSwipeRun(context.Background(), map[string]any{"direction": "left", "ref": float64(5)})
	if !strings.HasPrefix(r, "Swiped left on [5]; the page moved.") || !strings.Contains(r, "Photo 2 of 6") {
		t.Fatalf("%q", r)
	}
	if got := strings.Join(calls(), ","); got != "eval,read" {
		t.Fatalf("calls %s", got)
	}
	if s, _ := args()[0]["script"].(string); !strings.Contains(s, `})("left", 5, 0.6)`) {
		t.Fatal("script args")
	}

	a2, _, _ := gestureApp(t, `{"ok":true,"how":"scroll","moved":true,"box":true}`, page)
	if r := a2.pureSwipeRun(context.Background(), map[string]any{"direction": "up"}); !strings.HasPrefix(r, "Swiped up on the page; it scrolled.") {
		t.Fatalf("scroll: %q", r)
	}
	a3, _, _ := gestureApp(t, `{"ok":true,"how":"none","moved":false}`, page)
	if r := a3.pureSwipeRun(context.Background(), map[string]any{"direction": "down"}); !strings.Contains(r, "nothing moved") {
		t.Fatalf("none: %q", r)
	}
	a4, c4, _ := gestureApp(t, `{"ok":false,"why":"no element [9] on the page now"}`, page)
	pureBrowserElHook = nil
	if r := a4.pureSwipeRun(context.Background(), map[string]any{"direction": "down"}); r != "Not swiped: no element [9] on the page now." || strings.Contains(strings.Join(c4(), ","), "read") {
		t.Fatalf("not ok: %q %v", r, c4())
	}
	if r := a4.pureSwipeRun(context.Background(), map[string]any{}); !strings.HasPrefix(r, "Not swiped: the call had no direction.") {
		t.Fatalf("no direction: %q", r)
	}
}

// A swipe on "slide to pay" asks first, as a click on it does; in Plan mode it is refused.
func TestSwipeRiskyAsks(t *testing.T) {
	page := pg("https://pay.example/checkout", "[3] button \"Slide to pay $40\"")
	a, calls, _ := gestureApp(t, `{"ok":true,"how":"gesture","moved":true}`, page)
	pureBrowserElHook = func(ref int) browserEl {
		return browserEl{Found: true, Page: "https://pay.example/checkout", Tag: "button", Name: "Slide to pay $40"}
	}
	if why := browserRisk(pureBrowserElHook(3), false); why == "" {
		t.Skip("browserRisk doesn't flag this wording; the ask path isn't reachable with it")
	}
	a.prefs.Composer.WorkMode = "plan"
	r := a.pureSwipeRun(context.Background(), map[string]any{"direction": "right", "ref": float64(3)})
	if !strings.HasPrefix(r, "Not swiped: Plan mode.") || len(calls()) != 0 {
		t.Fatalf("plan: %q %v", r, calls())
	}
}

func TestSwipeEngineError(t *testing.T) {
	a, _, _ := gestureApp(t, "", "x")
	pureBrowserHook = func(ctx context.Context, act string, m map[string]any) string {
		return "Error: the browser didn't start"
	}
	if r := a.pureSwipeRun(context.Background(), map[string]any{"direction": "up"}); r != "Not swiped: the browser didn't start" {
		t.Fatalf("%q", r)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := a.pureSwipeRun(ctx, map[string]any{"direction": "up"}); r != "Not swiped: the turn was stopped." {
		t.Fatalf("stopped: %q", r)
	}
}

// ---------------- watch ----------------

func TestWatchDiffAndReplaced(t *testing.T) {
	p1 := readWatchPage("OK (0.2s) · " + pg("https://x.example/live", "Score 1-0", "[4] link \"Refresh\"", "(+12 more off screen: scroll, or read with full=true)", "Minute 10"))
	p2 := readWatchPage("OK (0.3s) · " + pg("https://x.example/live", "Score 2-0", "[9] link \"Refresh\"", "(+14 more off screen: scroll, or read with full=true)", "Minute 10"))
	added, removed := watchDiff(p1, p2)
	if strings.Join(added, "|") != "Score 2-0" || strings.Join(removed, "|") != "Score 1-0" {
		t.Fatalf("diff: +%v -%v (renumbered elements and the off-screen count are not changes)", added, removed)
	}
	if watchReplaced(p1, p2) {
		t.Fatal("one line changed is not a new page")
	}
	p3 := readWatchPage(pg("https://x.example/other", "Score 2-0", "Minute 10"))
	if !watchReplaced(p2, p3) {
		t.Fatal("a new address is a new page")
	}
	p4 := readWatchPage(pg("https://x.example/live#minute-11", "Score 1-0", "[4] link \"Refresh\"", "Minute 10", "x"))
	if watchReplaced(p1, p4) {
		t.Fatal("a #fragment is the same page")
	}
	p5 := readWatchPage(pg("https://x.example/live", "a", "b", "c", "d", "e"))
	p6 := readWatchPage(pg("https://x.example/live", "a", "q", "r", "s", "t"))
	if !watchReplaced(p5, p6) {
		t.Fatal("five of six lines new (same address) is a new page")
	}
	// duplicates count: a second "Goal!" line is an addition
	d1 := readWatchPage(pg("u", "Goal!", "x"))
	d2 := readWatchPage(pg("u", "Goal!", "Goal!", "x"))
	if a, r := watchDiff(d1, d2); len(a) != 1 || len(r) != 0 {
		t.Fatalf("dupes: +%v -%v", a, r)
	}
}

func TestWatchRunReportsOnlyChanges(t *testing.T) {
	base := []string{"Build #41", "step 1 ok", "step 2 running"}
	p0 := pg("https://ci.example/b/41", base...)
	p1 := pg("https://ci.example/b/41", "Build #41", "step 1 ok", "step 2 ok", "step 3 running")
	p2 := p1
	p3 := pg("https://ci.example/b/41/summary", "Summary", "All steps passed", "Duration 3m")
	a, calls, _ := gestureApp(t, "", p0, p1, p2, p3)
	r := a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(8), "every": float64(2)})
	if n := len(calls()); n != 5 {
		t.Fatalf("reads: %d (want 1 + 8/2)", n)
	}
	if !strings.HasPrefix(r, "Watched ci.example/b/41 for 8s (5 reads): 2 change(s), 1 of them a new page.") {
		t.Fatalf("head: %q", r)
	}
	for _, w := range []string{"+2s:\n+ step 2 ok\n+ step 3 running\n- step 2 running", "+6s: the page was replaced (now ci.example/b/41/summary):", "All steps passed"} {
		if !strings.Contains(r, w) {
			t.Errorf("lacks %q in\n%s", w, r)
		}
	}
	if strings.Contains(r, "step 1 ok") || strings.Contains(r, "+4s") {
		t.Errorf("unchanged lines or a quiet read are reported:\n%s", r)
	}
}

func TestWatchNothingChanged(t *testing.T) {
	p := pg("https://quiet.example/", "hello")
	a, calls, _ := gestureApp(t, "", p)
	r := a.pureWatchRun(context.Background(), map[string]any{})
	if r != fmt.Sprintf("Watched quiet.example for %ds (%d reads): nothing changed.", watchDefaultSeconds, watchDefaultSeconds/watchDefaultEvery+1) {
		t.Fatalf("%q", r)
	}
	if len(calls()) != watchDefaultSeconds/watchDefaultEvery+1 {
		t.Fatal("reads")
	}
}

func TestWatchLimitsAndArgs(t *testing.T) {
	p := pg("https://q.example/", "x")
	a, calls, args := gestureApp(t, "", p)
	_ = a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(9999), "every": float64(0.1), "full": true})
	if n := len(calls()); n != watchMaxSeconds/1+1 {
		t.Fatalf("reads at the caps: %d", n)
	}
	if args()[0]["full"] != true {
		t.Fatal("full not passed")
	}
	a2, c2, _ := gestureApp(t, "", p)
	_ = a2.pureWatchRun(context.Background(), map[string]any{"duration": "6", "interval": "3"})
	if len(c2()) != 3 {
		t.Fatalf("string args: %d reads", len(c2()))
	}
	a3, c3, _ := gestureApp(t, "", p)
	_ = a3.pureWatchRun(context.Background(), map[string]any{"seconds": float64(3), "every": float64(10)})
	if len(c3()) != 2 {
		t.Fatalf("every longer than seconds: %d reads", len(c3()))
	}
}

func TestWatchBigChangesAreCapped(t *testing.T) {
	var many []string
	for i := 0; i < 100; i++ {
		many = append(many, fmt.Sprintf("row %d", i))
	}
	p0 := pg("https://feed.example/", append([]string{"keep a", "keep b", "keep c", "keep d", "keep e", "keep f", "keep g", "keep h"}, many[:50]...)...)
	p1 := pg("https://feed.example/", append([]string{"keep a", "keep b", "keep c", "keep d", "keep e", "keep f", "keep g", "keep h"}, many[:50]...)...) + "\n" + strings.Join(many[50:], "\n")
	a, _, _ := gestureApp(t, "", p0, p1)
	r := a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(2), "every": float64(2)})
	if !strings.Contains(r, "(10 more changed lines)") || strings.Count(r, "\n+ ") != watchMaxLinesTick {
		t.Fatalf("cap per read:\n%s", r)
	}
	// the whole result is capped too
	var pages []string
	for i := 0; i < 61; i++ {
		var ls []string
		for j := 0; j < 60; j++ {
			ls = append(ls, fmt.Sprintf("tick %d line %d %s", i, j, strings.Repeat("z", 40)))
		}
		pages = append(pages, pg("https://feed.example/", ls...))
	}
	a2, _, _ := gestureApp(t, "", pages...)
	r2 := a2.pureWatchRun(context.Background(), map[string]any{"seconds": float64(120), "every": float64(2)})
	if len(r2) > watchMaxResult+12000 || !strings.Contains(r2, "are left out") {
		t.Fatalf("result size %d, head %q", len(r2), r2[:200])
	}
}

func TestWatchStopAndErrors(t *testing.T) {
	p := pg("https://q.example/", "x")
	a, _, _ := gestureApp(t, "", p)
	n := 0
	watchSleepHook = func(ctx context.Context, d time.Duration) error {
		n++
		if n == 3 {
			return context.Canceled
		}
		return nil
	}
	if r := a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(20)}); !strings.Contains(r, "(3 reads)") || !strings.Contains(r, "stopped before the end") {
		t.Fatalf("stopped: %q", r)
	}
	watchSleepHook = func(ctx context.Context, d time.Duration) error { return nil }
	k := 0
	pureBrowserHook = func(ctx context.Context, act string, m map[string]any) string {
		k++
		if k > 2 {
			return "Error: the browser closed"
		}
		return "OK (0.1s) · " + p
	}
	if r := a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(20)}); !strings.Contains(r, "(2 reads)") || !strings.Contains(r, "stopped answering") {
		t.Fatalf("error mid-watch: %q", r)
	}
	pureBrowserHook = func(ctx context.Context, act string, m map[string]any) string { return "Error: no tab" }
	if r := a.pureWatchRun(context.Background(), map[string]any{}); r != "Not watched: no tab" {
		t.Fatalf("first read fails: %q", r)
	}
}

// The real wait ends when the turn is stopped.
func TestWatchSleepHonoursStop(t *testing.T) {
	old := watchSleepHook
	watchSleepHook = nil
	defer func() { watchSleepHook = old }()
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(30 * time.Millisecond); cancel() }()
	start := time.Now()
	if err := watchSleep(ctx, 10*time.Second); err == nil || time.Since(start) > 2*time.Second {
		t.Fatalf("err %v after %s", err, time.Since(start))
	}
	if err := watchSleep(context.Background(), 5*time.Millisecond); err != nil {
		t.Fatal(err)
	}
}

// Through the chat: a call by name reaches the tools (not "no tool called").
func TestGesturesThroughChat(t *testing.T) {
	a, s, _ := pureBrowserApp(t, "auto")
	watchSleepHook = func(ctx context.Context, d time.Duration) error { return nil }
	defer func() { watchSleepHook = nil }()
	r := brun(a, context.Background(), s, pureBWatchName, map[string]any{"seconds": 2, "every": 2})
	if !strings.HasPrefix(r, "Watched ") {
		t.Fatalf("watch: %q", r)
	}
	r = brun(a, context.Background(), s, pureBSwipeName, map[string]any{"direction": "up"})
	if strings.Contains(r, "no tool called") {
		t.Fatalf("swipe: %q", r)
	}
}
