package main

// Runaway tabs (2026-12-13: three browser agents at once, and the same tabs kept opening over and over). Four things
// together made it: two calls of one session could both find "no tab yet" and each open one; a click that looked for
// "the tab it just opened" took any tab that wasn't there before, so one task picked up another task's brand-new tab
// (or the chat's) and left its own behind, which the next call replaced with yet another; a pop-up the task followed
// that then closed itself (a sign-in window) left the session with no tab, so the next call opened a fresh one; and
// nothing stopped the count. Now:
//
//   - One tab per session, made once: a session's tab is found or made under that session's lock, and the making and
//     the recording of whose tab it is happen together under tabBirth, so no one sees a tab that has no owner yet.
//   - A click only follows a tab nobody owns: Argus's own tabs (a task's, the chat's) are never "the tab it opened".
//     Where the engine knows a tab's opener (WebKitGTK, DevTools), the new tab must have been opened by this tab.
//   - Pop-ups fold back: a session keeps its home tab and at most one pop-up it followed; following a second pop-up
//     closes the first, and when the pop-up closes itself the session goes back home instead of opening a new tab. An
//     explicit new tab for the session (another profile, the page in front kept) replaces the old ones.
//   - A cap: Argus keeps at most agentTabCap tabs of its own open. Past it, opening one more fails with a clear
//     reason the model can act on, instead of opening tab after tab.
//   - Background agents that aren't browser tasks get a tab of their own too (agentBrowserSession), so three agents
//     with the browser don't fight over the tab in front, and their tabs close when they finish.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
)

// tabBirth is held while a tab Argus opens is made and recorded as Argus's (and the session's, for a task), and while
// a click decides which new tab it opened.
var tabBirth sync.Mutex

// agentTabCap is the most tabs of its own Argus keeps open at once (browser tasks' and the chat's) on a computer with
// plenty of memory; tabCapFor lowers it on smaller ones.
const agentTabCap = 12

// tabCapFor is the tab cap for a computer with memGB of memory (0 = unknown, taken as enough). Dec 2026: each WebKit
// tab is a web process of 130 to 550 MB, and 8 to 10 of them on a 16 GB laptop that also ran Chrome pushed it into
// swap and froze the app. Under 24 GB Argus keeps 6, under 8 GB 4.
func tabCapFor(memGB float64) int {
	switch {
	case memGB <= 0:
		return agentTabCap
	case memGB < 8:
		return 4
	case memGB < 24:
		return 6
	}
	return agentTabCap
}

// agentTabCapHook replaces the cap in tests (nil = agentTabCap).
var agentTabCapHook func() int

func tabCap() int {
	if agentTabCapHook != nil {
		return agentTabCapHook()
	}
	return tabCapFor(sysinfo.RAMGB())
}

// errTabCap is the reason another tab isn't opened.
func errTabCap(n int) error {
	return fmt.Errorf("not opened: Argus already has %d browser tabs of its own open, the most it keeps at once. Work in the tab you have, close ones you're done with (browser_close), or wait for a browser task to finish", n)
}

// agentTabsOpen counts the open tabs Argus opened.
func agentTabsOpen(tabs []BrowserTab) int {
	n := 0
	for _, t := range tabs {
		if isAgentTab(t.ID) {
			n++
		}
	}
	return n
}

// openOwnTab makes a tab with mk under tabBirth when the cap allows, marks it Argus's, and records it as session
// sess's when sess isn't "". listed lists the open tabs (for the cap).
func openOwnTab(sess string, listed func() []BrowserTab, mk func() (string, error)) (string, error) {
	tabBirth.Lock()
	defer tabBirth.Unlock()
	if n := agentTabsOpen(listed()); n >= tabCap() {
		return "", errTabCap(n)
	}
	id, err := mk()
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", fmt.Errorf("the browser didn't open a tab")
	}
	markAgentTab(id)
	if sess != "" {
		setTaskTab(sess, id)
	}
	return id, nil
}

// ---------------- one bind per session ----------------

var sessLocks struct {
	mu sync.Mutex
	m  map[string]*sync.Mutex
}

// sessLock is session sess's lock: finding or making its tab happens one call at a time.
func sessLock(sess string) *sync.Mutex {
	sessLocks.mu.Lock()
	defer sessLocks.mu.Unlock()
	if sessLocks.m == nil {
		sessLocks.m = map[string]*sync.Mutex{}
	}
	l := sessLocks.m[sess]
	if l == nil {
		l = &sync.Mutex{}
		sessLocks.m[sess] = l
	}
	return l
}

// ---------------- home tab ----------------

// taskHome is the tab each session made for itself; a pop-up it followed may close, and it comes back here.
var taskHome struct {
	mu sync.Mutex
	m  map[string]string
}

func homeTabOf(sess string) string {
	taskHome.mu.Lock()
	defer taskHome.mu.Unlock()
	return taskHome.m[sess]
}

func setHomeTab(sess, id string) {
	if sess == "" {
		return
	}
	taskHome.mu.Lock()
	defer taskHome.mu.Unlock()
	if taskHome.m == nil {
		taskHome.m = map[string]string{}
	}
	if id == "" {
		delete(taskHome.m, sess)
	} else {
		taskHome.m[sess] = id
	}
}

