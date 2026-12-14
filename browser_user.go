package main

// The browser's own tools for the user (Finn, 2026-12-14: "The browser grants Argus lots of control but the user
// cannot access some of those features"). Argus could open private and profile tabs, list every tab with what is
// going on in it and close them in bulk, collect a page's pictures and videos and save them, read a page as clean
// text, take a screenshot, watch a page until it says something, and see the page's own network calls. The user had
// none of it. These are the same engine's abilities, called from the Browser view (frontend/dist/browser-tools.js):
//   - BrowserNewTabIn: a new tab in a private (throwaway) profile or a named one; BrowserProfiles and
//     BrowserForgetProfile behind the + menu's Manage profiles.
//   - BrowserTabsInfo and BrowserCloseTabs: the Tabs overview (who opened each tab, whether a task works in it, typed
//     text not sent, sound playing, asleep).
//   - BrowserPageMedia and BrowserSaveMedia: Pictures and videos, saved to Downloads/<brand>/<site>.
//   - BrowserReadText and BrowserSaveText: Read as text.
//   - BrowserScreenshot: the visible page, saved to Downloads/<brand>.
//   - BrowserNetwork: the page's resource timings (fetch and XHR first), read from the page itself so it works on
//     every engine, the native webviews included (they have no DevTools protocol).
//   - BrowserWatchStart / BrowserWatchStop / BrowserWatches: check a tab every few seconds until a text appears (or
//     goes) and notify the user. Each watch follows its own tab, so switching tabs doesn't move it.
// Everything here acts for the user: nothing is marked as Argus's, and nothing waits for Argus's turn.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/notify"
)

// ---------------- where things are saved ----------------

// userSaveDirHook replaces the save folder in tests.
var userSaveDirHook func() string

// userSaveDir is Downloads/<brand>: what the user saves from the browser, where they look for downloads.
func userSaveDir() string {
	if userSaveDirHook != nil {
		return userSaveDirHook()
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), brand.NAME)
	}
	return filepath.Join(home, "Downloads", brand.NAME)
}

// userFileStem is a short, safe file name stem from a page title or host.
func userFileStem(s, fallback string) string {
	s = strings.Join(strings.Fields(s), " ")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || r < 32:
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(strings.TrimSpace(b.String()), ".-")
	if len([]rune(out)) > 60 {
		out = strings.TrimSpace(string([]rune(out)[:60]))
	}
	if out == "" {
		out = fallback
	}
	return out
}

// userFreePath is dir/stem+ext, or stem (2)+ext and so on when that is taken.
func userFreePath(dir, stem, ext string) string {
	p := filepath.Join(dir, stem+ext)
	for i := 2; i < 1000; i++ {
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
	}
	return p
}

func hostOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// ---------------- the page in front ----------------

// userEvalHook replaces the page in tests.
var userEvalHook pageEval

// userPageEval runs scripts in the tab in front of the user, on whichever engine is in use.
func userPageEval(ctx context.Context) (pageEval, error) {
	if userEvalHook != nil {
		return userEvalHook, nil
	}
	if nb := activeNativeBrowser(); nb != nil {
		if err := nb.Ensure(hostBrowser.emitState); err != nil {
			return nil, err
		}
		return nativePageEval(nb), nil
	}
	s, err := webSession(ctx, hostWebID)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, js string, out any) error {
		if s.conn == nil {
			return errors.New("the browser isn't connected")
		}
		return s.conn.eval(ctx, js, out)
	}, nil
}

// ---------------- private and profile tabs ----------------

// BrowserProfilesView is the + menu's list of profiles and whether this engine can open tabs in them.
type BrowserProfilesView struct {
	Supported bool          `json:"supported"`
	Why       string        `json:"why,omitempty"`
	Kept      bool          `json:"kept"` // named profiles outlive the app on this engine
	Profiles  []ProfileInfo `json:"profiles"`
}

