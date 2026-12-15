package main

// Argus works in its own browser tab (Dec 2026). browser_open used to load its page into whatever tab was in front,
// so asking Argus to open a site replaced the user's own page (a half-done sign-in, say). Now Argus navigates in
// place only in a tab it opened itself or a blank one; over a page of the user's it opens a new tab. When a turn
// ends, the chat offers to close the tabs Argus opened (BrowserAgentTabs, browser.js), and nothing is closed
// without the user saying so.

import (
	"errors"
	"net/url"
	"strings"
	"sync"
)

var agentTabs struct {
	mu      sync.Mutex
	owned   map[string]bool // tabs Argus opened or took over while blank
	pending bool            // Argus opened or used one of them since the user was last asked
}

func markAgentTab(id string) {
	if id == "" {
		return
	}
	agentTabs.mu.Lock()
	if agentTabs.owned == nil {
		agentTabs.owned = map[string]bool{}
	}
	agentTabs.owned[id] = true
	agentTabs.pending = true
	agentTabs.mu.Unlock()
}

func isAgentTab(id string) bool {
	agentTabs.mu.Lock()
	defer agentTabs.mu.Unlock()
	return agentTabs.owned[id]
}

func forgetAgentTab(id string) {
	agentTabs.mu.Lock()
	delete(agentTabs.owned, id)
	agentTabs.mu.Unlock()
}

// nativeOpenInOwnTab opens u for Argus: in place when the tab in front is Argus's own or blank, else in a new tab.
func nativeOpenInOwnTab(nb nativeBrowser, u string) error {
	_, err := nativeOpenInProfile(nb, u, profileReq{Kind: profUnset})
	return err
}

// nativeOpenInProfile opens u for Argus in the profile req asks for and returns the tab it is in. With no profile
// asked for, it is nativeOpenInOwnTab as it always was (a new tab is in the default profile). With one, the tab in
// front is reused only when it is Argus's own or blank, already in that profile, and blank or on u's site; a
// different site in a profile that already has a tab opens a second tab in it, so both pages stay live
// (browser_profiles.go). A fresh throwaway profile ("new") always gets a new tab.
func nativeOpenInProfile(nb nativeBrowser, u string, req profileReq) (string, error) {
	return nativeOpenFor(nb, u, req, "")
}

