package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// QA 2026-12-10 (SEC-06a): the pairing server answers home/office, Tailscale and loopback peers only.
func TestPairPeerGuard(t *testing.T) {
	ok := []string{"192.168.1.20:5000", "10.0.0.5:1", "172.16.4.4:1", "100.101.102.103:443", "127.0.0.1:9", "[::1]:9", "[fe80::1%eth0]:9", "[fd7a:115c:a1e0::1]:9", "[::ffff:192.168.1.2]:9"}
	bad := []string{"8.8.8.8:53", "[2001:4860:4860::8888]:53", "100.128.0.1:1", "203.0.113.9:1", "garbage"}
	for _, a := range ok {
		if !pairPeerAllowed(a) {
			t.Errorf("%s should be allowed", a)
		}
	}
	for _, a := range bad {
		if pairPeerAllowed(a) {
			t.Errorf("%s should be refused", a)
		}
	}
	called := false
	h := pairPeerGuard(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	r := httptest.NewRequest("POST", "/v1/pair", nil)
	r.RemoteAddr = "8.8.8.8:4444"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 || called {
		t.Fatalf("public peer reached the handler: %d %v", w.Code, called)
	}
}
