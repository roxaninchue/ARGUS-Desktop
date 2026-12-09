package connect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Audit 2026-12-09: a redirect to another origin must not carry the server's key in a custom header.
func TestMCPRedirectOtherOriginRefused(t *testing.T) {
	var leaked atomic.Value
	leaked.Store("")
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{}}`))
	}))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evil.URL+"/mcp", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	tr := &httpTransport{url: srv.URL + "/mcp", hdr: map[string]string{"X-Api-Key": "secret"}, hc: sameOriginClient(&http.Client{Timeout: 5 * time.Second})}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = tr.roundTrip(ctx, rpcMsg{JSONRPC: "2.0", ID: []byte("1"), Method: "ping"}, true)
	if got := leaked.Load().(string); got != "" {
		t.Fatalf("the key followed the redirect to another origin: %q", got)
	}
}
