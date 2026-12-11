// 0.39.0: Stage 8 (the pure chat's browser tools) on screen (run: node ci/browser.test.js). Dec 2026: browser_media.
//  - steps.js: live phrases and finished rows for browser_open, browser_read, browser_click, browser_type,
//    browser_screenshot, browser_api and browser_close.
//  - steps.js: their "Not …:" results are steps that didn't run, with why-labels.
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const J = o => JSON.stringify(o);

const live = [
  ["browser_open", { url: "https://www.example.com/a" }, "Opening example.com in the browser"],
  ["browser_read", {}, "Reading the browser's page"],
  ["browser_click", { ref: 4 }, "Clicking [4] in the browser"],
  ["browser_type", { ref: 2, text: "hi" }, "Typing into [2] in the browser"],
  ["browser_screenshot", {}, "Looking at the browser's page"],
  ["browser_api", {}, "Checking the page's requests"],
  ["browser_api", { url: "/api/cart" }, "Reading /api/cart from the page's site"],
  ["browser_api", { url: "/api/order", method: "post" }, "Sending POST /api/order"],
  ["browser_close", {}, "Closing the browser tab"],
  ["browser_media", {}, "Listing the browser's pictures"],
  ["browser_media", { save: [1, 3] }, "Saving pictures from the browser's page"],
];
for (const [n, a, want] of live) { const got = S.describe(n, J(a)); ok(got === want, `live ${n}: ${got}`); }

const row = (n, a, r) => { const x = S.row(n, J(a), r); return (x.verb + " " + x.obj + (x.range ? " · " + x.range : "")).trim(); };
const rows = [
  ["browser_open", { url: "https://example.com" }, "OK (0.4s) · Opened https://example.com", "Opened example.com in the browser"],
  ["browser_read", {}, "OK", "Analyzed the browser's page"],
  ["browser_click", { ref: 4 }, "OK", "Clicked [4] in the browser"],
  ["browser_type", { ref: 2 }, "OK", "Typed into [2] in the browser"],
  ["browser_screenshot", {}, "OK", "Looked at the browser's page"],
  ["browser_api", { url: "/api/cart" }, "HTTP 200", "Analyzed /api/cart from the page's site"],
  ["browser_close", {}, "Closed the tab", "Closed the browser tab"],
  ["browser_media", {}, "OK (0.2s) · Media on \"x\"", "Listed the browser's pictures"],
  ["browser_media", { save: [2] }, "OK (0.2s) · Media on \"x\"\nSaved [2] to /tmp/x.jpg", "Saved pictures from the browser's page"],
];
for (const [n, a, r, want] of rows) { const got = row(n, a, r); ok(got === want, `${n} row: ${got}`); }

const nr = [
  ["Not clicked: the user declined this click.", "Declined"],
  ["Not clicked: Plan mode. It submits a form that sends data.", "Plan mode"],
  ["Not typed: the user declined a browser action earlier in this turn (x). No card was shown for this one.", "Skipped after your no"],
  ["Not run: the user declined a browser action earlier in this turn (x). No card was shown for this one.", "Skipped after your no"],
  ["Not clicked: no element [9] on the page now (x.com). browser_read numbers the page's elements.", "No such element"],
  ["Not opened: the user declined opening this page.", "Declined"],
  ["Not called: when the page calls POST /api/order it sends a x-csrf-token header, which a direct call doesn't have.", "Page only"],
  ["Not called: the built-in browser here is this computer's own web view, which has no DevTools, so …", "Page only"],
  ["Not taken: pictures are off in Settings.", "No pictures"],
  ["Not read: the turn was stopped.", "Stopped"],
];
for (const [r, want] of nr) { ok(S.notRun(r), `notRun ${r.slice(0, 40)}`); const got = S.notRunWhy(r); ok(got === want, `why ${r.slice(0, 50)}: ${got}`); }
const nd = S.notDone("browser_click", J({ ref: 4 }));
ok(nd.verb + " " + nd.obj === "Didn't click [4] in the browser", "notDone: " + nd.verb + " " + nd.obj);

if (fails) { console.log(fails + " failed"); process.exit(1); }
console.log("all ok");
