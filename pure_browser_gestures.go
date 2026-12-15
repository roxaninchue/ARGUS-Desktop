package main

// Unreleased (2026-12-12: "add swipes to browser use and long page reads … only changes reported back to the
// model; if the whole page changes, that's reported"). Two browser tools beside browser_media:
//
//   - browser_swipe {direction, ref, distance}: a finger swipe on the page or on one numbered element (a carousel,
//     a map, a story viewer, a list that pages sideways). It sends pointer and touch events along the path, as a
//     finger would; when nothing scrolled, the nearest box that scrolls on that axis (else the page) is scrolled by
//     the same distance. Then it returns the page as browser_read does. A swipe on an element whose words buy, pay,
//     send or sign in ("slide to pay") asks on the card first, as a click on it would.
//   - browser_watch {seconds, every, full, until}: reads the page every few seconds for a while and returns only what
//     changed since the watch began: lines that appeared and went, each with when. A new address, or a page whose
//     lines are mostly new, is reported whole once ("the page was replaced"), and later changes are against it.
//     With until (2026-12-14: "stop the moment the expected thing happens"), a text or /regex/ the page is
//     waited for: the page is read every watchUntilEvery while waiting, and the watch returns at the first read
//     whose text matches, with the matched text and its line, instead of running out the timer.
//
// Both run through pureBrowserDo (eval and read), so they work on every engine, in the chat's tab in front and in
// a browser task's own tab (browser_tasktabs.go), and tests drive them through pureBrowserHook.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

const (
	pureBSwipeName = "browser_swipe"
	pureBWatchName = "browser_watch"

	watchDefaultSeconds = 20
	watchMaxSeconds     = 120
	watchDefaultEvery   = 2
	watchMaxLinesTick   = 40    // lines of one read's changes in the result; the rest are counted
	watchMaxResult      = 12000 // bytes of changes in the whole result
	watchUntilEvery     = 0.5   // seconds between reads while waiting for until
)

// pureBGesturesOn sends browser_swipe and browser_watch beside the browser tools.
var pureBGesturesOn = true

// watchSleepHook replaces the wait between reads in tests (nil = a timer that Stop ends).
var watchSleepHook func(ctx context.Context, d time.Duration) error

func pureBGestureTools() []llm.Tool {
	if !pureBGesturesOn {
		return nil
	}
	return []llm.Tool{
		pureTool(pureBSwipeName, "Swipe on the browser's page like a finger: up shows what is below, down what is above, left the next item of a carousel or gallery, right the one before. On a numbered element it swipes that element. Returns the page after.",
			map[string]any{
				"direction": map[string]any{"type": "string", "enum": []string{"up", "down", "left", "right"}, "description": "The way the finger moves"},
				"ref":       num("Element number to swipe on (default: the page)"),
				"distance":  map[string]any{"type": "number", "description": "How far, as a share of the element or screen from 0.1 to 1 (default 0.6)"},
			}, "direction"),
		pureTool(pureBWatchName, "Read the browser's page for a while (a live feed, a score, a build log, a page that loads in steps) and return only what changed since the watch began, with when; a page replaced by another is returned whole.",
			map[string]any{
				"seconds": num(fmt.Sprintf("How long to watch (default %d, at most %d)", watchDefaultSeconds, watchMaxSeconds)),
				"every":   num(fmt.Sprintf("Seconds between reads (default %d, 1 to 10)", watchDefaultEvery)),
				"full":    boolSchema("Watch the whole page, not only what is around the screen"),
				"until":   str("Text or /regex/: return as soon as the page shows it"),
			}),
	}
}

// ---------------- swipe ----------------

