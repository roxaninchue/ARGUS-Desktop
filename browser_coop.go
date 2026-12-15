package main

// Dual-access browsing (Finn, 2026-12-14: "when the tool is working in a tab, the user can't touch it without
// disrupting the tool, and the tool can't tell the user is there. I want both to work at the same time"). Before, the
// browser had one Take over switch for the whole browser, the page was locked against the user while a step ran, and
// the chat's steps went to whatever tab was in front, the user's own included. Now each tab knows who is in it:
//
//   - The user is in a tab when they pressed Take over on it (explicit, until Hand back), or when they touched it
//     recently (implicit): clicked, typed, scrolled or navigated in it from the Browser view, switched to it, or used
//     its page (a trusted input event the page saw, read at each of Argus's steps). Implicit presence lapses after
//     coopIdle without input: "resume when the user is done".
//   - Argus never navigates or closes a tab the user is in. An open over it makes a tab of Argus's own instead
//     (nativeOpenFor), browser_close and the tab clean-ups leave it alone.
//   - A step in a tab the user is in waits (the call's status says so) and goes on the moment the user hands back,
//     switches away or goes idle. Stop ends the wait.
//   - When the user moved to another tab while the chat worked, the chat's next step goes on in the chat's own tab
//     behind, not in the tab in front (coopRoute), on engines that can address a tab behind (tabAddresser). The user
//     can watch it by switching to it; touching it there pauses it.
//   - The page is never locked against the user any more: they can watch any tab and take over at any time.
//   - Each tab in the strip says whose it is: Argus's own tabs carry a badge, one Argus is working in right now
//     pulses, and a tab the user has taken shows "You" (BrowserTab.Agent / Working / User, browser.js).

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// coopIdle is how long after the user's last input in a tab Argus counts them as done with it.
var coopIdle = 12 * time.Second

// coopActGrace is how long around one of Argus's own steps a trusted input in the page is taken as that step's (the
// Chrome-family engine's clicks are trusted events), not the user's.
const coopActGrace = 700 * time.Millisecond

// coopLinger is how long a tab still counts as worked in after Argus's last step in it, so its badge doesn't flicker
// between steps.
const coopLinger = 3 * time.Second

var coop struct {
	mu      sync.Mutex
	taken   map[string]bool      // tabs the user pressed Take over on
	userAt  map[string]time.Time // the user's last input per tab
	pageAt  map[string]int64     // the last page input time (ms) already counted, per tab
	working map[string]int       // Argus steps running per tab
	lastAct map[string]time.Time // when Argus's last step in a tab ended
	actFrom map[string]time.Time // when the running step in a tab began
	sig     chan struct{}        // closed on any change, so a waiting step looks again at once
}

func coopInit() {
	if coop.taken == nil {
		coop.taken, coop.userAt, coop.pageAt = map[string]bool{}, map[string]time.Time{}, map[string]int64{}
		coop.working, coop.lastAct, coop.actFrom = map[string]int{}, map[string]time.Time{}, map[string]time.Time{}
	}
}

// coopKickLocked wakes every waiting step (coop.mu held).
func coopKickLocked() {
	if coop.sig != nil {
		close(coop.sig)
		coop.sig = nil
	}
}

func coopChanged() <-chan struct{} {
	coop.mu.Lock()
	defer coop.mu.Unlock()
	if coop.sig == nil {
		coop.sig = make(chan struct{})
	}
	return coop.sig
}

// coopUserTouch records the user's input in tab id now.
func coopUserTouch(id string) {
	if id == "" {
		return
	}
	coop.mu.Lock()
	coopInit()
	coop.userAt[id] = time.Now()
	coopKickLocked()
	coop.mu.Unlock()
}

// coopUserLeft forgets the user's implicit presence in tab id (they switched to another tab).
func coopUserLeft(id string) {
	if id == "" {
		return
	}
	coop.mu.Lock()
	coopInit()
	delete(coop.userAt, id)
	coopKickLocked()
	coop.mu.Unlock()
}

// coopSetTaken marks tab id as taken over by the user (on) or handed back (off).
func coopSetTaken(id string, on bool) {
	if id == "" {
		return
	}
	coop.mu.Lock()
	coopInit()
	if on {
		coop.taken[id] = true
		coop.userAt[id] = time.Now()
	} else {
		delete(coop.taken, id)
		delete(coop.userAt, id) // handed back: Argus goes on now, not after the idle time
	}
	coopKickLocked()
	coop.mu.Unlock()
}

// coopTaken says whether the user took over tab id.
func coopTaken(id string) bool {
	coop.mu.Lock()
	defer coop.mu.Unlock()
	return coop.taken[id]
}

