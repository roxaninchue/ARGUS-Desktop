package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// An empty 503 (the Worker cut off at its CPU limit) is sent again; a 503 with a body isn't.
func TestChatRetriesAnEmpty503(t *testing.T) {
	old := emptyRetry
	emptyRetry = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { emptyRetry = old })
	for _, c := range []struct {
		name  string
		fails int
		body  string
		calls int32
		ok    bool
	}{
		{"empty once", 1, "", 2, true},
		{"empty three times", 3, "", 3, false},
		{"with a body", 1, `{"error":{"code":"blaze_models_busy"}}`, 1, false},
	} {
		var n int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if int(atomic.AddInt32(&n, 1)) <= c.fails {
				if c.body != "" {
					w.Header().Set("Content-Length", fmt.Sprint(len(c.body)))
				} else {
					w.Header().Set("Content-Length", "0")
				}
				w.WriteHeader(503)
				_, _ = w.Write([]byte(c.body))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		}))
		r, err := Chat(context.Background(), config.Provider{ID: "custom-x", Name: "X", BaseURL: srv.URL}, "", "m", []Message{{Role: "user", Content: "hi"}}, nil, nil)
		srv.Close()
		if got := atomic.LoadInt32(&n); got != c.calls {
			t.Errorf("%s: %d calls, want %d", c.name, got, c.calls)
		}
		if c.ok && (err != nil || r == nil || r.Text != "ok") {
			t.Errorf("%s: %v %+v", c.name, err, r)
		}
		if !c.ok && err == nil {
			t.Errorf("%s: no error", c.name)
		}
	}
}
