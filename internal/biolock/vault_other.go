//go:build !windows && !(darwin && cgo)

package biolock

// Linux (and a macOS build without cgo): no platform authenticator. The option stays hidden.
type noVault struct{}

func newVault(Store) Vault { return noVault{} }

func (noVault) Status() Status {
	return Status{Reason: "Unlock with a fingerprint isn't available on this system."}
}
func (noVault) Seal([]byte, string) error   { return ErrUnavailable }
func (noVault) Open(string) ([]byte, error) { return nil, ErrUnavailable }
func (noVault) Verify(string) error         { return ErrUnavailable }
func (noVault) Sealed() bool                { return false }
func (noVault) Forget() error               { return nil }
