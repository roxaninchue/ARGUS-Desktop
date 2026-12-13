package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// withFakeNative makes f the active native browser (the engine a user on WebKitGTK or WebView2 has).
func withFakeNative(t *testing.T, nb nativeBrowser) {
	t.Helper()
	t.Setenv("ARGUS_BROWSER_ENGINE", "")
	t.Setenv("ARGUS_BROWSER_MODE", "")
	old := platformNativeBrowser
	platformNativeBrowser = nb
	t.Cleanup(func() { platformNativeBrowser = old })
	oldPause := deskPause
	deskPause = func(time.Duration) {}
	t.Cleanup(func() { deskPause = oldPause })
	if activeNativeBrowser() != nb {
		t.Skip("the saved engine setting picks Chromium here")
	}
}

// Unreleased (phase 2, routing): the browser tool of a browser task works in the task's own tab, even while the
// user has taken over the tab in front; the chat's own call waits for the hand-back as before.
func TestBrowserToolTaskOwnTab(t *testing.T) {
	resetTaskTabs(t)
	f := newFakeTabs()
	withFakeNative(t, f)
	a, _, _ := agentApp(t, "auto", 3)
	old := theApp
	theApp = a
	t.Cleanup(func() { theApp = old })

	b := hostBrowser
	b.mu.Lock()
	oldTaken, oldBack := b.taken, b.handBack
	b.taken, b.handBack = true, make(chan struct{}) // the user has the tab in front
	b.mu.Unlock()
	t.Cleanup(func() { b.mu.Lock(); b.taken, b.handBack = oldTaken, oldBack; b.mu.Unlock() })

	ctx, cancel := context.WithTimeout(withBrowserTask(context.Background(), "gitlab"), 5*time.Second)
	defer cancel()
	out := browserTool(&tools.Env{Ctx: ctx}, map[string]any{"action": "open", "url": "https://gitlab.com/"})
	mine := taskTabOf("gitlab")
	if mine == "" || mine == "1" || !strings.Contains(out, "page in tab "+mine) {
		t.Fatalf("task open: %q (tab %q)", out, mine)
	}
	if f.cur != "1" || f.tabs[0].URL != "https://user.example/inbox" || f.evalsOn("1") != 0 {
		t.Fatalf("the user's tab was touched: front %q, %v, evals %v", f.cur, f.tabs[0], f.evals)
	}
	if out := browserTool(&tools.Env{Ctx: ctx}, map[string]any{"action": "read"}); !strings.Contains(out, "page in tab "+mine) {
		t.Fatalf("task read: %q", out)
	}
	if u := pageURLFor(ctx); u != "https://gitlab.com/" {
		t.Fatalf("task page: %q", u)
	}
	// The chat's call still waits while the user has the browser.
	cctx, ccancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer ccancel()
	if out := browserTool(&tools.Env{Ctx: cctx}, map[string]any{"action": "read"}); !strings.HasPrefix(out, "Stopped:") {
		t.Fatalf("chat call during take-over: %q", out)
	}

	// browser_close from the task closes its tab only.
	if r := a.pureCloseRun(ctx); !strings.Contains(r, "Closed this task's tab (https://gitlab.com/)") {
		t.Fatalf("close: %q", r)
	}
	if taskTabOf("gitlab") != "" || len(f.closed) != 1 || f.closed[0] != mine || f.cur != "1" {
		t.Fatalf("closed %v, session tab %q, front %q", f.closed, taskTabOf("gitlab"), f.cur)
	}
	if r := a.pureCloseRun(ctx); r != "Not closed: this task has no tab open." {
		t.Fatalf("second close: %q", r)
	}
}

// An engine that drives only the tab in front: a task's calls are the chat's (the tab in front, the take-over wait).
func TestBrowserToolFrontOnlyEngine(t *testing.T) {
	resetTaskTabs(t)
	fo := frontOnlyTabs{newFakeTabs()}.asNative()
	withFakeNative(t, fo)
	ctx := withBrowserTask(context.Background(), "gitlab")
	if ownTaskTab(ctx) {
		t.Fatal("front-only engine has no own tabs")
	}
	if nb, err := nativeFor(ctx); err != nil || nb != fo {
		t.Fatalf("nativeFor: %T %v", nb, err)
	}
	if browserTaskCap() != 1 {
		t.Fatal("front-only engine runs one at a time")
	}
}

