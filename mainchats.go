package main

// Chats in Chat mode (0.28.0 list, 0.30.1 separate chats).
//
// 0.30.1 (the owner, 2 Dec 2026): "remove the topic system … and have normal chat per chat context … essentially, just
// remove the infinite chat." Each chat is now its own conversation (chat-….json in the chats folder), with its own
// context, and every chat can be picked up again: no read-only older chats, no windows of one endless conversation.
// ✎ New chat starts a new one (it stays put while the chat on screen is still empty). Rename and auto titles are the
// conversation's own (titles.go). Delete has a 5 s Undo, then the file goes.
//
// The first time 0.30.1 starts, the windows of the old one conversation (main.json + .main_chats) are split into
// chats of their own; main.json is kept, renamed .main-before-0.30.1.json, and is never read again.
//
// The UI keeps calling a chat by its number (g) and the open Chat-mode chat "main": OpenConversation("main") and
// everything else that names "main" mean the chat on screen (mainConvID).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/longchat"
)

const (
	mcFile       = ".main_chats" // no .json: never read as a chat (allConvs skips dot files)
	mcLegacyMain = ".main-before-0.30.1.json"
	mcListMax    = 60 // a listed chat title (ChatDrawerModel.TITLE_MAX)
	mcHayMax     = 8000
	mcUndo       = 5 * time.Second
	mcEmpty      = "No chats yet. Say something to start one."
	mcNoMatch    = "No chats match."
	mcNewTitle   = "New chat"
	mainChatPre  = "chat-"
)

// mainChat is one chat: G is its number for the UI (never reused), Conv its conversation file.
// From, Title, Named, Auto and AutoN are the 0.28 window fields, read once to split the old conversation.
type mainChat struct {
	G      int    `json:"g"`
	Conv   string `json:"conv,omitempty"`
	Start  int64  `json:"c"`              // ms, when it was started
	Last   int64  `json:"last,omitempty"` // ms, its last activity
	Unseen bool   `json:"unseen,omitempty"`
	Del    int64  `json:"del,omitempty"`
	Purged bool   `json:"purged,omitempty"`

	From  int    `json:"from,omitempty"`
	Title string `json:"title,omitempty"`
	Named bool   `json:"named,omitempty"`
	Auto  string `json:"auto,omitempty"`
	AutoN int    `json:"autoN,omitempty"`
}

func (c mainChat) gone() bool { return c.Del != 0 || c.Purged }

type mainChats struct {
	V    int        `json:"v"`
	Cur  int        `json:"cur"`
	List []mainChat `json:"list"`
}

// mcDeleted is what a delete did, so Undo can put it back.
type mcDeleted struct {
	G           int
	WasCur      bool
	Replacement int // -1 when none
	At          time.Time
}

// isMainChat: a Chat-mode chat ("main" is the UI's name for the one on screen).
func isMainChat(id string) bool { return id == mainConv || strings.HasPrefix(id, mainChatPre) }

func newMainChatID(now time.Time) string {
	return mainChatPre + now.Format("20060102-150405") + "-" + newID()[:4]
}

func (m *mainChats) get(g int) *mainChat {
	for i := range m.List {
		if m.List[i].G == g {
			return &m.List[i]
		}
	}
	return nil
}

func (m *mainChats) byConv(id string) *mainChat {
	for i := range m.List {
		if m.List[i].Conv == id {
			return &m.List[i]
		}
	}
	return nil
}

func (m *mainChats) cur() *mainChat { return m.get(m.Cur) }

// newest is the chat with the latest activity that is not gone, or -1.
func (m *mainChats) newest() int {
	g, at := -1, int64(-1)
	for _, c := range m.List {
		if c.gone() {
			continue
		}
		t := c.Last
		if t == 0 {
			t = c.Start
		}
		if t >= at {
			g, at = c.G, t
		}
	}
	return g
}

// newChat (✎) makes a new chat and opens it. Returns its g.
func (m *mainChats) newChat(now time.Time) int {
	g := -1
	for _, c := range m.List {
		if c.G > g {
			g = c.G
		}
	}
	g++
	ms := now.UnixMilli()
	m.List = append(m.List, mainChat{G: g, Conv: newMainChatID(now), Start: ms, Last: ms})
	m.Cur = g
	return g
}

