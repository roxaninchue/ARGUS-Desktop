package main

// Browser engine choice (Dec 2026, prototype; docs/plans/plan-chromium-engine.md). The built-in browser runs on the
// OS webview by default (WebKitGTK, WKWebView, WebView2). The opt-in "chromium" engine runs a real Chrome-family
// browser instead, over the DevTools protocol (the hostBrowser path in browser_app.go: Page.startScreencast frames
// served at /argus/browser/frame/, Input.dispatch* for the user's mouse and keys, desk_cdp.go for Argus's tool),
// which is how Linux and macOS get Chrome's codecs and site compatibility before a CEF build exists.
//
// Chosen by, first to last: ARGUS_BROWSER_MODE=cdp (the older test switch), ARGUS_BROWSER_ENGINE
// (chromium|chrome|cdp, or native|webkit|webview2), then the saved choice in ~/.argus/browser-engine
// (BrowserSetEngine), else native.

import (
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

const (
	engineNative   = "native"
	engineChromium = "chromium"
)

// normEngine maps what a user may write to an engine name, "" when it names none.
func normEngine(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "chromium", "chrome", "cdp", "blink":
		return engineChromium
	case "native", "webkit", "webview", "webview2", "os", "system":
		return engineNative
	}
	return ""
}

// pickEngine is the choice from the old mode switch, the env flag and the saved setting.
func pickEngine(mode, env, saved string) string {
	if strings.EqualFold(strings.TrimSpace(mode), "cdp") {
		return engineChromium
	}
	if e := normEngine(env); e != "" {
		return e
	}
	if e := normEngine(saved); e != "" {
		return e
	}
	return engineNative
}

func browserEngineFile() string { return filepath.Join(config.Dir(), "browser-engine") }

var (
	engineMu     sync.Mutex
	engineLoaded bool
	engineSaved  string
)

// browserEngine is the engine in use now.
func browserEngine() string {
	engineMu.Lock()
	if !engineLoaded {
		b, _ := os.ReadFile(browserEngineFile())
		engineSaved, engineLoaded = strings.TrimSpace(string(b)), true
	}
	saved := engineSaved
	engineMu.Unlock()
	return pickEngine(os.Getenv("ARGUS_BROWSER_MODE"), os.Getenv("ARGUS_BROWSER_ENGINE"), saved)
}

// engineLabel names the engine actually drawing pages, for the view and for browserSystemHint.
func engineLabel(native bool) string {
	if !native {
		return "chromium"
	}
	switch runtime.GOOS {
	case "windows":
		return "webview2"
	case "darwin":
		return "wkwebview"
	}
	return "webkitgtk"
}

// BrowserEngine is the engine the Browser view runs on: "native" or "chromium".
func (a *App) BrowserEngine() string { return browserEngine() }

// BrowserSetEngine saves the engine choice (opt-in prototype) and switches the view to it. An env flag set at
// start still wins. The native view is hidden first so it never sits over the Chromium picture.
func (a *App) BrowserSetEngine(name string) BrowserView {
	e := normEngine(name)
	if e == "" {
		e = engineNative
	}
	if e == engineChromium {
		if nb := activeNativeBrowser(); nb != nil {
			_ = nb.SetBounds(0, 0, 0, 0, false)
		}
	}
	_ = os.MkdirAll(config.Dir(), 0o700)
	_ = os.WriteFile(browserEngineFile(), []byte(e+"\n"), 0o600)
	engineMu.Lock()
	engineSaved, engineLoaded = e, true
	engineMu.Unlock()
	return hostBrowser.view()
}

// browserSystemHint says why a page should open in the user's own browser for now, "" when it needn't:
// Google refuses sign-in inside embedded browsers (every engine here), and DRM video services need Widevine,
// which WebKitGTK lacks and headless Chromium doesn't load. WKWebView (FairPlay) and WebView2 (Edge's DRM)
// are left to try.
func browserSystemHint(rawURL, engine string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	under := func(domains ...string) bool {
		for _, d := range domains {
			if host == d || strings.HasSuffix(host, "."+d) {
				return true
			}
		}
		return false
	}
	if host == "accounts.google.com" || (host == "google.com" && strings.HasPrefix(u.Path, "/accounts")) {
		return "Google doesn't allow signing in from an embedded browser. Sign in from your own browser."
	}
	if engine != "webkitgtk" && engine != "chromium" {
		return ""
	}
	drm := under("netflix.com", "disneyplus.com", "primevideo.com", "hulu.com", "max.com", "hbomax.com",
		"peacocktv.com", "paramountplus.com", "crunchyroll.com", "tv.apple.com", "open.spotify.com", "music.apple.com",
		"tidal.com", "deezer.com") ||
		(under("amazon.com", "amazon.co.uk", "amazon.de") && strings.Contains(u.Path, "/video")) ||
		(host == "play.google.com" && strings.Contains(u.Path, "/movies")) ||
		(under("youtube.com") && (strings.HasPrefix(u.Path, "/movies") || strings.HasPrefix(u.Path, "/feed/storefront")))
	if drm {
		return "This site plays protected (DRM) video, which the built-in browser can't play yet. Open it in your own browser."
	}
	return ""
}
