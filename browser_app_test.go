//go:build linux

package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// browserTest runs the built-in browser for real: a Chrome-family binary from PATH or
// ARGUS_BROWSER_BIN, its own profile in a temp ARGUS_HOME. Skips when there is none.
func browserTest(t *testing.T) (*App, func() []string) {
	t.Helper()
	if n, _ := hostBrowserFind(); n == "" {
		t.Skip("no Chrome-family browser here (set ARGUS_BROWSER_BIN)")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	a, _, _ := deskTest(t)
	var mu sync.Mutex
	var evs []string
	old := termEmitHook
	termEmitHook = func(name string, payload any) {
		mu.Lock()
		evs = append(evs, name)
		mu.Unlock()
	}
	t.Cleanup(func() {
		termEmitHook = old
		hostBrowser.Stop()
		hostBrowser = &hostBrowserT{castW: 1280, castH: 800, castDPR: 1}
	})
	return a, func() []string { mu.Lock(); defer mu.Unlock(); return append([]string(nil), evs...) }
}

func browse(t *testing.T, a *App, args string) string {
	t.Helper()
	out := tools.Run(a.env, "browser", args)
	if strings.HasPrefix(out, "Error") || strings.HasPrefix(out, "Stopped") {
		t.Fatalf("browser %s: %s", args, out)
	}
	return out
}

// Argus uses the built-in browser by text, and the Browser view gets its pictures and address.
func TestBuiltinBrowserAgentAndView(t *testing.T) {
	a, events := browserTest(t)
	shop := webShop(t)

	v := a.BrowserOpen(1000, 700, 1)
	if !v.OK {
		t.Fatalf("BrowserOpen: %+v", v)
	}
	page := browse(t, a, `{"action":"open","url":"`+shop.URL+`"}`)
	if !strings.Contains(page, `Page: "Slice Shop"`) {
		t.Fatalf("open: %s", page)
	}
	q := refOf(t, page, `"Search"`)
	page = browse(t, a, `{"action":"type","ref":`+strconv.Itoa(q)+`,"text":"margherita","submit":true}`)
	if !strings.Contains(page, "Results for margherita") {
		t.Fatalf("type+submit: %s", page)
	}
	// The view shows the tab Argus works in, at the view's size.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if v = a.BrowserTabs(); strings.Contains(v.URL, "/search") && strings.Contains(strings.Join(events(), ","), "browser_frame") {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(v.URL, "/search?q=margherita") {
		t.Fatalf("view url %q", v.URL)
	}
	if !strings.Contains(strings.Join(events(), ","), "browser_frame") {
		t.Fatalf("no frames streamed; events: %v", events())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var w int
	if err := hostBrowser.castConn().eval(ctx, "innerWidth", &w); err != nil || w != 1000 {
		t.Fatalf("page laid out at %d (%v), want the view's 1000", w, err)
	}
	// Sites see a normal browser.
	var ua string
	_ = hostBrowser.castConn().eval(ctx, "navigator.userAgent", &ua)
	if strings.Contains(ua, "Headless") {
		t.Fatalf("user agent still says headless: %s", ua)
	}

	// The user's own typing and clicks reach the page.
	a.BrowserNavigate(shop.URL)
	time.Sleep(600 * time.Millisecond)
	var pt struct{ X, Y float64 }
	_ = hostBrowser.castConn().eval(ctx, `(() => { const r = document.querySelector('input[name=q]').getBoundingClientRect(); return {X: r.left + 10, Y: r.top + 5}; })()`, &pt)
	ok := a.BrowserSend([]BrowserInput{{Kind: "mousedown", X: pt.X, Y: pt.Y, Clicks: 1}, {Kind: "mouseup", X: pt.X, Y: pt.Y, Clicks: 1},
		{Kind: "keydown", Key: "p", Code: "KeyP", KeyCode: 80, Text: "p"}, {Kind: "keyup", Key: "p", Code: "KeyP", KeyCode: 80},
		{Kind: "text", Text: "izza"}})
	if !ok {
		t.Fatal("BrowserSend refused")
	}
	var val string
	_ = hostBrowser.castConn().eval(ctx, "document.querySelector('input[name=q]').value", &val)
	if val != "pizza" {
		t.Fatalf("typed %q, want pizza", val)
	}

	// Take over: Argus's next step waits until Hand back.
	a.BrowserTakeOver(true)
	done := make(chan string, 1)
	go func() { done <- tools.Run(a.env, "browser", `{"action":"read"}`) }()
	select {
	case out := <-done:
		t.Fatalf("browser ran while the user had it: %s", out)
	case <-time.After(400 * time.Millisecond):
	}
	a.BrowserTakeOver(false)
	select {
	case out := <-done:
		if !strings.Contains(out, "Slice Shop") {
			t.Fatalf("after hand back: %s", out)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("browser step never resumed after Hand back")
	}

	// Tabs: a new tab shows, closing it goes back.
	nv := a.BrowserNewTab(shop.URL + "/menu")
	if len(nv.Tabs) < 2 {
		t.Fatalf("new tab: %+v", nv)
	}
	time.Sleep(500 * time.Millisecond)
	page = browse(t, a, `{"action":"read"}`)
	if !strings.Contains(page, "Margherita K120") {
		t.Fatalf("Argus should read the tab on screen: %s", page)
	}
	cv := a.BrowserCloseTab(nv.Current)
	if len(cv.Tabs) != len(nv.Tabs)-1 {
		t.Fatalf("close tab: %d tabs, had %d", len(cv.Tabs), len(nv.Tabs))
	}
}

func TestBrowserNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"github.com":           "https://github.com",
		"https://x.org/a?b=1":  "https://x.org/a?b=1",
		"localhost:5173":       "http://localhost:5173",
		"best pizza in kitwe":  "https://duckduckgo.com/?q=best+pizza+in+kitwe",
		"about:blank":          "about:blank",
		"":                     "about:blank",
		"why is the sky blue?": "https://duckduckgo.com/?q=why+is+the+sky+blue%3F",
	} {
		if got := browserNormalize(in); got != want {
			t.Errorf("browserNormalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBrowserFindHonoursEnv(t *testing.T) {
	p, err := exec.LookPath("true")
	if err != nil {
		t.Skip()
	}
	t.Setenv("ARGUS_BROWSER_BIN", p)
	t.Setenv("PATH", "")
	if _, bin := hostBrowserFind(); bin != p {
		t.Fatalf("got %q, want %q", bin, p)
	}
	t.Setenv("ARGUS_BROWSER_BIN", "/nope/chrome")
	if _, bin := hostBrowserFind(); bin != "" && !strings.HasPrefix(bin, "/Applications") {
		if _, err := os.Stat(bin); err != nil {
			t.Fatalf("returned a browser that isn't there: %q", bin)
		}
	}
}

func TestBrowserCoalesceInputs(t *testing.T) {
	in := []BrowserInput{
		{Kind: "mousemove", X: 10, Y: 20},
		{Kind: "mousemove", X: 30, Y: 40},
		{Kind: "wheel", X: 30, Y: 40, DX: 2, DY: 50},
		{Kind: "wheel", X: 35, Y: 45, DX: 3, DY: 70},
		{Kind: "wheel", X: 35, Y: 45, DX: 0, DY: 20, Modifiers: 2}, // Ctrl+wheel must not merge with plain wheel
		{Kind: "mousedown", X: 35, Y: 45, Clicks: 1},
		{Kind: "wheel", X: 35, Y: 45, DX: 0, DY: 40},
	}
	got := coalesceBrowserInputs(in)
	if len(got) != 5 {
		t.Fatalf("got %d events (%+v), want 5", len(got), got)
	}
	if got[0].Kind != "mousemove" || got[0].X != 30 || got[0].Y != 40 {
		t.Fatalf("mousemove collapse failed: %+v", got[0])
	}
	if got[1].Kind != "wheel" || got[1].X != 35 || got[1].Y != 45 || got[1].DX != 5 || got[1].DY != 120 {
		t.Fatalf("wheel merge failed: %+v", got[1])
	}
	if got[2].Kind != "wheel" || got[2].Modifiers != 2 || got[2].DY != 20 {
		t.Fatalf("ctrl+wheel split failed: %+v", got[2])
	}
	if got[3].Kind != "mousedown" || got[4].Kind != "wheel" || got[4].DY != 40 {
		t.Fatalf("click barrier failed: %+v", got[3:])
	}
}

func TestBrowserClampLiveDPR(t *testing.T) {
	for in, want := range map[float64]float64{
		0.5:  1,
		1:    1,
		1.25: 1.25,
		1.5:  1.5,
		2:    1.5,
		3:    1.5,
	} {
		if got := clampLiveDPR(in); got != want {
			t.Errorf("clampLiveDPR(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestBrowserFrameHandler(t *testing.T) {
	old := hostBrowser
	hostBrowser = &hostBrowserT{castW: 1280, castH: 800, castDPR: 1}
	t.Cleanup(func() { hostBrowser = old })

	nextHit := false
	h := browserFrameHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nextHit = true
		w.WriteHeader(http.StatusTeapot)
	}))

	// Unrelated path passes through.
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/other", nil))
	if !nextHit || rr.Code != http.StatusTeapot {
		t.Fatalf("passthrough failed: nextHit=%v code=%d", nextHit, rr.Code)
	}

	// Empty frame store returns 404.
	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", browserFrameRoute+"1", nil))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("empty frame status = %d, want 404", rr.Code)
	}

	// Populated frame serves raw binary with exact Content-Type and no-store.
	wantBytes := []byte("\x89PNG\r\n\x1a\nfake-png-body")
	hostBrowser.mu.Lock()
	hostBrowser.frameBytes = wantBytes
	hostBrowser.frameMime = "image/png"
	hostBrowser.mu.Unlock()

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", browserFrameRoute+"42", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("frame status = %d, want 200", rr.Code)
	}
	if ct := rr.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", ct)
	}
	if cc := rr.Header().Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", cc)
	}
	if !bytes.Equal(rr.Body.Bytes(), wantBytes) {
		t.Fatalf("body mismatch: got %q, want %q", rr.Body.Bytes(), wantBytes)
	}
}

