package main

// 0.26.2: open_view design puts the right design on screen, and says only what it saw.
//
// Bake sale test (2026-11-30): Argus called open_view design, which only switched the window
// to Design. The page it had made was not opened (Design showed the empty gallery), the
// side panel still showed another chat, and Argus told the user "the bake sale page is
// loaded and live" while the preview was a white rectangle.
//
// Now open_view design opens a design and its own chat: the page named in path (filed in
// the library if it isn't there yet), else the design this chat last worked on. The preview
// reports what it drew (reveal.js: visible text, words, images), and the tool result
// passes that on, so "it's on screen" is only said when it is.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"
)

// RenderReport is what a design preview says it drew (sent by reveal.js via the frontend).
type RenderReport struct {
	Page     string `json:"page"`
	Visible  int    `json:"visible"`  // elements with visible text
	Words    int    `json:"words"`    // visible words
	Images   int    `json:"images"`   // loaded, visible images
	Revealed int    `json:"revealed"` // hidden reveal-on-scroll elements the preview had to show
	Title    string `json:"title"`
	at       time.Time
}

var renders struct {
	sync.Mutex
	last map[string]RenderReport // design id → newest report
	wait map[string][]chan RenderReport
}

// DesignRendered is called by the frontend when the preview of design id has drawn.
func (a *App) DesignRendered(id string, r RenderReport) {
	if id == "" {
		return
	}
	r.at = time.Now()
	renders.Lock()
	if renders.last == nil {
		renders.last = map[string]RenderReport{}
	}
	renders.last[id] = r
	ws := renders.wait[id]
	delete(renders.wait, id)
	renders.Unlock()
	for _, ch := range ws {
		select {
		case ch <- r:
		default:
		}
	}
}

// awaitRender waits for a report on design id newer than since.
func awaitRender(id string, since time.Time, d time.Duration) (RenderReport, bool) {
	ch := make(chan RenderReport, 1)
	renders.Lock()
	if r, ok := renders.last[id]; ok && r.at.After(since) {
		renders.Unlock()
		return r, true
	}
	if renders.wait == nil {
		renders.wait = map[string][]chan RenderReport{}
	}
	renders.wait[id] = append(renders.wait[id], ch)
	renders.Unlock()
	select {
	case r := <-ch:
		return r, true
	case <-time.After(d):
		return RenderReport{}, false
	}
}

// designForPath finds the library design a page file belongs to, or files it as a new one.
func (a *App) designForPath(full, conv, brief string) (DesignEntry, bool) {
	full = filepath.Clean(full)
	lib := libAll()
	var best *DesignEntry
	for i := range lib {
		e := &lib[i]
		if !pathWithin(e.Folder, full) {
			continue
		}
		rel, err := filepath.Rel(e.Folder, full)
		if err != nil {
			continue
		}
		rel = filepath.ToSlash(rel)
		if e.Path == rel || containsStr(e.Files, rel) {
			if best == nil || len(e.Folder) > len(best.Folder) {
				best = e
			}
		}
	}
	if best != nil {
		if best.Path != "" && best.URL == "" {
			rel, _ := filepath.Rel(best.Folder, full)
			if r := filepath.ToSlash(rel); r != best.Path && isPage(r) {
				libUpdate(best.ID, func(x *DesignEntry) { x.Path = r; x.addFiles([]string{r}) })
				best.Path = r
			}
		}
		return *best, true
	}
	folder := designFolderFor(full, "", nil, lib)
	rel, err := filepath.Rel(folder, full)
	if err != nil {
		return DesignEntry{}, false
	}
	rel = filepath.ToSlash(rel)
	b := strings.TrimSpace(brief)
	if len(b) > 300 {
		b = b[:300] + "…"
	}
	e := DesignEntry{ID: newID(), Folder: folder, Path: rel, Files: []string{rel}, Brief: b, From: conv, Created: time.Now(), Updated: time.Now()}
	e.Name = designName(folder, rel)
	libPut(e)
	a.emitDesigns()
	return e, true
}

// lastDesignOf is the design a chat worked on most recently ("" when none).
func lastDesignOf(conv string) (DesignEntry, bool) {
	if id := designOf(conv); id != "" {
		return libGet(id)
	}
	var best *DesignEntry
	lib := libAll()
	for i := range lib {
		if lib[i].From == conv && (best == nil || lib[i].Updated.After(best.Updated)) {
			best = &lib[i]
		}
	}
	if best == nil {
		return DesignEntry{}, false
	}
	return *best, true
}