// forgetHomeTab drops id as any session's home (it closed).
func forgetHomeTab(id string) {
	taskHome.mu.Lock()
	defer taskHome.mu.Unlock()
	for s, h := range taskHome.m {
		if h == id {
			delete(taskHome.m, s)
		}
	}
}

// ---------------- which new tab a click opened ----------------

// tabOpener is an engine that knows which tab opened a tab (a pop-up's opener).
type tabOpener interface {
	TabOpener(id string) (string, bool)
}

// clickOpened is the tab a click in tab from opened ("" = none): a tab in after that wasn't in before, that Argus
// didn't open itself (another task's or the chat's new tab), and, where the engine knows, whose opener is from.
// Called under tabBirth, so a tab Argus is opening is already marked. The tab found is marked Argus's at once, so
// no other click takes it.
func clickOpened(nb nativeBrowser, from string, before map[string]bool, after []BrowserTab) (BrowserTab, bool) {
	op, knows := nb.(tabOpener)
	if tt, ok := nb.(*taskTab); ok {
		op, knows = tt.nb.(tabOpener)
	}
	for _, t := range after {
		if before[t.ID] || isAgentTab(t.ID) || taskOfTab(t.ID) != "" {
			continue
		}
		if knows && from != "" {
			if o, ok := op.TabOpener(t.ID); ok && o != "" && o != from {
				continue // another tab's pop-up
			}
		}
		if !webIsAdURL(t.URL) {
			markAgentTab(t.ID)
		}
		return t, true
	}
	return BrowserTab{}, false
}

// ---------------- background agents' own tab ----------------

// agentSessPrefix names the browser session of a background agent that isn't a browser task.
const agentSessPrefix = "agent-"

// pureBrowserNames are the browser tools that work in a tab.
var pureBrowserNames = map[string]bool{pureBOpenName: true, pureBReadName: true, pureBClickName: true, pureBTypeName: true,
	pureBShotName: true, pureBAPIName: true, pureBCloseName: true, pureBMediaName: true, pureBSwipeName: true, pureBWatchName: true, pureBStepsName: true}

// agentBrowserSession is the browser session a background agent's call works in: a browser task's own, or for any
// other agent, one of its own named after it, so it gets a tab of its own on an engine that can address one.
func agentBrowserSession(session, handle string) string {
	if strings.TrimSpace(session) != "" {
		return session
	}
	if strings.TrimSpace(handle) == "" {
		return ""
	}
	return agentSessPrefix + handle
}

// frontLease is which background agent drives the browser on an engine that only drives the tab in front.
var frontLease struct {
	mu     sync.Mutex
	handle string
	last   time.Time
}

// frontLeaseIdle is how long an agent's hold on the tab in front lasts after its last browser call.
const frontLeaseIdle = 90 * time.Second

// takeFrontLease says why agent handle can't use the browser now ("" = it can, and holds it). On an engine that only
// drives the tab in front, one background agent at a time: two agents navigating one tab undo each other.
func takeFrontLease(handle string, now time.Time) string {
	frontLease.mu.Lock()
	defer frontLease.mu.Unlock()
	if frontLease.handle != "" && frontLease.handle != handle && now.Sub(frontLease.last) < frontLeaseIdle {
		return fmt.Sprintf("Not run: background agent %q is using the browser, and this browser works one tab at a time (the one in front). Do the rest of the task without the browser, or finish and say the browser part is left.", frontLease.handle)
	}
	frontLease.handle, frontLease.last = handle, now
	return ""
}

// dropFrontLease lets go of the tab in front when agent handle finishes.
func dropFrontLease(handle string) {
	frontLease.mu.Lock()
	if frontLease.handle == handle {
		frontLease.handle = ""
	}
	frontLease.mu.Unlock()
}

// endAgentBrowser closes the tab a background agent (not a browser task) had of its own, when it finishes.
func endAgentBrowser(session, handle string) {
	dropFrontLease(handle)
	if strings.TrimSpace(session) != "" || handle == "" {
		return // a browser task's tab outlives it: a later task with the session carries on there
	}
	sess := agentSessPrefix + handle
	if id := taskTabOf(sess); id != "" && coopUserActive(id) {
		// The user is in the agent's tab: it stays open, as theirs now (browser_coop.go).
		setTaskTab(sess, "")
		setHomeTab(sess, "")
		forgetAgentTab(id)
	} else if taskTabOf(sess) != "" || homeTabOf(sess) != "" {
		closeTaskTab(sess)
	}
	// On an engine that drives the tab in front, the agent's tab is kept as its owner tab (browser_agenttabs.go):
	// it closes with the agent too, so a finished agent leaves nothing behind.
	if id := dropOwnerTab(sess); id != "" {
		if nb := activeNativeBrowser(); nb != nil && !coopUserActive(id) {
			_ = nb.CloseTab(id)
		}
		forgetAgentTab(id)
	}
}

// ---------------- the same dispatch twice ----------------

// dispatchMu makes "is this already running?" and starting it one step, so two identical calls in one reply start
// one agent.
var dispatchMu sync.Mutex

// sameWork is true when two briefs say the same thing (case and spacing aside).
func sameWork(a, b string) bool {
	n := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	return a != "" && n(a) == n(b)
}
