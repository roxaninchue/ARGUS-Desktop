package main

import (
	"context"
	"strings"
	"testing"
)

// browser_open's new_tab: a fresh tab every time, even when a tab of Argus's is already on that site (or page).
func TestOpenNewTabForcesAFreshTab(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newProfTabs() // tab 1: the user's page, in front

	// No profile: the second open of the same site would go on in the agent's tab; new_tab opens another.
	a, err := nativeOpenFor(f, "https://shop.example/list", profileReq{Kind: profUnset}, "")
	if err != nil {
		t.Fatal(err)
	}
	if again, _ := nativeOpenFor(f, "https://shop.example/item/1", profileReq{Kind: profUnset}, ""); again != a {
		t.Fatalf("without new_tab the same site went to %s, not %s", again, a)
	}
	b, err := nativeOpenFor(f, "https://shop.example/item/2", profileReq{Kind: profUnset, NewTab: true}, "")
	if err != nil || b == a || b == "1" {
		t.Fatalf("new_tab reused a tab: %s (agent's %s) %v", b, a, err)
	}
	// Even the very page that is open already gets a fresh tab.
	c, _ := nativeOpenFor(f, "https://shop.example/item/2", profileReq{Kind: profUnset, NewTab: true}, "")
	if c == b || c == a {
		t.Fatalf("new_tab on an open page reused %s", c)
	}
	if !isAgentTab(b) || !isAgentTab(c) {
		t.Fatal("a new_tab tab isn't marked Argus's")
	}

	// In a profile: same site in the profile would be reused; new_tab opens a second tab in that profile.
	req := profileReq{Kind: profNamed, Key: "work-2"}
	p1, err := nativeOpenInProfile(f, "https://mail.example/inbox", req)
	if err != nil {
		t.Fatal(err)
	}
	req.NewTab = true
	p2, err := nativeOpenInProfile(f, "https://mail.example/inbox", req)
	if err != nil || p2 == p1 {
		t.Fatalf("new_tab in a profile reused %s: %v", p2, err)
	}
	if p, _ := f.TabProfile(p2); p != "work-2" {
		t.Fatalf("the new tab is in profile %q", p)
	}
}

// new_tab still keeps within Argus's tab cap.
func TestOpenNewTabKeepsTheCap(t *testing.T) {
	resetAgentTabs(t)
	resetOwnerTabs(t)
	agentTabCapHook = func() int { return 2 }
	defer func() { agentTabCapHook = nil }()
	f := newFakeTabs()
	for i := 0; i < 2; i++ {
		if _, err := nativeOpenFor(f, "https://a.example/", profileReq{Kind: profUnset, NewTab: true}, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := nativeOpenFor(f, "https://a.example/", profileReq{Kind: profUnset, NewTab: true}, ""); err == nil {
		t.Fatal("new_tab opened past the cap")
	}
}

// The argument reaches the browser from browser_open, and other agents' names for it are read.
func TestOpenNewTabArgument(t *testing.T) {
	for in, want := range map[string]bool{
		`{"url":"a.com","new_tab":true}`:     true,
		`{"url":"a.com","newTab":"true"}`:    true,
		`{"url":"a.com","new_window":1}`:     true,
		`{"action":"new_tab","url":"a.com"}`: true,
		`{"url":"a.com","new_tab":false}`:    false,
		`{"url":"a.com"}`:                    false,
	} {
		got := pureBrowserArgsFor(pureBOpenName, in)
		if strings.Contains(got, `"new_tab":true`) != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
	a, s, fb := pureBrowserApp(t, "auto")
	var seen map[string]any
	inner := pureBrowserHook
	pureBrowserHook = func(ctx context.Context, act string, args map[string]any) string {
		if act == "open" {
			seen = args
		}
		return inner(ctx, act, args)
	}
	_ = fb
	out := brun(a, context.Background(), s, pureBOpenName, map[string]any{"url": "https://a.example/", "new_tab": true})
	if seen == nil || seen["new_tab"] != true {
		t.Fatalf("new_tab didn't reach the browser: %v (%s)", seen, out)
	}
	seen = nil
	brun(a, context.Background(), s, pureBOpenName, map[string]any{"url": "https://b.example/"})
	if _, ok := seen["new_tab"]; ok {
		t.Fatalf("new_tab appeared from nowhere: %v", seen)
	}
	// The schema has it, optional.
	for _, tl := range pureBrowserTools() {
		if tl.Function.Name == pureBOpenName {
			if _, ok := tl.Function.Parameters["properties"].(map[string]any)["new_tab"]; !ok {
				t.Fatal("browser_open has no new_tab")
			}
		}
	}
}
