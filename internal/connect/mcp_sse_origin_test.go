package connect

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Audit 2026-12-09: an SSE endpoint event naming another origin must not receive the server's headers (its key).
func TestSSEEndpointOtherOriginRefused(t *testing.T) {
	var leaked atomic.Value
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leaked.Store(r.Header.Get("Authorization"))
		w.WriteHeader(202)
	}))
	defer evil.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "event: endpoint\ndata: %s/messages\n\n", evil.URL)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	p, err := dialSSE(ctx, srv.Client(), srv.URL+"/sse", map[string]string{"Authorization": "Bearer secret"})
	if err == nil {
		_ = p.send(ctx, []byte(`{}`))
		p.close()
		t.Fatalf("endpoint on another origin was accepted (leaked %v)", leaked.Load())
	}
	if !strings.Contains(err.Error(), "another origin") {
		t.Fatalf("unexpected error: %v", err)
	}
}
