package main

// Browser tasks, phase 2 (Unreleased): each browser task works in a tab of its own. A browser task (browser_task,
// pure_browsertask.go) is keyed by its session name ("gitlab"); the first browser call it makes opens a tab for that
// session behind the user's tab, and every later call of that task (open, read, click, type, screenshot, api, close,
// media; browserTaskScope) acts on that tab, never on the tab in front. So several browser tasks run at once without
// fighting over one page, and the chat's own browser tools keep the tab in front.
//
//   - The tab outlives the task: a later task with the same session works in the same tab (the page the last one
//     ended on). Sign-ins are the browser profile's, so every tab shares them.
//   - A click that opens a new tab moves the task to it (as it did the chat); that tab is the session's from then on.
//   - Engines: the headless Chrome-family browser (DevTools: one target per session) and the native webviews that
//     can drive a tab that isn't in front (tabAddresser: WebKitGTK on Linux, WebView2 on Windows). An engine that
//     can only drive the tab in front (WKWebView on macOS today) runs browser tasks one at a time, in the tab in
//     front, as phase 1 did, and browser_task says so when it refuses a second one.

import (
	"context"
	"errors"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
)

// browserTaskKey carries a browser task's session on the context of its tool calls (agentExec).
type browserTaskKey struct{}

// withBrowserTask marks ctx as a browser task's call in session sess ("" = the chat's own, the tab in front).
func withBrowserTask(ctx context.Context, sess string) context.Context {
	if strings.TrimSpace(sess) == "" {
		return ctx
	}
	return context.WithValue(ctx, browserTaskKey{}, sess)
}

// browserTaskOf is the browser task session of ctx, "" for the chat's own calls.
func browserTaskOf(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	s, _ := ctx.Value(browserTaskKey{}).(string)
	return s
}

// tabAddresser is a native browser that can work in a tab that isn't in front: open one behind the user's tab,
// load, go back, run a script in it and take its picture, all by tab id.
type tabAddresser interface {
	NewTabBehind(rawURL string) (string, error)
	NavigateTab(id, rawURL string) error
	NavTab(id, action string) error
	EvalJSTab(ctx context.Context, id, expr string) (string, error)
	ScreenshotTab(ctx context.Context, id string) ([]byte, error)
	TabLoading(id string) (loading, ok bool)
}

// taskTabs maps a browser task's session to its tab: a native tab id, or a DevTools target id (Chrome-family).
var taskTabs struct {
	mu     sync.Mutex
	bySess map[string]string
}

func taskTabOf(sess string) string {
	taskTabs.mu.Lock()
	defer taskTabs.mu.Unlock()
	return taskTabs.bySess[sess]
}

func setTaskTab(sess, id string) {
	if sess == "" {
		return
	}
	taskTabs.mu.Lock()
	if taskTabs.bySess == nil {
		taskTabs.bySess = map[string]string{}
	}
	if id == "" {
		delete(taskTabs.bySess, sess)
	} else {
		taskTabs.bySess[sess] = id
	}
	taskTabs.mu.Unlock()
}

// taskOfTab is the session whose tab id is ("" = none), for the tab strip.
func taskOfTab(id string) string {
	taskTabs.mu.Lock()
	defer taskTabs.mu.Unlock()
	for s, t := range taskTabs.bySess {
		if t == id {
			return s
		}
	}
	return ""
}

// forgetTaskTab drops the session of a closed tab.
func forgetTaskTab(id string) {
	taskTabs.mu.Lock()
	for s, t := range taskTabs.bySess {
		if t == id {
			delete(taskTabs.bySess, s)
		}
	}
	taskTabs.mu.Unlock()
}

// browserParallelHook replaces the engine check in tests (nil = the engine in use decides).
var browserParallelHook func() (bool, string)

// browserTasksParallel says whether browser tasks can each have a tab of their own on the engine in use, and when
// not, which engine that is (for browser_task's refusal).
func browserTasksParallel() (bool, string) {
	if browserParallelHook != nil {
		return browserParallelHook()
	}
	nb := activeNativeBrowser()
	if nb == nil {
		return true, "" // the Chrome-family browser: one DevTools target per session
	}
	if _, ok := nb.(tabAddresser); ok {
		return true, ""
	}
	return false, nb.Name()
}