// nativeOpenFor is nativeOpenInProfile for one owner: a browser task's session, or "" for the chat. An agent keeps
// working in the tab it already has (Finn, 2026-12-13: "every open website tool call seems to open new tabs ... they
// abandon one tab which was already open"). Before, the tab in front decided alone: when it wasn't Argus's (the user
// had clicked back to their own tab, or another agent's call had brought its tab forward), every open made a new tab
// and the agent's own tab was left behind with the same page in it. Now, in order:
//
//  1. a browser task's own tab is always its to reuse (after a restart it isn't marked Argus's any more, and each
//     open used to open a new tab and close the old one);
//  2. the tab in front, when it is Argus's or blank and not another agent's working tab;
//  3. the tab this owner last opened in, while it is still open;
//  4. a tab of Argus's that already shows this very page and no one else is working in;
//  5. only then a new tab.
//
// req.NewTab (browser_open's new_tab) skips all of that: the page always opens in a fresh tab.
//
// A page that is already open in the tab chosen isn't loaded again: what the agent had there (a scrolled list, a
// filled form) stays.
func nativeOpenFor(nb nativeBrowser, u string, req profileReq, owner string) (string, error) {
	tabs, cur, _ := nb.Tabs()
	curURL, curProf := "", profMain
	for _, t := range tabs {
		if t.ID == cur {
			curURL, curProf = t.URL, t.Profile
		}
	}
	_, isTask := nb.(*taskTab)
	reusable := cur != "" && (isTask || isAgentTab(cur) || !worthKeeping(curURL))
	if reusable && !isTask && coopUserActive(cur) {
		// Dual access (browser_coop.go): the user is in the tab in front, even one Argus opened. Argus never navigates
		// it away under them; the page opens in a tab of Argus's own.
		reusable = false
	}
	if req.NewTab {
		// new_tab: a fresh tab whatever is open already. For a browser task it becomes the task's tab (a task keeps
		// one tab of its own, browser_tasktabs.go).
		var id string
		var err error
		if req.Kind == profUnset {
			id, err = newOwnTab(nb, func() (string, error) { return nb.NewTab(u) })
		} else {
			pt, ok := nb.(profileTabber)
			if !ok {
				_, why := profilesSupported(nb)
				return "", errors.New("not opened in profile " + profileLabel(req.Key) + ": " + why)
			}
			id, err = newOwnTab(nb, func() (string, error) { return pt.NewTabIn(u, req.Key, true) })
			if err == nil {
				profileTouch(req.Key)
			}
		}
		if err != nil {
			return "", err
		}
		if req.Kind == profUnset || owner != "" {
			noteOwnerTab(owner, id, isTask) // a task's tab is the task's already (noteOwnerTab skips it)
		}
		return id, nil
	}
	if req.Kind == profUnset {
		if reusable && !isTask && claimedByOther(cur, owner) {
			reusable = false // another agent's tab is in front: never take it over
		}
		if reusable {
			markAgentTab(cur)
			noteOwnerTab(owner, cur, isTask)
			return cur, navigateUnlessThere(nb, curURL, u)
		}
		if !isTask {
			if id, at := ownerTabFor(tabs, owner, u, cur); id != "" {
				if err := nb.SwitchTab(id); err == nil {
					markAgentTab(id)
					noteOwnerTab(owner, id, false)
					return id, navigateUnlessThere(nb, at, u)
				}
			}
		}
		id, err := newOwnTab(nb, func() (string, error) { return nb.NewTab(u) })
		if err != nil {
			return "", err
		}
		noteOwnerTab(owner, id, isTask)
		return id, nil
	}
	pt, ok := nb.(profileTabber)
	if !ok {
		_, why := profilesSupported(nb)
		return "", errors.New("not opened in profile " + profileLabel(req.Key) + ": " + why)
	}
	if p, open := pt.TabProfile(cur); open {
		curProf = p
	}
	// A background agent (owner != "") never takes over a tab that isn't its own: not the user's, not one the chat
	// opened in that profile (the user may be working in it now), not another agent's. A browser task's own tab is
	// "cur" on a taskTab; an agent driving the tab in front (an engine that can't address a tab behind it) has its
	// tab in ownerTabs. The chat never takes another agent's or task's tab either.
	bg := owner != "" && !isTask
	if reusable && !isTask && claimedByOther(cur, owner) {
		reusable = false
	}
	if reusable && bg && ownerTabOf(owner) != cur {
		reusable = false
	}
	// A tab already in this profile is reused only for the same site (or while it is blank): a different site in the
	// same profile gets a tab of its own beside it, so both stay live (Finn, 2026-12-14: "a tmaily inbox tab and a
	// chat tab in the same profile, both live"). Before, any open in a profile that had a tab navigated that tab away.
	// A browser task keeps working in its own tab, as rule 1 above says.
	if reusable && !req.New && curProf == req.Key && (isTask || profileTabFits(curURL, u)) {
		markAgentTab(cur)
		profileTouch(req.Key)
		if bg {
			noteOwnerTab(owner, cur, false)
		}
		return cur, navigateUnlessThere(nb, curURL, u)
	}
	// The tab in front is in another profile, say another agent's: reuse a tab Argus already has open in this one
	// for the same site rather than open another. Agents working in several profiles at once each opened their tab to
	// the front, so the next agent's open found a stranger in front and opened yet another tab (40 tabs for 3
	// agents, 2026-12-13). A browser task never does this: any other tab in the profile may be the user's or the
	// chat's, so the task opens a tab of its own behind (Finn, 2026-12-14: a background task must never navigate a
	// tab the user is using).
	if !req.New && !isTask {
		if id, at := agentTabInProfile(tabs, pt, req.Key, cur, u, owner); id != "" {
			if err := nb.SwitchTab(id); err == nil {
				markAgentTab(id)
				profileTouch(req.Key)
				if bg {
					noteOwnerTab(owner, id, false)
				}
				return id, navigateUnlessThere(nb, at, u)
			}
		}
	}
	id, err := newOwnTab(nb, func() (string, error) { return pt.NewTabIn(u, req.Key, true) })
	if err != nil {
		return "", err
	}
	profileTouch(req.Key)
	if bg {
		noteOwnerTab(owner, id, false) // its tab from now on, closed when the agent finishes (endAgentBrowser)
	}
	return id, nil
}

