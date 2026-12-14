package main

// 0.26.0 Designs: every design is its own thing with its own chat.
//
// Before, the Design tab previewed "the current folder", so a design Argus made anywhere
// else (a scratch folder, the Desktop, a hidden folder, or deep in a big home folder) never
// opened, never showed in the Preview picker, and an older page stayed on screen. Now:
//
//   - The library (~/.argus/desktop/design/library.json) lists every design: one entry per
//     page or dev server Argus made or the user opened, with its folder, its page, a name,
//     the request it started from and when it last changed.
//   - Each design has its own chat ("design-<id>"), its own versions and its own context:
//     the system prompt names the design's folder and page so changes land in that file.
//   - After a turn, every design file the turn wrote (file_write, file_edit, and files a
//     shell command wrote) is filed under its design, a new design is made for a new page,
//     and the chat on screen gets a "design" event naming it, so the Design tab opens the
//     file Argus just worked on.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/studio"
)

// DesignEntry is one design in the library.
type DesignEntry struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Folder  string    `json:"folder"`
	Path    string    `json:"path,omitempty"`  // the page on screen, relative to Folder
	URL     string    `json:"url,omitempty"`   // a local dev server, for framework apps
	Key     string    `json:"key,omitempty"`   // where its versions live; "" = "design:<id>" (a folder for pre-0.26 designs)
	Files   []string  `json:"files,omitempty"` // the files it is made of, relative to Folder
	Brief   string    `json:"brief,omitempty"` // the request that started it
	From    string    `json:"from,omitempty"`  // the chat it was made in
	Named   bool      `json:"named,omitempty"` // the user renamed it: keep the name
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
}

const designConvPrefix = "design-"

func (e DesignEntry) conv() string { return designConvPrefix + e.ID }

func (e DesignEntry) key() string {
	if e.Key != "" {
		return e.Key
	}
	return "design:" + e.ID
}

func (e *DesignEntry) setTarget(t DesignTarget) {
	switch t.Kind {
	case "url":
		e.URL, e.Path = t.URL, ""
	case "file":
		e.URL, e.Path = "", t.Path
		e.addFiles([]string{t.Path})
	}
}

func (e *DesignEntry) addFiles(rel []string) {
	for _, f := range rel {
		if f != "" && !containsStr(e.Files, f) {
			e.Files = append(e.Files, f)
		}
	}
	if len(e.Files) > 200 {
		e.Files = e.Files[len(e.Files)-200:]
	}
}

func (e DesignEntry) target() DesignTarget {
	if e.URL != "" {
		return DesignTarget{Kind: "url", URL: e.URL}
	}
	if e.Path != "" {
		return DesignTarget{Kind: "file", Path: e.Path}
	}
	return DesignTarget{}
}

// isDesignConv reports whether a chat id is a design's own chat.
func isDesignConv(id string) bool { return strings.HasPrefix(id, designConvPrefix) }

// designOf is the design a chat belongs to ("" for any other chat).
func designOf(convID string) string {
	if !isDesignConv(convID) {
		return ""
	}
	return strings.TrimPrefix(convID, designConvPrefix)
}

func homeDir() string {
	h, _ := os.UserHomeDir()
	return h
}

// ---------------- the library file ----------------

var dlib struct {
	sync.Mutex
	loaded   bool
	Items    []DesignEntry `json:"items"`
	Migrated bool          `json:"migrated"`
}

func libFile() string { return filepath.Join(config.Dir(), "desktop", "design", "library.json") }

// libMigrate lets libLoadLocked list what existed before 0.26: scratch designs and the
// recent folders that have saved versions. Set by the app at startup.
var libMigrate func() []DesignEntry

func libLoadLocked() {
	if dlib.loaded {
		return
	}
	dlib.loaded = true
	b, _ := os.ReadFile(libFile())
	_ = json.Unmarshal(b, &dlib)
	if !dlib.Migrated && libMigrate != nil {
		dlib.Items = append(dlib.Items, libMigrate()...)
		dlib.Migrated = true
		libSaveLocked()
	}
}

