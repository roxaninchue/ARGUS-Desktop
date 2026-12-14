package main

// Pop-ups in the agent browser (Dec 2026). A cookie banner, a newsletter modal or a sign-up overlay sat over the
// page and covered what the agent had to click; it clicked the banner's big button, which was "Accept all".
// Now, after a page is opened, read or clicked, the browser looks for what covers the page and closes it the way a
// person would who doesn't want to agree to anything:
//
//   - found: an open <dialog>, role=dialog/alertdialog, aria-modal, the known consent tools (OneTrust, Cookiebot,
//     Didomi, Quantcast, Usercentrics …), and a fixed element that names cookies or consent or covers much of the
//     screen (webPopupFindJS). Argus's own marks (data-argus-ui) and what it already hid are left alone.
//   - closed with a close control only: ×, Close, Dismiss, "No thanks", "Not now", "Continue without accepting",
//     and on a consent banner Reject / Decline / "Necessary only" (popPlan). A control that reads as accepting,
//     agreeing, allowing, consenting, "Got it", OK or Continue is never pressed, whatever its size, and neither are
//     the settings and "learn more" links (they open more dialogs).
//   - no such control: Escape (a <dialog> gets its cancel). Still there: a cookie banner or an empty backdrop is
//     hidden (nothing is accepted by hiding it); any other dialog is left as it is and the result says so, since only
//     the user can agree to it. A pop-up hidden this way is reported only when it stood in the way (a click over it
//     landed on it); one that blocked nothing (pointer-events none, under the page's content) is hidden quietly.
//   - ads: an ad iframe (the ad networks' hosts, Google's ad frames) or an ad container is never a dialog to close or
//     a control to press; a click that opens an ad in a new tab closes that tab again and stays where it was, and
//     links inside ads aren't numbered on the page.
//
// Element numbers stay as they were: webSnapshotJS keeps the number an element already has for as long as the
// document lives, and gives new elements the next unused numbers, so closing a banner never shifts [12] to [9].

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// webPopupsOn closes pop-ups after open, read and click (tests switch it off to drive the browser directly).
var webPopupsOn = true

// webPopupMax is how many pop-ups one call closes (a banner, then the modal under it, then a backdrop).
const webPopupMax = 3

// webAdHostPattern is the ad and pop-under networks' hosts (a host or any subdomain of one). The same pattern is in
// the page's JavaScript (webAdJS), so a tab and a frame are judged alike. No '/' or '%' in it: it is a JS regex
// literal inside format strings.
const webAdHostPattern = `(^|\.)(doubleclick\.net|googlesyndication\.com|googleadservices\.com|googletagservices\.com|adservice\.google\.[a-z.]+|amazon-adsystem\.com|adnxs\.com|adsrvr\.org|taboola\.com|outbrain\.com|criteo\.(com|net)|pubmatic\.com|rubiconproject\.com|openx\.net|casalemedia\.com|moatads\.com|media\.net|smartadserver\.com|teads\.tv|sharethrough\.com|3lift\.com|yieldmo\.com|zedo\.com|revcontent\.com|mgid\.com|popads\.net|popcash\.net|propellerads\.com|adsterra\.com|exoclick\.com|juicyads\.com|trafficjunky\.net|adcash\.com|hilltopads\.net|clickadu\.com|onclickads\.net)$`

var webAdHostRe = regexp.MustCompile(`(?i)` + webAdHostPattern)

// webIsAdURL is true for an address on an ad network (a tab a click opened, a frame's src).
func webIsAdURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	return webAdHostRe.MatchString(strings.ToLower(u.Hostname()))
}

