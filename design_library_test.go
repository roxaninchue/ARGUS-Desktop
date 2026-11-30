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

func dlWrite(t *testing.T, p, s string) string {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A design is filed under its own entry wherever it was written, the chat on screen is
// told which design to open, and a design's chat keeps working on its own design.
func TestDesignLibraryTurns(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	_ = os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ARGUS_HOME", filepath.Join(home, ".argus"))
	dlib.Lock()
	dlib.loaded, dlib.Items, dlib.Migrated = false, nil, true
	dlib.Unlock()

	var events []map[string]any
	old := eventTap
	eventTap = func(ev string, d any) {
		if ev == "design" {
			events = append(events, d.(map[string]any))
		}
	}
	defer func() { eventTap = old }()

	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.prefs.Folder = home
	a.pv.load(home)
	chat := &session{id: "main", folder: home, started: true, hist: []llm.Message{
		{Role: "user", Content: "make a summer poster"}, {Role: "assistant", Content: "Done."}}}
	a.cur = chat

	// A scratch design from the main chat: new entry named by its <title>, chat seeded.
	p1 := dlWrite(t, filepath.Join(designsDir(), "summer-poster", "index.html"), "<title>Summer Poster</title>")
	a.recordDesignTurn(chat, []string{p1}, nil, "make a summer poster")
	all := libAll()
	if len(all) != 1 || all[0].Name != "Summer Poster" || all[0].Path != "index.html" {
		t.Fatalf("entry: %+v", all)
	}
	e1 := all[0]
	if len(events) != 1 || events[0]["id"] != e1.ID || events[0]["created"] != true {
		t.Fatalf("event: %+v", events)
	}
	var c Conv
	b, _ := os.ReadFile(filepath.Join(convDir(), e1.conv()+".json"))
	_ = json.Unmarshal(b, &c)
	if len(c.Messages) != 2 {
		t.Fatalf("seeded chat: %+v", c)
	}

	// A loose page on the Desktop (outside the chat's folder) is a design too.
	p2 := dlWrite(t, filepath.Join(home, "Desktop", "flyer.html"), "<p>flyer</p>")
	a.recordDesignTurn(chat, []string{p2}, nil, "make a flyer")
	if len(libAll()) != 2 || events[len(events)-1]["name"] != "Flyer" {
		t.Fatalf("flyer: %+v %+v", libAll(), events)
	}

	// The design's own chat: its CSS and page changes stay in that design.
	ds := &session{id: e1.conv(), folder: e1.Folder, started: true}
	css := dlWrite(t, filepath.Join(e1.Folder, "style.css"), "body{}")
	a.recordDesignTurn(ds, []string{css, p1}, nil, "bigger title")
	if len(libAll()) != 2 {
		t.Fatalf("a change made a new design: %+v", libAll())
	}
	if st := readState(e1.key()); len(st.Versions) != 2 {
		t.Fatalf("versions: %d", len(st.Versions))
	}

	// A project site of several pages is one design showing index.html.
	proj := filepath.Join(home, "proj")
	pi := dlWrite(t, filepath.Join(proj, "site", "index.html"), "x")
	pa := dlWrite(t, filepath.Join(proj, "site", "about.html"), "y")
	ps := &session{id: "p-1", folder: proj, started: true}
	a.recordDesignTurn(ps, []string{pa, pi}, nil, "make the site")
	a.recordDesignTurn(ps, []string{pa}, nil, "fix about")
	n := 0
	for _, e := range libAll() {
		if e.Folder == proj {
			n++
			if e.Path != "site/about.html" && e.Path != "site/index.html" {
				t.Fatalf("project page: %+v", e)
			}
		}
	}
	if n != 1 {
		t.Fatalf("project designs: %d", n)
	}

	// The design chat's prompt names its page.
	if l := a.designLine(ds); !strings.Contains(l, filepath.Join(e1.Folder, "index.html")) {
		t.Fatalf("line: %s", l)
	}
}

func TestShellWrites(t *testing.T) {
	dir := t.TempDir()
	since := time.Now().Add(-time.Second)
	p := dlWrite(t, filepath.Join(dir, "page.html"), "x")
	if got := shellWrites("cat > page.html <<'EOF'\n<html>\nEOF", dir, since); len(got) != 1 || got[0] != p {
		t.Fatalf("got %v", got)
	}
	if got := shellWrites("cat page.html", dir, time.Now().Add(time.Hour)); len(got) != 0 {
		t.Fatalf("an unchanged file counted: %v", got)
	}
	if c := shellCwd("exit 0 · cwd /tmp/x\nok"); c != "/tmp/x" {
		t.Fatalf("cwd %q", c)
	}
}

func TestPagePick(t *testing.T) {
	cases := []struct {
		rel  []string
		cur  string
		want string
	}{
		{[]string{"a.css", "about.html", "index.html"}, "", "index.html"},
		{[]string{"about.html", "index.html"}, "about.html", "about.html"},
		{[]string{"logo.svg"}, "", "logo.svg"},
		{[]string{"style.css"}, "", ""},
	}
	for _, c := range cases {
		if got := pagePick(c.rel, c.cur); got != c.want {
			t.Errorf("pagePick(%v, %q) = %q, want %q", c.rel, c.cur, got, c.want)
		}
	}
}
