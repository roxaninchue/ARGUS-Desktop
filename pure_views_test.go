package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func viewCall(name, args string) llm.ToolCall {
	var c llm.ToolCall
	c.ID, c.Type = "v1", "function"
	c.Function.Name = name
	c.Function.Arguments = args
	return c
}

// pureViewApp is a pure chat that is sent the real tool set, with the window event recorded.
func pureViewApp(t *testing.T, mode string) (*App, *session, *[]string) {
	a, s, _ := pureToolApp(t, mode)
	pureToolsHook = func() []llm.Tool { return pureSet() }
	var got []string
	old := viewEmitHook
	viewEmitHook = func(v string) { got = append(got, v) }
	t.Cleanup(func() { viewEmitHook = old })
	return a, s, &got
}

// The pure chat is sent the four, with the old loop's own schemas, and off is the set before them exactly.
func TestPureViewsSent(t *testing.T) {
	set := pureSet()
	for _, n := range pureViewNames {
		if !toolSent(set, n) {
			t.Fatalf("%s not sent", n)
		}
	}
	for _, tl := range set {
		if tl.Function.Name == pureViewName {
			v := tl.Function.Parameters["properties"].(map[string]any)["view"].(map[string]any)["description"].(string)
			for id := range openableViews {
				if !strings.Contains(v, id) {
					t.Fatalf("open_view's view argument doesn't name %s: %q", id, v)
				}
			}
		}
	}
	on, _ := json.Marshal(set)
	pureViewsOn = false
	off := pureSet()
	pureViewsOn = true
	for _, n := range pureViewNames {
		if toolSent(off, n) {
			t.Fatalf("off still sends %s", n)
		}
	}
	offJ, _ := json.Marshal(append(off, pureViewTools()...))
	if string(offJ) != string(on) {
		t.Fatal("on must be the off set plus the four, appended at the end")
	}
	// Earlier stages switched off take the views with them (the stages chain).
	old := pureBrowserOn
	pureBrowserOn = false
	defer func() { pureBrowserOn = old }()
	if toolSent(pureSet(), pureViewName) {
		t.Fatal("views sent with an earlier stage off")
	}
}

// open_view switches the window to every view the frontend has, and says so; chat goes back.
func TestPureOpenViewEveryView(t *testing.T) {
	a, s, got := pureViewApp(t, "ask")
	for _, id := range viewIDs() {
		if id == "design" {
			continue // design opens a design and waits for its preview (design_open.go, fixes0262_test.go)
		}
		*got = (*got)[:0]
		res := a.pureRun(withDeclines(context.Background()), s, viewCall(pureViewName, `{"view":"`+strings.ToUpper(id[:1])+id[1:]+`"}`))
		if len(*got) != 1 || (*got)[0] != id {
			t.Fatalf("open_view %s: emitted %v (%q)", id, *got, res)
		}
		want := "Opened " + openableViews[id] + "."
		if id == "chat" {
			want = "Back in the chat."
		}
		if !strings.HasPrefix(res, want) {
			t.Fatalf("open_view %s: %q", id, res)
		}
	}
}

// ask=true shows the pure chat's own card; a no switches nothing, a yes switches.
func TestPureOpenViewAsks(t *testing.T) {
	a, s, got := pureViewApp(t, "full")
	var cards []string
	answer := false
	pureConfirmHook = func(detail string) bool { cards = append(cards, detail); return answer }
	res := a.pureRun(withDeclines(context.Background()), s, viewCall(pureViewName, `{"view":"accounts","ask":true,"reason":"to connect Google"}`))
	if res != "The user stayed in the chat." || len(*got) != 0 || len(cards) != 1 || cards[0] != "to connect Google" {
		t.Fatalf("declined: %q emitted=%v cards=%v", res, *got, cards)
	}
	answer = true
	res = a.pureRun(withDeclines(context.Background()), s, viewCall(pureViewName, `{"view":"accounts","ask":true}`))
	if !strings.HasPrefix(res, "Opened Accounts.") || len(*got) != 1 || len(cards) != 2 {
		t.Fatalf("approved: %q emitted=%v cards=%v", res, *got, cards)
	}
	// ask=false asks nothing, even in Ask mode: the model asks only when the user didn't ask for the view.
	res = a.pureRun(withDeclines(context.Background()), s, viewCall(pureViewName, `{"view":"music"}`))
	if !strings.HasPrefix(res, "Opened Music.") || len(cards) != 2 {
		t.Fatalf("no ask: %q cards=%v", res, cards)
	}
}