// webAdJS defines isAd(el) for the page scripts: el is, or is inside, an ad frame, an ad container or a box that
// holds an ad frame and little else. It is pasted into webSnapshotJS and webPopupFindJS after their clean() (no '%'
// in it: those are format strings).
const webAdJS = ` const AD_HOSTS = /` + webAdHostPattern + `/i;
 const adHost = u => { try { return !!u && AD_HOSTS.test(new URL(u, location.href).hostname); } catch (e) { return false; } };
 const AD_TOK = /^(ad|ads|advert|adverts|advertisement|advertising|adsbygoogle|ad-?slot|ad-?unit|ad-?container|ad-?wrapper|ad-?banner|banner-?ad|ad-?frame|ad-?popup|popup-?ad|google-?ads?|dfp-?ad|gpt-?ad|div-gpt-ad.*|google_ads_.*|sponsored-?ad)$/i;
 const adMark = el => { if (!el || !el.getAttribute) return false;
   if (el.tagName === "IFRAME" && (adHost(el.getAttribute("src") || "") || /^(google_ads_iframe|aswift_)/.test(el.id || ""))) return true;
   if (el.hasAttribute("data-ad-slot") || el.hasAttribute("data-ad-client") || el.hasAttribute("data-google-query-id")) return true;
   const toks = ((el.id || "") + " " + (typeof el.className === "string" ? el.className : "")).split(/\s+/);
   if (toks.some(t => t && AD_TOK.test(t))) return true;
   if (el.tagName === "A" && adHost(el.getAttribute("href") || "")) return true;
   const al = (el.getAttribute("aria-label") || "").trim().toLowerCase(); return al === "advertisement" || al === "ad" || al === "ads"; };
 const AD_BOX = new Set(); // what holds an ad frame and little else (an ad pop-up and its own close button)
 document.querySelectorAll("iframe").forEach(f => { if (!adMark(f)) return; for (let p = f.parentElement, d = 0; p && p !== document.body && d < 4; p = p.parentElement, d++) { if (clean(p.textContent).length >= 80) break; AD_BOX.add(p); } });
 const isAd = el => { for (let p = el, d = 0; p && p.nodeType === 1 && d < 10; p = p.parentElement, d++) if (adMark(p) || AD_BOX.has(p)) return true; return false; };
`

