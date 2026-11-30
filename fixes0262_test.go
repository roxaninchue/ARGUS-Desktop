package main

// 0.26.2: the bake sale test (2026-11-30). open_view design opens the right design and only
// reports what the preview drew; a design's chat starts with the request that made it; a
// turn cut off by the app closing is picked up; new designs go to a visible folder.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func fixHome(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	home := filepath.Join(root, "home")
	_ = os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("ARGUS_HOME", filepath.Join(home, ".argus"))
	t.Setenv("ARGUS_DESIGNS", "")
	_ = os.MkdirAll(convDir(), 0o700)
	dlib.Lock()
	dlib.loaded, dlib.Items, dlib.Migrated = false, nil, true
	dlib.Unlock()
	return home
}

const bakeSale = `<!doctype html><html><head><title>Kabulonga Primary School Bake Sale</title></head><body><h1>Bake sale</h1><p>Banana bread K40</p></body></html>`

func TestOpenViewDesignOpensThePageAndReportsWhatDrew(t *testing.T) {
	home := fixHome(t)
	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.prefs.Folder = home
	a.pv.load(home)
	page := dlWrite(t, filepath.Join(designsDir(), "bake-sale", "index.html"), bakeSale)
	local := func(p string) (string, bool) { return p, true }

	var opened []any
	emit := func(ev string, d any) {
		if ev == "design:open" {
			opened = append(opened, d)
			id := d.(map[string]any)["id"].(string)
			// The preview draws and reports (reveal.js → designs.js → DesignRendered).
			go func() {
				time.Sleep(20 * time.Millisecond)
				a.DesignRendered(id, RenderReport{Visible: 3, Words: 42, Revealed: 2})
			}()
		}
	}
	out := a.openDesignView(page, "main", "make a bake sale page", local, emit, 2*time.Second)
	if len(opened) != 1 {
		t.Fatalf("design:open not sent: %q", out)
	}
	all := libAll()
	if len(all) != 1 || all[0].Path != "index.html" || all[0].From != "main" || all[0].Name != "Kabulonga Primary School Bake Sale" {
		t.Fatalf("not filed: %+v", all)
	}
	if !strings.Contains(out, "preview drew it: 42 words") || !strings.Contains(out, "2 element(s) were hidden") {
		t.Fatalf("result: %q", out)
	}

	// Without a path: the design this chat last worked on.
	opened = nil
	out = a.openDesignView("", "main", "", local, emit, 2*time.Second)
	if len(opened) != 1 || opened[0].(map[string]any)["id"] != all[0].ID {
		t.Fatalf("last design not opened: %q", out)
	}

	// A blank preview is never "loaded".
	blank := func(ev string, d any) {
		if ev == "design:open" {
			id := d.(map[string]any)["id"].(string)
			go func() { time.Sleep(10 * time.Millisecond); a.DesignRendered(id, RenderReport{}) }()
		}
	}
	out = a.openDesignView(page, "main", "", local, blank, 2*time.Second)
	if !strings.Contains(out, "blank page") || !strings.Contains(out, "Don't tell the user it's loaded") {
		t.Fatalf("blank: %q", out)
	}

	// No report: say so, never "live".
	out = a.openDesignView(page, "main", "", local, func(string, any) {}, 50*time.Millisecond)
	if !strings.Contains(out, "hasn't reported drawing it") {
		t.Fatalf("no report: %q", out)
	}

	// A chat with no design: the gallery, and an honest result.
	var views []any
	out = a.openDesignView("", "other-chat", "", local, func(ev string, d any) { views = append(views, ev) }, 50*time.Millisecond)
	if len(views) != 1 || views[0] != "view:open" || !strings.Contains(out, "No design is on screen yet") {
		t.Fatalf("gallery: %v %q", views, out)
	}

	// A missing page is an error, not "opened".
	if out := a.openDesignView(filepath.Join(home, "nope.html"), "main", "", local, emit, time.Second); !strings.HasPrefix(out, "Error:") {
		t.Fatalf("missing: %q", out)
	}
}

