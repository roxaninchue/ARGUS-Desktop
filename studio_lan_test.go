package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Audit 2026-12-09: the phone preview's LAN door serves only the design on screen, and its secret ends when the
// preview is turned off.
func TestPhonePreviewLAN(t *testing.T) {
	p := &preview{token: "secret", design: "cur"}
	for path, want := range map[string]bool{
		"/index.html":            true,
		"/css/site.css":          true,
		"/__d/cur/index.html":    true,
		"/__d/other/index.html":  false,
		"/__design/other/a.html": false,
		"/__design/cur/a.html":   false,
	} {
		if got := p.lanAllowed(path); got != want {
			t.Errorf("lanAllowed(%q) = %v, want %v", path, got, want)
		}
	}
	for _, c := range []struct {
		url    string
		cookie string
	}{{"/__design/other/a.html?k=secret", ""}, {"/index.html?k=wrong", ""}, {"/index.html", "wrong"}} {
		r := httptest.NewRequest("GET", c.url, nil)
		if c.cookie != "" {
			r.AddCookie(&http.Cookie{Name: "bzk", Value: c.cookie})
		}
		w := httptest.NewRecorder()
		p.serveLAN(w, r)
		if w.Code != 403 && w.Code != 404 {
			t.Errorf("%s: status %d, want 403/404", c.url, w.Code)
		}
	}
	a := &App{pv: p}
	a.PhonePreview(false)
	if p.token != "" {
		t.Errorf("turning the preview off kept its secret %q", p.token)
	}
}