// BrowserProfiles lists the default profile, every named one and every live private one, with their open tabs.
func (a *App) BrowserProfiles() BrowserProfilesView {
	v := hostBrowser.view()
	ok, why := profilesSupported(activeNativeBrowser())
	return BrowserProfilesView{Supported: ok, Why: why, Kept: namedProfilesKept(), Profiles: listProfiles(v.Tabs)}
}

// BrowserNewTabIn opens a new tab for the user in profile: "" or "default" for the shared profile, "private" for a
// fresh throwaway profile (deleted with its last tab), a tmp- id for that private profile, or a name for a kept one
// (made the first time it is used).
func (a *App) BrowserNewTabIn(raw, profile string) BrowserView {
	b := hostBrowser
	fail := func(msg string) BrowserView {
		v := b.view()
		v.Error = msg
		return v
	}
	if strings.TrimSpace(profile) == "" {
		return a.BrowserNewTab(raw)
	}
	req, err := parseProfileArg(profile)
	if err != nil {
		return fail(err.Error())
	}
	if req.Kind == profDefault || req.Kind == profUnset {
		return a.BrowserNewTab(raw)
	}
	u := ""
	if strings.TrimSpace(raw) != "" {
		u = browserNormalize(raw)
	}
	if nb := activeNativeBrowser(); nb != nil {
		if err := nb.Ensure(b.emitState); err != nil {
			return BrowserView{Native: true, Error: err.Error(), Tabs: []BrowserTab{}}
		}
		pt, ok := nb.(profileTabber)
		if !ok {
			_, why := profilesSupported(nb)
			return fail("Private and profile tabs aren't available here: " + why + ".")
		}
		prev := coopFrontTab()
		id, err := pt.NewTabIn(u, req.Key, true)
		if err != nil {
			return fail(err.Error())
		}
		profileTouch(req.Key)
		coopUserLeft(prev)
		coopUserTouch(id) // a tab the user opened is theirs
		b.emitState()
		return b.view()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req.NewTab = true
	prev := coopFrontTab()
	id, err := chromiumOpenInProfile(ctx, req, u)
	if err != nil {
		return fail(err.Error())
	}
	forgetAgentTab(id) // chromiumOpenInProfile marks the tabs it opens as Argus's; this one is the user's
	coopUserLeft(prev)
	coopUserTouch(id)
	if u != "" {
		return a.BrowserNavigate(u)
	}
	b.emitState()
	return b.view()
}

// BrowserForgetProfile deletes named profile name (its sign-ins, cookies and site data) after the system's own
// confirmation. It returns what happened in the user's words ("" when they said no).
func (a *App) BrowserForgetProfile(name string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	var open int
	for _, t := range hostBrowser.view().Tabs {
		if t.Profile == n {
			open++
		}
	}
	if open > 0 {
		return fmt.Sprintf("Close the %d tab(s) in %s first, then delete it.", open, n)
	}
	out := a.tabsForgetProfile(n)
	switch {
	case strings.HasPrefix(out, "Deleted profile"):
		return "Deleted " + n + ": its sign-ins, cookies and site data are gone."
	case strings.Contains(out, "the user said no"):
		return ""
	case strings.HasPrefix(out, "Not deleted: "):
		s := strings.TrimPrefix(out, "Not deleted: ")
		if i := strings.Index(s, ". "); i > 0 {
			s = s[:i+1]
		}
		return "Not deleted: " + s
	}
	return out
}

// ---------------- the Tabs overview ----------------

// BrowserTabInfo is one tab as the Tabs overview shows it.
type BrowserTabInfo struct {
	BrowserTab
	Front   bool   `json:"front"`
	Asleep  bool   `json:"asleep"`
	Owner   string `json:"owner"`          // you, argus or task
	Task    string `json:"task,omitempty"` // the browser task still working in it
	UserIn  bool   `json:"user_in"`
	Read    bool   `json:"read"`  // the tab could be read from behind (typed, playing and text below are known)
	Typed   int    `json:"typed"` // fields with typed text not sent
	Playing bool   `json:"playing"`
	Snippet string `json:"snippet,omitempty"`
}

// BrowserTabsInfo is every tab with what is going on in it. Each tab is read from behind where the engine can, with
// a short time limit, so the list comes back quickly even with many tabs.
func (a *App) BrowserTabsInfo() []BrowserTabInfo {
	v := tabsView()
	busy := a.busyTaskTabs()
	out := make([]BrowserTabInfo, len(v.Tabs))
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, t := range v.Tabs {
		info := BrowserTabInfo{BrowserTab: t, Front: t.ID == v.Current, Asleep: isSleepingTab(t.ID), Owner: "you"}
		switch sess := taskOfTab(t.ID); {
		case busy[t.ID] != "":
			info.Owner, info.Task = "task", busy[t.ID]
		case sess != "" || isAgentTab(t.ID) || t.Agent:
			info.Owner = "argus"
		}
		info.UserIn, _ = coopUserIn(t.ID)
		out[i] = info
		if info.Asleep {
			continue
		}
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if l, ok := lookTab(ctx, id); ok {
				out[i].Read, out[i].Typed, out[i].Playing, out[i].Snippet = true, l.Typed, l.Playing, clipShortCU(l.Text, 140)
			}
		}(i, t.ID)
	}
	wg.Wait()
	return out
}