func libSaveLocked() {
	_ = os.MkdirAll(filepath.Dir(libFile()), 0o700)
	b, _ := json.Marshal(struct {
		Items    []DesignEntry `json:"items"`
		Migrated bool          `json:"migrated"`
	}{dlib.Items, dlib.Migrated})
	tmp := libFile() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, libFile())
	}
}

func libAll() []DesignEntry {
	dlib.Lock()
	defer dlib.Unlock()
	libLoadLocked()
	return append([]DesignEntry(nil), dlib.Items...)
}

func libGet(id string) (DesignEntry, bool) {
	dlib.Lock()
	defer dlib.Unlock()
	libLoadLocked()
	for _, e := range dlib.Items {
		if e.ID == id {
			return e, true
		}
	}
	return DesignEntry{}, false
}

// libPut adds a design or replaces the one with its id.
func libPut(e DesignEntry) {
	dlib.Lock()
	defer dlib.Unlock()
	libLoadLocked()
	for i := range dlib.Items {
		if dlib.Items[i].ID == e.ID {
			dlib.Items[i] = e
			libSaveLocked()
			return
		}
	}
	dlib.Items = append(dlib.Items, e)
	libSaveLocked()
}

func libUpdate(id string, f func(e *DesignEntry)) (DesignEntry, bool) {
	dlib.Lock()
	defer dlib.Unlock()
	libLoadLocked()
	for i := range dlib.Items {
		if dlib.Items[i].ID == id {
			f(&dlib.Items[i])
			libSaveLocked()
			return dlib.Items[i], true
		}
	}
	return DesignEntry{}, false
}

func libRemove(id string) {
	dlib.Lock()
	defer dlib.Unlock()
	libLoadLocked()
	for i := range dlib.Items {
		if dlib.Items[i].ID == id {
			dlib.Items = append(dlib.Items[:i], dlib.Items[i+1:]...)
			libSaveLocked()
			return
		}
	}
}

// migrateDesigns lists the designs made before the library existed.
func (a *App) migrateDesigns() []DesignEntry {
	var out []DesignEntry
	seen := map[string]bool{}
	var dirs []string
	for _, root := range designRoots() {
		ents, _ := os.ReadDir(root)
		for _, d := range ents {
			if d.IsDir() {
				dirs = append(dirs, filepath.Join(root, d.Name()))
			}
		}
	}
	for _, dir := range dirs {
		d, err := os.Stat(dir)
		if err != nil {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, "index.html")); err != nil {
			continue
		}
		st := readState(dir)
		e := DesignEntry{ID: newID(), Folder: dir, Path: "index.html", Key: dir, Files: st.Tracked}
		if st.Target.Kind == "file" && st.Target.Path != "" {
			e.Path = st.Target.Path
		}
		e.addFiles([]string{e.Path})
		e.Name = designName(dir, e.Path)
		e.Created, e.Updated = d.ModTime(), d.ModTime()
		seen[dir] = true
		out = append(out, e)
	}
	folders := append([]string{a.prefs.Folder}, a.prefs.Recent...)
	for _, f := range folders {
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		st := readState(f)
		if len(st.Versions) == 0 || st.Target.Kind == "" {
			continue
		}
		e := DesignEntry{ID: newID(), Folder: f, Key: f, Files: st.Tracked, Created: time.Now(), Updated: time.Now()}
		e.setTarget(st.Target)
		e.Name = designName(f, e.Path)
		if e.URL != "" {
			e.Name = filepath.Base(f) + " (dev server)"
		}
		out = append(out, e)
	}
	return out
}

func readState(key string) DesignState {
	var st DesignState
	b, _ := os.ReadFile(filepath.Join(designDir(key), "state.json"))
	_ = json.Unmarshal(b, &st)
	return st
}

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// designName names a design: its page's <title>, else its folder or file name.
func designName(folder, page string) string {
	if page != "" {
		if b, err := readHead(filepath.Join(folder, filepath.FromSlash(page)), 64<<10); err == nil {
			if m := titleRe.FindSubmatch(b); m != nil {
				t := strings.Join(strings.Fields(string(m[1])), " ")
				switch strings.ToLower(t) {
				case "", "document", "untitled", "index", "page", "home":
				default:
					if len(t) > 60 {
						t = t[:60] + "…"
					}
					return t
				}
			}
		}
	}
	base := strings.TrimSuffix(filepath.Base(page), filepath.Ext(page))
	if page == "" || strings.EqualFold(base, "index") {
		base = filepath.Base(folder)
	}
	return prettyName(base)
}

