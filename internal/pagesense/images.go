// Package pagesense holds the page scripts and the result lines that let the browser tools say what a page
// really shows: pictures that didn't load or are all the same picture (images.go), and what a click changed
// (click.go). They came from the 2026-12-15 browser benchmark: on a store page that showed one dog photo for every
// product the agent said "all product listings are fully rendered", and a wrong Add to cart went unseen until the
// checkout overview.
package pagesense

import (
	"fmt"
	"strings"
)

// ImagesJS defines imgSurvey() for the page read (desk_cdp.go's webSnapshotJS, which pastes it after its clean()
// and needs ALL in scope). It looks at the pictures on screen (all of them with ALL) that are at least 40 px each
// way, so icons and spacers don't count, and returns Images. No '%' in it: webSnapshotJS is a format string.
const ImagesJS = ` const imgSurvey = () => { const out = { n: 0, broken: 0, same: 0, src: "", bad: [] }; const by = new Map();
   for (const im of document.images) { const r = im.getBoundingClientRect(); if (r.width < 40 || r.height < 40) continue;
     if (!ALL && !(r.bottom > -innerHeight * 0.25 && r.top < innerHeight * 1.25)) continue;
     const s = getComputedStyle(im); if (s.visibility === "hidden" || s.display === "none") continue;
     out.n++; const src = im.currentSrc || im.src || "";
     if (!src || (im.complete && im.naturalWidth === 0)) { out.broken++; if (out.bad.length < 3) out.bad.push(clean(im.alt || src.split("/").pop()).slice(0, 40)); continue; }
     by.set(src, (by.get(src) || 0) + 1); }
   for (const [src, c] of by) if (c > out.same) { out.same = c; out.src = src; }
   out.src = out.src.split("#")[0].split("?")[0].split("/").pop().slice(0, 60);
   return out; };
`

// Images is what imgSurvey found.
type Images struct {
	N      int      `json:"n"`      // pictures on screen
	Broken int      `json:"broken"` // of them, ones that didn't load
	Same   int      `json:"same"`   // the most pictures that share one source
	Src    string   `json:"src"`    // that source's file name
	Bad    []string `json:"bad"`    // up to three broken ones, by alt text or file name
}

// Repeated is true when one picture stands in for many: at least three, and at least half of the ones that loaded.
func (i Images) Repeated() bool {
	loaded := i.N - i.Broken
	return i.Same >= 3 && i.Same*2 >= loaded
}

// Line is the page read's line about its pictures: "" when nothing is off.
func (i Images) Line() string {
	var parts []string
	if i.Repeated() {
		src := ""
		if i.Src != "" {
			src = " (" + i.Src + ")"
		}
		parts = append(parts, fmt.Sprintf("%d of %d are the same picture%s", i.Same, i.N, src))
	}
	if i.Broken > 0 {
		what := ""
		if len(i.Bad) > 0 {
			what = ": " + strings.Join(i.Bad, ", ")
		}
		parts = append(parts, fmt.Sprintf("%d didn't load%s", i.Broken, what))
	}
	if len(parts) == 0 {
		return ""
	}
	return "Images on screen: " + strings.Join(parts, "; ") + "."
}
