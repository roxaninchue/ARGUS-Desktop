package biolock

import (
	"os"
	"path/filepath"
)

// Tripwire guards against a platform call that takes the whole process down (a bad WinRT
// vtable slot is an access violation, which Go can't recover). Before each call into the
// vault it writes a marker file and removes it after. If Argus finds the marker when it
// starts, the last call crashed, so the vault is switched off for good on this computer
// (Available=false) and Argus keeps opening normally. Delete the marker file to try again.
func Tripwire(v Vault, marker string) Vault {
	if _, err := os.Stat(marker); err == nil {
		return tripped{v: v}
	}
	return &tripwire{v: v, marker: marker}
}

type tripwire struct {
	v      Vault
	marker string
}

func (t *tripwire) arm() {
	_ = os.MkdirAll(filepath.Dir(t.marker), 0o700)
	_ = os.WriteFile(t.marker, []byte("in a biolock call; if Argus crashed, this file keeps the lock off\n"), 0o600)
}
func (t *tripwire) disarm() { _ = os.Remove(t.marker) }

func (t *tripwire) Status() Status { t.arm(); defer t.disarm(); return t.v.Status() }
func (t *tripwire) Seal(s []byte, r string) error {
	t.arm()
	defer t.disarm()
	return t.v.Seal(s, r)
}
func (t *tripwire) Open(r string) ([]byte, error) { t.arm(); defer t.disarm(); return t.v.Open(r) }
func (t *tripwire) Verify(r string) error         { t.arm(); defer t.disarm(); return t.v.Verify(r) }
func (t *tripwire) Sealed() bool                  { t.arm(); defer t.disarm(); return t.v.Sealed() }
func (t *tripwire) Forget() error                 { t.arm(); defer t.disarm(); return t.v.Forget() }

// tripped: a previous call crashed. Nothing reaches the platform again.
type tripped struct{ v Vault }

func (tripped) Status() Status {
	return Status{Reason: "Unlock with a fingerprint stopped working on this computer, so it's off."}
}
func (tripped) Seal([]byte, string) error   { return ErrUnavailable }
func (tripped) Open(string) ([]byte, error) { return nil, ErrInvalidated }
func (tripped) Verify(string) error         { return ErrUnavailable }
func (tripped) Sealed() bool                { return false }
func (tripped) Forget() error               { return nil }
