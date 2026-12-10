package main

// Chat titles from the dominant theme of the conversation, not its first prompt.
// After the first full exchange, and again when the chat moves on (every 4 user turns,
// or sooner when a long new message lands, a turn ran 12+ tools, or the title is only a greeting), a tiny call on the cheapest healthy model
// names the chat in at most 6 words. It never blocks a turn and fails silently.
// Chats the user renamed by hand (title_source "manual") are never retitled.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	titleAuto    = "auto"
	titleManual  = "manual"
	retitleEvery = 4 // user turns between re-evaluations
)

type titleMeta struct {
	Title  string
	Source string // "", auto, manual
	Turns  int    // user turns when it was last evaluated
}

var titles = struct {
	sync.Mutex
	m        map[string]titleMeta
	inflight map[string]bool
}{m: map[string]titleMeta{}, inflight: map[string]bool{}}

// convWriteMu serialises writes of chat files (saveConv and title patches).
var convWriteMu sync.Mutex

// writeConvAtomic writes a chat file whole or not at all (a temp file, then a rename): os.WriteFile truncates
// first, so a crash or power cut in the middle of saving a long chat left it empty or cut off. Call with
// convWriteMu held.
func writeConvAtomic(p string, b []byte) error {
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func getTitle(id string) (titleMeta, bool) {
	titles.Lock()
	defer titles.Unlock()
	m, ok := titles.m[id]
	return m, ok
}

func setTitle(id string, m titleMeta) {
	titles.Lock()
	titles.m[id] = m
	titles.Unlock()
}

// rememberTitle loads a saved chat's title state.
func rememberTitle(c Conv) {
	if c.ID == "" || c.TitleSource == "" {
		return
	}
	setTitle(c.ID, titleMeta{Title: c.Title, Source: c.TitleSource, Turns: c.TitleTurns})
}

// promptTitle is the old fallback: the first line of the first prompt.
func promptTitle(h []llm.Message) string {
	for _, m := range h {
		if m.Role == "user" {
			t := strings.TrimSpace(strings.SplitN(stripAttached(m.Content), "\n", 2)[0])
			t = strings.TrimPrefix(t, "[Design edit] ")
			if len(t) > 60 {
				t = t[:60] + "…"
			}
			if t != "" {
				return t
			}
		}
	}
	return "New chat"
}

func (a *App) autoTitlesOn() bool { return a.prefs.AutoTitles == nil || *a.prefs.AutoTitles }

// SetAutoTitles turns AI chat titles on or off (Settings › Behaviour).
func (a *App) SetAutoTitles(on bool) { a.prefs.AutoTitles = &on; a.savePrefs() }

// RenameConversation sets a title by hand; Argus won't retitle it again.
// An empty title hands the chat back to automatic titles.
func (a *App) RenameConversation(id, title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if len([]rune(title)) > 80 {
		title = string([]rune(title)[:80])
	}
	m := titleMeta{Title: title, Source: titleManual}
	if title == "" {
		m = titleMeta{}
	}
	setTitle(id, m)
	return patchConvTitle(id, m)
}

// patchConvTitle rewrites only the title fields of a saved chat (keeps its date).
func patchConvTitle(id string, m titleMeta) string {
	convWriteMu.Lock()
	defer convWriteMu.Unlock()
	p := filepath.Join(convDir(), id+".json")
	b, err := os.ReadFile(p)
	if err != nil {
		return m.Title
	}
	var c Conv
	if json.Unmarshal(b, &c) != nil {
		return m.Title
	}
	c.Title, c.TitleSource, c.TitleTurns = m.Title, m.Source, m.Turns
	if c.Title == "" {
		c.Title = promptTitle(c.Messages)
	}
	if out, err := json.Marshal(c); err == nil {
		_ = writeConvAtomic(p, out)
	}
	return c.Title
}

func userTurns(h []llm.Message) (n int, last string) {
	for _, m := range h {
		if m.Role == "user" && !isAgentResult(m) {
			n++
			last = stripAttached(m.Content)
		}
	}
	return
}

// needsTitle decides whether this point in the chat is worth a title call.
func needsTitle(m titleMeta, h []llm.Message) bool {
	if m.Source == titleManual || len(h) == 0 {
		return false
	}
	end := h[len(h)-1]
	if end.Role != "assistant" || strings.TrimSpace(end.Content) == "" {
		return false // only after a full exchange
	}
	n, last := userTurns(h)
	if n == 0 {
		return false
	}
	if m.Source != titleAuto {
		return true
	}
	since := n - m.Turns
	if since >= 1 && (vagueTitle(m.Title) || toolsSince(h, m.Turns) >= retitleWork) {
		// Unreleased (the owner, 7 Dec 2026: "Chats should be named appropriately as the chat goes on"): a chat that
		// opened with "hello there" kept "Hello There" through a whole Tmaily build. A greeting title is looked at
		// again after every turn, and a turn that did a lot of work is looked at even before 4 turns have passed.
		return true
	}
	return since >= retitleEvery || (since >= 2 && len(last) > 600)
}

// retitleWork is how many tool calls since the last look count as the chat having moved on.
const retitleWork = 12

// titleFiller are the words of a title that names no subject: a greeting, small talk, a test message.
var titleFiller = map[string]bool{
	"hello": true, "hi": true, "hey": true, "there": true, "greeting": true, "greetings": true, "initial": true,
	"friendly": true, "casual": true, "quick": true, "simple": true, "first": true, "introduction": true,
	"intro": true, "welcome": true, "small": true, "talk": true, "check": true, "check-in": true, "checking": true,
	"in": true, "test": true, "testing": true, "message": true, "chat": true, "conversation": true, "new": true,
	"start": true, "starting": true, "good": true, "morning": true, "afternoon": true, "evening": true, "day": true,
	"how": true, "are": true, "you": true, "whats": true, "what's": true, "up": true, "sup": true, "yo": true,
	"and": true, "a": true, "the": true, "help": true, "request": true, "question": true, "general": true,
	"assistance": true, "user": true, "exchange": true, "opening": true, "hello!": true, "hi!": true, "ping": true,
	"thanks": true, "thank": true, "ok": true, "okay": true, "untitled": true,
}

// vagueTitle is whether a title names no subject ("Hello There", "Initial Greeting", "hi!", "Friendly Greeting").
func vagueTitle(t string) bool {
	w := strings.Fields(strings.ToLower(t))
	if len(w) == 0 {
		return true
	}
	for _, x := range w {
		if !titleFiller[strings.Trim(x, ".,!?:;'’\"")] {
			return false
		}
	}
	return true
}

// toolsSince counts tool results after the turns-th user message.
func toolsSince(h []llm.Message, turns int) int {
	n, tools := 0, 0
	for _, m := range h {
		switch {
		case m.Role == "user" && !isAgentResult(m):
			n++
		case m.Role == "tool" && n > turns:
			tools++
		}
	}
	return tools
}

// maybeRetitle runs after a turn is saved. It returns at once; the call is in the background.
func (a *App) maybeRetitle(id string, hist []llm.Message) {
	if id == "" || !a.autoTitlesOn() || a.ctx == nil {
		return
	}
	m, _ := getTitle(id)
	if !needsTitle(m, hist) {
		return
	}
	titles.Lock()
	if titles.inflight[id] {
		titles.Unlock()
		return
	}
	titles.inflight[id] = true
	titles.Unlock()
	go func() {
		defer func() {
			recover()
			titles.Lock()
			delete(titles.inflight, id)
			titles.Unlock()
		}()
		cur := m.Title
		if cur == "" {
			cur = promptTitle(hist)
		}
		out, err := llm.Quick(a.ctx, a.cfg, titlePrompt(hist, cur), 20*time.Second)
		if err != nil {
			return
		}
		t := cleanTitle(out)
		if t == "" {
			return
		}
		n, _ := userTurns(hist)
		if now, _ := getTitle(id); now.Source == titleManual {
			return // renamed by hand while we were asking
		}
		nm := titleMeta{Title: t, Source: titleAuto, Turns: n}
		setTitle(id, nm)
		patchConvTitle(id, nm)
		if t != cur || m.Source != titleAuto {
			wr.EventsEmit(a.ctx, "title", map[string]string{"id": id, "title": t, "source": titleAuto})
		}
	}()
}

// titlePrompt is short on purpose: the last messages, each trimmed, no tool output.
func titlePrompt(h []llm.Message, current string) []llm.Message {
	// Unreleased: at most 6 of each side, so a long build turn's many short narrations can't push out what the user
	// asked for.
	const perSide, each, total = 6, 400, 3200
	var lines []string
	size, users, bots := 0, 0, 0
	for i := len(h) - 1; i >= 0 && (users < perSide || bots < perSide); i-- {
		m := h[i]
		if (m.Role != "user" && m.Role != "assistant") || strings.TrimSpace(m.Content) == "" || isAgentResult(m) {
			continue
		}
		if m.Role == "user" {
			if users >= perSide {
				continue
			}
			users++
		} else {
			if bots >= perSide {
				continue
			}
			bots++
		}
		t := strings.Join(strings.Fields(strings.TrimPrefix(stripAttached(m.Content), "[Design edit] ")), " ")
		if len(t) > each {
			t = t[:each] + "…"
		}
		who := "User"
		if m.Role == "assistant" {
			who = "Assistant"
		}
		l := who + ": " + t
		if size+len(l) > total && len(lines) > 0 {
			break
		}
		size += len(l)
		lines = append([]string{l}, lines...)
	}
	sys := "You name chat conversations for a sidebar. Reply with ONLY a title of 2 to 6 words, in Title Case, " +
		"naming the dominant theme of the whole conversation (what most of it is about), not just the first message. " +
		"No quotes, no emoji, no trailing punctuation, no words like Chat or Conversation. " +
		"If the current title still fits the dominant theme, reply with it unchanged. " +
		"A greeting or small talk is not a theme: name the task or topic the conversation has turned to. " +
		"If there is still no topic at all (only greetings), reply with: New chat"
	user := "Current title: " + current + "\n\nConversation (latest last):\n" + strings.Join(lines, "\n")
	return []llm.Message{{Role: "system", Content: sys}, {Role: "user", Content: user}}
}

// cleanTitle turns a model reply into a sidebar title: one line, no quotes, emoji or
// markdown, at most 6 words and 60 characters. "" when nothing usable is left.
func cleanTitle(s string) string {
	s = strings.TrimSpace(s)
	// Thinking models sometimes leak <think>…</think>.
	if i := strings.LastIndex(s, "</think>"); i >= 0 {
		s = s[i+len("</think>"):]
	}
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			s = l
			break
		}
	}
	low := strings.ToLower(s)
	for _, p := range []string{"title:", "new title:", "current title:"} {
		if strings.HasPrefix(low, p) {
			s = strings.TrimSpace(s[len(p):])
			low = strings.ToLower(s)
		}
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ':
			b.WriteRune(r)
		case strings.ContainsRune("-&+/.,:'’#@", r):
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteRune(' ')
		}
	}
	w := strings.Fields(b.String())
	if len(w) > 6 {
		w = w[:6]
	}
	s = strings.Join(w, " ")
	s = strings.Trim(s, " .,:;-'’")
	if r := []rune(s); len(r) > 60 {
		s = strings.TrimSpace(string(r[:60]))
	}
	if strings.EqualFold(s, "new chat") {
		return ""
	}
	return s
}