// webPopupFindJS marks (data-argus-pop / data-argus-popc) and describes what covers the page and the controls in it.
const webPopupFindJS = `(() => {
 const clean = s => String(s || "").replace(/\s+/g, " ").trim();
` + webAdJS + ` const VW = innerWidth || 1, VH = innerHeight || 1;
 const shown = el => { const r = el.getBoundingClientRect(); if (r.width < 2 || r.height < 2) return null;
   for (let p = el; p && p.nodeType === 1; p = p.parentElement) { const s = getComputedStyle(p); if (s.display === "none" || s.visibility === "hidden" || +s.opacity === 0) return null; }
   return r; };
 const cover = r => { const w = Math.max(0, Math.min(r.right, VW) - Math.max(r.left, 0)), h = Math.max(0, Math.min(r.bottom, VH) - Math.max(r.top, 0)); return Math.round(w * h * 100 / (VW * VH)) / 100; };
 const fixedish = el => { for (let p = el; p && p.nodeType === 1 && p !== document.body; p = p.parentElement) { if (getComputedStyle(p).position === "fixed") return true; } return false; };
 const CONSENT = /\b(cookies?|consent|gdpr|ccpa|tracking technologies|personal data|your privacy|privacy (settings|preferences|choices))\b/i;
 const CMP = /(cookie|consent|gdpr|cmp|onetrust|cookiebot|didomi|usercentrics|qc-cmp|truste|osano|iubenda|termly|cc-window|cc-banner)/i;
 const DIALOG = el => el.tagName === "DIALOG" || /^(dialog|alertdialog)$/i.test(el.getAttribute("role") || "") || el.getAttribute("aria-modal") === "true";
 document.querySelectorAll("[data-argus-pop],[data-argus-popc]").forEach(e => { e.removeAttribute("data-argus-pop"); e.removeAttribute("data-argus-popc"); });
 const cands = [];
 const add = el => { if (el && el.nodeType === 1 && el !== document.body && el !== document.documentElement && !cands.includes(el)) cands.push(el); };
 document.querySelectorAll('dialog[open],[role=dialog],[role=alertdialog],[aria-modal=true],#onetrust-banner-sdk,#onetrust-consent-sdk,#CybotCookiebotDialog,#usercentrics-root,#didomi-host,#qc-cmp2-container,.fc-consent-root,.cc-window,#cookie-law-info-bar,[id*=cookie],[class*=cookie],[id*=Cookie],[class*=Cookie],[id*=consent],[class*=consent],[id*=gdpr],[class*=gdpr],[class*=modal],[class*=Modal],[class*=popup],[class*=Popup],[class*=overlay],[class*=Overlay],[class*=newsletter],[class*=interstitial]').forEach(add);
 if (document.body) for (const el of document.body.children) { for (const x of [el, ...el.children]) { if (getComputedStyle(x).position === "fixed") add(x); } }
 const keep = [];
 for (const el of cands) {
   if (el.closest("[data-argus-ui],[data-argus-hidden]")) continue;
   const r = shown(el); if (!r) continue;
   const text = clean(el.innerText || el.textContent).slice(0, 600), idc = (el.id || "") + " " + (typeof el.className === "string" ? el.className : "");
   const dlg = DIALOG(el) || !!el.querySelector("dialog[open],[role=dialog],[role=alertdialog],[aria-modal=true]"), consent = CONSENT.test(text) || CMP.test(idc), cv = cover(r), fx = fixedish(el);
   if (!(dlg || (fx && (consent || cv >= 0.3 || /(modal|popup|newsletter|interstitial)/i.test(idc))))) continue;
   const all = clean(el.innerText || el.textContent).length, nctl = el.querySelectorAll("button,a[href],input,select,textarea").length;
   if (!dlg && (all > 2500 || nctl > 25)) continue;
   keep.push({ el, r, text, dlg, consent, cv });
 }
 const top = keep.filter(k => !keep.some(o => o !== k && o.el.contains(k.el)));
 const pops = [];
 let i = 0;
 for (const k of top.slice(0, 6)) {
   i++; k.el.setAttribute("data-argus-pop", String(i));
   const frames = [...k.el.querySelectorAll("iframe")], words = clean([...k.el.childNodes].map(n => n.nodeType === 3 ? n.textContent : (n.tagName === "IFRAME" ? "" : n.innerText || n.textContent)).join(" "));
   const ad = isAd(k.el) || (frames.length > 0 && frames.some(adMark) && words.length < 80);
   const ctrls = [];
   const csel = 'button,[role=button],a[href],input[type=button],input[type=submit],input[type=image],[onclick],[aria-label],[class*=close],[class*=Close],[class*=dismiss],[id*=close]';
   let j = 0;
   for (const c of k.el.querySelectorAll(csel)) {
     if (ctrls.length >= 40) break;
     if (c.tagName === "IFRAME" || ctrls.some(x => x.el.contains(c))) continue;
     const cr = shown(c); if (!cr) continue;
     j++; c.setAttribute("data-argus-popc", i + "." + j);
     const tag = c.tagName.toLowerCase();
     ctrls.push({ el: c, d: { j, tag, role: (c.getAttribute("role") || "").toLowerCase(), text: clean(c.innerText || c.textContent || (tag === "input" ? c.value : "")).slice(0, 60),
       label: clean(c.getAttribute("aria-label") || "").slice(0, 60), title: clean(c.getAttribute("title") || "").slice(0, 60),
       cls: clean((c.id || "") + " " + (typeof c.className === "string" ? c.className : "")).slice(0, 80),
       href: tag === "a" ? String(c.getAttribute("href") || "").slice(0, 120) : "", w: Math.round(cr.width), h: Math.round(cr.height) } });
   }
   // 12 Dec 2026 (the owner's screenshots): a sign-up dialog the agent's own click opened was closed by its ×, so
   // every click on "Sign up" ended where it began. A dialog with a password field, a captcha, or sign-in words over
   // a field to fill is a form someone means to fill: it is never closed.
   const fill = [...k.el.querySelectorAll("input,textarea")].filter(x => { const t = (x.getAttribute("type") || "text").toLowerCase(); return !["hidden","search","checkbox","radio","submit","button","image","reset","file"].includes(t) && shown(x); });
   const captcha = !!k.el.querySelector('iframe[src*="challenges.cloudflare.com"],iframe[src*="recaptcha"],iframe[src*="hcaptcha"],.cf-turnstile,[data-sitekey],.g-recaptcha,.h-captcha') || /\b(verifying|i'?m not a robot|captcha)\b/i.test(k.text);
   const signin = fill.some(x => (x.getAttribute("type") || "").toLowerCase() === "password") || captcha ||
     (fill.length > 0 && /\b(sign ?(in|up)|log ?in|create (your |an )?account|register|verification code|one-time code|forgot (your )?password)\b/i.test(k.text) && !/\b(newsletter|subscribe)\b/i.test(k.text));
   // Does it stand in the way? It does when it is what a click lands on somewhere over the page: a 3x3 grid of points
   // over its visible part, checked with elementFromPoint (which passes over pointer-events:none and what lies
   // beneath other content).
   const blocks = (() => { const L = Math.max(k.r.left, 0), R = Math.min(k.r.right, VW), T = Math.max(k.r.top, 0), B = Math.min(k.r.bottom, VH);
     if (R - L < 2 || B - T < 2) return false;
     for (const fx of [0.1, 0.5, 0.9]) for (const fy of [0.1, 0.5, 0.9]) { const t = document.elementFromPoint(L + (R - L) * fx, T + (B - T) * fy); if (t && (t === k.el || k.el.contains(t))) return true; }
     return false; })();
   pops.push({ i, kind: k.dlg ? (k.consent ? "cookie" : "dialog") : k.consent ? "cookie" : (k.text || ctrls.length ? "overlay" : "backdrop"),
     ad, signin, captcha, free: !blocks, text: k.text.slice(0, 160), cover: k.cv, ctrls: ctrls.map(x => x.d) });
 }
 return { url: location.href, pops };
})()`