// BrowserCloseTabs closes the tabs the user picked in the Tabs overview.
func (a *App) BrowserCloseTabs(ids []string) BrowserView {
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		a.BrowserCloseTab(id)
	}
	hostBrowser.emitState()
	return hostBrowser.view()
}

// ---------------- pictures and videos ----------------

// BrowserMediaView is the page's pictures and media for the drawer.
type BrowserMediaView struct {
	URL   string      `json:"url"`
	Title string      `json:"title"`
	Items []mediaItem `json:"items"`
	Error string      `json:"error,omitempty"`
}

// BrowserPageMedia reads the pictures, videos and audio on the page in front (the same reading Argus's
// browser_media uses: the largest of each srcset, lazy images, posters, og:image, backgrounds; no trackers or ads).
func (a *App) BrowserPageMedia() BrowserMediaView {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run, err := userPageEval(ctx)
	if err != nil {
		return BrowserMediaView{Items: []mediaItem{}, Error: err.Error()}
	}
	var pg mediaRawPage
	if err := run(ctx, fmt.Sprintf(webMediaJS, webMediaBgScan), &pg); err != nil {
		return BrowserMediaView{Items: []mediaItem{}, Error: "The page's pictures couldn't be read: " + err.Error()}
	}
	items, _ := mediaClean(pg, "", webMediaMost)
	if items == nil {
		items = []mediaItem{}
	}
	return BrowserMediaView{URL: pg.URL, Title: pg.Title, Items: items}
}

// BrowserSaveResult says where saved files went and what couldn't be saved.
type BrowserSaveResult struct {
	Dir    string   `json:"dir"`
	Saved  []string `json:"saved"`
	Errors []string `json:"errors"`
}

// BrowserSaveMedia downloads the picked pictures and videos into Downloads/<brand>/<site> (the public web only, as
// for Argus; at most 60 at a time).
func (a *App) BrowserSaveMedia(urls []string, page string) BrowserSaveResult {
	dir := filepath.Join(userSaveDir(), userFileStem(hostOfURL(page), "pictures"))
	res := BrowserSaveResult{Dir: dir, Saved: []string{}, Errors: []string{}}
	if len(urls) > 60 {
		res.Errors = append(res.Errors, fmt.Sprintf("Only the first 60 of %d were saved.", len(urls)))
		urls = urls[:60]
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, u := range urls {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p, err := a.mediaSave(ctx, u, dir)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				res.Errors = append(res.Errors, clipShortCU(path0(u), 60)+": "+err.Error())
				return
			}
			res.Saved = append(res.Saved, p)
		}(u)
	}
	wg.Wait()
	sort.Strings(res.Saved)
	return res
}

