package main

// The built-in browser (0.24.4): Overview › Browser. A real Chrome-family browser (Chrome,
// Chromium, Edge, Brave or Vivaldi already on This Computer) runs headless with its own profile in
// ~/.argus/browser, and Argus Desktop shows it live in its own view: the page streams in as
// pictures (DevTools screencast), and the user's mouse, wheel and keys go back to the page. Argus
// drives the same browser with the `browser` tool, which reads pages as text with numbered
// elements (desk_cdp.go's webDo, the same engine as distro_browser), so it never guesses pixels.
//
// The user can watch Argus work, press Take over to use the page themselves (Argus waits), and
// Hand back. Sign-ins made here stay in the browser's own profile, never in the user's main
// browser.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/hidecmd"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// hostWebID is the built-in browser's key in webSessM (instance browsers use their instance id).
const hostWebID = "argus-browser"

// browserFrameRoute serves the latest live-view frame as raw JPEG/PNG bytes via the Wails asset
// server instead of pushing large base64 strings through JS event evaluation on every frame.
const browserFrameRoute = "/argus/browser/frame/"

// browserLinger keeps the "Argus is working" bar up for a moment after a step, so it doesn't blink between steps.
const browserLinger = 2500 * time.Millisecond

// browserSettle is when the state is sent once more after a step ends. It has to come after both lingers
// (browserLinger and coopLinger) have run out: sent any sooner, the last state still says Argus is working and
// the bar stays on "Clicking… Use the page or take over" after the run is over.
const browserSettle = coopLinger + 400*time.Millisecond

type hostBrowserT struct {
	mu   sync.Mutex
	cmd  *exec.Cmd
	base string
	bin  string
	name string
	ua   string

	// The live view.
	cast         *cdpConn
	castTarget   string
	castW        int
	castH        int
	castDPR      float64
	launchedDPR  float64
	viewing      bool // the Browser view is on screen (frames are only made while it is)
	frameMeta    hostFrameMeta
	frameBytes   []byte
	frameMime    string
	frameSeq     uint64
	frameTarget  string
	settleTimer  *time.Timer
	settleGen    uint64
	settling     bool
	settleDoneAt time.Time
	lastURL      string
	lastTitle    string
	loading      bool

	// Who has it.
	driving  bool   // a browser tool call is running
	action   string // what it is doing, in words
	lastAct  time.Time
	taken    bool          // the user pressed Take over
	handBack chan struct{} // closed on Hand back
}

type hostFrameMeta struct {
	W, H             float64 // the page's CSS size the frame shows
	Scale            float64
	ScrollX, ScrollY float64
}

var hostBrowser = &hostBrowserT{castW: 1280, castH: 800, castDPR: 1}

// BrowserView is what the Browser view draws besides the picture.
type BrowserView struct {
	OK       bool         `json:"ok"`
	Native   bool         `json:"native,omitempty"` // true when rendered directly by the OS native webview
	Error    string       `json:"error,omitempty"`
	Notice   string       `json:"notice,omitempty"`    // shown once: a page crashed and was reloaded (native WebKit)
	NoticeID int          `json:"notice_id,omitempty"` // changes with each new notice
	MediaMsg string       `json:"media_msg,omitempty"` // a banner kept while web video can't fully play (missing GStreamer plugins)
	MediaCmd string       `json:"media_cmd,omitempty"` // the install command for it
	Perms    []PermAsk    `json:"perms"`               // always sent (null = nothing waiting), so the bar clears; the current tab's site asks for the mic, camera… (browser_permissions.go)
	System   string       `json:"system,omitempty"`    // why this page should open in the user's own browser (DRM, Google sign-in)
	Missing  bool         `json:"missing,omitempty"`   // no Chrome-family browser on this computer
	Name     string       `json:"name,omitempty"`      // which browser runs it (WebKit, WebView2, Chrome…)
	Engine   string       `json:"engine,omitempty"`    // webkitgtk, wkwebview, webview2 or chromium (browser_engine.go)
	URL      string       `json:"url"`
	Title    string       `json:"title"`
	Loading  bool         `json:"loading"`
	Tabs     []BrowserTab `json:"tabs"`
	Current  string       `json:"current"`
	Driving  bool         `json:"driving"`
	Action   string       `json:"action,omitempty"`
	Taken    bool         `json:"taken"`
}

type BrowserTab struct {
	ID    string `json:"id"`
	URL   string `json:"url"`
	Title string `json:"title"`
	// Favicon (0.24.5): the site's own icon, so a tab shows it instead of a made-up letter. Only http(s) and
	// data:image addresses are passed on.
	Favicon string `json:"favicon,omitempty"`
	// Profile (Unreleased) is the browser profile the tab lives in: "" for the default shared profile, a name
	// ("work-2") for a persistent isolated one, a tmp- id for a throwaway one (browser_profiles.go).
	Profile string `json:"profile,omitempty"`
	// Who is in it (browser_coop.go): Agent, a tab Argus opened (or a task works in); Working, Argus is working in it
	// right now; User, the user took it over. The strip draws a badge for each.
	Agent   bool `json:"agent,omitempty"`
	Working bool `json:"working,omitempty"`
	User    bool `json:"user,omitempty"`
}

// tabFavicon keeps only an icon address the view can show safely.
func tabFavicon(u string) string {
	u = strings.TrimSpace(u)
	if len(u) > 4096 {
		return ""
	}
	l := strings.ToLower(u)
	if strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "data:image/") {
		return u
	}
	return ""
}

// ---------- Finding and starting the browser ----------

