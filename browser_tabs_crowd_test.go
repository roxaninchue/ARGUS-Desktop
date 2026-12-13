package main

import (
	"os"
	"strings"
	"testing"
)

// Many browser tabs (agents each opening their own) scroll instead of squeezing: before, tabs shrank to 48 px and
// their profile chips, which could not shrink, spilled over the neighbouring tabs.
func TestBrowserTabsCrowdScrollNotOverlap(t *testing.T) {
	b, err := os.ReadFile("frontend/dist/browser.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	if v := cssEffective(css, ".ab-tabs > .ab-tab", "min-width"); v == "" || v == "0" {
		t.Fatalf("a tab has no floor width (%q), so many tabs squeeze to nothing", v)
	}
	if v := cssEffective(css, ".ab-prof", "flex"); v == "none" || v == "" {
		t.Fatalf("the profile chip can't give way (flex %q) and spills over the next tab", v)
	}
	if v := cssEffective(css, ".ab-crowd .ab-tab:not(.on) .ab-pn", "display"); v != "none" {
		t.Fatalf("crowded tabs keep their chip names (%q)", v)
	}
	js, err := os.ReadFile("frontend/dist/browser.js")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `classList.toggle("ab-crowd"`) || !strings.Contains(string(js), `<span class="ab-pn">`) {
		t.Fatal("browser.js doesn't mark a crowded strip or wrap the chip's name")
	}
}
