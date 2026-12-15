package pagesense

import (
	"fmt"
	"strings"
)

// Benchmark 2026-12-15 #8: a checkout added the Bolt T-Shirt instead of the Bike Light (the wrong Add to cart), and
// the agent saw it only at the order overview. A click's result now says which item the clicked element belongs to,
// what its own words became, and which counters on the page (cart, basket, badge, count, quantity) changed, so a
// wrong click shows at once.
//
// ClickBeforeJS(ref) is run just before the click: it notes the element's words, the item it sits in, and the
// counters, on the page (window.__argusClick). ClickAfterJS is run once the page has settled and returns a Click, or
// null when the click loaded another document (the note went with the old one). No '%' in the scripts.

const counterSel = `[class*=cart],[class*=Cart],[id*=cart],[id*=Cart],[class*=basket],[class*=Basket],[id*=basket],` +
	`[class*=badge],[class*=Badge],[class*=count],[class*=Count],[class*=qty],[class*=quantity],[class*=Quantity],` +
	`[aria-label*=cart],[aria-label*=Cart],[data-test*=cart],[data-testid*=cart]`

const clickCommonJS = ` const clean = s => String(s || "").replace(/\s+/g, " ").trim();
 const words = e => clean(e.innerText || e.textContent || e.value || e.getAttribute("aria-label") || "").slice(0, 60);
 const CSEL = "` + counterSel + `";
 const counterName = c => { const toks = ((c.id || "") + " " + (typeof c.className === "string" ? c.className : "") + " " + (c.getAttribute("aria-label") || "") + " " + (c.getAttribute("data-test") || "")).split(/\s+/);
   const t = toks.find(x => /cart|basket|badge|count|qty|quantity/i.test(x)) || "counter"; return clean(t.replace(/[_-]+/g, " ")).toLowerCase().slice(0, 40); };
 const counters = () => { const out = {}; let i = 0;
   for (const c of document.querySelectorAll(CSEL)) { if (c.querySelector(CSEL) || /^(INPUT|BUTTON|SELECT|TEXTAREA)$/.test(c.tagName)) continue;
     const t = words(c); if (t.length > 24) continue; const k = counterName(c); out[out[k] === undefined ? k : k + " " + (++i)] = t; }
   return out; };
`

// ClickBeforeJS is the before script for element ref.
func ClickBeforeJS(ref int) string {
	return `((ref) => {` + clickCommonJS + ` const el = document.querySelector('[data-argus-ref="' + ref + '"]'); if (!el) return false;
 const own = words(el); let item = "";
 for (let p = el.parentElement, i = 0; p && i < 6 && !item; p = p.parentElement, i++) {
   if (p === document.body || clean(p.innerText || p.textContent).length > 800) break;
   const h = [...p.querySelectorAll("h1,h2,h3,h4,h5,h6,[class*=name],[class*=Name],[class*=title],[class*=Title]")].find(x => !x.contains(el) && !el.contains(x) && words(x) && words(x) !== own);
   const a = h || [...p.querySelectorAll("a[href]")].find(x => !x.contains(el) && !el.contains(x) && words(x) && words(x) !== own);
   if (a) item = words(a); }
 window.__argusClick = { ref, item, was: own, counts: counters() }; return true; })(` + fmt.Sprint(ref) + `)`
}

// ClickAfterJS is the after script.
const ClickAfterJS = `(() => {` + clickCommonJS + ` const st = window.__argusClick; if (!st) return null; delete window.__argusClick;
 const el = document.querySelector('[data-argus-ref="' + st.ref + '"]'); const now = counters(), changed = [];
 for (const k of new Set([...Object.keys(st.counts), ...Object.keys(now)])) { const a = st.counts[k] || "", b = now[k] || ""; if (a !== b) changed.push({ name: k, was: a, now: b }); }
 return { item: st.item, was: st.was, now: el ? words(el) : "", gone: !el, counts: changed.slice(0, 4) }; })()`

// Click is what ClickAfterJS found.
type Click struct {
	Item   string   `json:"item"` // the item the clicked element sits in (a product's name), "" when none
	Was    string   `json:"was"`  // the element's words before the click
	Now    string   `json:"now"`  // and after
	Gone   bool     `json:"gone"` // the element is no longer on the page
	Counts []Change `json:"counts"`
}

// Change is one counter that changed.
type Change struct {
	Name string `json:"name"`
	Was  string `json:"was"`
	Now  string `json:"now"`
}

// Line is the click result's line: which item, what changed, or that nothing it watches changed.
func (c Click) Line() string {
	var parts []string
	if c.Was != "" && !c.Gone && c.Now != c.Was {
		parts = append(parts, fmt.Sprintf("it now reads %q (was %q)", c.Now, c.Was))
	} else if c.Gone && c.Was != "" {
		parts = append(parts, fmt.Sprintf("%q is no longer on the page", c.Was))
	}
	for _, ch := range c.Counts {
		switch {
		case ch.Was == "":
			parts = append(parts, fmt.Sprintf("%s appeared: %q", ch.Name, ch.Now))
		case ch.Now == "":
			parts = append(parts, fmt.Sprintf("%s went away (was %q)", ch.Name, ch.Was))
		default:
			parts = append(parts, fmt.Sprintf("%s %q → %q", ch.Name, ch.Was, ch.Now))
		}
	}
	in := ""
	if c.Item != "" {
		in = fmt.Sprintf(" in %q", c.Item)
	}
	if len(parts) == 0 {
		if in == "" {
			return ""
		}
		return "The clicked element is" + in + "; its words and the page's counters didn't change."
	}
	return "Click result" + in + ": " + strings.Join(parts, "; ") + "."
}
