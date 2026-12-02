package main

// 0.28.0 multiple chats in Chat mode, ported from Argus Mobile (P1-SH-04: agent/ManagerChats.kt,
// ui/team/ChatDrawerModel.kt, ui/team/ChatDrawer.kt, after A-team talks.js).
//
// A chat is a window of the one main conversation, as on mobile: from its From (a message index) to the
// next chat's From. Nothing moves in ~/.argus: main.json stays the one conversation, the journal and memory
// stay one mind. ✎ New chat starts a new window and a fresh context (ClearContext); it stays put while the
// newest chat is still empty. Only the newest chat (live) takes new messages; an older one opens read-only
// and what you send goes to the newest. Delete hides the window's messages from Chat and the list (5 s
// Undo, then purged: the window stays so the chats after it keep theirs). Rename (≤ 80 characters, blank =
// automatic title). Argus names a chat as it goes on (titles.go, the same rhythm as mobile's titleDue).
//
// Mobile keys windows by message time; desktop's llm.Message has no time, so windows are message indexes
// and each chat keeps its own start and last-activity times for the Today / Yesterday / Previous 7 days /
// Older sections.
//
// The list also holds the project chats (marked with their project) and the chats from before one mind
// (read-only), like mobile's drawer over the Manager's chats and Projects.

import (
	"encoding/json"

	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/chatpage"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	mcFile     = ".main_chats" // no .json: never read as a chat (allConvs skips dot files)
	mcTitleMax = 80
	mcListMax  = 60 // a listed chat title (ChatDrawerModel.TITLE_MAX)
	mcHayMax   = 8000
	mcUndo     = 5 * time.Second
	mcEmpty    = "No chats yet. Say something to start one."
	mcNoMatch  = "No chats match."
	mcNewTitle = "New chat"
)

// mainChat is one chat. G is its generation (never reused); From is the message index its window opens at.
type mainChat struct {
	G      int    `json:"g"`
	From   int    `json:"from"`
	Start  int64  `json:"c"`              // ms, when it was started
	Last   int64  `json:"last,omitempty"` // ms, its last activity
	Title  string `json:"title,omitempty"`
	Named  bool   `json:"named,omitempty"`
	Auto   string `json:"auto,omitempty"`  // Argus's title as the chat goes on; a name you gave wins
	AutoN  int    `json:"autoN,omitempty"` // your messages when Auto was given
	Unseen bool   `json:"unseen,omitempty"`
	Del    int64  `json:"del,omitempty"`
	Purged bool   `json:"purged,omitempty"`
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
	WasLive     bool
	Replacement int // -1 when none
	CtxFrom     int // the main chat's context start before the delete
	At          time.Time
}

func mcFresh(now int64) *mainChats {
	return &mainChats{V: 1, List: []mainChat{{G: 0, From: 0, Start: now}}}
}

func (m *mainChats) get(g int) *mainChat {
	for i := range m.List {
		if m.List[i].G == g {
			return &m.List[i]
		}
	}
	return nil
}

// live is the newest chat that is not gone: where new messages land.
func (m *mainChats) live() int {
	for i := len(m.List) - 1; i >= 0; i-- {
		if !m.List[i].gone() {
			return m.List[i].G
		}
	}
	return m.List[len(m.List)-1].G
}

func (m *mainChats) readOnly() bool { return m.Cur != m.live() }

// window is chat g's [from, end) over a conversation of total messages.
func (m *mainChats) window(g, total int) (int, int, bool) {
	for i, c := range m.List {
		if c.G != g {
			continue
		}
		end := total
		if i+1 < len(m.List) && m.List[i+1].From < end {
			end = m.List[i+1].From
		}
		from := c.From
		if from > end {
			from = end
		}
		return from, end, true
	}
	return 0, 0, false
}

// chatOf is the chat message index i belongs to.
func (m *mainChats) chatOf(i int) int {
	g := m.List[0].G
	for _, c := range m.List {
		if c.From <= i {
			g = c.G
		}
	}
	return g
}

