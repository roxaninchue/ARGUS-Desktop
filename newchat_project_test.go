package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// Finn, 15 Dec 2026: /new inside a project left the project for a blank Chat-mode chat that is never listed, and a
// project chat whose first turn was still running had no file yet, so both chats seemed to vanish. These guard it.

func mcFind(v ChatsView, conv string) (ChatEntry, bool) {
	for _, s := range v.Sections {
		for _, e := range s.Entries {
			if e.Conv == conv {
				return e, true
			}
		}
	}
	return ChatEntry{}, false
}

func projectApp(t *testing.T) (*App, string) {
	t.Helper()
	a := testApp(t)
	a.pv = &preview{}
	a.prefs.Folder = t.TempDir()
	a.newEnv()
	dir := t.TempDir()
	p, err := a.CreateProject(dir, "Argus-Desktop")
	if err != nil {
		t.Fatal(err)
	}
	a.OpenProject(p.ID)
	if a.prefs.Project != p.ID {
		t.Fatalf("project not open: %q", a.prefs.Project)
	}
	return a, p.ID
}

func TestNewChatInProjectStaysInProject(t *testing.T) {
	a, proj := projectApp(t)
	id := a.NewProjectChat()
	if id == "" || isMainChat(id) {
		t.Fatalf("/new in a project must make a project chat, got %q", id)
	}
	if a.prefs.Project != proj {
		t.Fatalf("/new left the project: %q", a.prefs.Project)
	}
	if _, err := os.Stat(filepath.Join(convDir(), id+".json")); err != nil {
		t.Fatalf("the new project chat is written at once: %v", err)
	}
	if c := readConvFile(id); c.Project != proj {
		t.Fatalf("new chat belongs to %q, want %q", c.Project, proj)
	}
	e, ok := mcFind(a.MainChats(""), id)
	if !ok || e.Kind != "project" || e.ProjID != proj || e.Title != mcNewTitle {
		t.Fatalf("an empty project chat is listed under its project right away: %+v %v", e, ok)
	}
	if again := a.NewProjectChat(); again != id {
		t.Fatalf("/new again reuses the empty chat, got %q want %q", again, id)
	}
	// Once it has words, /new makes another one, and the first stays listed.
	a.OpenConversation(id)
	a.mu.Lock()
	s := a.cur
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "get RSI done"})
	a.mu.Unlock()
	a.saveConv(s)
	next := a.NewProjectChat()
	if next == "" || next == id {
		t.Fatalf("a chat with words is not reused: %q", next)
	}
	v := a.MainChats("")
	if _, ok := mcFind(v, id); !ok {
		t.Fatal("the earlier project chat must stay reachable")
	}
	if _, ok := mcFind(v, next); !ok {
		t.Fatal("the new project chat must be listed")
	}
}

func TestNewProjectChatWithoutProjectIsChatMode(t *testing.T) {
	a := testApp(t)
	if id := a.NewProjectChat(); id != "" {
		t.Fatalf("no project open: Chat mode's New chat, got %q", id)
	}
	if a.prefs.Project != "" {
		t.Fatal("no project should open")
	}
}

func TestNewMainChatListedAtOnce(t *testing.T) {
	a := testApp(t)
	v := a.NewMainChat()
	found := false
	for _, s := range v.Sections {
		for _, e := range s.Entries {
			if e.Kind == "main" && e.Current && e.Title == mcNewTitle {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("the new chat on screen is listed as %q right away: %+v", mcNewTitle, v.Sections)
	}
}

func TestTurnSavesAtStart(t *testing.T) {
	a, proj := projectApp(t)
	s := &session{project: proj, started: true, folder: a.prefs.Folder,
		hist: []llm.Message{{Role: "user", Content: "get RSI done"}}}
	a.saveAtTurnStart(s, agents.Input{Kind: "user", Text: "get RSI done"})
	if s.id == "" {
		t.Fatal("the chat gets its id when its turn starts")
	}
	c := readConvFile(s.id)
	if c.Project != proj || len(c.Messages) != 1 {
		t.Fatalf("a running chat is on disk with its first line: %+v", c)
	}
	if e, ok := mcFind(a.MainChats(""), s.id); !ok || e.Kind != "project" {
		t.Fatalf("a chat whose first turn is still running is listed: %+v %v", e, ok)
	}
	r := &session{project: proj, started: true}
	a.saveAtTurnStart(r, agents.Input{Kind: "retry"})
	if r.id != "" {
		t.Fatal("a retry writes nothing at its start")
	}
	b := &session{project: proj, started: true, bg: &bgSink{}}
	a.saveAtTurnStart(b, agents.Input{Kind: "user"})
	if b.id != "" {
		t.Fatal("a background shadow is never written as the chat")
	}
}

// turn() must write the chat before the model runs; a refactor that drops the call brings the bug back.
func TestTurnCallsSaveAtTurnStart(t *testing.T) {
	b, err := os.ReadFile("bgagents.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	i := strings.Index(src, "func (a *App) turn(s *session, in agents.Input) {")
	if i < 0 {
		t.Fatal("turn() not found")
	}
	body := src[i:]
	if j := strings.Index(body[1:], "\nfunc "); j > 0 {
		body = body[:j+1]
	}
	save, run := strings.Index(body, "a.saveAtTurnStart(s, in)"), strings.Index(body, "a.bgTurn(")
	if save < 0 || run < 0 || save > run {
		t.Fatalf("turn() must call saveAtTurnStart before the turn runs (save at %d, bgTurn at %d)", save, run)
	}
}