// coopForget drops what is known about a tab that closed.
func coopForget(id string) {
	coop.mu.Lock()
	coopInit()
	delete(coop.taken, id)
	delete(coop.userAt, id)
	delete(coop.pageAt, id)
	delete(coop.working, id)
	delete(coop.lastAct, id)
	delete(coop.actFrom, id)
	coopKickLocked()
	coop.mu.Unlock()
}

// coopUserIn says whether the user is in tab id now: taken over, or touched within coopIdle. until is when implicit
// presence lapses (zero for taken, or not in it).
func coopUserIn(id string) (in bool, until time.Time) {
	if id == "" {
		return false, time.Time{}
	}
	coop.mu.Lock()
	defer coop.mu.Unlock()
	if coop.taken[id] {
		return true, time.Time{}
	}
	if at, ok := coop.userAt[id]; ok {
		if end := at.Add(coopIdle); time.Now().Before(end) {
			return true, end
		}
	}
	return false, time.Time{}
}

func coopUserActive(id string) bool { in, _ := coopUserIn(id); return in }

// coopWorking marks a step of Argus's running in tab id; the returned func ends it.
func coopWorking(id string) func() {
	if id == "" {
		return func() {}
	}
	coop.mu.Lock()
	coopInit()
	coop.working[id]++
	if coop.working[id] == 1 {
		coop.actFrom[id] = time.Now()
	}
	coop.mu.Unlock()
	return func() {
		coop.mu.Lock()
		if coop.working[id] > 0 {
			coop.working[id]--
		}
		if coop.working[id] == 0 {
			delete(coop.working, id)
		}
		coop.lastAct[id] = time.Now()
		coop.mu.Unlock()
	}
}

// coopIsWorking says whether Argus is working in tab id now (or did within the last moment, so the badge doesn't
// flicker between steps).
func coopIsWorking(id string) bool {
	coop.mu.Lock()
	defer coop.mu.Unlock()
	return coop.working[id] > 0 || time.Since(coop.lastAct[id]) < coopLinger
}

// coopOwnStep says whether a page input at t (ms since the epoch) falls in or right around one of Argus's own steps
// in tab id.
func coopOwnStep(id string, t time.Time) bool {
	coop.mu.Lock()
	defer coop.mu.Unlock()
	if coop.working[id] > 0 && !coop.actFrom[id].IsZero() && t.After(coop.actFrom[id].Add(-coopActGrace)) {
		return true
	}
	if la := coop.lastAct[id]; !la.IsZero() && t.Before(la.Add(coopActGrace)) && t.After(la.Add(-30*time.Second)) &&
		!coop.actFrom[id].IsZero() && t.After(coop.actFrom[id].Add(-coopActGrace)) {
		return true
	}
	return false
}

// coopPageInputJS installs (once per page) a listener for the user's own input in the page and returns the time of
// the last one, in ms since the epoch (0 = none). Only trusted events count: the scripts Argus runs to click and
// type dispatch untrusted ones.
const coopPageInputJS = `(function(){var w=window;if(!w.__argusIn){w.__argusIn=1;w.__argusUserAt=0;var f=function(e){if(e.isTrusted)w.__argusUserAt=Date.now()};` +
	`['pointerdown','mousedown','keydown','wheel','touchstart','input'].forEach(function(t){w.addEventListener(t,f,true)});}return String(w.__argusUserAt||0)})()`

// coopNotePageInput reads the page's last user input in tab id with eval and, when it is new and not one of Argus's
// own steps, counts it as the user's.
func coopNotePageInput(ctx context.Context, id string, eval func(ctx context.Context, js string) (string, error)) {
	if id == "" || eval == nil {
		return
	}
	c, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	out, err := eval(c, coopPageInputJS)
	if err != nil {
		return
	}
	var ms int64
	if _, err := fmt.Sscanf(strings.Trim(strings.TrimSpace(out), `"`), "%d", &ms); err != nil || ms <= 0 {
		return
	}
	coop.mu.Lock()
	coopInit()
	seen := coop.pageAt[id]
	if ms > seen {
		coop.pageAt[id] = ms
	}
	coop.mu.Unlock()
	if ms <= seen {
		return
	}
	at := time.UnixMilli(ms)
	if coopOwnStep(id, at) || time.Since(at) > coopIdle {
		return
	}
	coop.mu.Lock()
	if at.After(coop.userAt[id]) {
		coop.userAt[id] = at
	}
	coop.mu.Unlock()
}

// coopWaitHook replaces the real wait's clock in tests (nil = timers).
var coopWaitHook func(ctx context.Context, d time.Duration) error