// webPopupActJS does one step on pop-up %d: "click" control %d, "escape", or "hide".
const webPopupActJS = `((i, how, j) => {
 const el = document.querySelector('[data-argus-pop="' + i + '"]');
 if (!el) return "gone";
 if (how === "click") {
   const c = el.querySelector('[data-argus-popc="' + i + "." + j + '"]');
   if (!c) return "no control";
   const opts = { bubbles: true, cancelable: true, view: window, button: 0 };
   try { c.dispatchEvent(new MouseEvent("mousedown", opts)); c.dispatchEvent(new MouseEvent("mouseup", opts)); } catch (e) {}
   if (typeof c.click === "function") c.click(); else c.dispatchEvent(new MouseEvent("click", opts));
   return "clicked";
 }
 if (how === "escape") {
   const kd = { key: "Escape", code: "Escape", keyCode: 27, which: 27, bubbles: true, cancelable: true };
   for (const t of [document.activeElement, el, document]) { if (!t) continue; try { t.dispatchEvent(new KeyboardEvent("keydown", kd)); t.dispatchEvent(new KeyboardEvent("keyup", kd)); } catch (e) {} }
   if (el.tagName === "DIALOG" && el.open) { const ev = new Event("cancel", { cancelable: true }); if (el.dispatchEvent(ev) && typeof el.close === "function") el.close(); }
   return "escape";
 }
 if (how === "hide") {
   el.style.setProperty("display", "none", "important"); el.setAttribute("data-argus-hidden", "");
   for (const r of [document.documentElement, document.body]) { if (r && getComputedStyle(r).overflow === "hidden") r.style.setProperty("overflow", "auto", "important"); }
   return "hidden";
 }
 return "unknown";
})(%d, %s, %d)`

// webPopupStillJS is true while pop-up %d is still on the page and visible.
const webPopupStillJS = `((i) => {
 const el = document.querySelector('[data-argus-pop="' + i + '"]');
 if (!el || !el.isConnected || (el.tagName === "DIALOG" && !el.open)) return false;
 const r = el.getBoundingClientRect(); if (r.width < 2 || r.height < 2) return false;
 for (let p = el; p && p.nodeType === 1; p = p.parentElement) { const s = getComputedStyle(p); if (s.display === "none" || s.visibility === "hidden" || +s.opacity === 0) return false; }
 return true;
})(%d)`

// popCtrl is one control inside a pop-up, as webPopupFindJS read it.
type popCtrl struct {
	J     int    `json:"j"`
	Tag   string `json:"tag"`
	Role  string `json:"role"`
	Text  string `json:"text"`
	Label string `json:"label"`
	Title string `json:"title"`
	Cls   string `json:"cls"`
	Href  string `json:"href"`
	W     int    `json:"w"`
	H     int    `json:"h"`
}

// popFound is one pop-up: kind is cookie, dialog, overlay or backdrop.
type popFound struct {
	I    int    `json:"i"`
	Kind string `json:"kind"`
	Ad   bool   `json:"ad"`
	// Signin: a sign-in or sign-up form (a password field, a captcha, or sign-in words over a field). Never closed.
	Signin  bool `json:"signin"`
	Captcha bool `json:"captcha"`
	// Free: it blocks nothing (no click over it lands on it: pointer-events none, or under other content). Hiding
	// it is done quietly: the result reports only pop-ups that stood in the way.
	Free  bool      `json:"free"`
	Text  string    `json:"text"`
	Cover float64   `json:"cover"`
	Ctrls []popCtrl `json:"ctrls"`
}

type popPage struct {
	URL  string     `json:"url"`
	Pops []popFound `json:"pops"`
}

// popStep is what to do with one pop-up: click control J, escape, hide, or skip it (an ad).
type popStep struct {
	How   string
	J     int
	Label string // the control's words, for the result
}

