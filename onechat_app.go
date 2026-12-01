package main

// v0.19 one infinite chat (like Argus Mobile): the Chat tab is the one main conversation, opened on its
// last turns; older turns page in as the user scrolls up, then the archived chats from before one mind,
// newest first. Only the UI side changes: OpenMainPage still opens the whole conversation for the model
// (OpenConversation), it just sends the UI the tail. Nothing in ~/.argus is moved or deleted.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/chatpage"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// ChatPage is one page of the main conversation: Messages are msgs[Start:Start+len(Messages)].
type ChatPage struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Folder      string        `json:"folder"`
	Messages    []llm.Message `json:"messages"`
	Start       int           `json:"start"`
	Total       int           `json:"total"`
	Agents      []agents.View `json:"agents,omitempty"`
	Running     bool          `json:"running,omitempty"`
	ContextFrom int           `json:"context_from,omitempty"`
	// 0.28.0 multiple chats (mainchats.go): the chat on screen, where its window opens, and whether it is
	// an older, read-only one.
	Chat      int    `json:"chat"`
	ChatFrom  int    `json:"chat_from"`
	ChatTitle string `json:"chat_title,omitempty"`
	ReadOnly  bool   `json:"read_only,omitempty"`
}

// OpenMainPage opens the main conversation (it becomes the current chat, as OpenMain did) and returns
// its last turns (chatpage.Turns when turns <= 0).
func (a *App) OpenMainPage(turns int) ChatPage {
	c := a.OpenConversation(mainConv)
	start, end, info := a.mcPage(c.Messages, turns) // 0.28.0: only the chat on screen
	ctx := 0
	a.mu.Lock()
	if a.cur != nil && a.cur.id == mainConv {
		ctx = a.cur.ctxFrom
	}
	a.mu.Unlock()
	running := c.Running && !info.ReadOnly
	return ChatPage{ID: mainConv, Title: c.Title, Folder: c.Folder, Messages: c.Messages[start:end], Start: start, Total: end,
		Agents: c.Agents, Running: running, ContextFrom: ctx, Chat: info.Chat, ChatFrom: info.ChatFrom, ChatTitle: info.ChatTitle, ReadOnly: info.ReadOnly}
}

// mainHist is the main conversation as it is now: the live session's history when it is open or
// running, else the saved file.
func (a *App) mainHist() []llm.Message {
	a.mu.Lock()
	if s := a.live[mainConv]; s != nil {
		h := append([]llm.Message(nil), s.hist...)
		a.mu.Unlock()
		return h
	}
	if a.cur != nil && a.cur.id == mainConv {
		h := append([]llm.Message(nil), a.cur.hist...)
		a.mu.Unlock()
		return h
	}
	a.mu.Unlock()
	var c Conv
	if b, err := os.ReadFile(filepath.Join(convDir(), mainConv+".json")); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	return c.Messages
}

// MainHistory returns the page of older turns that ends just before message index before. It doesn't
// change the open chat.
func (a *App) MainHistory(before, turns int) ChatPage {
	h := a.mainHist()
	if before > len(h) || before < 0 {
		before = len(h)
	}
	start := chatpage.Window(h, before, turns, chatpage.MaxMsgs)
	// 0.28.0: older turns stop where the chat that holds them begins.
	if before > 0 {
		mcState.Lock()
		m := a.mcLoad(len(h))
		// before is where the page on screen starts, inside the chat on screen: nothing older than its start
		from, _, _ := m.window(m.chatOf(before), len(h))
		mcState.Unlock()
		if start < from {
			start = from
		}
		if before < start {
			before = start
		}
	}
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

// SearchHistory finds words in the one conversation (newest first) and then in the archived chats.
func (a *App) SearchHistory(q string) []HistoryHit {
	out := []HistoryHit{}
	if strings.TrimSpace(q) == "" {
		return out
	}
	mh := a.mainHist()
	mcState.Lock()
	m := a.mcLoad(len(mh))
	for _, h := range chatpage.Search(mh, q, 60) {
		if m.hidden(h.Index) { // 0.28.0: a deleted chat's words don't come back in search
			continue
		}
		out = append(out, HistoryHit{Conv: mainConv, Title: "Chat", Index: h.Index, Role: h.Role, Snippet: h.Snippet, Chat: m.chatOf(h.Index)})
	}
	mcState.Unlock()
	for _, c := range a.allConvs() {
		if c.Project != "" || c.ID == mainConv || len(out) >= 80 {
			continue
		}
		for _, h := range chatpage.Search(c.Messages, q, 3) {
			out = append(out, HistoryHit{Conv: c.ID, Title: c.Title, When: c.Updated.Format("2 Jan 2006"), Index: h.Index, Role: h.Role, Snippet: h.Snippet})
		}
	}
	return out
}