// browserSwipeJS swipes: %q direction, %d ref (0 = the page), %g distance. It returns a JSON object
// {ok, why, how, moved}: how is "gesture" (the page's own handlers moved something), "scroll" (a box or the page
// was scrolled) or "none".
const browserSwipeJS = `(function(dir, ref, dist){
var el = ref > 0 ? document.querySelector('[data-argus-ref="' + ref + '"]') : null;
if (ref > 0 && !el) return {ok: false, why: 'no element [' + ref + '] on the page now'};
var W = innerWidth, H = innerHeight;
var r = el ? el.getBoundingClientRect() : {left: 0, top: 0, width: W, height: H};
var horiz = dir === 'left' || dir === 'right';
var span = Math.max(20, (horiz ? Math.min(r.width, W) : Math.min(r.height, H)) * dist);
var dx = dir === 'left' ? -span : dir === 'right' ? span : 0, dy = dir === 'up' ? -span : dir === 'down' ? span : 0;
var cx = Math.min(Math.max(r.left + r.width / 2, 1), W - 1), cy = Math.min(Math.max(r.top + r.height / 2, 1), H - 1);
function cl(v, hi) { return Math.min(Math.max(v, 1), hi - 1); }
var x0 = cl(cx - dx / 2, W), y0 = cl(cy - dy / 2, H);
dx = cl(x0 + dx, W) - x0; dy = cl(y0 + dy, H) - y0; // the whole path on the screen
var target = el || (document.elementFromPoint && document.elementFromPoint(x0, y0)) || document.body;
function scrolls(n) {
  if (!n || n === document.body || n === document.documentElement) return false;
  var s = getComputedStyle(n), o = horiz ? s.overflowX : s.overflowY;
  return (o === 'auto' || o === 'scroll') && (horiz ? n.scrollWidth > n.clientWidth + 1 : n.scrollHeight > n.clientHeight + 1);
}
var box = null;
for (var n = target; n; n = n.parentElement) { if (scrolls(n)) { box = n; break; } }
function pos() {
  var p = [scrollX, scrollY];
  for (var n = target; n; n = n.parentElement) p.push(n.scrollLeft, n.scrollTop);
  return p.join(',');
}
var watched = el || target.parentElement || target;
function html() { return watched.innerHTML; }
var before = pos(), beforeHTML = html();
var steps = 8, id = 41;
function pe(type, x, y) {
  try { target.dispatchEvent(new PointerEvent(type, {bubbles: true, cancelable: true, composed: true, pointerId: id, pointerType: 'touch', isPrimary: true, clientX: x, clientY: y, buttons: type === 'pointerup' ? 0 : 1})); } catch (e) {}
}
function te(type, x, y) {
  if (typeof Touch !== 'function' || typeof TouchEvent !== 'function') return;
  try {
    var t = new Touch({identifier: id, target: target, clientX: x, clientY: y, pageX: x + scrollX, pageY: y + scrollY});
    target.dispatchEvent(new TouchEvent(type, {bubbles: true, cancelable: true, composed: true, touches: type === 'touchend' ? [] : [t], targetTouches: type === 'touchend' ? [] : [t], changedTouches: [t]}));
  } catch (e) {}
}
function me(type, x, y) {
  try { target.dispatchEvent(new MouseEvent(type, {bubbles: true, cancelable: true, clientX: x, clientY: y, buttons: type === 'mouseup' ? 0 : 1})); } catch (e) {}
}
pe('pointerdown', x0, y0); te('touchstart', x0, y0); me('mousedown', x0, y0);
for (var i = 1; i <= steps; i++) {
  var x = x0 + dx * i / steps, y = y0 + dy * i / steps;
  pe('pointermove', x, y); te('touchmove', x, y); me('mousemove', x, y);
}
pe('pointerup', x0 + dx, y0 + dy); te('touchend', x0 + dx, y0 + dy); me('mouseup', x0 + dx, y0 + dy);
if (pos() !== before || html() !== beforeHTML) return {ok: true, how: 'gesture', moved: true};
var sx = -dx, sy = -dy;
if (box) { box.scrollBy({left: sx, top: sy, behavior: 'instant'}); }
else { window.scrollBy({left: sx, top: sy, behavior: 'instant'}); }
var moved = pos() !== before;
return {ok: true, how: moved ? 'scroll' : 'none', moved: moved, box: !!box};
})(%q, %d, %g)`

