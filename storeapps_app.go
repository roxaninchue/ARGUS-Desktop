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
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// storeAppIDs is the catalogue the Go side knows, in store.js's order.
var storeAppIDs = []string{"bots", "music", "video", "learn", "postkit", "phone", "archive", "csv"}

// storeAppNames is each app's name as the Store shows it.
var storeAppNames = map[string]string{"bots": "Bots", "music": "Music", "video": "Video", "learn": "Learn", "postkit": "Post Kit",
	"phone": "Phone Link", "archive": "Archive", "csv": "CSV Report"}

// storeAppTools are the agent tools each app brings. A tool of an app that isn't added is never sent, listed or found,
// and a call by its name is answered with storeAppOff's line (tools.Off). media_download serves Music and Video, so
// either one keeps it. The team tools (bots_team.go), open_view's app views and the pure chat's media tool follow
// the same choice where they are built.
var storeAppTools = map[string][]string{
	"music_play": {"music"}, "music_ops": {"music"}, "jamendo_setup": {"music"},
	"video_ops":      {"video"},
	"media_download": {"music", "video"},
	"flashcards_add": {"learn"}, "flashcards_due": {"learn"}, "flashcards_review": {"learn"},
	"phone_ask":  {"phone"},
	"csv_report": {"csv"}, "csv_summary": {"csv"},
}

// storeAppViews are the views open_view takes that belong to an app (the view id is the app id).
var storeAppViews = []string{"bots", "music", "video", "learn", "postkit", "phone", "archive"}

func init() {
	tools.Off = func(name string) string { return theApp.storeToolOff(name) }
	viewOff = func(view string) string { return theApp.storeViewOff(view) }
}

// storeAppOff is the line a call to an app that isn't added gets: a fact with the way forward.
func storeAppOff(id string) string {
	return storeAppNames[id] + " isn't added. The user adds it from Extensions, and it is ready at once."
}

// storeToolOff says why an agent tool can't run now ("" = it can).
func (a *App) storeToolOff(name string) string {
	ids, ok := storeAppTools[name]
	if !ok {
		return ""
	}
	for _, id := range ids {
		if a.storeAppOn(id) {
			return ""
		}
	}
	return storeAppOff(ids[0])
}

// storeViewOff says why open_view can't open a view now ("" = it can).
func (a *App) storeViewOff(view string) string {
	if !toolNamed(storeAppViews, view) || a.storeAppOn(view) {
		return ""
	}
	return storeAppOff(view)
}

// storeViewIDs is open_view's views less the apps that aren't added.
func (a *App) storeViewIDs() []string {
	var out []string
	for _, v := range viewIDs() {
		if a.storeViewOff(v) == "" {
			out = append(out, v)
		}
	}
	return out
}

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
	saved := a.apps.Load()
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
	a.apps.Store(&clean)
	return clean
}

// storeAppOn says whether an app is added (before the choice is saved: whether it is in use). It never takes a.mu,
// since the tool lists that ask are built in places that hold it.
func (a *App) storeAppOn(id string) bool {
	if a == nil {
		return true
	}
	saved := a.apps.Load()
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