func (m *mainChats) open(g int) bool {
	c := m.get(g)
	if c == nil || c.gone() {
		return false
	}
	m.Cur = g
	c.Unseen = false
	return true
}

// replied: a turn ended in chat g; a dot unless you were looking at it.
func (m *mainChats) replied(g int, viewing bool, now int64) {
	c := m.get(g)
	if c == nil || c.gone() {
		return
	}
	c.Last = now
	if g != m.Cur || !viewing {
		c.Unseen = true
	}
}

func (m *mainChats) anyUnseen() bool {
	for _, c := range m.List {
		if c.Unseen && !c.gone() && c.G != m.Cur {
			return true
		}
	}
	return false
}

// delete marks chat g deleted. Deleting the open chat opens the newest one left, or a new empty chat.
func (m *mainChats) delete(g int, now time.Time) *mcDeleted {
	c := m.get(g)
	if c == nil || c.gone() {
		return nil
	}
	d := &mcDeleted{G: g, WasCur: m.Cur == g, Replacement: -1}
	c.Del, c.Unseen = now.UnixMilli(), false
	if d.WasCur {
		if n := m.newest(); n >= 0 {
			m.Cur = n
		} else {
			d.Replacement = m.newChat(now)
		}
	}
	return d
}

// restore is Undo: the chat comes back (and opens again if it was open); a blank replacement goes away.
func (m *mainChats) restore(d *mcDeleted, replacementBlank bool) {
	c := m.get(d.G)
	if c == nil || c.Purged {
		return
	}
	c.Del = 0
	if d.Replacement >= 0 && replacementBlank {
		out := m.List[:0]
		for _, x := range m.List {
			if x.G != d.Replacement {
				out = append(out, x)
			}
		}
		m.List = out
	}
	if d.WasCur {
		m.Cur = d.G
	}
}

// ---------------- the store ----------------

var mcState = struct {
	sync.Mutex
	path    string
	m       *mainChats
	deleted *mcDeleted
	undo    *time.Timer
}{}

// mcCurConv is the conversation of the chat on screen, readable without mcState (nameSession holds a.mu).
var mcCurConv atomic.Value

var mcNow = func() time.Time { return time.Now() }

func mcPath() string { return filepath.Join(convDir(), mcFile) }

// mcLoad returns the chats (call with mcState held; never takes a.mu). The first time 0.30.1 runs it splits the
// old one conversation into chats; every time, a chat file the list doesn't know yet joins it.
func (a *App) mcLoad() *mainChats {
	p := mcPath()
	if mcState.m != nil && mcState.path == p {
		return mcState.m
	}
	m := &mainChats{}
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, m) != nil {
		m = &mainChats{}
	}
	if m.V < 2 {
		mcSplit(m)
	}
	mcState.path, mcState.m, mcState.deleted = p, m, nil
	mcSync(m)
	mcSave(m)
	return m
}

// mcSplit (once, 0.28 → 0.30.1): each window of main.json becomes a chat of its own.
func mcSplit(m *mainChats) {
	old := readConvFile(mainConv)
	h := old.Messages
	if len(m.List) == 0 && len(h) > 0 {
		at := old.Updated.UnixMilli()
		m.List = []mainChat{{G: 0, Start: at, Last: at}}
	}
	sort.SliceStable(m.List, func(i, j int) bool { return m.List[i].From < m.List[j].From })
	var keep []mainChat
	for i, c := range m.List {
		if c.Conv != "" {
			keep = append(keep, c)
			continue
		}
		if c.gone() {
			continue
		}
		from, end := c.From, len(h)
		if i+1 < len(m.List) && m.List[i+1].From < end {
			end = m.List[i+1].From
		}
		if from > end {
			from = end
		}
		win := h[from:end]
		if mcBlank(win, 0, len(win)) {
			continue
		}
		start := time.UnixMilli(c.Start)
		if c.Start == 0 {
			start = old.Updated
		}
		c.Conv = mainChatPre + start.Format("20060102-150405") + fmt.Sprintf("-%d", c.G)
		title, src := promptTitle(win), ""
		switch {
		case c.Named && c.Title != "":
			title, src = c.Title, titleManual
		case c.Auto != "":
			title, src = c.Auto, titleAuto
		}
		ctx := 0
		if old.ContextFrom > from && old.ContextFrom < end {
			ctx = old.ContextFrom - from
		}
		last := c.Last
		if last == 0 {
			last = c.Start
		}
		conv := Conv{ID: c.Conv, Title: title, Folder: old.Folder, Updated: time.UnixMilli(last), Messages: append([]llm.Message(nil), win...),
			TitleSource: src, TitleTurns: c.AutoN, ContextFrom: ctx}
		if b, err := json.Marshal(conv); err == nil {
			convWriteMu.Lock()
			err = writeConvAtomic(filepath.Join(convDir(), c.Conv+".json"), b)
			convWriteMu.Unlock()
			if err != nil {
				continue
			}
		}
		c.From, c.Title, c.Named, c.Auto, c.AutoN = 0, "", false, "", 0
		keep = append(keep, c)
	}
	m.List = keep
	if _, err := os.Stat(filepath.Join(convDir(), mainConv+".json")); err == nil {
		_ = os.Rename(filepath.Join(convDir(), mainConv+".json"), filepath.Join(convDir(), mcLegacyMain))
	}
	if m.get(m.Cur) == nil {
		m.Cur = -1
	}
	m.V = 2
}

