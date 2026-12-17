package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// A fresh install adds no Store app; a user with data in one keeps it until the choice is saved, and the saved
// choice is what counts from then on.
func TestStoreAppsStartEmptyAndKeepWhatIsInUse(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}

	st := a.StoreApps()
	if st.Known || len(st.On) != 0 || len(st.InUse) != 0 {
		t.Fatalf("fresh install: want nothing added or in use, got %+v", st)
	}
	if a.storeAppOn("bots") || a.storeAppOn("music") {
		t.Fatal("fresh install: no app counts as added")
	}

	// Data from before Extensions: a bot, a liked song, an empty video list, an old chat.
	if r := a.BotSave(BotSaveReq{Name: "Scout"}); !r.OK {
		t.Fatalf("bot save: %+v", r)
	}
	media := filepath.Join(config.Dir(), "media")
	_ = os.MkdirAll(media, 0o755)
	_ = os.WriteFile(filepath.Join(media, "liked.json"), []byte(`["a/song.mp3"]`), 0o644)
	_ = os.WriteFile(filepath.Join(media, "recent-videos.json"), []byte(`[]`), 0o644)
	_ = os.MkdirAll(convDir(), 0o755)
	_ = os.WriteFile(filepath.Join(convDir(), "c-old.json"), []byte(`{"id":"c-old","title":"Old"}`), 0o644)
	_ = os.WriteFile(filepath.Join(convDir(), "c-proj.json"), []byte(`{"id":"c-proj","project":"p1"}`), 0o644)

	st = a.StoreApps()
	want := []string{"bots", "music", "archive"}
	if st.Known || !reflect.DeepEqual(st.On, want) || !reflect.DeepEqual(st.InUse, want) {
		t.Fatalf("in use before a choice: want %v, got %+v", want, st)
	}
	if !a.storeAppOn("bots") || a.storeAppOn("video") {
		t.Fatal("before a choice an app counts as added when it is in use")
	}

	// The saved choice wins, unknown ids are dropped and the order is the catalogue's.
	got := a.SetStoreApps([]string{"learn", "nope", "Bots", "learn"})
	if !reflect.DeepEqual(got, []string{"bots", "learn"}) {
		t.Fatalf("saved = %v", got)
	}
	st = a.StoreApps()
	if !st.Known || !reflect.DeepEqual(st.On, []string{"bots", "learn"}) {
		t.Fatalf("after save: %+v", st)
	}
	if a.storeAppOn("music") || !a.storeAppOn("learn") {
		t.Fatal("after save only the saved apps count")
	}

	// Removing every app is a choice too: nothing counts, even with data.
	a.SetStoreApps(nil)
	if st = a.StoreApps(); !st.Known || len(st.On) != 0 || a.storeAppOn("bots") {
		t.Fatalf("all removed: %+v", st)
	}
}