// hostBrowserCandidates lists the Chrome-family browsers to try on this OS, best first.
func hostBrowserCandidates() []struct{ name, path string } {
	type c = struct{ name, path string }
	var out []c
	if p := strings.TrimSpace(os.Getenv("ARGUS_BROWSER_BIN")); p != "" {
		out = append(out, c{"Chromium", p})
	}
	switch runtime.GOOS {
	case "windows":
		pf, pf86, la := os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA")
		for _, root := range []string{pf, pf86, la} {
			if root == "" {
				continue
			}
			out = append(out,
				c{"Chrome", filepath.Join(root, `Google\Chrome\Application\chrome.exe`)},
				c{"Edge", filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`)},
				c{"Brave", filepath.Join(root, `BraveSoftware\Brave-Browser\Application\brave.exe`)},
				c{"Chromium", filepath.Join(root, `Chromium\Application\chrome.exe`)},
				c{"Vivaldi", filepath.Join(root, `Vivaldi\Application\vivaldi.exe`)})
		}
	case "darwin":
		home, _ := os.UserHomeDir()
		for _, root := range []string{"/Applications", filepath.Join(home, "Applications")} {
			out = append(out,
				c{"Chrome", filepath.Join(root, "Google Chrome.app/Contents/MacOS/Google Chrome")},
				c{"Chromium", filepath.Join(root, "Chromium.app/Contents/MacOS/Chromium")},
				c{"Edge", filepath.Join(root, "Microsoft Edge.app/Contents/MacOS/Microsoft Edge")},
				c{"Brave", filepath.Join(root, "Brave Browser.app/Contents/MacOS/Brave Browser")},
				c{"Vivaldi", filepath.Join(root, "Vivaldi.app/Contents/MacOS/Vivaldi")})
		}
	}
	for _, n := range []struct{ name, bin string }{
		{"Chrome", "google-chrome-stable"}, {"Chrome", "google-chrome"}, {"Chromium", "chromium"}, {"Chromium", "chromium-browser"},
		{"Brave", "brave-browser"}, {"Brave", "brave"}, {"Edge", "microsoft-edge-stable"}, {"Edge", "microsoft-edge"},
		{"Vivaldi", "vivaldi-stable"}, {"Vivaldi", "vivaldi"}, {"Chromium", "chrome"}, {"Chromium", "chrome-headless-shell"},
	} {
		if p, err := exec.LookPath(n.bin); err == nil {
			out = append(out, c{n.name, p})
		}
	}
	return out
}

func hostBrowserFind() (name, path string) {
	for _, c := range hostBrowserCandidates() {
		if st, err := os.Stat(c.path); err == nil && !st.IsDir() {
			return c.name, c.path
		}
	}
	return "", ""
}

var errNoHostBrowser = errors.New("no Chrome, Chromium, Edge, Brave or Vivaldi on this computer: install one (Chromium is free) and open Browser again")

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func hostBrowserProfile() string { return filepath.Join(config.Dir(), "browser") }

// ensure starts the browser if it isn't running and returns its DevTools address.
func (b *hostBrowserT) ensure(ctx context.Context) (string, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.base != "" && webAlive(b.base) {
		return b.base, nil
	}
	b.stopLocked()
	name, bin := hostBrowserFind()
	if bin == "" {
		return "", errNoHostBrowser
	}
	port, err := freePort()
	if err != nil {
		return "", err
	}
	prof := hostBrowserProfile()
	_ = os.MkdirAll(prof, 0o700)
	// A crash or kill leaves a lock that makes the next start open a window of the user's own
	// browser instead; it is ours (its own folder), so clear it.
	for _, f := range []string{"SingletonLock", "SingletonSocket", "SingletonCookie"} {
		_ = os.Remove(filepath.Join(prof, f))
	}
	winW, winH := max(b.castW, 320), max(b.castH, 240)
	liveDPR := clampLiveDPR(b.castDPR)
	// Headless by default. ARGUS_CHROMIUM_HEADLESS=0 (Chromium engine prototype) runs a real windowed browser
	// parked off screen instead, which loads Chrome's components (Widevine in Google Chrome builds); the view
	// still streams it the same way. On Wayland the compositor may ignore the position and show the window.
	mode := "--headless=new"
	if strings.TrimSpace(os.Getenv("ARGUS_CHROMIUM_HEADLESS")) == "0" {
		mode = "--window-position=-32000,-32000"
	}
	args := []string{
		mode, "--remote-debugging-address=127.0.0.1", fmt.Sprintf("--remote-debugging-port=%d", port),
		// navigator.webdriver stays false, as in the user's own browser: sites (Google sign-in among them)
		// treat a page that says it is automated as a bot.
		"--disable-blink-features=AutomationControlled",
		"--user-data-dir=" + prof, "--no-first-run", "--no-default-browser-check", "--disable-features=Translate,MediaRouter",
		"--hide-crash-restore-bubble", "--disable-session-crashed-bubble", "--noerrdialogs", "--password-store=basic",
		fmt.Sprintf("--window-size=%d,%d", winW, winH), "--force-color-profile=srgb", "--disable-smooth-scrolling",
	}
	if liveDPR > 1 {
		args = append(args, "--force-device-scale-factor="+strconv.FormatFloat(liveDPR, 'f', -1, 64))
	}
	args = append(args, "about:blank")
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		args = append(args, "--no-sandbox")
	}
	cmd := hidecmd.Hide(exec.Command(bin, args...))
	cmd.Stdout, cmd.Stderr = nil, nil
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("%s didn't start: %v", name, err)
	}
	go func() { _ = cmd.Wait() }()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	deadline := time.Now().Add(20 * time.Second)
	for !webAlive(base) {
		if time.Now().After(deadline) || ctx.Err() != nil {
			_ = cmd.Process.Kill()
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			return "", fmt.Errorf("%s started but its DevTools port didn't open", name)
		}
		time.Sleep(120 * time.Millisecond)
	}
	b.cmd, b.base, b.bin, b.name, b.launchedDPR = cmd, base, bin, name, liveDPR
	b.ua = hostBrowserUA(base)
	return base, nil
}

// clampLiveDPR chooses a HiDPI compositor scale for live screencasts: sharp on 1.25x–1.5x screens
// while avoiding 4x pixel area overhead during scrolling on 2x monitors (idle lossless PNG settle
// still captures at the full Emulation deviceScaleFactor).
func clampLiveDPR(dpr float64) float64 {
	if dpr <= 1.01 {
		return 1
	}
	if dpr > 1.5 {
		return 1.5
	}
	return math.Round(dpr*100) / 100
}

// hostBrowserUA is the browser's own user agent without "Headless", so sites see a normal browser.
func hostBrowserUA(base string) string {
	resp, err := webHTTP.Get(base + "/json/version")
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var v struct {
		UA string `json:"User-Agent"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&v)
	return strings.Replace(v.UA, "HeadlessChrome", "Chrome", 1)
}

func (b *hostBrowserT) cancelSettleLocked() {
	b.settleGen++
	b.settling = false
	b.settleDoneAt = time.Time{}
	if b.settleTimer != nil {
		b.settleTimer.Stop()
		b.settleTimer = nil
	}
}

func (b *hostBrowserT) stopLocked() {
	b.cancelSettleLocked()
	if b.cast != nil {
		b.cast.Close()
		b.cast = nil
	}
	b.castTarget = ""
	b.frameBytes, b.frameMime, b.frameTarget = nil, "", ""
	b.launchedDPR = 0
	if b.cmd != nil && b.cmd.Process != nil {
		_ = b.cmd.Process.Kill()
	}
	b.cmd, b.base = nil, ""
}

// Stop closes the browser (the app is quitting).
func (b *hostBrowserT) Stop() {
	if v := b.view(); v.Native {
		saveBrowserTabs(v) // the tabs as they were when Argus quit
	}
	if platformNativeBrowser != nil {
		platformNativeBrowser.Stop()
	}
	webForget(hostWebID)
	b.mu.Lock()
	b.stopLocked()
	b.mu.Unlock()
}

func (b *hostBrowserT) castMetrics() (w, h int, dpr float64, ua string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	w, h, dpr, ua = b.castW, b.castH, b.castDPR, b.ua
	if w < 200 {
		w = 1280
	}
	if h < 150 {
		h = 800
	}
	if dpr < 1 || dpr > 3 {
		dpr = 1
	}
	return
}

// prepTarget makes a tab look like a normal desktop browser to the page (user agent without
// "Headless"), and the size of the Browser view when it is open.
func (b *hostBrowserT) prepTarget(ctx context.Context, c *cdpConn) {
	w, h, dpr, ua := b.castMetrics()
	if ua != "" {
		_, _ = c.Call(ctx, "Network.setUserAgentOverride", map[string]any{"userAgent": ua})
	}
	_, _ = c.Call(ctx, "Emulation.setDeviceMetricsOverride", map[string]any{
		"width": w, "height": h, "deviceScaleFactor": dpr, "mobile": false,
	})
}

// ---------- The live view ----------

func (b *hostBrowserT) currentTargetLocked() (webTarget, error) {
	pages, err := webTargets(b.base)
	if err != nil {
		return webTarget{}, err
	}
	want := b.castTarget
	if s := webSessM[hostWebID]; s != nil && s.target != "" {
		want = s.target // the tab Argus works in is the one on screen
	}
	for _, p := range pages {
		if p.ID == want {
			return p, nil
		}
	}
	if len(pages) > 0 {
		return pages[0], nil
	}
	return webNewTarget(b.base)
}

// syncCast points the screencast at the current tab and starts it if the view is on screen.
func (b *hostBrowserT) syncCast(ctx context.Context) error {
	if _, err := b.ensure(ctx); err != nil {
		return err
	}
	webMu.Lock()
	b.mu.Lock()
	t, err := b.currentTargetLocked()
	webMu.Unlock()
	if err != nil {
		b.mu.Unlock()
		return err
	}
	if b.cast != nil && !b.cast.closed.Load() && b.castTarget == t.ID {
		viewing := b.viewing
		c := b.cast
		needFrame := b.frameSeq == 0
		b.mu.Unlock()
		if viewing {
			b.prepTarget(ctx, c)
			_, _ = c.Call(ctx, "Page.startScreencast", b.castParams())
			if needFrame {
				b.scheduleSettle(t.ID, 160*time.Millisecond)
			}
		}
		return nil
	}
	b.cancelSettleLocked()
	b.frameBytes, b.frameMime, b.frameTarget = nil, "", ""
	if b.cast != nil {
		b.cast.Close()
	}
	b.castTarget, b.lastURL, b.lastTitle = t.ID, t.URL, t.Title
	b.mu.Unlock()
	c, err := cdpDialEv(ctx, t.WS, b.onCastEvent(t.ID))
	if err != nil {
		return err
	}
	b.mu.Lock()
	if b.castTarget != t.ID { // superseded while dialing
		b.mu.Unlock()
		c.Close()
		return nil
	}
	b.cast = c
	viewing := b.viewing
	b.mu.Unlock()
	_, _ = c.Call(ctx, "Page.enable", nil)
	b.prepTarget(ctx, c)
	if viewing {
		_, _ = c.Call(ctx, "Page.startScreencast", b.castParams())
		b.scheduleSettle(t.ID, 160*time.Millisecond)
	}
	b.emitState()
	return nil
}

func (b *hostBrowserT) castParams() map[string]any {
	w, h, dpr, _ := b.castMetrics()
	liveDPR := clampLiveDPR(dpr)
	mw := int(math.Round(float64(w) * liveDPR))
	mh := int(math.Round(float64(h) * liveDPR))
	const maxLiveW, maxLiveH = 2400, 1500
	if mw > maxLiveW || mh > maxLiveH {
		scale := math.Min(float64(maxLiveW)/float64(mw), float64(maxLiveH)/float64(mh))
		mw = max(320, int(math.Round(float64(mw)*scale)))
		mh = max(240, int(math.Round(float64(mh)*scale)))
	}
	return map[string]any{"format": "jpeg", "quality": 90, "maxWidth": mw, "maxHeight": mh, "everyNthFrame": 1}
}

func (b *hostBrowserT) latestFrame() ([]byte, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.frameBytes, b.frameMime
}

// browserFrameHandler serves /argus/browser/frame/* as raw JPEG/PNG bytes via Wails AssetServer.
func browserFrameHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, browserFrameRoute) {
			next.ServeHTTP(w, r)
			return
		}
		data, mime := hostBrowser.latestFrame()
		if len(data) == 0 {
			http.NotFound(w, r)
			return
		}
		if mime == "" {
			mime = "image/jpeg"
		}
		w.Header().Set("Content-Type", mime)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		_, _ = w.Write(data)
	})
}

