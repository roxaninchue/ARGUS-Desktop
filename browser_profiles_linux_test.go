//go:build linux && webkit2_41

package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// profileSite sets and reads a cookie and a localStorage value: /set?v=X stores X in both, /get shows what the
// server got as a cookie and what the page finds in localStorage.
func profileSite(t *testing.T) *httptest.Server {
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

// liveWebKit starts GTK with the real WebKitGTK browser for one test (skips without a display).
func liveWebKit(t *testing.T) *App {
	t.Helper()
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no GUI display for live GTK/WebKitGTK test")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("ARGUS_BROWSER_BIN", "/nope/no-chrome")
	// The test site is on loopback: a proxy in the environment (CI runners, sandboxes) must not stand in front of it.
	t.Setenv("no_proxy", "127.0.0.1,localhost")
	t.Setenv("NO_PROXY", "127.0.0.1,localhost")
	a, _, _ := deskTest(t) // before GTK, so GTK stops before deskTest's folders are removed
	if !startLiveGTK(t) {
		t.Skip("gtk_init_check failed in this environment")
	}
	t.Cleanup(hostBrowser.Stop)
	if v := a.BrowserOpen(1000, 700, 1); !v.OK || !v.Native {
		t.Fatalf("BrowserOpen native: %+v", v)
	}
	a.BrowserSetBounds(10, 40, 960, 620, true, 0, 0, 0)
	return a
}

// readUntil reads tab id until its text has want (pages settle a moment after load).
func readTabUntil(t *testing.T, id, want string) string {
	t.Helper()
	var got string
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end); {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		raw, err := linuxWK.EvalJSTab(ctx, id, "document.body ? document.body.innerText : ''")
		cancel()
		if err == nil {
			got = raw
			if strings.Contains(got, want) {
				return got
			}
		}
		time.Sleep(120 * time.Millisecond)
	}
	t.Fatalf("tab %s never showed %q; it shows %q", id, want, got)
	return got
}

func tabOfOpen(t *testing.T, out string) string {
	t.Helper()
	i := strings.Index(out, " in tab ")
	if i < 0 {
		t.Fatalf("open result names no tab: %s", out)
	}
	rest := out[i+len(" in tab "):]
	return strings.TrimSpace(rest[:strings.IndexAny(rest, ", ")])
}

