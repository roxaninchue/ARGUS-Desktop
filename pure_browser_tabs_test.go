package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// tabsWorld is a browser with these tabs, looks for the ones that can be read from behind, and closes recorded.
func tabsWorld(t *testing.T, current string, tabs []BrowserTab, looks map[string]tabLook) *[]string {
	t.Helper()
	closed := []string{}
	oldV, oldL, oldC := tabsViewHook, tabLookHook, tabsCloseHook
	t.Cleanup(func() { tabsViewHook, tabLookHook, tabsCloseHook = oldV, oldL, oldC })
	tabsViewHook = func() BrowserView {
		var left []BrowserTab
		for _, tb := range tabs {
			gone := false
			for _, c := range closed {
				gone = gone || c == tb.ID
			}
			if !gone {
				left = append(left, tb)
			}
		}
		return BrowserView{OK: true, Tabs: left, Current: current}
	}
	tabLookHook = func(ctx context.Context, id string) (tabLook, bool) {
		l, ok := looks[id]
		return l, ok
	}
	tabsCloseHook = func(id string) { closed = append(closed, id) }
	return &closed
}

func TestTabsToolSent(t *testing.T) {
	if !toolSent(pureSet(), pureBTabsName) || !isPureBrowser(pureBTabsName) {
		t.Fatal("browser_tabs isn't sent and routed with the browser tools")
	}
	b, _ := json.Marshal(pureBTabsTools())
	d := strings.ToLower(string(b))
	for _, x := range []string{"never", "must", "always", "should", "use this", "when to", "don't", "prefer"} {
		if strings.Contains(d, x) {
			t.Errorf("schema gives an instruction (%q)", x)
		}
	}
	if pureBrowserResolve("browsertabs") != pureBTabsName || pureBrowserResolve("cleanuptabs") != pureBTabsName {
		t.Fatal("aliases")
	}
	if pureBrowserResolve("closetab") != pureBCloseName {
		t.Fatal("closetab is still browser_close (the tab in front)")
	}
	pureBTabsOn = false
	defer func() { pureBTabsOn = true }()
	if toolSent(pureSet(), pureBTabsName) {
		t.Fatal("sent while off")
	}
}

func TestTabsListShowsWhatDecides(t *testing.T) {
	a, _, release := agentApp(t, "auto", 3)
	defer close(release)
	resetTaskTabs(t)
	markAgentTab("t2")
	t.Cleanup(func() { forgetAgentTab("t2") })
	setTaskTab("gitlab", "t3")
	setTaskTab("news", "t4")
	pureToolsHook = func() []llm.Tool { return append(pureWriteSet(), pureBrowserTools()...) }
	browserParallelHook = func() (bool, string) { return true, "" }
	browserTaskCapHook = func() int { return 4 }
	t.Cleanup(func() { browserParallelHook, browserTaskCapHook = nil, nil })
	tabsWorld(t, "t1", []BrowserTab{
		{ID: "t1", URL: "https://mail.example/compose", Title: "New message"},
		{ID: "t2", URL: "https://docs.example/api", Title: "API docs"},
		{ID: "t3", URL: "https://gitlab.com/x", Title: "Merge requests"},
		{ID: "t4", URL: "https://news.example/", Title: "News"},
		{ID: "zz-1", URL: "https://old.example/", Title: "Old page"},
		{ID: "t6", URL: "about:blank", Title: ""},
	}, map[string]tabLook{
		"t1": {Text: "To: dana@example.com Subject: Q3 numbers", Typed: 2, Forms: 1},
		"t2": {Text: "Authentication. Every request carries a token…"},
		"t3": {Text: "Merge requests 3 open"},
		"t4": {Text: "Live: match at 20:00", Playing: true},
		"t6": {},
	})
	// a browser task still working in session gitlab; news's task is not running
	h, _, err := a.agents.DispatchAgent(&agents.Agent{Handle: "browser-gitlab", Task: "x", Session: "gitlab", Conv: "c", Folder: a.prefs.Folder, Scope: browserTaskScope})
	if err != nil {
		t.Fatal(err)
	}
	if v, _ := a.agents.Get(h); !agents.Active(v.Status) {
		t.Fatalf("task not running: %s", v.Status)
	}
	r := a.pureTabsRun(context.Background(), map[string]any{})
	for _, w := range []string{
		"6 tab(s):",
		`1. id t1 · "New message" · https://mail.example/compose · in front, the user's, 2 field(s) with typed text not sent`,
		"text: To: dana@example.com Subject: Q3 numbers",
		`2. id t2 · "API docs" · https://docs.example/api · opened by `,
		`3. id t3 · "Merge requests" · https://gitlab.com/x · browser task "` + h + `" is still working in it`,
		`4. id t4 · "News" · https://news.example/ · opened by browser task session "news" (finished), playing sound or video`,
		`5. id zz-1 · "Old page" · https://old.example/ · the user's, asleep`,
		`6. id t6 · "untitled" · blank · the user's`,
		"Tabs without a text line couldn't be read from behind",
	} {
		if !strings.Contains(r, w) {
			t.Errorf("list lacks %q:\n%s", w, r)
		}
	}
}