// newOwnTab opens a tab for Argus with mk: within the cap, and marked Argus's as it is made (browser_tabguard.go). A
// browser task's tab (taskTab) does that itself.
func newOwnTab(nb nativeBrowser, mk func() (string, error)) (string, error) {
	if _, ok := nb.(*taskTab); ok {
		return mk()
	}
	return openOwnTab("", func() []BrowserTab { tabs, _, _ := nb.Tabs(); return tabs }, mk)
}

// agentTabInProfile is the newest open tab Argus opened in profile key that u may go into (profileTabFits), other
// than skip, and the address it is on; never a tab a browser task works in (browser_tasktabs.go), which belongs to
// that task, nor another owner's working tab. For a background agent (owner != "") only its own working tab
// qualifies: a tab the chat opened in the profile may be the one the user is using. A tab on the very page u wins
// over one that is only on its site or blank.
func agentTabInProfile(tabs []BrowserTab, pt profileTabber, key, skip, u, owner string) (string, string) {
	fit, fitAt := "", ""
	mine := ""
	if owner != "" {
		if mine = ownerTabOf(owner); mine == "" {
			return "", ""
		}
	}
	for i := len(tabs) - 1; i >= 0; i-- {
		id := tabs[i].ID
		if id == "" || id == skip || !isAgentTab(id) || (taskOfTab(id) != "" && taskOfTab(id) != coopChatSess) || claimedByOther(id, owner) || coopUserActive(id) {
			continue
		}
		if owner != "" && id != mine {
			continue
		}
		if p, open := pt.TabProfile(id); !open || p != key {
			continue
		}
		at := tabs[i].URL
		if sameAddress(at, u) {
			return id, at
		}
		if fit == "" && profileTabFits(at, u) {
			fit, fitAt = id, at
		}
	}
	return fit, fitAt
}

// profileTabFits says whether a tab of a profile that is on at may be navigated to u rather than u getting a tab of
// its own in that profile: the tab is blank, or on the same site (host, without www.) as u.
func profileTabFits(at, u string) bool {
	if !worthKeeping(at) {
		return true
	}
	return sameSiteHost(at, u)
}

// sameSiteHost is true when two addresses are on the same host, www. aside.
func sameSiteHost(a, b string) bool {
	h := func(s string) string {
		p, err := url.Parse(strings.TrimSpace(s))
		if err != nil {
			return ""
		}
		return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
	}
	x := h(a)
	return x != "" && x == h(b)
}

// BrowserAgentTabs lists the tabs Argus opened that are still open, once after it used them: the chat asks
// whether to close them when a turn ends. Empty when there is nothing new to ask about.
func (a *App) BrowserAgentTabs() []BrowserTab {
	agentTabs.mu.Lock()
	pending := agentTabs.pending
	agentTabs.pending = false
	agentTabs.mu.Unlock()
	out := []BrowserTab{}
	if !pending {
		return out
	}
	nb := activeNativeBrowser()
	if nb == nil {
		return out
	}
	tabs, _, _ := nb.Tabs()
	open := map[string]bool{}
	for _, t := range tabs {
		open[t.ID] = true
		if isAgentTab(t.ID) && worthKeeping(t.URL) {
			out = append(out, t)
		}
	}
	agentTabs.mu.Lock()
	for id := range agentTabs.owned {
		if !open[id] {
			delete(agentTabs.owned, id) // closed meanwhile
		}
	}
	agentTabs.mu.Unlock()
	return out
}

