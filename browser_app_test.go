//go:build linux

package main

import (
	"context"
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
