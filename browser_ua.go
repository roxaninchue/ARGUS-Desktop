package main

// User agents for the native built-in browser (Dec 2026). Sites decide what to serve from the user agent: a
// WebKit view that names no browser (WKWebView's default has no "Version/… Safari/…") or one that claims Chrome
// gets the "unsupported browser" page, a stripped player, or code paths WebKit can't run. So each engine says
// what it is: WebKitGTK and WKWebView a current Safari, WebView2 Edge. Never a Chromium UA on WebKit.
// ARGUS_BROWSER_UA overrides all of them.

import (
	"os"
	"regexp"
	"strings"
)

// safariUAVersion is the Safari release WebKitGTK claims (Safari 27.2, current since 2026-10-26 per Apple's
// release notes as tracked by clearcotelabs.com/safari-user-agent). macOS uses the installed Safari's own.
const safariUAVersion = "27.2"

// browserUAOverride is the user's own user agent for the built-in browser, if they set one.
func browserUAOverride() string { return strings.TrimSpace(os.Getenv("ARGUS_BROWSER_UA")) }

// webkitSafariUA is a Safari-style user agent for WebKit on goos/goarch, the form Safari itself sends
// (AppleWebKit/605.1.15 and the macOS version are frozen by Apple). version "" uses safariUAVersion.
func webkitSafariUA(goos, goarch, version string) string {
	if version == "" {
		version = safariUAVersion
	}
	platform := "Macintosh; Intel Mac OS X 10_15_7"
	if goos != "darwin" {
		arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64", "386": "i686", "arm": "armv7l"}[goarch]
		if arch == "" {
			arch = goarch
		}
		platform = "X11; Linux " + arch
	}
	return "Mozilla/5.0 (" + platform + ") AppleWebKit/605.1.15 (KHTML, like Gecko) Version/" + version + " Safari/605.1.15"
}

var plistShortVersion = regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>([0-9]+(?:\.[0-9]+){0,2})</string>`)

// safariPlistVersion reads Safari.app's Info.plist (XML) for its version, "" when it can't.
func safariPlistVersion(plist string) string {
	if m := plistShortVersion.FindStringSubmatch(plist); m != nil {
		return m[1]
	}
	return ""
}

var chromeToken = regexp.MustCompile(`Chrome/([0-9][0-9.]*)`)

// edgeUA keeps WebView2's own user agent (already Edge's, with the runtime's real version) and only adds the
// Edg/ token if a runtime left it out, so sites treat the view as Edge rather than an unknown Chromium.
func edgeUA(defaultUA string) string {
	ua := strings.TrimSpace(defaultUA)
	if ua == "" || strings.Contains(ua, "Edg/") {
		return ua
	}
	if m := chromeToken.FindStringSubmatch(ua); m != nil {
		return ua + " Edg/" + m[1]
	}
	return ua
}