// ---------------- the tab each owner works in ----------------

// ownerTabs is the tab each owner (a browser task's session, or "" for the chat) last opened a page in, for engines
// and callers that drive the tab in front rather than a task's own tab.
var ownerTabs struct {
	mu sync.Mutex
	m  map[string]string
}

func noteOwnerTab(owner, id string, isTask bool) {
	if isTask || id == "" {
		return // a task's tab is kept by the task itself (browser_tasktabs.go)
	}
	ownerTabs.mu.Lock()
	defer ownerTabs.mu.Unlock()
	if ownerTabs.m == nil {
		ownerTabs.m = map[string]string{}
	}
	ownerTabs.m[owner] = id
}

// ownerTabOf is owner's working tab ("" = none).
func ownerTabOf(owner string) string {
	ownerTabs.mu.Lock()
	defer ownerTabs.mu.Unlock()
	return ownerTabs.m[owner]
}

// dropOwnerTab forgets owner's working tab and returns it ("" = none).
func dropOwnerTab(owner string) string {
	ownerTabs.mu.Lock()
	defer ownerTabs.mu.Unlock()
	id := ownerTabs.m[owner]
	delete(ownerTabs.m, owner)
	return id
}

// claimedByOther is true when tab id is another owner's working tab, or a browser task's.
func claimedByOther(id, owner string) bool {
	if s := taskOfTab(id); s != "" && s != owner && !(s == coopChatSess && owner == "") { // the chat's own tab, run behind (browser_coop.go)
		return true
	}
	ownerTabs.mu.Lock()
	defer ownerTabs.mu.Unlock()
	for o, t := range ownerTabs.m {
		if t == id && o != owner {
			return true
		}
	}
	return false
}

// ownerTabFor is the open tab owner should go on with for u, and the address it is on: the owner's own tab, else an
// unclaimed tab of Argus's already on u ("" = none; then a new tab is right). skip is the tab in front, already ruled
// out.
func ownerTabFor(tabs []BrowserTab, owner, u, skip string) (string, string) {
	open := map[string]string{}
	for _, t := range tabs {
		open[t.ID] = t.URL
	}
	ownerTabs.mu.Lock()
	mine := ownerTabs.m[owner]
	ownerTabs.mu.Unlock()
	if at, ok := open[mine]; ok && mine != "" && mine != skip && isAgentTab(mine) && !coopUserActive(mine) {
		return mine, at
	}
	for i := len(tabs) - 1; i >= 0; i-- {
		t := tabs[i]
		if t.ID == "" || t.ID == skip || !isAgentTab(t.ID) || !sameAddress(t.URL, u) || claimedByOther(t.ID, owner) || coopUserActive(t.ID) {
			continue
		}
		return t.ID, t.URL
	}
	return "", ""
}

// navigateUnlessThere loads u unless the tab is on that page already.
func navigateUnlessThere(nb nativeBrowser, at, u string) error {
	if sameAddress(at, u) {
		return nil
	}
	return nb.Navigate(u)
}

// sameAddress is true for two addresses of the same page: scheme, host (without www.), path (without a trailing /)
// and query alike; the #fragment doesn't count.
func sameAddress(a, b string) bool {
	norm := func(s string) string {
		p, err := url.Parse(strings.TrimSpace(s))
		if err != nil || p.Host == "" {
			return ""
		}
		h := strings.TrimPrefix(strings.ToLower(p.Host), "www.")
		return strings.ToLower(p.Scheme) + "://" + h + strings.TrimSuffix(p.EscapedPath(), "/") + "?" + p.RawQuery
	}
	x := norm(a)
	return x != "" && x == norm(b)
}
