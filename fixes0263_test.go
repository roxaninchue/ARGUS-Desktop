package main

// 0.26.3: the Downloads tidy-up on 0.26.1 (Finn, 2026-11-30): a chat left in the bake sale
// design's folder, Argus's own claims remembered as the user's, and bake sale memories in a
// Downloads job.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/mind"
	"github.com/lacksonkapapahue/argus-desktop/internal/topics"
)

func TestChatLeavesTheDesignFolder(t *testing.T) {
	home := fixHome(t)
	work := filepath.Join(home, "code", "shop")
	_ = os.MkdirAll(work, 0o755)
	a := &App{live: map[string]*session{}, pv: &preview{}}
	a.info.Home = home
	a.prefs.Folder = home
	a.prefs.Recent = []string{work}
	a.pv.load(home)
	page := dlWrite(t, filepath.Join(designsDir(), "bake-sale", "index.html"), bakeSale)
	design := filepath.Dir(page)

	if !a.designOnlyFolder(design) || a.designOnlyFolder(work) || a.designOnlyFolder(home) {
		t.Fatal("designOnlyFolder")
	}
	if f := a.folderAfterDesign(); f != work {
		t.Fatalf("back to %s, want %s", f, work)
	}
	// The main chat was left in the design's folder (as after Finn's bake sale test).
	a.prefs.Folder = design
	writeChat(t, Conv{ID: mainConv, Folder: design})
	a.OpenConversation(mainConv)
	if a.prefs.Folder != work {
		t.Fatalf("main chat still in %s", a.prefs.Folder)
	}
	// A design's own chat keeps its folder.
	writeChat(t, Conv{ID: designConvPrefix + "x", Folder: design})
	a.OpenConversation(designConvPrefix + "x")
	if a.prefs.Folder != design {
		t.Fatalf("design chat moved to %s", a.prefs.Folder)
	}
}

func TestArgusClaimsStayArgus(t *testing.T) {
	cs := topics.ExtractCarry("assistant", "I'll keep the three corrupt files you can decide on later.")
	for _, c := range cs {
		if c.Who != "argus" {
			t.Fatalf("assistant line carried as %q", c.Who)
		}
		if !strings.Contains(c.Said(), "not the user's words") {
			t.Fatal(c.Said())
		}
	}
	if cs := topics.ExtractCarry("user", "Remember that I always keep my bills."); len(cs) == 0 || cs[0].Who != "user" {
		t.Fatalf("user line: %+v", cs)
	}
	got := topics.ParseCarry(`[{"kind":"decision","who":"assistant","text":"three files are broken"}]`, 1, 2)
	if len(got) != 1 || got[0].Who != "argus" {
		t.Fatalf("parse: %+v", got)
	}
	for _, want := range []string{"Who said it matters", "never as something the user flagged"} {
		if !strings.Contains(mind.MindRule+topics.CarryPrompt, want) {
			t.Errorf("rules miss %q", want)
		}
	}
	if !strings.Contains(mind.ExtractPrompt, "Keep who said it") {
		t.Error("extract prompt doesn't keep the speaker")
	}
}

func TestOtherWorkStaysOutOfTheCore(t *testing.T) {
	a := mindTestApp(t)
	old := theApp
	theApp = a
	defer func() { theApp = old }()
	dlWrite(t, filepath.Join(designsDir(), "bake-sale", "index.html"), bakeSale)
	libPut(DesignEntry{ID: "bk", Name: "Kabulonga Primary School Bake Sale", Folder: filepath.Join(designsDir(), "bake-sale"), Path: "index.html"})
	d := mindDB()
	if d == nil {
		t.Fatal("no mind db")
	}
	_, _ = d.Save(mind.Memory{Kind: "preference", Subject: "bake sale page", Text: "Prices stay in kwacha as K45"})
	_, _ = d.Save(mind.Memory{Kind: "preference", Subject: "study", Text: "Studies best after dinner"})
	sys := a.mindBlock("My Downloads folder is a mess. Can you tidy it up?")
	if strings.Contains(sys, "kwacha") {
		t.Fatal("bake sale preference pulled into a Downloads job")
	}
	if !strings.Contains(sys, "after dinner") {
		t.Fatal("a general preference went missing")
	}
	if !strings.Contains(a.mindBlock("change the bake sale prices"), "kwacha") {
		t.Fatal("the bake sale preference should come back when the bake sale does")
	}
}
