package main

// Browser profiles (Unreleased). Every tab of the built-in browser used to share one profile: one set of cookies,
// local storage, IndexedDB, cache and sign-ins. Some web apps refuse, or log the other tab out, when the same account
// is open twice in one profile, and two accounts of one site can't be signed in side by side at all. Now each tab
// Argus opens lives in a profile it chooses:
//
//   - default (or nothing said): the main shared profile, exactly as before. Every tab the user opens is here.
//   - a name ("work-2"): a persistent isolated profile, made the first time it is named and reused after that.
//     Tabs opened with the same name share its session; it keeps its sign-ins across restarts.
//   - new (or ephemeral, temp, private, isolated, incognito, fresh): a throwaway isolated profile made for that tab
//     and given an id such as tmp-1a2b3c4d. A later call may name that id to open another tab in it while it is
//     alive. Its data is deleted when its last tab closes, and anything a crash left behind is deleted at the next
//     start.
//
// Different profiles never share cookies or storage: each backend gives a profile a store of its own (WebKitGTK: a
// WebKitWebContext with its own WebKitWebsiteDataManager, or an ephemeral one; WebView2: its own user data folder,
// so its own browser process; WKWebView: its own WKWebsiteDataStore; the Chrome-family engine: its own DevTools
// browser context). docs/BROWSER_PROFILES.md has the per-OS details and limits.
//
// This file is the part every engine shares: what a profile argument means, which names are allowed, where a
// profile's files live, the list of named profiles, and the clean-up of throwaway ones.

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

const (
	// profMain is the key of the main shared profile. A tab with no profile is in it.
	profMain = ""
	// profEphPrefix starts the id of every throwaway profile ("tmp-" and 8 hex digits).
	profEphPrefix = "tmp-"
	// profNameMax is the longest profile name taken.
	profNameMax = 32
	// profNamedMax caps how many named profiles can exist (each is a folder of browser data on disk).
	profNamedMax = 50
	// profEphMax caps how many throwaway profiles can be open at once (each may be a browser process of its own).
	profEphMax = 12
)

type profKind int

const (
	profUnset     profKind = iota // no profile was asked for: the call keeps today's behaviour
	profDefault                   // the main shared profile, asked for by name
	profNamed                     // a persistent isolated profile
	profEphemeral                 // a throwaway isolated profile
)

// profileReq is what a profile argument asks for. Key is the profile's key (profMain, a name, or a tmp- id); New
// means a fresh throwaway profile was made for this call (Key is its new id). NewTab is browser_open's new_tab:
// the page opens in a fresh tab of that profile, never in a tab already open (same site or not).
type profileReq struct {
	Key    string
	Kind   profKind
	New    bool
	NewTab bool
}

var (
	profNameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
	profEphRE  = regexp.MustCompile(`^tmp-[0-9a-f]{8}$`)
)

// profDefaultWords and profNewWords are what a model may write for the main profile and for a fresh one.
var (
	profDefaultWords = map[string]bool{"default": true, "main": true, "shared": true, "same": true, "primary": true}
	profNewWords     = map[string]bool{"new": true, "ephemeral": true, "temp": true, "temporary": true, "private": true,
		"isolated": true, "incognito": true, "fresh": true, "throwaway": true, "separate": true}
)

// winReservedNames are names Windows won't give a folder, whatever the extension.
var winReservedNames = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true,
	"com1": true, "com2": true, "com3": true, "com4": true, "com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
	"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true, "lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true}

// validProfileName returns the name a named profile is kept under (lowercase), or why it can't be one. Names are
// 1–32 characters of a-z, 0-9, - and _, starting with a letter or digit: never a path, never "." or "..", never a
// word that means the default or a new profile, never a tmp- id, never a name Windows reserves.
func validProfileName(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return "", errors.New("the profile name is empty")
	case len(s) > profNameMax:
		return "", fmt.Errorf("the profile name is longer than %d characters", profNameMax)
	case strings.ContainsAny(s, `/\:.`) || strings.Contains(s, ".."):
		return "", errors.New("a profile name can't contain / \\ : or .")
	case !profNameRE.MatchString(s):
		return "", errors.New("a profile name uses only letters, digits, - and _, and starts with a letter or digit")
	case profDefaultWords[s] || profNewWords[s]:
		return "", fmt.Errorf("%q means a kind of profile, not a name", s)
	case strings.HasPrefix(s, profEphPrefix):
		return "", errors.New("names starting with tmp- are kept for throwaway profiles")
	case winReservedNames[s]:
		return "", fmt.Errorf("%q is a name Windows keeps for itself", s)
	}
	return s, nil
}

