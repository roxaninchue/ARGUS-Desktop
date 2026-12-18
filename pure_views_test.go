package main

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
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
	a.SetStoreApps(storeAppIDs) // the players and the app views are Store apps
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
	if len(w) > 1460 { // 1400 until close=true (Unreleased, about 60 bytes)
		t.Fatalf("view and media schemas are %d bytes; keep them under 1460 (every call sends them)", len(w))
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
		{"music", "download", "media_download"}, {"video", "download", "media_download"}, {"", "download", "media_download"},
		{"radio", "download", ""}, {"video", "dj", ""}, {"music", "recap", ""}, {"music", "explode", ""}, {"radio", "play", ""},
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
	for _, act := range []string{"import", "fix_tags", " Import ", "download"} {
		res := a.pureRun(ctx, s, viewCall(pureMediaName, `{"kind":"music","action":"`+act+`","url":"https://youtube.com/playlist?list=x"}`))
		if !strings.HasPrefix(res, "Not run: the chat is in Plan mode") {
			t.Fatalf("plan %s: %q", act, res)
		}
	}
	if res := a.pureRun(ctx, s, viewCall(pureViewName, `{"view":"files"}`)); !strings.HasPrefix(res, "Opened Files.") || len(*got) != 1 {
		t.Fatalf("plan open_view: %q %v", res, *got)
	}
	if !pureViewChanges("media_download", "download") || pureViewChanges("music_ops", "mixes") || pureViewChanges("music_play", "import") || !pureViewChanges("music_ops", "import") {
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

// A playlist or mix by name reaches the player's playlist argument (not matched as song words), and the player's
// reply names media's actions, not the old loop's tools.
func TestPureMediaPlaylist(t *testing.T) {
	a, s, _ := pureViewApp(t, "ask")
	res := a.pureRun(withDeclines(context.Background()), s, viewCall(pureMediaName, `{"kind":"music","action":"play","playlist":"Zz Nowhere Mix"}`))
	if !strings.Contains(res, "No playlist or mix called \u201cZz Nowhere Mix\u201d") || !strings.Contains(res, "media mixes") {
		t.Fatalf("playlist: %q", res)
	}
	sch, _ := json.Marshal(pureViewTools()[1])
	for _, f := range []string{`"playlist"`, "autoplay", "smart_downloads", "data_saver", "download"} {
		if !strings.Contains(string(sch), f) {
			t.Fatalf("media schema doesn't name %s", f)
		}
	}
}

// Every reply line in the player's source that names an old-loop tool reads as media's actions once rewritten.
func TestPureMediaSays(t *testing.T) {
	src, err := os.ReadFile("internal/media/ops.go")
	if err != nil {
		t.Fatal(err)
	}
	old := regexp.MustCompile(`\b(music_play|music_ops|video_ops|media_download)\b`)
	n := 0
	for _, ln := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "//") || !strings.Contains(ln, `"`) || !old.MatchString(ln) {
			continue
		}
		n++
		if got := pureMediaSays.Replace(ln); old.MatchString(got) {
			t.Fatalf("still names an old tool: %s", got)
		}
	}
	if n < 5 {
		t.Fatalf("only %d reply lines found; the check isn't reading ops.go", n)
	}
	if got := pureMediaSays.Replace("Use music_ops mixes; call media_download again; (video_ops translate_subtitles)"); got != "Use media mixes; call media download again; (media translate_subtitles)" {
		t.Fatalf("%q", got)
	}
}

// download asks first (outside Full access); a no downloads nothing; bad calls are refused; the call becomes
// media_download's items.
func TestPureMediaDownload(t *testing.T) {
	a, s, _ := pureViewApp(t, "ask")
	var cards []string
	pureConfirmHook = func(detail string) bool { cards = append(cards, detail); return false }
	res := a.pureRun(withDeclines(context.Background()), s, viewCall(pureMediaName, `{"kind":"music","action":"download","query":"Burna Boy - Last Last; Tems - Free Mind"}`))
	if res != "Not run: the user declined the download." || len(cards) != 1 || cards[0] != "Burna Boy - Last Last\nTems - Free Mind" {
		t.Fatalf("declined: %q %v", res, cards)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, viewCall(pureMediaName, `{"action":"download"}`)); !strings.HasPrefix(res, "Not run: download needs query") || len(cards) != 1 {
		t.Fatalf("empty: %q", res)
	}
	m := map[string]any{"kind": "video", "action": "download", "query": " a ; ;b", "id": "x1, y2", "quality": "720", "level": 3.0}
	if why := pureDownloadArgs(m); why != "" {
		t.Fatal(why)
	}
	b, _ := json.Marshal(m)
	if string(b) != `{"items":[{"query":"a"},{"query":"b"},{"id":"x1"},{"id":"y2"}],"kind":"video","quality":"720"}` {
		t.Fatalf("items: %s", b)
	}
	m = map[string]any{"query": "a"}
	pureDownloadArgs(m)
	if m["kind"] != "audio" {
		t.Fatalf("music downloads audio: %v", m)
	}
}
