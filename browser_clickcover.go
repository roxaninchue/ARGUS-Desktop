package main

// Clicks under a cover (Dec 2026). browser_click sometimes landed on what covered its target (a cookie banner, a
// modal's backdrop, a sticky sign-up bar): on the Chromium engine the click is a real mouse click at the target's
// point, so the cover took it, and a backdrop that closes on a click closed instead of the target being clicked.
// Now, before clicking, the browser checks what is on top at the target's point (elementFromPoint at the point the
// click uses and at the target's centre). When something else is there:
//
//   - the cover is named (a dialog, a cookie banner, an overlay, with its label or first words);
//   - the click waits for it to settle (an opening animation, a banner that slides away by itself), checking again
//     every webCoverPoll for up to webCoverWait;
//   - still there, the usual pop-up handling runs (browser_popups.go: a close control or Escape, never Accept);
//   - then the click is made. If the target is still covered, it is clicked directly on the element (DOM events on
//     it, not a click at a point on the screen), so the cover is never what gets the click.
//
// The result says so: `Clicked [5] (covered by a cookie banner "We use cookies…", retrying; it cleared after 0.6s)`.

import (
	"context"
	"fmt"
	"time"
)

// webCoverJS says whether element %d is covered at the point a click would use, and by what. It scrolls the element
// into view the way the click does. No '%' in it besides the one argument.
const webCoverJS = `((n) => {
 const el = document.querySelector('[data-argus-ref="' + n + '"]');
 if (!el) return { OK: false, Why: "no element " + n + " on this page now: read the page again" };
 el.scrollIntoView({ block: "center", inline: "center" });
 const r = el.getBoundingClientRect();
 if (r.width < 1 || r.height < 1) return { OK: false, Why: "element " + n + " is hidden" };
 const x = r.left + Math.min(r.width / 2, 40), y = r.top + r.height / 2;
 const pts = [[x, y], [r.left + r.width / 2, r.top + r.height / 2]];
 const ours = t => t === el || el.contains(t) || t.contains(el) || ((t.closest && t.closest("label")) || {}).control === el;
 let top = null;
 for (const [px, py] of pts) {
   if (px < 0 || py < 0 || px >= innerWidth || py >= innerHeight) continue;
   const t = document.elementFromPoint(px, py);
   if (!t) continue;
   if (ours(t)) return { OK: true, X: x, Y: y, Covered: false };
   top = top || t;
 }
 if (!top) return { OK: true, X: x, Y: y, Covered: false };
 const clean = s => String(s || "").replace(/\s+/g, " ").trim();
 const idc = e => (e.id || "") + " " + (typeof e.className === "string" ? e.className : "");
 const dialog = e => e.tagName === "DIALOG" || /^(dialog|alertdialog)$/i.test(e.getAttribute("role") || "") || e.getAttribute("aria-modal") === "true";
 const coverish = e => /(overlay|backdrop|modal|dialog|popup|interstitial|newsletter|cookie|consent|gdpr|cmp|onetrust|cookiebot|didomi|usercentrics)/i.test(idc(e));
 // The cover is the outermost dialog or fixed/sticky layer over the point that doesn't hold the target; failing that, a box named like an overlay.
 // Anything else on top (a custom checkbox's styled box over its input, a sibling in the flow) isn't a cover: the
 // click goes on as before.
 let layer = null;
 for (let p = top; p && p.nodeType === 1 && p !== document.body && p !== document.documentElement; p = p.parentElement) {
   const pos = getComputedStyle(p).position;
   if ((dialog(p) || pos === "fixed" || pos === "sticky") && !p.contains(el)) layer = p;
 }
 if (!layer) for (let p = top; p && p.nodeType === 1 && p !== document.body && p !== document.documentElement; p = p.parentElement) if (coverish(p) && !p.contains(el)) layer = p;
 if (!layer) return { OK: true, X: x, Y: y, Covered: false };
 const words = clean(layer.getAttribute("aria-label") || layer.innerText || layer.textContent);
 let kind = "an overlay";
 if (/\b(cookies?|consent|gdpr|ccpa|your privacy)\b/i.test(words) || /(cookie|consent|gdpr|cmp|onetrust|cookiebot|didomi|usercentrics)/i.test(idc(layer))) kind = "a cookie banner";
 else if (dialog(layer) || /(modal|dialog)/i.test(idc(layer))) kind = "a dialog";
 const label = words.length > 50 ? words.slice(0, 50) + "…" : words;
 return { OK: true, X: x, Y: y, Covered: true, Cover: kind + (label ? " \"" + label + "\"" : "") };
})(%d)`

// clickCover is what webCoverJS found.
type clickCover struct {
	OK      bool
	Why     string
	X, Y    float64
	Covered bool
	Cover   string
}

// webCoverPoll and webCoverWait: how often, and how long, a click waits for a cover to settle or go.
const (
	webCoverPoll = 300 * time.Millisecond
	webCoverWait = 2400 * time.Millisecond
)

// webCoverSleep waits between checks (tests replace it; deskPause is often stubbed out where this must really wait).
var webCoverSleep = time.Sleep

// webCoverCheck reads whether element ref is covered. ok=false: the page didn't say (the click goes on as before).
func webCoverCheck(ctx context.Context, ev pageEval, ref int) (clickCover, bool) {
	var c clickCover
	if ev == nil || ev(ctx, fmt.Sprintf(webCoverJS, ref), &c) != nil || !c.OK {
		return clickCover{}, false
	}
	return c, true
}

// webClickClear gets element ref's point free of covers before a click: it waits for a cover to settle, then lets
// the pop-up handling close it the polite way (browser_popups.go). It returns the note for the result ("" when the
// target was never covered) and whether the target is still covered (then the click goes to the element itself,
// not to a point on the screen).
func webClickClear(ctx context.Context, ev pageEval, ref int) (note string, stillCovered bool) {
	c, ok := webCoverCheck(ctx, ev, ref)
	if !ok || !c.Covered {
		return "", false
	}
	cover := c.Cover
	note = "covered by " + cover + ", retrying"
	waited := time.Duration(0)
	for waited < webCoverWait && ctx.Err() == nil {
		webCoverSleep(webCoverPoll)
		waited += webCoverPoll
		if c, ok = webCoverCheck(ctx, ev, ref); !ok || !c.Covered {
			return note + fmt.Sprintf("; it cleared after %.1fs", waited.Seconds()), false
		}
	}
	if ctx.Err() != nil {
		return note, true
	}
	if pop := webDismissPopups(ctx, ev); pop != "" {
		note += "; " + pop
		if c, ok = webCoverCheck(ctx, ev, ref); !ok || !c.Covered {
			return note, false
		}
	}
	return note + fmt.Sprintf("; still covered after %.1fs, so [%d] was clicked on the element itself and %s was left as it was", waited.Seconds(), ref, c.Cover), true
}
