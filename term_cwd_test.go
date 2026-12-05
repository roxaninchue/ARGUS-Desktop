package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A deleted saved folder falls back to its nearest existing parent instead of failing every command in bwrap.
func TestTermLiveCwd(t *testing.T) {
	rf := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rf, "root", ".hermes"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ saved, cwd, gone string }{
		{"", "/root", ""},
		{"/root", "/root", ""},
		{"/root/.hermes", "/root/.hermes", ""},
		{"/root/.hermes/.hermes-clone-ofmGbi/tree", "/root/.hermes", "/root/.hermes/.hermes-clone-ofmGbi/tree"},
		{"/nope/deeper", "/", "/nope/deeper"},
		{"/root/../../etc", "/", "/etc"},
	} {
		cwd, gone := termLiveCwd(rf, c.saved)
		if cwd != c.cwd || gone != c.gone {
			t.Errorf("%q: got (%q, %q), want (%q, %q)", c.saved, cwd, gone, c.cwd, c.gone)
		}
	}
}