var (
	// popAccept: pressing it agrees to something (cookies, terms, tracking, a sign-up). Never pressed.
	popAccept = regexp.MustCompile(`(?i)\b(accept\w*|agree\w*|allow\w*|consent\w*|got it|i understand|understood|ok|okay|continue|proceed|yes|enable\w*|opt ?in|subscribe\w*|sign ?up|join|register|confirm\w*|i'?m in|sounds good|that'?s ok|fine by me|let'?s go|save (and|&) (close|exit|continue))\b`)
	// popDecline: a phrase that says no even though it names accepting ("continue without accepting").
	popDecline = regexp.MustCompile(`(?i)\b(without (accept|agree|consent)\w*|(don'?t|do not|not) (accept|agree|allow|consent)\w*|(reject|decline|refuse|deny|disagree)\w*( all)?|(only|strictly) (necessary|essential|required)|(necessary|essential|required) (cookies )?only|use necessary cookies only|no,? thanks?( you)?|not now|maybe later|not interested|no,? i'?m good|skip( for now)?)\b`)
	// popClose: the control closes the pop-up and says nothing else.
	popClose    = regexp.MustCompile(`(?i)^(×|✕|✖|✗|╳|x|close|dismiss|close (this )?(dialog|banner|popup|pop-up|modal|window|message|notice|notification|overlay|ad)?|dismiss (this )?(dialog|banner|popup|pop-up|modal|message|notice|notification)?|hide|exit)$`)
	popCloseCls = regexp.MustCompile(`(?i)(close|dismiss)`)
	popSoftNo   = regexp.MustCompile(`(?i)\b(no,? thanks?( you)?|not now|maybe later|not interested|no,? i'?m good|skip( for now)?|continue without (accept|agree|consent)\w*|(don'?t|do not) (accept|agree|allow)\w*)\b`)
	popReject   = regexp.MustCompile(`(?i)\b((reject|decline|refuse|deny|disagree)\w*( all)?|(only|strictly) (necessary|essential|required)|(necessary|essential|required) (cookies )?only|use necessary cookies only)\b`)
	// popMore: settings, details and policy links open more dialogs or pages. Not pressed.
	popMore     = regexp.MustCompile(`(?i)\b(manage|settings|preferences|customi[sz]e|options|more (info|information|options)|learn more|read more|details|vendors|partners|privacy (policy|notice|statement)|cookie (policy|notice)|show purposes)\b`)
	popAcceptCl = regexp.MustCompile(`(?i)(accept|agree|allow|consent|optin|opt-in|subscribe|signup|sign-up)`)
)

// popWords are a control's words as a person reads them: its label, else its text, else its title.
func popWords(c popCtrl) string {
	return strings.TrimSpace(firstNonEmpty(c.Label, firstNonEmpty(c.Text, c.Title)))
}

// popRank says how good a control is for closing a pop-up: -1 never (it agrees to something), 0 not a way out,
// 1-5 a way out (5 = a plain close control).
func popRank(c popCtrl, consent bool) int {
	words := strings.ToLower(strings.Join(strings.Fields(c.Label+" "+c.Text+" "+c.Title), " "))
	no := popDecline.MatchString(words)
	if popAccept.MatchString(words) && !no {
		return -1
	}
	if words == "" && popAcceptCl.MatchString(c.Cls) && !popCloseCls.MatchString(c.Cls) {
		return -1
	}
	for _, w := range []string{c.Label, c.Text, c.Title} {
		if popClose.MatchString(strings.TrimSpace(w)) {
			return 5
		}
	}
	if words == "" && popCloseCls.MatchString(c.Cls) {
		return 4
	}
	if popSoftNo.MatchString(words) {
		return 3
	}
	if popReject.MatchString(words) {
		if consent {
			return 2
		}
		return 1
	}
	if popMore.MatchString(words) {
		return 0
	}
	if popCloseCls.MatchString(words) { // "Close" inside a longer label: "Close the newsletter offer"
		return 1
	}
	return 0
}

// popPlan picks the first step for one pop-up. It reads only what the page shows; Accept-like controls are never
// picked, however big or alone they are.
func popPlan(p popFound) popStep {
	if p.Ad {
		return popStep{How: "skip"}
	}
	if len(p.Ctrls) == 0 && strings.TrimSpace(p.Text) == "" {
		return popStep{How: "hide"}
	}
	best, bestRank := popCtrl{}, 0
	for _, c := range p.Ctrls {
		r := popRank(c, p.Kind == "cookie")
		if r > bestRank || (r == bestRank && r > 0 && c.Tag == "button" && best.Tag != "button") {
			best, bestRank = c, r
		}
	}
	if bestRank > 0 {
		return popStep{How: "click", J: best.J, Label: firstNonEmpty(popWords(best), "×")}
	}
	return popStep{How: "escape"}
}

