package main

// The suite runs on an empty, private key store (Unreleased, 5 Dec 2026). Before this, tests read whatever keys the
// developer's system keychain, ~/.argus and shell environment held, so a test could pass on one machine and fail on
// another, and "no model configured" never meant none. Now every test starts with ARGUS_HOME in a temporary folder,
// an in-memory keychain and the provider key variables unset. Live tests (ARGUS_LIVE_PROVIDER set) and
// ARGUS_TEST_REAL_KEYS=1 keep the real ones, since they need a working key.

import (
	"os"
	"sync"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/keystore"
	"github.com/zalando/go-keyring"
)

// memKeychain is the in-memory keychain the suite runs on.
type memKeychain struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKeychain) Get(a string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if v, ok := k.m[a]; ok {
		return v, nil
	}
	return "", keyring.ErrNotFound
}

func (k *memKeychain) Set(a, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[a] = v
	return nil
}

func (k *memKeychain) Delete(a string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.m[a]; !ok {
		return keyring.ErrNotFound
	}
	delete(k.m, a)
	return nil
}

// isolated runs the suite on the in-memory keychain with no provider keys in the environment.
func isolated(m *testing.M) int {
	keyring.MockInit()
	keystore.Keychain = &memKeychain{m: map[string]string{}}
	for _, p := range config.Providers {
		if p.Env != "" {
			os.Unsetenv(p.Env)
		}
	}
	os.Unsetenv("NVIDIA_API_KEY")
	return m.Run()
}

func TestMain(m *testing.M) {
	if os.Getenv("ARGUS_LIVE_PROVIDER") == "" && os.Getenv("ARGUS_TEST_REAL_KEYS") != "1" {
		home, err := os.MkdirTemp("", "argus-test-home-")
		if err == nil {
			os.Setenv("ARGUS_HOME", home)
			code := isolated(m)
			os.RemoveAll(home)
			os.Exit(code)
		}
		os.Exit(isolated(m))
	}
	os.Exit(m.Run())
}

// freshKeychain gives one test an empty in-memory keychain of its own and puts the suite's back after it. The suite's
// keychain is one map for the whole run, so a key a test saved (gemini, say) was still there for every later test,
// and under -count=2 the second pass of TestModelsMenuNeverOffersKeyless saw a Gemini key it never set. testApp
// calls this, so every test built on it starts with no keys. Live and real-key runs keep the real keychain.
func freshKeychain(t *testing.T) {
	t.Helper()
	if _, ok := keystore.Keychain.(*memKeychain); !ok {
		return
	}
	old := keystore.Keychain
	keystore.Keychain = &memKeychain{m: map[string]string{}}
	t.Cleanup(func() { keystore.Keychain = old })
}
