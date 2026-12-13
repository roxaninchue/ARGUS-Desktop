package main

// Argus works in its own browser tab (Dec 2026). browser_open used to load its page into whatever tab was in front,
// so asking Argus to open a site replaced the user's own page (a half-done sign-in, say). Now Argus navigates in
// place only in a tab it opened itself or a blank one; over a page of the user's it opens a new tab. When a turn
// ends, the chat offers to close the tabs Argus opened (BrowserAgentTabs, browser.js), and nothing is closed
// without the user saying so.

import (
	"errors"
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
// front is reused only when it is Argus's own or blank and already in that profile; otherwise a new tab opens in it
// (browser_profiles.go). A fresh throwaway profile ("new") always gets a new tab.
func nativeOpenInProfile(nb nativeBrowser, u string, req profileReq) (string, error) {
	tabs, cur, _ := nb.Tabs()
	curURL, curProf := "", profMain
	for _, t := range tabs {
		if t.ID == cur {
			curURL, curProf = t.URL, t.Profile
		}
	}
	reusable := cur != "" && (isAgentTab(cur) || !worthKeeping(curURL))
	if req.Kind == profUnset {
		if reusable {
			markAgentTab(cur)
			return cur, nb.Navigate(u)
		}
		id, err := newOwnTab(nb, func() (string, error) { return nb.NewTab(u) })
		if err != nil {
			return "", err
		}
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
	if reusable && !req.New && curProf == req.Key {
		markAgentTab(cur)
		profileTouch(req.Key)
		return cur, nb.Navigate(u)
	}
	// The tab in front is in another profile, say another agent's: reuse a tab Argus already has open in this one
	// rather than open another. Agents working in several profiles at once each opened their tab to the front, so the
	// next agent's open found a stranger in front and opened yet another tab (40 tabs for 3 agents, 2026-12-13).
	if !req.New {
		if id := agentTabInProfile(tabs, pt, req.Key, cur); id != "" {
			if err := nb.SwitchTab(id); err == nil {
				markAgentTab(id)
				profileTouch(req.Key)
				return id, nb.Navigate(u)
			}
		}
	}
	id, err := newOwnTab(nb, func() (string, error) { return pt.NewTabIn(u, req.Key, true) })
	if err != nil {
		return "", err
	}
	profileTouch(req.Key)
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

// agentTabInProfile is the newest open tab Argus opened in profile key, other than skip; never a tab a browser task
// works in (browser_tasktabs.go), which belongs to that task.
func agentTabInProfile(tabs []BrowserTab, pt profileTabber, key, skip string) string {
	for i := len(tabs) - 1; i >= 0; i-- {
		id := tabs[i].ID
		if id == "" || id == skip || !isAgentTab(id) || taskOfTab(id) != "" {
			continue
		}
		if p, open := pt.TabProfile(id); open && p == key {
			return id
		}
	}
	return ""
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
