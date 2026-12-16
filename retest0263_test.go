package main

// The owner's 0.26.3 retest of job two (2026-11-30, fresh profile): the edit landed, but Design
// showed "not found", the design chat started empty, and things the reply said to confirm
// weren't marked on the page.

import (
	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/bgrun"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func retestApp(t *testing.T) (*App, string) {
	home := fixHome(t)
	os.Unsetenv("ARGUS_HOME") // a real install: designs go to ~/Documents/Argus-Designs
	_ = os.MkdirAll(filepath.Join(home, "Documents"), 0o755)
	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.info.Update(func(i *sysinfo.Info) { i.Home = home })
	a.prefs.Folder = home
	a.pv.start()
	a.pv.load(home)
	a.pv.libDir = func(id string) (string, string, bool) {
		e, ok := libGet(id)
		return e.Folder, e.Path, ok && e.Folder != ""
	}
	return a, home
}

func fetch(t *testing.T, u string) (int, string) {
	t.Helper()
	r, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

// The canvas asked for /index.html, which follows the preview's current folder. Once the main
// chat was opened again that was the home folder, so Design showed "not found" while the page
// sat in its design folder. /__d/<id>/ always reads the design's own folder and versions.
func TestDesignFrameReadsTheDesignsOwnFolder(t *testing.T) {
	a, home := retestApp(t)
	chat := &session{id: mainConv, folder: home, started: true, hist: []llm.Message{{Role: "user", Content: "make a one-page site for my bake sale"}}}
	a.cur = chat
	page := dlWrite(t, filepath.Join(designsDir(), "kabulonga-bake-sale", "index.html"), bakeSalePage)
	a.recordDesignTurn(chat, []string{page}, nil, "make a one-page site for my bake sale")
	e := libAll()[0]
	if !strings.HasPrefix(e.Folder, filepath.Join(home, "Documents", "Argus-Designs")) {
		t.Fatalf("design folder %s", e.Folder)
	}
	d := a.OpenDesign(e.ID).Design
	if d.Current == nil || d.Target.Path != "index.html" {
		t.Fatalf("open: %+v", d)
	}
	frame := d.Base + "/__d/" + e.ID + "/index.html"
	if c, b := fetch(t, frame); c != 200 || !strings.Contains(b, "Banana bread K40") || !strings.Contains(b, "/__argus/picker.js") {
		t.Fatalf("frame: %d %.80s", c, b)
	}
	// The main chat opens again: the preview goes back to the home folder.
	a.OpenConversation(mainConv)
	if c, _ := fetch(t, d.Base+"/index.html"); c != 404 {
		t.Fatalf("the old URL should miss now (that was the bug): %d", c)
	}
	if c, b := fetch(t, frame); c != 200 || !strings.Contains(b, "Banana bread K40") {
		t.Fatalf("frame after main chat: %d %.80s", c, b)
	}
	if c, b := fetch(t, frame+"?__v=1"); c != 200 || !strings.Contains(b, "Kabulonga") {
		t.Fatalf("version 1: %d %.80s", c, b)
	}
	// A page that isn't there says where Design looked.
	if c, b := fetch(t, d.Base+"/__d/"+e.ID+"/gone.html"); c != 404 || !strings.Contains(b, "kabulonga-bake-sale/gone.html") {
		t.Fatalf("missing page: %d %s", c, b)
	}
	if c, _ := fetch(t, d.Base+"/__d/"+e.ID+"/../../.argus/desktop/prefs.json"); c == 200 {
		t.Fatalf("escaped the design folder")
	}
	if c, _ := fetch(t, d.Base+"/__d/nope/index.html"); c != 404 {
		t.Fatalf("unknown design: %d", c)
	}
	if designPagePath("/__d/"+e.ID+"/index.html") != "/index.html" || designPagePath("/index.html") != "/index.html" {
		t.Fatal("designPagePath")
	}
}

// open_view opened the design while the main chat's turn was still running, so the request
// wasn't on disk yet and the design's chat showed only the intro card.
func TestDesignChatOpenedMidTurnStartsWithTheRequest(t *testing.T) {
	a, home := retestApp(t)
	ask := "Make a one-page site for the Kabulonga Primary bake sale"
	chat := &session{id: mainConv, folder: home, started: true, hist: []llm.Message{{Role: "user", Content: ask}}}
	a.cur, a.live[mainConv] = chat, chat
	writeChat(t, Conv{ID: mainConv, Folder: home}) // nothing saved yet for this turn
	page := dlWrite(t, filepath.Join(designsDir(), "kabulonga-bake-sale", "index.html"), bakeSalePage)
	local := func(p string) (string, bool) { return p, true }
	var id string
	a.openDesignView(page, mainConv, "", local, func(ev string, d any) {
		if ev == "design:open" {
			id = d.(map[string]any)["id"].(string)
		}
	}, 10*time.Millisecond)
	if id == "" {
		t.Fatal("not opened")
	}
	got := a.OpenDesign(id)
	if len(got.Conv.Messages) == 0 || got.Conv.Messages[0].Content != ask {
		t.Fatalf("design chat: %+v", got.Conv.Messages)
	}
}

func TestConfirmPhrasesAreMarkedOnThePage(t *testing.T) {
	reply := "Done. The page is at ~/Documents/Argus-Designs/kabulonga-bake-sale/index.html.\n\nTo confirm:\n- \"Cash at the table\" (you didn't say how people pay)\n- \"Iced, one each\" for the cupcakes\n\nI kept \"9am to 1pm\" as you wrote it."
	ph := confirmPhrases(reply)
	if strings.Join(ph, "|") != "Cash at the table|Iced, one each" {
		t.Fatalf("phrases: %q", ph)
	}
	html := `<html><head><title>Cash at the table</title></head><body><p class="x" title="Cash at the table">Cupcakes K10 <em>Iced, one each</em></p><p>Cash at the table</p><p>[Iced, one each: confirm]</p></body></html>`
	out, m := markUnconfirmed(html, ph)
	if len(m) != 1 || m[0] != "Cash at the table" {
		t.Fatalf("marked %q:\n%s", m, out)
	}
	if !strings.Contains(out, "<p>[Cash at the table: confirm]</p>") || !strings.Contains(out, `title="Cash at the table"`) || !strings.Contains(out, "<title>Cash at the table</title>") {
		t.Fatalf("page: %s", out)
	}
	// The user's own words are never marked.
	dir := t.TempDir()
	f := filepath.Join(dir, "index.html")
	_ = os.WriteFile(f, []byte(`<body><p>Cash or mobile money at the table</p></body>`), 0o644)
	if m := markTurnConfirms(`Please confirm "Cash or mobile money at the table" reads right.`, "say we take mobile money: Cash or mobile money at the table", []string{f}); len(m) != 0 {
		t.Fatalf("marked the user's words: %q", m)
	}
	if m := markTurnConfirms(`Please confirm "Cash or mobile money at the table" reads right.`, "say we take mobile money", []string{f}); len(m) != 1 {
		t.Fatalf("not marked: %q", m)
	}
}

// A Cloud run that only wrote a page isn't sent back to test it: in a design's chat never, and
// elsewhere the app opens it in Design itself (with no window here, nothing to fix).
func TestCloudRunPageIsCheckedByTheApp(t *testing.T) {
	a, home := retestApp(t)
	page := dlWrite(t, filepath.Join(home, "bake-sale", "index.html"), bakeSalePage)
	done := []bgrunDone{{"file_write", `{"path":` + strconv.Quote(page) + `}`}}
	if why := a.runUntestedIn("design-abc", toDone(done)); why != "" {
		t.Fatalf("design chat sent back: %q", why)
	}
	if why := a.runUntestedIn(mainConv, toDone(done)); why != "" {
		t.Fatalf("main chat sent back for a page: %q", why)
	}
	done = append(done, bgrunDone{"file_write", `{"path":` + strconv.Quote(filepath.Join(home, "x.py")) + `}`})
	if why := a.runUntestedIn(mainConv, toDone(done)); why == "" {
		t.Fatal("a script still needs a test")
	}
	if got := a.chatPath(mainConv, "~/bake-sale/index.html"); got != filepath.Join(home, "bake-sale", "index.html") {
		t.Fatalf("chatPath: %s", got)
	}
}

type bgrunDone struct{ name, args string }

func toDone(in []bgrunDone) []bgrun.DoneStep {
	var out []bgrun.DoneStep
	for _, d := range in {
		out = append(out, bgrun.DoneStep{Name: d.name, Args: d.args, Result: "Wrote", OK: true})
	}
	return out
}
