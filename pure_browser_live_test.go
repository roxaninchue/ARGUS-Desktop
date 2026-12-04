//go:build linux

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The Stage 8 tools on a real headless Chromium (skipped where there is none): open, read, a plain click, a sign-in
// click that asks, typing, the recorder listing the page's own fetch, a GET through browser_api with the page's
// cookie, and a guarded POST that isn't called.
func TestPureBrowserLiveChromium(t *testing.T) {
	base := webChrome(t)
	a, s := pureWebApp(t, "ask")
	pureToolsHook = func() []llm.Tool { return pureSet() }
	t.Setenv("ARGUS_BROWSER_MODE", "cdp")
	oldE, oldApp := webEnsure, theApp
	webEnsure = func(context.Context, string) (string, error) { return base, nil }
	theApp = a
	t.Cleanup(func() {
		webEnsure, theApp = oldE, oldApp
		webForget(hostWebID)
		apiRec.mu.Lock()
		if apiRec.conn != nil {
			apiRec.conn.Close()
		}
		apiRec.conn, apiRec.target = nil, ""
		apiRec.mu.Unlock()
	})
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/"})
		fmt.Fprint(w, `<!doctype html><title>Shop</title><body>
<a href="/menu">Menu</a>
<form method="post" action="/login"><input name="u" aria-label="User"><input type="password" aria-label="Password"><button>Sign in</button></form>
<form action="/search"><input name="q" aria-label="Search"></form>
<p id="n">loading</p>
<script>
fetch("/api/items").then(r => r.json()).then(j => { document.getElementById("n").textContent = j.items.length + " items"; });
setTimeout(() => fetch("/api/order", {method: "POST", headers: {"X-CSRF-Token": "t0k", "Content-Type": "application/json"}, body: "{}"}), 300);
</script></body>`)
	})
	mux.HandleFunc("/api/items", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		c, _ := r.Cookie("sid")
		who := ""
		if c != nil {
			who = c.Value
		}
		fmt.Fprintf(w, `{"items":[{"id":1,"name":"Margherita"}],"sid":%q}`, who)
	})
	mux.HandleFunc("/api/order", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	})
	mux.HandleFunc("/menu", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Menu</title><h2>Margherita K120</h2>`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	var cards []string
	pureConfirmHook = func(d string) bool { cards = append(cards, d); return false }
	ctx, cancel := context.WithTimeout(withDeclines(context.Background()), 90*time.Second)
	defer cancel()
	run := func(name string, m map[string]any) string {
		out, _ := pureFixCalls([]llm.ToolCall{webCall("1", name, m)}, stage8Sent...)
		return a.pureRun(ctx, s, out[0])
	}
	page := run("browser_open", map[string]any{"url": srv.URL})
	if !strings.Contains(page, `Page: "Shop"`) || !strings.Contains(page, `link "Menu"`) {
		t.Fatalf("open:\n%s", page)
	}
	time.Sleep(800 * time.Millisecond)
	page = run("browser_read", map[string]any{})
	if !strings.Contains(page, "1 items") {
		t.Fatalf("read:\n%s", page)
	}
	ref := func(label string) int { return refOf(t, page, label) }
	signIn, menu := ref(`button "Sign in"`), ref(`link "Menu"`)
	if res := run("browser_click", map[string]any{"ref": signIn}); res != "Not clicked: the user declined this click." || len(cards) != 1 || !strings.HasPrefix(cards[0], `button "Sign in" · 127.0.0.1:`) {
		t.Fatalf("sign in: %q %v", res, cards)
	}
	list := run("browser_api", map[string]any{})
	if !strings.Contains(list, "GET /api/items · 200 · application/json · {items: [{id: number, name: string}], sid: string}") ||
		!strings.Contains(list, "POST /api/order · 200 · application/json · {ok: boolean} · sends x-csrf-token") {
		t.Fatalf("list:\n%s", list)
	}
	if res := run("browser_api", map[string]any{"url": "/api/items"}); !strings.HasPrefix(res, "HTTP 200 · GET "+srv.URL+"/api/items · application/json") || !strings.Contains(res, `"sid": "abc"`) {
		t.Fatalf("get with the page's cookie: %q", res)
	}
	if res := run("browser_api", map[string]any{"url": "/api/order", "method": "POST", "body": "{}"}); !strings.Contains(res, "sends a x-csrf-token header") {
		t.Fatalf("guarded: %q", res)
	}
	if res := run("browser_type", map[string]any{"ref": ref(`field "Search"`), "text": "pizza"}); !strings.Contains(res, `"pizza" into [`) {
		t.Fatalf("type: %q", res)
	}
	if res := run("browser_click", map[string]any{"ref": menu}); !strings.Contains(res, `Page: "Menu"`) || len(cards) != 1 {
		t.Fatalf("menu: %q %v", res, cards)
	}
	if res := run("browser_close", map[string]any{}); !strings.HasPrefix(res, "Closed the tab") && !strings.HasPrefix(res, "Not closed:") {
		t.Fatalf("close: %q", res)
	}
}
