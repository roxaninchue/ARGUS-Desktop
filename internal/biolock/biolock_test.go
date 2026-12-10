package biolock

import (
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// memStore is a keychain in memory.
type memStore map[string]string

func (m memStore) Get(k string) (string, error) {
	if v, ok := m[k]; ok {
		return v, nil
	}
	return "", errNotFound
}
func (m memStore) Set(k, v string) error { m[k] = v; return nil }
func (m memStore) Delete(k string) error { delete(m, k); return nil }

// fakeVault seals with a "Hello key" (a deterministic signature) and counts prompts.
type fakeVault struct {
	store      memStore
	keyID      string // changing it simulates a reset of Hello / new fingerprints
	noKeyBound bool
	cancel     bool
	prompts    int
	avail      bool
}

func (f *fakeVault) sig(ch []byte) []byte {
	s := sha256.Sum256(append([]byte(f.keyID), ch...))
	return s[:]
}
func (f *fakeVault) Status() Status {
	return Status{Available: f.avail, Kind: KindHello, Label: "Windows Hello"}
}
func (f *fakeVault) Seal(secret []byte, _ string) error {
	if f.noKeyBound {
		return ErrNotKeyBound
	}
	f.prompts++
	if f.cancel {
		return ErrCancelled
	}
	ch := NewChallenge()
	b, err := SealWithSignature(f.sig(ch), ch, secret)
	if err != nil {
		return err
	}
	f.store["blob"] = b
	return nil
}
func (f *fakeVault) Open(string) ([]byte, error) {
	f.prompts++
	if f.cancel {
		return nil, ErrCancelled
	}
	b, ok := f.store["blob"]
	if !ok {
		return nil, ErrInvalidated
	}
	ch, err := BlobChallenge(b)
	if err != nil {
		return nil, err
	}
	return OpenWithSignature(b, f.sig(ch))
}
func (f *fakeVault) Verify(string) error {
	f.prompts++
	if f.cancel {
		return ErrCancelled
	}
	return nil
}
func (f *fakeVault) Sealed() bool  { _, ok := f.store["blob"]; return ok }
func (f *fakeVault) Forget() error { delete(f.store, "blob"); return nil }

const sk = "argus-account:session"

func TestSealRoundTripAndWrongKey(t *testing.T) {
	ch := NewChallenge()
	sig := []byte("signature-bytes-from-hello")
	b, err := SealWithSignature(sig, ch, []byte("tok-123"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := OpenWithSignature(b, sig)
	if err != nil || string(got) != "tok-123" {
		t.Fatalf("open = %q, %v", got, err)
	}
	if !SameKey(b, sig) || SameKey(b, []byte("other")) {
		t.Fatal("SameKey wrong")
	}
	if _, err := OpenWithSignature(b, []byte("other")); !errors.Is(err, ErrInvalidated) {
		t.Fatalf("wrong key: %v", err)
	}
	if _, err := OpenWithSignature("garbage", sig); !errors.Is(err, ErrInvalidated) {
		t.Fatalf("garbage: %v", err)
	}
	c2, _ := BlobChallenge(b)
	if string(c2) != string(ch) {
		t.Fatal("challenge not kept")
	}
}

func newGuard(t *testing.T, v *fakeVault, inner memStore, p Prefs) (*Guard, *Prefs) {
	saved := p
	g := NewGuard(inner, v, sk, p, func(np Prefs) { saved = np })
	return g, &saved
}

func TestEnableLockUnlockKeyBound(t *testing.T) {
	inner := memStore{sk: "tok-1", "other": "x"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true}
	g, saved := newGuard(t, v, inner, Prefs{})
	if err := g.Enable("on"); err != nil {
		t.Fatal(err)
	}
	if !saved.On || !saved.KeyBound || !saved.Offered {
		t.Fatalf("prefs %+v", *saved)
	}
	if _, ok := inner[sk]; ok {
		t.Fatal("plain token still in the keychain")
	}
	if tok, _ := g.Get(sk); tok != "tok-1" {
		t.Fatalf("unlocked Get = %q", tok)
	}
	if o, _ := g.Get("other"); o != "x" {
		t.Fatal("other keys must pass through")
	}

	// Reopen: a new guard starts locked; the session reads empty until Unlock.
	g2, _ := newGuard(t, v, inner, *saved)
	if !g2.Locked() {
		t.Fatal("should start locked")
	}
	if tok, err := g2.Get(sk); tok != "" || !errors.Is(err, ErrLocked) {
		t.Fatalf("locked Get = %q, %v", tok, err)
	}
	v.cancel = true
	if err := g2.Unlock("open"); !errors.Is(err, ErrCancelled) || !g2.Locked() {
		t.Fatalf("cancel: %v locked=%v", err, g2.Locked())
	}
	v.cancel = false
	if err := g2.Unlock("open"); err != nil || g2.Locked() {
		t.Fatalf("unlock: %v", err)
	}
	if tok, _ := g2.Get(sk); tok != "tok-1" {
		t.Fatalf("after unlock = %q", tok)
	}
	if err := g2.Approve("delete"); err != nil {
		t.Fatalf("approve: %v", err)
	}
	g2.Lock()
	if !g2.Locked() {
		t.Fatal("Lock() didn't lock")
	}
}

func TestInvalidationFallsBackToSignIn(t *testing.T) {
	inner := memStore{sk: "tok-1"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true}
	g, saved := newGuard(t, v, inner, Prefs{})
	if err := g.Enable("on"); err != nil {
		t.Fatal(err)
	}
	v.keyID = "k2" // fingerprints changed
	g2, saved2 := newGuard(t, v, inner, *saved)
	err := g2.Unlock("open")
	if !errors.Is(err, ErrInvalidated) {
		t.Fatalf("want ErrInvalidated, got %v", err)
	}
	if g2.Locked() || saved2.On || v.Sealed() {
		t.Fatalf("lock not reset: locked=%v prefs=%+v sealed=%v", g2.Locked(), *saved2, v.Sealed())
	}
	if tok, _ := g2.Get(sk); tok != "" {
		t.Fatal("should be signed out after invalidation")
	}
}

func TestNewSessionIsResealedAndSignOutForgets(t *testing.T) {
	inner := memStore{sk: "tok-1"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true}
	g, _ := newGuard(t, v, inner, Prefs{})
	if err := g.Enable("on"); err != nil {
		t.Fatal(err)
	}
	if err := g.Delete(sk); err != nil || v.Sealed() {
		t.Fatal("sign-out must forget the sealed copy")
	}
	if err := g.Set(sk, "tok-2"); err != nil {
		t.Fatal(err)
	}
	if _, ok := inner[sk]; ok || !v.Sealed() {
		t.Fatal("a new session must be sealed, not stored plain")
	}
	if tok, _ := g.Get(sk); tok != "tok-2" {
		t.Fatalf("Get = %q", tok)
	}
	// Sealing fails: the lock switches off and the token is kept the normal way.
	v.cancel = true
	if err := g.Set(sk, "tok-3"); err != nil {
		t.Fatal(err)
	}
	if g.Prefs().On || inner[sk] != "tok-3" {
		t.Fatalf("fallback wrong: %+v %q", g.Prefs(), inner[sk])
	}
}

func TestDisableRestoresPlainToken(t *testing.T) {
	inner := memStore{sk: "tok-1"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true}
	g, saved := newGuard(t, v, inner, Prefs{})
	if err := g.Enable("on"); err != nil {
		t.Fatal(err)
	}
	if err := g.Disable("off"); err != nil {
		t.Fatal(err)
	}
	if saved.On || inner[sk] != "tok-1" || v.Sealed() {
		t.Fatalf("disable: prefs=%+v inner=%q sealed=%v", *saved, inner[sk], v.Sealed())
	}
}

func TestPresenceOnlyWhenNotKeyBound(t *testing.T) {
	inner := memStore{sk: "tok-1"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true, noKeyBound: true}
	g, saved := newGuard(t, v, inner, Prefs{})
	if err := g.Enable("on"); err != nil {
		t.Fatal(err)
	}
	if !saved.On || saved.KeyBound || inner[sk] != "tok-1" {
		t.Fatalf("presence mode: %+v %q", *saved, inner[sk])
	}
	g2, _ := newGuard(t, v, inner, *saved)
	if !g2.Locked() {
		t.Fatal("presence mode should still lock on open")
	}
	if err := g2.Unlock("open"); err != nil {
		t.Fatal(err)
	}
	if tok, _ := g2.Get(sk); tok != "tok-1" {
		t.Fatal("token after presence unlock")
	}
}

func TestUnavailableTurnsOffWithoutLockingOut(t *testing.T) {
	inner := memStore{}
	v := &fakeVault{store: memStore{"blob": "x"}, keyID: "k1", avail: false}
	g, saved := newGuard(t, v, inner, Prefs{On: true, KeyBound: true})
	if g.Locked() || saved.On {
		t.Fatal("an unavailable authenticator must not leave Argus locked")
	}
	if err := g.Enable("on"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("enable: %v", err)
	}
}

func TestDisableWhileLockedKeepsSession(t *testing.T) {
	inner := memStore{sk: "tok-1"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true}
	g, saved := newGuard(t, v, inner, Prefs{})
	if err := g.Enable("on"); err != nil {
		t.Fatal(err)
	}
	g2, saved2 := newGuard(t, v, inner, *saved)
	if err := g2.Disable("off"); !errors.Is(err, ErrLocked) {
		t.Fatalf("disable while locked = %v, want ErrLocked", err)
	}
	if !saved2.On || !v.Sealed() || !g2.Locked() {
		t.Fatalf("locked disable changed state: prefs=%+v sealed=%v", *saved2, v.Sealed())
	}
	if err := g2.Unlock("open"); err != nil {
		t.Fatal(err)
	}
	if err := g2.Disable("off"); err != nil || inner[sk] != "tok-1" {
		t.Fatalf("disable after unlock: %v inner=%q", err, inner[sk])
	}
}

func TestTripwireTurnsOffAfterCrash(t *testing.T) {
	m := filepath.Join(t.TempDir(), "biolock.calling")
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: true}
	tw := Tripwire(v, m)
	if !tw.Status().Available {
		t.Fatal("first open should pass through")
	}
	if _, err := os.Stat(m); err == nil {
		t.Fatal("marker left after a clean call")
	}
	_ = os.WriteFile(m, nil, 0o600) // a call that never returned
	if st := Tripwire(v, m).Status(); st.Available || st.Reason == "" {
		t.Fatalf("after crash: %+v", st)
	}
}

// QA 2026-12-10: in presence-only mode the session is in the plain keychain. When the platform
// prompt becomes unavailable (or the tripwire marker is planted), the lock must not open by itself.
func TestPresenceOnlyUnavailableSignsOutInsteadOfUnlocking(t *testing.T) {
	inner := memStore{sk: "tok-1"}
	v := &fakeVault{store: memStore{}, keyID: "k1", avail: false, noKeyBound: true}
	g, saved := newGuard(t, v, inner, Prefs{On: true, KeyBound: false})
	if saved.On {
		t.Fatal("the lock should be switched off when the authenticator is gone")
	}
	if tok, _ := g.Get(sk); tok != "" {
		t.Fatalf("presence-only session handed over without any prompt: %q", tok)
	}
}

func TestTripwireMarkerCannotBypassPresenceLock(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "biolock.calling")
	if err := os.WriteFile(marker, []byte("planted"), 0o600); err != nil {
		t.Fatal(err)
	}
	inner := memStore{sk: "tok-1"}
	v := Tripwire(&fakeVault{store: memStore{}, keyID: "k1", avail: true, noKeyBound: true}, marker)
	g := NewGuard(inner, v, sk, Prefs{On: true, KeyBound: false}, nil)
	if tok, _ := g.Get(sk); tok != "" {
		t.Fatalf("a planted tripwire marker unlocked the session: %q", tok)
	}
}