type swipeResult struct {
	OK    bool   `json:"ok"`
	Why   string `json:"why"`
	How   string `json:"how"`
	Moved bool   `json:"moved"`
	Box   bool   `json:"box"`
}

// swipeArgs reads {direction, ref, distance}, with other agents' words for them (dir, "swipe left", amount).
func swipeArgs(m map[string]any) (dir string, ref int, dist float64, bad string) {
	dir = strings.ToLower(strings.TrimSpace(firstStr(m, []string{"direction", "dir", "to", "way", "action"})))
	dir = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(dir, "swipe"), "_"))
	switch dir {
	case "up", "down", "left", "right":
	case "u":
		dir = "up"
	case "d":
		dir = "down"
	case "l", "next":
		dir = "left"
	case "r", "prev", "previous", "back":
		dir = "right"
	default:
		return "", 0, 0, "the call had no direction. " + pureBSwipeName + " takes {\"direction\": \"up\" | \"down\" | \"left\" | \"right\"}."
	}
	if v, ok := firstVal(m, bRefKeys); ok {
		ref = browserRefOf(v)
	}
	dist = 0.6
	if v, ok := firstVal(m, []string{"distance", "amount", "fraction", "length"}); ok {
		if f, ok := v.(float64); ok && f > 0 {
			dist = f
			if dist > 1 && dist <= 100 { // a percentage
				dist /= 100
			}
		}
	}
	if dist < 0.1 {
		dist = 0.1
	}
	if dist > 1 {
		dist = 1
	}
	return dir, ref, dist, ""
}

func (a *App) pureSwipeRun(ctx context.Context, m map[string]any) string {
	const not = "Not swiped:"
	dir, ref, dist, bad := swipeArgs(m)
	if bad != "" {
		return not + " " + bad
	}
	if ref > 0 {
		el, err := browserInspect(ctx, ref)
		if err != nil {
			if ctx.Err() != nil {
				return not + " the turn was stopped."
			}
			return not + " the browser didn't answer: " + pureBrowserErr(err.Error())
		}
		if !el.Found {
			return fmt.Sprintf("%s no element [%d] on the page now (%s). %s numbers the page's elements.", not, ref, browserShortURL(el.Page), pureBReadName)
		}
		if why := browserRisk(el, false); why != "" { // "slide to pay": as a click on it
			if h := a.pureBrowserAsk(ctx, not, pureBClickName, el, "", false, why); h != "" {
				return h
			}
		}
	}
	out := a.pureBrowserDo(ctx, map[string]any{"action": "eval", "script": fmt.Sprintf(browserSwipeJS, dir, ref, dist)})
	if strings.HasPrefix(out, "Stopped: ") || ctx.Err() != nil {
		return not + " the turn was stopped."
	}
	if strings.HasPrefix(out, "Error: ") {
		return not + " " + strings.TrimPrefix(out, "Error: ")
	}
	var r swipeResult
	if i := strings.Index(out, "eval → "); i >= 0 {
		_ = json.Unmarshal([]byte(strings.TrimSpace(out[i+len("eval → "):])), &r)
	}
	if !r.OK {
		why := firstNonEmpty(r.Why, "the page didn't answer the swipe")
		return not + " " + why + "."
	}
	on := "the page"
	if ref > 0 {
		on = fmt.Sprintf("[%d]", ref)
	}
	var did string
	switch r.How {
	case "gesture":
		did = fmt.Sprintf("Swiped %s on %s; the page moved.", dir, on)
	case "scroll":
		did = fmt.Sprintf("Swiped %s on %s; it scrolled.", dir, on)
	default:
		did = fmt.Sprintf("Swiped %s on %s; nothing moved (already at the end, or it doesn't move that way).", dir, on)
	}
	page := pureBrowserFacts(a.pureBrowserDo(ctx, map[string]any{"action": "read", "after": "swipe"}))
	if strings.HasPrefix(page, "Error: ") || strings.HasPrefix(page, "Stopped: ") {
		return did + " The page after it couldn't be read: " + strings.TrimPrefix(strings.TrimPrefix(page, "Error: "), "Stopped: ")
	}
	return did + "\n" + a.pureBrowserShown(ctx, page)
}