// openDesignView is open_view design: it opens the design and reports what the preview drew.
// emit sends a UI event; wait is how long to wait for the preview's report.
func (a *App) openDesignView(path, conv, brief string, local func(string) (string, bool), emit func(ev string, data any), wait time.Duration) string {
	var e DesignEntry
	found := false
	if p := strings.TrimSpace(path); p != "" {
		if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
			return "Error: path is a page file on this computer (for a dev server, start it with run_shell and Design finds its URL)."
		}
		full, ok := local(strings.TrimPrefix(p, "file://"))
		if !ok {
			return "Error: there is no folder to find " + p + " in."
		}
		st, err := os.Stat(full)
		if err != nil {
			return "Error: " + full + " doesn't exist. Write the page first, then open it."
		}
		if st.IsDir() {
			if _, err := os.Stat(filepath.Join(full, "index.html")); err != nil {
				return "Error: " + full + " is a folder with no index.html. Give the page file."
			}
			full = filepath.Join(full, "index.html")
		}
		if isImageFile(full) && !strings.EqualFold(filepath.Ext(full), ".svg") {
			return imageToolText(full) // 0.26.4: a picture goes in the chat; Design is for pages
		}
		if !isPage(full) && !designExt.MatchString(full) {
			return "Error: " + full + " isn't a page Design can show (html, svg)."
		}
		e, found = a.designForPath(full, conv, brief)
	} else {
		e, found = lastDesignOf(conv)
	}
	if !found {
		emit("view:open", "design")
		return "Opened Design. No design is on screen yet (it shows the list of designs). Once you've written the page, call open_view again with view=design and path=<the page file> to put it on screen, and only then say it's open."
	}
	since := time.Now()
	emit("design:open", map[string]any{"id": e.ID, "name": e.Name})
	full := e.URL
	if e.Path != "" {
		full = filepath.Join(e.Folder, filepath.FromSlash(e.Path))
	}
	head := fmt.Sprintf("Opened %q in Design with its own chat (%s).", e.Name, full)
	r, ok := awaitRender(e.ID, since, wait)
	switch {
	case !ok:
		return head + " The preview hasn't reported drawing it yet (the window may be minimised or still loading). Don't say it's on screen or live: say you opened it in Design and ask the user to look, or check again with open_view."
	case r.Words < 3 && r.Images == 0:
		return head + " But the preview drew a blank page: no visible text or images. Don't tell the user it's loaded. Find out why (content hidden until scrolled into view, a script error, a missing file or style), fix it, and open it again."
	}
	out := head + fmt.Sprintf(" The preview drew it: %d words in %d visible blocks", r.Words, r.Visible)
	if r.Images > 0 {
		out += fmt.Sprintf(", %d image%s", r.Images, map[bool]string{true: "", false: "s"}[r.Images == 1])
	}
	out += "."
	if r.Revealed > 0 {
		out += fmt.Sprintf(" %d element(s) were hidden until scrolled into view and only showed because the preview forced them: make sure the page shows them on its own too (a timed fallback, or no hiding without JS).", r.Revealed)
	}
	return out
}

// openViewEmit sends open_view's events to the window.
func (a *App) openViewEmit(ev string, data any) {
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, ev, data)
	}
}

// lastPrompt is the newest request the user typed in a chat (for a new design's brief).
func (a *App) lastPrompt(conv string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var s *session
	if x := a.live[conv]; x != nil {
		s = x
	} else if a.cur != nil && a.cur.id == conv {
		s = a.cur
	}
	if s == nil {
		return ""
	}
	for i := len(s.hist) - 1; i >= 0; i-- {
		m := s.hist[i]
		if m.Role == "user" && !isAgentResult(m) && !strings.HasPrefix(m.Content, continueTag) {
			return firstLine(stripAttached(m.Content))
		}
	}
	return ""
}

// pageCheck opens the newest page a turn wrote in Design and waits for the preview's report
// (0.26.3 retest: open_view was never called, so nothing drew the page and the run looped).
// It returns what to fix when the page drew blank, else "".
func (a *App) pageCheck(s *session, changed []string, prompt string) string {
	if a.ctx == nil || s == nil || isPrivate(s.id) || a.prefs.Design == "never" {
		return "" // the user chose never to open Design by itself
	}
	page := ""
	for i := len(changed) - 1; i >= 0; i-- {
		if c := changed[i]; isPage(c) && !strings.HasSuffix(strings.ToLower(c), ".svg") {
			if _, err := os.Stat(c); err == nil {
				page = c
				break
			}
		}
	}
	if page == "" {
		return ""
	}
	out := a.openDesignView(page, s.id, prompt, func(p string) (string, bool) { return p, true }, a.openViewEmit, 8*time.Second)
	if strings.Contains(out, "drew a blank") {
		return "I opened the page in Design to check it. " + out
	}
	return ""
}
