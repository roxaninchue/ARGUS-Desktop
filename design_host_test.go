package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// Audit 2026-12-09: the loopback preview answers only requests addressed to this machine (no DNS rebinding).
func TestPreviewLoopbackOnly(t *testing.T) {
	h := loopbackOnly(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }))
	for host, want := range map[string]int{
		"localhost:4321": 200, "127.0.0.1:4321": 200, "[::1]:4321": 200, "LOCALHOST:1": 200,
		"evil.example:4321": 403, "rebind.attacker.test": 403, "192.168.1.5:4321": 403,
	} {
		r := httptest.NewRequest("GET", "/index.html", nil)
		r.Host = host
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("Host %q: %d, want %d", host, w.Code, want)
		}
	}
}
