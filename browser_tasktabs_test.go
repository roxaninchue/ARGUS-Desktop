package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTabs is a native browser with tabs and no window: scripts "run" in a tab and say which one, so a test sees
// where each browser call landed. front=false engines (frontOnly) can't address a tab behind the one in front.
type fakeTabs struct {
	mu      sync.Mutex
	tabs    []BrowserTab
	cur     string
	next    int
	evals   []string // tab id of each script run
	navs    []string // "id url" of each load
	shots   []string
	closed  []string
	popupOn int // a click in this tab opens a new tab (0 = none)
}

type frontOnlyTabs struct{ *fakeTabs }

func newFakeTabs() *fakeTabs {
	f := &fakeTabs{}
	f.next = 1
	f.tabs = []BrowserTab{{ID: "1", URL: "https://user.example/inbox", Title: "Inbox"}}
	f.cur = "1"
	return f
}

func (f *fakeTabs) Name() string                             { return "Fake" }
func (f *fakeTabs) Available() bool                          { return true }
func (f *fakeTabs) Ensure(func()) error                      { return nil }
func (f *fakeTabs) SetBounds(int, int, int, int, bool) error { return nil }
func (f *fakeTabs) SetInteractive(bool)                      {}
func (f *fakeTabs) Stop()                                    {}

func (f *fakeTabs) Tabs() ([]BrowserTab, string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]BrowserTab(nil), f.tabs...), f.cur, false
}

func (f *fakeTabs) add(u string, front bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	id := strconv.Itoa(f.next)
	f.tabs = append(f.tabs, BrowserTab{ID: id, URL: u})
	if front {
		f.cur = id
	}
	return id
}

func (f *fakeTabs) NewTab(u string) (string, error) {
	return f.add(firstNonEmpty(u, "about:blank"), true), nil
}
func (f *fakeTabs) NewTabBehind(u string) (string, error) {
	return f.add(firstNonEmpty(u, "about:blank"), false), nil
}

func (f *fakeTabs) SwitchTab(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cur = id
	return nil
}

func (f *fakeTabs) CloseTab(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
	for i, t := range f.tabs {
		if t.ID == id {
			f.tabs = append(f.tabs[:i], f.tabs[i+1:]...)
			break
		}
	}
	if f.cur == id && len(f.tabs) > 0 {
		f.cur = f.tabs[0].ID
	}
	return nil
}

func (f *fakeTabs) Navigate(u string) error     { return f.NavigateTab("", u) }
func (f *fakeTabs) Nav(string) error            { return nil }
func (f *fakeTabs) NavTab(string, string) error { return nil }

func (f *fakeTabs) NavigateTab(id, u string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == "" {
		id = f.cur
	}
	for i := range f.tabs {
		if f.tabs[i].ID == id {
			f.tabs[i].URL = u
			f.navs = append(f.navs, id+" "+u)
			return nil
		}
	}
	return errors.New("tab not found")
}

func (f *fakeTabs) TabLoading(id string) (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, t := range f.tabs {
		if t.ID == id {
			return false, true
		}
	}
	return false, false
}

func (f *fakeTabs) EvalJS(ctx context.Context, expr string) (string, error) {
	return f.EvalJSTab(ctx, "", expr)
}

func (f *fakeTabs) EvalJSTab(_ context.Context, id, expr string) (string, error) {
	f.mu.Lock()
	if id == "" {
		id = f.cur
	}
	u := ""
	for _, t := range f.tabs {
		if t.ID == id {
			u = t.URL
		}
	}
	f.evals = append(f.evals, id)
	popup := f.popupOn != 0 && strconv.Itoa(f.popupOn) == id && strings.Contains(expr, "PointerEvent")
	f.mu.Unlock()
	switch {
	case strings.Contains(expr, "const MAX"):
		b, _ := json.Marshal(webPage{URL: u, Title: "tab " + id, Text: "page in tab " + id, Ready: "complete"})
		return string(b), nil
	case strings.Contains(expr, "__argusDoc ==="):
		return strconvQuote("new:complete|" + u), nil
	case strings.Contains(expr, "PointerEvent"):
		if popup {
			f.mu.Lock()
			f.popupOn = 0
			f.mu.Unlock()
			f.add("https://popup.example/", false) // a task's popup stays behind
		}
		return `{"OK":true,"X":1,"Y":1}`, nil
	}
	return "null", nil
}

