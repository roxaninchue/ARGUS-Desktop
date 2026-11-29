//go:build linux

package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// A small shop to browse: a search box, a dropdown, a link, a link that opens a new tab, a button
// that's hard to hit by pixels (tiny, near the edge), and a page that refuses the browser.
func webShop(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Slice Shop</title><body style="margin:0">
<nav><a href="/menu">Menu</a> <a href="/new" target="_blank">Deals</a> <button id="tiny" style="width:12px;height:12px;padding:0;position:absolute;right:2px;top:2px" aria-label="Add tab" onclick="document.title='Tiny clicked'"></button></nav>
<h1>Order pizza</h1>
<form action="/search"><input name="q" placeholder="Search the menu" aria-label="Search"></form>
<label>Size <select id="size"><option>Small</option><option>Medium</option><option>Large</option></select></label>
<input type="password" value="secret123" aria-label="Password">
<div style="height:3000px"></div><a href="/bottom">Far away link</a></body>`)
	})
	mux.HandleFunc("/search", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<!doctype html><title>Results for %s</title><p>2 pizzas match %q</p><a href="/menu#margherita">Margherita</a>`, r.URL.Query().Get("q"), r.URL.Query().Get("q"))
	})
	mux.HandleFunc("/menu", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Menu</title><h2>Margherita K120</h2><button>Add to cart</button>`)
	})
	mux.HandleFunc("/new", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<!doctype html><title>Deals</title><p>Two for one on Tuesdays</p>`)
	})
	mux.HandleFunc("/blocked", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, `<!doctype html><title>Access Denied</title><h1>Access Denied</h1><p>You don't have permission to access "http://www.example.com/" on this server.</p>`)
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// webChrome starts a headless Chromium with its DevTools port, as the instance's browser would run.
// Skips when there is no Chromium on this machine.
func webChrome(t *testing.T) string {
	t.Helper()
	bin := ""
	for _, b := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable"} {
		if p, err := exec.LookPath(b); err == nil {
			bin = p
			break
		}
	}
	if bin == "" {
		t.Skip("no Chromium here")
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	dir, err := os.MkdirTemp("", "argus-chrome-test-*") // Chromium's helpers can outlive it a moment
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "--headless=new", "--no-sandbox", "--disable-gpu", "--disable-dev-shm-usage", "--no-first-run",
		"--window-size=1280,690", fmt.Sprintf("--remote-debugging-port=%d", port), "--remote-debugging-address=127.0.0.1", "--user-data-dir="+dir, "about:blank")
	cmd.Stdout, cmd.Stderr = nil, nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Skip("Chromium won't start: " + err.Error())
	}
	t.Cleanup(func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_, _ = cmd.Process.Wait()
		time.Sleep(50 * time.Millisecond)
		_ = os.RemoveAll(dir)
	})
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	for i := 0; i < 100 && !webAlive(base); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	if !webAlive(base) {
		t.Skip("Chromium's DevTools port didn't open")
	}
	return base
}

func webTest(t *testing.T) (*App, *fakeDesk, *deskCounts, *httptest.Server) {
	a, fd, dc := deskTest(t)
	base := webChrome(t)
	old := webEnsure
	webEnsure = func(context.Context, string) (string, error) { return base, nil }
	t.Cleanup(func() { webEnsure = old; webForget("alpine-1") })
	return a, fd, dc, webShop(t)
}

func web(t *testing.T, a *App, args string) string {
	t.Helper()
	out := tools.Run(a.env, "distro_browser", args)
	if strings.HasPrefix(out, "Error") {
		t.Fatalf("distro_browser %s: %s", args, out)
	}
	return out
}

func refOf(t *testing.T, page, label string) int {
	t.Helper()
	for _, ln := range strings.Split(page, "\n") {
		if strings.HasPrefix(ln, "[") && strings.Contains(ln, label) {
			var n int
			fmt.Sscanf(ln, "[%d]", &n)
			return n
		}
	}
	t.Fatalf("no element %q in:\n%s", label, page)
	return 0
}

// The whole job by text: open, search, open a result. 3 tool calls, no pictures, no vision model.
func TestWebOrderJobByTextNoVision(t *testing.T) {
	a, fd, dc, shop := webTest(t)
	start := time.Now()
	page := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, shop.URL))
	if !strings.Contains(page, `Page: "Slice Shop"`) || !strings.Contains(page, `text field "Search" hint="Search the menu"`) || !strings.Contains(page, "Order pizza") {
		t.Fatalf("open:\n%s", page)
	}
	if strings.Contains(page, "secret123") {
		t.Fatal("a password value is never put in the page text")
	}
	if strings.Contains(page, "Far away link") && !strings.Contains(page, "more off screen") {
		t.Fatal("elements far off screen are counted, not listed")
	}
	res := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"type","ref":%d,"text":"pepperoni","submit":true}`, refOf(t, page, `"Search"`)))
	if !strings.Contains(res, `Page: "Results for pepperoni"`) || !strings.Contains(res, "/search?q=pepperoni") {
		t.Fatalf("search:\n%s", res)
	}
	menu := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"click","ref":%d}`, refOf(t, res, "Margherita")))
	if !strings.Contains(menu, `Page: "Menu"`) || !strings.Contains(menu, "Margherita K120") {
		t.Fatalf("click:\n%s", menu)
	}
	took := time.Since(start)
	if dc.describe != 0 {
		t.Fatalf("%d vision calls, want 0", dc.describe)
	}
	if fd.frames != 3 {
		t.Fatalf("the live card gets one frame per step: %d", fd.frames)
	}
	t.Logf("open + search + open result: 3 tool calls, 0 vision calls, %.2fs in the browser", took.Seconds())
}