func (m *mainChats) hidden(i int) bool {
	c := m.get(m.chatOf(i))
	return c != nil && c.gone()
}

// newChat (✎) at now over a conversation of total messages; liveBlank = the newest chat holds nothing you
// or Argus wrote, so nothing changes but going back to it. Returns the new chat's g, or -1 when it stayed.
func (m *mainChats) newChat(now int64, total int, liveBlank bool) int {
	if liveBlank {
		m.Cur = m.live()
		m.seen(m.Cur)
		return -1
	}
	g, from := -1, 0
	for _, c := range m.List {
		if c.G > g {
			g = c.G
		}
		if c.From > from {
			from = c.From
		}
	}
	if total > from {
		from = total
	}
	g++
	m.List = append(m.List, mainChat{G: g, From: from, Start: now, Last: now})
	m.Cur = g
	return g
}

func (m *mainChats) open(g int) bool {
	c := m.get(g)
	if c == nil || c.gone() {
		return false
	}
	m.Cur = g
	m.seen(g)
	return true
}

func (m *mainChats) seen(g int) {
	if c := m.get(g); c != nil {
		c.Unseen = false
	}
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

func (m *mainChats) rename(g int, title string) {
	c := m.get(g)
	if c == nil {
		return
	}
	v := strings.Join(strings.Fields(title), " ")
	if r := []rune(v); len(r) > mcTitleMax {
		v = string(r[:mcTitleMax])
	}
	if v == "" {
		c.Title, c.Named = "", false
	} else {
		c.Title, c.Named = v, true
	}
}

// delete marks chat g deleted. Deleting the open chat moves to the newest left; deleting the newest opens
// a new empty chat (the caller starts a fresh context). Nil when g is unknown or already gone.
func (m *mainChats) delete(g int, now int64, total int) *mcDeleted {
	c := m.get(g)
	if c == nil || c.gone() {
		return nil
	}
	d := &mcDeleted{G: g, WasCur: m.Cur == g, WasLive: m.live() == g, Replacement: -1}
	c.Del, c.Unseen = now, false
	if d.WasLive {
		d.Replacement = m.newChat(now, total, false)
	}
	if d.WasCur || d.WasLive {
		m.Cur = m.live()
	}
	return d
}

// restore is Undo: the chat comes back; when it was the newest and its replacement is still blank, the
// replacement goes away again.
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
	if d.WasCur && (m.Cur == d.Replacement || d.Replacement < 0) {
		m.Cur = d.G
	}
	if cc := m.get(m.Cur); cc == nil || cc.gone() {
		m.Cur = m.live()
	}
}

// purge: the Undo window closed. The chat never shows again; its window stays.
func (m *mainChats) purge(g int) {
	if c := m.get(g); c != nil {
		*c = mainChat{G: c.G, From: c.From, Start: c.Start, Del: c.Del, Purged: true}
	}
}

