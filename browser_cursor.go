package main

// The agent's cursor (Dec 2026). The owner: "I want the mouse that the agent controls to also have [the tab's] colour",
// "but still super quick". Before a click or a typed field, the page draws Argus's cursor at the target in the colour
// of the tab's profile (the same colour browser.js gives the tab: profColor below is its hash), or the working-tab
// blue in the default profile. It never delays anything: one eval that returns at once, the glide (120 ms) and the
// click ring are CSS on the page, and the click goes out straight after, so the cursor arrives as the click lands.
// It lives in a closed shadow root under <html>, ignores the pointer, and the settle observer (browser_settle.go)
// ignores its changes, so it never shows in a page read or holds a settle open.

import (
	"context"
	"fmt"
	"os"
)

// agentCursorDefault is the working tab's line colour (browser.css .ab-tab.ab-working).
const agentCursorDefault = "#4C7DFF"

// profColors matches PROF_COLORS in frontend/dist/browser.js.
var profColors = []string{"#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#ec4899", "#14b8a6", "#f97316"}

// profColor is browser.js's profColor: h = h*31 + code point (uint32) over the profile key.
func profColor(p string) string {
	var h uint32
	for _, c := range p {
		h = h*31 + uint32(c)
	}
	return profColors[h%uint32(len(profColors))]
}

// agentCursorColor is the cursor's colour for a tab in profile key.
func agentCursorColor(key string) string {
	if key == profMain {
		return agentCursorDefault
	}
	return profColor(key)
}

// agentCursorOff turns the cursor off: ARGUS_AGENT_CURSOR=0, or tests that count page evals.
var agentCursorOff = os.Getenv("ARGUS_AGENT_CURSOR") == "0"

// webCursorJS moves the cursor to element [ref] (%d) and rings it when click is true (%t), in colour %s (quoted).
// The element is scrolled into view the way the click and type do. Returns nothing.
const webCursorJS = `((n, click, col) => { try {
 const el = document.querySelector('[data-argus-ref="' + n + '"]'); if (!el) return;
 el.scrollIntoView({ block: "center", inline: "center" });
 const r = el.getBoundingClientRect(); if (r.width < 1 || r.height < 1) return;
 const x = r.left + Math.min(r.width / 2, 40), y = r.top + r.height / 2;
 let host = document.getElementById("__argus_cursor"), root = host && host.__r;
 if (!host || !root) {
  if (host) host.remove();
  host = document.createElement("div"); host.id = "__argus_cursor";
  host.style.cssText = "position:fixed;left:0;top:0;width:0;height:0;z-index:2147483647;pointer-events:none;";
  root = host.attachShadow({ mode: "closed" }); host.__r = root;
  root.innerHTML = '<style>.c{position:fixed;left:0;top:0;width:22px;height:22px;transition:transform 120ms cubic-bezier(.2,.7,.3,1);will-change:transform;filter:drop-shadow(0 1px 2px rgba(0,0,0,.45))}' +
   '.c svg{display:block}.r{position:absolute;left:-14px;top:-14px;width:28px;height:28px;border-radius:50%%;border:2px solid var(--c);opacity:0}' +
   '.c.k .r{animation:k 380ms ease-out}@keyframes k{0%%{transform:scale(.3);opacity:.9}100%%{transform:scale(1.4);opacity:0}}</style>' +
   '<div class="c"><div class="r"></div><svg width="22" height="22" viewBox="0 0 22 22"><path d="M3 2l15 8.2-6.6 1.6L8 18z" fill="var(--c)" stroke="#fff" stroke-width="1.5" stroke-linejoin="round"/></svg></div>';
  (document.documentElement || document.body).appendChild(host);
 }
 const c = root.querySelector(".c");
 c.style.setProperty("--c", col);
 c.style.transform = "translate(" + Math.round(x - 3) + "px," + Math.round(y - 2) + "px)";
 if (click) { c.classList.remove("k"); void c.offsetWidth; c.classList.add("k"); }
} catch (e) {} })(%d, %t, %s)`

// showAgentCursor draws the cursor at [ref]; eval is the engine's page eval. Errors are ignored: it's only a picture.
func showAgentCursor(ctx context.Context, eval pageEval, ref int, click bool, color string) {
	if agentCursorOff || ref <= 0 || eval == nil {
		return
	}
	_ = eval(ctx, fmt.Sprintf(webCursorJS, ref, click, strconvQuote(color)), nil)
}

// nativeCursorColor is the colour for the native browser's current tab.
func nativeCursorColor(nb nativeBrowser) string {
	pt, ok := nb.(profileTabber)
	if !ok {
		return agentCursorDefault
	}
	_, cur, _ := nb.Tabs()
	if p, open := pt.TabProfile(cur); open {
		return agentCursorColor(p)
	}
	return agentCursorDefault
}
