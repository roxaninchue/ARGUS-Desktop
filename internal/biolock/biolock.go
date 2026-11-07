// Package biolock keeps the Argus account session behind Windows Hello or Touch ID (0.20.0).
//
// After a first normal sign-in the user can switch on "Unlock with Windows Hello / Touch ID"
// (Settings › Account › Security, and offered once after that first sign-in). From then on:
//
//   - The session token is sealed by a key that only the platform's biometric or PIN prompt
//     can use, and the plain copy is removed from the keychain. Reopening Argus shows a lock
//     screen; one fingerprint, face or PIN tap opens it.
//   - Approving a sensitive action (deleting the account, switching the lock off) asks again.
//
// It follows docs/BIOMETRIC-LOGIN.md from Argus Mobile:
//
//   - A biometric yes/no alone never guards a secret where key-bound storage exists. On Windows
//     the token is encrypted with a key derived from a Windows Hello key-credential signature
//     (KeyCredentialManager, TPM-backed where the PC has one): without the Hello gesture the
//     signature, and so the key, cannot be produced. On macOS the token is a Keychain item whose
//     access control is kSecAccessControlBiometryCurrentSet in the data-protection keychain.
//   - Where key-bound storage is not available (a macOS build without the keychain-access-groups
//     entitlement returns errSecMissingEntitlement), Seal reports ErrNotKeyBound and the app keeps
//     the token in the normal keychain behind a presence check, and says so in Settings.
//   - Invalidation (fingerprints or Hello changed, the key or item gone) is ErrInvalidated: the
//     app forgets the sealed copy and falls back to a normal sign-in. Nothing here panics.
//
// Linux has no such API in Argus: Status().Available is false and the UI hides the option.
package biolock

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
)

// Kind of platform authenticator.
type Kind string

const (
	KindNone    Kind = ""
	KindHello   Kind = "windows-hello"
	KindTouchID Kind = "touch-id"
)

// Status is what the platform offers right now.
type Status struct {
	Available bool   `json:"available"`
	Kind      Kind   `json:"kind"`
	Label     string `json:"label"`            // "Windows Hello", "Touch ID"
	Reason    string `json:"reason,omitempty"` // why it isn't available, in plain words
}

var (
	// ErrUnavailable: this computer has no usable Windows Hello / Touch ID.
	ErrUnavailable = errors.New("biolock: unavailable")
	// ErrCancelled: the user closed the prompt.
	ErrCancelled = errors.New("biolock: cancelled")
	// ErrInvalidated: the sealing key or item is gone or no longer opens (biometrics changed).
	ErrInvalidated = errors.New("biolock: invalidated")
	// ErrNotKeyBound: the platform can check presence but cannot bind a secret to it here.
	ErrNotKeyBound = errors.New("biolock: no key-bound storage")
)

// Store is the OS keychain (connect.Secrets has the same shape).
type Store interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// Vault is the platform half: it seals one secret behind the platform authenticator.
type Vault interface {
	Status() Status
	// Seal stores secret so only Open (after the prompt) gets it back. It may prompt.
	Seal(secret []byte, reason string) error
	// Open prompts and returns the sealed secret.
	Open(reason string) ([]byte, error)
	// Verify prompts for presence only (fingerprint, face or PIN); it guards no secret.
	Verify(reason string) error
	// Sealed reports whether a sealed secret exists, without prompting.
	Sealed() bool
	// Forget deletes the sealed secret and its key.
	Forget() error
}

// New returns this platform's vault; store keeps the sealed blob where the platform needs one.
func New(store Store) Vault { return newVault(store) }

// ---------------- the signature-derived seal (Windows Hello key credentials) ----------------
//
// A Windows Hello key credential is an RSA-2048 key whose private half never leaves the TPM (or
// the Hello container); signing needs the user's gesture. PKCS#1 v1.5 signatures are
// deterministic, so signing the same random challenge always gives the same bytes: the AES key
// is SHA-256 of that signature. The blob keeps the challenge, a key check and the ciphertext.

const blobPrefix = "argus-biolock-v1"

// deriveKey turns a signature into the AES-256 key and its check value.
func deriveKey(sig []byte) (key, check []byte) {
	k := sha256.Sum256(append([]byte(blobPrefix+":key:"), sig...))
	c := sha256.Sum256(append([]byte(blobPrefix+":check:"), k[:]...))
	return k[:], c[:8]
}

// NewChallenge is 32 random bytes to sign.
func NewChallenge() []byte {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand never fails on supported platforms
	}
	return b
}

var b64 = base64.RawStdEncoding

// SealWithSignature encrypts secret under the key derived from sig (the signature of challenge).
func SealWithSignature(sig, challenge, secret []byte) (string, error) {
	if len(sig) == 0 || len(challenge) == 0 {
		return "", errors.New("biolock: empty signature")
	}
	key, check := deriveKey(sig)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, nonce, secret, []byte(blobPrefix))
	return strings.Join([]string{blobPrefix, b64.EncodeToString(challenge), b64.EncodeToString(check), b64.EncodeToString(append(nonce, ct...))}, "."), nil
}

// BlobChallenge returns the challenge a blob was sealed with.
func BlobChallenge(blob string) ([]byte, error) {
	p := strings.Split(blob, ".")
	if len(p) != 4 || p[0] != blobPrefix {
		return nil, ErrInvalidated
	}
	c, err := b64.DecodeString(p[1])
	if err != nil || len(c) == 0 {
		return nil, ErrInvalidated
	}
	return c, nil
}

// SameKey reports whether sig derives the key a blob was sealed with (the check value matches).
func SameKey(blob string, sig []byte) bool {
	p := strings.Split(blob, ".")
	if len(p) != 4 {
		return false
	}
	want, err := b64.DecodeString(p[2])
	if err != nil {
		return false
	}
	_, check := deriveKey(sig)
	return subtle.ConstantTimeCompare(want, check) == 1
}

// OpenWithSignature decrypts a blob with the signature of its challenge. A wrong key or a
// damaged blob is ErrInvalidated (the caller falls back to a normal sign-in).
func OpenWithSignature(blob string, sig []byte) ([]byte, error) {
	p := strings.Split(blob, ".")
	if len(p) != 4 || p[0] != blobPrefix {
		return nil, ErrInvalidated
	}
	if !SameKey(blob, sig) {
		return nil, ErrInvalidated
	}
	raw, err := b64.DecodeString(p[3])
	if err != nil {
		return nil, ErrInvalidated
	}
	key, _ := deriveKey(sig)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, ErrInvalidated
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil || len(raw) < gcm.NonceSize() {
		return nil, ErrInvalidated
	}
	pt, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(blobPrefix))
	if err != nil {
		return nil, ErrInvalidated
	}
	return pt, nil
}