func TestTabsCloseSafely(t *testing.T) {
	a, _, release := agentApp(t, "auto", 3)
	defer close(release)
	resetTaskTabs(t)
	setTaskTab("gitlab", "t3")
	pureToolsHook = func() []llm.Tool { return append(pureWriteSet(), pureBrowserTools()...) }
	closed := tabsWorld(t, "t1", []BrowserTab{
		{ID: "t1", URL: "https://a.example/", Title: "A"},
		{ID: "t2", URL: "https://b.example/", Title: "B"},
		{ID: "t3", URL: "https://gitlab.com/x", Title: "GL"},
	}, nil)
	h, _, err := a.agents.DispatchAgent(&agents.Agent{Handle: "browser-gitlab", Task: "x", Session: "gitlab", Conv: "c", Folder: a.prefs.Folder, Scope: browserTaskScope})
	if err != nil {
		t.Fatal(err)
	}
	r := a.pureTabsRun(context.Background(), map[string]any{"action": "close", "ids": []any{"t2", "t3", "t2", "nope"}})
	if strings.Join(*closed, ",") != "t2" {
		t.Fatalf("closed %v (a working task's tab, a repeat or an unknown id was closed)", *closed)
	}
	for _, w := range []string{`Closed 1 tab(s): "B".`, `Not closed: "GL" (browser task "` + h + `" is working in it).`, "No tab with id nope", "2 tab(s) open now."} {
		if !strings.Contains(r, w) {
			t.Errorf("lacks %q: %s", w, r)
		}
	}
	if r := a.pureTabsRun(context.Background(), map[string]any{"action": "close"}); !strings.HasPrefix(r, "Not closed: the call had no ids.") {
		t.Fatalf("no ids: %q", r)
	}
	if r := a.pureTabsRun(context.Background(), map[string]any{"ids": []any{"t1"}}); !strings.HasPrefix(r, "Not done: ids were given without an action.") || len(*closed) != 1 {
		t.Fatalf("ids without action must not close: %q", r)
	}
	if r := a.pureTabsRun(context.Background(), map[string]any{"action": "close", "ids": "t1, t9"}); !strings.Contains(r, `Closed 1 tab(s): "A".`) || !strings.Contains(r, "No tab with id t9") {
		t.Fatalf("comma ids: %q", r)
	}
	if r := a.pureTabsRun(context.Background(), map[string]any{"action": "wipe"}); !strings.HasPrefix(r, "Not done: browser_tabs does list, close, profiles or forget_profile") {
		t.Fatalf("unknown action: %q", r)
	}
}

func TestTabsNoBrowser(t *testing.T) {
	a, _, _ := pureBrowserApp(t, "auto")
	old := tabsViewHook
	defer func() { tabsViewHook = old }()
	tabsViewHook = func() BrowserView { return BrowserView{} }
	if r := a.pureTabsRun(context.Background(), map[string]any{"action": "list"}); r != "The browser isn't open: no tabs." {
		t.Fatalf("%q", r)
	}
	tabsViewHook = func() BrowserView { return BrowserView{OK: true} }
	if r := a.pureTabsRun(context.Background(), map[string]any{}); r != "The browser has no tabs open." {
		t.Fatalf("%q", r)
	}
}

// ---------------- close_view ----------------

