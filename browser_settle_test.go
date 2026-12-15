package main

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseSettleState(t *testing.T) {
	st, ok := parseSettleState("same:complete|180|0|1")
	if !ok || !st.Same || st.Ready != "complete" || st.QuietMs != 180 || st.Leaving || !st.Route {
		t.Fatalf("parse: %+v %v", st, ok)
	}
	st, ok = parseSettleState("new:interactive|-1|0|0")
	if !ok || st.Same || st.Ready != "interactive" || st.QuietMs != -1 {
		t.Fatalf("parse new: %+v", st)
	}
	if _, ok := parseSettleState("garbage"); ok {
		t.Fatal("garbage parsed")
	}
	st, ok = parseSettleState("same:complete") // an old-style answer still parses, quiet unknown
	if !ok || st.QuietMs != -1 {
		t.Fatalf("old style: %+v", st)
	}
}

func TestSettleDone(t *testing.T) {
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }
	q := func(quiet int) settleState { return settleState{Same: true, Ready: "complete", QuietMs: quiet} }
	cases := []struct {
		name      string
		st        settleState
		el        time.Duration
		load, nav bool
		want      bool
	}{
		{"quiet page ends early, not at 1.2s", q(200), ms(300), false, false, true},
		{"never before settleMin even if quiet", q(400), ms(100), false, false, false},
		{"still changing keeps waiting", q(20), ms(600), false, false, false},
		{"always-changing page stops at the old cap", q(10), ms(1200), false, false, true},
		{"route change gets longer", settleState{Same: true, Ready: "complete", QuietMs: 10, Route: true}, ms(1300), false, false, false},
		{"route change capped", settleState{Same: true, Ready: "complete", QuietMs: 10, Route: true}, ms(2000), false, false, true},
		{"leaving page waits for the next", settleState{Same: true, Ready: "complete", QuietMs: 900, Leaving: true}, ms(1500), false, false, false},
		{"engine loading waits", q(900), ms(1500), true, false, false},
		{"open expects a navigation", q(900), ms(1500), false, true, false},
		{"new doc complete ends", settleState{Ready: "complete", QuietMs: -1}, ms(50), false, false, true},
		{"new doc still loading waits", settleState{Ready: "interactive", QuietMs: -1}, ms(3000), false, false, false},
		{"no observer: old flat wait", q(-1), ms(800), false, false, false},
		{"no observer: ends at cap", q(-1), ms(1200), false, false, true},
	}
	for _, c := range cases {
		if got := settleDone(c.st, c.el, c.load, c.nav); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestProfColorMatchesBrowserJS(t *testing.T) {
	// browser.js: h = (h*31 + codePoint) >>> 0 over the key, PROF_COLORS[h % 8].
	js := func(p string) string {
		var h uint64
		for _, c := range p {
			h = (h*31 + uint64(c)) & 0xffffffff
		}
		return profColors[h%8]
	}
	for _, k := range []string{"work", "personal", "tmp-0a1b2c3d", "Zoë", "a-very-long-profile-name-to-overflow-uint32"} {
		if profColor(k) != js(k) {
			t.Errorf("%s: %s vs %s", k, profColor(k), js(k))
		}
	}
	if agentCursorColor(profMain) != agentCursorDefault {
		t.Error("default profile should use the working-tab blue")
	}
}

func TestCursorJSFormats(t *testing.T) {
	s := fmt.Sprintf(webCursorJS, 7, true, strconvQuote("#10b981"))
	if strings.Contains(s, "%!") || !strings.Contains(s, `(7, true, "#10b981")`) || !strings.Contains(s, "100%{") {
		t.Fatalf("bad format: %s", s[len(s)-80:])
	}
	for _, js := range []string{fmt.Sprintf(settleMarkJS, strconvQuote("1")), fmt.Sprintf(settleStateJS, strconvQuote("1"))} {
		if strings.Contains(js, "%!") {
			t.Fatalf("bad settle js: %s", js)
		}
	}
}
