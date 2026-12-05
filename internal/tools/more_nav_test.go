package tools

import (
	"strings"
	"testing"
)

// A page's nav menus leave its text; the content stays, and <nav> never eats the text after it.
func TestHTMLTextDropsNav(t *testing.T) {
	page := `<html><head><title>repo</title></head><body><nav><a>Products</a><a>Pricing</a></nav>` +
		`<header><h1>Report</h1></header><main><p>MIT license</p></main><nav>Footer links</nav><p>tail</p></body></html>`
	got := htmlText(page)
	for _, gone := range []string{"Products", "Pricing", "Footer links"} {
		if strings.Contains(got, gone) {
			t.Fatalf("kept %q: %q", gone, got)
		}
	}
	for _, kept := range []string{"repo", "Report", "MIT license", "tail"} {
		if !strings.Contains(got, kept) {
			t.Fatalf("lost %q: %q", kept, got)
		}
	}
}
