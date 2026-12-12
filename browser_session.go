package main

// Browser tabs survive a restart (Dec 2026). Quitting Argus closed every tab of the built-in browser, so it always
// came back on one blank tab. Now the open tabs (address and title) and which one was in front are written to
// browser-tabs.json whenever they change. When the browser starts again, only the tab that was in front loads;
// the others come back asleep: a tab in the strip with its title and nothing running behind it, until it is
// clicked. Sign-ins live in the browser's own profile as before; this only remembers the tabs.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

type savedTab struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	// Profile is the named browser profile the tab was in ("" = default; browser_profiles.go). A tab of a throwaway
	// profile isn't saved: its profile is gone with it.
	Profile string `json:"profile,omitempty"`
}

type savedTabs struct {
	Tabs    []savedTab `json:"tabs"`
	Current int        `json:"current"` // index into Tabs of the tab that was in front
}

var browserSess struct {
	mu       sync.Mutex
	restored bool         // the saved tabs were read back this launch (until then nothing is written over them)
	sleeping []BrowserTab // tabs restored asleep: shown, not loaded
	next     int
	last     string // the last JSON written, so an unchanged state isn't written again
}

const sleepPrefix = "zz-"

func browserTabsFile() string { return filepath.Join(config.Dir(), "browser-tabs.json") }

func isSleepTab(id string) bool { return strings.HasPrefix(id, sleepPrefix) }

// worthKeeping: a blank or internal page isn't worth bringing back.
func worthKeeping(u string) bool {
	u = strings.ToLower(strings.TrimSpace(u))
	return strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://")
}

// withSleeping adds the sleeping tabs after the live ones (view()).
func withSleeping(tabs []BrowserTab) []BrowserTab {
	browserSess.mu.Lock()
	defer browserSess.mu.Unlock()
	if len(browserSess.sleeping) == 0 {
		return tabs
	}
	return append(tabs, browserSess.sleeping...)
}

// saveBrowserTabs writes the tabs in v, live and asleep, in strip order.
func saveBrowserTabs(v BrowserView) {
	browserSess.mu.Lock()
	defer browserSess.mu.Unlock()
	if !browserSess.restored {
		return
	}
	var st savedTabs
	for _, t := range v.Tabs {
		if !worthKeeping(t.URL) || isEphemeralKey(t.Profile) {
			continue
		}
		if t.ID == v.Current {
			st.Current = len(st.Tabs)
		}
		st.Tabs = append(st.Tabs, savedTab{URL: t.URL, Title: t.Title, Profile: t.Profile})
	}
	raw, err := json.Marshal(st)
	if err != nil || string(raw) == browserSess.last {
		return
	}
	browserSess.last = string(raw)
	_ = os.MkdirAll(filepath.Dir(browserTabsFile()), 0o700)
	_ = writeFileAtomic(browserTabsFile(), raw, 0o600)
}

// restoreBrowserTabs runs once, the first time the native browser is up: when it holds only a blank tab, the tab
// that was in front opens there and the rest come back asleep.
func restoreBrowserTabs(nb nativeBrowser) {
	browserSess.mu.Lock()
	if browserSess.restored {
		browserSess.mu.Unlock()
		return
	}
	browserSess.restored = true
	browserSess.mu.Unlock()
	raw, err := os.ReadFile(browserTabsFile())
	if err != nil {
		return
	}
	var st savedTabs
	if json.Unmarshal(raw, &st) != nil || len(st.Tabs) == 0 {
		return
	}
	tabs, _, _ := nb.Tabs()
	if len(tabs) > 1 || (len(tabs) == 1 && worthKeeping(tabs[0].URL)) {
		return // something is already open (Argus opened a page before the view did): leave it
	}
	if st.Current < 0 || st.Current >= len(st.Tabs) {
		st.Current = 0
	}
	front := st.Tabs[st.Current]
	front.Profile = restoredProfile(front.Profile)
	if pt, ok := nb.(profileTabber); ok && front.Profile != profMain {
		// The tab in front was in a named profile: it opens there, and the blank tab it replaces goes.
		blank := ""
		if len(tabs) == 1 {
			blank = tabs[0].ID
		}
		if _, err := pt.NewTabIn(front.URL, front.Profile, true); err != nil {
			return
		}
		profileTouch(front.Profile)
		if blank != "" {
			_ = nb.CloseTab(blank)
		}
	} else if err := nb.Navigate(front.URL); err != nil {
		return
	}
	browserSess.mu.Lock()
	for i, t := range st.Tabs {
		if i == st.Current || !worthKeeping(t.URL) {
			continue
		}
		browserSess.next++
		title := t.Title
		if strings.TrimSpace(title) == "" {
			title = t.URL
		}
		browserSess.sleeping = append(browserSess.sleeping, BrowserTab{ID: sleepPrefix + strconv.Itoa(browserSess.next), URL: t.URL, Title: title,
			Favicon: tabFavicon(faviconFor(t.URL)), Profile: restoredProfile(t.Profile)})
	}
	browserSess.mu.Unlock()
}

// faviconFor is the site's usual icon address, for a sleeping tab that has never loaded.
func faviconFor(u string) string {
	i := strings.Index(u, "://")
	if i < 0 {
		return ""
	}
	rest := u[i+3:]
	if j := strings.IndexAny(rest, "/?#"); j >= 0 {
		rest = rest[:j]
	}
	return u[:i+3] + rest + "/favicon.ico"
}

// restoredProfile is the profile a saved tab comes back in: its named profile, or the default for anything else (an
// edited file's bad name, or a throwaway id, whose profile is gone).
func restoredProfile(p string) string {
	if name, err := validProfileName(p); err == nil && name == p {
		return p
	}
	return profMain
}

// wakeTab takes a sleeping tab out of the list and returns its address ("" when id isn't one).
func wakeTab(id string) (string, bool) {
	u, _, ok := wakeTabIn(id)
	return u, ok
}

// wakeTabIn is wakeTab with the sleeping tab's profile.
func wakeTabIn(id string) (string, string, bool) {
	browserSess.mu.Lock()
	defer browserSess.mu.Unlock()
	for i, t := range browserSess.sleeping {
		if t.ID == id {
			browserSess.sleeping = append(browserSess.sleeping[:i], browserSess.sleeping[i+1:]...)
			return t.URL, t.Profile, true
		}
	}
	return "", "", false
}
