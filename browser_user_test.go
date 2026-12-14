package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUserFileStemIsSafe(t *testing.T) {
	cases := map[string]string{
		"Waxed Field Jacket – Northwind": "Waxed Field Jacket – Northwind",
		"a/b\\c:d*e?f\"g<h>i|j":          "a-b-c-d-e-f-g-h-i-j",
		"   ":                            "page",
		"...":                            "page",
	}
	for in, want := range cases {
		if got := userFileStem(in, "page"); got != want {
			t.Errorf("userFileStem(%q) = %q, want %q", in, got, want)
		}
	}
	if got := userFileStem(strings.Repeat("x", 200), "page"); len([]rune(got)) != 60 {
		t.Errorf("long title not clipped to 60: %d", len([]rune(got)))
	}
}

func TestUserFreePathNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	p1 := userFreePath(dir, "Shot", ".png")
	if err := os.WriteFile(p1, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}
	p2 := userFreePath(dir, "Shot", ".png")
	if p2 == p1 || filepath.Base(p2) != "Shot (2).png" {
		t.Errorf("second path = %q", p2)
	}
}

func TestBrowserSaveTextWritesMarkdown(t *testing.T) {
	dir := t.TempDir()
	userSaveDirHook = func() string { return dir }
	defer func() { userSaveDirHook = nil }()
	p, err := (&App{}).BrowserSaveText("Field Jacket", "https://shop.example/p/1", "Hello\n\n- one\n- two")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	s := string(b)
	if !strings.HasPrefix(s, "# Field Jacket\n\n<https://shop.example/p/1>\n\nHello") || filepath.Ext(p) != ".md" {
		t.Errorf("file %s = %q", p, s)
	}
}

func TestUserWatchEndsWhenTheTextAppears(t *testing.T) {
	reads := 0
	userTabEvalHook = func(ctx context.Context, id, js string) (string, error) {
		if id != "tab-1" || !strings.Contains(js, `"in stock"`) {
			t.Errorf("read %s with %s", id, js)
		}
		reads++
		if reads < 3 {
			return "false", nil
		}
		return "true", nil
	}
	userWatchSleepHook = func(time.Duration, chan struct{}) bool { return true }
	tabsViewHook = func() BrowserView {
		return BrowserView{Tabs: []BrowserTab{{ID: "tab-1", Title: "Jacket", URL: "https://shop.example/"}}}
	}
	defer func() { userTabEvalHook, userWatchSleepHook, tabsViewHook = nil, nil, nil }()

	w := &userWatch{stop: make(chan struct{}), w: BrowserWatch{Tab: "tab-1", Text: "In stock", Every: 5, Active: true, Started: time.Now().UnixMilli()}}
	userWatches.mu.Lock()
	userWatches.m["tab-1"] = w
	userWatches.mu.Unlock()
	defer func() { userWatches.mu.Lock(); delete(userWatches.m, "tab-1"); userWatches.mu.Unlock() }()

	var a *App // no app: nothing is sent or emitted
	a.runWatch(w)
	if reads != 3 || w.w.Active || !w.w.Found || w.w.Checks != 3 {
		t.Errorf("after %d reads: %+v", reads, w.w)
	}
}

func TestUserWatchGoneWaitsForTheTextToGo(t *testing.T) {
	reads := 0
	userTabEvalHook = func(ctx context.Context, id, js string) (string, error) {
		reads++
		if reads == 2 {
			return "", errBehind // a check that can't read the tab doesn't count
		}
		if reads < 4 {
			return "true", nil
		}
		return "false", nil
	}
	userWatchSleepHook = func(time.Duration, chan struct{}) bool { return true }
	tabsViewHook = func() BrowserView { return BrowserView{Tabs: []BrowserTab{{ID: "tab-2"}}} }
	defer func() { userTabEvalHook, userWatchSleepHook, tabsViewHook = nil, nil, nil }()

	w := &userWatch{stop: make(chan struct{}), w: BrowserWatch{Tab: "tab-2", Text: "Sold out", Gone: true, Every: 5, Active: true}}
	userWatches.mu.Lock()
	userWatches.m["tab-2"] = w
	userWatches.mu.Unlock()
	defer func() { userWatches.mu.Lock(); delete(userWatches.m, "tab-2"); userWatches.mu.Unlock() }()

	var a *App
	a.runWatch(w)
	if !w.w.Found || w.w.Checks != 3 || reads != 4 {
		t.Errorf("after %d reads: %+v", reads, w.w)
	}
}

func TestUserWatchStopsWithItsTab(t *testing.T) {
	userTabEvalHook = nil
	userWatchSleepHook = func(time.Duration, chan struct{}) bool { return true }
	tabsViewHook = func() BrowserView { return BrowserView{Tabs: []BrowserTab{{ID: "other"}}} }
	defer func() { userWatchSleepHook, tabsViewHook = nil, nil }()
	w := &userWatch{stop: make(chan struct{}), w: BrowserWatch{Tab: "gone", Text: "x", Every: 5, Active: true}}
	userWatches.mu.Lock()
	userWatches.m["gone"] = w
	userWatches.mu.Unlock()
	defer func() { userWatches.mu.Lock(); delete(userWatches.m, "gone"); userWatches.mu.Unlock() }()
	var a *App
	a.runWatch(w)
	if w.w.Active || w.w.Found || w.w.Err != "The tab was closed." {
		t.Errorf("%+v", w.w)
	}
}
