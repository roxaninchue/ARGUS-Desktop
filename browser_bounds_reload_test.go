package main

import (
	"sync"
	"testing"
)

// boundsFake records what reaches the native view.
type boundsFake struct {
	*fakeTabs
	mu    sync.Mutex
	shows []bool
}

func (f *boundsFake) SetBounds(x, y, w, h int, visible bool) error {
	f.mu.Lock()
	f.shows = append(f.shows, visible)
	f.mu.Unlock()
	return nil
}

func (f *boundsFake) last() (bool, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.shows) == 0 {
		return false, 0
	}
	return f.shows[len(f.shows)-1], len(f.shows)
}

func resetBounds(t *testing.T) {
	t.Helper()
	boundsMu.Lock()
	oldSeq, oldLost := boundsSeq, boundsLost
	boundsSeq, boundsLost = 0, false
	boundsMu.Unlock()
	t.Cleanup(func() { boundsMu.Lock(); boundsSeq, boundsLost = oldSeq, oldLost; boundsMu.Unlock() })
}

// Finn, 15 Dec 2026: after the app's page process crashed on Linux the in-app browser stayed black. The native side
// hid the view and reloaded the page, whose seq counted from 1 again, so Go dropped every show it sent as "older".
func TestBrowserBoundsAfterPageReload(t *testing.T) {
	resetBounds(t)
	f := &boundsFake{fakeTabs: newFakeTabs()}
	withFakeNative(t, f)
	a := &App{}

	// The old page: a long session of moves.
	for seq := int64(1); seq <= 500; seq++ {
		a.BrowserSetBounds(10, 40, 800, 600, true, 1000, 700, seq)
	}
	// A late call (a goroutine that lost the race) is still dropped: drag ordering is kept.
	_, n := f.last()
	a.BrowserSetBounds(10, 40, 800, 600, false, 1000, 700, 498)
	if vis, m := f.last(); m != n || !vis {
		t.Fatalf("a late call landed after a newer one (%d calls, visible=%v)", m, vis)
	}

	// The page crashed: the native side hid the view and tells Go (argusWKHostCrashed -> browserBoundsReset).
	browserBoundsReset()
	// The reloaded page counts from 1: its first hide (blank URL) and then its show must both land.
	a.BrowserSetBounds(0, 0, 0, 0, false, 1000, 700, 1)
	a.BrowserSetBounds(10, 40, 800, 600, true, 1000, 700, 2)
	if vis, m := f.last(); m != n+2 || !vis {
		t.Fatalf("the reloaded page's show was dropped (%d calls after %d, visible=%v)", m, n, vis)
	}
}

// A reload Go wasn't told about (no crash): a seq far below the last applied one is a new page, not a late call.
func TestBrowserBoundsSeqRestart(t *testing.T) {
	resetBounds(t)
	f := &boundsFake{fakeTabs: newFakeTabs()}
	withFakeNative(t, f)
	a := &App{}
	for seq := int64(1); seq <= 300; seq++ {
		a.BrowserSetBounds(10, 40, 800, 600, seq%2 == 0, 1000, 700, seq)
	}
	a.BrowserSetBounds(0, 0, 0, 0, false, 1000, 700, 1)
	a.BrowserSetBounds(10, 40, 800, 600, true, 1000, 700, 2)
	if vis, m := f.last(); m != 302 || !vis {
		t.Fatalf("the restarted page's calls were dropped (%d calls, visible=%v)", m, vis)
	}
}

func TestBoundsApply(t *testing.T) {
	for _, c := range []struct {
		seq, last  int64
		lost, want bool
	}{
		{0, 50, false, true},   // unordered call
		{51, 50, false, true},  // newer
		{50, 50, false, false}, // same
		{45, 50, false, false}, // late, within the reorder window
		{1, 50, false, false},  // could still be late
		{1, 50, true, true},    // the native side hid the view on its own
		{1, 500, false, true},  // far below: the page started counting again
	} {
		if got := boundsApply(c.seq, c.last, c.lost); got != c.want {
			t.Errorf("boundsApply(%d, %d, %v) = %v, want %v", c.seq, c.last, c.lost, got, c.want)
		}
	}
}
