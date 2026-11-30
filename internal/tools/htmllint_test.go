package tools

import (
	"strings"
	"testing"
)

func TestHTMLLintDuplicateClass(t *testing.T) {
	page := "<!doctype html>\n<html><body>\n<section class=\"menu\" id=\"menu\" class=\"reveal\">\n<p>Banana bread K45</p></section>\n<script>if (a<b && c>d) x = '<div class=\"a\" class=\"b\">'</script>\n<!-- <p class=x class=y> -->\n</body></html>"
	got := dupAttrs(page)
	if len(got) != 1 || !strings.Contains(got[0], "line 3: <section> has class twice") {
		t.Fatalf("want one issue on line 3, got %q", got)
	}
	if w := htmlLint("/x/index.html", page); !strings.Contains(w, "Merge them") {
		t.Fatalf("lint note missing: %q", w)
	}
	if htmlLint("/x/notes.md", page) != "" || htmlLint("/x/ok.html", "<p class=\"a b\" data-x=1>hi</p>") != "" {
		t.Fatal("false positive")
	}
}
