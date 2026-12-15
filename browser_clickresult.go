package main

// What a click changed (benchmark 2026-12-15 #8, internal/pagesense): both browser engines note the clicked element's
// words, its item and the page's counters just before a click, and add one line to the result once the page has
// settled: "Click result in "Bike Light": it now reads "Remove" (was "Add to cart"); shopping cart badge appeared:
// "1"." A click that loaded another page adds nothing (the page itself is the result).

import (
	"context"

	"github.com/lacksonkapapahue/argus-desktop/internal/pagesense"
)

// clickNoteBefore notes the page before a click on ref. A page that refuses the script just gets no line.
func clickNoteBefore(ctx context.Context, ev pageEval, ref int) {
	var ok bool
	_ = ev(ctx, pagesense.ClickBeforeJS(ref), &ok)
}

// clickNoteAfter is the click's line ("" when the click loaded another document or nothing is known).
func clickNoteAfter(ctx context.Context, ev pageEval) string {
	var c *pagesense.Click
	if err := ev(ctx, pagesense.ClickAfterJS, &c); err != nil || c == nil {
		return ""
	}
	return c.Line()
}
