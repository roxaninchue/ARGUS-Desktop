package main

import "testing"

func TestPickEngine(t *testing.T) {
	cases := []struct{ mode, env, saved, want string }{
		{"", "", "", engineNative},
		{"cdp", "", "", engineChromium},
		{"", "Chromium", "", engineChromium},
		{"", "chrome", "native", engineChromium},
		{"", "webkit", "chromium", engineNative},
		{"", "", "chromium\n", engineChromium},
		{"", "bogus", "chromium", engineChromium},
		{"cdp", "native", "", engineChromium},
	}
	for _, c := range cases {
		if got := pickEngine(c.mode, c.env, c.saved); got != c.want {
			t.Fatalf("pickEngine(%q,%q,%q) = %q, want %q", c.mode, c.env, c.saved, got, c.want)
		}
	}
}

func TestBrowserSystemHint(t *testing.T) {
	google := "https://accounts.google.com/v3/signin/identifier?continue=x"
	for _, eng := range []string{"webkitgtk", "wkwebview", "webview2", "chromium"} {
		if browserSystemHint(google, eng) == "" {
			t.Fatalf("Google sign-in needs the system browser on %s", eng)
		}
	}
	if browserSystemHint("https://www.netflix.com/watch/123", "webkitgtk") == "" {
		t.Fatal("Netflix on WebKitGTK needs the system browser")
	}
	if browserSystemHint("https://www.netflix.com/watch/123", "chromium") == "" {
		t.Fatal("headless Chromium has no Widevine")
	}
	if browserSystemHint("https://www.netflix.com/watch/123", "webview2") != "" {
		t.Fatal("WebView2 is left to try its own DRM")
	}
	if browserSystemHint("https://www.amazon.com/gp/video/detail/x", "webkitgtk") == "" {
		t.Fatal("Prime Video on amazon.com")
	}
	for _, u := range []string{"https://www.youtube.com/watch?v=x", "https://mail.google.com/", "https://notnetflix.com/", "about:blank", "", "https://www.amazon.com/dp/B0"} {
		if h := browserSystemHint(u, "webkitgtk"); h != "" {
			t.Fatalf("%q must not need the system browser: %q", u, h)
		}
	}
}
