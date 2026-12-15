//go:build linux && webkit2_41

package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestSettleSpeedLive (Dec 2026, browser speed): a click that changes the page in place used to wait a flat 1.2 s plus
// 250 ms; with event-driven settle (browser_settle.go) it returns once the page is quiet. Main measured 1.21 s a click
// here, this branch 0.26 s (Xvfb, WebKitGTK 2.50, arm64).
func TestSettleSpeedLive(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no display")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("ARGUS_BROWSER_BIN", "/nope/no-chrome")
	t.Setenv("PATH", "")
	a, _, _ := deskTest(t)
	if !startLiveGTK(t) {
		t.Skip("no gtk")
	}
	t.Cleanup(hostBrowser.Stop)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<!doctype html><title>Tabs</title><body><button onclick="document.getElementById('o').textContent='Panel '+(window.n=(window.n||0)+1)">Next panel</button><p id=o>Panel 0</p></body>`)
	}))
	defer srv.Close()
	a.BrowserOpen(1000, 700, 1)
	a.BrowserSetBounds(10, 40, 900, 600, true, 0, 0, 0)
	page := browse(t, a, `{"action":"open","url":"`+srv.URL+`"}`)
	ref := refOf(t, page, `"Next panel"`)
	var total time.Duration
	const n = 5
	for i := 0; i < n; i++ {
		t0 := time.Now()
		page = browse(t, a, `{"action":"click","ref":`+strconv.Itoa(ref)+`}`)
		total += time.Since(t0)
	}
	avg := total / n
	t.Logf("in-place click avg: %v", avg)
	if !strings.Contains(page, "Panel "+strconv.Itoa(n)) {
		t.Fatalf("the clicks didn't all land: %s", page)
	}
	if avg > 700*time.Millisecond {
		t.Fatalf("an in-place click took %v on average; settle should end once the page is quiet (~0.3 s)", avg)
	}
}
