package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

func webCall(id, name string, m map[string]any) llm.ToolCall {
	b, _ := json.Marshal(m)
	return fileCall(id, name, string(b))
}

// pureWebApp is pureFullApp with the network replaced: searches answer from the hook, and every host is public
// unless the test says otherwise.
func pureWebApp(t *testing.T, mode string) (*App, *session) {
	t.Helper()
	a, s, _ := pureFullApp(t, mode)
	oldS, oldF, oldH := pureSearchHook, pureFetchHook, pureHostHook
	t.Cleanup(func() { pureSearchHook, pureFetchHook, pureHostHook = oldS, oldF, oldH })
	pureSearchHook = func(q string, n int) string { return fmt.Sprintf("%d results for %q", n, q) }
	pureHostHook = func(h string) bool { return h == "localhost" || h == "192.168.1.1" }
	return a, s
}

// web_search runs in every mode, Plan included, with no card, and its result is the facts.
func TestPureWebSearchNeverAsks(t *testing.T) {
	old := pureConfirmHook
	t.Cleanup(func() { pureConfirmHook = old })
	for _, mode := range []string{"ask", "auto", "autopilot"} {
		a, s := pureWebApp(t, mode)
		pureConfirmHook = func(string) bool { t.Fatal("a card"); return false }
		for _, wm := range []string{"build", "plan"} {
			a.prefs.Composer.WorkMode = wm
			if res := a.pureRun(withDeclines(context.Background()), s, webCall("1", "web_search", map[string]any{"query": "argus", "count": 50})); res != `20 results for "argus"` {
				t.Fatalf("%s/%s: %q", mode, wm, res)
			}
		}
	}
	a, s := pureWebApp(t, "ask")
	if res := a.pureRun(withDeclines(context.Background()), s, webCall("1", "web_search", map[string]any{})); !strings.HasPrefix(res, "Not searched: the call had no query") {
		t.Fatalf("empty: %q", res)
	}
}

// fetch_page reads a real public page with no card, in Plan too; a long page is cut with the offset to read on.
func TestPureFetchPublicPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<html><head><title>T</title><script>x()</script></head><body><h1>Hello stage six</h1><p>"+strings.Repeat("a", 300)+"</p></body></html>")
	}))
	defer srv.Close()
	a, s := pureWebApp(t, "ask")
	pureHostHook = func(string) bool { return false } // the test server is on 127.0.0.1; treat it as public here
	pureFetchHook = func(u string, p bool) (int, string, string, string, error) {
		return tools.FetchText(context.Background(), u, true)
	}
	old := pureConfirmHook
	t.Cleanup(func() { pureConfirmHook = old })
	pureConfirmHook = func(string) bool { t.Fatal("a card"); return false }
	a.prefs.Composer.WorkMode = "plan"
	res := a.pureRun(withDeclines(context.Background()), s, webCall("1", "fetch_page", map[string]any{"url": srv.URL, "max_chars": 50}))
	if !strings.HasPrefix(res, "HTTP 200 · "+srv.URL) || !strings.Contains(res, "Hello stage six") || strings.Contains(res, "x()") || !strings.Contains(res, "…cut here; offset=50 reads on.") {
		t.Fatalf("page: %q", res)
	}
	res = a.pureRun(withDeclines(context.Background()), s, webCall("2", "fetch_page", map[string]any{"url": srv.URL, "offset": 50}))
	if !strings.Contains(res, "characters 50 to ") || strings.Contains(res, "cut here") {
		t.Fatalf("read on: %q", res)
	}
	res = a.pureRun(withDeclines(context.Background()), s, webCall("3", "fetch_page", map[string]any{"url": srv.URL, "offset": 99999}))
	if !strings.Contains(res, "is past its end") {
		t.Fatalf("past end: %q", res)
	}
}

