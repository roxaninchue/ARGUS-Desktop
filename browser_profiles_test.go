package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// resetProfilesForTest forgets the profiles a test before this one knew (each test has its own ARGUS_HOME).
func resetProfilesForTest(t *testing.T) {
	t.Helper()
	reset := func() {
		browserProfs.mu.Lock()
		browserProfs.loaded, browserProfs.named, browserProfs.eph = false, nil, nil
		browserProfs.mu.Unlock()
		sessProfiles.mu.Lock()
		sessProfiles.m = nil
		sessProfiles.mu.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

func profHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("ARGUS_HOME", home)
	resetProfilesForTest(t)
	return home
}

func TestValidProfileName(t *testing.T) {
	good := map[string]string{"work-2": "work-2", "Work-2": "work-2", " a ": "a", "x_1": "x_1", "0": "0",
		strings.Repeat("a", profNameMax): strings.Repeat("a", profNameMax), "acct-b": "acct-b", "con1": "con1"}
	for in, want := range good {
		got, err := validProfileName(in)
		if err != nil || got != want {
			t.Errorf("validProfileName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{"", "  ", "../x", "..", ".", "a/b", `a\b`, "a.b", "c:", "-x", "_x", "a b", "ä", "work\x00", "a\nb",
		strings.Repeat("a", profNameMax+1), "default", "Main", "shared", "new", "ephemeral", "temp", "private", "isolated",
		"incognito", "tmp-12345678", "tmp-x", "con", "NUL", "com1", "LPT9", "aux", "/etc", `C:\Users`, "%2e%2e", "~root"}
	for _, in := range bad {
		if got, err := validProfileName(in); err == nil {
			t.Errorf("validProfileName(%q) = %q, want an error", in, got)
		}
	}
}

func TestParseProfileArg(t *testing.T) {
	profHome(t)
	if r, err := parseProfileArg(""); err != nil || r.Kind != profUnset {
		t.Fatalf("empty: %+v %v", r, err)
	}
	for _, w := range []string{"default", "Default", " main ", "shared"} {
		if r, err := parseProfileArg(w); err != nil || r.Kind != profDefault || r.Key != profMain {
			t.Fatalf("%q: %+v %v", w, r, err)
		}
	}
	seen := map[string]bool{}
	for _, w := range []string{"new", "NEW", "ephemeral", "temp", "private", "isolated", "incognito", "fresh"} {
		r, err := parseProfileArg(w)
		if err != nil || r.Kind != profEphemeral || !r.New || !isEphemeralKey(r.Key) || seen[r.Key] {
			t.Fatalf("%q: %+v %v", w, r, err)
		}
		seen[r.Key] = true
	}
	r, err := parseProfileArg("Work-2")
	if err != nil || r.Kind != profNamed || r.Key != "work-2" || r.New {
		t.Fatalf("named: %+v %v", r, err)
	}
	if _, err := parseProfileArg("../../etc"); err == nil {
		t.Fatal("a path was taken as a profile")
	}
	// A throwaway id is taken only while it is live.
	key := newEphemeralKey()
	if _, err := parseProfileArg(key); err == nil || !strings.Contains(err.Error(), "gone") {
		t.Fatalf("an unknown throwaway id: %v", err)
	}
	profileTouch(key)
	if r, err := parseProfileArg(strings.ToUpper(key)); err != nil || r.Key != key || r.New || r.Kind != profEphemeral {
		t.Fatalf("live throwaway id: %+v %v", r, err)
	}
	profileGone(key)
	if _, err := parseProfileArg(key); err == nil {
		t.Fatal("a gone throwaway id was taken")
	}
	if _, err := parseProfileArg("tmp-zz"); err == nil || !strings.Contains(err.Error(), "isn't a throwaway") {
		t.Fatalf("a malformed throwaway id: %v", err)
	}
}

func TestProfileCaps(t *testing.T) {
	profHome(t)
	for i := 0; i < profEphMax; i++ {
		profileTouch(newEphemeralKey())
	}
	if _, err := parseProfileArg("new"); err == nil {
		t.Fatal("more throwaway profiles than the cap")
	}
	for i := 0; i < profNamedMax; i++ {
		profileTouch("p" + strings.Repeat("x", i%3) + string(rune('a'+i%26)) + string(rune('a'+i/26)))
	}
	if namedCount() != profNamedMax {
		t.Fatalf("named = %d", namedCount())
	}
	if _, err := parseProfileArg("one-more"); err == nil {
		t.Fatal("more named profiles than the cap")
	}
	if _, err := parseProfileArg("paa"); err != nil {
		t.Fatalf("an existing named profile is refused at the cap: %v", err)
	}
}

func TestProfileDirStaysInside(t *testing.T) {
	home := profHome(t)
	root := filepath.Join(home, "browser-profiles")
	d, err := profileDir("webkit", "work-2")
	if err != nil || d != filepath.Join(root, "webkit", "work-2") {
		t.Fatalf("named dir %q %v", d, err)
	}
	k := newEphemeralKey()
	if d, err := profileDir("webview2", k); err != nil || d != filepath.Join(root, "webview2-ephemeral", k) {
		t.Fatalf("throwaway dir %q %v", d, err)
	}
	for _, key := range []string{profMain, "..", "../x", "a/b", "Work-2", "default", "tmp-123"} {
		if d, err := profileDir("webkit", key); err == nil {
			t.Errorf("profileDir(%q) = %q, want an error", key, d)
		}
	}
	for _, eng := range []string{"", "../x", "a/b", "WEB"} {
		if d, err := profileDir(eng, "work-2"); err == nil {
			t.Errorf("profileDir engine %q = %q", eng, d)
		}
	}
	// The default profile keeps the folders it always had: nothing here names them.
	for _, legacy := range []string{"browser-webkit", "browser-webview2", "browser"} {
		if strings.Contains(d, legacy+string(filepath.Separator)) {
			t.Errorf("profile folder %q is inside the default profile's %s", d, legacy)
		}
	}
}

func TestSweepEphemeralDirs(t *testing.T) {
	home := profHome(t)
	root := filepath.Join(home, "browser-profiles")
	mk := func(p ...string) string {
		d := filepath.Join(append([]string{root}, p...)...)
		if err := os.MkdirAll(filepath.Join(d, "EBWebView", "Default"), 0o700); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(d, "EBWebView", "Default", "Cookies"), []byte("x"), 0o600)
		return d
	}
	e1 := mk("webview2-ephemeral", "tmp-0123abcd")
	e2 := mk("webkit-ephemeral", "tmp-89abcdef")
	keepOdd := mk("webview2-ephemeral", "keep-me")
	keepNamed := mk("webview2", "tmp-0123abcd") // a folder named like an id, but under the named folder: left alone
	keepWork := mk("webkit", "work-2")
	if n := sweepEphemeralDirs(root); n != 2 {
		t.Fatalf("swept %d, want 2", n)
	}
	for _, d := range []string{e1, e2} {
		if _, err := os.Stat(d); !os.IsNotExist(err) {
			t.Errorf("%s survived the sweep", d)
		}
	}
	for _, d := range []string{keepOdd, keepNamed, keepWork} {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s was swept: %v", d, err)
		}
	}
	if n := sweepEphemeralDirs(filepath.Join(home, "nope")); n != 0 {
		t.Fatalf("a missing root swept %d", n)
	}
}

func TestRemoveAllRetry(t *testing.T) {
	home := profHome(t)
	if err := removeAllRetry(home, 1, time.Millisecond); err == nil {
		t.Fatal("removed a folder outside the profiles root")
	}
	if err := removeAllRetry(filepath.Join(home, "browser-profiles"), 1, time.Millisecond); err == nil {
		t.Fatal("removed the profiles root itself")
	}
	if err := removeAllRetry(filepath.Join(home, "browser-profiles", "..", "x"), 1, time.Millisecond); err == nil {
		t.Fatal("removed a folder through ..")
	}
	d, _ := profileDir("webview2", newEphemeralKey())
	_ = os.MkdirAll(filepath.Join(d, "a", "b"), 0o700)
	if err := removeAllRetry(d, 3, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d); !os.IsNotExist(err) {
		t.Fatal("still there")
	}
	if err := removeAllRetry(d, 1, time.Millisecond); err != nil { // already gone: fine
		t.Fatal(err)
	}
}

func TestNamedProfilesPersist(t *testing.T) {
	home := profHome(t)
	profileTouch("work-2")
	profileTouch("acct-b")
	profileTouch(newEphemeralKey()) // never written
	raw, err := os.ReadFile(filepath.Join(home, "browser-profiles.json"))
	if err != nil {
		t.Fatal(err)
	}
	var list []profileMeta
	if json.Unmarshal(raw, &list) != nil || len(list) != 2 || list[0].Name != "acct-b" || list[1].Name != "work-2" {
		t.Fatalf("file: %s", raw)
	}
	// A hand-edited file with a path in it: the bad entry is dropped on load.
	list = append(list, profileMeta{Name: "../../evil"}, profileMeta{Name: "Upper"})
	raw, _ = json.Marshal(list)
	_ = os.WriteFile(filepath.Join(home, "browser-profiles.json"), raw, 0o600)
	browserProfs.mu.Lock()
	browserProfs.loaded = false
	browserProfs.mu.Unlock()
	got := listProfiles(nil)
	var names []string
	for _, p := range got {
		if p.Kind != "ephemeral" { // throwaway profiles live in memory only, and stay live across a reload
			names = append(names, p.Name+":"+p.Kind)
		}
	}
	if strings.Join(names, ",") != "default:default,acct-b:named,work-2:named" {
		t.Fatalf("profiles after reload: %v", names)
	}
}

func TestListProfilesGroupsTabs(t *testing.T) {
	profHome(t)
	k := newEphemeralKey()
	profileTouch("work-2")
	profileTouch(k)
	tabs := []BrowserTab{{ID: "1"}, {ID: "2", Profile: "work-2"}, {ID: "3", Profile: "work-2"}, {ID: "4", Profile: k}, {ID: "5", Profile: "odd"}}
	got := listProfiles(tabs)
	want := map[string]string{"default": "1", "work-2": "2,3", k: "4", "odd": "5"}
	if len(got) != 4 || got[0].Kind != "default" || !got[0].Shared || !got[0].Kept {
		t.Fatalf("list: %+v", got)
	}
	for _, p := range got {
		if strings.Join(p.Tabs, ",") != want[p.Name] {
			t.Errorf("%s tabs %v, want %s", p.Name, p.Tabs, want[p.Name])
		}
		if p.Kind == "ephemeral" && p.Kept {
			t.Errorf("a throwaway profile is marked kept")
		}
	}
	if !profileInUse("work-2", tabs) || profileInUse("gone", tabs) {
		t.Fatal("profileInUse")
	}
}

func TestProfileLabelsAndNotes(t *testing.T) {
	k := "tmp-0123abcd"
	if profileLabel("") != "default" || profileLabel("work-2") != "work-2" || profileLabel(k) != k+" (throwaway)" {
		t.Fatal("labels")
	}
	if profileKindOf("") != "default" || profileKindOf(k) != "ephemeral" || profileKindOf("x") != "named" {
		t.Fatal("kinds")
	}
	f := newProfTabs()
	if n := profileOpenNote(f, "1", profileReq{Kind: profUnset}); n != "" {
		t.Fatalf("a plain open in the default profile has a note: %q", n)
	}
	if n := profileOpenNote(f, "1", profileReq{Kind: profDefault}); !strings.Contains(n, "profile default") {
		t.Fatalf("default note %q", n)
	}
	id, _ := f.NewTabIn("about:blank", k, true)
	if n := profileOpenNote(f, id, profileReq{Kind: profEphemeral, Key: k, New: true}); !strings.Contains(n, "in tab "+id) || !strings.Contains(n, `profile "`+k+`"`) {
		t.Fatalf("new note %q", n)
	}
	// A plain open that lands in a tab of a named profile still says so.
	id2, _ := f.NewTabIn("about:blank", "work-2", true)
	if n := profileOpenNote(f, id2, profileReq{Kind: profUnset}); !strings.Contains(n, "profile work-2") {
		t.Fatalf("plain open in a named tab: %q", n)
	}
	if got := addOpenNote("Opened https://a\nPage: x", " in tab 3, profile work-2"); got != "Opened https://a in tab 3, profile work-2\nPage: x" {
		t.Fatalf("addOpenNote %q", got)
	}
	if got := addOpenNote("Couldn't load", " in tab 3"); !strings.HasPrefix(got, "in tab 3\n") {
		t.Fatalf("addOpenNote other %q", got)
	}
}

// profTabs is fakeTabs whose tabs live in profiles.
type profTabs struct {
	*fakeTabs
	mu    sync.Mutex
	opens []string // "profile front" of each NewTabIn
}

func newProfTabs() *profTabs { return &profTabs{fakeTabs: newFakeTabs()} }

func (p *profTabs) NewTabIn(u, key string, front bool) (string, error) {
	id := p.add(firstNonEmpty(u, "about:blank"), front)
	p.fakeTabs.mu.Lock()
	for i := range p.tabs {
		if p.tabs[i].ID == id {
			p.tabs[i].Profile = key
		}
	}
	p.fakeTabs.mu.Unlock()
	p.mu.Lock()
	if front {
		p.opens = append(p.opens, key+" front")
	} else {
		p.opens = append(p.opens, key+" behind")
	}
	p.mu.Unlock()
	return id, nil
}

func (p *profTabs) TabProfile(id string) (string, bool) {
	tabs, _, _ := p.Tabs()
	for _, t := range tabs {
		if t.ID == id {
			return t.Profile, true
		}
	}
	return "", false
}

func TestOpenInProfileChoosesTheTab(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	f := newProfTabs() // tab 1: the user's inbox, in front
	// No profile: today's rule (a new tab over the user's page, in the default profile).
	id, err := nativeOpenInProfile(f, "https://a.example/", profileReq{Kind: profUnset})
	if err != nil || id == "1" {
		t.Fatalf("plain open: %s %v", id, err)
	}
	if p, _ := f.TabProfile(id); p != profMain {
		t.Fatalf("plain open's new tab is in %q", p)
	}
	// Same tab again with no profile: navigated in place.
	if id2, _ := nativeOpenInProfile(f, "https://b.example/", profileReq{Kind: profUnset}); id2 != id {
		t.Fatalf("plain open moved tabs %s -> %s", id, id2)
	}
	// A named profile: a new tab in it, in front.
	w, err := nativeOpenInProfile(f, "https://c.example/", profileReq{Kind: profNamed, Key: "work-2"})
	if err != nil || w == id {
		t.Fatalf("named: %s %v", w, err)
	}
	// The same profile and site again: the same tab.
	if w2, _ := nativeOpenInProfile(f, "https://c.example/next", profileReq{Kind: profNamed, Key: "work-2"}); w2 != w {
		t.Fatalf("same profile and site opened another tab %s -> %s", w, w2)
	}
	// With no profile now: it carries on in the tab it is in, work-2 included.
	if w3, _ := nativeOpenInProfile(f, "https://e.example/", profileReq{Kind: profUnset}); w3 != w {
		t.Fatalf("plain open left the work-2 tab")
	}
	// default, asked for by name: back to a default tab (a new one: the tab in front is work-2's).
	d, _ := nativeOpenInProfile(f, "https://f.example/", profileReq{Kind: profDefault, Key: profMain})
	if p, _ := f.TabProfile(d); d == w || p != profMain {
		t.Fatalf("default: tab %s in %q", d, p)
	}
	// new: always a new tab, even from a tab of the same (fresh) profile.
	k := newEphemeralKey()
	e1, _ := nativeOpenInProfile(f, "https://g.example/", profileReq{Kind: profEphemeral, Key: k, New: true})
	k2 := newEphemeralKey()
	e2, _ := nativeOpenInProfile(f, "https://h.example/", profileReq{Kind: profEphemeral, Key: k2, New: true})
	if e1 == e2 || !ephemeralLive(k) || !ephemeralLive(k2) {
		t.Fatalf("throwaway tabs %s %s", e1, e2)
	}
	if !namedExists("work-2") {
		t.Fatal("the named profile wasn't recorded")
	}
	// The user's own page was never navigated.
	for _, n := range f.navs {
		if strings.HasPrefix(n, "1 ") {
			t.Fatalf("the user's tab was navigated: %v", f.navs)
		}
	}
	// A browser that keeps one profile refuses a profile instead of ignoring it.
	plain := newFakeTabs()
	if _, err := nativeOpenInProfile(plain, "https://x.example/", profileReq{Kind: profNamed, Key: "work-2"}); err == nil || !strings.Contains(err.Error(), "one profile") {
		t.Fatalf("a one-profile browser: %v", err)
	}
	if _, err := nativeOpenInProfile(plain, "https://x.example/", profileReq{Kind: profUnset}); err != nil {
		t.Fatalf("a one-profile browser, no profile: %v", err)
	}
}

func resetAgentTabs(t *testing.T) {
	t.Helper()
	agentTabs.mu.Lock()
	agentTabs.owned, agentTabs.pending = nil, false
	agentTabs.mu.Unlock()
	t.Cleanup(func() {
		agentTabs.mu.Lock()
		agentTabs.owned, agentTabs.pending = nil, false
		agentTabs.mu.Unlock()
	})
}

func TestNativeOpenProfileArg(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	f := newProfTabs()
	ctx := context.Background()
	out, _, err := nativeWebDo(ctx, f, "open", map[string]any{"url": "https://a.example/", "profile": "work-2"})
	if err != nil || !strings.Contains(out, "profile work-2") {
		t.Fatalf("open with profile: %q %v", out, err)
	}
	if _, _, err := nativeWebDo(ctx, f, "open", map[string]any{"url": "https://a.example/", "profile": "../x"}); err == nil || !strings.Contains(err.Error(), "not opened") {
		t.Fatalf("bad profile: %v", err)
	}
	out, _, _ = nativeWebDo(ctx, f, "tabs", nil)
	if !strings.Contains(out, "[profile work-2]") {
		t.Fatalf("tabs list: %s", out)
	}
}

func TestTaskTabOpensInSessionProfile(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	f := newProfTabs()
	setSessionProfile("acct-b", "acct-b", false)
	setSessionProfile("plain", "", true)
	defer setTaskTab("acct-b", "")
	defer setTaskTab("plain", "")
	nb, err := browserFor(withBrowserTask(context.Background(), "acct-b"), f)
	if err != nil {
		t.Fatal(err)
	}
	id := taskTabOf("acct-b")
	if p, _ := f.TabProfile(id); p != "acct-b" || len(f.opens) != 1 || f.opens[0] != "acct-b behind" {
		t.Fatalf("task tab %s in %q, opens %v", id, p, f.opens)
	}
	if _, cur, _ := f.fakeTabs.Tabs(); cur != "1" {
		t.Fatalf("the task's tab came to the front (%s)", cur)
	}
	// browser_open with another profile from the task: a new tab behind, which becomes the session's.
	if _, err := nativeOpenInProfile(nb, "https://x.example/", profileReq{Kind: profNamed, Key: "other"}); err != nil {
		t.Fatal(err)
	}
	if nid := taskTabOf("acct-b"); nid == id || f.opens[len(f.opens)-1] != "other behind" {
		t.Fatalf("session tab %s -> %s, opens %v", id, nid, f.opens)
	}
	// A session with no profile opens behind in the default profile, as before.
	if _, err := browserFor(withBrowserTask(context.Background(), "plain"), f); err != nil {
		t.Fatal(err)
	}
	if p, _ := f.TabProfile(taskTabOf("plain")); p != profMain {
		t.Fatalf("plain session tab in %q", p)
	}
	// A session whose old tab is in another profile than the one now asked for gets a tab of its own.
	old := taskTabOf("plain")
	setSessionProfile("plain", "work-9", false)
	if _, err := browserFor(withBrowserTask(context.Background(), "plain"), f); err != nil {
		t.Fatal(err)
	}
	if nid := taskTabOf("plain"); nid == old {
		t.Fatal("a session kept a tab of another profile")
	}
	// On a browser without profiles, a task with a profile is refused rather than run in the default one.
	setSessionProfile("x", "work-9", false)
	defer setTaskTab("x", "")
	if _, err := browserFor(withBrowserTask(context.Background(), "x"), newFakeTabs()); err == nil {
		t.Fatal("a profile task ran in a one-profile browser")
	}
}

// The tools keep their old shape: every profile argument is optional and nothing that was required changed.
func TestProfileToolSchemasBackCompat(t *testing.T) {
	props := func(name string) (map[string]any, []string) {
		for _, tl := range append(append(pureBrowserTools(), pureBTabsTools()...), pureBrowserTaskTool()) {
			if tl.Function.Name == name {
				p := tl.Function.Parameters
				return p["properties"].(map[string]any), p["required"].([]string)
			}
		}
		t.Fatalf("no tool %s", name)
		return nil, nil
	}
	for name, req := range map[string]string{pureBOpenName: "url", pureBrowserTaskName: "goal"} {
		p, r := props(name)
		if _, ok := p["profile"]; !ok {
			t.Errorf("%s has no profile", name)
		}
		if strings.Join(r, ",") != req {
			t.Errorf("%s requires %v, want %s", name, r, req)
		}
	}
	p, r := props(pureBTabsName)
	enum := p["action"].(map[string]any)["enum"].([]string)
	if strings.Join(enum, ",") != "list,close,profiles,forget_profile" || len(r) != 0 {
		t.Fatalf("browser_tabs: %v %v", enum, r)
	}
	// Other agents' names for the profile argument reach browser_open.
	got := pureBrowserArgsFor(pureBOpenName, `{"url":"a.com","profile_name":"work-2"}`)
	if !strings.Contains(got, `"profile":"work-2"`) {
		t.Fatalf("args: %s", got)
	}
	if got := pureBrowserArgsFor(pureBOpenName, `{"url":"a.com"}`); strings.Contains(got, "profile") {
		t.Fatalf("a profile appeared from nowhere: %s", got)
	}
}

func TestBrowserTabsProfilesAction(t *testing.T) {
	profHome(t)
	k := newEphemeralKey()
	profileTouch(k)
	profileTouch("work-2")
	tabsViewHook = func() BrowserView {
		return BrowserView{OK: true, Current: "1", Tabs: []BrowserTab{{ID: "1", URL: "https://a/", Title: "A"},
			{ID: "2", URL: "https://b/", Title: "B", Profile: "work-2"}, {ID: "3", URL: "https://c/", Title: "C", Profile: k}}}
	}
	tabLookHook = func(context.Context, string) (tabLook, bool) { return tabLook{}, false }
	defer func() { tabsViewHook, tabLookHook = nil, nil }()
	a := &App{}
	out := a.pureTabsRun(context.Background(), map[string]any{"action": "profiles"})
	for _, want := range []string{"- default · the shared main profile", "tabs 1", "- work-2 · isolated, kept", "tabs 2", "- " + k + " · isolated, throwaway", "tabs 3"} {
		if !strings.Contains(out, want) {
			t.Errorf("profiles lacks %q:\n%s", want, out)
		}
	}
	list := a.pureTabsRun(context.Background(), map[string]any{"action": "list"})
	if !strings.Contains(list, "profile work-2") || !strings.Contains(list, "profile "+k+" (throwaway)") {
		t.Fatalf("list:\n%s", list)
	}
	if l1 := strings.Split(list, "\n")[1]; strings.Contains(l1, "profile") {
		t.Fatalf("a default tab's line talks about profiles: %s", l1)
	}
}

func TestBrowserTaskProfileArg(t *testing.T) {
	profHome(t)
	a := &App{} // refused before anything starts, so no agents are needed
	for in, want := range map[string]string{
		`{"goal":"x","profile":"../../x"}`:      "Not started: profile:",
		`{"goal":"x","profile":"tmp-0000aaaa"}`: "Not started: profile: throwaway profile tmp-0000aaaa is gone",
	} {
		if got := a.browserTaskStart(nil, in); !strings.HasPrefix(got, want) {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestProfileStoreUUID(t *testing.T) {
	re := regexp.MustCompile(`^[0-9A-F]{8}-[0-9A-F]{4}-5[0-9A-F]{3}-[89AB][0-9A-F]{3}-[0-9A-F]{12}$`)
	a, b := profileStoreUUID("work-2"), profileStoreUUID("acct-b")
	if !re.MatchString(a) || !re.MatchString(b) || a == b || a != profileStoreUUID("work-2") {
		t.Fatalf("uuids %s %s", a, b)
	}
	if a == "A9605B20-47F2-4D4B-9C1E-73A6B2002801" { // the default profile's store (browser_native_darwin.m)
		t.Fatal("a named profile has the default store's identifier")
	}
}

func resetBrowserSess(t *testing.T) {
	t.Helper()
	reset := func() {
		browserSess.mu.Lock()
		browserSess.restored, browserSess.sleeping, browserSess.next, browserSess.last = false, nil, 0, ""
		browserSess.mu.Unlock()
	}
	reset()
	t.Cleanup(reset)
}

// Tabs come back after a restart in their named profiles; a throwaway profile's tab isn't kept (its profile is gone).
func TestSavedTabsKeepTheirProfile(t *testing.T) {
	home := profHome(t)
	resetBrowserSess(t)
	browserSess.restored = true
	k := newEphemeralKey()
	saveBrowserTabs(BrowserView{Current: "2", Tabs: []BrowserTab{
		{ID: "1", URL: "https://a.example/", Title: "A"},
		{ID: "2", URL: "https://b.example/", Title: "B", Profile: "work-2"},
		{ID: "3", URL: "https://c.example/", Title: "C", Profile: k},
	}})
	raw, err := os.ReadFile(filepath.Join(home, "browser-tabs.json"))
	if err != nil {
		t.Fatal(err)
	}
	var st savedTabs
	if json.Unmarshal(raw, &st) != nil || len(st.Tabs) != 2 || st.Current != 1 || st.Tabs[1].Profile != "work-2" || st.Tabs[0].Profile != "" {
		t.Fatalf("saved: %s", raw)
	}

	resetBrowserSess(t)
	f := newProfTabs()
	f.tabs = []BrowserTab{{ID: "1", URL: "about:blank"}}
	restoreBrowserTabs(f)
	tabs, cur, _ := f.Tabs()
	if len(tabs) != 1 || tabs[0].URL != "https://b.example/" || tabs[0].Profile != "work-2" || cur != tabs[0].ID {
		t.Fatalf("front tab after restore: %+v (cur %s)", tabs, cur)
	}
	if len(f.closed) != 1 || f.closed[0] != "1" {
		t.Fatalf("the blank tab it replaced: closed %v", f.closed)
	}
	sl := withSleeping(nil)
	if len(sl) != 1 || sl[0].URL != "https://a.example/" || sl[0].Profile != profMain {
		t.Fatalf("sleeping: %+v", sl)
	}
	if u, p, ok := wakeTabIn(sl[0].ID); !ok || u != "https://a.example/" || p != profMain {
		t.Fatalf("wake: %s %s %v", u, p, ok)
	}

	// A hand-edited file can't smuggle a path in as a profile.
	resetBrowserSess(t)
	bad, _ := json.Marshal(savedTabs{Tabs: []savedTab{{URL: "https://a.example/"}, {URL: "https://d.example/", Profile: "../../x"}}})
	_ = os.WriteFile(filepath.Join(home, "browser-tabs.json"), bad, 0o600)
	g := newProfTabs()
	g.tabs = []BrowserTab{{ID: "1", URL: "about:blank"}}
	restoreBrowserTabs(g)
	if sl := withSleeping(nil); len(sl) != 1 || sl[0].Profile != profMain {
		t.Fatalf("bad profile restored: %+v", sl)
	}
	if len(g.opens) != 0 {
		t.Fatalf("a profile tab was opened: %v", g.opens)
	}
}

// The Chrome-family engine's profile bookkeeping, against a stand-in for the browser's DevTools calls.
func TestCDPProfileContexts(t *testing.T) {
	profHome(t)
	var mu sync.Mutex
	var calls []string
	n := 0
	cdpBrowserCallHook = func(_ context.Context, base, method string, params any) (json.RawMessage, error) {
		mu.Lock()
		defer mu.Unlock()
		calls = append(calls, method)
		switch method {
		case "Target.createBrowserContext":
			n++
			return json.RawMessage(`{"browserContextId":"CTX` + string(rune('0'+n)) + `"}`), nil
		case "Target.getTargets":
			return json.RawMessage(`{"targetInfos":[{"targetId":"P1","browserContextId":"DEF"},{"targetId":"P2","browserContextId":"CTX1"},{"targetId":"P3","browserContextId":"CTX2"}]}`), nil
		}
		return json.RawMessage(`{}`), nil
	}
	defer func() { cdpBrowserCallHook = nil }()
	cdpProfs.mu.Lock()
	cdpProfs.base = ""
	cdpProfs.mu.Unlock()
	ctx := context.Background()
	base := "http://127.0.0.1:1"
	// No profile other than the default: the browser is never asked anything.
	if got := cdpTabProfiles(ctx, base, []webTarget{{ID: "P1"}}); got["P1"] != "" || len(calls) != 0 {
		t.Fatalf("default only: %v %v", got, calls)
	}
	w, _ := cdpProfileContext(ctx, base, "work-2")
	w2, _ := cdpProfileContext(ctx, base, "work-2")
	k := newEphemeralKey()
	profileTouch(k)
	e, _ := cdpProfileContext(ctx, base, k)
	if w != "CTX1" || w2 != w || e != "CTX2" {
		t.Fatalf("contexts %s %s %s", w, w2, e)
	}
	if d, _ := cdpProfileContext(ctx, base, profMain); d != "" {
		t.Fatal("the default profile got a context")
	}
	pages := []webTarget{{ID: "P1"}, {ID: "P2"}, {ID: "P3"}}
	got := cdpTabProfiles(ctx, base, pages)
	if got["P1"] != "" || got["P2"] != "work-2" || got["P3"] != k {
		t.Fatalf("tab profiles %v", got)
	}
	// P3 closed: its throwaway context is disposed and forgotten; work-2 (named) stays even with no tab.
	calls = nil
	cdpSweepProfiles(ctx, base, []webTarget{{ID: "P1"}})
	if strings.Join(calls, ",") != "Target.disposeBrowserContext" || ephemeralLive(k) {
		t.Fatalf("sweep: %v (live %v)", calls, ephemeralLive(k))
	}
	if again, _ := cdpProfileContext(ctx, base, "work-2"); again != "CTX1" {
		t.Fatalf("the named profile's context was dropped: %s", again)
	}
	// A tab being opened right now (not yet in the browser's list) keeps its throwaway context alive.
	k2 := newEphemeralKey()
	profileTouch(k2)
	c2, _ := cdpProfileContext(ctx, base, k2)
	cdpProfs.mu.Lock()
	cdpProfs.ofTarget["P9"] = c2
	cdpProfs.unseen["P9"] = time.Now()
	cdpProfs.mu.Unlock()
	cdpSweepProfiles(ctx, base, []webTarget{{ID: "P1"}})
	if !ephemeralLive(k2) {
		t.Fatal("a throwaway profile was disposed while its first tab was opening")
	}
	// A restarted browser (another address) has none of the old contexts.
	if d, _ := cdpProfileContext(ctx, "http://127.0.0.1:2", "work-2"); d == "CTX1" {
		t.Fatal("a context outlived its browser")
	}
	if ephemeralLive(k2) {
		t.Fatal("a throwaway profile outlived its browser")
	}
}
