package main

// Browser profiles on the Chrome-family engine (the opt-in "chromium" engine, browser_engine.go; browser_profiles.go
// has the rest). The engine is one headless browser over the DevTools protocol with one --user-data-dir, which is
// the default profile. Another profile is a DevTools browser context of that browser (Target.createBrowserContext):
// Chrome keeps each context's cookies, storage, cache and service workers apart from every other context and from
// the default one, as it does for an incognito window. Tabs opened in a context (and the popups they open) stay in
// it. The engine's limit: a browser context lives in memory, so on this engine a named profile is isolated and
// shared by its tabs while Argus runs, but its sign-ins don't survive a restart of the browser; a throwaway profile's
// context is disposed when its last tab closes.

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"
)

var cdpProfs struct {
	mu       sync.Mutex
	base     string            // the browser the contexts below belong to (a restarted browser has none)
	ctxByKey map[string]string // profile key -> browserContextId
	keyByCtx map[string]string // browserContextId -> profile key
	ofTarget map[string]string // target id -> browserContextId ("" = the default context), as last read
	// unseen are tabs just made in a profile and not yet in the browser's list, with when: a sweep in that moment
	// must not take their profile for unused.
	unseen map[string]time.Time
}

// chromiumProfilesSupported: every Chrome-family browser has DevTools browser contexts.
func chromiumProfilesSupported() (bool, string) { return true, "" }

// cdpProfsForLocked forgets the contexts of a browser that is no longer the one at base.
func cdpProfsForLocked(base string) {
	if cdpProfs.base == base && cdpProfs.ctxByKey != nil {
		return
	}
	for k := range cdpProfs.ctxByKey {
		profileGone(k)
	}
	cdpProfs.base = base
	cdpProfs.ctxByKey = map[string]string{}
	cdpProfs.keyByCtx = map[string]string{}
	cdpProfs.ofTarget = map[string]string{}
	cdpProfs.unseen = map[string]time.Time{}
}

// cdpBrowserCallHook replaces the browser-level DevTools call in tests.
var cdpBrowserCallHook func(ctx context.Context, base, method string, params any) (json.RawMessage, error)

// cdpBrowserCall makes one browser-level DevTools call (Target.* methods) on the browser at base.
func cdpBrowserCall(ctx context.Context, base, method string, params any) (json.RawMessage, error) {
	if cdpBrowserCallHook != nil {
		return cdpBrowserCallHook(ctx, base, method, params)
	}
	resp, err := webHTTP.Get(base + "/json/version")
	if err != nil {
		return nil, err
	}
	var ver struct {
		WS string `json:"webSocketDebuggerUrl"`
	}
	err = json.NewDecoder(resp.Body).Decode(&ver)
	resp.Body.Close()
	if err != nil || ver.WS == "" {
		return nil, errors.New("the browser didn't give its DevTools address")
	}
	c, err := cdpDial(ctx, ver.WS)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.Call(ctx, method, params)
}

