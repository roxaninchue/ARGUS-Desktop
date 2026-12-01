package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The model, as mobile's ManagerChatsTest / ChatDrawerTest pin it.
func TestMainChatsModel(t *testing.T) {
	m := mcFresh(1000)
	if m.live() != 0 || m.readOnly() {
		t.Fatal("fresh: one live chat on screen")
	}
	if g := m.newChat(2000, 0, true); g != -1 || len(m.List) != 1 {
		t.Fatal("a blank newest chat stays put")
	}
	if g := m.newChat(2000, 6, false); g != 1 || m.Cur != 1 || m.List[1].From != 6 {
		t.Fatalf("new chat: %+v", m)
	}
	m.newChat(3000, 10, false) // chat 2 from 10
	if m.chatOf(0) != 0 || m.chatOf(5) != 0 || m.chatOf(6) != 1 || m.chatOf(12) != 2 {
		t.Fatal("chatOf windows")
	}
	if f, e, _ := m.window(1, 14); f != 6 || e != 10 {
		t.Fatal("window", f, e)
	}
	if f, e, _ := m.window(2, 14); f != 10 || e != 14 {
		t.Fatal("newest window runs to the end", f, e)
	}
	m.open(0)
	if !m.readOnly() || m.live() != 2 {
		t.Fatal("an older chat is read-only")
	}
	m.replied(2, true, 4000)
	if !m.get(2).Unseen || !m.anyUnseen() {
		t.Fatal("a reply in the newest chat while you look at an older one leaves a dot")
	}
	m.open(2)
	if m.get(2).Unseen {
		t.Fatal("opening clears the dot")
	}
	m.rename(1, "  Trip   to Lusaka  ")
	if c := m.get(1); c.Title != "Trip to Lusaka" || !c.Named {
		t.Fatal("rename", c)
	}
	m.rename(1, "")
	if m.get(1).Named {
		t.Fatal("a blank name goes back to automatic")
	}

	// Delete the newest (open) chat: a new empty one replaces it; Undo with it still blank takes it away.
	d := m.delete(2, 5000, 14)
	if d == nil || !d.WasLive || d.Replacement != 3 || m.Cur != 3 || m.List[3].From != 14 {
		t.Fatalf("delete newest: %+v %+v", d, m)
	}
	if !m.hidden(12) || m.hidden(7) {
		t.Fatal("a deleted chat's messages are hidden")
	}
	m.restore(d, true)
	if m.get(3) != nil || m.Cur != 2 || m.get(2).gone() {
		t.Fatalf("undo: %+v", m)
	}
	// Delete an older one, then the window closes: purged, its window stays.
	d = m.delete(1, 6000, 14)
	m.purge(d.G)
	if !m.get(1).Purged || m.get(1).From != 6 || m.chatOf(8) != 1 || m.Cur != 2 {
		t.Fatal("purge keeps the window")
	}
	// repair: an interrupted delete finishes; Cur is valid.
	m.get(0).Del = 7000
	m.Cur = 0
	m.repair(14, 8000)
	if !m.get(0).Purged || m.Cur != 2 {
		t.Fatalf("repair: %+v", m)
	}
}