func TestTaskCapFor(t *testing.T) {
	for _, c := range []struct {
		cpus int
		mem  float64
		want int
	}{{16, 32, 4}, {8, 8, 4}, {8, 7.8, 2}, {4, 4, 2}, {2, 32, 1}, {1, 0, 1}, {8, 0, 4}} {
		if got := taskCapFor(c.cpus, c.mem); got != c.want {
			t.Errorf("taskCapFor(%d, %g) = %d, want %d", c.cpus, c.mem, got, c.want)
		}
	}
}

// Unreleased: browser tasks in different sessions run side by side up to the cap; the same session twice, a task
// past the cap, or a second task on a front-only engine is not started and the result says why.
func TestBrowserTaskParallel(t *testing.T) {
	a, s, release := agentApp(t, "auto", 6)
	pureToolsHook = func() []llm.Tool {
		return append(append(append(pureWriteSet(), pureBrowserTools()...), pureSecretTools()...), pureWebTools()...)
	}
	browserParallelHook = func() (bool, string) { return true, "" }
	browserTaskCapHook = func() int { return 2 }
	t.Cleanup(func() { browserParallelHook, browserTaskCapHook = nil, nil })

	if r := a.browserTaskStart(s, `{"goal":"list my projects","session":"gitlab"}`); !strings.HasPrefix(r, "Started browser task") {
		t.Fatalf("first: %q", r)
	}
	if r := a.browserTaskStart(s, `{"goal":"check the balance","session":"bank"}`); !strings.HasPrefix(r, "Started browser task") {
		t.Fatalf("second session, side by side: %q", r)
	}
	if r := a.browserTaskStart(s, `{"goal":"more","session":"gitlab"}`); !strings.Contains(r, "already working in session \"gitlab\"") {
		t.Fatalf("same session: %q", r)
	}
	r := a.browserTaskStart(s, `{"goal":"read the news","session":"news"}`)
	if !strings.HasPrefix(r, "Not started: 2 browser tasks run at once on this computer and 2 are running") || !strings.Contains(r, "browser-gitlab") || !strings.Contains(r, "browser-bank") {
		t.Fatalf("past the cap: %q", r)
	}
	browserParallelHook = func() (bool, string) { return false, "WKWebView" }
	if r := a.browserTaskStart(s, `{"goal":"read the news","session":"news"}`); !strings.Contains(r, "WKWebView runs one browser task at a time") {
		t.Fatalf("front-only engine: %q", r)
	}
	close(release)
	waitUntil(t, "the tasks to finish", func() bool {
		for _, v := range a.agents.List("") {
			if agents.Active(v.Status) {
				return false
			}
		}
		return true
	})
	browserParallelHook = func() (bool, string) { return true, "" }
	if r := a.browserTaskStart(s, `{"goal":"read the news","session":"news"}`); !strings.HasPrefix(r, "Started browser task") {
		t.Fatalf("after the others: %q", r)
	}
}