// coopWait holds a step of Argus's in tab id while the user is in it, and returns once they hand back, switch away
// or go idle (or ctx ends). status, when set, is told once that the step waits. It returns how long it waited.
func coopWait(ctx context.Context, id string, status func(string)) (time.Duration, error) {
	start := time.Now()
	told := false
	for {
		ch := coopChanged()
		in, until := coopUserIn(id)
		if !in {
			if told {
				hostBrowser.emitState()
			}
			return time.Since(start), nil
		}
		if !told {
			told = true
			if status != nil {
				if until.IsZero() {
					status("Waiting: you have this browser tab. Hand it back to go on.")
				} else {
					status("Waiting while you use this browser tab")
				}
			}
			hostBrowser.emitState()
		}
		wait := time.Minute
		if !until.IsZero() {
			wait = time.Until(until) + 20*time.Millisecond
		}
		if coopWaitHook != nil {
			if err := coopWaitHook(ctx, wait); err != nil {
				return time.Since(start), err
			}
			continue
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return time.Since(start), ctx.Err()
		case <-ch:
		case <-t.C:
		}
		t.Stop()
	}
}

// ---------------- which tab a call works in ----------------

// coopChatSess is the browser session the chat's steps run in when they go on in the chat's own tab behind the tab
// in front (coopRoute).
const coopChatSess = "chat"

// coopFrontTab is the tab in front ("" = none known).
func coopFrontTab() string {
	if nb := activeNativeBrowser(); nb != nil {
		_, cur, _ := nb.Tabs()
		return cur
	}
	hostBrowser.mu.Lock()
	defer hostBrowser.mu.Unlock()
	return hostBrowser.castTarget
}

// coopCallTab is the tab a browser call of ctx works in: a task's own tab, or the tab in front.
func coopCallTab(ctx context.Context) string {
	if ownTaskTab(ctx) {
		return taskTabOf(browserTaskOf(ctx))
	}
	return coopFrontTab()
}

// coopRouteHook replaces the engine and tab checks in tests.
var coopRouteHook func(ctx context.Context) context.Context

// coopRoute is the context the chat's browser call runs with: unchanged, unless the user is in another tab than the
// chat's own and the engine can address a tab behind. Then the call goes on in the chat's own tab behind (as a
// browser task's would), so the user's tab is never touched.
func coopRoute(ctx context.Context) context.Context {
	if coopRouteHook != nil {
		return coopRouteHook(ctx)
	}
	if browserTaskOf(ctx) != "" || pureBrowserHook != nil {
		return ctx // a task already has its own tab
	}
	nb := activeNativeBrowser()
	if nb == nil {
		return ctx
	}
	if _, ok := nb.(tabAddresser); !ok {
		return ctx // the tab in front is the only one this engine drives: coopWait holds the step instead
	}
	mine := ownerTabOf("")
	if mine == "" {
		return ctx
	}
	tabs, cur, _ := nb.Tabs()
	if cur == mine || cur == "" {
		return ctx
	}
	open := false
	for _, t := range tabs {
		if t.ID == mine {
			open = true
		}
	}
	if !open || !coopUserActive(cur) {
		return ctx // the chat's tab is gone, or the user only looked: the tab in front is fine
	}
	setTaskTab(coopChatSess, mine)
	return withBrowserTask(ctx, coopChatSess)
}

// coopRefuseClose is why tab id can't be closed by Argus ("" = it can).
func coopRefuseClose(id string) string {
	if in, _ := coopUserIn(id); in {
		return "the user is using this tab"
	}
	return ""
}

// coopAnnotate marks each tab with whose it is, for the tab strip.
func coopAnnotate(tabs []BrowserTab) []BrowserTab {
	for i := range tabs {
		id := tabs[i].ID
		tabs[i].Agent = isAgentTab(id) || taskOfTab(id) != ""
		tabs[i].Working = coopIsWorking(id)
		tabs[i].User = coopTaken(id)
	}
	return tabs
}

// coopNoteCallTab reads the user's input in the page of the tab ctx's call works in (native engines; the
// Chrome-family engine's view sends the user's input through BrowserSend, which counts it there).
func coopNoteCallTab(ctx context.Context) {
	if pureBrowserHook != nil {
		return
	}
	nb := activeNativeBrowser()
	if nb == nil {
		return
	}
	id := coopCallTab(ctx)
	if id == "" || isSleepingTab(id) {
		return
	}
	if ownTaskTab(ctx) {
		ta, ok := nb.(tabAddresser)
		if !ok {
			return
		}
		coopNotePageInput(ctx, id, func(c context.Context, js string) (string, error) { return ta.EvalJSTab(c, id, js) })
		return
	}
	coopNotePageInput(ctx, id, nb.EvalJS)
}