// repair, once per load: deletes an app close interrupted are finished, Cur points at a live chat, windows
// never start past the conversation's end.
func (m *mainChats) repair(total int, now int64) {
	if len(m.List) == 0 {
		*m = *mcFresh(now)
	}
	sort.SliceStable(m.List, func(i, j int) bool { return m.List[i].From < m.List[j].From })
	for i := range m.List {
		if m.List[i].Del != 0 && !m.List[i].Purged {
			m.purge(m.List[i].G)
		}
	}
	all := true
	for _, c := range m.List {
		all = all && c.gone()
	}
	if all {
		m.newChat(now, total, false)
	}
	if c := m.get(m.Cur); c == nil || c.gone() {
		m.Cur = m.live()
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

var mcNow = func() time.Time { return time.Now() }

func mcPath() string { return filepath.Join(convDir(), mcFile) }

// mcLoad returns the chats (call with mcState held). The first time, the whole conversation so far is the
// first chat (talks.js migrate).
func (a *App) mcLoad(total int) *mainChats {
	p := mcPath()
	if mcState.m != nil && mcState.path == p {
		return mcState.m
	}
	m := &mainChats{}
	b, err := os.ReadFile(p)
	if err != nil || json.Unmarshal(b, m) != nil || len(m.List) == 0 {
		m = mcFresh(mcNow().UnixMilli())
		if c := readConvFile(mainConv); !c.Updated.IsZero() {
			m.List[0].Start, m.List[0].Last = c.Updated.UnixMilli(), c.Updated.UnixMilli()
		}
	}
	m.repair(total, mcNow().UnixMilli())
	mcState.path, mcState.m, mcState.deleted = p, m, nil
	mcSave(m)
	return m
}

func mcSave(m *mainChats) {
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

func (a *App) mainBusy() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.live[mainConv]
	return s != nil && s.running()
}

// mcView builds the list (call with mcState held).
func (a *App) mcView(m *mainChats, h []llm.Message, q string) ChatsView {
	now := mcNow()
	v := ChatsView{Cur: m.Cur, Live: m.live(), ReadOnly: m.readOnly(), Unseen: m.anyUnseen(), Deleted: -1}
	if mcState.deleted != nil {
		v.Deleted = mcState.deleted.G
	}
	type row struct {
		e   ChatEntry
		hay []string
	}
	var rows []row
	busy := a.mainBusy()
	onMain := a.curID() == mainConv || a.curID() == ""
	for _, c := range m.List {
		if c.gone() {
			continue
		}
		from, end, _ := m.window(c.G, len(h))
		first, firstA, n, hl := "", "", 0, 0
		var hay []string
		for i := from; i < end; i++ {
			x := h[i]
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
		if n == 0 { // talks.js: only chats with something in them are listed
			continue
		}
		title := ""
		switch {
		case c.Named && c.Title != "":
			title = c.Title
		case c.Auto != "":
			title = c.Auto
		default:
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
		rows = append(rows, row{ChatEntry{Kind: "main", G: c.G, Title: title, At: at, Current: cur,
			Unseen: c.Unseen && !cur, Live: busy && c.G == m.live()}, hay})
	}
	// Project chats and the chats from before one mind join the same list.
	projName := map[string]string{}
	for _, p := range a.projectsQuick() {
		projName[p[0]] = p[1]
	}
	curID := a.curID()
	for _, c := range a.allConvs() {
		if c.ID == "" || c.ID == mainConv || isPrivate(c.ID) || isDesignConv(c.ID) || len(c.Messages) == 0 {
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
		if len(hay) == 0 {
			continue
		}
		e := ChatEntry{Kind: "archived", G: -1, Conv: c.ID, Title: mcClean(c.Title), At: c.Updated.UnixMilli(), Current: curID == c.ID}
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
	h := a.mainHist()
	mcState.Lock()
	defer mcState.Unlock()
	return a.mcView(a.mcLoad(len(h)), h, q)
}

// NewMainChat (✎ New chat) starts a new chat with a fresh context, or goes back to the newest chat when it
// is still empty. While Argus is answering in Chat it waits (Busy).
func (a *App) NewMainChat() ChatsView {
	h := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(h))
	from, end, _ := m.window(m.live(), len(h))
	blank := mcBlank(h, from, end)
	if !blank && a.mainBusy() {
		v := a.mcView(m, h, "")
		mcState.Unlock()
		v.Busy, v.Note = true, "Argus is still answering. Stop it or wait for it, then start a new chat."
		return v
	}
	g := m.newChat(mcNow().UnixMilli(), len(h), blank)
	mcSave(m)
	mcState.Unlock()
	if g >= 0 {
		a.mcFreshContext(len(h))
	}
	a.mcChanged()
	return a.MainChats("")
}

// mcFreshContext makes the main conversation's model context start at message from (/clear, one mind).
func (a *App) mcFreshContext(from int) {
	a.mu.Lock()
	var s *session
	if a.cur != nil && a.cur.id == mainConv {
		s = a.cur
	} else if x := a.live[mainConv]; x != nil {
		s = x
	}
	if s != nil {
		if from > len(s.hist) {
			from = len(s.hist)
		}
		s.ctxFrom = from
	}
	a.mu.Unlock()
	if s != nil {
		a.saveConv(s)
	} else if c := readConvFile(mainConv); c.ID != "" {
		c.ContextFrom = from
		if b, err := json.MarshalIndent(c, "", " "); err == nil {
			convWriteMu.Lock()
			_ = os.WriteFile(filepath.Join(convDir(), mainConv+".json"), b, 0o600)
			convWriteMu.Unlock()
		}
	}
	if a.conn != nil {
		a.conn.ResetLoaded()
	}
}

// OpenMainChat opens chat g on its last turns (an older chat is read-only).
func (a *App) OpenMainChat(g int) ChatPage {
	h := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(h))
	if m.open(g) {
		mcSave(m)
	}
	mcState.Unlock()
	a.mcChanged()
	return a.OpenMainPage(0)
}

// mcPage narrows a page of the main conversation to the chat on screen.
func (a *App) mcPage(h []llm.Message, turns int) (start, end int, info ChatPage) {
	mcState.Lock()
	defer mcState.Unlock()
	m := a.mcLoad(len(h))
	from, end, _ := m.window(m.Cur, len(h))
	start = chatpage.Window(h[:end], end, turns, chatpage.MaxMsgs)
	if start < from {
		start = from
	}
	c := m.get(m.Cur)
	info = ChatPage{Chat: m.Cur, ChatFrom: from, ReadOnly: m.readOnly()}
	if c != nil {
		info.ChatTitle = c.Title
		if !c.Named {
			info.ChatTitle = c.Auto
		}
	}
	return start, end, info
}

// RenameMainChat names chat g; a blank name hands it back to automatic titles.
func (a *App) RenameMainChat(g int, title string) ChatsView {
	h := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(h))
	m.rename(g, title)
	mcSave(m)
	mcState.Unlock()
	a.mcChanged()
	return a.MainChats("")
}

// DeleteMainChat deletes chat g with Undo (RestoreMainChat) for 5 s. Deleting the newest starts a new one.
func (a *App) DeleteMainChat(g int) ChatsView {
	h := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(h))
	if g == m.live() && a.mainBusy() {
		v := a.mcView(m, h, "")
		mcState.Unlock()
		v.Busy, v.Note = true, "Argus is still answering in that chat. Stop it or wait for it, then delete it."
		return v
	}
	a.mcFinishUndo(m, true)
	ctx := a.mainCtxFrom()
	d := m.delete(g, mcNow().UnixMilli(), len(h))
	if d == nil {
		v := a.mcView(m, h, "")
		mcState.Unlock()
		return v
	}
	d.CtxFrom, d.At = ctx, mcNow()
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
	if d.Replacement >= 0 {
		a.mcFreshContext(len(h))
	}
	a.mcChanged()
	return a.MainChats("")
}

// mcFinishUndo closes the Undo window (call with mcState held); purge finishes the delete.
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
	if purge {
		m.purge(d.G)
		mcSave(m)
	}
}

// RestoreMainChat is Undo for the last delete, while its 5 s last.
func (a *App) RestoreMainChat() ChatsView {
	h := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(h))
	d := mcState.deleted
	if d == nil {
		v := a.mcView(m, h, "")
		mcState.Unlock()
		return v
	}
	a.mcFinishUndo(m, false)
	blank := true
	if d.Replacement >= 0 {
		from, end, _ := m.window(d.Replacement, len(h))
		blank = mcBlank(h, from, end)
	}
	m.restore(d, blank)
	mcSave(m)
	restoreCtx := d.WasLive && blank && m.live() == d.G
	mcState.Unlock()
	if restoreCtx {
		a.mcFreshContext(d.CtxFrom)
	}
	a.mcChanged()
	v := a.MainChats("")
	v.Note = "Chat restored"
	return v
}

