package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Audit 2026-12-09: an update is downloaded into a fresh private folder, never a fixed shared one another user on the
// machine could create first and swap the file in between the signature check and the (root) install.
func TestUpdateDownloadPrivateDir(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("pkg")) }))
	defer srv.Close()
	a := &App{}
	f1, err := a.download(ghAsset{Name: "argus.deb", Download: srv.URL + "/argus.deb", Size: 3})
	if err != nil {
		t.Fatal(err)
	}
	f2, err := a.download(ghAsset{Name: "argus.deb", Download: srv.URL + "/argus.deb", Size: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(filepath.Dir(f1))
	defer os.RemoveAll(filepath.Dir(f2))
	if filepath.Dir(f1) == filepath.Dir(f2) || filepath.Dir(f1) == filepath.Join(os.TempDir(), "argus-update") {
		t.Fatalf("download folder is fixed: %s", filepath.Dir(f1))
	}
	if runtime.GOOS != "windows" {
		st, err := os.Stat(filepath.Dir(f1))
		if err != nil || st.Mode().Perm() != 0o700 {
			t.Fatalf("download folder mode = %v, want 0700", st.Mode().Perm())
		}
	}
}
