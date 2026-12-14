package main

// 0.30.1: Chat mode's chats are separate conversations (mainchats.go); this pages the one on screen.
// Before: v0.19 one infinite chat (like Argus Mobile): the Chat tab is the one main conversation, opened on its
// last turns; older turns page in as the user scrolls up, then the archived chats from before one mind,
// newest first. Only the UI side changes: OpenMainPage still opens the whole conversation for the model
// (OpenConversation), it just sends the UI the tail. Nothing in ~/.argus is moved or deleted.

import (
	"sort"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/chatpage"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ChatPage is one page of the main conversation: Messages are msgs[Start:Start+len(Messages)].
type ChatPage struct {
	ID           string         `json:"id"`
	Title        string         `json:"title"`
	Folder       string         `json:"folder"`
	Messages     []llm.Message  `json:"messages"`
	Start        int            `json:"start"`
	Total        int            `json:"total"`
	Agents       []agents.View  `json:"agents,omitempty"`
	Running      bool           `json:"running,omitempty"`
	RunningSince int64          `json:"running_since,omitempty"` // when the running turn started (Unix ms)
	Asking       map[string]any `json:"asking,omitempty"`        // the question card that turn waits on (pure_ask.go)
	ContextFrom  int            `json:"context_from,omitempty"`
	// 0.28.0 multiple chats (mainchats.go): the chat on screen, where its window opens, and whether it is
	// an older, read-only one.
	Chat      int    `json:"chat"`
	ChatFrom  int    `json:"chat_from"`
	ChatTitle string `json:"chat_title,omitempty"`
	ReadOnly  bool   `json:"read_only,omitempty"`
	Conv      string `json:"conv,omitempty"` // 0.30.1: the chat's own conversation id (the UI calls it "main")
}

// OpenMainPage opens the Chat-mode chat on screen (it becomes the current chat) and returns its last turns
// (chatpage.Turns when turns <= 0). Its ID stays "main" for the UI.
func (a *App) OpenMainPage(turns int) ChatPage {
	c := a.OpenConversation(mainConv)
	info := a.mcPage()
	end := len(c.Messages)
	start := chatpage.Window(c.Messages, end, turns, chatpage.MaxMsgs)
	ctx := 0
	a.mu.Lock()
	if a.cur != nil && isMainChat(a.cur.id) {
		ctx = a.cur.ctxFrom
	}
	a.mu.Unlock()
	return ChatPage{ID: mainConv, Title: c.Title, Folder: c.Folder, Messages: c.Messages[start:end], Start: start, Total: end,
		Agents: c.Agents, Running: c.Running, RunningSince: c.RunningSince, Asking: c.Asking, ContextFrom: ctx, Chat: info.Chat, ChatTitle: info.ChatTitle, Conv: c.ID}
}

// OpenMainConv opens the Chat-mode chat with conversation id on its last turns (a chat picked by its id).
func (a *App) OpenMainConv(id string) ChatPage {
	mcState.Lock()
	m := a.mcLoad()
	if c := m.byConv(id); c != nil && m.open(c.G) {
		mcSave(m)
	}
	mcState.Unlock()
	a.mcChanged()
	return a.OpenMainPage(0)
}

// mainHist is the Chat-mode chat on screen as it is now.
func (a *App) mainHist() []llm.Message { return a.convHist(a.mainConvID()) }

// MainHistory returns the page of older turns of the chat on screen that ends just before message index
// before. It doesn't change the open chat.
func (a *App) MainHistory(before, turns int) ChatPage {
	h := a.mainHist()
	if before > len(h) || before < 0 {
		before = len(h)
	}
	start := chatpage.Window(h, before, turns, chatpage.MaxMsgs)
	return ChatPage{ID: mainConv, Messages: h[start:before], Start: start, Total: len(h)}
}

// HistoryHit is one search result across the main conversation and the archived chats.
type HistoryHit struct {
	Conv    string `json:"conv"`
	Title   string `json:"title"`
	When    string `json:"when"`
	Index   int    `json:"index"`
	Role    string `json:"role"`
	Snippet string `json:"snippet"`
	Chat    int    `json:"chat"` // 0.28.0: the chat of the main conversation it is in
}

// SearchHistory finds words in Chat mode's chats (the one on screen first, then newest first) and then in the
// chats from before one mind. Chat is the chat a hit is in; Index is the message's index in that chat.
func (a *App) SearchHistory(q string) []HistoryHit {
	out := []HistoryHit{}
	if strings.TrimSpace(q) == "" {
		return out
	}
	mcState.Lock()
	m := a.mcLoad()
	type chat struct {
		g    int
		conv string
		at   int64
	}
	var cs []chat
	for _, c := range m.List {
		if !c.gone() {
			at := c.Last
			if c.G == m.Cur {
				at = 1 << 62
			}
			cs = append(cs, chat{c.G, c.Conv, at})
		}
	}
	mcState.Unlock()
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].at > cs[j].at })
	for _, c := range cs {
		if len(out) >= 60 {
			break
		}
		for _, h := range chatpage.Search(a.convHist(c.conv), q, 20) {
			out = append(out, HistoryHit{Conv: mainConv, Title: "Chat", Index: h.Index, Role: h.Role, Snippet: h.Snippet, Chat: c.g})
		}
	}
	for _, c := range a.allConvs() {
		if c.Project != "" || isMainChat(c.ID) || len(out) >= 80 {
			continue
		}
		for _, h := range chatpage.Search(c.Messages, q, 3) {
			out = append(out, HistoryHit{Conv: c.ID, Title: c.Title, When: c.Updated.Format("2 Jan 2006"), Index: h.Index, Role: h.Role, Snippet: h.Snippet})
		}
	}
	return out
}
