package main

// Test job two, through the app's Design code (docs/testing/job-2-bake-sale-site.md): "make a
// one-page site for my bake sale" from the main chat while it works in Downloads, then the
// edit in the design's own chat, then back to the main chat. The model's page is checked by
// hand with the same list (fixtures.BakeSale); this checks Designs files it, opens it with its
// own chat and the request, keeps the edit in that design, and hands the main chat its folder back.

import (
	"github.com/lacksonkapapahue/argus-desktop/internal/sysinfo"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/fixtures"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const bakeSalePage = `<!doctype html><html><head><title>Kabulonga Primary School Bake Sale</title></head><body>
<h1>Kabulonga Primary School Bake Sale</h1><p>Saturday 12 December 2026, 9am to 1pm</p>
<ul><li>Cakes K30</li><li>Banana bread K40</li><li>Cupcakes K10</li></ul>
<p>[How to pay: confirm]</p></body></html>`

func TestScenarioBakeSaleSite(t *testing.T) {
	home := fixHome(t)
	dl := filepath.Join(home, "Downloads")
	_ = os.MkdirAll(dl, 0o755)
	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.info.Update(func(i *sysinfo.Info) { i.Home = home })
	a.prefs.Folder = dl
	a.prefs.Recent = []string{dl}
	a.pv.load(dl)
	ask := fixtures.BakeSale.Ask
	chat := &session{id: mainConv, folder: dl, started: true, hist: []llm.Message{
		{Role: "user", Content: "tidy my messy Downloads folder"}, {Role: "assistant", Content: "Tidied."},
		{Role: "user", Content: ask}, {Role: "assistant", Content: "Made the bake sale page."}}}
	a.cur = chat
	writeChat(t, Conv{ID: mainConv, Folder: dl, Messages: chat.hist})

	// The page goes in its own visible design folder and is filed by its title.
	page := dlWrite(t, filepath.Join(designsDir(), "bake-sale", "index.html"), bakeSalePage)
	if p := fixtures.CheckBakeSalePage(bakeSalePage, false); len(p) > 0 {
		t.Fatalf("reference page: %v", p)
	}
	if p := fixtures.CheckBakeSalePage(strings.Replace(bakeSalePage, "9am to 1pm", "9:00 in the morning. All baked by our pupils", 1), false); len(p) != 3 {
		t.Fatalf("the checker should catch a reworded time and two invented claims: %v", p)
	}
	a.recordDesignTurn(chat, []string{page}, nil, ask)
	all := libAll()
	if len(all) != 1 || all[0].Name != "Kabulonga Primary School Bake Sale" || all[0].Path != "index.html" {
		t.Fatalf("library: %+v", all)
	}
	e := all[0]

	// Designs opens it with its own chat, which starts with the request and the reply.
	got := a.OpenDesign(e.ID)
	if got.Error != "" || len(got.Conv.Messages) < 2 || got.Conv.Messages[0].Content != ask {
		t.Fatalf("design chat: %+v", got)
	}
	if a.prefs.Folder != e.Folder {
		t.Fatalf("design opened in %s", a.prefs.Folder)
	}

	// The edit lands in the same design as a new version, not a new design.
	ds := &session{id: e.conv(), folder: e.Folder, started: true}
	edited := strings.Replace(strings.Replace(bakeSalePage, "Banana bread K40", "Banana bread up to K45", 1), "[How to pay: confirm]", "We take mobile money", 1)
	dlWrite(t, page, edited)
	if p := fixtures.CheckBakeSalePage(edited, true); len(p) > 0 {
		t.Fatalf("edited page: %v", p)
	}
	a.recordDesignTurn(ds, []string{page}, nil, fixtures.BakeSale.Edit)
	if len(libAll()) != 1 {
		t.Fatalf("the edit made another design: %+v", libAll())
	}
	if st := readState(e.key()); len(st.Versions) != 2 {
		t.Fatalf("versions: %d", len(st.Versions))
	}

	// Back to the main chat: it works in Downloads again, not in the design's folder (0.26.3).
	a.OpenConversation(mainConv)
	if a.prefs.Folder != dl {
		t.Fatalf("main chat in %s, want %s", a.prefs.Folder, dl)
	}
}
