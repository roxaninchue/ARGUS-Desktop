package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// screenApp is a pure chat with the screen tools sent and a fake instance desktop that records each call.
func screenApp(t *testing.T, mode string) (*App, *session, *[]map[string]any, *int) {
	t.Helper()
	a, s, _ := pureToolApp(t, mode)
	pureToolsHook = func() []llm.Tool { return append(pureSet(), pureScreenTools()...) }
	var mu sync.Mutex
	var calls []map[string]any
	cards := 0
	pureConfirmHook = func(string) bool { cards++; return true }
	pureScreenHook = &screenHook{instance: "alpine-1", name: "Alpine #1", run: func(ctx context.Context, args map[string]any) string {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, args)
		if !deskNoDescribe(ctx) {
			t.Error("a screen call may ask a second model to describe the screen")
		}
		return "OK · Alpine #1 (Captured screenshot) · 1280x720 · state=running\nWindows: \"xterm\" at 0,0 640x400 (focused)"
	}}
	t.Cleanup(func() { pureScreenHook = nil })
	return a, s, &calls, &cards
}

func TestPureScreenLookNeverAsks(t *testing.T) {
	a, s, calls, cards := screenApp(t, "auto")
	res := a.pureRun(withDeclines(context.Background()), s, fileCall("1", pureSLookName, `{}`))
	if len(*calls) != 1 || (*calls)[0]["action"] != "screenshot" || (*calls)[0]["instance_id"] != "alpine-1" {
		t.Fatalf("calls: %v", *calls)
	}
	if *cards != 0 || strings.HasPrefix(res, "OK") || !strings.Contains(res, "xterm") {
		t.Fatalf("%d cards, %q", *cards, res)
	}
	if !strings.Contains(res, "No picture:") {
		t.Fatalf("no sink, no picture line: %q", res)
	}
}

func TestPureScreenActAsksOncePerTurn(t *testing.T) {
	a, s, calls, cards := screenApp(t, "auto")
	ctx := withDeclines(context.Background())
	steps := `{"steps":[{"action":"click","x":640,"y":60},{"action":"type","text":"hello"},{"action":"key","key":"Return"}]}`
	a.pureRun(ctx, s, fileCall("1", pureSActName, steps))
	a.pureRun(ctx, s, fileCall("2", pureSActName, `{"steps":[{"action":"scroll","delta":3}]}`))
	if *cards != 1 || len(*calls) != 2 {
		t.Fatalf("%d cards, %d calls", *cards, len(*calls))
	}
	if acts, _ := (*calls)[0]["actions"].([]any); len(acts) != 3 || (*calls)[0]["action"] != "actions" {
		t.Fatalf("steps passed: %v", (*calls)[0])
	}
	a.pureRun(withDeclines(context.Background()), s, fileCall("3", pureSActName, `{"steps":[{"action":"key","key":"Tab"}]}`))
	if *cards != 2 {
		t.Fatalf("next turn asks again: %d cards", *cards)
	}
}

func TestPureScreenActModes(t *testing.T) {
	a, s, calls, cards := screenApp(t, "autopilot")
	a.pureRun(withDeclines(context.Background()), s, fileCall("1", pureSActName, `{"steps":[{"action":"click","x":1,"y":2}]}`))
	if *cards != 0 || len(*calls) != 1 {
		t.Fatalf("full access: %d cards, %d calls", *cards, len(*calls))
	}

	a, s, calls, cards = screenApp(t, "auto")
	pureConfirmHook = func(string) bool { *cards++; return false }
	ctx := withDeclines(context.Background())
	if res := a.pureRun(ctx, s, fileCall("1", pureSActName, `{"steps":[{"action":"click","x":1,"y":2}]}`)); !strings.Contains(res, "declined using the desktop of Alpine #1") {
		t.Fatalf("declined: %q", res)
	}
	if res := a.pureRun(ctx, s, shellCall("2", `{"command":"touch x"}`)); !strings.Contains(res, "declined a desktop action earlier") {
		t.Fatalf("a no holds the turn: %q", res)
	}
	if res := a.pureRun(ctx, s, fileCall("3", pureSLookName, `{}`)); strings.HasPrefix(res, "Not") {
		t.Fatalf("looking still runs: %q", res)
	}
	if len(*calls) != 1 || *cards != 1 {
		t.Fatalf("after no: %d calls, %d cards", len(*calls), *cards)
	}
}