func TestDesignChatStartsWithTheRequest(t *testing.T) {
	home := fixHome(t)
	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.prefs.Folder = home
	a.pv.load(home)
	ask := "Make a phone-friendly page for the Kabulonga Primary bake sale, Sat 12 Dec 2026, 9am to 1pm"
	main := Conv{ID: "main", Messages: []llm.Message{
		{Role: "user", Content: "tidy my downloads"}, {Role: "assistant", Content: "Tidied."},
		{Role: "user", Content: ask}, {Role: "assistant", Content: "Made the bake sale page."},
		{Role: "user", Content: "thanks"}, {Role: "assistant", Content: "Any time."},
	}}
	b, _ := json.Marshal(main)
	_ = os.WriteFile(filepath.Join(convDir(), "main.json"), b, 0o600)
	page := dlWrite(t, filepath.Join(designsDir(), "bake-sale", "index.html"), bakeSale)
	e, ok := a.designForPath(page, "main", ask)
	if !ok {
		t.Fatal("not filed")
	}
	got := a.OpenDesign(e.ID)
	if got.Error != "" || len(got.Conv.Messages) != 2 || got.Conv.Messages[0].Content != ask || got.Conv.Messages[1].Content != "Made the bake sale page." {
		t.Fatalf("design chat: %+v", got.Conv.Messages)
	}
	if _, err := os.Stat(filepath.Join(convDir(), e.conv()+".json")); err != nil {
		t.Fatal("seed not saved")
	}
}

func TestInterruptedTurnIsPickedUp(t *testing.T) {
	home := fixHome(t)
	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.prefs.Folder = home
	a.pv.load(home)
	_ = os.WriteFile(filepath.Join(convDir(), "main.json"), []byte(`{"id":"main","messages":[{"role":"user","content":"make the bake sale page"}]}`), 0o600)
	page := dlWrite(t, filepath.Join(designsDir(), "bake-sale", "index.html"), bakeSale)

	markRunning("main", "make the bake sale page", home)
	markProgress("main", "file_write", []string{page})
	// The app dies here. Next start:
	ms := a.recoverInterrupted()
	if len(ms) != 1 || ms[0].Step != "file_write" {
		t.Fatalf("markers: %+v", ms)
	}
	c := readConvFile("main")
	last := c.Messages[len(c.Messages)-1]
	if last.Role != "assistant" || !strings.Contains(last.Content, "closed before I finished") || !strings.Contains(last.Content, "bake-sale") {
		t.Fatalf("note: %+v", last)
	}
	if all := libAll(); len(all) != 1 || all[0].Path != "index.html" {
		t.Fatalf("page not filed in Designs: %+v", all)
	}
	if ms := a.recoverInterrupted(); len(ms) != 0 {
		t.Fatal("picked up twice")
	}
	// A turn that ends leaves nothing behind.
	markRunning("main", "x", home)
	clearRunning("main")
	if ms := takeInterrupted(); len(ms) != 0 {
		t.Fatal("finished turn reported as interrupted")
	}
}

func TestDesignsFolderIsVisible(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("ARGUS_HOME", "")
	t.Setenv("ARGUS_DESIGNS", "")
	_ = os.MkdirAll(filepath.Join(root, "Documents"), 0o755)
	if got, want := designsDir(), filepath.Join(root, "Documents", "Argus-Designs"); got != want {
		t.Fatalf("designsDir %q, want %q", got, want)
	}
	if strings.Contains(designsDir(), string(filepath.Separator)+".") {
		t.Fatal("hidden folder")
	}
	// Designs made before still count as designs.
	old := filepath.Join(root, ".argus", "designs", "summer", "index.html")
	if r, ok := designRootOf(old); !ok || r != legacyDesignsDir() {
		t.Fatalf("legacy root: %q %v", r, ok)
	}
	t.Setenv("ARGUS_DESIGNS", filepath.Join(root, "mine"))
	if designsDir() != filepath.Join(root, "mine") {
		t.Fatal("ARGUS_DESIGNS ignored")
	}
}

func TestPreviewInjectsRevealSafetyNet(t *testing.T) {
	out := string(inject([]byte("<html><body><p class=reveal>Hi</p></body></html>")))
	if !strings.Contains(out, "/__argus/reveal.js") || !strings.Contains(out, "/__argus/picker.js") {
		t.Fatalf("inject: %s", out)
	}
	if len(revealJS) < 500 {
		t.Fatal("reveal.js not embedded")
	}
}
