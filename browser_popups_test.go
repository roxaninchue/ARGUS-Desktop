package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The pop-ups each fixture page reports (ci/popups.test.js writes them from ci/fixtures/popups/*.html with the
// page script itself).
func popFixture(t *testing.T, name string) popPage {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("ci", "fixtures", "popups", name+".find.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p popPage
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	if len(p.Pops) == 0 {
		t.Fatalf("%s: no pop-ups in the fixture", name)
	}
	return p
}

func ctrlOf(p popFound, j int) popCtrl {
	for _, c := range p.Ctrls {
		if c.J == j {
			return c
		}
	}
	return popCtrl{}
}

func TestPopPlanFixtures(t *testing.T) {
	// × closes the cookie banner, though "Accept all cookies" is the biggest button.
	p := popFixture(t, "cookie-close").Pops[0]
	st := popPlan(p)
	if st.How != "click" || ctrlOf(p, st.J).Text != "×" || st.Label != "Close" {
		t.Fatalf("cookie-close: %+v", st)
	}
	// Accept is the only button: never clicked, Escape first.
	p = popFixture(t, "cookie-accept-only").Pops[0]
	if st := popPlan(p); st.How != "escape" {
		t.Fatalf("cookie-accept-only: %+v", st)
	}
	if a := popOnlyAccept(p); a != "Accept all" {
		t.Fatalf("only accept: %q", a)
	}
	// The newsletter modal: "No thanks", never "Subscribe".
	p = popFixture(t, "newsletter-modal").Pops[0]
	if st := popPlan(p); st.How != "click" || st.Label != "No thanks" {
		t.Fatalf("newsletter: %+v", st)
	}
	// The ad pop-up is not a dialog to close.
	p = popFixture(t, "ad-iframe").Pops[0]
	if !p.Ad || popPlan(p).How != "skip" {
		t.Fatalf("ad: %+v", popPlan(p))
	}
	// Terms that close only with "I agree".
	p = popFixture(t, "agree-only-dialog").Pops[0]
	if st := popPlan(p); st.How != "escape" || popOnlyAccept(p) != "I agree" {
		t.Fatalf("agree-only: %+v", st)
	}
}

func TestPopRankNeverAccepts(t *testing.T) {
	never := []string{"Accept all", "Accept all cookies", "I agree", "Agree and close", "Close and accept", "Allow all", "Allow cookies",
		"Got it", "OK", "Okay", "Continue", "Yes, I'm in", "Subscribe", "Sign up", "Consent", "Accept & continue", "AGREE"}
	for _, w := range never {
		for _, c := range []popCtrl{{Tag: "button", Text: w}, {Tag: "a", Label: w}, {Tag: "button", Title: w}} {
			if r := popRank(c, true); r >= 0 {
				t.Errorf("%q ranks %d; it must never be pressed", w, r)
			}
		}
	}
	if popRank(popCtrl{Tag: "button", Cls: "btn accept-all"}, true) >= 0 {
		t.Error("an unlabelled accept button must never be pressed")
	}
	ways := map[string]int{"×": 5, "✕": 5, "Close": 5, "close dialog": 5, "Dismiss": 5, "X": 5, "No thanks": 3, "No, thank you": 3,
		"Not now": 3, "Maybe later": 3, "Continue without accepting": 3, "Reject all": 2, "Decline": 2, "Use necessary cookies only": 2}
	for w, want := range ways {
		if r := popRank(popCtrl{Tag: "button", Text: w}, true); r != want {
			t.Errorf("%q ranks %d, want %d", w, r, want)
		}
	}
	for _, w := range []string{"Cookie settings", "Manage preferences", "Learn more", "Privacy policy", "Shop now"} {
		if r := popRank(popCtrl{Tag: "a", Text: w}, true); r != 0 {
			t.Errorf("%q ranks %d, want 0", w, r)
		}
	}
	if r := popRank(popCtrl{Tag: "span", Cls: "modal__close-icon"}, false); r != 4 {
		t.Errorf("an unlabelled close icon ranks %d", r)
	}
	// Accept, however big, loses to a small ×; with nothing else, Escape.
	p := popFound{I: 1, Kind: "cookie", Text: "We use cookies", Ctrls: []popCtrl{{J: 1, Tag: "button", Text: "Accept all", W: 400, H: 80}, {J: 2, Tag: "button", Text: "Settings"}}}
	if st := popPlan(p); st.How != "escape" {
		t.Fatalf("accept-only plan: %+v", st)
	}
	p.Ctrls = append(p.Ctrls, popCtrl{J: 3, Tag: "button", Label: "Close", Text: "×", W: 16, H: 16})
	if st := popPlan(p); st.How != "click" || st.J != 3 {
		t.Fatalf("× plan: %+v", st)
	}
	if st := popPlan(popFound{I: 2, Kind: "backdrop"}); st.How != "hide" {
		t.Fatalf("backdrop: %+v", st)
	}
}

// fakePage answers webDismissPopups' scripts from a fixture and records what was done.
type fakePage struct {
	pops   []popFound
	gone   map[int]bool
	closes func(how string, i, j int) bool // whether this step makes pop-up i go away
	did    []string
}

func (f *fakePage) eval(_ context.Context, js string, out any) error {
	switch {
	case js == webPopupFindJS:
		var left []popFound
		for _, p := range f.pops {
			if !f.gone[p.I] {
				left = append(left, p)
			}
		}
		b, _ := json.Marshal(popPage{URL: "https://x.example/", Pops: left})
		return json.Unmarshal(b, out)
	case strings.Contains(js, `const el = document.querySelector('[data-argus-pop="' + i + '"]');`) && strings.Contains(js, "how ==="):
		var i, j int
		var how string
		tail := js[strings.LastIndex(js, "})(")+3 : len(js)-1]
		parts := strings.SplitN(tail, ", ", 3)
		_ = json.Unmarshal([]byte(parts[0]), &i)
		_ = json.Unmarshal([]byte(parts[1]), &how)
		_ = json.Unmarshal([]byte(parts[2]), &j)
		f.did = append(f.did, how+":"+parts[0]+"."+parts[2])
		if f.closes(how, i, j) {
			f.gone[i] = true
		}
		return nil
	case strings.HasPrefix(js, "((i) =>"):
		var i int
		_ = json.Unmarshal([]byte(js[strings.LastIndex(js, "})(")+3:len(js)-1]), &i)
		return json.Unmarshal([]byte(map[bool]string{true: "false", false: "true"}[f.gone[i]]), out)
	}
	return errors.New("unexpected script")
}

func noPause(t *testing.T) {
	old := deskPause
	deskPause = func(time.Duration) {}
	t.Cleanup(func() { deskPause = old })
}

func TestDismissPopupsCookieClose(t *testing.T) {
	noPause(t)
	f := &fakePage{pops: popFixture(t, "cookie-close").Pops, gone: map[int]bool{}}
	f.closes = func(how string, i, j int) bool { return how == "click" && ctrlOf(f.pops[0], j).Text == "×" }
	note := webDismissPopups(context.Background(), f.eval)
	if note != `Closed a cookie banner ("Close").` || len(f.did) != 1 || !strings.HasPrefix(f.did[0], "click:") {
		t.Fatalf("note %q did %v", note, f.did)
	}
}

func TestDismissPopupsAcceptOnlyIsHiddenNotAccepted(t *testing.T) {
	noPause(t)
	f := &fakePage{pops: popFixture(t, "cookie-accept-only").Pops, gone: map[int]bool{}}
	f.closes = func(how string, i, j int) bool { return how == "hide" || how == "click" } // a click would close it: none may come
	note := webDismissPopups(context.Background(), f.eval)
	if strings.Join(f.did, ",") != "escape:1.0,hide:1.0" {
		t.Fatalf("steps %v", f.did)
	}
	if note != `Hid a cookie banner that offered only "Accept all" (nothing was accepted).` {
		t.Fatalf("note %q", note)
	}
}

func TestDismissPopupsLeavesAgreeOnlyDialog(t *testing.T) {
	noPause(t)
	f := &fakePage{pops: popFixture(t, "agree-only-dialog").Pops, gone: map[int]bool{}}
	f.closes = func(string, int, int) bool { return false }
	note := webDismissPopups(context.Background(), f.eval)
	if strings.Join(f.did, ",") != "escape:1.0" || note != `Left a dialog open: it closes only with "I agree", which wasn't pressed.` {
		t.Fatalf("note %q steps %v", note, f.did)
	}
}

func TestDismissPopupsIgnoresAds(t *testing.T) {
	noPause(t)
	f := &fakePage{pops: popFixture(t, "ad-iframe").Pops, gone: map[int]bool{}}
	f.closes = func(string, int, int) bool { return true }
	if note := webDismissPopups(context.Background(), f.eval); note != "" || len(f.did) != 0 {
		t.Fatalf("an ad was acted on: %q %v", note, f.did)
	}
	webPopupsOn = false
	defer func() { webPopupsOn = true }()
	f = &fakePage{pops: popFixture(t, "cookie-close").Pops, gone: map[int]bool{}}
	if webDismissPopups(context.Background(), f.eval) != "" || len(f.did) != 0 {
		t.Fatal("off still acted")
	}
}

func TestWebIsAdURL(t *testing.T) {
	for _, u := range []string{"https://googleads.g.doubleclick.net/pagead/x", "https://tpc.googlesyndication.com/a", "http://www.popads.net/x", "https://cdn.taboola.com/x", "https://ADCLICK.G.DOUBLECLICK.NET/"} {
		if !webIsAdURL(u) {
			t.Errorf("%s is an ad", u)
		}
	}
	for _, u := range []string{"https://example.com/ads", "https://headset.com/", "https://adobe.com/", "https://notdoubleclick.net.example.com/", "", "about:blank"} {
		if webIsAdURL(u) {
			t.Errorf("%s isn't an ad", u)
		}
	}
}

// The page scripts keep numbers for the document's life (the shift that broke earlier references) and skip ads.
func TestSnapshotKeepsNumbers(t *testing.T) {
	js := webSnapshotJS
	if strings.Contains(js, `forEach(e => e.removeAttribute("data-argus-ref"))`) && !strings.Contains(js, "firstOf") {
		t.Fatal("the snapshot clears every number again")
	}
	for _, want := range []string{"window.__argusRefN", "id = ++last", `"[" + id + "] "`, "isAd(el)"} {
		if !strings.Contains(js, want) {
			t.Fatalf("webSnapshotJS lacks %q", want)
		}
	}
	if strings.Count(strings.ReplaceAll(webAdJS, "%%", ""), "%") != 0 {
		t.Fatal("webAdJS has a % (it is pasted into format strings)")
	}
	if joinNote("Opened x", "") != "Opened x" || joinNote("", "n") != "n" || joinNote("a", "b") != "a\nb" {
		t.Fatal("joinNote")
	}
}

// 12 Dec 2026: a sign-up dialog the agent opened itself was closed by its ×. A sign-in form is never closed.
func TestDismissPopupsLeavesSigninForm(t *testing.T) {
	noPause(t)
	pops := []popFound{{I: 1, Kind: "dialog", Signin: true, Captcha: true, Text: "Create your account Sign up with Google or use email Verifying…",
		Ctrls: []popCtrl{{J: 1, Tag: "button", Text: "×"}, {J: 2, Tag: "button", Text: "Send verification code"}}}}
	f := &fakePage{pops: pops, gone: map[int]bool{}}
	f.closes = func(string, int, int) bool { return true }
	note := webDismissPopups(context.Background(), f.eval)
	if len(f.did) != 0 || !strings.Contains(note, "left open") || !strings.Contains(note, "captcha") {
		t.Fatalf("note %q did %v", note, f.did)
	}
}

// An overlay that blocks nothing (pointer-events none, under the page) is still hidden, but quietly: the result
// reports only pop-ups that stood in the way (Finn, 2026-12-14).
func TestDismissPopupsQuietForFreeOverlay(t *testing.T) {
	noPause(t)
	for _, free := range []bool{true, false} {
		f := &fakePage{pops: []popFound{{I: 1, Kind: "overlay", Text: "Preview", Cover: 0.5, Free: free}}, gone: map[int]bool{}}
		f.closes = func(how string, i, j int) bool { return how == "hide" }
		note := webDismissPopups(context.Background(), f.eval)
		if strings.Join(f.did, ",") != "escape:1.0,hide:1.0" {
			t.Fatalf("free=%v steps %v", free, f.did)
		}
		want := "Hid an overlay that had no close button."
		if free {
			want = ""
		}
		if note != want {
			t.Fatalf("free=%v note %q, want %q", free, note, want)
		}
	}
	// An empty backdrop: hidden either way, reported only when it was in the way.
	for _, free := range []bool{true, false} {
		f := &fakePage{pops: []popFound{{I: 1, Kind: "backdrop", Cover: 1, Free: free}}, gone: map[int]bool{}}
		f.closes = func(how string, i, j int) bool { return how == "hide" }
		note := webDismissPopups(context.Background(), f.eval)
		want := "Hid an empty overlay that covered the page."
		if free {
			want = ""
		}
		if note != want || strings.Join(f.did, ",") != "hide:1.0" {
			t.Fatalf("backdrop free=%v: %q (steps %v)", free, note, f.did)
		}
	}
}
