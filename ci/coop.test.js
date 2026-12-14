// Dual-access browsing (browser_coop.go): the user and Argus share the browser. Run: node ci/coop.test.js (jsdom on
// NODE_PATH).
//  - browser.js: a tab Argus opened wears a badge, one Argus is working in pulses, one the user took over shows a hand;
//    the user's own tabs carry none.
//  - the page is never locked against the user while Argus works, and the bar offers Take over on the tab in front.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

const TABS = [
  { id: "1", url: "https://mail.example/", title: "Mine" },
  { id: "2", url: "https://shop.example/", title: "Argus idle", agent: true },
  { id: "3", url: "https://news.example/", title: "Argus working", agent: true, working: true },
  { id: "4", url: "https://bank.example/", title: "Taken", agent: true, user: true },
];

(async () => {
  const dom = new JSDOM(`<!doctype html><body><div id="v"></div></body>`, {
    url: "http://argus.test/", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
  });
  const w = dom.window;
  w.esc = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  w.ResizeObserver = class { observe() {} disconnect() {} unobserve() {} };
  const took = [];
  const view = { ok: true, native: false, name: "Chromium", url: TABS[2].url, title: "Argus working", current: "3", tabs: TABS, driving: true, action: "Clicking" };
  w.go = { main: { App: new Proxy({}, { get: (_, k) => async (...a) => {
    if (k === "BrowserTakeOver") { took.push(a[0]); return Object.assign({}, view, { taken: !!a[0] }); }
    return /^Browser(Open|Tabs|NewTab|SwitchTab)$/.test(k) ? view : k === "BrowserAgentTabs" ? [] : {};
  } }) } };
  w.eval(fs.readFileSync(path.join(dist, "browser.js"), "utf8") + "\nwindow.ArgusBrowser = ArgusBrowser;");
  const B = w.ArgusBrowser;
  const el = w.document.getElementById("v");
  B.mount(el);
  for (let i = 0; i < 60 && !el.querySelector(".ab-tab"); i++) await tick();
  const byId = id => el.querySelector(`.ab-tab[data-id="${id}"]`);
  ok(byId("1") && !byId("1").querySelector(".ab-who-b"), "the user's own tab has no badge");
  ok(byId("2").querySelector(".ab-who-b") && byId("2").classList.contains("ab-agent") && !byId("2").querySelector(".ab-live"), "an idle Argus tab has a still badge");
  ok(byId("3").querySelector(".ab-who-b.live .ab-live") && byId("3").classList.contains("ab-working"), "a tab Argus works in pulses");
  ok(/working in this tab/.test(byId("3").querySelector(".ab-who-b").title), "its badge says Argus is working there");
  ok(byId("4").querySelector(".ab-who-b.you") && byId("4").classList.contains("ab-yours"), "a tab the user took over shows a hand");
  const stage = el.querySelector(".ab-stage");
  ok(stage && !stage.classList.contains("locked"), "the page isn't locked while Argus works");
  const take = el.querySelector(".ab-take");
  ok(!!take, "Take over is offered on the tab in front");
  if (take) { take.click(); await tick(); }
  ok(took[0] === true, "Take over asks for the tab in front");
  const hand = el.querySelector(".ab-hand");
  ok(!!hand && /this tab/.test(el.querySelector(".ab-pt").textContent), "after Take over: hand back, worded per tab");
  const css = fs.readFileSync(path.join(dist, "browser.css"), "utf8");
  ok(/\.ab-who-b\s*\{/.test(css) && /\.ab-tab\.ab-working/.test(css) && /\.ab-who-b\.you/.test(css), "browser.css styles the badges");
  if (fails) { console.log(fails + " failed"); process.exit(1); }
  console.log("all coop checks passed");
})();