// mcSync: chat files the list doesn't know join it; deletes an app close interrupted are finished; the chat on
// screen is one that exists (a new empty chat when there is none).
func mcSync(m *mainChats) {
	files := map[string]Conv{}
	for _, c := range allConvFiles() {
		if strings.HasPrefix(c.ID, mainChatPre) {
			files[c.ID] = c
		}
	}
	var keep []mainChat
	for _, c := range m.List {
		if c.Del != 0 || c.Purged {
			_ = os.Remove(filepath.Join(convDir(), c.Conv+".json"))
			continue
		}
		if _, ok := files[c.Conv]; !ok && c.G != m.Cur {
			continue // an empty new chat that was never written, or a file removed outside the app
		}
		keep = append(keep, c)
	}
	m.List = keep
	ids := make([]string, 0, len(files))
	for id := range files {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if m.byConv(id) != nil {
			continue
		}
		g := -1
		for _, c := range m.List {
			if c.G > g {
				g = c.G
			}
		}
		at := files[id].Updated.UnixMilli()
		m.List = append(m.List, mainChat{G: g + 1, Conv: id, Start: at, Last: at})
	}
	if c := m.get(m.Cur); c == nil || c.gone() {
		if n := m.newest(); n >= 0 {
			m.Cur = n
		} else {
			m.newChat(mcNow())
		}
	}
}

func mcSave(m *mainChats) {
	if c := m.cur(); c != nil {
		mcCurConv.Store(c.Conv)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return
	}
	_ = os.MkdirAll(convDir(), 0o755)
	tmp := mcPath() + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, mcPath())
	}
}

// mainConvID is the conversation of the Chat-mode chat on screen.
func (a *App) mainConvID() string {
	if v, _ := mcCurConv.Load().(string); v != "" {
		return v
	}
	mcState.Lock()
	defer mcState.Unlock()
	if c := a.mcLoad().cur(); c != nil {
		return c.Conv
	}
	return ""
}

// mainConvCached is mainConvID for callers holding a.mu (no mcState): empty until the chats were loaded.
func mainConvCached() string { v, _ := mcCurConv.Load().(string); return v }

func (a *App) mcChanged() {
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, "mainchats", nil)
	}
}

// mcListable: a line you or Argus wrote (not a tool call or a background result).
func mcListable(m llm.Message) bool {
	if m.Role != "user" && m.Role != "assistant" {
		return false
	}
	if m.Role == "user" && isAgentResult(m) {
		return false
	}
	return strings.TrimSpace(stripAttached(m.Content)) != ""
}

func mcBlank(h []llm.Message, from, end int) bool {
	for i := from; i < end && i < len(h); i++ {
		if mcListable(h[i]) {
			return false
		}
	}
	return true
}

// convHist is a chat's messages as they are now: its live or open session, else its file.
func (a *App) convHist(id string) []llm.Message {
	a.mu.Lock()
	if s := a.live[id]; s != nil {
		h := append([]llm.Message(nil), s.hist...)
		a.mu.Unlock()
		return h
	}
	if a.cur != nil && a.cur.id == id && id != "" {
		h := append([]llm.Message(nil), a.cur.hist...)
		a.mu.Unlock()
		return h
	}
	a.mu.Unlock()
	return readConvFile(id).Messages
}

