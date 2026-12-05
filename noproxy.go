package main

// 0.26.3 retest (the owner, 2026-11-30): on a machine with HTTP_PROXY/HTTPS_PROXY set and no
// no_proxy (a sandbox behind a proxy, a corporate network), the webview sent the Design
// preview's frames (http://localhost:<port>/…) to the proxy, which answered a bare
// "not found". The preview server itself was fine (curl got the page). Reproduced in a real
// WebKitGTK window: with the proxy set the canvas said "not found"; with loopback in
// no_proxy it drew the page. Loopback never goes through a proxy.

import (
	"os"
	"strings"
)

var loopbackHosts = []string{"localhost", "127.0.0.1", "::1"}

// withLoopback adds the loopback hosts to a no_proxy list that lacks them.
func withLoopback(list string) string {
	have := map[string]bool{}
	var parts []string
	for _, p := range strings.Split(list, ",") {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
			have[strings.ToLower(p)] = true
		}
	}
	if have["*"] {
		return list
	}
	for _, h := range loopbackHosts {
		if !have[h] {
			parts = append(parts, h)
		}
	}
	return strings.Join(parts, ",")
}

// loopbackNoProxy makes sure no proxy is used for loopback, in the environment the webview
// (WebKitGTK/libsoup, WebView2) and child processes read.
func loopbackNoProxy() {
	proxied := false
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		if os.Getenv(k) != "" {
			proxied = true
		}
	}
	if !proxied && os.Getenv("no_proxy") == "" && os.Getenv("NO_PROXY") == "" {
		return
	}
	for _, k := range []string{"no_proxy", "NO_PROXY"} {
		_ = os.Setenv(k, withLoopback(os.Getenv(k)))
	}
}