// path0 is an address's last part, for an error line.
func path0(u string) string {
	if p, err := url.Parse(u); err == nil && p.Path != "" && p.Path != "/" {
		return filepath.Base(p.Path)
	}
	return u
}

// ---------------- read as text ----------------

// userReadJS is a small reader: the page's main content (article, main, or the body without its menus, headers,
// footers and forms) as plain text with headings, lists, quotes and code kept, so it reads and copies cleanly.
const userReadJS = `(function(){
var root = document.querySelector('article') || document.querySelector('main, [role=main]') || document.body;
if (!root) return {title: document.title, url: location.href, text: ''};
var skip = /^(SCRIPT|STYLE|NOSCRIPT|SVG|CANVAS|IFRAME|NAV|FORM|BUTTON|SELECT|INPUT|TEXTAREA|TEMPLATE)$/;
var drop = 'header, footer, aside, nav, [role=navigation], [role=banner], [role=contentinfo], [aria-hidden=true], .ad, .ads, .advert, .cookie, .newsletter';
var out = [], cur = '';
function flush(){ var t = cur.replace(/[ \t\u00a0]+/g, ' ').trim(); if (t) out.push(t); cur = ''; }
function hidden(el){ try { var s = getComputedStyle(el); return s.display === 'none' || s.visibility === 'hidden'; } catch(e){ return false; } }
function walk(n, pre){
  if (n.nodeType === 3) { cur += pre ? n.nodeValue : n.nodeValue.replace(/\s+/g, ' '); return; }
  if (n.nodeType !== 1) return;
  var t = n.tagName;
  if (skip.test(t) || hidden(n)) return;
  if (root !== document.body ? false : n.matches && n.matches(drop)) return;
  if (/^H[1-6]$/.test(t)) { flush(); cur = '#'.repeat(Math.min(3, +t[1])) + ' '; kids(n); flush(); return; }
  if (t === 'LI') { flush(); cur = (n.parentElement && n.parentElement.tagName === 'OL' ? (Array.prototype.indexOf.call(n.parentElement.children, n) + 1) + '. ' : '- '); kids(n); flush(); return; }
  if (t === 'PRE') { flush(); out.push('` + "```" + `\n' + (n.innerText || '').replace(/\n+$/, '') + '\n` + "```" + `'); return; }
  if (t === 'BLOCKQUOTE') { flush(); var before = out.length; kids(n); flush(); for (var i = before; i < out.length; i++) out[i] = '> ' + out[i]; return; }
  if (t === 'BR') { cur += '\n'; return; }
  if (t === 'IMG') { var a = (n.getAttribute('alt') || '').trim(); if (a && a.length > 3) { flush(); out.push('[Picture: ' + a + ']'); } return; }
  var block = /^(P|DIV|SECTION|ARTICLE|MAIN|TABLE|TR|UL|OL|DL|DT|DD|FIGURE|FIGCAPTION|HR|DETAILS|SUMMARY)$/.test(t);
  if (block) flush();
  if (t === 'TD' || t === 'TH') cur += ' | ';
  kids(n, t === 'CODE' && pre);
  if (block) flush();
}
function kids(n, pre){ for (var c = n.firstChild; c; c = c.nextSibling) walk(c, pre); }
kids(root);
flush();
var text = out.join('\n\n').replace(/\n{3,}/g, '\n\n');
if (text.length < 200) text = ((document.body && document.body.innerText) || '').trim();
var by = document.querySelector('meta[name=author]');
return {title: document.title || '', url: location.href, byline: by ? by.content : '', text: text.slice(0, 300000)};
})()`

