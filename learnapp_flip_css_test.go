package main

import (
	"os"
	"testing"
)

// A flipped flashcard shows only its answer: the side facing away is made invisible as well as backface-hidden,
// since WebView2 and WebKitGTK painted the question through, mirrored, on the answer side.
func TestFlashcardHidesTheOtherSide(t *testing.T) {
	b, err := os.ReadFile("frontend/dist/learnapp.css")
	if err != nil {
		t.Fatal(err)
	}
	css := string(b)
	for _, sel := range []string{
		".lx-card.flipped .lx-front",
		`.lx-card[class*="fly-"] .lx-front`,
		`.lx-card:not(.flipped):not([class*="fly-"]) .lx-backface`,
		".lx-mini:hover .lx-mini-f",
		".lx-mini:not(:hover) .lx-mini-b",
	} {
		if v := cssEffective(css, sel, "visibility"); v != "hidden" {
			t.Errorf("%s: visibility %q, want hidden", sel, v)
		}
	}
	if v := cssEffective(css, ".lx-face", "transition"); v != "visibility 0s .25s" {
		t.Errorf(".lx-face transition %q: the side should switch halfway through the flip", v)
	}
}
