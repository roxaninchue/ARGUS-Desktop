package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// QA 2026-12-10: file_read asks before a key or password file outside the project.
func TestFileReadAsksForSecretFiles(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	key := filepath.Join(home, ".ssh", "id_ed25519")
	_ = os.MkdirAll(filepath.Dir(key), 0o700)
	_ = os.WriteFile(key, []byte("PRIVATE KEY"), 0o600)
	link := filepath.Join(home, "notes.txt")
	_ = os.Symlink(key, link)
	plain := filepath.Join(home, "todo.txt")
	_ = os.WriteFile(plain, []byte("milk"), 0o600)
	proj := t.TempDir()

	for _, p := range []string{key, link, filepath.Join(home, ".argus", "keys", "x"), filepath.Join(home, ".config", "google-chrome", "Default", "Login Data")} {
		if !SecretPath(p) {
			t.Errorf("%s should count as a secret path", p)
		}
	}
	if SecretPath(plain) {
		t.Errorf("%s is not a secret", plain)
	}

	asked := 0
	e := &Env{Root: proj, Confirm: func(string, string) bool { asked++; return false }}
	for _, p := range []string{key, link} {
		out := Run(e, "file_read", `{"path":`+quoteJSON(p)+`}`)
		if strings.Contains(out, "PRIVATE KEY") || !strings.HasPrefix(out, "Refused") {
			t.Fatalf("read %s without asking: %q", p, out)
		}
	}
	if asked != 2 {
		t.Fatalf("asked %d times, want 2", asked)
	}
	if out := Run(e, "file_read", `{"path":`+quoteJSON(plain)+`}`); !strings.Contains(out, "milk") || asked != 2 {
		t.Fatalf("plain file: %q asked=%d", out, asked)
	}
	e.Confirm = func(string, string) bool { return true }
	if out := Run(e, "file_read", `{"path":`+quoteJSON(key)+`}`); !strings.Contains(out, "PRIVATE KEY") {
		t.Fatalf("approved read failed: %q", out)
	}
}

func quoteJSON(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}