func (b *hostBrowserT) scheduleSettle(target string, delay time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.viewing || b.castTarget != target {
		return
	}
	b.settleGen++
	gen := b.settleGen
	if b.settleTimer != nil {
		b.settleTimer.Stop()
	}
	b.settleTimer = time.AfterFunc(delay, func() {
		b.captureSettleFrame(target, gen)
	})
}

func (b *hostBrowserT) emitFrame(target, mime, rawB64 string, data []byte, w, h float64, scheduleSettle bool, onlyIfGen uint64) {
	b.mu.Lock()
	if b.castTarget != target || !b.viewing || (onlyIfGen != 0 && b.settleGen != onlyIfGen) {
		b.mu.Unlock()
		return
	}
	b.frameSeq++
	seq := b.frameSeq
	b.frameBytes = data
	b.frameMime = mime
	b.frameTarget = target
	b.settleGen++
	gen := b.settleGen
	if b.settleTimer != nil {
		b.settleTimer.Stop()
		b.settleTimer = nil
	}
	if scheduleSettle {
		b.settleDoneAt = time.Time{}
		b.settleTimer = time.AfterFunc(220*time.Millisecond, func() {
			b.captureSettleFrame(target, gen)
		})
	} else if mime == "image/png" {
		b.settleDoneAt = time.Now()
	}
	b.mu.Unlock()

	if theApp == nil {
		return
	}
	ev := map[string]any{
		"target": target,
		"seq":    seq,
		"mime":   mime,
		"w":      w,
		"h":      h,
	}
	// When termEmitHook is installed (tests and the file:// screenshot bridge), keep inline base64
	// so runners without the Wails asset server still render frames.
	if termEmitHookFn() != nil {
		ev["img_b64"] = rawB64
	}
	theApp.termEmit("browser_frame", ev)
}

