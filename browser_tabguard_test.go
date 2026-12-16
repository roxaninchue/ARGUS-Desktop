package main

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func resetTabGuard(t *testing.T) {
	t.Helper()
	resetTaskTabs(t)
	oldPause := deskPause
	deskPause = func(time.Duration) {}
	t.Cleanup(func() { deskPause = oldPause })
}

// The runaway tabs (2026-12-13): three browser tasks at once, each making many calls at the same time, end with
// exactly three tabs of their own besides the user's, and none of them lands in another's tab.
func TestTaskTabsThreeConcurrentTasks(t *testing.T) {
	resetTabGuard(t)
	f := newFakeTabs()
	var wg sync.WaitGroup
	errs := make(chan error, 300)
	for _, sess := range []string{"gitlab", "bank", "mail"} {
		for i := 0; i < 25; i++ {
			wg.Add(1)
			go func(sess string, i int) {
				defer wg.Done()
				ctx := withBrowserTask(context.Background(), sess)
				nb, err := browserFor(ctx, f)
				if err != nil {
					errs <- err
					return
				}
				act := []string{"open", "read", "click"}[i%3]
				args := map[string]any{"url": "https://" + sess + ".example/", "ref": float64(1)}
				if _, _, err := nativeWebDo(ctx, nb, act, args); err != nil && !strings.Contains(err.Error(), "click") {
					errs <- fmt.Errorf("%s %s: %v", sess, act, err)
				}
			}(sess, i)
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if len(f.tabs) != 4 {
		t.Fatalf("want the user's tab and 3 task tabs, got %d: %v", len(f.tabs), f.tabs)
	}
	seen := map[string]bool{}
	for _, s := range []string{"gitlab", "bank", "mail"} {
		id := taskTabOf(s)
		if id == "" || id == "1" || seen[id] {
			t.Fatalf("session %s on tab %q (seen %v)", s, id, seen)
		}
		seen[id] = true
	}
	if f.cur != "1" {
		t.Fatalf("a task's tab came to the front: %q", f.cur)
	}
}

// A click never follows a tab another task (or the chat) just opened; it follows only a tab nobody owns.
func TestClickDoesNotStealAnotherTasksTab(t *testing.T) {
	resetTabGuard(t)
	f := newFakeTabs()
	a := withBrowserTask(context.Background(), "a")
	nbA, _ := browserFor(a, f)
	mine := taskTabOf("a")
	before := map[string]bool{"1": true, mine: true}
	nbB, _ := browserFor(withBrowserTask(context.Background(), "b"), f) // b's tab appears while a "clicks"
	_ = nbB
	tabs, _, _ := f.Tabs()
	if got, ok := clickOpened(nbA, mine, before, tabs); ok {
		t.Fatalf("a's click took %v, b's tab", got)
	}
	pop := f.add("https://popup.example/", false)
	tabs, _, _ = f.Tabs()
	if got, ok := clickOpened(nbA, mine, before, tabs); !ok || got.ID != pop {
		t.Fatalf("a's own pop-up not followed: %v %v", got, ok)
	}
}

// Pop-ups fold back: following a second pop-up closes the first, the home tab stays, and when the pop-up closes
// the session goes home instead of opening a new tab.
func TestTaskPopupsFoldBack(t *testing.T) {
	resetTabGuard(t)
	f := newFakeTabs()
	ctx := withBrowserTask(context.Background(), "gitlab")
	nb, _ := browserFor(ctx, f)
	home := taskTabOf("gitlab")
	for i := 0; i < 5; i++ {
		cur := taskTabOf("gitlab")
		f.popupOn = atoiOr(cur)
		if _, _, err := nativeWebDo(ctx, nb, "click", map[string]any{"ref": float64(2)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.tabs) != 3 { // the user's, home, the latest pop-up
		t.Fatalf("tabs after 5 pop-ups: %v", f.tabs)
	}
	pop := taskTabOf("gitlab")
	if pop == home || homeTabOf("gitlab") != home {
		t.Fatalf("home %q, current %q", homeTabOf("gitlab"), pop)
	}
	_ = f.CloseTab(pop) // the sign-in window closed itself
	again, _ := browserFor(ctx, f)
	if _, cur, _ := again.Tabs(); cur != home || len(f.tabs) != 2 {
		t.Fatalf("after the pop-up closed: on %q, tabs %v", cur, f.tabs)
	}
}

// Past the cap, another tab isn't opened and the reason says what to do.
func TestAgentTabCap(t *testing.T) {
	resetTabGuard(t)
	agentTabCapHook = func() int { return 2 }
	t.Cleanup(func() { agentTabCapHook = nil })
	f := newFakeTabs()
	for _, s := range []string{"a", "b"} {
		if _, err := browserFor(withBrowserTask(context.Background(), s), f); err != nil {
			t.Fatal(err)
		}
	}
	_, err := browserFor(withBrowserTask(context.Background(), "c"), f)
	if err == nil || !strings.Contains(err.Error(), "most it keeps at once") {
		t.Fatalf("third tab: %v", err)
	}
	if len(f.tabs) != 3 {
		t.Fatalf("tabs %v", f.tabs)
	}
	if _, err := newOwnTab(f, func() (string, error) { return f.NewTab("https://x.example/") }); err == nil {
		t.Fatal("the chat's new tab went past the cap")
	}
}

// Other background agents get a tab of their own; on an engine that drives only the tab in front, one at a time.
func TestAgentBrowserSessionAndLease(t *testing.T) {
	if agentBrowserSession("gitlab", "x") != "gitlab" || agentBrowserSession("", "count-lines") != "agent-count-lines" {
		t.Fatal("session names")
	}
	now := time.Now()
	t.Cleanup(func() { dropFrontLease("one"); dropFrontLease("two") })
	if why := takeFrontLease("one", now); why != "" {
		t.Fatal(why)
	}
	if why := takeFrontLease("two", now.Add(time.Second)); !strings.Contains(why, `"one" is using the browser`) {
		t.Fatalf("second agent: %q", why)
	}
	if why := takeFrontLease("two", now.Add(frontLeaseIdle+time.Second)); why != "" {
		t.Fatalf("after idle: %q", why)
	}
	dropFrontLease("two")
	if why := takeFrontLease("one", now.Add(frontLeaseIdle+2*time.Second)); why != "" {
		t.Fatal(why)
	}
}

func TestSameWork(t *testing.T) {
	if !sameWork("Goal: Check  the PRs", "goal: check the prs") || sameWork("", "") || sameWork("a", "b") {
		t.Fatal("sameWork")
	}
	if browserTaskStartOf("Goal: x\nStart page: https://a.example/\nContext: y") != "https://a.example/" {
		t.Fatal("start page")
	}
}

func atoiOr(s string) int {
	n := 0
	fmt.Sscanf(s, "%d", &n)
	return n
}

// Smaller computers keep fewer tabs of Argus's own: each one is a web process of its own.
func TestTabCapForMemory(t *testing.T) {
	for _, c := range []struct {
		gb   float64
		want int
	}{{0, agentTabCap}, {4, 4}, {7.7, 4}, {15.5, 6}, {16, 6}, {32, agentTabCap}} {
		if got := tabCapFor(c.gb); got != c.want {
			t.Errorf("tabCapFor(%v) = %d, want %d", c.gb, got, c.want)
		}
	}
}