func prettyName(s string) string {
	s = strings.TrimSpace(strings.NewReplacer("-", " ", "_", " ").Replace(s))
	if s == "" {
		return "Untitled design"
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func readHead(p string, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, n)
	k, _ := f.Read(b)
	return b[:k], nil
}

// ---------------- what the UI sees ----------------

// DesignItem is one row of the Designs list.
type DesignItem struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Folder  string `json:"folder"`
	Path    string `json:"path,omitempty"`
	URL     string `json:"url,omitempty"`
	Where   string `json:"where"`           // the folder, short (~/Desktop)
	Updated string `json:"updated"`         // "14:05", "Yesterday", "Nov 3"
	At      int64  `json:"at"`              // unix seconds, for sorting
	Thumb   string `json:"thumb,omitempty"` // a live, read-only copy of its page
	Format  string `json:"format,omitempty"`
	Brief   string `json:"brief,omitempty"`
	Live    bool   `json:"live,omitempty"`    // Argus is working on it now
	Current bool   `json:"current,omitempty"` // on screen in Design
	Scratch bool   `json:"scratch,omitempty"`
	Three   bool   `json:"three,omitempty"`
	Missing bool   `json:"missing,omitempty"` // its folder is gone
}

func (a *App) designItem(e DesignEntry) DesignItem {
	it := DesignItem{ID: e.ID, Name: e.Name, Folder: e.Folder, Path: e.Path, URL: e.URL, Brief: e.Brief, At: e.Updated.Unix()}
	it.Where = shortPath(e.Folder)
	it.Updated = friendlyWhen(e.Updated)
	if root, ok := designRootOf(e.Folder); ok {
		it.Scratch = true
		it.Where = "Designs"
		if root != designsDir() {
			it.Where = "Designs (" + shortPath(root) + ")"
		}
	}
	if _, err := os.Stat(e.Folder); err != nil {
		it.Missing = true
	}
	if e.Path != "" && !it.Missing {
		full := filepath.Join(e.Folder, filepath.FromSlash(e.Path))
		if b, err := readHead(full, 256<<10); err == nil {
			if f, ok := studio.ParseArtboard(b); ok {
				it.Format = f.Name
			}
			it.Three = studio.HasParts(string(b))
			if a.pv != nil {
				it.Thumb = a.pv.base() + "/__design/" + e.ID + "/" + escapePath(e.Path)
			}
		}
	}
	a.mu.Lock()
	if s := a.live[e.conv()]; s != nil && s.running() {
		it.Live = true
	}
	a.mu.Unlock()
	if a.pv != nil {
		a.pv.mu.Lock()
		it.Current = a.pv.design == e.ID
		a.pv.mu.Unlock()
	}
	return it
}

func escapePath(p string) string {
	parts := strings.Split(filepath.ToSlash(p), "/")
	for i, x := range parts {
		parts[i] = strings.NewReplacer("%", "%25", " ", "%20", "#", "%23", "?", "%3F").Replace(x)
	}
	return strings.Join(parts, "/")
}