// TestBrowserProfilesIsolateLive runs the real WebKitGTK browser: tabs in one profile share cookies and
// localStorage, tabs in different profiles (default, a named one, two throwaway ones) never see each other's, a
// named profile keeps its data in its own folder and across a browser restart, and a throwaway profile is gone
// (and its id refused) once its last tab closes.
func TestBrowserProfilesIsolateLive(t *testing.T) {
	a := liveWebKit(t)
	resetProfilesForTest(t)
	site := profileSite(t)

	// The default profile, as before: no profile argument.
	out := browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=main"}`)
	if strings.Contains(out, "profile") {
		t.Fatalf("a plain open now talks about profiles: %s", out)
	}
	_, mainTab, _ := linuxWK.Tabs()
	browse(t, a, `{"action":"open","url":"`+site.URL+`/get"}`)
	readTabUntil(t, mainTab, "server-cookie: main")
	readTabUntil(t, mainTab, "ls: main")

	// A named profile starts empty, then keeps its own value.
	out = browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"Work-2"}`)
	w1 := tabOfOpen(t, out)
	if !strings.Contains(out, "profile work-2") || w1 == mainTab {
		t.Fatalf("named open: %s", out)
	}
	readTabUntil(t, w1, "server-cookie: none")
	readTabUntil(t, w1, "ls: none")
	browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=w2","profile":"work-2"}`)
	if _, cur, _ := linuxWK.Tabs(); cur != w1 {
		t.Fatalf("a second open in the same profile left its tab (%s -> %s)", w1, cur)
	}

	// A second tab of the same named profile shares its session.
	w2, err := linuxWK.NewTabIn(site.URL+"/get", "work-2", true)
	if err != nil {
		t.Fatal(err)
	}
	readTabUntil(t, w2, "server-cookie: w2")
	readTabUntil(t, w2, "ls: w2")

	// A throwaway profile sees neither; a second throwaway profile doesn't see the first.
	out = browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"new"}`)
	e1 := tabOfOpen(t, out)
	eKey, _ := linuxWK.TabProfile(e1)
	if !isEphemeralKey(eKey) || !strings.Contains(out, eKey) {
		t.Fatalf("throwaway open: %s (profile %q)", out, eKey)
	}
	readTabUntil(t, e1, "server-cookie: none")
	readTabUntil(t, e1, "ls: none")
	browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=eph1","profile":"`+eKey+`"}`)
	out = browse(t, a, `{"action":"open","url":"`+site.URL+`/get","profile":"new"}`)
	e2 := tabOfOpen(t, out)
	readTabUntil(t, e2, "server-cookie: none")
	readTabUntil(t, e2, "ls: none")

	// Nothing leaked back into the default profile or the named one.
	m2, err := linuxWK.NewTabIn(site.URL+"/get", profMain, true)
	if err != nil {
		t.Fatal(err)
	}
	readTabUntil(t, m2, "server-cookie: main")
	readTabUntil(t, m2, "ls: main")
	w3, _ := linuxWK.NewTabIn(site.URL+"/get", "work-2", true)
	readTabUntil(t, w3, "server-cookie: w2")

	// The tab list and browser_tabs say which profile each tab is in.
	list := a.tabsList(context.Background())
	for _, want := range []string{"profile work-2", "profile " + eKey} {
		if !strings.Contains(list, want) {
			t.Fatalf("browser_tabs list lacks %q:\n%s", want, list)
		}
	}
	profs := a.tabsProfiles()
	if !strings.Contains(profs, "work-2") || !strings.Contains(profs, eKey) {
		t.Fatalf("browser_tabs profiles:\n%s", profs)
	}

	// The named profile's data is in its own folder.
	dir, _ := profileDir("webkit", "work-2")
	if _, err := os.Stat(filepath.Join(dir, "data")); err != nil {
		t.Fatalf("named profile folder: %v", err)
	}

	// The throwaway profile goes with its last tab, and its id is refused after.
	a.BrowserCloseTab(e1)
	if !ephemeralLive(eKey) {
		// e1 was its only tab
	} else {
		t.Fatalf("throwaway profile %s still live after its last tab closed", eKey)
	}
	if _, err := parseProfileArg(eKey); err == nil {
		t.Fatalf("a gone throwaway profile id was taken")
	}

	// A named profile keeps its sign-in across a restart of the browser.
	hostBrowser.Stop()
	time.Sleep(300 * time.Millisecond)
	if err := linuxWK.Ensure(nil); err != nil {
		t.Fatal(err)
	}
	r1, err := linuxWK.NewTabIn(site.URL+"/get", "work-2", true)
	if err != nil {
		t.Fatal(err)
	}
	readTabUntil(t, r1, "ls: w2")
	readTabUntil(t, r1, "server-cookie: w2")
	r2, _ := linuxWK.NewTabIn(site.URL+"/get", profMain, true)
	readTabUntil(t, r2, "server-cookie: main")
}

// TestBrowserProfileForgetLive deletes a named profile in the real WebKitGTK browser: its context is let go, its
// folder is gone, the default profile keeps its sign-in, and the same name opens empty afterwards.
func TestBrowserProfileForgetLive(t *testing.T) {
	a := liveWebKit(t)
	resetProfilesForTest(t)
	site := profileSite(t)
	browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=main"}`)
	out := browse(t, a, `{"action":"open","url":"`+site.URL+`/set?v=w9","profile":"gone-9"}`)
	w := tabOfOpen(t, out)
	readTabUntil(t, w, "stored w9")
	dir, _ := profileDir("webkit", "gone-9")
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("named profile folder: %v", err)
	}
	forgetConfirmHook = func(string, string) bool { return true }
	defer func() { forgetConfirmHook = nil }()
	if got := a.tabsForgetProfile("gone-9"); !strings.HasPrefix(got, "Not deleted: profile gone-9 still has tab(s) "+w+" open.") {
		t.Fatalf("an open tab didn't stop it: %s", got)
	}
	a.BrowserCloseTab(w)
	if got := a.tabsForgetProfile("gone-9"); !strings.HasPrefix(got, "Deleted profile gone-9:") {
		t.Fatalf("forget: %s", got)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("%s is still there (%v)", dir, err)
	}
	linuxWK.mu.Lock()
	_, kept := linuxWK.ctxs["gone-9"]
	linuxWK.mu.Unlock()
	if kept {
		t.Fatal("the profile's WebKitWebContext is still held")
	}
	again, err := linuxWK.NewTabIn(site.URL+"/get", "gone-9", true)
	if err != nil {
		t.Fatal(err)
	}
	readTabUntil(t, again, "server-cookie: none")
	readTabUntil(t, again, "ls: none")
	m, _ := linuxWK.NewTabIn(site.URL+"/get", profMain, true)
	readTabUntil(t, m, "server-cookie: main")
}