// A tiny button at the screen's edge: by pixels it's easy to miss; by number it's hit.
func TestWebClickTinyButtonByNumber(t *testing.T) {
	a, _, _, shop := webTest(t)
	page := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, shop.URL))
	out := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"click","ref":%d}`, refOf(t, page, `"Add tab"`)))
	if !strings.Contains(out, `Page: "Tiny clicked"`) {
		t.Fatalf("tiny button:\n%s", out)
	}
}

func TestWebDropdownAndNewTab(t *testing.T) {
	a, _, _, shop := webTest(t)
	page := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, shop.URL))
	out := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"type","ref":%d,"text":"large"}`, refOf(t, page, "options:")))
	if !strings.Contains(out, `selected="Large"`) {
		t.Fatalf("dropdown:\n%s", out)
	}
	out = web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"click","ref":%d}`, refOf(t, out, `"Deals"`)))
	if !strings.Contains(out, "opened a new tab") || !strings.Contains(out, "Two for one") {
		t.Fatalf("new tab:\n%s", out)
	}
	tabs := web(t, a, `{"instance_id":"alpine-1","action":"tabs"}`)
	if !strings.Contains(tabs, `"Deals"`) || !strings.Contains(tabs, "(current)") || !strings.Contains(tabs, `"Slice Shop"`) {
		t.Fatalf("tabs:\n%s", tabs)
	}
	back := web(t, a, `{"instance_id":"alpine-1","action":"tabs","ref":2}`)
	if !strings.Contains(back, "Switched to tab 2") {
		t.Fatal(back)
	}
}

func TestWebScrollToFarElement(t *testing.T) {
	a, _, _, shop := webTest(t)
	web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, shop.URL))
	out := web(t, a, `{"instance_id":"alpine-1","action":"scroll","direction":"bottom"}`)
	if !strings.Contains(out, `link "Far away link"`) || !strings.Contains(out, "scrolled") {
		t.Fatalf("scroll:\n%s", out)
	}
}

// Access Denied says BLOCKED and what to do: it's not proof the site doesn't exist.
func TestWebBlockedPageSaysWhatToDo(t *testing.T) {
	a, _, _, shop := webTest(t)
	out := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, shop.URL+"/blocked"))
	for _, want := range []string{"BLOCKED: this site refused THIS browser", "not proof the site or the business doesn't exist", "official site for the user's country", "quoting the source"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q:\n%s", want, out)
		}
	}
}

func TestWebBadAddressIsNotNoSuchBusiness(t *testing.T) {
	a, _, _, _ := webTest(t)
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := "http://" + l.Addr().String() + "/"
	l.Close()
	out := web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, dead))
	if !strings.Contains(out, "Couldn't load") || !strings.Contains(out, "it doesn't mean the business doesn't exist") || strings.Contains(out, "BLOCKED") {
		t.Fatalf("bad address:\n%s", out)
	}
	if h := webNavHint("net::ERR_NAME_NOT_RESOLVED"); !strings.Contains(h, "doesn't exist as typed") || !strings.Contains(h, "doesn't mean the business doesn't exist") {
		t.Fatal(h)
	}
}

// A picture only when asked; a seeing model gets it attached, otherwise one vision call.
func TestWebScreenshotOnlyWhenAsked(t *testing.T) {
	a, _, dc, shop := webTest(t)
	web(t, a, fmt.Sprintf(`{"instance_id":"alpine-1","action":"open","url":%q}`, shop.URL))
	out := web(t, a, `{"instance_id":"alpine-1","action":"screenshot","question":"Is there a cart icon?"}`)
	if dc.describe != 1 || !strings.Contains(out, "[Page view (test vision)]") {
		t.Fatalf("vision %d:\n%s", dc.describe, out)
	}
	sink := &tools.ImageSink{}
	out = tools.RunCtx(tools.WithImageSink(context.Background(), sink), a.env, "distro_browser", `{"instance_id":"alpine-1","action":"screenshot"}`)
	imgs := sink.Take()
	defer dropViews(imgs)
	if len(imgs) != 1 || dc.describe != 1 || !strings.Contains(out, "Screenshot of the page attached") {
		t.Fatalf("seeing model: %d pictures, %d vision calls:\n%s", len(imgs), dc.describe, out)
	}
	if st, err := os.Stat(imgs[0].Path); err != nil || st.Size() < 1000 {
		t.Fatalf("picture: %v", err)
	}
}
