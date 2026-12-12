package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// forgetSetup gives a test a home with named profile work-2 (folders on two engines), the shared default profile
// and a throwaway one, tabs as given, and hooks that record the confirm card and the native call.
func forgetSetup(t *testing.T, tabs []BrowserTab, yes bool) (asked *[]string, native *[]string, dirs []string) {
	t.Helper()
	profHome(t)
	profileTouch("work-2")
	profileTouch("keep-me")
	for _, eng := range []string{"webkit", "webview2"} {
		for _, n := range []string{"work-2", "keep-me"} {
			d, err := profileDir(eng, n)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(d, "Default"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(d, "Default", "Cookies"), []byte("session=1"), 0o600); err != nil {
				t.Fatal(err)
			}
			if n == "work-2" {
				dirs = append(dirs, d)
			}
		}
	}
	var a, n []string
	forgetConfirmHook = func(title, detail string) bool { a = append(a, title+" | "+detail); return yes }
	forgetNativeHook = func(key string) error { n = append(n, key); return nil }
	tabsViewHook = func() BrowserView { return BrowserView{OK: true, Current: "1", Tabs: tabs} }
	t.Cleanup(func() { forgetConfirmHook, forgetNativeHook, tabsViewHook = nil, nil, nil })
	return &a, &n, dirs
}

func TestForgetProfileDeletesAfterYes(t *testing.T) {
	asked, native, dirs := forgetSetup(t, []BrowserTab{{ID: "1", URL: "https://a/"}}, true)
	out := (&App{}).pureTabsRun(context.Background(), map[string]any{"action": "forget_profile", "profile": "Work-2"})
	if !strings.HasPrefix(out, "Deleted profile work-2:") {
		t.Fatalf("result: %s", out)
	}
	if len(*asked) != 1 || !strings.Contains((*asked)[0], "Delete browser profile work-2?") || !strings.Contains((*asked)[0], "sign-ins") {
		t.Fatalf("the user wasn't asked plainly: %v", *asked)
	}
	if strings.Join(*native, ",") != "work-2" {
		t.Fatalf("native calls: %v", *native)
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("%s is still there", d)
		}
	}
	if namedExists("work-2") {
		t.Error("work-2 is still in the list of named profiles")
	}
	// Another named profile is untouched, on disk and in the list.
	if !namedExists("keep-me") {
		t.Error("keep-me was forgotten too")
	}
	for _, eng := range []string{"webkit", "webview2"} {
		d, _ := profileDir(eng, "keep-me")
		if _, err := os.Stat(filepath.Join(d, "Default", "Cookies")); err != nil {
			t.Errorf("keep-me lost its data on %s: %v", eng, err)
		}
	}
	// The default profile's own folders are never under the profiles root.
	if _, err := profileDir("webkit", profMain); err == nil {
		t.Error("the default profile has a folder that could be deleted")
	}
}

func TestForgetProfileNoKeepsEverything(t *testing.T) {
	asked, native, dirs := forgetSetup(t, nil, false)
	out := (&App{}).pureTabsRun(context.Background(), map[string]any{"action": "forget_profile", "profile": "work-2"})
	if !strings.HasPrefix(out, "Not deleted: the user said no.") {
		t.Fatalf("result: %s", out)
	}
	if len(*asked) != 1 || len(*native) != 0 || !namedExists("work-2") {
		t.Fatalf("a no still acted: asked %v native %v", *asked, *native)
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s went after a no: %v", d, err)
		}
	}
}

func TestForgetProfileRefusals(t *testing.T) {
	k := newEphemeralKey()
	asked, native, dirs := forgetSetup(t, []BrowserTab{{ID: "1"}, {ID: "4", Profile: "work-2"}, {ID: "5", Profile: k}}, true)
	a := &App{}
	for in, want := range map[string]string{
		"":             "Not deleted: the call named no profile.",
		"default":      "Not deleted: the default profile is the user's own browser",
		"main":         "Not deleted: the default profile is the user's own browser",
		"new":          "Not deleted: a throwaway profile is deleted by itself",
		k:              "Not deleted: a throwaway profile is deleted by itself",
		"../../etc":    "Not deleted: a profile name can't contain",
		"nobody":       "Not deleted: there is no profile named nobody.",
		"work-2":       "Not deleted: profile work-2 still has tab(s) 4 open.",
		"tmp-zzzzzzzz": "Not deleted: a throwaway profile is deleted by itself",
	} {
		if got := a.pureTabsRun(context.Background(), map[string]any{"action": "forget_profile", "profile": in}); !strings.HasPrefix(got, want) {
			t.Errorf("%q: %s", in, got)
		}
	}
	if len(*asked) != 0 || len(*native) != 0 {
		t.Fatalf("a refusal asked or acted: %v %v", *asked, *native)
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s went on a refusal: %v", d, err)
		}
	}
}

// With no app (no window to show the card on), nothing is deleted: there is no yes without a card.
func TestForgetProfileNoCardNoDelete(t *testing.T) {
	_, _, dirs := forgetSetup(t, nil, true)
	forgetConfirmHook = nil
	var nilApp *App
	if out := nilApp.tabsForgetProfile("work-2"); !strings.HasPrefix(out, "Not deleted: the user said no.") {
		t.Fatalf("result: %s", out)
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s went without a card: %v", d, err)
		}
	}
}

// A profile known only by its folder (its line in browser-profiles.json lost) can still be deleted.
func TestForgetProfileFolderOnly(t *testing.T) {
	_, _, dirs := forgetSetup(t, nil, true)
	profileForget("work-2")
	out := (&App{}).tabsForgetProfile("work-2")
	if !strings.HasPrefix(out, "Deleted profile work-2:") {
		t.Fatalf("result: %s", out)
	}
	for _, d := range dirs {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("%s is still there", d)
		}
	}
}

func TestForgetProfileChromiumDisposesContext(t *testing.T) {
	profHome(t)
	var calls []string
	cdpBrowserCallHook = func(_ context.Context, _ string, method string, params any) (json.RawMessage, error) {
		calls = append(calls, method)
		return json.RawMessage(`{}`), nil
	}
	defer func() { cdpBrowserCallHook = nil }()
	cdpProfs.mu.Lock()
	cdpProfsForLocked("http://127.0.0.1:1")
	cdpProfs.ctxByKey["work-2"] = "CTX1"
	cdpProfs.keyByCtx["CTX1"] = "work-2"
	cdpProfs.mu.Unlock()
	if err := chromiumForgetProfile("work-2"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "Target.disposeBrowserContext" {
		t.Fatalf("calls: %v", calls)
	}
	cdpProfs.mu.Lock()
	_, still := cdpProfs.ctxByKey["work-2"]
	cdpProfs.mu.Unlock()
	if still {
		t.Fatal("the context is still kept")
	}
	calls = nil
	if err := chromiumForgetProfile("never-opened"); err != nil || len(calls) != 0 {
		t.Fatalf("a profile with no context made calls: %v %v", calls, err)
	}
}