// parseProfileArg reads a tool's profile argument. "" asks for nothing (today's behaviour); a default word for the
// main profile; a new word for a fresh throwaway profile; a live tmp- id for that throwaway profile; anything else
// must be a valid name.
func parseProfileArg(raw string) (profileReq, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "":
		return profileReq{Kind: profUnset}, nil
	case profDefaultWords[s]:
		return profileReq{Key: profMain, Kind: profDefault}, nil
	case profNewWords[s]:
		if n := ephemeralCount(); n >= profEphMax {
			return profileReq{}, fmt.Errorf("%d throwaway profiles are open already; close the tabs of one first", n)
		}
		return profileReq{Key: newEphemeralKey(), Kind: profEphemeral, New: true}, nil
	case strings.HasPrefix(s, profEphPrefix):
		if !profEphRE.MatchString(s) {
			return profileReq{}, fmt.Errorf("%q isn't a throwaway profile id (they look like tmp-1a2b3c4d)", s)
		}
		if !ephemeralLive(s) {
			return profileReq{}, fmt.Errorf("throwaway profile %s is gone (its last tab closed and its data was deleted); use \"new\" for a fresh one", s)
		}
		return profileReq{Key: s, Kind: profEphemeral}, nil
	}
	name, err := validProfileName(s)
	if err != nil {
		return profileReq{}, err
	}
	if !namedExists(name) && namedCount() >= profNamedMax {
		return profileReq{}, fmt.Errorf("there are %d named profiles already", profNamedMax)
	}
	return profileReq{Key: name, Kind: profNamed}, nil
}

// profileKindOf names the kind of a profile key: "default", "named" or "ephemeral".
func profileKindOf(key string) string {
	switch {
	case key == profMain:
		return "default"
	case profEphRE.MatchString(key):
		return "ephemeral"
	}
	return "named"
}

// profileLabel is how a result names a profile: "default", "work-2", "tmp-1a2b3c4d (throwaway)".
func profileLabel(key string) string {
	switch profileKindOf(key) {
	case "default":
		return "default"
	case "ephemeral":
		return key + " (throwaway)"
	}
	return key
}

// isEphemeralKey says the key is a throwaway profile's.
func isEphemeralKey(key string) bool { return profEphRE.MatchString(key) }

func newEphemeralKey() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		t := time.Now().UnixNano()
		b = [4]byte{byte(t), byte(t >> 8), byte(t >> 16), byte(t >> 24)}
	}
	return profEphPrefix + hex.EncodeToString(b[:])
}

// ---------------- where a profile's files live ----------------

// browserProfilesRoot holds the files of every named and throwaway profile, by engine. The main profile keeps the
// folders it always had (browser-webkit, browser-webview2, browser), so nothing moves for existing users.
func browserProfilesRoot() string { return filepath.Join(config.Dir(), "browser-profiles") }

// profileDir is the folder of a named or throwaway profile for an engine ("webkit", "webview2", "chromium"):
// <root>/<engine>/<name> or <root>/<engine>-ephemeral/<tmp-id>. The main profile has no folder here (its folder is
// the engine's own) and an invalid key is refused, so the folder is always inside the root.
func profileDir(engine, key string) (string, error) {
	if !profNameRE.MatchString(engine) {
		return "", fmt.Errorf("bad engine %q", engine)
	}
	root := browserProfilesRoot()
	var dir string
	switch {
	case key == profMain:
		return "", errors.New("the default profile keeps its own folder")
	case isEphemeralKey(key):
		dir = filepath.Join(root, engine+"-ephemeral", key)
	default:
		name, err := validProfileName(key)
		if err != nil || name != key {
			return "", fmt.Errorf("bad profile %q", key)
		}
		dir = filepath.Join(root, engine, name)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", fmt.Errorf("profile %q would be outside its folder", key)
	}
	return dir, nil
}

// removeAllRetry deletes dir, trying again for a while when a file in it is still held (WebView2's browser process
// lets go of its user data folder a moment after its last view closes). It never deletes a folder outside the
// profiles root.
func removeAllRetry(dir string, tries int, wait time.Duration) error {
	root := browserProfilesRoot()
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return fmt.Errorf("not removing %s: it isn't a profile folder", dir)
	}
	if tries < 1 {
		tries = 1
	}
	for i := 0; ; i++ {
		err = os.RemoveAll(dir)
		if err == nil {
			if _, serr := os.Stat(dir); os.IsNotExist(serr) {
				return nil
			}
		}
		if i+1 >= tries {
			if err == nil {
				err = fmt.Errorf("%s is still there", dir)
			}
			return err
		}
		time.Sleep(wait)
		if wait < 2*time.Second {
			wait *= 2
		}
	}
}

var profSweepOnce sync.Once