func TestMainChatsWords(t *testing.T) {
	if got := mcClean("## Plan **my** week\n```go\nx := 1\n```"); got != "Plan my week" {
		t.Fatalf("clean %q", got)
	}
	long := mcClean(strings.Repeat("lamp ", 30))
	if !strings.HasSuffix(long, "…") || len([]rune(long)) > 61 {
		t.Fatalf("cut at a word: %q", long)
	}
	now := time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		now.Add(-time.Hour):                            "Today",
		now.Add(-20 * time.Hour):                       "Yesterday",
		now.AddDate(0, 0, -5):                          "Previous 7 days",
		now.AddDate(0, 0, -30):                         "Older",
		time.Date(2026, 12, 1, 0, 0, 0, 0, time.Local): "Today",
	} {
		if g := mcGroup(at.UnixMilli(), now); g != want {
			t.Fatalf("%v: %s, want %s", at, g, want)
		}
	}
	e, ok := mcMatch(ChatEntry{Title: "Pizza night"}, []string{"x"}, "pizza")
	if !ok || e.Snippet != "" {
		t.Fatal("a title match has no snippet")
	}
	e, ok = mcMatch(ChatEntry{Title: "Dinner"}, []string{"We could book the place on Cairo Road with the wood oven for Friday"}, "wood oven")
	if !ok || !strings.HasPrefix(e.Snippet, "…") || !strings.Contains(e.Snippet, "wood oven for Friday") {
		t.Fatalf("snippet %q", e.Snippet)
	}
	if _, ok = mcMatch(ChatEntry{Title: "Dinner"}, []string{"nothing"}, "zebra"); ok {
		t.Fatal("no match")
	}
	// mobile titleDue: first exchange, +2, every 3 while young, then every 5.
	ex := func(n int) []llm.Message {
		var h []llm.Message
		for i := 0; i < n; i++ {
			h = append(h, llm.Message{Role: "user", Content: "q"}, llm.Message{Role: "assistant", Content: "a"})
		}
		return h
	}
	if !mcTitleDue(titleMeta{}, ex(1)) || mcTitleDue(titleMeta{}, ex(1)[:1]) {
		t.Fatal("named after the first full exchange")
	}
	if mcTitleDue(titleMeta{Source: titleAuto, Turns: 1}, ex(2)) || !mcTitleDue(titleMeta{Source: titleAuto, Turns: 1}, ex(3)) {
		t.Fatal("then after 2 more")
	}
	if mcTitleDue(titleMeta{Source: titleAuto, Turns: 3}, ex(5)) || !mcTitleDue(titleMeta{Source: titleAuto, Turns: 3}, ex(6)) {
		t.Fatal("every 3 while young")
	}
	if !mcTitleDue(titleMeta{Source: titleAuto, Turns: 10}, ex(15)) || mcTitleDue(titleMeta{Source: titleAuto, Turns: 10}, ex(14)) {
		t.Fatal("every 5 after")
	}
}

func mcMsgs(pairs ...string) []llm.Message {
	var h []llm.Message
	for i, p := range pairs {
		r := "user"
		if i%2 == 1 {
			r = "assistant"
		}
		h = append(h, llm.Message{Role: r, Content: p})
	}
	return h
}

func resetMC() {
	mcState.Lock()
	mcState.m, mcState.path, mcState.deleted = nil, "", nil
	mcState.Unlock()
}

