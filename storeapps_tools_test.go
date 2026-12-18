package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// storeTestApp is an App with no Store app added, standing in as theApp for the test.
func storeTestApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.SetStoreApps(nil)
	old := theApp
	theApp = a
	t.Cleanup(func() { theApp = old })
	return a
}

func toolByName(ts []llm.Tool, name string) (llm.Tool, bool) {
	for _, t := range ts {
		if t.Function.Name == name {
			return t, true
		}
	}
	return llm.Tool{}, false
}

// An app's agent tools exist only once it is added: not sent, listed or found before, and a call by name gets a
// line that says how to add it.
func TestStoreAppToolsFollowTheChoice(t *testing.T) {
	a := storeTestApp(t)
	appTools := []string{"music_play", "music_ops", "jamendo_setup", "video_ops", "media_download",
		"flashcards_add", "flashcards_due", "flashcards_review", "phone_ask", "csv_report", "csv_summary"}
	all := toolNames(tools.All())
	extra := tools.Extra()
	for _, n := range appTools {
		if toolNamed(all, n) || toolNamed(extra, n) {
			t.Errorf("%s is offered with no app added", n)
		}
	}
	if !toolNamed(all, "run_shell") || !toolNamed(all, "open_view") {
		t.Fatal("built-in tools must stay")
	}
	if got := tools.Run(&tools.Env{}, "csv_report", `{"path":"x.csv"}`); got != "Not run: CSV Report isn't added. The user adds it from Extensions, and it is ready at once." {
		t.Fatalf("csv_report with CSV Report not added: %q", got)
	}
	if got := tools.Run(&tools.Env{}, "phone_ask", `{"request":"hi"}`); !strings.HasPrefix(got, "Not run: Phone Link isn't added.") {
		t.Fatalf("phone_ask with Phone Link not added: %q", got)
	}

	a.SetStoreApps([]string{"music", "csv"})
	all = toolNames(tools.All())
	for _, n := range []string{"music_play", "music_ops", "media_download", "csv_report", "csv_summary"} {
		if !toolNamed(all, n) {
			t.Errorf("%s missing once its app is added", n)
		}
	}
	for _, n := range []string{"video_ops", "flashcards_add", "phone_ask"} {
		if toolNamed(all, n) {
			t.Errorf("%s offered though its app isn't added", n)
		}
	}
}

// The pure chat's open_view lists only the views it can open, and media only the players that are added; with
// everything added both are the same bytes as before.
func TestStoreAppViewsAndPlayersFollowTheChoice(t *testing.T) {
	a := storeTestApp(t)
	set := a.storeViewTools(pureSet())
	if _, ok := toolByName(set, pureMediaName); ok {
		t.Fatal("media is sent with neither Music nor Video added")
	}
	ov, ok := toolByName(set, pureViewName)
	if !ok {
		t.Fatal("open_view must stay: Design and Doctor are built in")
	}
	enum := ov.Function.Parameters["properties"].(map[string]any)["view"].(map[string]any)["enum"].([]string)
	for _, v := range storeAppViews {
		if toolNamed(enum, v) {
			t.Errorf("open_view offers %s, which isn't added", v)
		}
	}
	for _, v := range []string{"design", "doctor", "files", "chat"} {
		if !toolNamed(enum, v) {
			t.Errorf("open_view lost built-in view %s", v)
		}
	}

	a.SetStoreApps([]string{"video"})
	set = a.storeViewTools(pureSet())
	m, ok := toolByName(set, pureMediaName)
	if !ok {
		t.Fatal("media missing with Video added")
	}
	if !strings.HasPrefix(m.Function.Description, "Video player. video: ") || strings.Contains(m.Function.Description, "music:") {
		t.Fatalf("Video-only media description: %q", m.Function.Description)
	}
	kinds := m.Function.Parameters["properties"].(map[string]any)["kind"].(map[string]any)["enum"].([]string)
	if len(kinds) != 1 || kinds[0] != "video" {
		t.Fatalf("kind enum = %v", kinds)
	}
	if why := a.storeMediaOff("music_play", ""); !strings.HasPrefix(why, "Music isn't added.") {
		t.Fatalf("music call with Video only: %q", why)
	}
	if why := a.storeMediaOff("media_download", "video"); why != "" {
		t.Fatalf("video download with Video added: %q", why)
	}

	a.SetStoreApps(storeAppIDs)
	full, gated := pureSet(), a.storeViewTools(pureSet())
	if len(full) != len(gated) {
		t.Fatalf("everything added: %d tools, want %d", len(gated), len(full))
	}
	for i := range full {
		if full[i].Function.Name != gated[i].Function.Name || full[i].Function.Description != gated[i].Function.Description {
			t.Fatalf("everything added: tool %d changed", i)
		}
	}
}

// Opening an app that isn't added says so instead of switching; the team tools and the phone line go with their apps.
func TestStoreAppViewsTeamAndPhoneAreOffUntilAdded(t *testing.T) {
	a := storeTestApp(t)
	emitted := ""
	emit := func(v string) { emitted = v }
	if got := openView("bots", "", false, nil, emit); got != "Not opened: Bots isn't added. The user adds it from Extensions, and it is ready at once." || emitted != "" {
		t.Fatalf("open bots, not added: %q (emitted %q)", got, emitted)
	}
	if got := openView("doctor", "", false, nil, emit); !strings.HasPrefix(got, "Opened Doctor") {
		t.Fatalf("Doctor is built in: %q", got)
	}
	if len(teamTools()) != 0 || teamLine() != "" {
		t.Fatal("team tools and line are sent with Bots not added")
	}
	if res, handed := a.teamExec("create_bot", `{"portfolio":"Reads the news"}`, "c1"); handed || !strings.HasPrefix(res, "Not run: Bots isn't added.") {
		t.Fatalf("create_bot with Bots not added: %q", res)
	}

	a.SetStoreApps([]string{"bots"})
	if !toolNamed(toolNames(teamTools()), "create_bot") || teamLine() == "" {
		t.Fatal("team tools missing once Bots is added")
	}
	if got := openView("bots", "", false, nil, emit); !strings.HasPrefix(got, "Opened Bots") {
		t.Fatalf("open bots, added: %q", got)
	}
}