func (a *App) mainCtxFrom() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cur != nil && a.cur.id == mainConv {
		return a.cur.ctxFrom
	}
	if s := a.live[mainConv]; s != nil {
		return s.ctxFrom
	}
	return readConvFile(mainConv).ContextFrom
}

// CopyMainChat is chat g as text (talks.js transcript): "You: …" / "Argus: …" lines.
func (a *App) CopyMainChat(g int) string {
	h := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(h))
	from, end, ok := m.window(g, len(h))
	mcState.Unlock()
	if !ok {
		return ""
	}
	var out []string
	for i := from; i < end; i++ {
		if !mcListable(h[i]) {
			continue
		}
		who := "You"
		if h[i].Role == "assistant" {
			who = brand.NAME
		}
		out = append(out, who+": "+strings.TrimSpace(stripAttached(h[i].Content)))
	}
	return strings.Join(out, "\n\n")
}

// mcBeforeSend: an older chat is read-only, so a message from Chat goes to the newest one. True when it
// moved there.
func (a *App) mcBeforeSend() bool {
	h := a.mainHist()
	mcState.Lock()
	defer mcState.Unlock()
	m := a.mcLoad(len(h))
	if !m.readOnly() {
		return false
	}
	m.open(m.live())
	mcSave(m)
	return true
}