// ---------------- watch ----------------

var (
	watchOKPrefix = regexp.MustCompile(`^OK \([0-9.]+s\) · `)
	refMark       = regexp.MustCompile(`\[\d+\]`)
	spaceRuns     = regexp.MustCompile(`\s+`)
	moreOffRx     = regexp.MustCompile(`^\(\+\d+ more off screen`)
)

func stripOKPrefix(s string) string { return watchOKPrefix.ReplaceAllString(s, "") }

// watchPage is one read: the page's address and its lines as compared (element numbers left out, spaces folded).
type watchPage struct {
	url   string
	lines []string // as shown
	keys  []string // as compared
}

func readWatchPage(out string) watchPage {
	out = stripOKPrefix(out)
	var p watchPage
	if mm := pagePrefix.FindStringSubmatch(out); mm != nil {
		p.url = mm[1]
	}
	for _, l := range strings.Split(out, "\n") {
		l = strings.TrimRight(l, " \t\r")
		if strings.TrimSpace(l) == "" {
			continue
		}
		k := strings.TrimSpace(spaceRuns.ReplaceAllString(refMark.ReplaceAllString(l, "[]"), " "))
		if moreOffRx.MatchString(k) {
			k = "(+N more off screen)" // the count moves as the page scrolls; not a change of the page
		}
		p.lines = append(p.lines, l)
		p.keys = append(p.keys, k)
	}
	return p
}

// watchDiff is what appeared in cur and what went from prev, as multisets of lines in cur's and prev's order.
func watchDiff(prev, cur watchPage) (added, removed []string) {
	have := map[string]int{}
	for _, k := range prev.keys {
		have[k]++
	}
	for i, k := range cur.keys {
		if have[k] > 0 {
			have[k]--
			continue
		}
		added = append(added, cur.lines[i])
	}
	now := map[string]int{}
	for _, k := range cur.keys {
		now[k]++
	}
	for i, k := range prev.keys {
		if now[k] > 0 {
			now[k]--
			continue
		}
		removed = append(removed, prev.lines[i])
	}
	return added, removed
}

// watchReplaced says the page is another one: a new address (not only its #fragment), or fewer than 30% of the
// lines of the larger read kept.
func watchReplaced(prev, cur watchPage) bool {
	if strip := func(u string) string { return strings.SplitN(u, "#", 2)[0] }; prev.url != "" && cur.url != "" && strip(prev.url) != strip(cur.url) {
		return true
	}
	body := func(p watchPage) watchPage { // the page's own lines: its "Page: title · address" line is the same page
		var o watchPage
		for i, k := range p.keys {
			if strings.HasPrefix(k, "Page: ") {
				continue
			}
			o.lines, o.keys = append(o.lines, p.lines[i]), append(o.keys, k)
		}
		return o
	}
	pb, cb := body(prev), body(cur)
	n := max(len(pb.keys), len(cb.keys))
	if n < 4 {
		return false
	}
	added, _ := watchDiff(pb, cb)
	kept := len(cb.keys) - len(added)
	return float64(kept) < 0.3*float64(n)
}

func watchNum(m map[string]any, keys []string, def, lo, hi float64) float64 {
	v, ok := firstVal(m, keys)
	if !ok {
		return def
	}
	f, ok := v.(float64)
	if !ok {
		if s, isS := v.(string); isS {
			var g float64
			if _, err := fmt.Sscanf(strings.TrimSpace(s), "%g", &g); err == nil {
				f, ok = g, true
			}
		}
	}
	if !ok || f <= 0 {
		return def
	}
	return min(max(f, lo), hi)
}