// BrowserPageText is the page as clean text.
type BrowserPageText struct {
	Title  string `json:"title"`
	URL    string `json:"url"`
	Byline string `json:"byline,omitempty"`
	Text   string `json:"text"`
	Words  int    `json:"words"`
	Error  string `json:"error,omitempty"`
}

// BrowserReadText reads the page in front as text.
func (a *App) BrowserReadText() BrowserPageText {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	run, err := userPageEval(ctx)
	if err != nil {
		return BrowserPageText{Error: err.Error()}
	}
	var p BrowserPageText
	if err := run(ctx, userReadJS, &p); err != nil {
		return BrowserPageText{Error: "The page couldn't be read: " + err.Error()}
	}
	p.Words = len(strings.Fields(p.Text))
	return p
}

// BrowserSaveText saves the page's text as a Markdown file in Downloads/<brand> and returns its path.
func (a *App) BrowserSaveText(title, pageURL, text string) (string, error) {
	dir := userSaveDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := userFreePath(dir, userFileStem(title, firstNonEmpty(hostOfURL(pageURL), "page")), ".md")
	body := "# " + firstNonEmpty(strings.TrimSpace(title), hostOfURL(pageURL)) + "\n\n"
	if pageURL != "" {
		body += "<" + pageURL + ">\n\n"
	}
	body += strings.TrimSpace(text) + "\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// ---------------- screenshot ----------------

// userShotHook replaces the capture in tests.
var userShotHook func(ctx context.Context) ([]byte, string, error)

// BrowserScreenshot saves the visible part of the page in front to Downloads/<brand> and returns the file's path.
func (a *App) BrowserScreenshot() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var data []byte
	ext := ".png"
	var err error
	switch {
	case userShotHook != nil:
		data, ext, err = userShotHook(ctx)
	case activeNativeBrowser() != nil:
		data, err = activeNativeBrowser().Screenshot(ctx)
		if err == nil && len(data) > 3 && data[0] == 0xFF && data[1] == 0xD8 {
			ext = ".jpg"
		}
	default:
		var s *webSess
		if s, err = webSession(ctx, hostWebID); err == nil {
			data, err = s.screenshot(ctx)
			ext = ".jpg"
		}
	}
	if err != nil {
		return "", err
	}
	if len(data) == 0 {
		return "", errors.New("the browser gave no picture")
	}
	v := hostBrowser.view()
	dir := userSaveDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	stem := "Screenshot " + firstNonEmpty(hostOfURL(v.URL), "page") + " " + time.Now().Format("2006-01-02 15-04-05")
	p := userFreePath(dir, userFileStem(stem, "Screenshot"), ext)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		return "", err
	}
	return p, nil
}

// ---------------- network requests ----------------

// userNetJS reads the page's resource timings: every request the page made since it loaded (the browser keeps the
// newest ~250), with its kind, time, size and, where the engine says, its status.
const userNetJS = `(function(){
var es = performance.getEntriesByType('resource') || [];
var out = [];
for (var i = Math.max(0, es.length - 400); i < es.length; i++) {
  var e = es[i];
  out.push({url: e.name, kind: e.initiatorType || 'other', ms: Math.round(e.duration || 0), size: e.transferSize || e.encodedBodySize || 0, status: e.responseStatus || 0, at: Math.round(e.startTime || 0)});
}
return {url: location.href, items: out};
})()`

// BrowserNetReq is one request the page made.
type BrowserNetReq struct {
	URL    string `json:"url"`
	Kind   string `json:"kind"` // fetch, xmlhttprequest, script, img, css, link …
	MS     int    `json:"ms"`
	Size   int64  `json:"size"`
	Status int    `json:"status"`
	At     int    `json:"at"` // ms after the page started loading
}

// BrowserNetView is the page's requests.
type BrowserNetView struct {
	URL   string          `json:"url"`
	Items []BrowserNetReq `json:"items"`
	Error string          `json:"error,omitempty"`
}