// Bad calls are refused as facts, before anything runs.
func TestPureViewBadCalls(t *testing.T) {
	a, s, got := pureViewApp(t, "full")
	ctx := withDeclines(context.Background())
	for _, c := range []struct{ name, args, want string }{
		{pureViewName, `{}`, "Not run: the call had no view."},
		{pureViewName, `{"view":"  "}`, "Not run: the call had no view."},
		{pureViewName, `not json`, "Not run: the arguments weren't valid JSON."},
		{pureViewName, `{"view":"spreadsheet"}`, "Error: unknown view spreadsheet."},
		{pureMusicName, `{"query":"burna boy"}`, "Not run: the call had no action."},
		{pureMusicOpsName, `{}`, "Not run: the call had no action."},
		{pureVideoOpsName, `{"query":"x"}`, "Not run: the call had no action."},
	} {
		res := a.pureRun(ctx, s, viewCall(c.name, c.args))
		if !strings.HasPrefix(res, c.want) {
			t.Fatalf("%s %s: %q", c.name, c.args, res)
		}
	}
	if len(*got) != 0 {
		t.Fatalf("a bad call switched the window: %v", *got)
	}
}

// Plan mode: music_ops import and fix_tags change files and are refused; opening a view still works.
func TestPureViewsPlanMode(t *testing.T) {
	a, s, got := pureViewApp(t, "full")
	a.prefs.Composer.WorkMode = "plan"
	ctx := withDeclines(context.Background())
	for _, act := range []string{"import", "fix_tags", " Import "} {
		res := a.pureRun(ctx, s, viewCall(pureMusicOpsName, `{"action":"`+act+`","url":"https://youtube.com/playlist?list=x"}`))
		if !strings.HasPrefix(res, "Not run: the chat is in Plan mode") {
			t.Fatalf("plan %s: %q", act, res)
		}
	}
	if res := a.pureRun(ctx, s, viewCall(pureViewName, `{"view":"files"}`)); !strings.HasPrefix(res, "Opened Files.") || len(*got) != 1 {
		t.Fatalf("plan open_view: %q %v", res, *got)
	}
	if pureViewChanges(pureMusicOpsName, map[string]any{"action": "mixes"}) || pureViewChanges(pureMusicName, map[string]any{"action": "import"}) {
		t.Fatal("only music_ops import and fix_tags change files")
	}
}

// A model not sent the tools can't run them.
func TestPureViewsNotSent(t *testing.T) {
	a, s, _ := pureToolApp(t, "full") // sends run_shell alone
	old := viewEmitHook
	var n []string
	viewEmitHook = func(v string) { n = append(n, v) }
	defer func() { viewEmitHook = old }()
	res := a.pureRun(withDeclines(context.Background()), s, viewCall(pureViewName, `{"view":"music"}`))
	if !strings.Contains(res, "no tool called open_view") || len(n) != 0 {
		t.Fatalf("not sent: %q %v", res, n)
	}
}

// The system line names the four, and open_view's clause lists every view.
func TestPureViewsLine(t *testing.T) {
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, append([]string{pureShellName}, pureViewNames...)...)
	if !strings.HasPrefix(line, "Five tools are connected in this chat:") {
		t.Fatalf("line: %s", line)
	}
	for _, want := range []string{"open_view, which switches the app's window to one of its views (", "music_play, which plays", "music_ops, which runs", "and video_ops, which plays videos"} {
		if !strings.Contains(line, want) {
			t.Fatalf("line lacks %q: %s", want, line)
		}
	}
	for id := range openableViews {
		if !strings.Contains(line, id) {
			t.Fatalf("line doesn't name view %s", id)
		}
	}
}
