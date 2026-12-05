package main

import (
	"context"
	"strings"
	"sync"
	"testing"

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
	if res := a.pureRun(withDeclines(context.Background()), s, open); !strings.Contains(res, "New window: xterm.") {
		t.Fatalf("%q", res)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, fileCall("2", pureSActName, `{"steps":[{"action":"click","x":1,"y":1}]}`)); strings.Contains(res, "window") {
		t.Fatalf("a click gets no window line: %q", res)
	}
}
