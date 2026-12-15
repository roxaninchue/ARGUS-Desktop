package main

// Event-driven settle (Dec 2026, browser speed). After a click, a typed Enter or a key, the browser tools waited for a
// new document, and when none came they waited a flat 1.2 s and then slept another 180-250 ms: about 1.4 s on every
// click that changed the page in place (a menu, a tab, a filter), which is most clicks. Now the mark also watches the
// page: a MutationObserver stamps the last DOM change, and pagehide/beforeunload say a navigation is on its way. The
// wait ends as soon as the page has been quiet for settleQuiet (after at least settleMin, so a navigation that starts
// a moment after the click is still caught), or when a new document has finished loading. A page that keeps changing
// (an animation, a ticker) still ends at settleSameCap, the old flat wait; a same-document route change (a single-page
// app) gets up to settleRouteCap to draw. A page that is leaving waits for its successor as a navigation always did.

import (
	"strconv"
	"strings"
	"time"
)

const (
	settleMin      = 250 * time.Millisecond  // never end before this: a navigation may start a moment after the click
	settleQuiet    = 150 * time.Millisecond  // no DOM change for this long = the page has settled
	settleSameCap  = 1200 * time.Millisecond // the old flat wait, now only for a page that keeps changing
	settleRouteCap = 2000 * time.Millisecond // a same-document route change (pushState) may fetch before drawing
	settlePoll     = 50 * time.Millisecond
	settleTail     = 40 * time.Millisecond // was 180-250 ms after every action
)

// settleMarkJS tags the document with tok and starts watching it. %s is the quoted token. Safe to run twice.
const settleMarkJS = `(function(t){try{window.__argusDoc=t;window.__argusLeaving=false;var n=function(){return (window.performance&&performance.now)?performance.now():Date.now()};window.__argusMut=n();window.__argusHref=location.href;` +
	`if(!window.__argusObs&&window.MutationObserver){window.__argusObs=new MutationObserver(function(ms){for(var i=0;i<ms.length;i++){var m=ms[i],a=m.addedNodes,d=m.removedNodes;if(m.target&&m.target.id==='__argus_cursor')continue;if(a.length+d.length===1&&((a[0]||d[0]).id==='__argus_cursor'))continue;window.__argusMut=n();return}});var r=document.documentElement||document;window.__argusObs.observe(r,{subtree:true,childList:true,attributes:true,characterData:true})}` +
	`if(!window.__argusLeaveHook){window.__argusLeaveHook=1;var l=function(){window.__argusLeaving=true};window.addEventListener('pagehide',l,true);window.addEventListener('beforeunload',l,true)}}catch(e){}})(%s)`

// settleStateJS reports "same|new:readyState|quietMs|leaving|routeChanged". %s is the quoted token.
const settleStateJS = `(function(t){var n=(window.performance&&performance.now)?performance.now():Date.now();var s=window.__argusDoc===t;` +
	`var q=s&&typeof window.__argusMut==='number'?Math.max(0,Math.round(n-window.__argusMut)):-1;` +
	`return (s?'same:':'new:')+document.readyState+'|'+q+'|'+(window.__argusLeaving?1:0)+'|'+(s&&window.__argusHref&&window.__argusHref!==location.href?1:0)})(%s)`

type settleState struct {
	Same    bool
	Ready   string
	QuietMs int // -1 when unknown (an old page without the observer, or a new document)
	Leaving bool
	Route   bool
}

func parseSettleState(s string) (settleState, bool) {
	var st settleState
	head, rest, ok := strings.Cut(s, ":")
	if !ok || (head != "same" && head != "new") {
		return st, false
	}
	st.Same = head == "same"
	f := strings.Split(rest, "|")
	st.Ready = f[0]
	st.QuietMs = -1
	if len(f) > 1 {
		if v, err := strconv.Atoi(f[1]); err == nil {
			st.QuietMs = v
		}
	}
	st.Leaving = len(f) > 2 && f[2] == "1"
	st.Route = len(f) > 3 && f[3] == "1"
	return st, true
}

// settleDone says whether to stop waiting. loading is the engine's own "a navigation is in progress" when it has one
// (the native webview); expectNav means the action was a navigation (open), so a page still blank isn't settled.
func settleDone(st settleState, elapsed time.Duration, loading, expectNav bool) bool {
	if !st.Same {
		return st.Ready == "complete" && !loading
	}
	if loading || st.Leaving || expectNav {
		return false // a navigation is on its way: wait for the new document (up to the caller's maxWait)
	}
	if elapsed < settleMin {
		return false
	}
	limit := settleSameCap
	if st.Route {
		limit = settleRouteCap
	}
	if elapsed >= limit {
		return true
	}
	if st.QuietMs < 0 { // no observer on this page: keep the old flat wait
		return false
	}
	return time.Duration(st.QuietMs)*time.Millisecond >= settleQuiet
}