func TestPureScreenArgs(t *testing.T) {
	a, s, calls, _ := screenApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	for _, tc := range []struct{ args, want string }{
		{`{}`, "had no steps"},
		{`{"steps":[{"action":"fly"}]}`, "step 1 has no known action"},
		{`{"steps":[{"x":1}]}`, "step 1 has no known action"},
	} {
		if res := a.pureRun(ctx, s, fileCall("1", pureSActName, tc.args)); !strings.Contains(res, tc.want) {
			t.Errorf("%s: %q", tc.args, res)
		}
	}
	if len(*calls) != 0 {
		t.Fatalf("bad calls ran: %v", *calls)
	}
	// The old tool's shape: one step at the top level, or a bare screenshot.
	a.pureRun(ctx, s, fileCall("2", pureSActName, `{"action":"left_click","x":5,"y":9}`))
	a.pureRun(ctx, s, fileCall("3", pureSActName, `{"action":"screenshot"}`))
	if len(*calls) != 2 || (*calls)[1]["action"] != "screenshot" {
		t.Fatalf("calls: %v", *calls)
	}
	if acts, _ := (*calls)[0]["actions"].([]any); len(acts) != 1 || acts[0].(map[string]any)["action"] != "click" {
		t.Fatalf("one step: %v", (*calls)[0])
	}
}

func TestPureScreenNames(t *testing.T) {
	a, _, _, _ := screenApp(t, "auto")
	var sent []string
	for _, t := range a.pureTools() {
		sent = append(sent, t.Function.Name)
	}
	for name, want := range map[string]string{"distro_desktop": pureSActName, "computer": pureSActName, "desktop_screenshot": pureSLookName, "screen_look": pureSLookName} {
		calls, _ := pureFixCalls([]llm.ToolCall{fileCall("1", name, `{}`)}, sent...)
		if len(calls) != 1 || calls[0].Function.Name != want {
			t.Errorf("%s → %v", name, calls)
		}
	}
	line := pureToolsLine(pureTerm{Shell: "sh", OS: "Linux"}, pureShellName, pureSLookName, pureSActName)
	if !strings.Contains(line, "selected Linux instance's desktop (its own virtual 1280x720 screen, not the user's)") {
		t.Fatalf("line: %q", line)
	}
}

// With no instance selected, or a model that takes no pictures, the tools aren't sent.
func TestPureScreenSentOnlyForAnInstanceAndPictures(t *testing.T) {
	a, _, _, _ := screenApp(t, "auto")
	pureToolsHook = nil
	old := deskSeesOverride
	t.Cleanup(func() { deskSeesOverride = old })
	base := []llm.Tool{pureShellTool()}
	deskSeesOverride = func() bool { return true }
	if a.cfg == nil {
		t.Skip("no config")
	}
	a.prefs.Vision.Off, a.prefs.Vision.NoPixels, a.cfg.PrivateVision = false, false, false
	if got := a.withScreen(base); !toolSent(got, pureSActName) {
		t.Fatal("instance + pictures: not sent")
	}
	deskSeesOverride = func() bool { return false }
	if got := a.withScreen(base); toolSent(got, pureSLookName) {
		t.Fatal("no pictures: sent")
	}
	deskSeesOverride = func() bool { return true }
	pureScreenHook.instance = ""
	if got := a.withScreen(base); toolSent(got, pureSLookName) {
		t.Fatal("no instance: sent")
	}
	if res := a.pureScreenRun(withDeclines(context.Background()), nil, fileCall("1", pureSLookName, `{}`)); !strings.Contains(res, "no Linux instance is selected") {
		t.Fatalf("%q", res)
	}
}

