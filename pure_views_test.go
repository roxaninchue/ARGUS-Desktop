package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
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

// The two are sent, off is the set before them exactly, and they stay small: their schemas go with every call.
func TestPureViewsSent(t *testing.T) {
	set := pureSet()
	if !toolSent(set, pureViewName) || !toolSent(set, pureMediaName) {
		t.Fatal("open_view and media not sent")
	}
	for _, old := range []string{"music_play", "music_ops", "video_ops"} {
		if toolSent(set, old) {
			t.Fatalf("%s sent: the pure chat reaches it through media", old)
		}
	}
	on, _ := json.Marshal(set)
	pureViewsOn = false
	off := pureSet()
	pureViewsOn = true
	offJ, _ := json.Marshal(append(off, pureViewTools()...))
	if string(offJ) != string(on) || len(set) != len(off)+2 {
		t.Fatal("on must be the off set plus the two, appended at the end")
	}
	w, _ := json.Marshal(pureViewTools())
	if len(w) > 1400 {
		t.Fatalf("view and media schemas are %d bytes; keep them under 1400 (every call sends them)", len(w))
	}
	// The same bytes every turn (the provider's prompt cache).
	w2, _ := json.Marshal(pureViewTools())
	if string(w) != string(w2) {
		t.Fatal("schemas differ between turns")
	}
	// Every view the frontend has is in the enum.
	enum := set[len(set)-2].Function.Parameters["properties"].(map[string]any)["view"].(map[string]any)["enum"].([]string)
	if len(enum) != len(openableViews) {
		t.Fatalf("view enum %v", enum)
	}
	old := pureBrowserOn
	pureBrowserOn = false
	defer func() { pureBrowserOn = old }()
	if toolSent(pureSet(), pureViewName) {
		t.Fatal("views sent with an earlier stage off")
	}
}

// Every media action reaches the old loop's tool that handles it, and each action that tool takes is offered.
func TestPureMediaTarget(t *testing.T) {
	for _, c := range []struct{ kind, action, want string }{
		{"music", "play", "music_play"}, {"", "play", "music_play"}, {"MUSIC", "volume", "music_play"},
		{"music", "dj", "music_ops"}, {"", "import", "music_ops"}, {"music", "fix_tags", "music_ops"},
		{"video", "play", "video_ops"}, {"video", "subtitles", "video_ops"}, {"", "recap", "video_ops"},
		{"video", "dj", ""}, {"music", "recap", ""}, {"music", "explode", ""}, {"radio", "play", ""},
	} {
		if got, why := pureMediaTarget(c.kind, c.action); got != c.want || (got == "") == (why == "") {
			t.Fatalf("%s %s: %q %q", c.kind, c.action, got, why)
		}
	}
	// Each old tool's own action list names every action media sends it (so none is refused by its handler).
	for tool, acts := range map[string][]string{"music_play": pureMusicPlayActs, "music_ops": pureMusicOpsActs, "video_ops": pureVideoActs} {
		var b []byte
		for _, d := range tools.All() {
			if d.Function.Name == tool {
				b, _ = json.Marshal(d)
			}
		}
		if b == nil {
			t.Fatalf("%s isn't registered", tool)
		}
		for _, act := range acts {
			if !strings.Contains(string(b), act) {
				t.Fatalf("%s doesn't take %s", tool, act)
			}
		}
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
		{pureMediaName, `{"kind":"music","query":"burna boy"}`, "Not run: the call had no action."},
		{pureMediaName, `{"kind":"video","action":"dj"}`, "Not run: video has no action dj."},
		{pureMediaName, `{"kind":"radio","action":"play"}`, "Not run: kind is music or video."},
		{pureMediaName, `{"action":"explode"}`, "Not run: music has no action explode."},
		{pureMediaName, `[1]`, "Not run: the arguments weren't valid JSON."},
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

// media reaches the real player handlers (read-only actions here).
func TestPureMediaRuns(t *testing.T) {
	a, s, _ := pureViewApp(t, "ask")
	ctx := withDeclines(context.Background())
	for _, args := range []string{`{"kind":"music","action":"now"}`, `{"action":"mixes"}`, `{"kind":"video","action":"series"}`} {
		res := a.pureRun(ctx, s, viewCall(pureMediaName, args))
		if strings.HasPrefix(res, "Not run") || strings.Contains(res, "no tool called") || strings.TrimSpace(res) == "" {
			t.Fatalf("%s: %q", args, res)
		}
	}
}

// Plan mode: music import and fix_tags change files and are refused; opening a view still works.
func TestPureViewsPlanMode(t *testing.T) {
	a, s, got := pureViewApp(t, "full")
	a.prefs.Composer.WorkMode = "plan"
	ctx := withDeclines(context.Background())
	for _, act := range []string{"import", "fix_tags", " Import "} {
		res := a.pureRun(ctx, s, viewCall(pureMediaName, `{"kind":"music","action":"`+act+`","url":"https://youtube.com/playlist?list=x"}`))
		if !strings.HasPrefix(res, "Not run: the chat is in Plan mode") {
			t.Fatalf("plan %s: %q", act, res)
		}
	}
	if res := a.pureRun(ctx, s, viewCall(pureViewName, `{"view":"files"}`)); !strings.HasPrefix(res, "Opened Files.") || len(*got) != 1 {
		t.Fatalf("plan open_view: %q %v", res, *got)
	}
	if pureViewChanges("music_ops", "mixes") || pureViewChanges("music_play", "import") || !pureViewChanges("music_ops", "import") {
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
	for _, c := range []llm.ToolCall{viewCall(pureViewName, `{"view":"music"}`), viewCall(pureMediaName, `{"action":"play"}`)} {
		if res := a.pureRun(withDeclines(context.Background()), s, c); !strings.Contains(res, "no tool called "+c.Function.Name) || len(n) != 0 {
			t.Fatalf("not sent: %q %v", res, n)
		}
	}
}

// The system line names the two, one short clause each.
func TestPureViewsLine(t *testing.T) {
	line := pureToolsLine(pureTerm{Shell: "bash", OS: "Linux"}, pureShellName, pureViewName, pureMediaName)
	if !strings.HasPrefix(line, "Three tools are connected in this chat:") ||
		!strings.Contains(line, "open_view, which switches the app's window to one of its views") ||
		!strings.Contains(line, "and media, which plays and controls music and video in the app's players") {
		t.Fatalf("line: %s", line)
	}
}