// The app side: the existing conversation is the first chat; ✎ starts a new one with a fresh context; Chat
// shows only the chat on screen; an older chat is read-only and a send goes to the newest; delete + Undo;
// search and the list.
func TestMainChatsInTheApp(t *testing.T) {
	a := testApp(t)
	resetMC()
	t.Cleanup(resetMC)
	clock := time.Date(2026, 12, 1, 15, 0, 0, 0, time.Local)
	mcNow = func() time.Time { return clock }
	t.Cleanup(func() { mcNow = time.Now })
	old := Conv{ID: mainConv, Title: "Chat", Updated: clock.AddDate(0, 0, -3),
		Messages: mcMsgs("Plan my week in Lusaka", "Here is your week.", "Add a gym slot", "Added Tuesday 6 pm.")}
	b, _ := json.Marshal(old)
	if err := os.WriteFile(filepath.Join(convDir(), mainConv+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	// a project chat and a chat from before one mind join the list
	writeChat(t, Conv{ID: "20260101-old", Title: "Old pizza chat", Updated: clock.AddDate(0, -1, 0), Messages: mcMsgs("Best pizza?", "Try the wood oven place.")})

	v := a.MainChats("")
	if len(v.Sections) != 2 || v.Sections[0].Name != "Previous 7 days" || v.Sections[0].Entries[0].Title != "Plan my week in Lusaka" || !v.Sections[0].Entries[0].Current {
		t.Fatalf("migrated list: %+v", v)
	}
	if v.Sections[1].Entries[0].Kind != "archived" || v.Sections[1].Entries[0].Title != "Old pizza chat" {
		t.Fatalf("archived chat listed: %+v", v.Sections[1])
	}
	if _, err := os.Stat(filepath.Join(convDir(), mcFile)); err != nil {
		t.Fatal("store saved")
	}
	for _, c := range a.allConvs() {
		if c.ID == "" {
			t.Fatal(".main_chats read as a chat")
		}
	}

	pg := a.OpenMainPage(0)
	if len(pg.Messages) != 4 || pg.Chat != 0 || pg.ReadOnly {
		t.Fatalf("first chat page: %+v", pg)
	}

	// ✎ New chat
	clock = clock.Add(time.Minute)
	v = a.NewMainChat()
	if v.Cur != 1 || v.Live != 1 || v.ReadOnly {
		t.Fatalf("new chat: %+v", v)
	}
	if a.mainCtxFrom() != 4 {
		t.Fatal("a new chat starts a fresh context at its first message, got", a.mainCtxFrom())
	}
	pg = a.OpenMainPage(0)
	if len(pg.Messages) != 0 || pg.ChatFrom != 4 {
		t.Fatalf("a new chat opens empty: %+v", pg)
	}
	if v = a.NewMainChat(); v.Cur != 1 || len(mcState.m.List) != 2 {
		t.Fatal("✎ on an empty chat stays put")
	}
	// a turn in the new chat
	a.mu.Lock()
	a.cur.hist = append(a.cur.hist, mcMsgs("Find a pizza place for Friday", "Go to the wood oven place on Cairo Road.")...)
	hist := append([]llm.Message(nil), a.cur.hist...)
	s := a.cur
	a.mu.Unlock()
	a.saveConv(s)
	a.mcAfterTurn(hist)
	pg = a.OpenMainPage(0)
	if len(pg.Messages) != 2 || pg.Messages[0].Content != "Find a pizza place for Friday" {
		t.Fatalf("Chat shows only the chat on screen: %+v", pg.Messages)
	}
	if h := a.MainHistory(pg.Start, 12); len(h.Messages) != 0 {
		t.Fatal("older turns stop at the chat's start")
	}
	v = a.MainChats("")
	if v.Sections[0].Name != "Today" || v.Sections[0].Entries[0].G != 1 {
		t.Fatalf("newest first under Today: %+v", v.Sections)
	}

	// an older chat opens read-only; a send from it goes to the newest
	pg = a.OpenMainChat(0)
	if !pg.ReadOnly || len(pg.Messages) != 4 {
		t.Fatalf("older chat: %+v", pg)
	}
	if !a.mcBeforeSend() || a.MainChats("").ReadOnly {
		t.Fatal("a send from an older chat moves to the newest")
	}

	// search finds words with a snippet, and a hit in Chat names its chat
	v = a.MainChats("cairo")
	if len(v.Sections) != 1 || v.Sections[0].Entries[0].G != 1 || !strings.Contains(v.Sections[0].Entries[0].Snippet, "Cairo Road") {
		t.Fatalf("search: %+v", v)
	}
	if v = a.MainChats("zebra"); v.Empty != mcNoMatch {
		t.Fatal("no match line")
	}
	hits := a.SearchHistory("gym slot")
	if len(hits) == 0 || hits[0].Chat != 0 {
		t.Fatalf("history hit names its chat: %+v", hits)
	}

	// rename, copy
	a.RenameMainChat(0, "My week")
	if a.MainChats("").Sections[1].Entries[0].Title != "My week" {
		t.Fatal("renamed")
	}
	if cp := a.CopyMainChat(1); !strings.HasPrefix(cp, "You: Find a pizza place") || !strings.Contains(cp, ": Go to the wood oven") {
		t.Fatalf("copy %q", cp)
	}

	// delete the newest: a new empty chat with a fresh context; Undo brings it back with its context
	v = a.DeleteMainChat(1)
	if v.Deleted != 1 || v.Cur != 2 || a.mainCtxFrom() != 6 {
		t.Fatalf("delete newest: %+v ctx %d", v, a.mainCtxFrom())
	}
	if hits := a.SearchHistory("Cairo"); len(hits) != 0 {
		t.Fatal("a deleted chat's words are out of search")
	}
	v = a.RestoreMainChat()
	if v.Cur != 1 || v.Live != 1 || v.Deleted != -1 || v.Note != "Chat restored" || a.mainCtxFrom() != 4 {
		t.Fatalf("undo: %+v ctx %d", v, a.mainCtxFrom())
	}
	// delete an older chat; the Undo window closing purges it, and that survives a reload
	a.DeleteMainChat(0)
	mcState.Lock()
	a.mcFinishUndo(mcState.m, true)
	mcState.Unlock()
	resetMC()
	v = a.MainChats("")
	for _, s := range v.Sections {
		for _, e := range s.Entries {
			if e.Kind == "main" && e.G == 0 {
				t.Fatal("a purged chat stays gone")
			}
		}
	}
	if v.Cur != 1 {
		t.Fatal("reload keeps the chat on screen", v.Cur)
	}
}
