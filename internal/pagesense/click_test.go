package pagesense

import (
	"strings"
	"testing"
)

// Benchmark 2026-12-15 #8: the wrong Add to cart went unseen until the overview. The click's result names the item and
// what changed.
func TestClickLine(t *testing.T) {
	for _, c := range []struct {
		name string
		in   Click
		want string
	}{
		{"added", Click{Item: "Sauce Labs Bolt T-Shirt", Was: "Add to cart", Now: "Remove", Counts: []Change{{Name: "shopping cart badge", Now: "1"}}},
			`Click result in "Sauce Labs Bolt T-Shirt": it now reads "Remove" (was "Add to cart"); shopping cart badge appeared: "1".`},
		{"count up", Click{Was: "Add", Now: "Add", Counts: []Change{{Name: "cart count", Was: "1", Now: "2"}}}, `Click result: cart count "1" → "2".`},
		{"removed", Click{Item: "Bike Light", Was: "Remove", Gone: true, Counts: []Change{{Name: "cart badge", Was: "1"}}}, `"Remove" is no longer on the page; cart badge went away (was "1")`},
		{"nothing", Click{Item: "Bike Light", Was: "Add to cart", Now: "Add to cart"}, `The clicked element is in "Bike Light"; its words and the page's counters didn't change.`},
		{"plain link", Click{Was: "About", Now: "About"}, ""},
	} {
		if got := c.in.Line(); c.want == "" && got != "" || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if strings.Contains(ClickBeforeJS(12), "%") || strings.Contains(ClickAfterJS, "%") {
		t.Fatal("no '%' in the click scripts")
	}
	if !strings.HasSuffix(ClickBeforeJS(12), "})(12)") {
		t.Fatal("the before script is called with the element's number")
	}
}