// cdpProfileContext is profile key's browser context in the browser at base, made the first time ("" for the
// default profile).
func cdpProfileContext(ctx context.Context, base, key string) (string, error) {
	if key == profMain {
		return "", nil
	}
	cdpProfs.mu.Lock()
	cdpProfsForLocked(base)
	id := cdpProfs.ctxByKey[key]
	cdpProfs.mu.Unlock()
	if id != "" {
		return id, nil
	}
	raw, err := cdpBrowserCall(ctx, base, "Target.createBrowserContext", map[string]any{"disposeOnDetach": false})
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"browserContextId"`
	}
	if json.Unmarshal(raw, &r) != nil || r.ID == "" {
		return "", errors.New("the browser didn't make a profile")
	}
	cdpProfs.mu.Lock()
	cdpProfsForLocked(base)
	cdpProfs.ctxByKey[key] = r.ID
	cdpProfs.keyByCtx[r.ID] = key
	cdpProfs.mu.Unlock()
	return r.ID, nil
}

// cdpNewTargetIn opens a blank tab in profile key and returns its target.
func cdpNewTargetIn(ctx context.Context, base, key string) (webTarget, error) {
	if key == profMain {
		return webNewTarget(base)
	}
	bc, err := cdpProfileContext(ctx, base, key)
	if err != nil {
		return webTarget{}, err
	}
	raw, err := cdpBrowserCall(ctx, base, "Target.createTarget", map[string]any{"url": "about:blank", "browserContextId": bc})
	if err != nil {
		return webTarget{}, err
	}
	var r struct {
		ID string `json:"targetId"`
	}
	if json.Unmarshal(raw, &r) != nil || r.ID == "" {
		return webTarget{}, errors.New("the browser didn't open a tab in that profile")
	}
	cdpProfs.mu.Lock()
	cdpProfs.ofTarget[r.ID] = bc
	cdpProfs.unseen[r.ID] = time.Now()
	cdpProfs.mu.Unlock()
	defer func() {
		cdpProfs.mu.Lock()
		delete(cdpProfs.unseen, r.ID)
		cdpProfs.mu.Unlock()
	}()
	profileTouch(key)
	// /json/list shows the new target a moment later; its WebSocket address comes from there.
	for end := time.Now().Add(3 * time.Second); ; {
		if pages, err := webTargets(base); err == nil {
			for _, p := range pages {
				if p.ID == r.ID {
					return p, nil
				}
			}
		}
		if time.Now().After(end) || ctx.Err() != nil {
			return webTarget{}, errors.New("the new tab didn't show up in the browser's list")
		}
		deskPause(80 * time.Millisecond)
	}
}

// cdpTabProfiles is the profile key of each of pages ("" = default). The browser is asked which context a tab is
// in only when a profile other than the default exists and a tab is new to the list (a popup, say).
func cdpTabProfiles(ctx context.Context, base string, pages []webTarget) map[string]string {
	out := make(map[string]string, len(pages))
	cdpProfs.mu.Lock()
	if cdpProfs.base != base || len(cdpProfs.ctxByKey) == 0 {
		cdpProfs.mu.Unlock()
		return out
	}
	unknown := false
	for _, p := range pages {
		if _, ok := cdpProfs.ofTarget[p.ID]; !ok {
			unknown = true
		}
	}
	cdpProfs.mu.Unlock()
	if unknown {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		raw, err := cdpBrowserCall(cctx, base, "Target.getTargets", nil)
		cancel()
		if err == nil {
			var r struct {
				Infos []struct {
					ID  string `json:"targetId"`
					Ctx string `json:"browserContextId"`
				} `json:"targetInfos"`
			}
			if json.Unmarshal(raw, &r) == nil {
				cdpProfs.mu.Lock()
				for _, ti := range r.Infos {
					if _, ours := cdpProfs.keyByCtx[ti.Ctx]; ours {
						cdpProfs.ofTarget[ti.ID] = ti.Ctx
					} else {
						cdpProfs.ofTarget[ti.ID] = "" // the default context, whatever id the browser gives it
					}
				}
				cdpProfs.mu.Unlock()
			}
		}
	}
	cdpProfs.mu.Lock()
	for _, p := range pages {
		out[p.ID] = cdpProfs.keyByCtx[cdpProfs.ofTarget[p.ID]]
	}
	cdpProfs.mu.Unlock()
	return out
}

// cdpTabProfile is the profile of target id as last read ("" = default).
func cdpTabProfile(base, id string) string {
	cdpProfs.mu.Lock()
	defer cdpProfs.mu.Unlock()
	if cdpProfs.base != base {
		return profMain
	}
	return cdpProfs.keyByCtx[cdpProfs.ofTarget[id]]
}

// cdpSweepProfiles disposes the context of every throwaway profile with no tab left in pages.
func cdpSweepProfiles(ctx context.Context, base string, pages []webTarget) {
	live := map[string]bool{}
	for _, p := range pages {
		live[p.ID] = true
	}
	cdpProfs.mu.Lock()
	if cdpProfs.base != base {
		cdpProfs.mu.Unlock()
		return
	}
	used := map[string]bool{}
	for t, bc := range cdpProfs.ofTarget {
		if !live[t] {
			if born, ok := cdpProfs.unseen[t]; ok && time.Since(born) < 5*time.Second {
				used[bc] = true // being opened right now
				continue
			}
			delete(cdpProfs.ofTarget, t)
			continue
		}
		used[bc] = true
	}
	var gone []string
	for key, bc := range cdpProfs.ctxByKey {
		if isEphemeralKey(key) && !used[bc] {
			gone = append(gone, bc)
			delete(cdpProfs.ctxByKey, key)
			delete(cdpProfs.keyByCtx, bc)
			profileGone(key)
		}
	}
	cdpProfs.mu.Unlock()
	for _, bc := range gone {
		cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		_, _ = cdpBrowserCall(cctx, base, "Target.disposeBrowserContext", map[string]any{"browserContextId": bc})
		cancel()
	}
}

// chromiumOpenInProfile gets the tab a browser_open of u with a profile works in on the Chrome-family engine: the
// tab the call is in when it is already in that profile and u fits it (never for "new"), else a new tab in it, which
// the chat's view (or the browser task) moves to. It returns the tab's id. u fits the chat's tab when that tab is
// blank or on u's site (profileTabFits): a different site in the same profile opens beside it, so both stay live
// (Finn, 2026-12-14). A browser task keeps working in its own tab whatever the site. With req.NewTab (browser_open's
// new_tab) no open tab is reused: a new one opens in the profile (the default one when none was asked for).
func chromiumOpenInProfile(ctx context.Context, req profileReq, u string) (string, error) {
	base, err := hostBrowser.ensure(ctx)
	if err != nil {
		return "", err
	}
	sess := browserTaskOf(ctx)
	cur := ""
	if sess != "" {
		cur = taskTabOf(sess)
	} else {
		hostBrowser.mu.Lock()
		cur = hostBrowser.castTarget
		hostBrowser.mu.Unlock()
		if cur == "" {
			webMu.Lock()
			if s := webSessM[hostWebID]; s != nil {
				cur = s.target
			}
			webMu.Unlock()
		}
	}
	if cur != "" && !req.New && !req.NewTab {
		if pages, err := webTargets(base); err == nil {
			if cdpTabProfiles(ctx, base, pages)[cur] == req.Key {
				for _, p := range pages {
					// The chat's tab here is the one in front of the user: it is reused only when it is Argus's or
					// blank, as on the native engines (nativeOpenFor), and never when it is a browser task's tab the
					// user brought forward. A task's tab (sess != "") is its own.
					if p.ID == cur && sess == "" && (taskOfTab(cur) != "" || (!isAgentTab(cur) && worthKeeping(p.URL))) {
						continue
					}
					if p.ID == cur && (sess != "" || u == "" || profileTabFits(p.URL, u)) {
						profileTouch(req.Key)
						return cur, nil
					}
				}
			}
		}
	}
	var t webTarget
	if req.NewTab {
		// new_tab: within Argus's tab cap (browser_tabguard.go), as on the native engines.
		listed := func() []BrowserTab {
			var out []BrowserTab
			if pages, err := webTargets(base); err == nil {
				for _, p := range pages {
					out = append(out, BrowserTab{ID: p.ID, URL: p.URL})
				}
			}
			return out
		}
		_, err = openOwnTab("", listed, func() (string, error) {
			var e error
			t, e = cdpNewTargetIn(ctx, base, req.Key)
			return t.ID, e
		})
	} else {
		t, err = cdpNewTargetIn(ctx, base, req.Key)
	}
	if err != nil {
		return "", err
	}
	markAgentTab(t.ID)
	if sess != "" {
		webForget(hostTaskWebID(sess)) // reconnects to the new tab on the task's next step
		setTaskTab(sess, t.ID)
	} else {
		hostBrowser.focusTab(ctx, t.ID)
	}
	return t.ID, nil
}

// cdpTaskTarget is the tab a browser task session opens when it has none: in the session's profile when it has one.
func cdpTaskTarget(ctx context.Context, base, sess string) (webTarget, error) {
	if key, ok := sessionProfile(sess); ok && key != profMain {
		return cdpNewTargetIn(ctx, base, key)
	}
	return webNewTarget(base)
}

// cdpProfileFits says whether target id may stay session sess's tab: it is in the session's profile.
func cdpProfileFits(ctx context.Context, base, sess, id string, pages []webTarget) bool {
	key, ok := sessionProfile(sess)
	if !ok {
		return true
	}
	return cdpTabProfiles(ctx, base, pages)[id] == key
}

// cdpProfileNote is the result's line about the profile on this engine.
func cdpProfileNote(id string, req profileReq) string {
	if req.Kind == profUnset {
		return ""
	}
	note := profileNote(id, req.Key, req)
	if profileKindOf(req.Key) == "named" {
		note += " (on the Chromium engine it lasts until Argus quits)"
	}
	return strings.TrimRight(note, " ")
}

// addOpenNote puts note at the end of the result's "Opened …" line (or first, when the open said something else).
func addOpenNote(out, note string) string {
	lines := strings.SplitN(out, "\n", 2)
	if strings.HasPrefix(lines[0], "Opened ") {
		lines[0] += note
		return strings.Join(lines, "\n")
	}
	return strings.TrimSpace(note) + "\n" + out
}