func (a *App) convBusy(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.live[id]
	return s != nil && s.running()
}

var mcCodeRe = regexp.MustCompile("(?s)```.*?```")
var mcMarkRe = regexp.MustCompile("[#*_`>\\[\\]]+")

// mcClean (talks.js clean): no code, no markdown marks, one line, ≤ 60 characters cut at a word.
func mcClean(t string) string {
	s := mcMarkRe.ReplaceAllString(mcCodeRe.ReplaceAllString(stripAttached(t), " "), " ")
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= mcListMax {
		return s
	}
	cut := string(r[:mcListMax])
	if sp := strings.LastIndex(cut, " "); sp > 36 {
		cut = cut[:sp]
	}
	return strings.TrimRight(cut, " ,.;:-") + "…"
}

// ---------------- what the UI gets ----------------

// ChatEntry is one row of the chat list. Kind: main (a chat of the one conversation, G), project (a project
// chat, Conv + Project) or archived (a chat from before one mind, Conv; read-only).
type ChatEntry struct {
	Kind    string `json:"kind"`
	G       int    `json:"g"`
	Conv    string `json:"conv,omitempty"`
	Title   string `json:"title"`
	At      int64  `json:"at"`
	Current bool   `json:"current,omitempty"`
	Unseen  bool   `json:"unseen,omitempty"`
	Live    bool   `json:"live,omitempty"` // replying now
	Project string `json:"project,omitempty"`
	ProjID  string `json:"project_id,omitempty"`
	Snippet string `json:"snippet,omitempty"`
}

type ChatSection struct {
	Name    string      `json:"name"`
	Entries []ChatEntry `json:"entries"`
}

// ChatsView is the chat list and the state of the chat on screen.
type ChatsView struct {
	Sections []ChatSection `json:"sections"`
	Empty    string        `json:"empty,omitempty"`
	Cur      int           `json:"cur"`
	Live     int           `json:"live"`
	ReadOnly bool          `json:"read_only,omitempty"`
	Unseen   bool          `json:"unseen,omitempty"` // a dot on the Chats button
	Deleted  int           `json:"deleted"`          // the chat Undo can bring back, or -1
	Busy     bool          `json:"busy,omitempty"`   // the action waits for the answer to finish
	Note     string        `json:"note,omitempty"`
}

var mcGroups = []string{"Today", "Yesterday", "Previous 7 days", "Older"}

// mcGroup (talks.js grouping): local midnight today, the day before, the 7 days before that, the rest.
func mcGroup(at int64, now time.Time) string {
	y, mo, d := now.Date()
	t0 := time.Date(y, mo, d, 0, 0, 0, 0, now.Location())
	t := time.UnixMilli(at)
	switch {
	case !t.Before(t0):
		return mcGroups[0]
	case !t.Before(t0.AddDate(0, 0, -1)):
		return mcGroups[1]
	case !t.Before(t0.AddDate(0, 0, -7)):
		return mcGroups[2]
	}
	return mcGroups[3]
}

// mcMatch (talks.js search): a title match shows no snippet; else the first text that matches gives one
// (24 characters before, 48 after). Literal, any case.
func mcMatch(e ChatEntry, hay []string, q string) (ChatEntry, bool) {
	lq := strings.ToLower(q)
	if strings.Contains(strings.ToLower(e.Title), lq) {
		e.Snippet = ""
		return e, true
	}
	for _, tx := range hay {
		one := []rune(strings.Join(strings.Fields(tx), " "))
		low := []rune(strings.ToLower(string(one)))
		i := strings.Index(string(low), lq)
		if i < 0 {
			continue
		}
		i = len([]rune(string(low)[:i]))
		from, to := i-24, i+len([]rune(q))+48
		if from < 0 {
			from = 0
		}
		if to > len(one) {
			to = len(one)
		}
		s := strings.TrimSpace(string(one[from:to]))
		if from > 0 {
			s = "…" + s
		}
		e.Snippet = s
		return e, true
	}
	return e, false
}