// browserFor is the native browser a call works in: nb itself for the chat (the tab in front), or the task's own tab
// when ctx is a browser task's call on an engine that can address it. A task's tab is opened behind the user's tab
// the first time the task needs it.
func browserFor(ctx context.Context, nb nativeBrowser) (nativeBrowser, error) {
	sess := browserTaskOf(ctx)
	if sess == "" || nb == nil {
		return nb, nil
	}
	ta, ok := nb.(tabAddresser)
	if !ok {
		return nb, nil // this engine drives the tab in front only; browser_task runs one task at a time on it
	}
	tb := &taskTab{nb: nb, ta: ta, sess: sess}
	if err := tb.bind(); err != nil {
		return nil, err
	}
	return tb, nil
}

// taskTab is a native browser seen from one browser task: its tab is "the current one", whatever is in front.
// nativeWebDo, nativeOpenInOwnTab and nativeSettle work on it unchanged.
type taskTab struct {
	nb   nativeBrowser
	ta   tabAddresser
	sess string
	mu   sync.Mutex
	id   string
}

// sessProfiles is the browser profile each browser task session's tab opens in (browser_task's profile argument;
// browser_profiles.go). A session with none opens in the default profile, as before.
var sessProfiles struct {
	mu sync.Mutex
	m  map[string]string
}

// setSessionProfile records the profile session sess works in; clear drops it (back to the default).
func setSessionProfile(sess, key string, clear bool) {
	if sess == "" {
		return
	}
	sessProfiles.mu.Lock()
	defer sessProfiles.mu.Unlock()
	if sessProfiles.m == nil {
		sessProfiles.m = map[string]string{}
	}
	if clear {
		delete(sessProfiles.m, sess)
		return
	}
	sessProfiles.m[sess] = key
}

// sessionProfile is the profile session sess works in, and whether one was chosen.
func sessionProfile(sess string) (string, bool) {
	sessProfiles.mu.Lock()
	defer sessProfiles.mu.Unlock()
	k, ok := sessProfiles.m[sess]
	return k, ok
}

// bind finds the session's tab, or opens a blank one behind the user's tab (in the session's profile when it has one).
func (t *taskTab) bind() error {
	key, hasProf := sessionProfile(t.sess)
	pt, canProf := t.nb.(profileTabber)
	id := taskTabOf(t.sess)
	if id != "" {
		if _, ok := t.ta.TabLoading(id); ok {
			same := true
			if hasProf && canProf {
				p, _ := pt.TabProfile(id)
				same = p == key // a tab left in another profile by an earlier task stays; this task gets its own
			}
			if same {
				t.setID(id)
				return nil
			}
		}
		setTaskTab(t.sess, "") // closed meanwhile (by the user, or the task)
	}
	var nid string
	var err error
	switch {
	case hasProf && key != profMain && !canProf:
		_, why := profilesSupported(t.nb)
		return errors.New("this task's profile " + profileLabel(key) + " can't be used: " + why)
	case hasProf && canProf:
		nid, err = pt.NewTabIn("about:blank", key, false)
		if err == nil {
			profileTouch(key)
		}
	default:
		nid, err = t.ta.NewTabBehind("about:blank")
	}
	if err != nil {
		return err
	}
	if nid == "" {
		return errors.New("the browser didn't open a tab for this task")
	}
	markAgentTab(nid)
	t.setID(nid)
	return nil
}

func (t *taskTab) setID(id string) {
	t.mu.Lock()
	t.id = id
	t.mu.Unlock()
	setTaskTab(t.sess, id)
}

func (t *taskTab) tab() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.id
}

func (t *taskTab) need() (string, error) {
	if id := t.tab(); id != "" {
		return id, nil
	}
	if err := t.bind(); err != nil {
		return "", err
	}
	return t.tab(), nil
}

func (t *taskTab) Name() string                           { return t.nb.Name() }
func (t *taskTab) Available() bool                        { return t.nb.Available() }
func (t *taskTab) Ensure(onChange func()) error           { return t.nb.Ensure(onChange) }
func (t *taskTab) SetBounds(x, y, w, h int, v bool) error { return nil } // the view places the browser, not a task
func (t *taskTab) SetInteractive(on bool)                 {}             // the user keeps the tab in front
func (t *taskTab) Stop()                                  {}

// Tabs is the browser's tabs with this task's tab as the current one.
func (t *taskTab) Tabs() ([]BrowserTab, string, bool) {
	tabs, _, _ := t.nb.Tabs()
	id := t.tab()
	loading, _ := t.ta.TabLoading(id)
	return tabs, id, loading
}

// NewTab opens a tab behind the user's tab and makes it this task's.
func (t *taskTab) NewTab(rawURL string) (string, error) {
	id, err := t.ta.NewTabBehind(rawURL)
	if err != nil {
		return "", err
	}
	t.setID(id)
	return id, nil
}

