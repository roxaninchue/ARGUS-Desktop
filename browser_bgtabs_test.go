package main

import (
	"context"
	"testing"
)

// navsOf is the loads made in tab id.
func navsOf(f *fakeTabs, id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, x := range f.navs {
		if len(x) > len(id) && x[:len(id)+1] == id+" " {
			n++
		}
	}
	return n
}

// A browser task that opens a page in a profile the user is working in gets a tab of its own: it never navigates the
// tab the chat opened there (which the user may be using now), even on the very same site (Finn, 2026-12-14).
func TestTaskNeverTakesTheChatsProfileTab(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newProfTabs() // tab 1: the user's own page
	req := profileReq{Kind: profNamed, Key: "work-2"}
	chat, err := nativeOpenInProfile(f, "https://hark.example/inbox", req) // the chat's tab in work-2, in front
	if err != nil {
		t.Fatal(err)
	}
	_ = f.SwitchTab("1") // the user goes back to their page; the chat's work-2 tab is behind
	defer setTaskTab("bg", "")
	defer setHomeTab("bg", "")
	nb, err := browserFor(withBrowserTask(context.Background(), "bg"), f) // a task with a default-profile tab
	if err != nil {
		t.Fatal(err)
	}
	before := navsOf(f.fakeTabs, chat)
	id, err := nativeOpenFor(nb, "https://hark.example/inbox?x=1", req, "bg")
	if err != nil {
		t.Fatal(err)
	}
	if id == chat || id == "1" {
		t.Fatalf("the task took tab %s (chat's %s, user's 1)", id, chat)
	}
	if navsOf(f.fakeTabs, chat) != before {
		t.Fatal("the chat's work-2 tab was navigated by a background task")
	}
	if p, _ := f.TabProfile(id); p != "work-2" || taskTabOf("bg") != id {
		t.Fatalf("task tab %s in %q (session's %s)", id, p, taskTabOf("bg"))
	}
	if _, cur, _ := f.fakeTabs.Tabs(); cur != "1" {
		t.Fatalf("the task's tab came to the front (%s)", cur)
	}
	// The user brings the chat's tab forward and works in it; the task's next open stays in its own tab.
	_ = f.SwitchTab(chat)
	again, _ := nativeOpenFor(nb, "https://hark.example/other", req, "bg")
	if again != id || navsOf(f.fakeTabs, chat) != before {
		t.Fatalf("second open went to %s (own %s); chat's tab loads %d->%d", again, id, before, navsOf(f.fakeTabs, chat))
	}
	if _, cur, _ := f.fakeTabs.Tabs(); cur != chat {
		t.Fatal("the user's tab in front changed")
	}
}

// On an engine that drives the tab in front, a background agent with a profile works only in a tab of its own: not
// the chat's tab in that profile (in front or not), and it goes back to its own tab on the next open.
func TestBackgroundAgentNeverTakesAnotherTabInProfile(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newProfTabs()
	req := profileReq{Kind: profNamed, Key: "work-2"}
	chat, _ := nativeOpenInProfile(f, "https://hark.example/", req) // the chat's work-2 tab, in front: the user is on it
	chatLoads := navsOf(f.fakeTabs, chat)

	x, err := nativeOpenFor(f, "https://hark.example/report", req, "agent-x")
	if err != nil || x == chat || x == "1" {
		t.Fatalf("agent-x took %s (chat's %s): %v", x, chat, err)
	}
	if navsOf(f.fakeTabs, chat) != chatLoads {
		t.Fatal("the chat's tab was navigated by a background agent")
	}
	_ = f.SwitchTab("1") // the user's own page in front
	x2, _ := nativeOpenFor(f, "https://hark.example/report/2", req, "agent-x")
	if x2 != x {
		t.Fatalf("agent-x went to %s, its own tab is %s", x2, x)
	}
	// A second agent doesn't take agent-x's tab either, and the chat doesn't take an agent's tab.
	y, _ := nativeOpenFor(f, "https://hark.example/report/2", req, "agent-y")
	if y == x || y == chat {
		t.Fatalf("agent-y took %s", y)
	}
	_ = f.SwitchTab("1")
	_ = f.CloseTab(chat)
	c2, _ := nativeOpenFor(f, "https://hark.example/report/2", req, "")
	if c2 == x || c2 == y {
		t.Fatalf("the chat took an agent's tab %s", c2)
	}
	// The agent's tab goes when it finishes.
	endAgentBrowser("", "x")
	if ownerTabOf("agent-x") != "" {
		t.Fatal("agent-x's working tab wasn't dropped")
	}
}

// agentTabInProfile never returns a tab claimed by another owner or a task's, and for a background agent only its own.
func TestAgentTabInProfileOwners(t *testing.T) {
	profHome(t)
	resetAgentTabs(t)
	resetOwnerTabs(t)
	f := newProfTabs()
	a, _ := f.NewTabIn("https://s.example/a", "p", false)
	b, _ := f.NewTabIn("https://s.example/b", "p", false)
	markAgentTab(a)
	markAgentTab(b)
	noteOwnerTab("agent-b", b, false)
	tabs, _, _ := f.Tabs()
	if id, _ := agentTabInProfile(tabs, f, "p", "", "https://s.example/b", ""); id != a {
		t.Fatalf("chat got %s, want the unclaimed %s", id, a)
	}
	if id, _ := agentTabInProfile(tabs, f, "p", "", "https://s.example/a", "agent-b"); id != b {
		t.Fatalf("agent-b got %s, want its own %s", id, b)
	}
	if id, _ := agentTabInProfile(tabs, f, "p", "", "https://s.example/a", "agent-c"); id != "" {
		t.Fatalf("agent-c with no tab of its own got %s", id)
	}
}