// mcView builds the list (call with mcState held).
func (a *App) mcView(m *mainChats, q string) ChatsView {
	now := mcNow()
	v := ChatsView{Cur: m.Cur, Live: m.Cur, Unseen: m.anyUnseen(), Deleted: -1}
	if mcState.deleted != nil {
		v.Deleted = mcState.deleted.G
	}
	type row struct {
		e   ChatEntry
		hay []string
	}
	var rows []row
	curID := a.curID()
	onMain := curID == "" || isMainChat(curID)
	for _, c := range m.List {
		if c.gone() {
			continue
		}
		h := a.convHist(c.Conv)
		first, firstA, n, hl := "", "", 0, 0
		var hay []string
		for _, x := range h {
			if !mcListable(x) {
				continue
			}
			n++
			t := stripAttached(x.Content)
			if x.Role == "user" {
				if first == "" {
					first = t
				}
			} else if firstA == "" {
				firstA = t
			}
			if hl < mcHayMax {
				hay = append(hay, t)
				hl += len(t)
			}
		}
		if n == 0 && !(onMain && c.G == m.Cur) { // only chats with something in them are listed, and the new chat on screen (Finn, 15 Dec 2026)
			continue
		}
		title := ""
		if tm, ok := getTitle(c.Conv); ok && tm.Title != "" {
			title = tm.Title
		} else if f := readConvFile(c.Conv); f.Title != "" && f.TitleSource != "" {
			title = f.Title
		}
		if title == "" {
			if first == "" {
				first = firstA
			}
			title = mcClean(first)
		}
		if title == "" {
			title = mcNewTitle
		}
		at := c.Last
		if at == 0 {
			at = c.Start
		}
		cur := onMain && c.G == m.Cur
		rows = append(rows, row{ChatEntry{Kind: "main", G: c.G, Conv: c.Conv, Title: mcClean(title), At: at, Current: cur,
			Unseen: c.Unseen && !cur, Live: a.convBusy(c.Conv)}, hay})
	}
	// Project chats and the chats from before one mind join the same list.
	projName := map[string]string{}
	for _, p := range a.projectsQuick() {
		projName[p[0]] = p[1]
	}
	for _, c := range a.allConvs() {
		// Finn, 15 Dec 2026: a project chat is listed from the moment it exists, even before its first line, so a chat
		// started with /new in a project is always reachable; the chats from before one mind still need words.
		if c.ID == "" || isMainChat(c.ID) || isPrivate(c.ID) || isDesignConv(c.ID) || (len(c.Messages) == 0 && c.Project == "") {
			continue
		}
		var hay []string
		hl := 0
		for _, x := range c.Messages {
			if mcListable(x) && hl < mcHayMax {
				t := stripAttached(x.Content)
				hay = append(hay, t)
				hl += len(t)
			}
		}
		if len(hay) == 0 && c.Project == "" {
			continue
		}
		e := ChatEntry{Kind: "archived", G: -1, Conv: c.ID, Title: mcClean(c.Title), At: c.Updated.UnixMilli(), Current: curID == c.ID, Live: a.convBusy(c.ID)}
		if c.Project != "" {
			e.Kind, e.ProjID, e.Project = "project", c.Project, projName[c.Project]
			if e.Project == "" {
				e.Project = "Project"
			}
		}
		if e.Title == "" {
			e.Title = mcNewTitle
		}
		rows = append(rows, row{e, hay})
	}
	q = strings.TrimSpace(q)
	var shown []ChatEntry
	for _, r := range rows {
		if q == "" {
			shown = append(shown, r.e)
		} else if e, ok := mcMatch(r.e, r.hay, q); ok {
			shown = append(shown, e)
		}
	}
	if len(shown) == 0 {
		v.Empty = mcEmpty
		if q != "" {
			v.Empty = mcNoMatch
		}
		v.Sections = []ChatSection{}
		return v
	}
	sort.SliceStable(shown, func(i, j int) bool { return shown[i].At > shown[j].At })
	by := map[string][]ChatEntry{}
	for _, e := range shown {
		g := mcGroup(e.At, now)
		by[g] = append(by[g], e)
	}
	for _, g := range mcGroups {
		if len(by[g]) > 0 {
			v.Sections = append(v.Sections, ChatSection{Name: g, Entries: by[g]})
		}
	}
	return v
}

func (a *App) curID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur == nil {
		return ""
	}
	return a.cur.id
}

