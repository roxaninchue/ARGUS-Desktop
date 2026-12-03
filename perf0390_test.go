package main

import (
	"errors"
	"os"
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
