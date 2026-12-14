package main

import (
	"context"
	"strings"
	"testing"
)

// browser_watch until (Finn, 2026-12-14): the watch ends at the first read that shows the text, not when the timer
// runs out.
func TestWatchUntilReturnsOnMatch(t *testing.T) {
	p0 := pg("https://ci.example/b/7", "Build #7", "step 1 running")
	p1 := pg("https://ci.example/b/7", "Build #7", "step 1 ok", "step 2 running")
	p2 := pg("https://ci.example/b/7", "Build #7", "step 1 ok", "step 2 ok", "Result: PASSED in 41s")
	p3 := pg("https://ci.example/b/7", "never read")
	a, calls, _ := gestureApp(t, "", p0, p1, p2, p3)
	r := a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(120), "until": "passed"})
	if n := len(calls()); n != 3 {
		t.Fatalf("reads: %d (want 3: the watch stops at the match)", n)
	}
	if !strings.HasPrefix(r, `Found "PASSED" on ci.example/b/7 after 1s: Result: PASSED in 41s.`) {
		t.Fatalf("head: %q", r)
	}
	if !strings.Contains(r, "+0.5s:") || strings.Contains(r, "never read") {
		t.Fatalf("changes before the match:\n%s", r)
	}
}

func TestWatchUntilRegexAndAlreadyThere(t *testing.T) {
	p := pg("https://shop.example/order", "Order #A-1234 confirmed")
	a, calls, _ := gestureApp(t, "", p)
	r := a.pureWatchRun(context.Background(), map[string]any{"until": `/Order #[A-Z]-\d+/`})
	if len(calls()) != 1 || !strings.HasPrefix(r, `Found "Order #A-1234" on shop.example/order at once`) {
		t.Fatalf("%d reads: %q", len(calls()), r)
	}
	// a case-sensitive regex doesn't match other case; /…/i does
	a2, _, _ := gestureApp(t, "", pg("https://x.example/", "done"))
	if r := a2.pureWatchRun(context.Background(), map[string]any{"seconds": float64(2), "until": "/DONE/"}); !strings.Contains(r, `"/DONE/" didn't show`) {
		t.Fatalf("case-sensitive: %q", r)
	}
	a3, _, _ := gestureApp(t, "", pg("https://x.example/", "done"))
	if r := a3.pureWatchRun(context.Background(), map[string]any{"until": "/DONE/i"}); !strings.HasPrefix(r, `Found "done"`) {
		t.Fatalf("/i: %q", r)
	}
	// regex=true makes a bare value an expression; a plain value's dots are literal
	a4, _, _ := gestureApp(t, "", pg("https://x.example/", "v1x2"))
	if r := a4.pureWatchRun(context.Background(), map[string]any{"seconds": float64(2), "until": "v1.2"}); strings.HasPrefix(r, "Found") {
		t.Fatalf("plain text matched as a regex: %q", r)
	}
	a5, _, _ := gestureApp(t, "", pg("https://x.example/", "v1x2"))
	if r := a5.pureWatchRun(context.Background(), map[string]any{"until": "v1.2", "regex": true}); !strings.HasPrefix(r, `Found "v1x2"`) {
		t.Fatalf("regex=true: %q", r)
	}
	if r := a5.pureWatchRun(context.Background(), map[string]any{"until": "/(/"}); !strings.HasPrefix(r, "Not watched: until isn't a regular expression") {
		t.Fatalf("bad regex: %q", r)
	}
}

func TestWatchUntilTimesOutWithChanges(t *testing.T) {
	a, calls, _ := gestureApp(t, "", pg("https://q.example/", "a"), pg("https://q.example/", "a", "b"))
	r := a.pureWatchRun(context.Background(), map[string]any{"seconds": float64(2), "wait_for": "zzz"})
	if len(calls()) != 5 || !strings.HasPrefix(r, `Watched q.example for 2s (5 reads): "zzz" didn't show. 1 change(s)`) {
		t.Fatalf("%d reads: %q", len(calls()), r)
	}
}