// projectsQuick is [id, name] of each project, read without opening one.
func (a *App) projectsQuick() [][2]string {
	var out [][2]string
	for _, p := range a.Projects() {
		out = append(out, [2]string{p.ID, p.Name})
	}
	return out
}

// MainChats is the chat list, filtered by q (titles, then the words of the chats).
func (a *App) MainChats(q string) ChatsView {
	mcState.Lock()
	defer mcState.Unlock()
	return a.mcView(a.mcLoad(), q)
}

// NewMainChat (✎ New chat) starts a new chat with its own context, or stays on the chat on screen when it is
// still empty. A chat that is answering keeps going in the background.
func (a *App) NewMainChat() ChatsView {
	mcState.Lock()
	m := a.mcLoad()
	c := m.cur()
	if c != nil && mcBlank(a.convHist(c.Conv), 0, 1<<30) && !a.convBusy(c.Conv) {
		mcState.Unlock()
		a.mcOpenSession()
		a.mcChanged()
		return a.MainChats("")
	}
	m.newChat(mcNow())
	mcSave(m)
	mcState.Unlock()
	a.mcOpenSession()
	a.mcChanged()
	return a.MainChats("")
}

// mcOpenSession makes the chat on screen the open chat (a new chat starts as an empty session).
func (a *App) mcOpenSession() {
	id := a.mainConvID()
	if _, err := os.Stat(filepath.Join(convDir(), id+".json")); err == nil || a.liveSession(id) {
		a.OpenConversation(id)
	} else {
		a.mu.Lock()
		a.cur, a.convID = &session{id: id}, id
		a.mu.Unlock()
	}
	if a.conn != nil {
		a.conn.ResetLoaded()
	}
}

func (a *App) liveSession(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.live[id] != nil
}

// OpenMainChat opens chat g on its last turns.
func (a *App) OpenMainChat(g int) ChatPage {
	mcState.Lock()
	m := a.mcLoad()
	if m.open(g) {
		mcSave(m)
	}
	mcState.Unlock()
	a.mcChanged()
	return a.OpenMainPage(0)
}

// mcPage is the chat on screen's number and title for a page.
func (a *App) mcPage() ChatPage {
	mcState.Lock()
	defer mcState.Unlock()
	m := a.mcLoad()
	info := ChatPage{Chat: m.Cur}
	if c := m.cur(); c != nil {
		if tm, ok := getTitle(c.Conv); ok {
			info.ChatTitle = tm.Title
		}
	}
	return info
}

// RenameMainChat names chat g; a blank name hands it back to automatic titles.
func (a *App) RenameMainChat(g int, title string) ChatsView {
	mcState.Lock()
	c := a.mcLoad().get(g)
	id := ""
	if c != nil {
		id = c.Conv
	}
	mcState.Unlock()
	if id != "" {
		if strings.TrimSpace(title) == "" {
			setTitle(id, titleMeta{})
			if f := readConvFile(id); f.ID != "" {
				f.Title, f.TitleSource, f.TitleTurns = promptTitle(f.Messages), "", 0
				writeConvFile(f)
			}
		} else {
			a.RenameConversation(id, title)
		}
	}
	a.mcChanged()
	return a.MainChats("")
}

// DeleteMainChat deletes chat g with Undo (RestoreMainChat) for 5 s; then its file goes.
func (a *App) DeleteMainChat(g int) ChatsView {
	mcState.Lock()
	m := a.mcLoad()
	if c := m.get(g); c != nil && a.convBusy(c.Conv) {
		v := a.mcView(m, "")
		mcState.Unlock()
		v.Busy, v.Note = true, "Argus is still answering in that chat. Stop it or wait for it, then delete it."
		return v
	}
	a.mcFinishUndo(m, true)
	d := m.delete(g, mcNow())
	if d == nil {
		v := a.mcView(m, "")
		mcState.Unlock()
		return v
	}
	d.At = mcNow()
	mcState.deleted = d
	mcState.undo = time.AfterFunc(mcUndo, func() {
		mcState.Lock()
		if mcState.deleted == d && mcState.m != nil {
			a.mcFinishUndo(mcState.m, true)
		}
		mcState.Unlock()
		a.mcChanged()
	})
	mcSave(m)
	mcState.Unlock()
	if d.WasCur {
		a.mcOpenSession()
	}
	a.mcChanged()
	return a.MainChats("")
}