// captureSettleFrame captures one lossless native-DPI PNG after live screencast motion pauses,
// snapping text and UI chrome from lossy JPEG to pixel-sharp PNG without slowing down scrolling.
func (b *hostBrowserT) captureSettleFrame(target string, gen uint64) {
	b.mu.Lock()
	if !b.viewing || b.loading || b.castTarget != target || b.settleGen != gen || b.settling || b.cast == nil || b.cast.closed.Load() {
		b.mu.Unlock()
		return
	}
	b.settling = true
	c := b.cast
	w, h := b.frameMeta.W, b.frameMeta.H
	if w <= 0 || h <= 0 {
		w, h = float64(b.castW), float64(b.castH)
	}
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		b.settling = false
		b.mu.Unlock()
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := c.Call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"})
	if err != nil {
		return
	}
	var r struct {
		Data string `json:"data"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Data == "" {
		return
	}
	pngBytes, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil || len(pngBytes) == 0 {
		return
	}
	b.emitFrame(target, "image/png", r.Data, pngBytes, w, h, false, gen)
}

func (b *hostBrowserT) onCastEvent(target string) func(string, json.RawMessage) {
	return func(method string, params json.RawMessage) {
		switch method {
		case "Page.screencastFrame":
			var f struct {
				Data      string `json:"data"`
				SessionID int    `json:"sessionId"`
				Metadata  struct {
					DeviceWidth     float64 `json:"deviceWidth"`
					DeviceHeight    float64 `json:"deviceHeight"`
					PageScaleFactor float64 `json:"pageScaleFactor"`
					ScrollOffsetX   float64 `json:"scrollOffsetX"`
					ScrollOffsetY   float64 `json:"scrollOffsetY"`
				} `json:"metadata"`
			}
			if json.Unmarshal(params, &f) != nil {
				return
			}
			b.mu.Lock()
			c := b.cast
			cur := b.castTarget == target
			sameScroll := b.frameMeta.ScrollX == f.Metadata.ScrollOffsetX && b.frameMeta.ScrollY == f.Metadata.ScrollOffsetY
			// Page.captureScreenshot itself triggers a compositor frame; ignore that self-echo
			// when scroll position and user input haven't changed so the lossless PNG sticks.
			echo := b.frameSeq > 0 && !b.loading && sameScroll && (b.settling || (b.frameMime == "image/png" && !b.settleDoneAt.IsZero() && time.Since(b.settleDoneAt) < 150*time.Millisecond))
			b.frameMeta = hostFrameMeta{
				W:       f.Metadata.DeviceWidth,
				H:       f.Metadata.DeviceHeight,
				Scale:   f.Metadata.PageScaleFactor,
				ScrollX: f.Metadata.ScrollOffsetX,
				ScrollY: f.Metadata.ScrollOffsetY,
			}
			b.mu.Unlock()
			if c != nil {
				_ = c.Send("Page.screencastFrameAck", map[string]any{"sessionId": f.SessionID})
			}
			if cur && !echo && f.Data != "" {
				if rawBytes, err := base64.StdEncoding.DecodeString(f.Data); err == nil && len(rawBytes) > 0 {
					b.emitFrame(target, "image/jpeg", f.Data, rawBytes, f.Metadata.DeviceWidth, f.Metadata.DeviceHeight, true, 0)
				}
			}
		case "Page.frameNavigated":
			var f struct {
				Frame struct {
					ParentID string `json:"parentId"`
					URL      string `json:"url"`
				} `json:"frame"`
			}
			if json.Unmarshal(params, &f) == nil && f.Frame.ParentID == "" {
				b.mu.Lock()
				b.lastURL, b.lastTitle, b.loading = f.Frame.URL, "", true
				b.mu.Unlock()
				b.emitState()
			}
		case "Page.navigatedWithinDocument":
			var f struct {
				URL string `json:"url"`
			}
			if json.Unmarshal(params, &f) == nil {
				b.mu.Lock()
				b.lastURL = f.URL
				b.mu.Unlock()
				b.emitState()
			}
		case "Page.loadEventFired", "Page.domContentEventFired":
			go b.refreshTitle(method == "Page.loadEventFired")
		case "Page.frameStartedLoading":
			b.mu.Lock()
			b.loading = true
			b.mu.Unlock()
			b.emitState()
		case "Page.frameStoppedLoading":
			go func() {
				b.refreshTitle(true)
				b.scheduleSettle(target, 150*time.Millisecond)
			}()
		}
	}
}

func (b *hostBrowserT) refreshTitle(done bool) {
	b.mu.Lock()
	c := b.cast
	b.mu.Unlock()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var r struct {
		T string `json:"t"`
		U string `json:"u"`
	}
	if c.eval(ctx, "({t: document.title, u: location.href})", &r) == nil {
		b.mu.Lock()
		b.lastTitle, b.lastURL = r.T, r.U
		if done {
			b.loading = false
		}
		b.mu.Unlock()
	}
	b.emitState()
}

func (b *hostBrowserT) view() BrowserView {
	b.mu.Lock()
	driving := b.driving || time.Since(b.lastAct) < browserLinger
	action, taken := b.action, b.taken
	v := BrowserView{OK: b.base != "", Name: b.name, Engine: engineLabel(false), URL: b.lastURL, Title: b.lastTitle, Loading: b.loading, Current: b.castTarget,
		Driving: driving, Action: action, Taken: taken}
	base := b.base
	b.mu.Unlock()
	if nb := activeNativeBrowser(); nb != nil {
		tabs, cur, loading := nb.Tabs()
		if tabs == nil {
			tabs = []BrowserTab{}
		}
		var curURL, curTitle string
		for _, t := range tabs {
			if t.ID == cur {
				curURL, curTitle = t.URL, t.Title
				break
			}
		}
		nv := BrowserView{
			OK:      true,
			Native:  true,
			Name:    nb.Name(),
			Engine:  engineLabel(true),
			URL:     curURL,
			Title:   curTitle,
			Loading: loading,
			Tabs:    coopAnnotate(withSleeping(tabs)), // tabs restored asleep (browser_session.go) follow the live ones
			Current: cur,
			Driving: driving || coopIsWorking(cur),
			Action:  action,
			Taken:   coopTaken(cur), // Take over is per tab (browser_coop.go)
		}
		if n, ok := nb.(noticer); ok {
			nv.Notice, nv.NoticeID = n.Notice()
		}
		if m, ok := nb.(mediaHinter); ok {
			nv.MediaMsg, nv.MediaCmd = m.MediaHint()
		}
		live := make(map[string]string, len(tabs))
		for _, t := range tabs {
			live[t.ID] = t.URL
		}
		browserPerms.prune(live, time.Now())
		nv.Perms = browserPerms.waiting(cur)
		nv.System = browserSystemHint(nv.URL, nv.Engine)
		return nv
	}
	if base != "" {
		if pages, err := webTargets(base); err == nil {
			profs := cdpTabProfiles(context.Background(), base, pages)
			for _, p := range pages {
				v.Tabs = append(v.Tabs, BrowserTab{ID: p.ID, URL: p.URL, Title: p.Title, Favicon: tabFavicon(p.Favicon), Profile: profs[p.ID]})
			}
		}
	}
	if v.Tabs == nil {
		v.Tabs = []BrowserTab{}
	}
	v.Tabs = coopAnnotate(v.Tabs)
	v.Taken = taken || coopTaken(v.Current)
	v.System = browserSystemHint(v.URL, v.Engine)
	return v
}

func (b *hostBrowserT) emitState() {
	v := b.view()
	if v.Native {
		saveBrowserTabs(v) // remembered for the next launch (browser_session.go)
	}
	if theApp != nil {
		theApp.termEmit("browser_state", v)
	}
}

func (b *hostBrowserT) castConn() *cdpConn {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cast == nil || b.cast.closed.Load() {
		return nil
	}
	return b.cast
}

// ---------- What the Browser view calls ----------

// BrowserOpen starts the browser (if needed) and the live view of its current tab.
func (a *App) BrowserOpen(w, h int, dpr float64) BrowserView {
	b := hostBrowser
	b.mu.Lock()
	b.viewing = true
	b.setSizeLocked(w, h, dpr)
	b.mu.Unlock()
	if nb := activeNativeBrowser(); nb != nil {
		if err := nb.Ensure(b.emitState); err != nil {
			return BrowserView{OK: false, Native: true, Name: nb.Name(), Error: err.Error(), Tabs: []BrowserTab{}}
		}
		restoreBrowserTabs(nb) // once per launch: the tabs from last time (browser_session.go)
		return b.view()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := b.syncCast(ctx); err != nil {
		v := b.view()
		v.OK, v.Error, v.Missing = false, err.Error(), errors.Is(err, errNoHostBrowser)
		return v
	}
	go b.refreshTitle(false)
	return b.view()
}

// boundsMu and boundsSeq keep the native view's moves in order. Each binding call runs on its own goroutine, so
// while a window is dragged (one call per frame) an older position could land after a newer one and leave the page
// where the window used to be. Calls apply one at a time, and one older than the last applied is dropped.
//
// 15 Dec 2026: the in-app browser stayed black after the app's page process crashed on Linux. The native side
// hid the view and reloaded the page; the reloaded page counts seq from 1 again, so every show it sent was "older"
// than the last one applied and was dropped. Now a seq far below the last one is a new page (a reload), not a late
// call, and after the native side hid the view on its own (browserBoundsReset) the next call is applied whatever its seq.
var (
	boundsMu   sync.Mutex
	boundsSeq  int64
	boundsLost bool // the native side hid the view on its own (the app's page died); the next call always applies
)

// boundsReorderWindow is how far behind the last applied seq a late call can be. Calls race only while they wait on
// boundsMu, a few frames at most, so a seq further back than this comes from a page that started counting again.
const boundsReorderWindow = 64

// boundsApply says whether a BrowserSetBounds call with this seq should be applied, given the last applied seq and
// whether the native side hid the view behind our back (then the screen no longer shows what the last call asked for).
func boundsApply(seq, last int64, lost bool) bool {
	switch {
	case seq <= 0 || seq > last:
		return true
	case lost:
		return true
	case last-seq > boundsReorderWindow:
		return true // the page reloaded and counts from 1 again
	}
	return false
}

// browserBoundsReset is called when the native side hid the view on its own (the app's page crashed and is reloading,
// browser_native_linux.go): the reloaded page's first bounds are applied, and its seq starts the count again.
func browserBoundsReset() {
	boundsMu.Lock()
	boundsLost = true
	boundsMu.Unlock()
}

// BrowserSetBounds positions and shows or hides the native OS webview over the .ab-stage rect.
// Coordinates are CSS pixels relative to the Argus window's content area; vw x vh is the page's CSS viewport
// (window.innerWidth x innerHeight), so a backend can map CSS pixels to its own (0 when unknown). seq counts up
// from the page for each call (0: no order, always applied).
func (a *App) BrowserSetBounds(x, y, w, h int, visible bool, vw, vh int, seq int64) bool {
	nb := activeNativeBrowser()
	if nb == nil {
		return false
	}
	boundsMu.Lock()
	defer boundsMu.Unlock()
	if !boundsApply(seq, boundsSeq, boundsLost) {
		return true // a newer position already landed
	}
	if seq > 0 {
		boundsSeq = seq
	}
	boundsLost = false
	if va, ok := nb.(viewportAware); ok {
		va.SetViewport(vw, vh)
	}
	b := hostBrowser
	if visible {
		if err := nb.Ensure(b.emitState); err != nil {
			return false
		}
	}
	b.mu.Lock()
	b.viewing = visible
	b.mu.Unlock()
	nb.SetInteractive(true) // dual access (browser_coop.go): the page is never locked against the user
	return nb.SetBounds(x, y, w, h, visible) == nil
}

// BrowserPeek returns the visible page as a JPEG data: URL, or "" when there's none. While its window is dragged or
// resized the page shows this still picture in place of the native view, which can't follow the window frame by
// frame and would drift away from it.
func (a *App) BrowserPeek() string {
	nb := activeNativeBrowser()
	if nb == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	raw, err := nb.Screenshot(ctx)
	if err != nil || len(raw) == 0 {
		return ""
	}
	jpg, err := nativePNGToJPEG(raw)
	if err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpg)
}

// BrowserClose stops the picture (the view left the screen); the browser keeps running.
func (a *App) BrowserClose() bool {
	b := hostBrowser
	b.mu.Lock()
	b.viewing = false
	b.cancelSettleLocked()
	c := b.cast
	b.mu.Unlock()
	if nb := activeNativeBrowser(); nb != nil {
		boundsMu.Lock()
		_ = nb.SetBounds(0, 0, 0, 0, false)
		boundsMu.Unlock()
		return true
	}
	if c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = c.Call(ctx, "Page.stopScreencast", nil)
	}
	return true
}

func (b *hostBrowserT) setSizeLocked(w, h int, dpr float64) {
	if w >= 200 && h >= 150 {
		b.castW, b.castH = min(w, 3840), min(h, 2400)
	}
	if dpr >= 1 && dpr <= 3 {
		b.castDPR = dpr
	}
}

// BrowserResize lays the page out at the view's size.
func (a *App) BrowserResize(w, h int, dpr float64) bool {
	b := hostBrowser
	b.mu.Lock()
	b.setSizeLocked(w, h, dpr)
	b.cancelSettleLocked()
	c := b.cast
	target := b.castTarget
	viewing := b.viewing
	b.mu.Unlock()
	if activeNativeBrowser() != nil {
		return true
	}
	if c == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b.prepTarget(ctx, c)
	if viewing {
		_, _ = c.Call(ctx, "Page.stopScreencast", nil)
		_, _ = c.Call(ctx, "Page.startScreencast", b.castParams())
		b.scheduleSettle(target, 180*time.Millisecond)
	}
	return true
}

// browserNormalize turns what was typed in the address bar into an address: a web address as it
// is, anything else a web search.
func browserNormalize(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "about:blank"
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "about:") || strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "file://") {
		return s
	}
	if !strings.ContainsAny(s, " \t") && (strings.Contains(s, ".") || strings.HasPrefix(low, "localhost")) {
		if u, err := deskNormalizeURL(s); err == nil {
			if strings.HasPrefix(low, "localhost") || strings.HasPrefix(low, "127.0.0.1") {
				u = "http://" + s
			}
			return u
		}
	}
	return "https://duckduckgo.com/?q=" + url.QueryEscape(s)
}

// BrowserNavigate opens what the user typed in the current tab.
func (a *App) BrowserNavigate(raw string) BrowserView {
	b := hostBrowser
	u := browserNormalize(raw)
	coopUserTouch(coopFrontTab()) // the user navigated this tab: Argus leaves it to them (browser_coop.go)
	defer func() { coopUserTouch(coopFrontTab()) }()
	if nb := activeNativeBrowser(); nb != nil {
		if err := nb.Ensure(b.emitState); err != nil {
			return BrowserView{Native: true, Error: err.Error(), Tabs: []BrowserTab{}}
		}
		if err := nb.Navigate(u); err != nil {
			v := b.view()
			v.Error = err.Error()
			return v
		}
		return b.view()
	}
	c := b.castConn()
	if c == nil {
		w, h, dpr, _ := b.castMetrics()
		if v := a.BrowserOpen(w, h, dpr); !v.OK {
			return v
		}
		if c = b.castConn(); c == nil {
			return BrowserView{Error: "the browser isn't running"}
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	b.mu.Lock()
	b.lastURL, b.loading = u, true
	b.cancelSettleLocked()
	b.mu.Unlock()
	if _, err := c.Call(ctx, "Page.navigate", map[string]any{"url": u}); err != nil {
		v := b.view()
		v.Error = err.Error()
		return v
	}
	return b.view()
}

// BrowserNav: back, forward, reload or stop.
func (a *App) BrowserNav(action string) bool {
	coopUserTouch(coopFrontTab())
	if nb := activeNativeBrowser(); nb != nil {
		return nb.Nav(action) == nil
	}
	c := hostBrowser.castConn()
	if c == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch action {
	case "back":
		return c.eval(ctx, "history.back()", nil) == nil
	case "forward":
		return c.eval(ctx, "history.forward()", nil) == nil
	case "reload":
		_, err := c.Call(ctx, "Page.reload", nil)
		return err == nil
	case "stop":
		_, err := c.Call(ctx, "Page.stopLoading", nil)
		return err == nil
	}
	return false
}

// BrowserInput is one mouse, wheel or key event from the view, in the page's CSS pixels.
type BrowserInput struct {
	Kind      string  `json:"kind"` // mousedown | mouseup | mousemove | wheel | keydown | keyup | char | text
	X         float64 `json:"x"`
	Y         float64 `json:"y"`
	Button    string  `json:"button"` // left | middle | right
	Buttons   int     `json:"buttons"`
	Clicks    int     `json:"clicks"`
	DX        float64 `json:"dx"`
	DY        float64 `json:"dy"`
	Key       string  `json:"key"`
	Code      string  `json:"code"`
	KeyCode   int     `json:"key_code"`
	Text      string  `json:"text"`
	Modifiers int     `json:"modifiers"` // Alt=1, Ctrl=2, Meta=4, Shift=8 (DevTools' bits)
}

// coalesceBrowserInputs merges adjacent wheel deltas (same modifiers) and collapses adjacent
// mousemove events so high-rate scroll/pointer bursts never queue up sequential CDP round-trips.
func coalesceBrowserInputs(evs []BrowserInput) []BrowserInput {
	if len(evs) <= 1 {
		return evs
	}
	out := make([]BrowserInput, 0, len(evs))
	for _, e := range evs {
		if n := len(out); n > 0 {
			prev := &out[n-1]
			if e.Kind == "wheel" && prev.Kind == "wheel" && prev.Modifiers == e.Modifiers {
				prev.X, prev.Y = e.X, e.Y
				prev.DX += e.DX
				prev.DY += e.DY
				continue
			}
			if e.Kind == "mousemove" && prev.Kind == "mousemove" && prev.Buttons == e.Buttons && prev.Modifiers == e.Modifiers {
				*prev = e
				continue
			}
		}
		out = append(out, e)
	}
	return out
}

// BrowserSend forwards a batch of the user's input to the page. Ignored while Argus is driving
// and the user hasn't taken over, so the two never fight over the page.
func (a *App) BrowserSend(evs []BrowserInput) bool {
	if activeNativeBrowser() != nil {
		return true
	}
	b := hostBrowser
	evs = coalesceBrowserInputs(evs)
	cancelSettle := false
	for _, e := range evs {
		if e.Kind != "mousemove" {
			cancelSettle = true
			break
		}
	}
	b.mu.Lock()
	if cancelSettle {
		b.cancelSettleLocked()
	}
	front := b.castTarget
	b.mu.Unlock()
	if cancelSettle {
		coopUserTouch(front) // the user's own input: Argus's next step in this tab waits for them (browser_coop.go)
	}
	c := b.castConn()
	if c == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, e := range evs {
		if err := browserDispatch(ctx, c, e); err != nil {
			return false
		}
	}
	return true
}

func browserDispatch(ctx context.Context, c *cdpConn, e BrowserInput) error {
	btn := e.Button
	if btn == "" {
		btn = "left"
	}
	switch e.Kind {
	case "mousedown", "mouseup", "mousemove":
		t := map[string]string{"mousedown": "mousePressed", "mouseup": "mouseReleased", "mousemove": "mouseMoved"}[e.Kind]
		ev := map[string]any{"type": t, "x": e.X, "y": e.Y, "modifiers": e.Modifiers, "buttons": e.Buttons}
		if e.Kind == "mousemove" {
			ev["button"] = "none"
			if e.Buttons&1 != 0 {
				ev["button"] = "left"
			}
			return c.Send("Input.dispatchMouseEvent", ev)
		}
		ev["button"], ev["clickCount"] = btn, max(1, e.Clicks)
		_, err := c.Call(ctx, "Input.dispatchMouseEvent", ev)
		return err
	case "wheel":
		_, err := c.Call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": "mouseWheel", "x": e.X, "y": e.Y, "deltaX": e.DX, "deltaY": e.DY, "modifiers": e.Modifiers})
		return err
	case "keydown", "keyup":
		ev := map[string]any{"type": "rawKeyDown", "key": e.Key, "code": e.Code, "windowsVirtualKeyCode": e.KeyCode, "nativeVirtualKeyCode": e.KeyCode, "modifiers": e.Modifiers}
		if e.Kind == "keyup" {
			ev["type"] = "keyUp"
		} else if e.Text != "" {
			ev["type"], ev["text"], ev["unmodifiedText"] = "keyDown", e.Text, e.Text
		}
		if e.Key == "Enter" && e.Kind == "keydown" {
			ev["type"], ev["text"] = "keyDown", "\r"
		}
		_, err := c.Call(ctx, "Input.dispatchKeyEvent", ev)
		return err
	case "text":
		_, err := c.Call(ctx, "Input.insertText", map[string]any{"text": e.Text})
		return err
	}
	return nil
}

// BrowserCopy returns the text selected on the page (the page's own clipboard is the headless
// browser's, not the computer's, so the view copies it for the user).
func (a *App) BrowserCopy() string {
	const selJS = `(() => { const a = document.activeElement; if (a && (a.tagName === "INPUT" || a.tagName === "TEXTAREA") && a.selectionStart != null && a.type !== "password") return a.value.slice(a.selectionStart, a.selectionEnd); return String(getSelection() || ""); })()`
	if nb := activeNativeBrowser(); nb != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		var s string
		_ = nativeEvalJSON(ctx, nb, selJS, &s)
		return s
	}
	c := hostBrowser.castConn()
	if c == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var s string
	_ = c.eval(ctx, selJS, &s)
	return s
}

// BrowserTabs lists the open tabs.
func (a *App) BrowserTabs() BrowserView { return hostBrowser.view() }

// BrowserNewTab opens a tab (optionally at an address) and shows it.
func (a *App) BrowserNewTab(raw string) BrowserView {
	b := hostBrowser
	if nb := activeNativeBrowser(); nb != nil {
		if err := nb.Ensure(b.emitState); err != nil {
			return BrowserView{Native: true, Error: err.Error(), Tabs: []BrowserTab{}}
		}
		u := ""
		if strings.TrimSpace(raw) != "" {
			u = browserNormalize(raw)
		}
		prev := coopFrontTab()
		if _, err := nb.NewTab(u); err != nil {
			v := b.view()
			v.Error = err.Error()
			return v
		}
		coopUserLeft(prev)
		coopUserTouch(coopFrontTab()) // a tab the user opened is theirs
		return b.view()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	base, err := b.ensure(ctx)
	if err != nil {
		return BrowserView{Error: err.Error(), Missing: errors.Is(err, errNoHostBrowser)}
	}
	t, err := webNewTarget(base)
	if err != nil {
		return BrowserView{Error: err.Error()}
	}
	coopUserLeft(coopFrontTab())
	b.focusTab(ctx, t.ID)
	coopUserTouch(t.ID)
	if strings.TrimSpace(raw) != "" {
		return a.BrowserNavigate(raw)
	}
	return b.view()
}

// BrowserSwitchTab shows another tab; Argus's next step works in it too.
func (a *App) BrowserSwitchTab(id string) BrowserView {
	// The user moved: the tab they left is Argus's to go on in (unless they took it over), the one they chose is theirs
	// for now (browser_coop.go).
	if prev := coopFrontTab(); prev != id {
		coopUserLeft(prev)
	}
	defer coopUserTouch(id)
	if nb := activeNativeBrowser(); nb != nil {
		if u, prof, ok := wakeTabIn(id); ok { // a tab restored asleep loads now, as a real tab, in its profile
			if pt, isPT := nb.(profileTabber); isPT && prof != profMain {
				if err := nb.Ensure(hostBrowser.emitState); err == nil {
					if _, err := pt.NewTabIn(browserNormalize(u), prof, true); err == nil {
						profileTouch(prof)
						return hostBrowser.view()
					}
				}
			}
			return a.BrowserNewTab(u)
		}
		_ = nb.SwitchTab(id)
		return hostBrowser.view()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	hostBrowser.focusTab(ctx, id)
	return hostBrowser.view()
}

func (b *hostBrowserT) focusTab(ctx context.Context, id string) {
	webMu.Lock()
	s := webSessM[hostWebID]
	if s == nil {
		s = &webSess{}
		webSessM[hostWebID] = s
	}
	webMu.Unlock()
	s.mu.Lock()
	s.target = id
	if s.conn != nil {
		s.conn.Close() // reattaches to s.target on Argus's next step
		s.conn = nil
	}
	s.mu.Unlock()
	b.mu.Lock()
	b.cancelSettleLocked()
	b.frameBytes, b.frameMime, b.frameTarget = nil, "", ""
	b.castTarget = id
	if b.cast != nil {
		b.cast.Close()
		b.cast = nil
	}
	b.mu.Unlock()
	_ = b.syncCast(ctx)
}

// BrowserCloseTab closes a tab (the last one is replaced by a blank tab).
func (a *App) BrowserCloseTab(id string) BrowserView {
	b := hostBrowser
	if nb := activeNativeBrowser(); nb != nil {
		if _, ok := wakeTab(id); ok { // closing a sleeping tab only forgets it
			b.emitState()
			return b.view()
		}
		_ = nb.CloseTab(id)
		forgetAgentTab(id)
		coopForget(id)
		return b.view()
	}
	b.mu.Lock()
	base := b.base
	b.mu.Unlock()
	if base == "" {
		return b.view()
	}
	resp, err := webHTTP.Get(base + "/json/close/" + url.PathEscape(id))
	if err == nil {
		resp.Body.Close()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	time.Sleep(150 * time.Millisecond)
	pages, _ := webTargets(base)
	cdpSweepProfiles(ctx, base, pages) // a throwaway profile whose last tab this was goes with it
	next := ""
	if len(pages) > 0 {
		next = pages[0].ID
	} else if t, err := webNewTarget(base); err == nil {
		next = t.ID
	}
	if next != "" {
		b.focusTab(ctx, next)
	}
	return b.view()
}

// BrowserTakeOver: on, Argus waits before its next step and the user has the page; off hands it
// back.
//
// Dual access (browser_coop.go): Take over is per tab, the tab in front. Argus's steps in that tab wait; it goes on in
// its other tabs. Hand back lets it go on in this one at once.
func (a *App) BrowserTakeOver(on bool) BrowserView {
	return a.BrowserTakeOverTab(coopFrontTab(), on)
}

// BrowserTakeOverTab takes over (on) or hands back tab id.
func (a *App) BrowserTakeOverTab(id string, on bool) BrowserView {
	b := hostBrowser
	coopSetTaken(id, on)
	b.mu.Lock()
	if !on && b.taken { // the old whole-browser hold, if anything still set it
		b.taken = false
		if b.handBack != nil {
			close(b.handBack)
			b.handBack = nil
		}
	}
	b.mu.Unlock()
	if nb := activeNativeBrowser(); nb != nil {
		nb.SetInteractive(true)
	}
	b.emitState()
	return b.view()
}

// waitStep blocks a browser step while the user is in the tab it works in (browser_coop.go): taken over, or touched
// within the idle time; then waitTurn.
func (b *hostBrowserT) waitStep(ctx context.Context) error {
	if _, err := coopWait(ctx, coopCallTab(ctx), nil); err != nil {
		return err
	}
	return b.waitTurn(ctx)
}

// waitTurn blocks a browser step while the old whole-browser hold is set (nothing sets it since Take over became
// per tab; kept for callers that still hand it back).
func (b *hostBrowserT) waitTurn(ctx context.Context) error {
	for {
		b.mu.Lock()
		taken, ch := b.taken, b.handBack
		b.mu.Unlock()
		if !taken || ch == nil {
			return nil
		}
		b.emitState()
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// ---------- The tool ----------

func init() {
	tools.Register(
		"browser",
		"Argus's built-in web browser on This Computer (the Browser view in Overview): a real native browser with its own profile, so sign-ins made in it stay in it. "+
			"The page comes back as text with numbered elements; click or type by number (no screenshots, no pixel guessing). The user watches it live and can take over; when they do, your next step waits until they hand it back. "+
			"Use it when the user asks you to use a website, sign in somewhere, fill a form, compare pages, or check something that needs a real browser (a page web_search or fetch_page can't read). "+
			"Actions: open (url), read (full=true for the whole page), click (ref), type (ref, text, submit=true presses Enter; on a dropdown it picks the option), key (Enter, Tab, Escape, ArrowDown…), scroll (direction up/down/top/bottom, or ref), back, forward, reload, tabs (list; ref=N switches), screenshot (a picture, only when the text isn't enough), eval (script: JavaScript run in the page, returns its value as JSON; it can read or change the page, e.g. document.title = 'x'). "+
			"A saved secret typed as text ({{secret:<id>.<field>}}) is filled in without you seeing it. Never type passwords or card numbers you were not given; for a sign-in with no saved secret, open the page and ask the user to take over and sign in. If a page says BLOCKED, the site refused this browser: it is not proof the site doesn't exist.",
		[][3]string{
			{"action", "string", "open | read | click | type | key | scroll | back | forward | reload | tabs | screenshot"},
			{"url", "string", "Web address for action=open (e.g. github.com)"},
			{"new_tab", "boolean", "With action=open: open the page in a new tab, even when a tab on that site is already open"},
			{"profile", "string", "With action=open: the browser profile of the tab. Omit (or default) for the shared main profile; a name such as work-2 for an isolated profile that keeps its sign-ins and is shared by every tab opened with that name; new for a throwaway isolated profile deleted when its last tab closes. Different profiles share no cookies or sign-ins."},
			{"ref", "integer", "Element number from the page text, for click / type / scroll; tab number for tabs"},
			{"text", "string", "Text for action=type (replaces what's in the field), or the option to pick in a dropdown"},
			{"submit", "boolean", "With action=type: press Enter afterwards"},
			{"double", "boolean", "With action=click: double click"},
			{"key", "string", "Key for action=key: Enter, Tab, Escape, Backspace, Delete, ArrowUp/Down/Left/Right, PageUp/Down, Home, End, Space"},
			{"direction", "string", "For action=scroll: down (default), up, top, bottom"},
			{"full", "boolean", "Return the whole page (more elements and text) instead of what's around the screen"},
			{"question", "string", "Also take a picture and answer this about it (only when the text can't)"},
			{"script", "string", "JavaScript for action=eval, e.g. document.title or document.querySelector('h1').textContent = 'Hi'"},
		},
		[]string{"action"},
		browserTool,
	)
}

func browserToolHost(e *tools.Env, args map[string]any) string {
	a := theApp
	if a == nil {
		return "Error: Argus Desktop is not ready."
	}
	act := strings.ToLower(strings.TrimSpace(tools.ArgS(args, "action")))
	if act == "" {
		if tools.ArgS(args, "url") != "" {
			act = "open"
		} else {
			act = "read"
		}
	}
	if act == "js" || act == "evaluate" || act == "execute_script" || act == "run_js" {
		act = "eval"
	}
	if act == "images" || act == "get_images" {
		act = "media"
	}
	if !webActions[act] && act != "eval" && act != "media" {
		return "Error: unknown action " + act + " (open, read, click, type, key, scroll, back, forward, reload, screenshot, tabs, eval, media)."
	}
	ctx := e.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	b := hostBrowser
	ctx = coopRoute(ctx)   // the user is in another tab: the chat goes on in its own tab behind (browser_coop.go)
	own := ownTaskTab(ctx) // a browser task in a tab of its own: the tab in front (and the user on it) is left alone
	coopNoteCallTab(ctx)   // the user's own input in the page since Argus's last step counts as them being there
	// A step waits while the user is in the tab it works in. An open in the tab in front never does: it goes to a tab
	// of Argus's own when the user is in that one (nativeOpenFor). A task's open works in the task's own tab, so it
	// waits like any other step.
	if own && taskTabOf(browserTaskOf(ctx)) != "" {
		if _, err := coopWait(ctx, taskTabOf(browserTaskOf(ctx)), e.Status); err != nil {
			return "Stopped: " + err.Error()
		}
	}
	stepTab := coopCallTab(ctx)
	endWork := coopWorking(stepTab)
	defer func() {
		endWork()
		if t := coopCallTab(ctx); t != stepTab { // an open or a click moved the call to another tab: that one is Argus's now
			coopWorking(t)()
		}
	}()
	if !own {
		if act != "open" {
			if _, err := coopWait(ctx, coopFrontTab(), e.Status); err != nil {
				return "Stopped: " + err.Error()
			}
		}
		if err := b.waitTurn(ctx); err != nil {
			return "Stopped: " + err.Error()
		}
		b.mu.Lock()
		b.driving, b.action = true, browserActWords(act, args)
		b.mu.Unlock()
		b.emitState()
		defer func() {
			b.mu.Lock()
			b.driving, b.lastAct = false, time.Now()
			b.mu.Unlock()
			if nb := activeNativeBrowser(); nb != nil {
				nb.SetInteractive(true)
			}
			b.emitState()
			go func() { time.Sleep(browserSettle); b.emitState() }() // the bar's last word: Argus is done
		}()
	} else {
		defer b.emitState() // the tab strip shows the task's tab and its page
	}

	started := time.Now()
	if nb0 := activeNativeBrowser(); nb0 != nil {
		nb, err := browserFor(ctx, nb0)
		if err != nil {
			return "Error: the browser didn't open a tab for this task: " + err.Error()
		}
		if err := nb.Ensure(b.emitState); err != nil {
			return "Error: the browser didn't start: " + err.Error()
		}
		nb.SetInteractive(true) // dual access: the user can take over at any time (browser_coop.go)
		if act == "eval" {      // 0.40.0: JavaScript in the page (the native webviews have no DevTools protocol, but run JS)
			return browserEval(started, args, func(js string, out *string) error { return nativeEvalJSON(ctx, nb, js, out) })
		}
		if act == "media" { // Dec 2026: the page's pictures and media (browser_media.go)
			return browserMedia(ctx, started, args, nativePageEval(nb))
		}
		out, _, err := nativeWebDo(ctx, nb, act, args)
		b.emitState()
		if err != nil {
			return "Error: " + err.Error()
		}
		if act == "screenshot" {
			return out + nativeWebLookImage(ctx, a, nb, strings.TrimSpace(tools.ArgS(args, "question")))
		}
		if q := strings.TrimSpace(tools.ArgS(args, "question")); q != "" {
			out += nativeWebLookImage(ctx, a, nb, q)
		}
		return fmt.Sprintf("OK (%.1fs) · %s", time.Since(started).Seconds(), out)
	}
	var preq profileReq
	profTab := ""
	if act == "open" { // browser profiles on the Chrome-family engine (browser_profiles_cdp.go)
		var perr error
		if preq, perr = parseProfileArg(tools.ArgS(args, "profile")); perr != nil {
			return "Error: not opened: " + perr.Error()
		}
		preq.NewTab = tools.ArgB(args, "new_tab")
		if !own && preq.Kind == profUnset && coopUserActive(coopFrontTab()) {
			preq.NewTab = true // the user is in the tab in front: Argus opens a tab of its own (browser_coop.go)
		}
		if preq.Kind != profUnset || preq.NewTab { // new_tab with no profile: a fresh tab in the default profile
			if profTab, perr = chromiumOpenInProfile(ctx, preq, tools.ArgS(args, "url")); perr != nil {
				if errors.Is(perr, errNoHostBrowser) {
					return "Error: " + perr.Error() + ". Tell the user, in one line, which browser to install; don't try another way to browse."
				}
				return "Error: not opened in profile " + profileLabel(preq.Key) + ": " + perr.Error()
			}
		}
	}
	s, err := webSessionFor(ctx)
	if err != nil {
		if errors.Is(err, errNoHostBrowser) {
			return "Error: " + err.Error() + ". Tell the user, in one line, which browser to install; don't try another way to browse."
		}
		return "Error: the browser didn't start: " + err.Error()
	}
	s.mu.Lock()
	b.prepTarget(ctx, s.conn)
	s.mu.Unlock()
	if !own {
		_ = b.syncCast(ctx)
	}
	if act == "eval" { // 0.40.0: Runtime.evaluate over CDP
		return browserEval(started, args, func(js string, out *string) error { return s.conn.eval(ctx, js, out) })
	}
	if act == "media" {
		return browserMedia(ctx, started, args, s.conn.eval)
	}
	out, _, err := webDo(ctx, s, act, args)
	if err != nil && strings.Contains(err.Error(), "connection closed") {
		webForgetFor(ctx)
		if s, err = webSessionFor(ctx); err == nil {
			out, _, err = webDo(ctx, s, act, args)
		}
	}
	if err == nil {
		if n := s.conn.takeDialogNotes(); n != "" {
			out = n + " " + out
		}
	}
	if err == nil && profTab != "" {
		if note := cdpProfileNote(profTab, preq); note != "" {
			out = addOpenNote(out, note)
		} else if preq.NewTab {
			out = addOpenNote(out, " in a new tab")
		}
	}
	if own {
		syncTaskTarget(ctx, s) // a click that opened a new tab: the task follows it, the view doesn't
	} else {
		_ = b.syncCast(ctx) // a click that opened a new tab: the view follows it
	}
	if err != nil {
		return "Error: " + err.Error()
	}
	if act == "screenshot" {
		return out + webLookImage(ctx, a, s, strings.TrimSpace(tools.ArgS(args, "question")))
	}
	if q := strings.TrimSpace(tools.ArgS(args, "question")); q != "" {
		out += webLookImage(ctx, a, s, q)
	}
	return fmt.Sprintf("OK (%.1fs) · %s", time.Since(started).Seconds(), out)
}

// browserEvalJS wraps a script so any value (or a thrown error) comes back as one JSON string.
const browserEvalJS = `(function(){try{var r=(0,eval)(%s);if(r&&typeof r.then==='function')return 'A promise: return a value instead, or read the page again after it settles.';if(typeof r==='undefined')return 'undefined';if(r instanceof Element)return r.outerHTML.slice(0,2000);return JSON.stringify(r)}catch(e){return 'Error: '+(e&&e.message||e)}})()`

// browserEval runs action=eval: the result is a fact line, an "Error: …" the model can act on.
func browserEval(started time.Time, args map[string]any, run func(js string, out *string) error) string {
	script := strings.TrimSpace(firstNonEmpty(firstNonEmpty(tools.ArgS(args, "script"), tools.ArgS(args, "code")), firstNonEmpty(tools.ArgS(args, "text"), tools.ArgS(args, "expression"))))
	if script == "" {
		return "Error: eval needs script, e.g. {\"action\":\"eval\",\"script\":\"document.title\"}."
	}
	var out string
	if err := run(fmt.Sprintf(browserEvalJS, strconvQuote(script)), &out); err != nil {
		return "Error: the script didn't run: " + err.Error()
	}
	if strings.HasPrefix(out, "Error: ") {
		return "Error: the script threw: " + strings.TrimPrefix(out, "Error: ")
	}
	if len(out) > 6000 {
		out = out[:6000] + "…"
	}
	return fmt.Sprintf("OK (%.1fs) · eval → %s", time.Since(started).Seconds(), out)
}

func browserActWords(act string, args map[string]any) string {
	switch act {
	case "open":
		u := firstNonEmpty(tools.ArgS(args, "url"), tools.ArgS(args, "text"))
		if p, err := url.Parse(browserNormalize(u)); err == nil && p.Host != "" {
			return "Opening " + strings.TrimPrefix(p.Host, "www.")
		}
		return "Opening a page"
	case "click":
		return "Clicking"
	case "type":
		return "Typing"
	case "scroll":
		return "Scrolling"
	case "screenshot":
		return "Looking at the page"
	case "back", "forward":
		return "Going " + act
	case "reload":
		return "Reloading"
	case "tabs":
		return "Switching tabs"
	case "media":
		return "Listing the page's pictures"
	}
	return "Reading the page"
}
