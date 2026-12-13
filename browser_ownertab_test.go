package main

import "testing"

func resetOwnerTabs(t *testing.T) {
	t.Helper()
	ownerTabs.mu.Lock()
	ownerTabs.m = nil
	ownerTabs.mu.Unlock()
	t.Cleanup(func() { ownerTabs.mu.Lock(); ownerTabs.m = nil; ownerTabs.mu.Unlock() })
}

func countTabs(f *fakeTabs) int { tabs, _, _ := f.Tabs(); return len(tabs) }

// Finn, 2026-12-13: an agent's open made a new tab whenever the tab in front wasn't Argus's, leaving its own tab
// behind with the same page. The agent goes back to its tab instead, and the same page isn't loaded again.
func TestOpenGoesBackToTheAgentsTab(t *testing.T) {
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newFakeTabs() // tab 1: the user's inbox, in front
	a, err := nativeOpenFor(f, "https://shop.example/list", profileReq{Kind: profUnset}, "")
	if err != nil || a == "1" {
		t.Fatalf("first open: %s %v", a, err)
	}
	// The user clicks back to their inbox; the agent opens the next page.
	_ = f.SwitchTab("1")
	b, err := nativeOpenFor(f, "https://shop.example/item/7", profileReq{Kind: profUnset}, "")
	if err != nil || b != a || countTabs(f) != 2 {
		t.Fatalf("second open: tab %s (want %s), %d tabs", b, a, countTabs(f))
	}
	// The same page again: no reload.
	_ = f.SwitchTab("1")
	navs := len(f.navs)
	if c, _ := nativeOpenFor(f, "https://www.shop.example/item/7/#top", profileReq{Kind: profUnset}, ""); c != a || len(f.navs) != navs {
		t.Fatalf("same page: tab %s, %d loads (was %d)", c, len(f.navs), navs)
	}
	for i := 0; i < 20; i++ {
		_ = f.SwitchTab("1")
		_, _ = nativeOpenFor(f, "https://shop.example/p/"+string(rune('a'+i)), profileReq{Kind: profUnset}, "")
	}
	if n := countTabs(f); n != 2 {
		t.Fatalf("20 opens left %d tabs", n)
	}
}

// Two agents on one front-only browser each keep their own tab; neither takes the other's, even for the same page.
func TestOpenOwnersKeepTheirOwnTabs(t *testing.T) {
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newFakeTabs()
	x, _ := nativeOpenFor(f, "https://news.example/", profileReq{Kind: profUnset}, "agent-x")
	_ = f.SwitchTab("1")
	y, _ := nativeOpenFor(f, "https://news.example/", profileReq{Kind: profUnset}, "agent-y")
	if x == y {
		t.Fatalf("agent-y took agent-x's tab %s", x)
	}
	_ = f.SwitchTab(y) // agent-y's tab is in front now, and it's Argus's: agent-x would reuse it under the old rule
	if x2, _ := nativeOpenFor(f, "https://news.example/2", profileReq{Kind: profUnset}, "agent-x"); x2 != x {
		t.Fatalf("agent-x went to tab %s, not its own", x2)
	}
	if n := countTabs(f); n != 3 {
		t.Fatalf("%d tabs, want 3 (the user's and one each)", n)
	}
}

func TestSameAddress(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"https://www.a.example/x/", "https://a.example/x#y", true},
		{"https://a.example/x?q=1", "https://a.example/x?q=2", false},
		{"http://a.example/", "https://a.example/", false},
		{"about:blank", "about:blank", false},
	} {
		if sameAddress(c.a, c.b) != c.same {
			t.Errorf("%s vs %s", c.a, c.b)
		}
	}
}
