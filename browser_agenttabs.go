package main

// Argus works in its own browser tab (Dec 2026). browser_open used to load its page into whatever tab was in front,
// so asking Argus to open a site replaced the user's own page (a half-done sign-in, say). Now Argus navigates in
// place only in a tab it opened itself or a blank one; over a page of the user's it opens a new tab. When a turn
// ends, the chat offers to close the tabs Argus opened (BrowserAgentTabs, browser.js), and nothing is closed
// without the user saying so.

import "sync"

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
	tabs, cur, _ := nb.Tabs()
	curURL := ""
	for _, t := range tabs {
		if t.ID == cur {
			curURL = t.URL
		}
	}
	if cur != "" && (isAgentTab(cur) || !worthKeeping(curURL)) {
		markAgentTab(cur)
		return nb.Navigate(u)
	}
	id, err := nb.NewTab(u)
	if err != nil {
		return err
	}
	markAgentTab(id)
	return nil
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
