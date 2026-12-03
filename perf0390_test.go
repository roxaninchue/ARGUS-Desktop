package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/connect"
	"github.com/lacksonkapapahue/argus-desktop/internal/keystore"
)

// slowKeychain stands in for the Linux Secret Service (gnome-keyring / KWallet over D-Bus):
// every Get is a few D-Bus round trips. It counts the calls so the cost of a UI call is visible.
type slowKeychain struct {
	calls atomic.Int64
	delay time.Duration
	m     map[string]string
}

var errNoItem = errors.New("secret not found in keyring")

func (k *slowKeychain) Get(a string) (string, error) {
	k.calls.Add(1)
	time.Sleep(k.delay)
	if v, ok := k.m[a]; ok {
		return v, nil
	}
	return "", errNoItem
}
func (k *slowKeychain) Set(a, v string) error {
	k.calls.Add(1)
	time.Sleep(k.delay)
	k.m[a] = v
	return nil
}
func (k *slowKeychain) Delete(a string) error {
	k.calls.Add(1)
	time.Sleep(k.delay)
	delete(k.m, a)
	return nil
}

// TestPerfKeychainCallsPerUICall measures how many keychain reads the calls the UI makes
// on every Settings page (State, RouterStatus) cost. Run with ARGUS_PERF=1 to print timings.
func TestPerfKeychainCallsPerUICall(t *testing.T) {
	kc := &slowKeychain{delay: 2 * time.Millisecond, m: map[string]string{"gemini": "AIzaTEST", "groq": "gsk_TEST", "openrouter": "sk-or-TEST"}}
	old := keystore.Keychain
	keystore.Keychain = kc
	defer func() { keystore.Keychain = old }()
	a := testApp(t)
	a.cfg.Chain = []config.Entry{{Provider: "gemini"}, {Provider: "groq"}, {Provider: "openrouter"}}
	a.conn = connect.New(t.TempDir(), kc, connect.Host{})
	measure := func(name string, f func()) int64 {
		kc.calls.Store(0)
		t0 := time.Now()
		f()
		n := kc.calls.Load()
		if os.Getenv("ARGUS_PERF") != "" {
			t.Logf("PERF %-14s keychain reads=%3d  time=%v (at %v per read)", name, n, time.Since(t0).Round(time.Millisecond), kc.delay)
		}
		return n
	}
	measure("warm-up", func() { _ = a.RouterStatus() })
	st := measure("State", func() { _ = a.State() })
	rs := measure("RouterStatus", func() { _ = a.RouterStatus() })
	again := measure("State again", func() { _ = a.State() })
	if limit := int64(4); again > limit || rs > limit {
		t.Fatalf("State/RouterStatus read the keychain %d / %d times on a warm call (first State %d): each read is a D-Bus round trip on Linux; want ≤ %d", again, rs, st, limit)
	}
}

// TestDeltasBatched: a fast model's chunks reach the webview as a few joined events, in order, and
// everything streamed before another event (a tool row, done) lands before it.
func TestDeltasBatched(t *testing.T) {
	var mu sync.Mutex
	var got []string
	emitHook = func(ev string, d any) { mu.Lock(); got = append(got, ev+":"+fmt.Sprint(d)); mu.Unlock() }
	defer func() { emitHook = nil }()
	a := NewApp()
	a.ctx = context.Background()
	s := a.cur
	want := ""
	for i := 0; i < 1000; i++ {
		w := fmt.Sprintf("w%d ", i)
		want += w
		a.temit(s, "delta", w)
	}
	a.temit(s, "done", map[string]any{"seconds": 1.0})
	a.temit(s, "delta", "late")
	time.Sleep(3 * deltaEvery)
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 3 {
		t.Fatalf("1,000 chunks + done + 1 chunk reached the webview as %d events, want 3", len(got))
	}
	if got[0] != "delta:"+want || !strings.HasPrefix(got[1], "done:") || got[2] != "delta:late" {
		t.Fatalf("order or text lost: %q…", got[0][:40])
	}
	if os.Getenv("ARGUS_PERF") != "" {
		t.Logf("PERF 1000 streamed chunks -> %d webview events", len(got))
	}
}
