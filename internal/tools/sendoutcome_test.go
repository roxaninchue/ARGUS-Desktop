package tools

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Argus_Loop.md, Check: a send whose outcome is unknown is never sent again without the user's yes.
func resetUnknown(t *testing.T) {
	t.Helper()
	clear := func() {
		unknownSends.Lock()
		unknownSends.at = map[[32]byte]time.Time{}
		unknownSends.Unlock()
		nowFn = time.Now
	}
	clear()
	t.Cleanup(clear)
}

func TestUnknownSendIsNotRetried(t *testing.T) {
	resetUnknown(t)
	var hits atomic.Int32
	var status atomic.Int32
	status.Store(502)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(int(status.Load()))
	}))
	defer srv.Close()
	call := func(e *Env, method string, headers map[string]string) string {
		b, _ := json.Marshal(map[string]any{"url": srv.URL + "/send", "method": method, "body": `{"to":"a@b.c"}`, "headers": headers})
		return Run(e, "http_request", string(b))
	}
	asked := 0
	answer := false
	e := &Env{Approve: func(title, detail string) bool { asked++; return answer }}

	// A 502 on a POST: the result says the outcome is unknown.
	out := call(e, "POST", nil)
	if !strings.Contains(out, "Unknown outcome") {
		t.Fatalf("a 502 on a POST didn't say its outcome is unknown: %s", out)
	}
	// The same POST again asks; a no sends nothing.
	out = call(e, "POST", nil)
	if asked != 1 || hits.Load() != 1 || !strings.HasPrefix(out, "Not run:") {
		t.Fatalf("a repeat after an unknown outcome went out without a yes (asked %d, hits %d): %s", asked, hits.Load(), out)
	}
	// An idempotency key makes the repeat safe, and a GET is never held.
	call(e, "POST", map[string]string{"Idempotency-Key": "k1"})
	call(e, "GET", nil)
	if asked != 1 || hits.Load() != 3 {
		t.Fatalf("a keyed POST or a GET was held (asked %d, hits %d)", asked, hits.Load())
	}
	// A yes sends it; a clear answer settles it, so the next one goes without asking.
	answer = true
	status.Store(200)
	if out = call(e, "POST", nil); !strings.HasPrefix(out, "HTTP 200") || asked != 2 {
		t.Fatalf("an approved repeat didn't go out (asked %d): %s", asked, out)
	}
	call(e, "POST", nil)
	if asked != 2 || hits.Load() != 5 {
		t.Fatalf("a settled send still asked (asked %d, hits %d)", asked, hits.Load())
	}
	// A 400 is a clear no, not unknown; and the hold ends after the window.
	status.Store(400)
	if out = call(e, "PATCH", nil); strings.Contains(out, "Unknown outcome") {
		t.Fatalf("a 400 read as unknown: %s", out)
	}
	status.Store(504)
	call(e, "PATCH", nil)
	real := nowFn
	nowFn = func() time.Time { return real().Add(2 * unknownWindow) }
	defer func() { nowFn = real }()
	call(e, "PATCH", nil)
	if asked != 2 {
		t.Fatalf("the hold outlived its window (asked %d)", asked)
	}
	// No way to ask is a no.
	nowFn = real
	status.Store(502)
	b, _ := json.Marshal(map[string]any{"url": srv.URL + "/other", "method": "POST", "body": "x"})
	Run(e, "http_request", string(b))
	if out = Run(&Env{}, "http_request", string(b)); !strings.HasPrefix(out, "Not run:") {
		t.Fatalf("with nobody to ask, a repeat went out: %s", out)
	}
}

func TestUnknownOutcomeKinds(t *testing.T) {
	// A server whose certificate this computer doesn't trust: the handshake fails before anything is sent.
	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer tlsSrv.Close()
	if _, err := http.Post(tlsSrv.URL, "text/plain", nil); err == nil || unknownOutcome(err, 0) {
		t.Errorf("a failed certificate check read as unknown: %v", err)
	}
	for _, c := range []struct {
		status int
		want   bool
	}{{200, false}, {201, false}, {400, false}, {404, false}, {429, false}, {503, false}, {500, true}, {502, true}, {504, true}} {
		if got := unknownOutcome(nil, c.status); got != c.want {
			t.Errorf("HTTP %d unknown = %v, want %v", c.status, got, c.want)
		}
	}
	// A refused connection never left this computer.
	_, err := http.Post("http://127.0.0.1:1/x", "text/plain", nil)
	if err == nil || unknownOutcome(err, 0) {
		t.Errorf("a refused connection read as unknown: %v", err)
	}
}