// mcFinishUndo closes the Undo window (call with mcState held); purge finishes the delete: the file goes.
func (a *App) mcFinishUndo(m *mainChats, purge bool) {
	d := mcState.deleted
	if d == nil {
		return
	}
	mcState.deleted = nil
	if mcState.undo != nil {
		mcState.undo.Stop()
		mcState.undo = nil
	}
	if !purge {
		return
	}
	out := m.List[:0]
	for _, c := range m.List {
		if c.G == d.G {
			a.forgetConv(c.Conv)
			continue
		}
		out = append(out, c)
	}
	m.List = out
	mcSave(m)
}

// forgetConv removes a chat's file and what was kept about it (DeleteConversation without a.cur changes).
func (a *App) forgetConv(id string) {
	if id == "" {
		return
	}
	titles.Lock()
	delete(titles.m, id)
	titles.Unlock()
	_ = os.Remove(filepath.Join(convDir(), id+".json"))
	forgetLongchat(id)
}

// RestoreMainChat is Undo for the last delete, while its 5 s last.
func (a *App) RestoreMainChat() ChatsView {
	mcState.Lock()
	m := a.mcLoad()
	d := mcState.deleted
	if d == nil {
		v := a.mcView(m, "")
		mcState.Unlock()
		return v
	}
	a.mcFinishUndo(m, false)
	blank := true
	if c := m.get(d.Replacement); c != nil {
		blank = mcBlank(a.convHist(c.Conv), 0, 1<<30)
	}
	m.restore(d, blank)
	mcSave(m)
	mcState.Unlock()
	if d.WasCur {
		a.mcOpenSession()
	}
	a.mcChanged()
	v := a.MainChats("")
	v.Note = "Chat restored"
	return v
}

// CopyMainChat is chat g as text: "You: …" / "Argus: …" lines.
func (a *App) CopyMainChat(g int) string {
	mcState.Lock()
	c := a.mcLoad().get(g)
	mcState.Unlock()
	if c == nil {
		return ""
	}
	var out []string
	for _, x := range a.convHist(c.Conv) {
		if !mcListable(x) {
			continue
		}
		who := "You"
		if x.Role == "assistant" {
			who = brand.NAME
		}
		out = append(out, who+": "+strings.TrimSpace(stripAttached(x.Content)))
	}
	return strings.Join(out, "\n\n")
}

// mcAfterTurn: a turn ended in Chat-mode chat id. Its activity time, and a dot unless you watched it.
// (Its title is the conversation's own: maybeRetitle.)
func (a *App) mcAfterTurn(id string) {
	a.sh.mu.Lock()
	visible := a.sh.visible
	a.sh.mu.Unlock()
	mcState.Lock()
	m := a.mcLoad()
	c := m.byConv(id)
	if c == nil {
		mcSync(m)
		c = m.byConv(id)
	}
	if c != nil {
		m.replied(c.G, visible && m.Cur == c.G && a.curID() == id, mcNow().UnixMilli())
		mcSave(m)
	}
	mcState.Unlock()
	a.mcChanged()
}

// writeConvFile saves a chat that isn't open (a rename back to automatic titles).
func writeConvFile(c Conv) {
	b, err := json.Marshal(c)
	if err != nil {
		return
	}
	convWriteMu.Lock()
	_ = writeFileAtomic(filepath.Join(convDir(), c.ID+".json"), b, 0o600)
	convWriteMu.Unlock()
}

// mcDropConv: a Chat-mode chat was deleted outside the list (DeleteConversation); the list forgets it and, when
// it was on screen, moves to the newest chat or a new empty one.
func (a *App) mcDropConv(id string) {
	mcState.Lock()
	m := a.mcLoad()
	if c := m.byConv(id); c != nil {
		wasCur := c.G == m.Cur
		out := m.List[:0]
		for _, x := range m.List {
			if x.Conv != id {
				out = append(out, x)
			}
		}
		m.List = out
		if wasCur {
			if n := m.newest(); n >= 0 {
				m.Cur = n
			} else {
				m.newChat(mcNow())
			}
		}
		mcSave(m)
	}
	mcState.Unlock()
	a.mcChanged()
}

// forgetLongchat drops what the long-chat index kept about a chat.
func forgetLongchat(id string) {
	if d, err := longchat.Default(); err == nil {
		d.Forget(id)
	}
}