// A page on this computer or its network asks in Ask and Auto, Full access reads it, Plan doesn't; a no holds.
func TestPureFetchPrivateAsks(t *testing.T) {
	fetched := 0
	for _, c := range []struct {
		mode, wm, want string
		yes            bool
		cards          int
	}{
		{"ask", "build", "HTTP 200", true, 1},
		{"auto", "build", "Not fetched: the user declined reading this page.", false, 1},
		{"autopilot", "build", "HTTP 200", false, 0},
		{"autopilot", "plan", "Not fetched: Plan mode.", true, 0},
	} {
		a, s := pureWebApp(t, c.mode)
		a.prefs.Composer.WorkMode = c.wm
		cards := 0
		old := pureConfirmHook
		pureConfirmHook = func(string) bool { cards++; return c.yes }
		pureFetchHook = func(u string, p bool) (int, string, string, string, error) {
			if !p {
				t.Fatal("a private fetch without allowPrivate")
			}
			fetched++
			return 200, u, "text/plain", "router page", nil
		}
		ctx := withDeclines(context.Background())
		res := a.pureRun(ctx, s, webCall("1", "fetch_page", map[string]any{"url": "http://192.168.1.1/admin"}))
		if !strings.HasPrefix(res, c.want) || cards != c.cards {
			t.Fatalf("%s/%s: %q, %d cards", c.mode, c.wm, res, cards)
		}
		if !c.yes && c.cards == 1 {
			if res := a.pureRun(ctx, s, webCall("2", "fetch_page", map[string]any{"url": "http://localhost:8080"})); !strings.HasPrefix(res, "Not fetched: the user declined a page on this network earlier in this turn") || cards != 1 {
				t.Fatalf("held: %q", res)
			}
			if res := a.pureRun(ctx, s, gitCall("3", "add -A")); !strings.HasPrefix(res, "Not run: the user declined a page on this network") {
				t.Fatalf("held git: %q", res)
			}
		}
		pureConfirmHook = old
	}
	if fetched != 2 {
		t.Fatalf("fetched %d", fetched)
	}
}

// Local files, other schemes and empty calls are facts, not fetches.
func TestPureFetchRefusals(t *testing.T) {
	a, s := pureWebApp(t, "autopilot")
	pureFetchHook = func(string, bool) (int, string, string, string, error) { t.Fatal("fetched"); return 0, "", "", "", nil }
	for in, want := range map[string]string{
		"/etc/passwd":         "Not fetched: /etc/passwd is a file on this computer, not a web address. file_read reads files.",
		"file:///etc/passwd":  "Not fetched: file:///etc/passwd is a file on this computer",
		`C:\Users\x\a.html`:   "Not fetched: C:\\Users\\x\\a.html is a file on this computer",
		"ftp://example.com/x": "Not fetched: only http and https addresses are read (this one is ftp).",
		"":                    "Not fetched: the call had no url.",
	} {
		if res := a.pureRun(withDeclines(context.Background()), s, webCall("1", "fetch_page", map[string]any{"url": in})); !strings.HasPrefix(res, want) {
			t.Errorf("%q: %q", in, res)
		}
	}
}

// The real client: a public-looking name is refused when its connection lands on a private address (here a test
// server on 127.0.0.1), and allowed when the user said yes.
func TestFetchTextPrivateAtConnect(t *testing.T) {
	inner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "secret") }))
	defer inner.Close()
	_, _, _, _, err := tools.FetchText(context.Background(), inner.URL, false)
	if err == nil || !strings.Contains(err.Error(), "private address 127.0.0.1") {
		t.Fatalf("not refused: %v", err)
	}
	if _, _, _, txt, err := tools.FetchText(context.Background(), inner.URL, true); err != nil || txt != "secret" {
		t.Fatalf("allowed: %q %v", txt, err)
	}
	for ip, want := range map[string]bool{"127.0.0.1": true, "10.1.2.3": true, "169.254.169.254": true, "100.64.0.1": true, "::1": true, "8.8.8.8": false, "1.1.1.1": false} {
		if tools.PrivateIP(net.ParseIP(ip)) != want {
			t.Errorf("%s: %v", ip, !want)
		}
	}
	for h, want := range map[string]bool{"localhost": true, "router": true, "printer.local": true, "metadata.google.internal": true, "127.0.0.1": true, "[::1]": true} {
		if tools.PrivateHost(context.Background(), h) != want {
			t.Errorf("%s: %v", h, !want)
		}
	}
	// A private-address failure from the pure tool says so and names the address.
	a, s := pureWebApp(t, "ask")
	pureHostHook = func(string) bool { return false }
	pureFetchHook = func(u string, p bool) (int, string, string, string, error) {
		return tools.FetchText(context.Background(), u, p)
	}
	if res := a.pureRun(withDeclines(context.Background()), s, webCall("1", "fetch_page", map[string]any{"url": inner.URL})); !strings.Contains(res, "led to a private address (127.0.0.1)") {
		t.Fatalf("pure: %q", res)
	}
}

// Binary pages say what they are and show nothing.
func TestPureFetchBinary(t *testing.T) {
	a, s := pureWebApp(t, "autopilot")
	pureFetchHook = func(u string, p bool) (int, string, string, string, error) { return 200, u, "application/pdf", "", nil }
	if res := a.pureRun(withDeclines(context.Background()), s, webCall("1", "fetch_page", map[string]any{"url": "https://x.org/a.pdf"})); !strings.HasSuffix(res, "Not text (application/pdf), so nothing of it is shown.") {
		t.Fatalf("pdf: %q", res)
	}
}