// BrowserNetwork lists the requests the page in front made.
func (a *App) BrowserNetwork() BrowserNetView {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	run, err := userPageEval(ctx)
	if err != nil {
		return BrowserNetView{Items: []BrowserNetReq{}, Error: err.Error()}
	}
	var v BrowserNetView
	if err := run(ctx, userNetJS, &v); err != nil {
		return BrowserNetView{Items: []BrowserNetReq{}, Error: "The page's requests couldn't be read: " + err.Error()}
	}
	if v.Items == nil {
		v.Items = []BrowserNetReq{}
	}
	return v
}

// ---------------- watch a page ----------------

// BrowserWatch is one watch: a tab checked every few seconds until a text appears (or goes away).
type BrowserWatch struct {
	Tab     string `json:"tab"`
	Text    string `json:"text"`
	Gone    bool   `json:"gone"` // wait for the text to go away instead
	Every   int    `json:"every"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Started int64  `json:"started"` // unix ms
	Checks  int    `json:"checks"`
	Last    int64  `json:"last"`           // unix ms of the last check that read the page
	Active  bool   `json:"active"`         // still checking
	Found   bool   `json:"found"`          // it happened
	Wait    string `json:"wait,omitempty"` // why the last check couldn't read the tab
	Err     string `json:"err,omitempty"`  // why it stopped
}

type userWatch struct {
	w    BrowserWatch
	stop chan struct{}
}

var userWatches = struct {
	mu sync.Mutex
	m  map[string]*userWatch
}{m: map[string]*userWatch{}}

const (
	userWatchMaxAge = 12 * time.Hour
	userWatchMin    = 5
	userWatchMax    = 3600
)

// userTabEvalHook replaces reading a tab from behind in tests.
var userTabEvalHook func(ctx context.Context, id, js string) (string, error)

// userTabEval runs js in tab id: from behind where the engine can, else only while it is the tab in front.
func userTabEval(ctx context.Context, id, js string) (string, error) {
	if userTabEvalHook != nil {
		return userTabEvalHook(ctx, id, js)
	}
	if nb := activeNativeBrowser(); nb != nil {
		if ta, ok := nb.(tabAddresser); ok {
			return ta.EvalJSTab(ctx, id, js)
		}
		if _, cur, _ := nb.Tabs(); cur != id {
			return "", errBehind
		}
		return nb.EvalJS(ctx, js)
	}
	if hostBrowser.view().Current != id {
		return "", errBehind
	}
	run, err := userPageEval(ctx)
	if err != nil {
		return "", err
	}
	var out any
	if err := run(ctx, js, &out); err != nil {
		return "", err
	}
	b, _ := json.Marshal(out)
	return string(b), nil
}

var errBehind = errors.New("checks again when the tab is in front")

func userWatchJS(text string) string {
	q, _ := json.Marshal(strings.ToLower(text))
	return fmt.Sprintf(`(function(){var t=(((document.body&&document.body.innerText)||'')+' '+(document.title||'')).toLowerCase();return t.indexOf(%s)>=0})()`, q)
}

func userWatchList() []BrowserWatch {
	userWatches.mu.Lock()
	defer userWatches.mu.Unlock()
	out := []BrowserWatch{}
	for _, w := range userWatches.m {
		out = append(out, w.w)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started < out[j].Started })
	return out
}

func (a *App) emitWatches() {
	if a != nil {
		a.termEmit("browser_watch", userWatchList())
	}
}

// BrowserWatches is every watch, running or finished (a finished one stays until dismissed or replaced).
func (a *App) BrowserWatches() []BrowserWatch { return userWatchList() }

// BrowserWatchStart watches the tab in front for text (gone: until it goes away), checking every `every` seconds,
// and notifies the user when it happens. A tab has one watch: a new one replaces it.
func (a *App) BrowserWatchStart(text string, every int, gone bool) []BrowserWatch {
	text = strings.TrimSpace(text)
	v := hostBrowser.view()
	if text == "" || v.Current == "" {
		return userWatchList()
	}
	if every < userWatchMin {
		every = userWatchMin
	}
	if every > userWatchMax {
		every = userWatchMax
	}
	title := ""
	for _, t := range v.Tabs {
		if t.ID == v.Current {
			title = t.Title
		}
	}
	w := &userWatch{stop: make(chan struct{}), w: BrowserWatch{Tab: v.Current, Text: clipShortCU(text, 200), Gone: gone, Every: every,
		Title: title, URL: v.URL, Started: time.Now().UnixMilli(), Active: true}}
	userWatches.mu.Lock()
	if old := userWatches.m[w.w.Tab]; old != nil && old.w.Active {
		close(old.stop)
	}
	userWatches.m[w.w.Tab] = w
	userWatches.mu.Unlock()
	go a.runWatch(w)
	a.emitWatches()
	return userWatchList()
}

// BrowserWatchStop stops (and forgets) the watch on tab id.
func (a *App) BrowserWatchStop(id string) []BrowserWatch {
	userWatches.mu.Lock()
	if w := userWatches.m[id]; w != nil {
		if w.w.Active {
			close(w.stop)
		}
		delete(userWatches.m, id)
	}
	userWatches.mu.Unlock()
	a.emitWatches()
	return userWatchList()
}

// userWatchSleepHook replaces the wait between checks in tests.
var userWatchSleepHook func(d time.Duration, stop chan struct{}) bool

func (a *App) runWatch(w *userWatch) {
	sleep := func(d time.Duration) bool {
		if userWatchSleepHook != nil {
			return userWatchSleepHook(d, w.stop)
		}
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-w.stop:
			return false
		case <-t.C:
			return true
		}
	}
	js := userWatchJS(w.w.Text)
	end := func(found bool, why string) {
		userWatches.mu.Lock()
		if userWatches.m[w.w.Tab] != w || !w.w.Active {
			userWatches.mu.Unlock()
			return
		}
		w.w.Active, w.w.Found, w.w.Err, w.w.Wait = false, found, why, ""
		snap := w.w
		userWatches.mu.Unlock()
		a.emitWatches()
		if found && a != nil {
			what := "“" + snap.Text + "” appeared"
			if snap.Gone {
				what = "“" + snap.Text + "” is gone"
			}
			body := firstNonEmpty(strings.TrimSpace(snap.Title), hostOfURL(snap.URL))
			if h := hostOfURL(snap.URL); h != "" && body != h {
				body += " · " + h
			}
			go func() { _, _ = a.send(notify.Note{Title: what, Body: body, Kind: "tool"}) }()
		}
	}
	started := time.Now()
	for first := true; ; first = false {
		if !first && !sleep(time.Duration(w.w.Every)*time.Second) {
			return
		}
		if time.Since(started) > userWatchMaxAge {
			end(false, "Stopped after 12 hours.")
			return
		}
		open := false
		for _, t := range tabsView().Tabs {
			if t.ID == w.w.Tab {
				open = true
				userWatches.mu.Lock()
				w.w.Title, w.w.URL = t.Title, t.URL
				userWatches.mu.Unlock()
			}
		}
		if !open && userTabEvalHook == nil {
			end(false, "The tab was closed.")
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		raw, err := userTabEval(ctx, w.w.Tab, js)
		cancel()
		userWatches.mu.Lock()
		if err != nil {
			w.w.Wait = err.Error()
			if errors.Is(err, errBehind) {
				w.w.Wait = errBehind.Error()
			}
			userWatches.mu.Unlock()
			a.emitWatches()
			continue
		}
		w.w.Checks++
		w.w.Last, w.w.Wait = time.Now().UnixMilli(), ""
		userWatches.mu.Unlock()
		has := strings.TrimSpace(raw) == "true"
		if has != w.w.Gone {
			end(true, "")
			return
		}
		a.emitWatches()
	}
}
