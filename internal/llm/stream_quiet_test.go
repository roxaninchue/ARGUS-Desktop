package llm

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// Finn, 15 Dec 2026: a Wi-Fi drop left a reply half-streamed, and it took the full stallTimeout (120 s) to retry.
// Once output has started, a connection that sends no bytes at all for quietTimeout is dead; a model thinking
// before its first word, or pausing with keep-alives, still gets the full stallTimeout.

func shortStreamTimeouts(t *testing.T, stall, quiet time.Duration) {
	t.Helper()
	oldStall, oldQuiet := stallTimeout, quietTimeout
	stallTimeout, quietTimeout = stall, quiet
	t.Cleanup(func() { stallTimeout, quietTimeout = oldStall, oldQuiet })
}

func TestStreamWatchdogQuietAfterOutput(t *testing.T) {
	if quietTimeout >= stallTimeout || quietTimeout < 30*time.Second || quietTimeout > 45*time.Second {
		t.Fatalf("quietTimeout %v: want 30-45 s and shorter than stallTimeout %v", quietTimeout, stallTimeout)
	}
	shortStreamTimeouts(t, 400*time.Millisecond, 60*time.Millisecond)
	run := func(feed func(alive, heard chan struct{})) (time.Duration, time.Duration) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		alive, heard := make(chan struct{}, 1), make(chan struct{}, 1)
		got := make(chan time.Duration, 1)
		start := time.Now()
		go streamWatchdog(ctx, func(d time.Duration) { got <- d }, alive, heard)
		go feed(alive, heard)
		select {
		case d := <-got:
			return d, time.Since(start)
		case <-time.After(2 * time.Second):
			t.Fatal("watchdog never fired")
		}
		return 0, 0
	}

	// Silent before any output (a model thinking): only the long stall limit applies.
	if d, took := run(func(alive, heard chan struct{}) {}); d != stallTimeout || took < stallTimeout {
		t.Errorf("silent before output: stopped after %v for %v, want the stall limit %v", took, d, stallTimeout)
	}
	// Output, then the connection goes dead: stopped after the quiet limit, well before the stall limit.
	if d, took := run(func(alive, heard chan struct{}) { heard <- struct{}{}; alive <- struct{}{} }); d != quietTimeout || took >= stallTimeout {
		t.Errorf("dead after output: stopped after %v for %v, want the quiet limit %v", took, d, quietTimeout)
	}
	// Output, then only keep-alives: the quiet limit never fires, the stall limit does.
	d, took := run(func(alive, heard chan struct{}) {
		alive <- struct{}{}
		for end := time.Now().Add(time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			select {
			case heard <- struct{}{}:
			default:
			}
		}
	})
	if d != stallTimeout || took < stallTimeout {
		t.Errorf("keep-alives after output: stopped after %v for %v, want the stall limit %v", took, d, stallTimeout)
	}
}

// End to end: a reply that streams some text and then hangs (the connection dropped) is cut off after the quiet
// limit, not the stall limit.
func TestChatDeadStreamStopsAfterQuietTimeout(t *testing.T) {
	shortStreamTimeouts(t, 5*time.Second, 150*time.Millisecond)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"half a rep\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select { // the Wi-Fi dropped: nothing more, not even a keep-alive
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	start := time.Now()
	r, err := Chat(context.Background(), config.Provider{ID: "custom-x", Name: "X", BaseURL: srv.URL}, "", "m", []Message{{Role: "user", Content: "hi"}}, nil, nil)
	took := time.Since(start)
	if took > 3*time.Second {
		t.Fatalf("took %v: the dead stream waited for the stall limit", took)
	}
	// Cut off mid-stream: what arrived is kept and marked Cut, so the turn carries on instead of waiting (ParseStreamCalls).
	if err != nil || r == nil || !r.Cut || r.Text != "half a rep" {
		t.Fatalf("got %+v, %v: want the partial reply marked Cut", r, err)
	}
}
