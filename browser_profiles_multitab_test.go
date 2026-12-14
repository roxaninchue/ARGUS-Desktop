package main

import (
	"strings"
	"testing"
)

// Two sites in one profile stay open side by side (Finn, 2026-12-14): browser_open of a second site in a profile
// that already has a tab opens a second tab in it instead of navigating the first away. The same site goes on in
// its tab, and a browser task keeps its one tab.
func TestSameProfileOpensSecondTabForAnotherSite(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	f := newProfTabs() // tab 1: the user's page, in front
	req := profileReq{Kind: profNamed, Key: "work-2"}

	inbox, err := nativeOpenInProfile(f, "https://tmaily.example/inbox", req)
	if err != nil {
		t.Fatal(err)
	}
	hark, err := nativeOpenInProfile(f, "https://hark.example/", req)
	if err != nil {
		t.Fatal(err)
	}
	if hark == inbox {
		t.Fatalf("the second site navigated the profile's first tab %s", inbox)
	}
	if p, _ := f.TabProfile(hark); p != "work-2" {
		t.Fatalf("the second tab is in %q", p)
	}
	tabs, _, _ := f.Tabs()
	urls := map[string]string{}
	for _, tb := range tabs {
		urls[tb.ID] = tb.URL
	}
	if urls[inbox] != "https://tmaily.example/inbox" || !strings.HasPrefix(urls[hark], "https://hark.example") {
		t.Fatalf("both pages should be live: %v", urls)
	}

	// The same site again goes on in its own tab, whichever tab is in front.
	if again, _ := nativeOpenInProfile(f, "https://tmaily.example/inbox?page=2", req); again != inbox {
		t.Fatalf("tmaily again opened %s, its tab is %s", again, inbox)
	}
	if again, _ := nativeOpenInProfile(f, "https://www.hark.example/chat", req); again != hark {
		t.Fatalf("hark again opened %s, its tab is %s", again, hark)
	}
	if tabs, _, _ := f.Tabs(); len(tabs) != 3 {
		t.Fatalf("%d tabs, want the user's and one per site", len(tabs))
	}
	// Opening a page that is already open doesn't reload it.
	before := len(f.navs)
	if again, _ := nativeOpenInProfile(f, "https://www.hark.example/chat", req); again != hark || len(f.navs) != before {
		t.Fatalf("an open page was reloaded: %v", f.navs[before:])
	}
}

func TestProfileTabFits(t *testing.T) {
	for _, c := range []struct {
		at, u string
		want  bool
	}{
		{"about:blank", "https://a.example/", true},
		{"", "https://a.example/", true},
		{"https://a.example/x", "https://a.example/y", true},
		{"https://www.a.example/x", "https://a.example/y", true},
		{"https://A.example:443/", "https://a.example/", true},
		{"https://a.example/", "https://b.example/", false},
		{"https://mail.a.example/", "https://a.example/", false},
	} {
		if got := profileTabFits(c.at, c.u); got != c.want {
			t.Errorf("profileTabFits(%q, %q) = %v, want %v", c.at, c.u, got, c.want)
		}
	}
}
