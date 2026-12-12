package main

// Site permissions for the built-in browser (hark/browser-permissions, Dec 2026).
//
// Before this, WebKitGTK denied every camera, microphone, location and notification request without a word, so
// a page like Hark's composer said "Microphone access is blocked. Allow it in your browser's site settings" and
// Argus had no site settings to allow it in. Now a request the user hasn't answered for that site waits on a bar
// above the page (Allow / Block); the answer is remembered per site (origin) and can be changed or reset from the
// site panel behind the padlock in the address bar.
//
// The store is engine-neutral: the native engines (WebKitGTK on Linux, WKWebView on macOS 12+) hand each request
// to browserPermRequest with a resolve func, and call it back from the main thread themselves. WebView2 (Windows)
// keeps its own built-in prompt and per-site memory; see docs/hark-audit/BROWSER_PERMISSIONS.md.

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// The kinds a site can ask for, in the order the bar names them.
const (
	permMic    = "microphone"
	permCam    = "camera"
	permGeo    = "location"
	permNotify = "notifications"
)

var permKindsAll = []string{permMic, permCam, permGeo, permNotify}

const (
	permAllow = "allow"
	permBlock = "block"
	permAsk   = "ask" // no saved answer: the bar asks
)

// permAskTimeout: a request nobody answers is denied after this, so the page's promise settles.
const permAskTimeout = 3 * time.Minute

// PermAsk is a request waiting on the user, as the Browser view draws it.
type PermAsk struct {
	ID     int      `json:"id"`
	Tab    string   `json:"tab"`
	Origin string   `json:"origin"`
	Kinds  []string `json:"kinds"`
}

// SitePerm is one site's saved answers.
type SitePerm struct {
	Origin string            `json:"origin"`
	Perms  map[string]string `json:"perms"`
}

type pendingPerm struct {
	PermAsk
	at      time.Time
	resolve []func(bool)
}

type permStore struct {
	mu      sync.Mutex
	loaded  bool
	path    string // empty: config.Dir() (tests set a temp file)
	sites   map[string]map[string]string
	pending []*pendingPerm
	next    int
}

var browserPerms = &permStore{}

// permOrigin reduces a page URL to the origin permissions are kept under: scheme://host[:port], lower case.
// Anything that isn't http(s) has no origin to grant to.
func permOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	s := strings.ToLower(u.Scheme)
	if s != "http" && s != "https" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if p := u.Port(); p != "" && !(s == "http" && p == "80") && !(s == "https" && p == "443") {
		h += ":" + p
	}
	return s + "://" + h
}

func permKinds(mic, cam, geo, notify bool) []string {
	var k []string
	if mic {
		k = append(k, permMic)
	}
	if cam {
		k = append(k, permCam)
	}
	if geo {
		k = append(k, permGeo)
	}
	if notify {
		k = append(k, permNotify)
	}
	return k
}

func validPermKind(k string) bool {
	for _, x := range permKindsAll {
		if x == k {
			return true
		}
	}
	return false
}

func (s *permStore) file() string {
	if s.path != "" {
		return s.path
	}
	return filepath.Join(config.Dir(), "browser-permissions.json")
}

func (s *permStore) loadLocked() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.sites = map[string]map[string]string{}
	b, err := os.ReadFile(s.file())
	if err != nil {
		return
	}
	var list []SitePerm
	if json.Unmarshal(b, &list) != nil {
		return
	}
	for _, sp := range list {
		o := permOrigin(sp.Origin)
		if o == "" {
			continue
		}
		for k, v := range sp.Perms {
			if validPermKind(k) && (v == permAllow || v == permBlock) {
				if s.sites[o] == nil {
					s.sites[o] = map[string]string{}
				}
				s.sites[o][k] = v
			}
		}
	}
}

func (s *permStore) listLocked() []SitePerm {
	out := make([]SitePerm, 0, len(s.sites))
	for o, m := range s.sites {
		if len(m) == 0 {
			continue
		}
		cp := make(map[string]string, len(m))
		for k, v := range m {
			cp[k] = v
		}
		out = append(out, SitePerm{Origin: o, Perms: cp})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Origin < out[j].Origin })
	return out
}

func (s *permStore) saveLocked() {
	b, err := json.MarshalIndent(s.listLocked(), "", "  ")
	if err != nil {
		return
	}
	f := s.file()
	_ = os.MkdirAll(filepath.Dir(f), 0o700)
	tmp := f + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, f)
	}
}

// decideLocked: a saved Block on any kind denies; a saved Allow on every kind grants; otherwise ask.
func (s *permStore) decideLocked(origin string, kinds []string) (allow, known bool) {
	m := s.sites[origin]
	all := len(kinds) > 0
	for _, k := range kinds {
		switch m[k] {
		case permBlock:
			return false, true
		case permAllow:
		default:
			all = false
		}
	}
	return all, all
}