func watchSleep(ctx context.Context, d time.Duration) error {
	if watchSleepHook != nil {
		return watchSleepHook(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// watchUntil is what browser_watch's until waits for: a regular expression, or plain text matched case-insensitively.
type watchUntil struct {
	re   *regexp.Regexp
	text string // as the call gave it
}

// watchUntilKeys are other agents' names for until.
var watchUntilKeys = []string{"until", "wait_for", "waitFor", "wait_until", "waitUntil", "pattern", "match", "expect", "contains", "text"}

// parseWatchUntil reads until: "/…/" or "/…/i" is a regular expression (regex=true makes any value one), anything
// else is plain text found case-insensitively. nil when none was given; an error for a bad expression.
func parseWatchUntil(m map[string]any) (*watchUntil, error) {
	raw := firstStr(m, watchUntilKeys)
	if raw == "" {
		return nil, nil
	}
	pat, flags := "", "(?i)"
	isRe, _ := anyBool(m["regex"])
	if len(raw) >= 3 && raw[0] == '/' {
		if j := strings.LastIndex(raw, "/"); j > 0 && strings.Trim(raw[j+1:], "imsu") == "" {
			pat, isRe = raw[1:j], true
			flags = ""
			if f := strings.ReplaceAll(raw[j+1:], "u", ""); f != "" {
				flags = "(?" + f + ")"
			}
		}
	}
	if !isRe {
		pat = regexp.QuoteMeta(raw)
	} else if pat == "" {
		pat = raw
	}
	re, err := regexp.Compile(flags + pat)
	if err != nil {
		return nil, fmt.Errorf("until isn't a regular expression Go reads (%v)", err)
	}
	return &watchUntil{re: re, text: raw}, nil
}

// find is the first match in a read and the line it is on (element numbers left in, as the page reads).
func (u *watchUntil) find(p watchPage) (match, line string, ok bool) {
	for _, l := range p.lines {
		if strings.HasPrefix(strings.TrimSpace(l), "Page: ") {
			continue // the title line: a match there is the page's name, still a match, checked last
		}
		if mm := u.re.FindString(l); mm != "" {
			return mm, l, true
		}
	}
	for _, l := range p.lines {
		if mm := u.re.FindString(l); mm != "" {
			return mm, l, true
		}
	}
	return "", "", false
}

func (a *App) pureWatchRun(ctx context.Context, m map[string]any) string {
	const not = "Not watched:"
	secs := watchNum(m, []string{"seconds", "duration", "for", "time", "secs", "duration_seconds", "timeout"}, watchDefaultSeconds, 2, watchMaxSeconds)
	every := watchNum(m, []string{"every", "interval", "poll", "every_seconds"}, watchDefaultEvery, 1, 10)
	every = min(every, secs)
	until, uerr := parseWatchUntil(m)
	if uerr != nil {
		return not + " " + uerr.Error() + "."
	}
	if until != nil {
		every = watchUntilEvery // waiting for something: read often, so the watch ends the moment it shows
	}
	full, _ := anyBool(m["full"])
	read := func() string {
		args := map[string]any{"action": "read"}
		if full {
			args["full"] = true
		}
		return pureBrowserFacts(a.pureBrowserDo(ctx, args))
	}
	first := read()
	if strings.HasPrefix(first, "Stopped: ") || ctx.Err() != nil {
		return not + " the turn was stopped."
	}
	if strings.HasPrefix(first, "Error: ") {
		return not + " " + strings.TrimPrefix(first, "Error: ")
	}
	base := readWatchPage(first)
	where0 := browserShortURL(base.url)
	if where0 == "" {
		where0 = "the page"
	}
	if until != nil {
		if mt, line, ok := until.find(base); ok {
			return fmt.Sprintf("Found %q on %s at once (it was already on the page): %s", mt, where0, strings.TrimSpace(line))
		}
	}
	reads := int(secs / every)
	var hit string
	var b strings.Builder
	changes, replaced, done := 0, 0, 0
	stopped, failed := false, ""
	for i := 1; i <= reads; i++ {
		if err := watchSleep(ctx, time.Duration(every*float64(time.Second))); err != nil {
			stopped = true
			break
		}
		out := read()
		if strings.HasPrefix(out, "Stopped: ") || ctx.Err() != nil {
			stopped = true
			break
		}
		if strings.HasPrefix(out, "Error: ") {
			failed = strings.TrimPrefix(out, "Error: ")
			break
		}
		done++
		cur := readWatchPage(out)
		at := fmt.Sprintf("+%gs", float64(i)*every)
		if until != nil {
			if mt, line, ok := until.find(cur); ok {
				hit = fmt.Sprintf("Found %q on %s after %gs: %s", mt, where0, float64(i)*every, strings.TrimSpace(line))
				if cur.url != "" && base.url != "" && strings.SplitN(cur.url, "#", 2)[0] != strings.SplitN(base.url, "#", 2)[0] {
					hit += " (the page is now " + browserShortURL(cur.url) + ")"
				}
				break
			}
		}
		if b.Len() > watchMaxResult {
			base = cur
			continue
		}
		if watchReplaced(base, cur) {
			replaced++
			changes++
			fmt.Fprintf(&b, "%s: the page was replaced", at)
			if cur.url != "" && cur.url != base.url {
				fmt.Fprintf(&b, " (now %s)", browserShortURL(cur.url))
			}
			b.WriteString(":\n" + strings.Join(cur.lines, "\n") + "\n")
			base = cur
			continue
		}
		added, removed := watchDiff(base, cur)
		if len(added)+len(removed) == 0 {
			continue
		}
		changes++
		fmt.Fprintf(&b, "%s:\n", at)
		shown := 0
		for _, l := range added {
			if shown < watchMaxLinesTick {
				b.WriteString("+ " + l + "\n")
			}
			shown++
		}
		for _, l := range removed {
			if shown < watchMaxLinesTick {
				b.WriteString("- " + l + "\n")
			}
			shown++
		}
		if shown > watchMaxLinesTick {
			fmt.Fprintf(&b, "(%d more changed lines)\n", shown-watchMaxLinesTick)
		}
		base = cur
	}
	where := where0
	var head string
	switch {
	case hit != "":
		head = hit + "."
		if changes > 0 {
			head += fmt.Sprintf(" Before it: %d change(s); + appeared, - went, against the read before.", changes)
		}
	case until != nil && !stopped && failed == "":
		head = fmt.Sprintf("Watched %s for %gs (%d reads): %q didn't show.", where, float64(done)*every, done+1, until.text)
		if changes > 0 {
			head += fmt.Sprintf(" %d change(s); + appeared, - went, against the read before.", changes)
		}
	case changes == 0:
		head = fmt.Sprintf("Watched %s for %gs (%d reads): nothing changed.", where, float64(done)*every, done+1)
	default:
		head = fmt.Sprintf("Watched %s for %gs (%d reads): %d change(s)", where, float64(done)*every, done+1, changes)
		if replaced > 0 {
			head += fmt.Sprintf(", %d of them a new page", replaced)
		}
		head += ". + appeared, - went, against the read before; element numbers are the latest."
	}
	if b.Len() > watchMaxResult {
		head += " Changes after the first " + fmt.Sprint(watchMaxResult/1000) + " KB are left out; " + pureBReadName + " returns the page now."
	}
	if stopped {
		head += " The turn was stopped before the end."
	}
	if failed != "" {
		head += " The browser stopped answering: " + pureBrowserErr(failed)
	}
	if b.Len() == 0 {
		return head
	}
	return head + "\n" + strings.TrimRight(b.String(), "\n")
}
