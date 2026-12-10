package biolock

import (
	"crypto/subtle"
	"errors"
	"sync"
)

// ErrLocked: the session is sealed and Argus hasn't been unlocked since it opened.
var ErrLocked = errors.New("biolock: locked")

// errNotFound mirrors a keychain miss for the guarded key while it is empty.
var errNotFound = errors.New("secret not found in keyring")

// Prefs is what Argus remembers about the lock (in ~/.argus/desktop/biolock.json; no secrets).
type Prefs struct {
	On       bool `json:"on"`
	KeyBound bool `json:"key_bound"` // the token is sealed by the platform key (false: presence check only)
	Offered  bool `json:"offered"`   // the one-time offer after the first sign-in was shown
}

// Guard is the keychain as the rest of Argus sees it: every key passes straight through except the
// account session, which goes through the lock. While locked the session reads as empty (the app
// shows its lock screen instead of treating that as signed out).
type Guard struct {
	inner Store
	vault Vault
	key   string
	save  func(Prefs)

	mu     sync.Mutex
	prefs  Prefs
	locked bool
	mem    string // the unsealed token while unlocked (key-bound mode only; never written anywhere)
	busy   sync.Mutex
}

// NewGuard wraps inner. key is the session's keychain key; save persists Prefs.
func NewGuard(inner Store, v Vault, key string, p Prefs, save func(Prefs)) *Guard {
	g := &Guard{inner: inner, vault: v, key: key, prefs: p, save: save}
	if save == nil {
		g.save = func(Prefs) {}
	}
	if p.On {
		if !v.Status().Available {
			// Hello or Touch ID went away (policy, hardware, or the tripwire marker): switch the lock
			// off and sign out here; the user signs in again. In presence-only mode the session sits in
			// the plain keychain, so handing it over now would open Argus with no prompt at all: anyone
			// at an unlocked computer could create the tripwire marker (biolock.calling) and restart
			// Argus to get past the lock screen. The plain copy goes too.
			g.prefs.On = false
			g.save(g.prefs)
			if p.KeyBound {
				_ = v.Forget()
			} else {
				_ = inner.Delete(key)
			}
		} else if p.KeyBound {
			g.locked = v.Sealed()
		} else {
			tok, _ := inner.Get(key)
			g.locked = tok != ""
		}
	}
	return g
}

// Prefs returns a copy of the current settings.
func (g *Guard) Prefs() Prefs { g.mu.Lock(); defer g.mu.Unlock(); return g.prefs }

// Locked reports whether the lock screen should show.
func (g *Guard) Locked() bool { g.mu.Lock(); defer g.mu.Unlock(); return g.prefs.On && g.locked }

// SetOffered records that the one-time offer was shown.
func (g *Guard) SetOffered() {
	g.mu.Lock()
	g.prefs.Offered = true
	p := g.prefs
	g.mu.Unlock()
	g.save(p)
}

func (g *Guard) Get(k string) (string, error) {
	if k != g.key {
		return g.inner.Get(k)
	}
	g.mu.Lock()
	on, kb, locked, mem := g.prefs.On, g.prefs.KeyBound, g.locked, g.mem
	g.mu.Unlock()
	switch {
	case on && locked:
		return "", ErrLocked
	case on && kb:
		if mem == "" {
			return "", errNotFound
		}
		return mem, nil
	}
	return g.inner.Get(k)
}

// Set keeps a new session. With the lock on (key-bound) it is sealed at once, which may prompt;
// if sealing fails the lock is switched off and the token is kept the normal way (onFail says why).
func (g *Guard) Set(k, v string) error {
	if k != g.key {
		return g.inner.Set(k, v)
	}
	g.mu.Lock()
	on, kb := g.prefs.On, g.prefs.KeyBound
	g.mu.Unlock()
	if on && kb {
		g.busy.Lock()
		err := g.vault.Seal([]byte(v), "Keep your Argus account locked")
		g.busy.Unlock()
		if err == nil {
			_ = g.inner.Delete(k)
			g.mu.Lock()
			g.mem, g.locked = v, false
			g.mu.Unlock()
			return nil
		}
		g.mu.Lock()
		g.prefs.On, g.mem = false, ""
		p := g.prefs
		g.mu.Unlock()
		g.save(p)
		_ = g.vault.Forget()
	}
	g.mu.Lock()
	g.locked = false
	g.mu.Unlock()
	return g.inner.Set(k, v)
}

// Delete signs the session out: the plain copy, the sealed copy and the unsealed one in memory.
// The lock stays switched on, so the next sign-in is sealed again.
func (g *Guard) Delete(k string) error {
	if k != g.key {
		return g.inner.Delete(k)
	}
	g.mu.Lock()
	kb := g.prefs.On && g.prefs.KeyBound
	g.mem, g.locked = "", false
	g.mu.Unlock()
	if kb {
		_ = g.vault.Forget()
	}
	return g.inner.Delete(k)
}