func TestCloseView(t *testing.T) {
	a, s := pureWebApp(t, "auto")
	var got []string
	old := viewCloseHook
	viewCloseHook = func(v string) { got = append(got, v) }
	t.Cleanup(func() { viewCloseHook = old })
	run := func(args string) string {
		return a.pureViewRun(context.Background(), s, acall(pureCloseViewName, args))
	}
	if r := run(`{"view":"browser"}`); !strings.HasPrefix(r, "Closed Browser. Its tabs stay open") {
		t.Fatalf("%q", r)
	}
	if r := run(`{"view":"Music"}`); r != "Closed Music." {
		t.Fatalf("%q", r)
	}
	for _, c := range []struct{ args, want string }{
		{`{"view":"chat"}`, "Not closed: the chat isn't closed from the chat."},
		{`{"view":"spreadsheet"}`, "Not closed: there is no view spreadsheet."},
		{`{}`, "Not closed: the call had no view."},
		{`not json`, "Not run: the arguments weren't valid JSON."},
	} {
		if r := run(c.args); !strings.HasPrefix(r, c.want) {
			t.Errorf("%s: %q", c.args, r)
		}
	}
	// open_view close=true is the same; close_view is not a schema of its own
	if r := a.pureViewRun(context.Background(), s, acall(pureViewName, `{"view":"terminal","close":true}`)); r != "Closed Terminal." {
		t.Fatalf("open_view close: %q", r)
	}
	if strings.Join(got, ",") != "browser,music,terminal" {
		t.Fatalf("emitted %v", got)
	}
	for _, tl := range pureViewTools() {
		if tl.Function.Name == pureCloseViewName {
			t.Fatal("close_view sent as its own schema")
		}
	}
	if !isPureView(pureCloseViewName) {
		t.Fatal("close_view by name isn't routed")
	}
	var names []string
	for _, tl := range pureSet() {
		names = append(names, tl.Function.Name)
	}
	fixed, _ := pureFixCalls([]llm.ToolCall{acall(pureCloseViewName, `{"view":"files"}`)}, names...)
	if r := a.pureRun(context.Background(), s, fixed[0]); r != "Closed Files." {
		t.Fatalf("close_view through the chat (as %s): %q", fixed[0].Function.Name, r)
	}
	viewCloseHook = nil
	a.ctx = nil
	if r := run(`{"view":"browser"}`); r != "Not closed: there is no window here." {
		t.Fatalf("no window: %q", r)
	}
}

// The old chat loop's open_view takes close=true too (the pure chat had it alone).
func TestOldLoopOpenViewClose(t *testing.T) {
	a := testApp(t)
	oldApp := theApp
	theApp = a
	t.Cleanup(func() { theApp = oldApp })
	var got []string
	old := viewCloseHook
	viewCloseHook = func(v string) { got = append(got, v) }
	t.Cleanup(func() { viewCloseHook = old })
	e := &tools.Env{Yolo: true}
	if r := tools.Run(e, "open_view", `{"view":"browser","close":true}`); r != "Closed Browser. Its tabs stay open for next time." {
		t.Fatalf("browser: %q", r)
	}
	if r := tools.Run(e, "open_view", `{"view":"music","close":true}`); r != "Closed Music." {
		t.Fatalf("music: %q", r)
	}
	if r := tools.Run(e, "open_view", `{"view":"chat","close":true}`); !strings.HasPrefix(r, "Not closed") {
		t.Fatalf("chat: %q", r)
	}
	if strings.Join(got, ",") != "browser,music" {
		t.Fatalf("emitted %v", got)
	}
}

// brief=true: id, title, address, profile and a one-line status per tab; no tab is read, so no text previews.
func TestTabsListBrief(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	resetTaskTabs(t)
	markAgentTab("t2")
	setTaskTab("news", "t3")
	looked := 0
	tabsWorld(t, "t1", []BrowserTab{
		{ID: "t1", URL: "https://mail.example/compose", Title: "New message"},
		{ID: "t2", URL: "https://docs.example/api", Title: "API docs", Profile: "work-2"},
		{ID: "t3", URL: "about:blank", Title: ""},
	}, nil)
	tabLookHook = func(context.Context, string) (tabLook, bool) {
		looked++
		return tabLook{Text: "SECRET PREVIEW", Typed: 1}, true
	}
	a := &App{}
	for _, m := range []map[string]any{{"action": "list", "brief": true}, {"brief": "true"}, {"action": "brief"}} {
		r := a.pureTabsRun(context.Background(), m)
		for _, w := range []string{
			"3 tab(s):",
			`- id t1 · "New message" · https://mail.example/compose · profile default · in front, the user's`,
			`- id t2 · "API docs" · https://docs.example/api · profile work-2 · opened by `,
			`- id t3 · "untitled" · blank · profile default · opened by browser task session "news" (finished)`,
		} {
			if !strings.Contains(r, w) {
				t.Errorf("%v: brief list lacks %q:\n%s", m, w, r)
			}
		}
		if strings.Contains(r, "text:") || strings.Contains(r, "SECRET") || strings.Contains(r, "typed") || len(strings.Split(r, "\n")) != 4 {
			t.Errorf("%v: brief list has more than one line per tab:\n%s", m, r)
		}
	}
	if looked != 0 {
		t.Fatalf("brief read %d tab(s)", looked)
	}
	// Without brief, the full list is unchanged (it reads the tabs).
	if r := a.pureTabsRun(context.Background(), map[string]any{"action": "list"}); !strings.Contains(r, "text: SECRET PREVIEW") {
		t.Fatalf("full list:\n%s", r)
	}
	// The schema offers it, optional.
	p := pureBTabsTools()[0].Function.Parameters["properties"].(map[string]any)
	if _, ok := p["brief"]; !ok {
		t.Fatal("browser_tabs has no brief")
	}
}