// sweepEphemeralProfiles deletes what throwaway profiles left on disk when Argus last stopped without closing them
// (a crash, a forced quit). It runs once per launch, before the browser opens its first tab, so no throwaway
// profile of this run can be in use yet.
func sweepEphemeralProfiles() {
	profSweepOnce.Do(func() { sweepEphemeralDirs(browserProfilesRoot()) })
}

// sweepEphemeralDirs deletes every tmp- folder under root's <engine>-ephemeral folders; nothing else is touched.
func sweepEphemeralDirs(root string) int {
	n := 0
	engines, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	for _, e := range engines {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), "-ephemeral") {
			continue
		}
		base := filepath.Join(root, e.Name())
		kids, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, k := range kids {
			if !profEphRE.MatchString(k.Name()) {
				continue
			}
			if os.RemoveAll(filepath.Join(base, k.Name())) == nil {
				n++
			}
		}
	}
	return n
}

// ---------------- the profiles Argus knows ----------------

// profileMeta is one named profile in browser-profiles.json.
type profileMeta struct {
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used"`
}

var browserProfs struct {
	mu     sync.Mutex
	loaded bool
	named  map[string]profileMeta
	eph    map[string]time.Time // live throwaway profiles, by id, with when they were made
}

func browserProfilesFile() string { return filepath.Join(config.Dir(), "browser-profiles.json") }

func profLoadLocked() {
	if browserProfs.loaded {
		return
	}
	browserProfs.loaded = true
	browserProfs.named = map[string]profileMeta{}
	if browserProfs.eph == nil {
		browserProfs.eph = map[string]time.Time{}
	}
	raw, err := os.ReadFile(browserProfilesFile())
	if err != nil {
		return
	}
	var list []profileMeta
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	for _, p := range list {
		if name, err := validProfileName(p.Name); err == nil && name == p.Name {
			browserProfs.named[name] = p
		}
	}
}