// The report names the page the task's own tab ended on, not the user's tab in front.
func TestBrowserTaskEndOwnTab(t *testing.T) {
	resetTaskTabs(t)
	f := newFakeTabs()
	withFakeNative(t, f)
	ctx := withBrowserTask(context.Background(), "gitlab")
	nb, err := browserFor(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	if err := nb.Navigate("https://gitlab.com/dashboard"); err != nil {
		t.Fatal(err)
	}
	line := browserTaskEnd(agents.View{Handle: "browser-gitlab", Session: "gitlab"})
	if !strings.Contains(line, `Browser session "gitlab" ended on https://gitlab.com/dashboard`) || strings.Contains(line, "user.example") {
		t.Fatalf("%q", line)
	}
}

// A browser task's tool calls carry its session (so they reach its tab); a plain agent's carry none.
func TestAgentExecMarksBrowserTask(t *testing.T) {
	a, _, _ := agentApp(t, "autopilot", 3)
	pureToolsHook = func() []llm.Tool {
		return append(append(append(pureWriteSet(), pureBrowserTools()...), pureSecretTools()...), pureWebTools()...)
	}
	var got []string
	old := pureBrowserHook
	pureBrowserHook = func(ctx context.Context, act string, _ map[string]any) string {
		got = append(got, browserTaskOf(ctx))
		return "Page: https://gitlab.com/\nok"
	}
	t.Cleanup(func() { pureBrowserHook = old })
	ag := &agents.Agent{Handle: "browser-gitlab", Session: "gitlab", Scope: browserTaskScope, Folder: a.prefs.Folder}
	_ = a.agentExec(context.Background(), ag, pureBReadName, `{}`)
	plain := &agents.Agent{Handle: "w", Scope: browserTaskScope, Folder: a.prefs.Folder}
	_ = a.agentExec(context.Background(), plain, pureBReadName, `{}`)
	// Any other agent works in a tab of its own too, named after it (browser_tabguard.go), on an engine that can
	// address a tab that isn't in front.
	if len(got) != 2 || got[0] != "gitlab" || got[1] != "agent-w" {
		t.Fatalf("sessions seen: %q", got)
	}
}

// Finn, 2026-12-12: the same workflow several times on one site runs side by side. Tasks that name no session get
// the site's name, then site-2, site-3 … each with a tab of its own; a session named on purpose that is busy is
// still refused, and a freed name is used again.
func TestBrowserTaskSameSiteSideBySide(t *testing.T) {
	a, s, release := agentApp(t, "auto", 6)
	pureToolsHook = func() []llm.Tool {
		return append(append(append(pureWriteSet(), pureBrowserTools()...), pureSecretTools()...), pureWebTools()...)
	}
	browserParallelHook = func() (bool, string) { return true, "" }
	browserTaskCapHook = func() int { return 4 }
	t.Cleanup(func() { browserParallelHook, browserTaskCapHook = nil, nil })

	for i, want := range []string{`session "amazon")`, `session "amazon-2")`, `session "amazon-3")`} {
		r := a.browserTaskStart(s, fmt.Sprintf(`{"goal":"price item %d","start_url":"https://www.amazon.com/dp/%d"}`, i, i))
		if !strings.HasPrefix(r, "Started browser task") || !strings.Contains(r, want) {
			t.Fatalf("task %d: %q (want %s)", i, r, want)
		}
	}
	if r := a.browserTaskStart(s, `{"goal":"one more","session":"amazon"}`); !strings.Contains(r, `already working in session "amazon"`) {
		t.Fatalf("a busy session named on purpose: %q", r)
	}
	sessions := map[string]bool{}
	for _, v := range a.agents.List("") {
		if agents.Active(v.Status) {
			if sessions[v.Session] {
				t.Fatalf("two running tasks share session %q", v.Session)
			}
			sessions[v.Session] = true
		}
	}
	if len(sessions) != 3 {
		t.Fatalf("running sessions: %v", sessions)
	}
	close(release)
	waitUntil(t, "the tasks to finish", func() bool {
		for _, v := range a.agents.List("") {
			if agents.Active(v.Status) {
				return false
			}
		}
		return true
	})
	if r := a.browserTaskStart(s, `{"goal":"again","start_url":"https://amazon.com"}`); !strings.Contains(r, `session "amazon")`) {
		t.Fatalf("the freed name: %q", r)
	}
}

func TestFreeBrowserSessionLongName(t *testing.T) {
	a, s, release := agentApp(t, "auto", 2)
	defer close(release)
	pureToolsHook = func() []llm.Tool { return append(pureWriteSet(), pureBrowserTools()...) }
	browserParallelHook = func() (bool, string) { return true, "" }
	browserTaskCapHook = func() int { return 4 }
	t.Cleanup(func() { browserParallelHook, browserTaskCapHook = nil, nil })
	long := strings.Repeat("a", 32)
	if got := a.freeBrowserSession(long); got != long {
		t.Fatalf("nothing running: %q", got)
	}
	if r := a.browserTaskStart(s, `{"goal":"x","session":"`+long+`"}`); !strings.HasPrefix(r, "Started browser task") {
		t.Fatalf("start: %q", r)
	}
	got := a.freeBrowserSession(long)
	if got != strings.Repeat("a", 28)+"-2" || len(got) > 32 || strings.Contains(got, "…") {
		t.Fatalf("busy long name: %q", got)
	}
}

// The schema says several browser tasks run at once and that independent parts each get one (Finn, 2026-12-12:
// he never saw Argus use more than one tab).
func TestBrowserTaskSchemaSaysSideBySide(t *testing.T) {
	b, _ := json.Marshal(pureBrowserTaskTool())
	d := string(b)
	for _, w := range []string{"Several browser tasks run at once", "a browser tab of its own", "one browser_task per part in the same reply", "its own session"} {
		if !strings.Contains(d, w) {
			t.Errorf("schema lacks %q", w)
		}
	}
}
