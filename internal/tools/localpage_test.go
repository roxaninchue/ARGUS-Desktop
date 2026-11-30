package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalPageTarget(t *testing.T) {
	dir := t.TempDir()
	page := filepath.Join(dir, "index.html")
	_ = os.WriteFile(page, []byte("<!doctype html><html><body><h1>Bake sale</h1><p>Banana bread K45</p></body></html>"), 0o644)
	e := &Env{Root: dir}
	for _, u := range []string{page, "file://" + page, "index.html", "./index.html"} {
		p, ok := localPageTarget(e, u)
		if !ok || p != page {
			t.Fatalf("%q: got %q %v", u, p, ok)
		}
	}
	for _, u := range []string{"example.com", "https://example.com/a.html", "news.ycombinator.com/item?id=1"} {
		if _, ok := localPageTarget(e, u); ok {
			t.Fatalf("%q taken as local", u)
		}
	}
	out := readLocalPage(e, page, 0)
	if !strings.Contains(out, "Banana bread K45") || strings.Contains(out, "https://") {
		t.Fatalf("bad read: %q", out)
	}
	if out := readLocalPage(e, filepath.Join(dir, "nope.html"), 0); !strings.HasPrefix(out, "Error:") || strings.Contains(out, "Forbidden") {
		t.Fatalf("missing file: %q", out)
	}
}
