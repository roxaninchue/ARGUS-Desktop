package main

// Store apps (Unreleased). The optional features (Bots, Music, Video, Learn, Post Kit, Phone Link, Archive, CSV
// report) are apps the user adds from Extensions (store.js); none is added on a fresh install. The choice is saved
// per user in prefs.json ("apps"), so the Go side knows it at start: background work and agent tools for an app
// that isn't added stay off (storeAppOn).
//
// A user who had these features before Extensions existed keeps the ones they used: until the choice is saved,
// an app counts as added when it has data on this computer (storeAppsInUse), and the page saves that list on its
// first start (store.js).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/flashcards"
)

// storeAppIDs is the catalogue the Go side knows, in store.js's order.
var storeAppIDs = []string{"bots", "music", "video", "learn", "postkit", "phone", "archive", "csv"}

// StoreAppsState is what the Extensions page starts from.
type StoreAppsState struct {
	Known bool     `json:"known"`  // the user's choice is saved; false on the first start after an update or install
	On    []string `json:"on"`     // the apps added (until Known: the apps in use)
	InUse []string `json:"in_use"` // the apps with data on this computer
}

func isStoreApp(id string) bool {
	for _, x := range storeAppIDs {
		if x == id {
			return true
		}
	}
	return false
}

// cleanStoreApps keeps known ids once each, in catalogue order.
func cleanStoreApps(ids []string) []string {
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if isStoreApp(id) {
			seen[id] = true
		}
	}
	out := []string{}
	for _, id := range storeAppIDs {
		if seen[id] {
			out = append(out, id)
		}
	}
	return out
}

// StoreApps is the saved choice, or the apps in use before one is saved.
func (a *App) StoreApps() StoreAppsState {
	a.mu.Lock()
	saved := a.prefs.Apps
	a.mu.Unlock()
	use := a.storeAppsInUse()
	if saved == nil {
		return StoreAppsState{On: use, InUse: use}
	}
	return StoreAppsState{Known: true, On: cleanStoreApps(*saved), InUse: use}
}

// SetStoreApps saves the apps the user has added and returns the saved list.
func (a *App) SetStoreApps(on []string) []string {
	clean := cleanStoreApps(on)
	a.setPrefs(func(pr *Prefs) { pr.Apps = &clean })
	return clean
}

// storeAppOn says whether an app is added (before the choice is saved: whether it is in use).
func (a *App) storeAppOn(id string) bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	saved := a.prefs.Apps
	a.mu.Unlock()
	if saved == nil {
		for _, x := range a.storeAppsInUse() {
			if x == id {
				return true
			}
		}
		return false
	}
	for _, x := range *saved {
		if x == id {
			return true
		}
	}
	return false
}

// storeAppsInUse lists the apps with the user's own data here: bots besides the lead, music or video the user
// played, liked, listed or downloaded, flashcards, a paired phone, chats from before one mind. Post Kit and CSV
// report keep nothing, so they are never in use. Each check reads a file or two and starts no service.
func (a *App) storeAppsInUse() []string {
	var out []string
	if st := loadBotsStore(); len(st.Bots) > 1 {
		out = append(out, "bots")
	}
	dir := filepath.Join(config.Dir(), "media")
	if mediaHasData(dir, "library.json", "playlists.json", "liked.json", "recent.json", "plays.json") {
		out = append(out, "music")
	}
	if mediaHasData(dir, "recent-videos.json", "positions.json") {
		out = append(out, "video")
	}
	if len(flashcards.Decks()) > 0 {
		out = append(out, "learn")
	}
	var devs []json.RawMessage
	if b, err := os.ReadFile(filepath.Join(pairDir(), "devices.json")); err == nil && json.Unmarshal(b, &devs) == nil && len(devs) > 0 {
		out = append(out, "phone")
	}
	if archiveInUse() {
		out = append(out, "archive")
	}
	sort.SliceStable(out, func(i, j int) bool { return storeAppIndex(out[i]) < storeAppIndex(out[j]) })
	return out
}

func storeAppIndex(id string) int {
	for i, x := range storeAppIDs {
		if x == id {
			return i
		}
	}
	return len(storeAppIDs)
}

// mediaHasData says whether any of the media service's files holds more than an empty value.
func mediaHasData(dir string, names ...string) bool {
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		var v any
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		switch x := v.(type) {
		case []any:
			if len(x) > 0 {
				return true
			}
		case map[string]any:
			if len(x) > 0 {
				return true
			}
		}
	}
	return false
}

// archiveInUse says whether a chat from before one mind is saved (what ArchivedConversations lists), reading chat
// files only until it finds one.
func archiveInUse() bool {
	ents, _ := os.ReadDir(convDir())
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || strings.HasPrefix(n, ".") || !strings.HasSuffix(n, ".json") {
			continue
		}
		id := strings.TrimSuffix(n, ".json")
		if isMainChat(id) || isDesignConv(id) {
			continue
		}
		var c struct {
			Project string `json:"project"`
		}
		if b, err := os.ReadFile(filepath.Join(convDir(), n)); err == nil && json.Unmarshal(b, &c) == nil && c.Project == "" {
			return true
		}
	}
	return false
}