func (f *fakeTabs) Screenshot(ctx context.Context) ([]byte, error) { return f.ScreenshotTab(ctx, "") }

func (f *fakeTabs) ScreenshotTab(_ context.Context, id string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id == "" {
		id = f.cur
	}
	f.shots = append(f.shots, id)
	return nil, fmt.Errorf("no picture in tests")
}

// frontOnlyTabs hides the tab-addressing methods: an engine that drives the tab in front only.
func (f frontOnlyTabs) asNative() nativeBrowser { return struct{ nativeBrowser }{f.fakeTabs} }

func (f *fakeTabs) evalsOn(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, e := range f.evals {
		if e == id {
			n++
		}
	}
	return n
}

func resetTaskTabs(t *testing.T) {
	t.Helper()
	taskTabs.mu.Lock()
	old := taskTabs.bySess
	taskTabs.bySess = nil
	taskTabs.mu.Unlock()
	// Tab ids repeat from one fake browser to the next, so whose tab is whose starts empty too (browser_tabguard.go).
	taskHome.mu.Lock()
	oldHome := taskHome.m
	taskHome.m = nil
	taskHome.mu.Unlock()
	agentTabs.mu.Lock()
	oldOwned := agentTabs.owned
	agentTabs.owned = nil
	agentTabs.mu.Unlock()
	t.Cleanup(func() {
		taskTabs.mu.Lock()
		taskTabs.bySess = old
		taskTabs.mu.Unlock()
		taskHome.mu.Lock()
		taskHome.m = oldHome
		taskHome.mu.Unlock()
		agentTabs.mu.Lock()
		agentTabs.owned = oldOwned
		agentTabs.mu.Unlock()
	})
}

// Unreleased (phase 2): a browser task's calls get a tab of their own, opened behind the user's tab, and the same
// session finds the same tab again; another session gets another tab; the chat's calls stay on the tab in front.
func TestTaskTabPerSession(t *testing.T) {
	resetTaskTabs(t)
	f := newFakeTabs()
	ctx := context.Background()
	if nb, err := browserFor(ctx, f); err != nil || nb != nativeBrowser(f) {
		t.Fatalf("the chat's call: %T %v", nb, err)
	}
	gl, err := browserFor(withBrowserTask(ctx, "gitlab"), f)
	if err != nil {
		t.Fatal(err)
	}
	_, cur, _ := gl.Tabs()
	if cur == "" || cur == "1" || f.cur != "1" {
		t.Fatalf("gitlab's tab %q, front %q", cur, f.cur)
	}
	if taskTabOf("gitlab") != cur || taskOfTab(cur) != "gitlab" || !isAgentTab(cur) {
		t.Fatalf("mapping: %q %q", taskTabOf("gitlab"), taskOfTab(cur))
	}
	again, _ := browserFor(withBrowserTask(ctx, "gitlab"), f)
	if _, c2, _ := again.Tabs(); c2 != cur {
		t.Fatalf("same session, another tab: %q vs %q", c2, cur)
	}
	bank, _ := browserFor(withBrowserTask(ctx, "bank"), f)
	if _, c3, _ := bank.Tabs(); c3 == cur || c3 == "1" || c3 == "" {
		t.Fatalf("bank's tab %q", c3)
	}
	if len(f.tabs) != 3 || f.cur != "1" {
		t.Fatalf("tabs %v, front %q", f.tabs, f.cur)
	}
	// The session's tab closed (by the user): the next call opens a new one.
	_ = f.CloseTab(cur)
	next, _ := browserFor(withBrowserTask(ctx, "gitlab"), f)
	if _, c4, _ := next.Tabs(); c4 == cur || c4 == "" || taskTabOf("gitlab") != c4 {
		t.Fatalf("after close: %q (was %q)", c4, cur)
	}
	// An engine that drives only the tab in front: the task works there (one at a time, browser_task).
	fo := frontOnlyTabs{newFakeTabs()}.asNative()
	if nb, _ := browserFor(withBrowserTask(ctx, "gitlab2"), fo); nb != fo {
		t.Fatalf("front-only engine wrapped: %T", nb)
	}
}

