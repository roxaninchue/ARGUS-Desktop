package main

// Scroll settle (Dec 2026, browser benchmark). A scroll or a swipe returned after a flat 200 ms (a swipe after none),
// so the page read after it never held what an infinite list loads on reaching its end: the agent scrolled again
// and again (61 s and 13 calls for one item in the benchmark). A list loads its next rows when the view nears the
// bottom, after a timer or a fetch, so a scroll that ends near the bottom now waits for the page to change and then
// go quiet, up to scrollLazyCap when nothing comes. A scroll anywhere else keeps the short pause.

import (
	"context"
	"fmt"
	"time"
)

const (
	scrollPause   = 200 * time.Millisecond  // a scroll away from the end: the old wait
	scrollLazyCap = 1500 * time.Millisecond // near the end, nothing changed: the list has no more rows to load
)

// scrollNearEndJS says whether the view is within one and a half screens of the page's bottom.
const scrollNearEndJS = `(() => { const d = document.scrollingElement || document.documentElement || document.body;
 return !!d && scrollY + innerHeight >= d.scrollHeight - innerHeight * 1.5; })()`

// scrollSettleDone: changed says the page changed after the scroll; quiet is how long since its last change.
func scrollSettleDone(elapsed time.Duration, changed bool, quiet time.Duration) bool {
	if changed {
		return quiet >= settleQuiet
	}
	return elapsed >= scrollLazyCap
}

// scrollSettle waits after a scroll that s.mark(tok) was set just before (marked is when).
func (s *webSess) scrollSettle(ctx context.Context, tok string, marked time.Time) {
	var near bool
	if s.conn.eval(ctx, scrollNearEndJS, &near) != nil || !near {
		deskPause(scrollPause)
		return
	}
	start := time.Now()
	js := fmt.Sprintf(settleStateJS, strconvQuote(tok))
	for ctx.Err() == nil {
		var raw string
		if err := s.conn.eval(ctx, js, &raw); err != nil {
			return
		}
		st, ok := parseSettleState(raw)
		if !ok || !st.Same || st.QuietMs < 0 {
			deskPause(scrollPause) // a new document or no observer: nothing to watch
			return
		}
		quiet := time.Duration(st.QuietMs) * time.Millisecond
		changed := quiet+settlePoll < time.Since(marked) // the last change came after the mark
		if scrollSettleDone(time.Since(start), changed, quiet) {
			return
		}
		deskPause(settlePoll)
	}
}