// NewTabIn opens a tab in profile key behind the user's tab and makes it this task's (front is ignored: a task's
// tabs never come to the front).
func (t *taskTab) NewTabIn(rawURL, key string, front bool) (string, error) {
	pt, ok := t.nb.(profileTabber)
	if !ok {
		_, why := profilesSupported(t.nb)
		return "", errors.New(why)
	}
	id, err := pt.NewTabIn(rawURL, key, false)
	if err != nil {
		return "", err
	}
	t.setID(id)
	return id, nil
}

// TabProfile is the profile of tab id.
func (t *taskTab) TabProfile(id string) (string, bool) {
	if pt, ok := t.nb.(profileTabber); ok {
		return pt.TabProfile(id)
	}
	if _, ok := t.ta.TabLoading(id); ok {
		return profMain, true
	}
	return "", false
}

// SwitchTab moves this task to another tab without bringing it to the front.
func (t *taskTab) SwitchTab(id string) error {
	if _, ok := t.ta.TabLoading(id); !ok {
		return errors.New("tab not found")
	}
	t.setID(id)
	return nil
}

// CloseTab closes a tab; when it is this task's, the task gets a new blank one on its next call.
func (t *taskTab) CloseTab(id string) error {
	err := t.nb.CloseTab(id)
	forgetAgentTab(id)
	if id == t.tab() {
		t.mu.Lock()
		t.id = ""
		t.mu.Unlock()
		setTaskTab(t.sess, "")
	}
	return err
}

func (t *taskTab) Navigate(rawURL string) error {
	id, err := t.need()
	if err != nil {
		return err
	}
	return t.ta.NavigateTab(id, rawURL)
}

func (t *taskTab) Nav(action string) error {
	id, err := t.need()
	if err != nil {
		return err
	}
	return t.ta.NavTab(id, action)
}

func (t *taskTab) EvalJS(ctx context.Context, expr string) (string, error) {
	id, err := t.need()
	if err != nil {
		return "", err
	}
	return t.ta.EvalJSTab(ctx, id, expr)
}

func (t *taskTab) Screenshot(ctx context.Context) ([]byte, error) {
	id, err := t.need()
	if err != nil {
		return nil, err
	}
	return t.ta.ScreenshotTab(ctx, id)
}

// ---------------- the Chrome-family browser ----------------

// hostTaskWebPrefix keys a browser task's DevTools connection in webSessM: one target per session.
const hostTaskWebPrefix = hostWebID + "#task:"

func hostTaskWebID(sess string) string { return hostTaskWebPrefix + sess }

func isHostWebID(id string) bool { return id == hostWebID || strings.HasPrefix(id, hostTaskWebPrefix) }

// webSessionFor is the DevTools connection a call works in: the tab in front for the chat, the session's own
// target for a browser task (opened the first time; it doesn't come to the front).
func webSessionFor(ctx context.Context) (*webSess, error) {
	sess := browserTaskOf(ctx)
	if sess == "" {
		return webSession(ctx, hostWebID)
	}
	return taskWebSession(ctx, sess)
}

// webForgetFor drops the connection webSessionFor made (it is made again on the next call).
func webForgetFor(ctx context.Context) {
	if sess := browserTaskOf(ctx); sess != "" {
		webForget(hostTaskWebID(sess))
		return
	}
	webForget(hostWebID)
}

// taskWebSession is session sess's own DevTools target in the built-in Chrome-family browser.
func taskWebSession(ctx context.Context, sess string) (*webSess, error) {
	key := hostTaskWebID(sess)
	webMu.Lock()
	s := webSessM[key]
	if s == nil {
		s = &webSess{}
		webSessM[key] = s
	}
	webMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil && !s.conn.closed.Load() && webAlive(s.base) {
		return s, nil
	}
	if s.conn != nil {
		s.conn.Close()
		s.conn = nil
	}
	base, err := webEnsure(ctx, key)
	if err != nil {
		return nil, err
	}
	s.base = base
	want := firstNonEmpty(s.target, taskTabOf(sess))
	pages, err := webTargets(base)
	if err != nil {
		return nil, err
	}
	var t webTarget
	for _, p := range pages {
		if p.ID == want && cdpProfileFits(ctx, base, sess, p.ID, pages) {
			t = p
		}
	}
	if t.ID == "" {
		if t, err = cdpTaskTarget(ctx, base, sess); err != nil { // in the session's profile (browser_profiles_cdp.go)
			return nil, err
		}
	}
	c, err := cdpDial(ctx, t.WS)
	if err != nil {
		return nil, err
	}
	s.conn, s.target = c, t.ID
	if _, err := c.Call(ctx, "Page.enable", nil); err != nil && ctx.Err() == nil && !strings.Contains(err.Error(), "Page.enable:") {
		return nil, err
	}
	hostBrowser.prepTarget(ctx, c)
	setTaskTab(sess, t.ID)
	return s, nil
}