func TestPureScreenAppWindow(t *testing.T) {
	a, s, _, _ := screenApp(t, "autopilot")
	old := screenAppWait
	screenAppWait = 0
	t.Cleanup(func() { screenAppWait = old })
	wins := []deskWin{{Title: "screen-eval"}}
	pureScreenHook.windows = func() []deskWin { return wins }
	open := fileCall("1", pureSActName, `{"steps":[{"action":"open_app","app":"xterm"}]}`)
	if res := a.pureRun(withDeclines(context.Background()), s, open); !strings.Contains(res, "No new window appeared within 0 seconds of opening xterm") {
		t.Fatalf("%q", res)
	}
	pureScreenHook.run = func(context.Context, map[string]any) string {
		wins = append(wins, deskWin{Title: "xterm"})
		return "OK · Alpine #1 (1 of 1 steps)"
	}
	if res := a.pureRun(withDeclines(context.Background()), s, open); !strings.Contains(res, `New window: "xterm".`) {
		t.Fatalf("%q", res)
	}
	pureScreenHook.run = func(context.Context, map[string]any) string { return "OK · Alpine #1 (1 of 1 steps)" }
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("2", pureSActName, `{"steps":[{"action":"click","x":1,"y":1}]}`)); strings.Contains(res, "window") {
		t.Fatalf("a click that opens nothing gets no window line: %q", res)
	}
	pureScreenHook.run = func(context.Context, map[string]any) string {
		wins = append(wins, deskWin{Title: "pcmanfm", X: 300, Y: 300, W: 153, H: 237})
		return "OK · Alpine #1 (1 of 1 steps)"
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("3", pureSActName, `{"steps":[{"action":"right_click","x":300,"y":300}]}`)); !strings.Contains(res, `New window: "pcmanfm" covering x 300-453, y 300-537.`) {
		t.Fatalf("a menu gets its box: %q", res)
	}
}

// Held-out desktop jobs (5 Dec 2026): off-screen x,y are refused with the screen's size, not clamped to the edge.
func TestPureScreenOffScreenRefused(t *testing.T) {
	a, s, calls, _ := screenApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	res := a.pureRun(ctx, s, fileCall("1", pureSActName, `{"steps":[{"action":"key","key":"ctrl+s"},{"action":"click","x":812,"y":908}]}`))
	if len(*calls) != 0 || !strings.Contains(res, "step 2") || !strings.Contains(res, "off the screen") || !strings.Contains(res, "not 0-1000") || !strings.Contains(res, "Nothing ran") {
		t.Fatalf("%d calls, %q", len(*calls), res)
	}
	a.pureRun(ctx, s, fileCall("2", pureSActName, `{"steps":[{"action":"click","x":1279,"y":719}]}`))
	if len(*calls) != 1 {
		t.Fatalf("the last pixel is on the screen: %d calls", len(*calls))
	}
}

// A drag written after a move, with no start, presses where the pointer is.
func TestPureScreenDragStartsAtPointer(t *testing.T) {
	a, s, calls, _ := screenApp(t, "autopilot")
	ctx := withDeclines(context.Background())
	a.pureRun(ctx, s, fileCall("1", pureSActName, `{"steps":[{"action":"move","x":208,"y":262},{"action":"drag","to_x":290,"to_y":262}]}`))
	if len(*calls) != 1 {
		t.Fatalf("calls: %v", *calls)
	}
	acts, _ := (*calls)[0]["actions"].([]any)
	d, _ := acts[1].(map[string]any)
	if d["x"] != float64(208) || d["y"] != float64(262) {
		t.Fatalf("drag start: %v", d)
	}
	res := a.pureRun(ctx, s, fileCall("2", pureSActName, `{"steps":[{"action":"drag","to_x":290,"to_y":262}]}`))
	if len(*calls) != 1 || !strings.Contains(res, "drag needs x,y") {
		t.Fatalf("no start at all: %q", res)
	}
}