// Verifies HiDPI lossless PNG settle and coalesced wheel scrolling on a real headless browser.
func TestBuiltinBrowserHiDPIAndWheel(t *testing.T) {
	a, _ := browserTest(t)
	tall := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><html><body style="margin:0;height:6000px;background:linear-gradient(#fff,#336)"><h1>Tall Page</h1></body></html>`))
	}))
	t.Cleanup(tall.Close)

	v := a.BrowserOpen(1000, 700, 1.25)
	if !v.OK {
		t.Fatalf("BrowserOpen: %+v", v)
	}
	a.BrowserNavigate(tall.URL)

	// Wait for the lossless PNG settle frame to land in the binary frame store.
	deadline := time.Now().Add(6 * time.Second)
	var data []byte
	var mime string
	for time.Now().Before(deadline) {
		data, mime = hostBrowser.latestFrame()
		if mime == "image/png" && len(data) > 24 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if mime != "image/png" || len(data) < 24 || !bytes.HasPrefix(data, []byte{0x89, 'P', 'N', 'G'}) {
		t.Fatalf("expected lossless PNG settle frame, got mime=%q len=%d", mime, len(data))
	}
	pw := int(binary.BigEndian.Uint32(data[16:20]))
	ph := int(binary.BigEndian.Uint32(data[20:24]))
	if pw != 1250 || ph != 875 {
		t.Fatalf("settle PNG size = %dx%d, want 1250x875 (1.25x HiDPI)", pw, ph)
	}

	// Coalesced wheel burst scrolls accurately and quickly.
	burst := make([]BrowserInput, 10)
	for i := range burst {
		burst[i] = BrowserInput{Kind: "wheel", X: 500, Y: 350, DY: 40}
	}
	start := time.Now()
	if !a.BrowserSend(burst) {
		t.Fatal("BrowserSend wheel burst failed")
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("coalesced wheel burst took %s, want < 1s", elapsed)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var sy float64
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err := hostBrowser.castConn().eval(ctx, "window.scrollY", &sy); err == nil && sy >= 390 {
			break
		}
		time.Sleep(40 * time.Millisecond)
	}
	if sy < 390 || sy > 410 {
		t.Fatalf("scrollY = %v after 10x40px wheel burst, want ~400", sy)
	}
}
