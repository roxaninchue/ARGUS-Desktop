package cloudai

import (
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func busy503(w http.ResponseWriter) {
	w.WriteHeader(503)
	io.WriteString(w, `{"error":{"message":"All routes for this model are cooling down","type":"server_error"}}`)
}

func clearDown(t *testing.T, key string) {
	t.Cleanup(func() {
		liveCache.mu.Lock()
		delete(liveCache.down, key)
		liveCache.mu.Unlock()
	})
}

// 0.27.1 (Mark, 2026-11-30): with DeepSeek V4.1 Flash picked, a turn ended in "Argus Cloud is busy
// right now" while the memory call (Auto) got through. The pick that can't answer gives way to
// Auto inside the same call, with a status line, and is held down for the next calls.
func TestPickBusyGoesAuto(t *testing.T) {
	const pick = "amd-tokenlab/DeepSeek-V4.1-Flash"
	setLive(t, []LiveMember{{Key: pick, Tools: true}})
	clearDown(t, pick)
	f := &fakeGateway{reply: func(n int, w http.ResponseWriter, b map[string]any) {
		if n < MaxTries { // every try with the pick fails
			busy503(w)
			return
		}
		sse(w, "groq", "gpt-oss-120b", "answered")
	}}
	g, stop := newGW(t, f, goodToken)
	defer stop()
	ch := LoadChoice(t.TempDir(), false)
	ch.Mode, ch.ModelPick = ModeCloud, pick
	rt := NewRouter(ch, g)
	var status []string
	r, err, _ := rt.Complete(context.Background(), &config.Config{}, user("make 4 finger swipe go to every workspace"), nil,
		llm.Opts{OnStatus: func(s string) { status = append(status, s) }})
	if err != nil || r == nil || r.Text != "answered" {
		t.Fatalf("the turn still failed: %v %+v", err, r)
	}
	if len(status) != 1 || status[0] != PickBusyLine {
		t.Fatalf("status %v", status)
	}
	if f.prefer[0] != pick || f.prefer[len(f.prefer)-1] != "" {
		t.Fatalf("prefer headers %v: the pick first, then Auto", f.prefer)
	}
	if !IsModelDown(pick) {
		t.Fatal("the busy pick should be held down")
	}
}

// Auto busy too: one more patient round before anyone sees "busy".
func TestAutoBusyGetsALastRound(t *testing.T) {
	old := LastRoundWait
	LastRoundWait = 10 * time.Millisecond
	defer func() { LastRoundWait = old }()
	f := &fakeGateway{reply: func(n int, w http.ResponseWriter, b map[string]any) {
		if n < MaxTries {
			busy503(w)
			return
		}
		sse(w, "groq", "gpt-oss-120b", "answered")
	}}
	g, stop := newGW(t, f, goodToken)
	defer stop()
	ch := LoadChoice(t.TempDir(), false)
	ch.Mode = ModeCloud
	rt := NewRouter(ch, g)
	var status []string
	r, err, _ := rt.Complete(context.Background(), &config.Config{}, user("hi"), nil, llm.Opts{OnStatus: func(s string) { status = append(status, s) }})
	if err != nil || r.Text != "answered" || len(status) != 1 || status[0] != RetryLine {
		t.Fatalf("%v %+v %v", err, r, status)
	}
}

// Final failures stay final: no extra rounds after a sign-in error.
func TestSignedOutIsFinal(t *testing.T) {
	f := &fakeGateway{reply: func(int, http.ResponseWriter, map[string]any) { t.Error("no call") }}
	g, stop := newGW(t, f, "")
	defer stop()
	ch := LoadChoice(t.TempDir(), false)
	ch.Mode = ModeCloud
	_, err, _ := NewRouter(ch, g).Complete(context.Background(), &config.Config{}, user("hi"), nil, llm.Opts{})
	if err == nil || err.Error() != SignedOut {
		t.Fatal(err)
	}
}