// When the user names the desktop, a change made around it is held; checks still run.
func TestPureScreenJobStaysOnDesktop(t *testing.T) {
	a, s, _, _ := screenApp(t, "autopilot")
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "On my Linux instance's desktop, open /root/todo.txt in the text editor and add a line."})
	ctx := withDeclines(context.Background())
	for _, c := range []llm.ToolCall{
		fileCall("1", pureWriteName, `{"path":"/root/todo.txt","content":"x"}`),
		fileCall("2", pureEditName, `{"path":"/root/todo.txt","old":"a","new":"b"}`),
		shellCall("3", `{"command":"mkdir -p /root/archive"}`),
	} {
		if res := a.pureRun(ctx, s, c); !strings.Contains(res, "on the desktop of Alpine #1") {
			t.Fatalf("%s: %q", c.Function.Name, res)
		}
	}
	for _, cmd := range []string{"ls -la /root", `pgrep -a mousepad || echo \"not running\"`, "which thunar pcmanfm 2>&1"} {
		if res := a.pureRun(ctx, s, shellCall("4", `{"command":"`+cmd+`"}`)); strings.Contains(res, "on the desktop of") {
			t.Fatalf("a check is held: %s: %q", cmd, res)
		}
	}
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "Now add a line to /root/todo.txt."})
	if res := a.pureRun(ctx, s, fileCall("5", pureWriteName, `{"path":"todo.txt","content":"x"}`)); strings.Contains(res, "on the desktop of") {
		t.Fatalf("no desktop named, no hold: %q", res)
	}
}

func TestDeskFindWindow(t *testing.T) {
	wins := []deskWin{{Title: "screen-eval"}, {Title: "/root/greet.txt - Mousepad"}}
	if w, err := deskFindWindow(wins, "mousepad"); err != nil || w.Title != "/root/greet.txt - Mousepad" {
		t.Fatalf("%v %v", w, err)
	}
	if _, err := deskFindWindow(wins, "Firefox"); err == nil || !strings.Contains(err.Error(), `"screen-eval"`) {
		t.Fatalf("missing window names the open ones: %v", err)
	}
}

// open_app raises its new window when it opened behind another; focus finds a window by part of its title.
func TestDeskOpenAppRaisesAndFocus(t *testing.T) {
	old, oldP := deskOps, deskPause
	t.Cleanup(func() { deskOps, deskPause = old, oldP })
	deskPause = func(time.Duration) {}
	f := &winDesk{wins: []deskWin{{Title: "screen-eval", Focused: true}}}
	deskOps = f
	steps, err := deskSteps([]any{map[string]any{"action": "open_app", "app": "mousepad /root/a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	f.onOpen = deskWin{Title: "/root/a.txt - Mousepad"}
	if n, notes := deskRunSteps(context.Background(), "i", steps); n != 1 || len(notes) != 0 {
		t.Fatalf("%d %v", n, notes)
	}
	if len(f.focused) != 1 || f.focused[0] != "/root/a.txt - Mousepad" {
		t.Fatalf("raised: %v", f.focused)
	}
	steps, _ = deskSteps([]any{map[string]any{"action": "focus", "window": "screen"}})
	deskRunSteps(context.Background(), "i", steps)
	if len(f.focused) != 2 || f.focused[1] != "screen-eval" {
		t.Fatalf("focus: %v", f.focused)
	}
	steps, _ = deskSteps([]any{map[string]any{"action": "focus", "window": "Firefox"}})
	if n, notes := deskRunSteps(context.Background(), "i", steps); n != 0 || len(notes) != 1 || !strings.Contains(notes[0], "no window's title holds") {
		t.Fatalf("%d %v", n, notes)
	}
}

type winDesk struct {
	fakeDesk
	wins    []deskWin
	onOpen  deskWin
	focused []string
}

func (w *winDesk) Windows(string) []deskWin { return append([]deskWin(nil), w.wins...) }
func (w *winDesk) Input(_ string, req TermDesktopInputReq) TermDesktopFrameResp {
	switch req.Action {
	case "open_app":
		w.wins = append(w.wins, w.onOpen) // opens behind: not focused
	case "focus":
		w.focused = append(w.focused, req.Text)
	}
	return TermDesktopFrameResp{OK: true}
}

func TestCmdChangesFiles(t *testing.T) {
	for cmd, want := range map[string]bool{
		"mv /root/a.txt /root/b.txt": true, "mkdir -p /root/archive": true, "printf 'x' > /root/c.txt": true,
		"sed -i 's/a/b/' f": true, "cat f && ls -la /root/notes/": false, "which pcmanfm 2>&1": false,
		`pgrep -a mousepad || echo "not running"`: false, "ls /root 2>/dev/null": false,
	} {
		if got := cmdChangesFiles(cmd); got != want {
			t.Errorf("%s: %v", cmd, got)
		}
	}
}
