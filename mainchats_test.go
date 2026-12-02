package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// 0.30.1: chats are separate conversations. The model in memory: new, open, dots, delete + Undo.
func TestMainChatsModel(t *testing.T) {
	now := time.Date(2026, 12, 2, 11, 0, 0, 0, time.Local)
	m := &mainChats{V: 2, Cur: -1}
	g0 := m.newChat(now)
	g1 := m.newChat(now.Add(time.Minute))
	if g0 != 0 || g1 != 1 || m.Cur != 1 || m.List[0].Conv == m.List[1].Conv || !strings.HasPrefix(m.List[1].Conv, mainChatPre) {
		t.Fatalf("new chats: %+v", m)
	}
	if !m.open(0) || m.Cur != 0 {
		t.Fatal("any chat opens, older ones too")
	}
	m.replied(1, true, now.Add(2*time.Minute).UnixMilli())
	if !m.get(1).Unseen || !m.anyUnseen() || m.newest() != 1 {
		t.Fatal("a reply in a chat you aren't looking at leaves a dot")
	}
	m.open(1)
	if m.get(1).Unseen {
		t.Fatal("opening clears the dot")
	}
	d := m.delete(1, now.Add(3*time.Minute))
	if d == nil || !d.WasCur || m.Cur != 0 || d.Replacement != -1 {
		t.Fatalf("delete open chat moves to the newest left: %+v %+v", d, m)
	}
	m.restore(d, true)
	if m.Cur != 1 || m.get(1).gone() {
		t.Fatalf("undo: %+v", m)
	}
	m.delete(0, now)
	d = m.delete(1, now)
	if d.Replacement < 0 || m.Cur != d.Replacement || m.get(m.Cur).Conv == "" {
		t.Fatalf("deleting the last chat opens a new empty one: %+v", m)
	}
	m.restore(d, true)
	if m.get(d.Replacement) != nil || m.Cur != 1 {
		t.Fatalf("undo drops the blank replacement: %+v", m)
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
	mcCurConv.Store("")
}

// The old one conversation (main.json, 0.28 windows) is split into chats of their own, once.
func TestMainChatsSplitTheOldConversation(t *testing.T) {
	a := testApp(t)
	resetMC()
	t.Cleanup(resetMC)
	clock := time.Date(2026, 12, 2, 11, 0, 0, 0, time.Local)
	mcNow = func() time.Time { return clock }
	t.Cleanup(func() { mcNow = time.Now })
	old := Conv{ID: mainConv, Title: "Chat", Folder: "/home/finn", Updated: clock.Add(-time.Hour), ContextFrom: 5,
		Messages: mcMsgs("Plan my week in Lusaka", "Here is your week.", "Add a gym slot", "Added Tuesday 6 pm.", "Make a snake game", "Here it is.")}
	writeChat(t, old)
	legacy := mainChats{V: 1, Cur: 1, List: []mainChat{
		{G: 0, From: 0, Start: clock.Add(-3 * time.Hour).UnixMilli(), Last: clock.Add(-2 * time.Hour).UnixMilli(), Auto: "Week in Lusaka", AutoN: 2},
		{G: 1, From: 4, Start: clock.Add(-90 * time.Minute).UnixMilli(), Last: clock.Add(-time.Hour).UnixMilli(), Title: "Snake", Named: true},
		{G: 2, From: 6, Start: clock.Add(-time.Hour).UnixMilli()}, // a blank newest chat: nothing to keep
	}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(convDir(), mcFile), b, 0o600); err != nil {
		t.Fatal(err)
	}
	v := a.MainChats("")
	var titles []string
	for _, s := range v.Sections {
		for _, e := range s.Entries {
			if e.Kind != "main" {
				t.Fatalf("only Chat-mode chats here: %+v", e)
			}
			titles = append(titles, e.Title)
		}
	}
	if strings.Join(titles, "|") != "Snake|Week in Lusaka" {
		t.Fatalf("split list: %v", titles)
	}
	mcState.Lock()
	m := mcState.m
	if m.V != 2 || len(m.List) != 2 || m.Cur != 1 {
		mcState.Unlock()
		t.Fatalf("store: %+v", m)
	}
	c0, c1 := readConvFile(m.get(0).Conv), readConvFile(m.get(1).Conv)
	mcState.Unlock()
	if len(c0.Messages) != 4 || c0.Messages[0].Content != "Plan my week in Lusaka" || c0.Title != "Week in Lusaka" || c0.TitleSource != titleAuto || c0.ContextFrom != 0 || c0.Folder != "/home/finn" {
		t.Fatalf("first chat: %+v", c0)
	}
	if len(c1.Messages) != 2 || c1.Messages[0].Content != "Make a snake game" || c1.Title != "Snake" || c1.TitleSource != titleManual || c1.ContextFrom != 1 {
		t.Fatalf("second chat (its /clear point moves with it): %+v", c1)
	}
	if _, err := os.Stat(filepath.Join(convDir(), mainConv+".json")); err == nil {
		t.Fatal("main.json is put aside")
	}
	if _, err := os.Stat(filepath.Join(convDir(), mcLegacyMain)); err != nil {
		t.Fatal("…and kept")
	}
	for _, c := range a.allConvs() {
		if c.ID == mainConv {
			t.Fatal("the old conversation is never read as a chat again")
		}
	}
	// Once only: a second load splits nothing again.
	resetMC()
	if v2 := a.MainChats(""); len(v2.Sections) != len(v.Sections) {
		t.Fatalf("second load: %+v", v2)
	}
	if len(a.ArchivedConversations()) != 0 {
		t.Fatal("Chat-mode chats are not archived chats")
	}
}

// Each chat has its own context: the model reads only the chat it is in, and an older chat can be picked up again.
func TestMainChatsEachHasItsOwnContext(t *testing.T) {
	pureChat = true
	t.Cleanup(func() { pureChat = false })
	a := testApp(t)
	resetMC()
	t.Cleanup(resetMC)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	var sent [][]llm.Message
	oldC := completeTurn
	completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
		sent = append(sent, msgs)
		return &llm.Result{Text: "ok " + msgs[len(msgs)-1].Content, Finish: "stop"}, nil
	}
	t.Cleanup(func() { completeTurn = oldC })
	say := func(text string) {
		t.Helper()
		s := a.screen()
		a.mu.Lock()
		a.nameSession(s)
		s.hist = append(s.hist, llm.Message{Role: "user", Content: text})
		a.mu.Unlock()
		a.run(context.Background(), s)
		a.saveConv(s)
		a.mcAfterTurn(s.id)
	}
	a.OpenMainPage(0)
	say("pizza dough recipe")
	first := a.curID()
	if !strings.HasPrefix(first, mainChatPre) {
		t.Fatalf("a Chat-mode chat has its own id: %q", first)
	}
	a.NewMainChat()
	second := a.curID()
	if second == first || !strings.HasPrefix(second, mainChatPre) {
		t.Fatalf("✎ makes a new chat: %q %q", first, second)
	}
	say("build a model rocket")
	last := sent[len(sent)-1]
	for _, m := range last {
		if strings.Contains(m.Content, "pizza") {
			t.Fatalf("the new chat's model saw the other chat: %+v", last)
		}
	}
	// Back to the first chat: it takes messages, and only its own turns go to the model.
	var g int
	mcState.Lock()
	g = mcState.m.byConv(first).G
	mcState.Unlock()
	pg := a.OpenMainChat(g)
	if pg.ReadOnly || len(pg.Messages) != 2 || a.curID() != first {
		t.Fatalf("older chat: %+v", pg)
	}
	say("make it thinner")
	last = sent[len(sent)-1]
	all := ""
	for _, m := range last {
		all += m.Content + "\n"
	}
	if !strings.Contains(all, "pizza dough recipe") || !strings.Contains(all, "make it thinner") || strings.Contains(all, "rocket") {
		t.Fatalf("first chat's context: %s", all)
	}
	if n := len(readConvFile(first).Messages); n != 4 {
		t.Fatalf("first chat saved %d messages", n)
	}
	if n := len(readConvFile(second).Messages); n != 2 {
		t.Fatalf("second chat untouched: %d", n)
	}
	// Search finds words in either chat and says which.
	hits := a.SearchHistory("rocket")
	if len(hits) == 0 || hits[0].Chat != a.MainChats("").Sections[0].Entries[0].G && hits[0].Chat == g {
		t.Fatalf("search: %+v", hits)
	}
	// Copy and rename are per chat.
	if txt := a.CopyMainChat(g); !strings.Contains(txt, "You: pizza dough recipe") || strings.Contains(txt, "rocket") {
		t.Fatalf("copy: %s", txt)
	}
	a.RenameMainChat(g, "Pizza")
	if readConvFile(first).Title != "Pizza" {
		t.Fatal("rename")
	}
	// Delete with Undo, then for real: the file goes.
	v := a.DeleteMainChat(g)
	if v.Deleted != g || a.curID() == first {
		t.Fatalf("delete: %+v", v)
	}
	if v = a.RestoreMainChat(); v.Note != "Chat restored" || a.curID() != first {
		t.Fatalf("undo: %+v cur %s", v, a.curID())
	}
	a.DeleteMainChat(g)
	mcState.Lock()
	a.mcFinishUndo(mcState.m, true)
	mcState.Unlock()
	if _, err := os.Stat(filepath.Join(convDir(), first+".json")); err == nil {
		t.Fatal("purged chat's file is gone")
	}
}

// A blank chat on screen stays put on ✎; a new blank session never takes a chat that has messages.
func TestMainChatsNewStaysOnBlankAndNeverReusesAFullChat(t *testing.T) {
	a := testApp(t)
	resetMC()
	t.Cleanup(resetMC)
	a.OpenMainPage(0)
	id := a.mainConvID()
	a.NewMainChat()
	if a.mainConvID() != id {
		t.Fatal("✎ on an empty chat stays on it")
	}
	writeChat(t, Conv{ID: id, Updated: time.Now(), Messages: mcMsgs("hi", "hello")})
	s := &session{}
	a.mu.Lock()
	a.nameSession(s)
	a.mu.Unlock()
	if s.id == id || !strings.HasPrefix(s.id, mainChatPre) {
		t.Fatalf("a blank session took a chat with messages: %q", s.id)
	}
}