// syncTaskTarget records the target a task's connection is on now (a click may have moved it to a new tab).
func syncTaskTarget(ctx context.Context, s *webSess) {
	sess := browserTaskOf(ctx)
	if sess == "" || s == nil {
		return
	}
	s.mu.Lock()
	id := s.target
	s.mu.Unlock()
	setTaskTab(sess, id)
}

// taskTabURL is the address session sess's tab is on now ("" = none open).
func taskTabURL(sess string) string {
	id := taskTabOf(sess)
	if id == "" {
		return ""
	}
	if nb := activeNativeBrowser(); nb != nil {
		tabs, _, _ := nb.Tabs()
		for _, t := range tabs {
			if t.ID == id {
				return t.URL
			}
		}
		return ""
	}
	hostBrowser.mu.Lock()
	base := hostBrowser.base
	hostBrowser.mu.Unlock()
	if base == "" {
		return ""
	}
	if pages, err := webTargets(base); err == nil {
		for _, p := range pages {
			if p.ID == id {
				return p.URL
			}
		}
	}
	return ""
}

// ---------------- routing ----------------

// ownTaskTab says whether ctx is a browser task's call that works in a tab of its own (not the tab in front): a
// browser task, on an engine that can address a tab that isn't in front.
func ownTaskTab(ctx context.Context) bool {
	if browserTaskOf(ctx) == "" {
		return false
	}
	ok, _ := browserTasksParallel()
	return ok
}

// nativeFor is the native browser a call works in (nil = the Chrome-family browser): the task's own tab for a
// browser task, the tab in front for the chat.
func nativeFor(ctx context.Context) (nativeBrowser, error) {
	nb := activeNativeBrowser()
	if nb == nil {
		return nil, nil
	}
	return browserFor(ctx, nb)
}

// pageURLFor is the address the call's tab is on: the task's own tab, or the tab in front.
func pageURLFor(ctx context.Context) string {
	if ownTaskTab(ctx) {
		return taskTabURL(browserTaskOf(ctx))
	}
	return hostBrowserURL()
}

// closeTaskTab closes session sess's tab without touching the tab in front, and forgets it. It returns the
// address the tab was on ("" = the session had no tab open).
func closeTaskTab(sess string) string {
	id := taskTabOf(sess)
	if id == "" {
		return ""
	}
	u := taskTabURL(sess)
	if nb := activeNativeBrowser(); nb != nil {
		_ = nb.CloseTab(id)
	} else {
		hostBrowser.mu.Lock()
		base := hostBrowser.base
		hostBrowser.mu.Unlock()
		if base != "" {
			if resp, err := webHTTP.Get(base + "/json/close/" + url.PathEscape(id)); err == nil {
				resp.Body.Close()
			}
			if pages, err := webTargets(base); err == nil { // a throwaway profile whose last tab this was goes too
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				cdpSweepProfiles(ctx, base, pages)
				cancel()
			}
		}
		webForget(hostTaskWebID(sess))
	}
	forgetAgentTab(id)
	setTaskTab(sess, "")
	hostBrowser.emitState()
	return firstNonEmpty(u, "about:blank")
}

// ---------------- how many at once ----------------

// browserTaskCapHook replaces the machine check in tests (nil = this computer decides).
var browserTaskCapHook func() int

// browserTaskCap is how many browser tasks run at once: 4, 2 on a computer with less than 8 GB of memory, 1 on two
// cores or fewer, and 1 on an engine that only drives the tab in front.
func browserTaskCap() int {
	if ok, _ := browserTasksParallel(); !ok {
		return 1
	}
	if browserTaskCapHook != nil {
		return browserTaskCapHook()
	}
	return taskCapFor(runtime.NumCPU(), sysinfo.RAMGB())
}

// taskCapFor is the cap for a computer with cpus cores and memGB of memory (0 = unknown, taken as enough).
func taskCapFor(cpus int, memGB float64) int {
	switch {
	case cpus <= 2:
		return 1
	case memGB > 0 && memGB < 8:
		return 2
	}
	return 4
}
