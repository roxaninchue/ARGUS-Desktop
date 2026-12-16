package connect

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/zalando/go-keyring"
)

// With no usable keychain the sign-in lands in a 0600 file and is read back.
func TestKeychainOrFileFallsBack(t *testing.T) {
	keyring.MockInitWithError(keyring.ErrUnsupportedPlatform)
	defer keyring.MockInit()
	p := filepath.Join(t.TempDir(), "account-keys.json")
	s := KeychainOrFile(p)
	if err := s.Set("argus-account:session", "tok"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.Get("argus-account:session"); err != nil || v != "tok" {
		t.Fatalf("get: %q %v", v, err)
	}
	st, err := os.Stat(p)
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) { // Windows has no Unix modes
		t.Fatalf("file: %v %v", st, err)
	}
	if err := s.Delete("argus-account:session"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("file should go when empty")
	}
	// The keychain works again: values go there, not the file.
	keyring.MockInit()
	if err := s.Set("k", "v"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatal("wrote a file although the keychain works")
	}
}