func shortPath(p string) string {
	if h := homeDir(); h != "" {
		if p == h {
			return "~"
		}
		if rel, err := filepath.Rel(h, p); err == nil && !strings.HasPrefix(rel, "..") {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return p
}

func friendlyWhen(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return t.Format("15:04")
	case now.Sub(t) < 48*time.Hour && now.AddDate(0, 0, -1).Day() == d1:
		return "Yesterday"
	case y1 == y2:
		return t.Format("Jan 2")
	}
	return t.Format("Jan 2 2006")
}

// Designs lists every design, newest first.
func (a *App) Designs() []DesignItem {
	all := libAll()
	sort.SliceStable(all, func(i, j int) bool { return all[i].Updated.After(all[j].Updated) })
	out := make([]DesignItem, 0, len(all))
	for _, e := range all {
		out = append(out, a.designItem(e))
	}
	return out
}

// DesignOpen is what opening a design gives the UI: the preview and the design's own chat.
type DesignOpen struct {
	Design DesignView `json:"design"`
	Conv   Conv       `json:"conv"`
	Error  string     `json:"error,omitempty"`
}

// OpenDesign puts a design on screen: its page in the preview and its own chat beside it.
// Turns in other chats keep running.
func (a *App) OpenDesign(id string) DesignOpen {
	e, ok := libGet(id)
	if !ok {
		return DesignOpen{Design: a.Design(), Error: "That design is gone."}
	}
	if st, err := os.Stat(e.Folder); err != nil || !st.IsDir() {
		return DesignOpen{Design: a.Design(), Error: "Its folder was moved or deleted: " + shortPath(e.Folder)}
	}
	cid := e.conv()
	var c Conv
	if b, err := os.ReadFile(filepath.Join(convDir(), cid+".json")); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	src := a.liveHist(e.From) // before a.mu: the request may only be in the running chat so far
	a.mu.Lock()
	s := a.live[cid]
	if s == nil && a.cur != nil && a.cur.id == cid {
		s = a.cur
	}
	if s != nil && len(s.hist) == 0 && !s.running() {
		// An empty session for this design (opened before its request was seeded) gets the
		// request too, instead of showing only the intro card.
		if seed := seedFromChat(e, src); len(seed) > 0 {
			s.hist = seed
			c.ID, c.Title, c.Folder, c.Updated, c.Messages = cid, e.Name, e.Folder, time.Now(), seed
			convWriteMu.Lock()
			if b, err := json.Marshal(c); err == nil {
				_ = writeConvAtomic(filepath.Join(convDir(), cid+".json"), b)
			}
			convWriteMu.Unlock()
		}
	}
	if s != nil {
		c.Messages, c.Running = append([]llm.Message(nil), s.hist...), s.running()
		if c.Running && !s.turnAt.IsZero() {
			c.RunningSince = s.turnAt.UnixMilli()
		}
		if c.Running {
			c.Asking = s.askingEvent() // a.mu is held
		}
	} else {
		if len(c.Messages) == 0 {
			// 0.26.2: a design made in another chat brings that request and reply with it, even
			// when the turn that made it never finished (the app closed) or it was opened before
			// its turn ended (bake sale test: the design's chat started empty).
			c.Messages = seedFromChat(e, src)
			if len(c.Messages) > 0 {
				c.ID, c.Title, c.Folder, c.Updated = cid, e.Name, e.Folder, time.Now()
				convWriteMu.Lock()
				if b, err := json.Marshal(c); err == nil {
					_ = writeConvAtomic(filepath.Join(convDir(), cid+".json"), b)
				}
				convWriteMu.Unlock()
			}
		}
		s = &session{id: cid, hist: c.Messages, folder: e.Folder, started: true, ctxFrom: c.ContextFrom}
	}
	a.cur, a.convID = s, cid
	a.mu.Unlock()
	c.ID, c.Folder, c.Project = cid, e.Folder, ""
	if c.Title == "" {
		c.Title = e.Name
	}
	a.noteHistory(c.Messages)
	if a.agents != nil {
		c.Agents = a.agents.List(cid)
	}
	if e.Folder != a.prefs.Folder {
		a.useFolder(e.Folder, false) // a design's folder isn't a project: keep it out of Recent
	}
	a.pv.loadKey(e.Folder, e.key(), e.ID)
	if t := e.target(); t.Kind != "" {
		a.pv.mu.Lock()
		if a.pv.state.Target != t {
			a.pv.state.Target = t
			a.pv.saveLocked()
		}
		a.pv.mu.Unlock()
	}
	go a.pv.broadcast("reload")
	return DesignOpen{Design: a.Design(), Conv: c}
}

// OpenFolderDesign makes the current folder (or a dev server URL) a design and opens it:
// the way to preview pages Argus didn't make.
func (a *App) OpenFolderDesign(url string) DesignOpen {
	folder := a.prefs.Folder
	url = strings.TrimSpace(url)
	if url != "" && !strings.HasPrefix(url, "http") {
		url = "http://" + url
	}
	for _, e := range libAll() {
		if e.Folder == folder && ((url != "" && e.URL == url) || (url == "" && e.URL == "")) {
			return a.OpenDesign(e.ID)
		}
	}
	e := DesignEntry{ID: newID(), Folder: folder, Created: time.Now(), Updated: time.Now()}
	if st := readState(folder); len(st.Versions) > 0 {
		e.Key, e.Files = folder, st.Tracked // keep the versions this folder already has
		if url == "" {
			e.setTarget(st.Target)
		}
	}
	if url != "" {
		e.URL = url
		e.Name = filepath.Base(folder) + " (" + strings.TrimPrefix(strings.TrimPrefix(url, "http://"), "https://") + ")"
	} else {
		if e.Path == "" {
			for _, f := range walkFiles(folder, 3000) {
				if strings.EqualFold(f.rel, "index.html") {
					e.Path = f.rel
					break
				}
				if e.Path == "" && isPage(f.rel) {
					e.Path = f.rel
				}
			}
		}
		e.Name = designName(folder, e.Path)
	}
	libPut(e)
	a.emitDesigns()
	return a.OpenDesign(e.ID)
}

// RenameDesign gives a design a name of the user's.
func (a *App) RenameDesign(id, name string) []DesignItem {
	name = strings.TrimSpace(name)
	if name != "" {
		libUpdate(id, func(e *DesignEntry) { e.Name, e.Named = name, true })
	}
	return a.Designs()
}

// RemoveDesign takes a design off the list and deletes its chat. Its files stay on disk.
func (a *App) RemoveDesign(id string) []DesignItem {
	e, ok := libGet(id)
	if !ok {
		return a.Designs()
	}
	a.mu.Lock()
	running := a.live[e.conv()] != nil && a.live[e.conv()].running()
	a.mu.Unlock()
	if running {
		return a.Designs() // never pull a chat out from under its own turn
	}
	libRemove(id)
	_ = os.Remove(filepath.Join(convDir(), e.conv()+".json"))
	a.pv.mu.Lock()
	onScreen := a.pv.design == id
	a.pv.mu.Unlock()
	if onScreen {
		a.pv.load(a.prefs.Folder)
	}
	return a.Designs()
}

func (a *App) emitDesigns() {
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, "designs", nil)
	}
}

