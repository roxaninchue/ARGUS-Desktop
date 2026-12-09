package main

import (
	"strings"
	"testing"
)

func TestWebkitSafariUA(t *testing.T) {
	lin := webkitSafariUA("linux", "amd64", "")
	if lin != "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/"+safariUAVersion+" Safari/605.1.15" {
		t.Fatalf("linux: %q", lin)
	}
	if !strings.Contains(webkitSafariUA("linux", "arm64", ""), "Linux aarch64") {
		t.Fatal("arm64 is aarch64")
	}
	mac := webkitSafariUA("darwin", "arm64", "26.4")
	if mac != "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.4 Safari/605.1.15" {
		t.Fatalf("mac: %q", mac)
	}
	for _, ua := range []string{lin, mac} {
		if strings.Contains(ua, "Chrome") || strings.Contains(ua, "Chromium") || strings.Contains(ua, "Edg/") {
			t.Fatalf("no Chromium UA on WebKit: %q", ua)
		}
	}
}

func TestSafariPlistVersion(t *testing.T) {
	pl := "<dict>\n\t<key>CFBundleName</key>\n\t<string>Safari</string>\n\t<key>CFBundleShortVersionString</key>\n\t<string>27.2</string>\n</dict>"
	if v := safariPlistVersion(pl); v != "27.2" {
		t.Fatalf("got %q", v)
	}
	if v := safariPlistVersion("binary plist bytes"); v != "" {
		t.Fatalf("unreadable plist must give empty, got %q", v)
	}
}

func TestEdgeUA(t *testing.T) {
	edge := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.0.0 Safari/537.36 Edg/156.0.0.0"
	if edgeUA(edge) != edge {
		t.Fatal("WebView2's Edge UA is kept as is")
	}
	plain := "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/156.0.7000.12 Safari/537.36"
	if got := edgeUA(plain); got != plain+" Edg/156.0.7000.12" {
		t.Fatalf("got %q", got)
	}
	if edgeUA("") != "" {
		t.Fatal("empty stays empty")
	}
}