// Unreleased (phase 2): open, read, click and screenshot of a browser task act on its tab, never on the tab in front;
// a page opened by a task's click becomes the session's tab without coming to the front.
func TestTaskTabRouting(t *testing.T) {
	resetTaskTabs(t)
	oldPause := deskPause
	deskPause = func(time.Duration) {}
	t.Cleanup(func() { deskPause = oldPause })
	f := newFakeTabs()
	ctx := withBrowserTask(context.Background(), "gitlab")
	nb, err := browserFor(ctx, f)
	if err != nil {
		t.Fatal(err)
	}
	mine := taskTabOf("gitlab")
	out, _, err := nativeWebDo(ctx, nb, "open", map[string]any{"url": "https://gitlab.com/"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "page in tab "+mine) || f.tabs[0].URL != "https://user.example/inbox" || f.cur != "1" {
		t.Fatalf("open: %q; user's tab %v, front %q", out, f.tabs[0], f.cur)
	}
	if len(f.navs) != 1 || f.navs[0] != mine+" https://gitlab.com/" {
		t.Fatalf("navs %v", f.navs)
	}
	if f.evalsOn("1") != 0 {
		t.Fatalf("a script ran in the user's tab: %v", f.evals)
	}
	if out, _, _ := nativeWebDo(ctx, nb, "read", nil); !strings.Contains(out, "page in tab "+mine) {
		t.Fatalf("read: %q", out)
	}
	// A click that opens a tab: the task follows it, behind the user's tab.
	f.popupOn, _ = strconv.Atoi(mine)
	out, _, err = nativeWebDo(ctx, nb, "click", map[string]any{"ref": float64(3)})
	if err != nil {
		t.Fatal(err)
	}
	now := taskTabOf("gitlab")
	if now == mine || !strings.Contains(out, "page in tab "+now) || f.cur != "1" {
		t.Fatalf("click: %q; session tab %q (was %q), front %q", out, now, mine, f.cur)
	}
	if _, err := nb.Screenshot(ctx); err == nil || len(f.shots) != 1 || f.shots[0] != now {
		t.Fatalf("screenshot on %v", f.shots)
	}
	if f.evalsOn("1") != 0 {
		t.Fatalf("a script ran in the user's tab: %v", f.evals)
	}
	// The chat's own calls keep the tab in front.
	if out, _, _ := nativeWebDo(context.Background(), f, "read", nil); !strings.Contains(out, "page in tab 1") {
		t.Fatalf("chat read: %q", out)
	}
}

// Dec 2026: four tabs on hark.com/login. A session that needs a tab takes over a finished session's tab on the same
// site instead of opening another, and never a running session's tab or one on another site.
func TestTaskTabsReuseIdleTabOnSameSite(t *testing.T) {
	resetTaskTabs(t)
	busy := map[string]bool{}
	var mu sync.Mutex
	setBrowserSessionBusy(func(s string) bool { mu.Lock(); defer mu.Unlock(); return busy[s] })
	t.Cleanup(func() {
		setBrowserSessionBusy(nil)
		sessStarts.mu.Lock()
		sessStarts.m = nil
		sessStarts.mu.Unlock()
	})
	f := newFakeTabs()
	open := func(sess, u string) string {
		t.Helper()
		setSessionStart(sess, u)
		ctx := withBrowserTask(context.Background(), sess)
		nb, err := browserFor(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := nativeWebDo(ctx, nb, "open", map[string]any{"url": u}); err != nil {
			t.Fatal(err)
		}
		return taskTabOf(sess)
	}
	mu.Lock()
	busy["hark"] = true
	mu.Unlock()
	first := open("hark", "https://hark.com/login")
	// hark is still running: a second session on the same site gets a tab of its own.
	second := open("hark-signup", "https://hark.com/login")
	if second == first {
		t.Fatal("took a running session's tab")
	}
	mu.Lock()
	busy["hark"] = false
	mu.Unlock()
	if got := open("browser-hark-signup", "https://hark.com/signup"); got != first {
		t.Fatalf("opened %q instead of reusing the finished session's tab %q", got, first)
	}
	if taskTabOf("hark") != "" {
		t.Fatal("the finished session still holds the tab it handed over")
	}
	if got := open("gitlab", "https://gitlab.com/"); got == first || got == second {
		t.Fatal("took a tab on another site")
	}
}
