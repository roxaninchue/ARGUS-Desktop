//go:build linux && webkit2_41

package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestNativeWebKitLinux runs the real embedded WebKitGTK 4.1 browser inside a live GTK3 window
// with zero Chrome binary on PATH, exercising navigation, tabs, Argus's browser tool, and snapshots.
func TestNativeWebKitLinux(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no GUI display for live GTK/WebKitGTK test")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("ARGUS_BROWSER_BIN", "/nope/no-chrome")
	t.Setenv("PATH", "")

	a, _, _ := deskTest(t) // before GTK, so GTK stops before deskTest's folders are removed
	if !startLiveGTK(t) {
		t.Skip("gtk_init_check failed in this environment")
	}
	shop := webShop(t)
	oldWait := blankWait
	blankWait = 300 * time.Millisecond
	t.Cleanup(func() { blankWait = oldWait })
	t.Cleanup(hostBrowser.Stop)

	v := a.BrowserOpen(1000, 700, 1.25)
	if !v.OK || !v.Native || v.Name != "WebKit" {
		t.Fatalf("BrowserOpen native: %+v", v)
	}
	// 0.29.2: the app page is zoomed 1.1x (as on a desktop with text scaling), so a stage at CSS (10,40) 400x300
	// sits at GTK (11,44) 440x330. Before, the native view landed at the CSS numbers taken as GTK pixels: up and
	// left of the stage on this window, and on the owner's 2 Dec 2026 screenshot 10% too far right/down and too big,
	// over the side panel. The stage is small enough to fit any test window: the window manager may give the
	// 1020x720 window less than that (a small screen, display scaling), and an 800-wide stage was then clipped to
	// the window's edge (716 or 718 instead of 880), failing on the clip rather than the mapping.
	if !a.BrowserSetBounds(10, 40, 400, 300, true, 0, 0, 0) {
		t.Fatal("BrowserSetBounds returned false")
	}
	near := func(got, want int) bool { return got >= want-2 && got <= want+2 }
	if x, y, w, h, _, _ := linuxWKTestBounds(); !near(x, 11) || !near(y, 44) || !near(w, 440) || !near(h, 330) {
		t.Fatalf("zoom-mapped bounds = %d,%d %dx%d, want ~11,44 440x330", x, y, w, h)
	}
	if _, _, _, _, hw, hh := linuxWKTestBounds(); hw > 0 && hh > 0 {
		// With the page's own viewport size, the scale is the host's GTK size over its CSS size.
		vw, vh := int(float64(hw)/1.1+0.5), int(float64(hh)/1.1+0.5)
		a.BrowserSetBounds(10, 40, 400, 300, true, vw, vh, 0)
		if x, y, w, h, _, _ := linuxWKTestBounds(); !near(x, 11) || !near(y, 44) || !near(w, 440) || !near(h, 330) {
			t.Fatalf("viewport-mapped bounds = %d,%d %dx%d, want ~11,44 440x330", x, y, w, h)
		}
		// Never past the window: a stage reaching the right edge is clipped to it.
		a.BrowserSetBounds(10, 40, vw, 560, true, vw, vh, 0)
		if x, _, w, _, _, _ := linuxWKTestBounds(); x+w > hw+1 {
			t.Fatalf("native view spills past the window: right edge %d > %d", x+w, hw)
		}
	}
	if !a.BrowserSetBounds(10, 40, 960, 620, true, 0, 0, 0) {
		t.Fatal("BrowserSetBounds returned false")
	}

	// Argus drives the native WebKit browser via the `browser` tool (zero Chrome).
	page := browse(t, a, `{"action":"open","url":"`+shop.URL+`"}`)
	if !strings.Contains(page, `Page: "Slice Shop"`) {
		t.Fatalf("native open: %s", page)
	}
	q := refOf(t, page, `"Search"`)
	page = browse(t, a, `{"action":"type","ref":`+strconv.Itoa(q)+`,"text":"margherita","submit":true}`)
	if !strings.Contains(page, "Results for margherita") {
		t.Fatalf("native type+submit: %s", page)
	}

	// Multi-tab lifecycle.
	nv := a.BrowserNewTab(shop.URL + "/menu")
	if len(nv.Tabs) < 2 {
		t.Fatalf("native new tab: %+v", nv)
	}
	tabDeadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(tabDeadline) {
		page = browse(t, a, `{"action":"read"}`)
		if strings.Contains(page, "Margherita K120") {
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !strings.Contains(page, "Margherita K120") {
		t.Fatalf("native read new tab: %s (tabs=%+v)", page, a.BrowserTabs())
	}
	cv := a.BrowserCloseTab(nv.Current)
	if len(cv.Tabs) != len(nv.Tabs)-1 {
		t.Fatalf("native close tab: got %d tabs, had %d", len(cv.Tabs), len(nv.Tabs))
	}

	// A page that still shows nothing after it loaded is reloaded once, and only once (YouTube's first load stayed
	// white until a reload by hand).
	var hits atomic.Int32
	blank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/favicon.ico" {
			http.NotFound(w, r)
			return
		}
		hits.Add(1)
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<!doctype html><title>Blank</title><body></body>`))
	}))
	defer blank.Close()
	a.BrowserNavigate(blank.URL + "/")
	for end := time.Now().Add(6 * time.Second); time.Now().Before(end) && hits.Load() < 2; {
		time.Sleep(100 * time.Millisecond)
	}
	time.Sleep(1500 * time.Millisecond)
	if n := hits.Load(); n != 2 {
		t.Fatalf("blank page loads = %d, want 2 (one reload, then left alone)", n)
	}

	// Native snapshot -> JPEG conversion works cleanly.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pngBytes, err := linuxWK.Screenshot(ctx)
	if err != nil {
		t.Fatalf("native Screenshot: %v", err)
	}
	jpg, err := nativePNGToJPEG(pngBytes)
	if err != nil {
		t.Fatalf("nativePNGToJPEG: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(jpg)); err != nil {
		t.Fatalf("invalid JPEG from native snapshot: %v", err)
	}

	// Browser tasks, phase 2: two tasks work at once, each in its own tab behind the user's, which stays in front.
	_, front, _ := linuxWK.Tabs()
	var wg sync.WaitGroup
	got := map[string]string{}
	var gotMu sync.Mutex
	for _, c := range [][2]string{{"shop", shop.URL + "/menu"}, {"other", shop.URL + "/"}} {
		wg.Add(1)
		go func(sess, u string) {
			defer wg.Done()
			tctx, cancel := context.WithTimeout(withBrowserTask(context.Background(), sess), 15*time.Second)
			defer cancel()
			nb, err := browserFor(tctx, linuxWK)
			if err != nil {
				t.Errorf("%s: %v", sess, err)
				return
			}
			out, _, err := nativeWebDo(tctx, nb, "open", map[string]any{"url": u})
			if err != nil {
				t.Errorf("%s open: %v", sess, err)
			}
			gotMu.Lock()
			got[sess] = out
			gotMu.Unlock()
		}(c[0], c[1])
	}
	wg.Wait()
	if !strings.Contains(got["shop"], "Margherita K120") || !strings.Contains(got["other"], `Page: "Slice Shop"`) {
		t.Fatalf("task tabs: %q / %q", got["shop"], got["other"])
	}
	if _, nowFront, _ := linuxWK.Tabs(); nowFront != front || taskTabOf("shop") == front || taskTabOf("other") == front || taskTabOf("shop") == taskTabOf("other") {
		t.Fatalf("front %q -> %q; task tabs %q %q", front, nowFront, taskTabOf("shop"), taskTabOf("other"))
	}
	if again, _ := browserFor(withBrowserTask(context.Background(), "shop"), linuxWK); again != nil {
		if out, _, _ := nativeWebDo(ctx, again, "read", nil); !strings.Contains(out, "Margherita K120") {
			t.Fatalf("the shop session's tab again: %q", out)
		}
	}

	if !a.BrowserClose() {
		t.Fatal("BrowserClose returned false")
	}
}

func TestWKCrashNotice(t *testing.T) {
	if m := wkCrashNotice(0, true); !strings.Contains(m, "reloaded") || !strings.Contains(m, "acceleration off") {
		t.Fatalf("crash notice: %q", m)
	}
	if m := wkCrashNotice(1, true); !strings.Contains(m, "memory") {
		t.Fatalf("memory notice: %q", m)
	}
	if m := wkCrashNotice(0, false); !strings.Contains(m, "keeps crashing") {
		t.Fatalf("loop notice: %q", m)
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	if wkSafeGraphics() {
		t.Fatal("safe graphics on with no crash recorded")
	}
	argusWKCrashed(0, 0, 1)
	if !wkSafeGraphics() {
		t.Fatal("a crash didn't record safe graphics")
	}
	if n, id := linuxWK.Notice(); id == 0 || n == "" {
		t.Fatalf("no notice after a crash: %q %d", n, id)
	}
	if b, _ := os.ReadFile(wkSafeFile()); !strings.Contains(string(b), "audio-sink=") {
		t.Fatalf("safe-graphics mark doesn't say whether an audio sink was there: %q", b)
	}
}

// The one-time wkNoAudioNotice toast became the media banner (wkMediaHint); it still says what is off and to restart.
func TestWKNoAudioNotice(t *testing.T) {
	noSink := gstMedia{Known: true, Good: true, Bad: true, Libav: true}
	if m, _ := wkMediaHint("ID=arch\n", noSink, false); !strings.Contains(m, "Video and sound are off") || !strings.Contains(m, "restart") {
		t.Fatalf("no-audio notice: %q", m)
	}
}

// 15 Dec 2026: after the app's page process crashed, the tab stack stayed hidden. It stays hidden while the
// page reloads (a call the dead page still had queued can't show it over a blank window), and the reloaded page's
// first show, with its seq counting from 1 again, brings it back.
func TestNativeWebKitLinuxHostCrashReshow(t *testing.T) {
	if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		t.Skip("no GUI display for live GTK/WebKitGTK test")
	}
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("ARGUS_BROWSER_BIN", "/nope/no-chrome")
	t.Setenv("PATH", "")
	a, _, _ := deskTest(t)
	if !startLiveGTK(t) {
		t.Skip("gtk_init_check failed in this environment")
	}
	t.Cleanup(hostBrowser.Stop)
	resetBounds(t)
	if v := a.BrowserOpen(1000, 700, 1); !v.OK || !v.Native {
		t.Fatalf("BrowserOpen native: %+v", v)
	}
	for seq := int64(1); seq <= 200; seq++ {
		a.BrowserSetBounds(10, 40, 400, 300, true, 0, 0, seq)
	}
	if !linuxWKTestStackShown() {
		t.Fatal("the tab stack isn't shown before the crash")
	}
	linuxWKTestHostCrash()
	browserBoundsReset() // what argusWKHostCrashed does
	if linuxWKTestStackShown() {
		t.Fatal("the tab stack is still shown after the app's page died")
	}
	a.BrowserSetBounds(10, 40, 400, 300, true, 0, 0, 1) // queued from before the reload committed
	if linuxWKTestStackShown() {
		t.Fatal("the tab stack came back over the reloading page")
	}
	linuxWKTestHostBack() // the reloaded page committed
	a.BrowserSetBounds(0, 0, 0, 0, false, 0, 0, 2)
	a.BrowserSetBounds(10, 40, 400, 300, true, 0, 0, 3)
	if !linuxWKTestStackShown() {
		t.Fatal("the reloaded page's show didn't bring the tab stack back")
	}
}

func TestWKHostCrashNotice(t *testing.T) {
	// Dec 2026: the first crash keeps acceleration on (browser_native_linux.c), so the notice no longer says it's off.
	if got := wkHostCrashNotice(0, true); got != "I reloaded Argus." {
		t.Fatalf("host crash notice = %q", got)
	}
}

// A first crash only turns WebKit's DMA-BUF renderer off on later starts; acceleration stays on, since drawing
// without the GPU made pages slow. A crash with that renderer already off turns acceleration off too.
func TestWKSafeGraphicsSteps(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "")
	argusWKCrashed(0, 0, 1)
	b, _ := os.ReadFile(wkSafeFile())
	if !strings.Contains(string(b), "dmabuf=on") || wkSoftwareOnly(string(b)) {
		t.Fatalf("first crash turned acceleration off: %q", b)
	}
	if wkSoftwareOnly("2026-12-01T00:00:00Z\naudio-sink=ok\n") {
		t.Fatal("an older mark turned acceleration off")
	}
	t.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	argusWKCrashed(0, 0, 1)
	b, _ = os.ReadFile(wkSafeFile())
	if !wkSoftwareOnly(string(b)) {
		t.Fatalf("a crash with the DMA-BUF renderer off kept acceleration on: %q", b)
	}
}
