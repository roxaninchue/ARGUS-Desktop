package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/biolock"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/connect"
)

// 0.20.0 Unlock with Windows Hello / Touch ID (internal/biolock). The account session goes through a
// biolock.Guard: with the lock on it is sealed by the platform key, Argus opens on a lock screen,
// and deleting the account or switching the lock off asks again. Linux never shows the option.

func biolockFile() string { return filepath.Join(config.Dir(), "desktop", "biolock.json") }

func loadBioPrefs() biolock.Prefs {
	var p biolock.Prefs
	if b, err := os.ReadFile(biolockFile()); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	return p
}

func saveBioPrefs(p biolock.Prefs) {
	_ = os.MkdirAll(filepath.Dir(biolockFile()), 0o700)
	b, _ := json.MarshalIndent(p, "", "  ")
	_ = os.WriteFile(biolockFile(), b, 0o600)
}

// newSessionStore is the keychain with the session behind the lock.
func newSessionStore() (*biolock.Guard, biolock.Vault) {
	// 0.26.1: with no Secret Service on Linux, the sign-in falls back to a 0600 file instead of never sticking.
	inner := connect.KeychainOrFile(filepath.Join(config.Dir(), "desktop", "account-keys.json"))
	// Tripwire: if a Windows Hello / Touch ID call ever crashes Argus, the next start turns the lock off.
	v := biolock.Tripwire(biolock.New(inner), filepath.Join(filepath.Dir(biolockFile()), "biolock.calling"))
	return biolock.NewGuard(inner, v, sessionKey, loadBioPrefs(), saveBioPrefs), v
}

// BioView is Settings › Account › Security's row and the lock screen.
type BioView struct {
	Available bool   `json:"available"`
	Kind      string `json:"kind"`  // windows-hello | touch-id
	Label     string `json:"label"` // "Windows Hello" | "Touch ID"
	Reason    string `json:"reason,omitempty"`
	On        bool   `json:"on"`
	KeyBound  bool   `json:"key_bound"` // false: presence check only (unsigned macOS build)
	Locked    bool   `json:"locked"`
	Offer     bool   `json:"offer"` // show the one-time "unlock with … next time?" card
}

func (a *App) bioView() *BioView {
	if a.cloud == nil || a.cloud.lock == nil {
		return nil
	}
	g := a.cloud.lock
	st := a.cloud.vault.Status()
	p := g.Prefs()
	a.cloud.mu.Lock()
	signedIn := a.cloud.user != nil
	a.cloud.mu.Unlock()
	if !st.Available && !p.On {
		return &BioView{Kind: string(st.Kind), Label: st.Label, Reason: st.Reason}
	}
	return &BioView{
		Available: st.Available, Kind: string(st.Kind), Label: st.Label, Reason: st.Reason,
		On: p.On, KeyBound: p.KeyBound, Locked: g.Locked(),
		Offer: st.Available && signedIn && !p.On && !p.Offered && !g.Locked(),
	}
}

func (a *App) bioMessage(err error, what string) string {
	label := "Windows Hello"
	if v := a.bioView(); v != nil && v.Label != "" {
		label = v.Label
	}
	switch {
	case err == nil:
		return ""
	case errors.Is(err, biolock.ErrLocked):
		return "Unlock " + brand.NAME + " first."
	case errors.Is(err, biolock.ErrCancelled):
		return "cancelled"
	case errors.Is(err, biolock.ErrUnavailable):
		return label + " isn't available on this computer."
	case errors.Is(err, biolock.ErrInvalidated):
		return label + " changed since you switched this on, so " + brand.NAME + " signed you out here to keep your account safe. Sign in once more."
	}
	return what + ": " + err.Error()
}

// BioState answers Settings and the lock screen.
func (a *App) BioState() *BioView { a.waitReady(); return a.bioView() }

// BioEnable switches "Unlock with …" on for the signed-in session ("" when done, "cancelled" if the prompt was closed).
func (a *App) BioEnable() string {
	if a.cloud == nil || a.cloud.lock == nil {
		return "Not available."
	}
	err := a.cloud.lock.Enable("Unlock " + brand.NAME + " with your fingerprint, face or PIN")
	if err != nil && err.Error() == "sign in first" {
		return "Sign in to your " + brand.NAME + " account first."
	}
	a.emitAccount()
	return a.bioMessage(err, "Couldn't switch it on")
}

// BioDisable switches it off after one more prompt.
func (a *App) BioDisable() string {
	if a.cloud == nil || a.cloud.lock == nil {
		return ""
	}
	err := a.cloud.lock.Disable("Switch off unlock with your fingerprint, face or PIN")
	if errors.Is(err, biolock.ErrInvalidated) {
		a.afterInvalidated()
	}
	a.emitAccount()
	return a.bioMessage(err, "Couldn't switch it off")
}

// BioOfferSeen records that the one-time offer after the first sign-in was answered.
func (a *App) BioOfferSeen() {
	if a.cloud != nil && a.cloud.lock != nil {
		a.cloud.lock.SetOffered()
		a.emitAccount()
	}
}

// BioUnlock opens the lock screen with one prompt.
func (a *App) BioUnlock() string {
	if a.cloud == nil || a.cloud.lock == nil {
		return ""
	}
	err := a.cloud.lock.Unlock("Unlock " + brand.NAME)
	if errors.Is(err, biolock.ErrInvalidated) {
		a.afterInvalidated()
		return a.bioMessage(err, "")
	}
	if err != nil {
		return a.bioMessage(err, "Couldn't unlock")
	}
	a.emitAccount()
	go func() {
		a.checkSession()
		_, _ = a.syncKeys(false)
	}()
	return ""
}

// BioLock locks Argus now (Settings, the tray).
func (a *App) BioLock() {
	if a.cloud != nil && a.cloud.lock != nil {
		a.cloud.lock.Lock()
		a.emitAccount()
	}
}

// BioSignInAgain is the lock screen's "Sign in another way": forget this session and sign in normally.
func (a *App) BioSignInAgain() string {
	if a.cloud == nil {
		return ""
	}
	_ = a.setSession(nil)
	return ""
}

// approveSensitive asks for the fingerprint, face or PIN before a sensitive action when the lock is on.
func (a *App) approveSensitive(why string) error {
	if a.cloud == nil || a.cloud.lock == nil {
		return nil
	}
	err := a.cloud.lock.Approve(why)
	if errors.Is(err, biolock.ErrInvalidated) {
		a.afterInvalidated()
	}
	return err
}

// afterInvalidated: the guard already forgot the sealed copy and the token; clear the account here
// and send the user to a normal sign-in.
func (a *App) afterInvalidated() {
	_ = a.setSession(nil)
	if a.ctx != nil {
		wr.EventsEmit(a.ctx, "toast", map[string]string{"text": a.bioMessage(biolock.ErrInvalidated, ""), "kind": "error"})
	}
}