// designLine tells the model which design a design chat is about.
func (a *App) designLine(s *session) string {
	a.mu.Lock()
	id := designOf(s.id)
	a.mu.Unlock()
	if id == "" {
		return ""
	}
	e, ok := libGet(id)
	if !ok {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nCURRENT DESIGN (this chat is about one design, shown live beside it): " + e.Name + "\n")
	b.WriteString("- Folder: " + e.Folder + "\n")
	if e.URL != "" {
		b.WriteString("- Dev server: " + e.URL + "\n")
	} else if e.Path != "" {
		b.WriteString("- Page: " + filepath.Join(e.Folder, filepath.FromSlash(e.Path)) + "\n")
	}
	if len(e.Files) > 1 {
		files := e.Files
		if len(files) > 12 {
			files = files[len(files)-12:]
		}
		b.WriteString("- Its files: " + strings.Join(files, ", ") + "\n")
	}
	if e.Brief != "" {
		b.WriteString("- It started from: " + e.Brief + "\n")
	}
	b.WriteString("- Make every change the user asks for here in these files, in place. Make a new file or folder only when they ask for a separate, new design; it then gets its own entry and chat in Design.\n")
	return b.String()
}

// ---------------- after a turn ----------------

// designFolderFor picks the folder a written file's design lives in.
func designFolderFor(p, chatFolder string, cur *DesignEntry, lib []DesignEntry) string {
	home := homeDir()
	if cur != nil && pathWithin(cur.Folder, p) && cur.Folder != home {
		return cur.Folder
	}
	if root, ok := designRootOf(p); ok {
		rel, _ := filepath.Rel(root, p)
		if first, _, ok := strings.Cut(filepath.ToSlash(rel), "/"); ok {
			return filepath.Join(root, first)
		}
		return filepath.Dir(p)
	}
	best := ""
	for _, e := range lib {
		if e.Folder != home && pathWithin(e.Folder, p) && len(e.Folder) > len(best) {
			best = e.Folder
		}
	}
	if best != "" {
		return best
	}
	if chatFolder != "" && chatFolder != home && pathWithin(chatFolder, p) {
		return chatFolder
	}
	return filepath.Dir(p)
}

func pathWithin(root, p string) bool {
	if root == "" {
		return false
	}
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// pagePick is the page a group of written files should show: the design's own page when
// the turn touched it, else index.html, else the last page written.
func pagePick(rel []string, current string) string {
	pick := ""
	for _, f := range rel {
		if !isPage(f) {
			continue
		}
		if f == current {
			return f
		}
		if strings.EqualFold(filepath.Base(f), "index.html") && (pick == "" || !strings.EqualFold(filepath.Base(pick), "index.html")) {
			pick = f
			continue
		}
		if pick == "" || !strings.EqualFold(filepath.Base(pick), "index.html") {
			pick = f
		}
	}
	return pick
}

// recordDesignTurn files what a turn wrote under its designs, saves a version of each and
// tells the chat on screen which design to open. changed are absolute paths.
func (a *App) recordDesignTurn(s *session, changed, urls []string, prompt string) {
	if len(changed) == 0 && len(urls) == 0 {
		return
	}
	a.mu.Lock()
	sid, chatFolder := s.id, s.folder
	reply, ask := "", ""
	for i := len(s.hist) - 1; i >= 0; i-- {
		if m := s.hist[i]; m.Role == "user" && !isAgentResult(m) && !strings.HasPrefix(m.Content, continueTag) {
			ask = m.Content
			break
		} else if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" {
			reply = m.Content + "\n" + reply
		}
	}
	a.mu.Unlock()
	if !isPrivate(sid) {
		markTurnConfirms(reply, ask, changed) // things the reply says to confirm are marked on the page too
	}
	lib := libAll()
	var cur *DesignEntry
	if id := designOf(sid); id != "" {
		for i := range lib {
			if lib[i].ID == id {
				cur = &lib[i]
			}
		}
	}
	type group struct {
		folder string
		rel    []string
	}
	var groups []*group
	byFolder := map[string]*group{}
	for _, p := range changed {
		f := designFolderFor(p, chatFolder, cur, lib)
		rel, err := filepath.Rel(f, p)
		if err != nil {
			continue
		}
		g := byFolder[f]
		if g == nil {
			g = &group{folder: f}
			byFolder[f] = g
			groups = append(groups, g)
		}
		if r := filepath.ToSlash(rel); !containsStr(g.rel, r) {
			g.rel = append(g.rel, r)
		}
	}
	if len(groups) == 0 && len(urls) > 0 {
		f := chatFolder
		if cur != nil {
			f = cur.Folder
		}
		if f == "" {
			f = a.prefs.Folder
		}
		groups = append(groups, &group{folder: f})
	}
	var primary *DesignEntry
	var primaryState DesignState
	var primaryThree, primaryNew bool
	for gi, g := range groups {
		withURL := gi == len(groups)-1 && len(urls) > 0 // a dev server belongs to the last group
		hasPage := pagePick(g.rel, "") != ""
		// Which design is this?
		var e *DesignEntry
		if cur != nil && cur.Folder == g.folder {
			e = cur
		}
		_, scratch := designRootOf(g.folder) // a folder under Designs is one design
		if e == nil {
			for i := range lib {
				x := &lib[i]
				if x.Folder != g.folder {
					continue
				}
				hit := scratch || containsStr(g.rel, x.Path)
				for _, f := range g.rel {
					hit = hit || containsStr(x.Files, f)
				}
				if withURL && x.URL != "" {
					hit = true
				}
				if hit && (e == nil || x.Updated.After(e.Updated)) {
					e = x
				}
			}
		}
		if e == nil && !hasPage && !withURL {
			// Only styles or scripts changed: they belong to the newest design in that folder.
			for i := range lib {
				if x := &lib[i]; x.Folder == g.folder && (e == nil || x.Updated.After(e.Updated)) {
					e = x
				}
			}
			if e == nil {
				continue
			}
		}
		created := false
		if e == nil {
			n := DesignEntry{ID: newID(), Folder: g.folder, From: sid, Created: time.Now()}
			b := strings.TrimSpace(prompt)
			if len(b) > 300 {
				b = b[:300] + "…"
			}
			n.Brief = b
			e, created = &n, true
		}
		// Show the design's own page when the turn touched it, else the best new one.
		page := pagePick(g.rel, e.Path)
		rel := append([]string(nil), g.rel...)
		if page != "" { // noteTurn shows the last page in the list
			for i, f := range rel {
				if f == page {
					rel = append(append(rel[:i:i], rel[i+1:]...), page)
					break
				}
			}
		}
		var gurls []string
		if withURL {
			gurls = urls
		}
		// Record on the live preview when this design is on screen, else on its own copy.
		a.pv.mu.Lock()
		active := a.pv.design == e.ID || (a.pv.design == "" && created == false && a.pv.stateKey() == e.key())
		a.pv.mu.Unlock()
		p := a.pv
		if !active {
			p = &preview{port: a.pv.port}
			p.loadKey(e.Folder, e.key(), e.ID)
		}
		p.mu.Lock()
		if page != "" && p.state.Target.Kind != "url" {
			p.state.Target = DesignTarget{Kind: "file", Path: page}
		}
		p.mu.Unlock()
		ok, st := p.noteTurn(rel, gurls, prompt)
		if !ok {
			continue
		}
		e.setTarget(st.Target)
		e.addFiles(g.rel)
		e.Updated = time.Now()
		if !e.Named && (created || e.Name == "") {
			e.Name = designName(e.Folder, e.Path)
			if e.URL != "" && e.Path == "" {
				e.Name = filepath.Base(e.Folder) + " (dev server)"
			}
		}
		libPut(*e)
		if created {
			a.seedDesignChat(*e, s)
		}
		if primary == nil || hasPage || (cur != nil && e.ID == cur.ID) {
			ec := *e
			primary, primaryState, primaryThree, primaryNew = &ec, st, p.threeD(st), created
		}
	}
	a.emitDesigns()
	if primary == nil {
		return
	}
	a.temit(s, "design", map[string]any{
		"target": primaryState.Target, "versions": len(primaryState.Versions), "three": primaryThree,
		"id": primary.ID, "name": primary.Name, "created": primaryNew, "conv": primary.conv(),
	})
}

// seedDesignChat starts a new design's own chat with the request that made it and the
// reply, so its chat picks up where the other one left off.
func (a *App) seedDesignChat(e DesignEntry, s *session) {
	path := filepath.Join(convDir(), e.conv()+".json")
	if _, err := os.Stat(path); err == nil {
		return
	}
	a.mu.Lock()
	h := append([]llm.Message(nil), s.hist...)
	sid := s.id
	a.mu.Unlock()
	if isPrivate(sid) {
		return
	}
	var ask, reply string
	for i := len(h) - 1; i >= 0; i-- {
		m := h[i]
		if m.Role == "assistant" && reply == "" && strings.TrimSpace(m.Content) != "" && strings.TrimSpace(m.Content) != "…" && ask == "" {
			reply = m.Content
		}
		if m.Role == "user" && !isAgentResult(m) && !strings.HasPrefix(m.Content, continueTag) {
			ask = stripAttached(m.Content)
			break
		}
	}
	var msgs []llm.Message
	if ask != "" {
		msgs = append(msgs, llm.Message{Role: "user", Content: ask})
		if reply != "" {
			msgs = append(msgs, llm.Message{Role: "assistant", Content: reply})
		}
	}
	c := Conv{ID: e.conv(), Title: e.Name, Folder: e.Folder, Updated: time.Now(), Messages: msgs}
	convWriteMu.Lock()
	defer convWriteMu.Unlock()
	b, _ := json.Marshal(c)
	_ = writeConvAtomic(path, b)
}

// liveHist is a chat's history as this run has it (nil when it isn't open).
func (a *App) liveHist(conv string) []llm.Message {
	if conv == "" {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.live[conv]
	if s == nil && a.cur != nil && a.cur.id == conv {
		s = a.cur
	}
	if s == nil {
		return nil
	}
	return append([]llm.Message(nil), s.hist...)
}

// seedFromChat is the start of a design's chat: the request in the chat it was made in and
// the reply to it. It finds the request by the design's brief.
// live is the source chat's history while it is open in this run (its turn may still be going,
// and then the request isn't on disk yet: 0.26.3 retest, the design chat started empty).
func seedFromChat(e DesignEntry, live []llm.Message) []llm.Message {
	brief := strings.TrimSuffix(strings.TrimSpace(e.Brief), "…")
	if e.From == "" || isPrivate(e.From) || isDesignConv(e.From) {
		return nil
	}
	h := live
	if len(h) == 0 {
		var src Conv
		if b, err := os.ReadFile(filepath.Join(convDir(), e.From+".json")); err == nil {
			_ = json.Unmarshal(b, &src)
		}
		h = src.Messages
	}
	at := -1
	for i := len(h) - 1; i >= 0; i-- {
		m := h[i]
		if m.Role != "user" || isAgentResult(m) || strings.HasPrefix(m.Content, continueTag) {
			continue
		}
		ask := strings.TrimSpace(stripAttached(m.Content))
		if brief == "" || strings.HasPrefix(ask, brief) || strings.HasPrefix(brief, ask) {
			at = i
			break
		}
	}
	if at < 0 {
		if brief == "" {
			return nil
		}
		return []llm.Message{{Role: "user", Content: brief}, {Role: "assistant", Content: "I started this design from that request in another chat. Tell me what to change and I'll edit it here."}}
	}
	out := []llm.Message{{Role: "user", Content: stripAttached(h[at].Content)}}
	for j := at + 1; j < len(h); j++ {
		m := h[j]
		if m.Role == "user" && !isAgentResult(m) && !strings.HasPrefix(m.Content, continueTag) {
			break // the next request
		}
		if m.Role == "assistant" && strings.TrimSpace(m.Content) != "" && strings.TrimSpace(m.Content) != "…" {
			out = append(out[:1], llm.Message{Role: "assistant", Content: m.Content}) // the last reply to it
		}
	}
	return out
}

// ---------------- what a turn wrote ----------------

var shellFileRe = regexp.MustCompile(`[^\s'"<>|;&()=,\x60]+\.(?i:html?|css|scss|svg|jsx|tsx|vue|svelte)\b`)

// shellWrites finds design files a shell command wrote: paths named in the command that
// exist and changed since the turn started (heredocs, redirects, scripts that save pages).
func shellWrites(cmd, cwd string, since time.Time) []string {
	var out []string
	for _, m := range shellFileRe.FindAllString(cmd, 40) {
		p := m
		if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
			p = filepath.Join(homeDir(), p[1:])
		}
		if !filepath.IsAbs(p) {
			if cwd == "" {
				continue
			}
			p = filepath.Join(cwd, p)
		}
		p = filepath.Clean(p)
		st, err := os.Stat(p)
		if err != nil || st.IsDir() || st.ModTime().Before(since.Add(-2*time.Second)) {
			continue
		}
		if !containsStr(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// shellCwd reads the folder a shell result says it ended in ("exit 0 · cwd /path").
func shellCwd(res string) string {
	line, _, _ := strings.Cut(res, "\n")
	if _, after, ok := strings.Cut(line, "cwd "); ok && strings.HasPrefix(line, "exit ") {
		return strings.TrimSpace(after)
	}
	return ""
}