func profSaveLocked() {
	list := make([]profileMeta, 0, len(browserProfs.named))
	for _, p := range browserProfs.named {
		list = append(list, p)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(config.Dir(), 0o700)
	_ = writeFileAtomic(browserProfilesFile(), raw, 0o600)
}

// profileTouch records that a tab opened in profile key: a named profile is added to (or dated in) the list, a
// throwaway one is marked live.
func profileTouch(key string) {
	if key == profMain {
		return
	}
	browserProfs.mu.Lock()
	defer browserProfs.mu.Unlock()
	profLoadLocked()
	now := time.Now().UTC()
	if isEphemeralKey(key) {
		if _, ok := browserProfs.eph[key]; !ok {
			browserProfs.eph[key] = now
		}
		return
	}
	p, ok := browserProfs.named[key]
	if !ok {
		p = profileMeta{Name: key, Created: now}
	}
	p.LastUsed = now
	browserProfs.named[key] = p
	profSaveLocked()
}

// profileGone forgets a throwaway profile whose last tab closed.
func profileGone(key string) {
	if !isEphemeralKey(key) {
		return
	}
	browserProfs.mu.Lock()
	profLoadLocked()
	delete(browserProfs.eph, key)
	browserProfs.mu.Unlock()
}

func ephemeralLive(key string) bool {
	browserProfs.mu.Lock()
	defer browserProfs.mu.Unlock()
	profLoadLocked()
	_, ok := browserProfs.eph[key]
	return ok
}

func ephemeralCount() int {
	browserProfs.mu.Lock()
	defer browserProfs.mu.Unlock()
	profLoadLocked()
	return len(browserProfs.eph)
}

func namedExists(name string) bool {
	browserProfs.mu.Lock()
	defer browserProfs.mu.Unlock()
	profLoadLocked()
	_, ok := browserProfs.named[name]
	return ok
}

func namedCount() int {
	browserProfs.mu.Lock()
	defer browserProfs.mu.Unlock()
	profLoadLocked()
	return len(browserProfs.named)
}

// profileInUse says whether any of tabs is in profile key (the tab being closed already left out).
func profileInUse(key string, tabs []BrowserTab) bool {
	for _, t := range tabs {
		if t.Profile == key {
			return true
		}
	}
	return false
}

// ProfileInfo is one profile as browser_tabs profiles and the Browser view list it.
type ProfileInfo struct {
	Key    string   `json:"key"`  // "" for the default profile
	Name   string   `json:"name"` // "default", the name, or the tmp- id
	Kind   string   `json:"kind"` // default, named, ephemeral
	Tabs   []string `json:"tabs"` // ids of its open tabs
	Kept   bool     `json:"kept"` // its data stays after its tabs close
	Shared bool     `json:"shared"`
}

// listProfiles is the default profile, every named profile and every live throwaway profile, each with the ids of
// its open tabs in tabs.
func listProfiles(tabs []BrowserTab) []ProfileInfo {
	byKey := map[string][]string{}
	for _, t := range tabs {
		byKey[t.Profile] = append(byKey[t.Profile], t.ID)
	}
	browserProfs.mu.Lock()
	profLoadLocked()
	var named, eph []string
	for n := range browserProfs.named {
		named = append(named, n)
	}
	for k := range browserProfs.eph {
		eph = append(eph, k)
	}
	browserProfs.mu.Unlock()
	// A tab can be in a profile the list doesn't hold yet (a test, or a file that couldn't be written): show it too.
	seen := map[string]bool{}
	for _, n := range append(append([]string{}, named...), eph...) {
		seen[n] = true
	}
	for k := range byKey {
		if k == profMain || seen[k] {
			continue
		}
		if isEphemeralKey(k) {
			eph = append(eph, k)
		} else {
			named = append(named, k)
		}
	}
	sort.Strings(named)
	sort.Strings(eph)
	out := []ProfileInfo{{Key: profMain, Name: "default", Kind: "default", Tabs: nz(byKey[profMain]), Kept: true, Shared: true}}
	for _, n := range named {
		out = append(out, ProfileInfo{Key: n, Name: n, Kind: "named", Tabs: nz(byKey[n]), Kept: true})
	}
	for _, k := range eph {
		out = append(out, ProfileInfo{Key: k, Name: k, Kind: "ephemeral", Tabs: nz(byKey[k])})
	}
	return out
}

func nz(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// profileTabber is a native browser whose tabs can each live in a profile of their own.
type profileTabber interface {
	// NewTabIn opens rawURL in a new tab in profile key (profMain, a name or a tmp- id); front=false leaves the tab
	// in front where it is (a browser task's tab).
	NewTabIn(rawURL, key string, front bool) (string, error)
	// TabProfile is the profile of tab id, and whether the tab is open.
	TabProfile(id string) (string, bool)
}

// profilesSupported says whether the browser in use can open tabs in other profiles, and when not, why.
func profilesSupported(nb nativeBrowser) (bool, string) {
	if nb == nil {
		return chromiumProfilesSupported()
	}
	if _, ok := nb.(profileTabber); ok {
		return true, ""
	}
	return false, "this browser (" + nb.Name() + ") keeps every tab in one profile"
}

// profileOpenNote is what an open adds to its result about the profile: nothing when no profile was asked for and
// the tab is in the default one (results read as they always did), else the tab and its profile, and for a fresh
// throwaway profile the id that opens another tab in it.
func profileOpenNote(nb nativeBrowser, tabID string, req profileReq) string {
	key := req.Key
	if pt, ok := nb.(profileTabber); ok && tabID != "" {
		if p, open := pt.TabProfile(tabID); open {
			key = p
		}
	} else if req.Kind == profUnset {
		key = profMain
	}
	if req.Kind == profUnset && key == profMain {
		return ""
	}
	return profileNote(tabID, key, req)
}

// profileNote names the tab and its profile key, for an open's result.
func profileNote(tabID, key string, req profileReq) string {
	note := " in tab " + tabID + ", profile " + profileLabel(key)
	switch {
	case req.New:
		note += `: a fresh isolated profile, deleted when its last tab closes (profile "` + key + `" opens another tab in it)`
	case profileKindOf(key) == "named" && !namedProfilesKept():
		note += ": isolated; tabs with the same profile share its sign-ins while Argus runs (this browser can't keep a second profile on disk)"
	case profileKindOf(key) == "named":
		note += ": isolated, kept across restarts; tabs with the same profile share its sign-ins"
	case profileKindOf(key) == "default":
		note += ": the shared main profile"
	}
	return note
}

// profileKeeper is a native browser that can say whether its named profiles outlive the app (WKWebView before
// macOS 14 can't: its named profiles last while Argus runs).
type profileKeeper interface {
	ProfilesKept() bool
}

// namedProfilesKept says whether named profiles of the native browser in use are kept across restarts.
func namedProfilesKept() bool {
	if k, ok := activeNativeBrowser().(profileKeeper); ok {
		return k.ProfilesKept()
	}
	return true
}

// profileStoreUUID is the persistent store identifier of named profile name where a store is named by a UUID
// (WKWebsiteDataStore on macOS 14+): a name-based (version 5 style) UUID, so the same name finds the same store after
// a restart, two names never share one, and none is the default profile's fixed identifier.
func profileStoreUUID(name string) string {
	h := sha1.Sum([]byte("argus-browser-profile:" + name))
	h[6] = (h[6] & 0x0f) | 0x50
	h[8] = (h[8] & 0x3f) | 0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", h[0:4], h[4:6], h[6:8], h[8:10], h[10:16])
}