// mcAfterTurn: a turn in the main conversation ended. The newest chat's activity time, a dot unless you
// watched it, and its title as it goes on.
func (a *App) mcAfterTurn(hist []llm.Message) {
	a.sh.mu.Lock()
	visible := a.sh.visible
	a.sh.mu.Unlock()
	mcState.Lock()
	m := a.mcLoad(len(hist))
	g := m.live()
	m.replied(g, visible && m.Cur == g, mcNow().UnixMilli())
	mcSave(m)
	c := *m.get(g)
	from, end, _ := m.window(g, len(hist))
	mcState.Unlock()
	a.mcChanged()
	if c.Named || !a.autoTitlesOn() || a.ctx == nil || a.cfg == nil {
		return
	}
	win := hist[from:end]
	meta := titleMeta{Title: c.Auto, Turns: c.AutoN}
	if c.Auto != "" {
		meta.Source = titleAuto
	}
	if !mcTitleDue(meta, win) {
		return
	}
	key := fmt.Sprintf("mainchat:%d", g)
	titles.Lock()
	if titles.inflight[key] {
		titles.Unlock()
		return
	}
	titles.inflight[key] = true
	titles.Unlock()
	go func() {
		defer func() {
			recover()
			titles.Lock()
			delete(titles.inflight, key)
			titles.Unlock()
		}()
		cur := c.Auto
		if cur == "" {
			cur = promptTitle(win)
		}
		out, err := llm.Quick(a.ctx, a.cfg, titlePrompt(win, cur), 20*time.Second)
		if err != nil {
			return
		}
		t := cleanTitle(out)
		if t == "" {
			return
		}
		n, _ := userTurns(win)
		mcState.Lock()
		if x := mcState.m.get(g); x != nil && !x.gone() && !x.Named {
			x.Auto, x.AutoN = t, n
			mcSave(mcState.m)
		}
		mcState.Unlock()
		a.mcChanged()
	}()
}

// mcTitleDue (mobile ManagerChats.titleDue): named after the first exchange, then after 2 more of your
// messages, every 3 while young (up to 9), then every 5; a long new message (over 600 characters) sooner.
func mcTitleDue(m titleMeta, h []llm.Message) bool {
	if len(h) == 0 {
		return false
	}
	end := h[len(h)-1]
	if end.Role != "assistant" || strings.TrimSpace(end.Content) == "" {
		return false
	}
	n, last := userTurns(h)
	if n == 0 {
		return false
	}
	if m.Source != titleAuto {
		return true
	}
	since := n - m.Turns
	step := 5
	switch {
	case m.Turns <= 1:
		step = 2
	case m.Turns < 9:
		step = 3
	}
	return since >= step || (since >= 2 && len(last) > 600)
}