// popOnlyAccept is the words of the pop-up's Accept-like control, when that is all it offers.
func popOnlyAccept(p popFound) string {
	for _, c := range p.Ctrls {
		if popRank(c, p.Kind == "cookie") < 0 {
			return firstNonEmpty(popWords(c), "accept")
		}
	}
	return ""
}

func popName(kind string) string {
	switch kind {
	case "cookie":
		return "a cookie banner"
	case "dialog":
		return "a dialog"
	case "backdrop":
		return "an empty overlay"
	}
	return "an overlay"
}

// pageEval runs a script in the browser's page and decodes its JSON result (cdpConn.eval, nativeEvalJSON).
type pageEval func(ctx context.Context, js string, out any) error

// webDismissPopups closes what covers the page (see the top of this file) and says what it did, one sentence per
// pop-up; "" when nothing covered it.
func webDismissPopups(ctx context.Context, ev pageEval) string {
	if !webPopupsOn || ev == nil {
		return ""
	}
	var notes []string
	done := map[string]bool{}
	for round := 0; round < webPopupMax && ctx.Err() == nil; round++ {
		var pg popPage
		if err := ev(ctx, webPopupFindJS, &pg); err != nil {
			break
		}
		var p *popFound
		for k := range pg.Pops {
			key := pg.Pops[k].Kind + "|" + pg.Pops[k].Text
			if pg.Pops[k].Ad || done[key] {
				continue
			}
			if pg.Pops[k].Signin { // left open, and said once so the model fills it rather than looking for the page behind
				if !done[key] {
					done[key] = true
					notes = append(notes, popFormNote(pg.Pops[k]))
				}
				continue
			}
			p = &pg.Pops[k]
			break
		}
		if p == nil {
			break
		}
		done[p.Kind+"|"+p.Text] = true
		if n := popResolve(ctx, ev, *p); n != "" {
			notes = append(notes, n)
		}
	}
	return strings.Join(notes, " ")
}

// popFormNote is what the result says about a sign-in or sign-up form in a dialog: it stays open, its fields are on
// the page, and a captcha in it checks by itself.
func popFormNote(p popFound) string {
	n := "A sign-in or sign-up form is open in a dialog and was left open: fill its numbered fields; reopening the page closes it."
	if p.Captcha {
		n += " It has a captcha check (\"Verifying…\"): wait a few seconds for it, don't click it again or reload."
	}
	return n
}

// popResolve closes one pop-up: its close control, else Escape, else hide (a cookie banner or an empty overlay).
func popResolve(ctx context.Context, ev pageEval, p popFound) string {
	name := popName(p.Kind)
	step := popPlan(p)
	act := func(how string, j int) {
		_ = ev(ctx, fmt.Sprintf(webPopupActJS, p.I, strconvQuote(how), j), nil)
		deskPause(300 * time.Millisecond)
	}
	still := func() bool {
		var on bool
		if err := ev(ctx, fmt.Sprintf(webPopupStillJS, p.I), &on); err != nil {
			return false
		}
		return on
	}
	if step.How == "hide" {
		act("hide", 0)
		if p.Free {
			return "" // it blocked nothing: hidden without a word
		}
		return "Hid " + name + " that covered the page."
	}
	if step.How == "click" {
		act("click", step.J)
		if !still() {
			return fmt.Sprintf("Closed %s (%q).", name, step.Label)
		}
	}
	act("escape", 0)
	if !still() {
		return "Closed " + name + " with Escape."
	}
	acc := popOnlyAccept(p)
	if p.Kind == "cookie" || p.Kind == "backdrop" || (p.Kind == "overlay" && acc == "") {
		act("hide", 0)
		if p.Free {
			return "" // it blocked nothing: hidden without a word (Finn, 2026-12-14: only report what was in the way)
		}
		if acc != "" {
			return fmt.Sprintf("Hid %s that offered only %q (nothing was accepted).", name, acc)
		}
		return "Hid " + name + " that had no close button."
	}
	if acc != "" {
		return fmt.Sprintf("Left %s open: it closes only with %q, which wasn't pressed.", name, acc)
	}
	return "Left " + name + " open: it has no close button."
}

// joinNote puts what webDismissPopups did on its own line under what the action did.
func joinNote(did, note string) string {
	switch {
	case note == "":
		return did
	case did == "":
		return note
	}
	return did + "\n" + note
}