// request takes one permission request from a page. resolve is always called exactly once, on its own
// goroutine (the native callers answer from their main thread, and may be calling from it).
func (s *permStore) request(tab, pageURL string, kinds []string, resolve func(bool)) {
	origin := permOrigin(pageURL)
	if origin == "" || len(kinds) == 0 {
		go resolve(false)
		return
	}
	s.mu.Lock()
	s.loadLocked()
	if allow, known := s.decideLocked(origin, kinds); known {
		s.mu.Unlock()
		go resolve(allow)
		return
	}
	// The same tab asking the same thing again (a page retrying getUserMedia) joins the request already shown.
	for _, p := range s.pending {
		if p.Tab == tab && p.Origin == origin && sameKinds(p.Kinds, kinds) {
			p.resolve = append(p.resolve, resolve)
			s.mu.Unlock()
			return
		}
	}
	s.next++
	s.pending = append(s.pending, &pendingPerm{PermAsk: PermAsk{ID: s.next, Tab: tab, Origin: origin, Kinds: kinds}, at: time.Now(), resolve: []func(bool){resolve}})
	s.mu.Unlock()
	browserPermChanged()
}

func sameKinds(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func settle(p *pendingPerm, allow bool) {
	for _, r := range p.resolve {
		go r(allow)
	}
}

// answer settles a waiting request. remember saves the answer for every kind it asked for, and settles any
// other waiting request from that site the saved answers now decide.
func (s *permStore) answer(id int, allow, remember bool) bool {
	s.mu.Lock()
	s.loadLocked()
	var hit *pendingPerm
	rest := s.pending[:0]
	for _, p := range s.pending {
		if p.ID == id {
			hit = p
			continue
		}
		rest = append(rest, p)
	}
	s.pending = rest
	if hit == nil {
		s.mu.Unlock()
		return false
	}
	var done []*pendingPerm
	var doneAllow []bool
	if remember {
		v := permBlock
		if allow {
			v = permAllow
		}
		if s.sites[hit.Origin] == nil {
			s.sites[hit.Origin] = map[string]string{}
		}
		for _, k := range hit.Kinds {
			s.sites[hit.Origin][k] = v
		}
		s.saveLocked()
		keep := s.pending[:0]
		for _, p := range s.pending {
			if p.Origin == hit.Origin {
				if a, known := s.decideLocked(p.Origin, p.Kinds); known {
					done, doneAllow = append(done, p), append(doneAllow, a)
					continue
				}
			}
			keep = append(keep, p)
		}
		s.pending = keep
	}
	s.mu.Unlock()
	settle(hit, allow)
	for i, p := range done {
		settle(p, doneAllow[i])
	}
	return true
}

// prune denies requests whose tab is gone, whose tab moved to another site, or that waited too long.
// tabURL maps each live tab's id to its URL. It reports whether anything was dropped.
func (s *permStore) prune(tabURL map[string]string, now time.Time) bool {
	s.mu.Lock()
	var drop []*pendingPerm
	keep := s.pending[:0]
	for _, p := range s.pending {
		u, live := tabURL[p.Tab]
		if !live || permOrigin(u) != p.Origin || now.Sub(p.at) > permAskTimeout {
			drop = append(drop, p)
			continue
		}
		keep = append(keep, p)
	}
	s.pending = keep
	s.mu.Unlock()
	for _, p := range drop {
		settle(p, false)
	}
	return len(drop) > 0
}

// waiting is what the bar shows for one tab: the oldest request first.
func (s *permStore) waiting(tab string) []PermAsk {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []PermAsk
	for _, p := range s.pending {
		if p.Tab == tab {
			out = append(out, p.PermAsk)
		}
	}
	return out
}

func (s *permStore) list() []SitePerm {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	return s.listLocked()
}

// set changes one saved answer: allow, block, or ask (forget it). Kind "" with state ask forgets the whole site.
func (s *permStore) set(origin, kind, state string) []SitePerm {
	o := permOrigin(origin)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if o == "" || (kind != "" && !validPermKind(kind)) {
		return s.listLocked()
	}
	switch {
	case kind == "" && state == permAsk:
		delete(s.sites, o)
	case state == permAsk:
		delete(s.sites[o], kind)
		if len(s.sites[o]) == 0 {
			delete(s.sites, o)
		}
	case kind != "" && (state == permAllow || state == permBlock):
		if s.sites[o] == nil {
			s.sites[o] = map[string]string{}
		}
		s.sites[o][kind] = state
	default:
		return s.listLocked()
	}
	s.saveLocked()
	return s.listLocked()
}

// mediaAllowed: may this site list the user's cameras and microphones by name (enumerateDevices)?
// Only once it has camera or microphone access, as in Chrome.
func (s *permStore) mediaAllowed(pageURL string) bool {
	o := permOrigin(pageURL)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	m := s.sites[o]
	return m[permMic] == permAllow || m[permCam] == permAllow
}

// browserPermChanged redraws the Browser view (the bar appeared or went away).
var browserPermChanged = func() {
	go hostBrowser.emitState()
}

// ---------- What the Browser view calls ----------

// BrowserPermAnswer answers the bar: allow or block, remembered for the site unless remember is false.
func (a *App) BrowserPermAnswer(id int, allow, remember bool) BrowserView {
	browserPerms.answer(id, allow, remember)
	return hostBrowser.view()
}

// BrowserSitePerms lists every site with a saved answer.
func (a *App) BrowserSitePerms() []SitePerm { return browserPerms.list() }

// BrowserSetSitePerm sets one site's answer for one kind: allow, block, or ask. kind "" with ask resets the site.
func (a *App) BrowserSetSitePerm(origin, kind, state string) []SitePerm {
	return browserPerms.set(origin, kind, state)
}
