//go:build linux

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// profileSiteCDP is profileSite for the Chrome-family tests (which build on every OS).
func profileSiteCDP(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/set", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query().Get("v")
		http.SetCookie(w, &http.Cookie{Name: "who", Value: v, Path: "/", MaxAge: 86400})
		fmt.Fprintf(w, `<!doctype html><title>set %s</title><body><p>stored %s</p><script>localStorage.setItem('who', %q)</script></body>`, v, v, v)
	})
	mux.HandleFunc("/get", func(w http.ResponseWriter, r *http.Request) {
		c := "none"
		if k, err := r.Cookie("who"); err == nil {
			c = k.Value
		}
		fmt.Fprintf(w, `<!doctype html><title>get</title><body><p>server-cookie: %s</p><p id="ls">ls: pending</p>
<script>document.getElementById('ls').textContent = 'ls: ' + (localStorage.getItem('who') || 'none')</script></body>`, c)
	})
	mux.HandleFunc("/favicon.ico", http.NotFound)
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func wantBoth(t *testing.T, page, cookie, ls string) {
	t.Helper()
	if !strings.Contains(page, "server-cookie: "+cookie) || !strings.Contains(page, "ls: "+ls) {
		t.Fatalf("want cookie %s and ls %s, got:\n%s", cookie, ls, page)
	}
}

// TestBrowserProfilesChromiumLive runs a real Chrome-family browser over DevTools: a named profile and throwaway
// profiles are browser contexts that never see the default profile's cookies or storage, or each other's; tabs of
// one named profile share them; the view labels each tab; a throwaway context goes with its last tab.
func TestBrowserProfilesChromiumLive(t *testing.T) {
	a, _ := browserTest(t)
	resetProfilesForTest(t)
	site := profileSiteCDP(t)

	out := browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=main"}`)
	if strings.Contains(out, "profile") {
		t.Fatalf("a plain open talks about profiles: %s", out)
	}
	wantBoth(t, browse(t, a, `{"action":"open","url":"`+site.URL+`/get"}`), "main", "main")

	out = browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"work-2"}`)
	if !strings.Contains(out, "profile work-2") {
		t.Fatalf("named open: %s", out)
	}
	wantBoth(t, out, "none", "none")
	browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=w2","profile":"work-2"}`)

	out = browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"new"}`)
	wantBoth(t, out, "none", "none")
	i := strings.Index(out, "profile tmp-")
	if i < 0 {
		t.Fatalf("throwaway open names no id: %s", out)
	}
	eKey := out[i+len("profile ") : i+len("profile ")+12]
	if !isEphemeralKey(eKey) || !ephemeralLive(eKey) {
		t.Fatalf("throwaway key %q", eKey)
	}

	// A second tab of work-2 shares its session; the default profile still has only its own.
	wantBoth(t, browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"work-2"}`), "w2", "w2")
	wantBoth(t, browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"default"}`), "main", "main")

	v := hostBrowser.view()
	byProf := map[string]int{}
	eTab := ""
	for _, tb := range v.Tabs {
		byProf[tb.Profile]++
		if tb.Profile == eKey {
			eTab = tb.ID
		}
	}
	if byProf["work-2"] != 2 || byProf[eKey] != 1 || byProf[""] < 1 {
		t.Fatalf("tab profiles: %v (%+v)", byProf, v.Tabs)
	}
	if list := a.tabsList(context.Background()); !strings.Contains(list, "profile work-2") || !strings.Contains(list, "profile "+eKey) {
		t.Fatalf("browser_tabs list:\n%s", list)
	}

	a.BrowserCloseTab(eTab)
	if ephemeralLive(eKey) {
		t.Fatalf("throwaway profile %s still live after its last tab closed", eKey)
	}
	if _, err := parseProfileArg(eKey); err == nil {
		t.Fatal("a gone throwaway id was taken")
	}
}