// Lock locks Argus now (Settings › Lock now, the tray).
func (g *Guard) Lock() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.prefs.On {
		return
	}
	has := g.mem != ""
	if !g.prefs.KeyBound {
		tok, _ := g.inner.Get(g.key)
		has = tok != ""
	}
	if has {
		g.locked = true
		g.mem = ""
	}
}

// Unlock prompts and opens the session. ErrInvalidated means the lock was reset and the user
// is signed out here (they sign in normally once more).
func (g *Guard) Unlock(reason string) error {
	g.mu.Lock()
	on, kb, locked := g.prefs.On, g.prefs.KeyBound, g.locked
	g.mu.Unlock()
	if !on || !locked {
		return nil
	}
	g.busy.Lock()
	defer g.busy.Unlock()
	if !kb {
		if err := g.vault.Verify(reason); err != nil {
			return err
		}
		g.mu.Lock()
		g.locked = false
		g.mu.Unlock()
		return nil
	}
	b, err := g.vault.Open(reason)
	if errors.Is(err, ErrInvalidated) {
		g.invalidate()
		return ErrInvalidated
	}
	if err != nil {
		return err
	}
	g.mu.Lock()
	g.mem, g.locked = string(b), false
	g.mu.Unlock()
	return nil
}

// Approve asks again before a sensitive action. With the lock off it approves at once.
// Key-bound, it re-opens the sealed token (so the answer is bound to the key, not a yes/no).
func (g *Guard) Approve(reason string) error {
	g.mu.Lock()
	on, kb, mem := g.prefs.On, g.prefs.KeyBound, g.mem
	g.mu.Unlock()
	if !on {
		return nil
	}
	g.busy.Lock()
	defer g.busy.Unlock()
	if !kb || mem == "" {
		return g.vault.Verify(reason)
	}
	b, err := g.vault.Open(reason)
	if errors.Is(err, ErrInvalidated) {
		g.invalidate()
		return ErrInvalidated
	}
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare(b, []byte(mem)) != 1 {
		return ErrInvalidated
	}
	return nil
}

// Enable switches the lock on for the current session (the user must be signed in).
func (g *Guard) Enable(reason string) error {
	if !g.vault.Status().Available {
		return ErrUnavailable
	}
	tok, _ := g.Get(g.key)
	if tok == "" {
		return errors.New("sign in first")
	}
	g.busy.Lock()
	err := g.vault.Seal([]byte(tok), reason)
	g.busy.Unlock()
	switch {
	case err == nil:
		g.mu.Lock()
		g.prefs = Prefs{On: true, KeyBound: true, Offered: true}
		g.mem, g.locked = tok, false
		p := g.prefs
		g.mu.Unlock()
		g.save(p)
		_ = g.inner.Delete(g.key)
		return nil
	case errors.Is(err, ErrNotKeyBound):
		g.busy.Lock()
		verr := g.vault.Verify(reason)
		g.busy.Unlock()
		if verr != nil {
			return verr
		}
		g.mu.Lock()
		g.prefs = Prefs{On: true, KeyBound: false, Offered: true}
		g.locked = false
		p := g.prefs
		g.mu.Unlock()
		g.save(p)
		return nil
	}
	return err
}

// Disable switches the lock off after one more prompt; the session goes back to the plain keychain.
func (g *Guard) Disable(reason string) error {
	g.mu.Lock()
	on, locked := g.prefs.On, g.locked
	g.mu.Unlock()
	if !on {
		return nil
	}
	if locked {
		// Only while unlocked: a key-bound session isn't in memory yet, and forgetting the
		// sealed copy now would sign the user out instead of switching the lock off.
		return ErrLocked
	}
	if err := g.Approve(reason); err != nil {
		return err
	}
	g.mu.Lock()
	kb, mem := g.prefs.KeyBound, g.mem
	g.prefs.On, g.prefs.KeyBound, g.mem, g.locked = false, false, "", false
	p := g.prefs
	g.mu.Unlock()
	g.save(p)
	if kb {
		if mem != "" {
			if err := g.inner.Set(g.key, mem); err != nil {
				return err
			}
		}
		_ = g.vault.Forget()
	}
	return nil
}

// invalidate: the sealed copy no longer opens. Forget it, switch the lock off, sign out here.
func (g *Guard) invalidate() {
	_ = g.vault.Forget()
	g.mu.Lock()
	g.prefs.On, g.prefs.KeyBound, g.mem, g.locked = false, false, "", false
	p := g.prefs
	g.mu.Unlock()
	g.save(p)
	_ = g.inner.Delete(g.key)
}
