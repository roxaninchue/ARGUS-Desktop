// Finn, 2026-12-12: close_view closes an app; the browser's last tab closes the browser; the new browser tools have
// their own step lines. Run: node ci/closeview.test.js (jsdom on NODE_PATH).
//  - views.js listens for view:close: in Desktop mode the app's window closes (AppWin.close), else the chat comes
//    back when that view is on screen; the chat itself is never closed, and a view not on screen is left alone.
//  - browser.js: closing the only tab calls ArgusViews.close("browser"); closing one of two doesn't.
//  - steps.js: browser_swipe, browser_watch, browser_tabs and close_view read as plain steps, live and finished.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const root = path.join(__dirname, ".."), dist = path.join(root, "frontend", "dist");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const J = o => JSON.stringify(o);

// ---- steps.js
const S = require("../frontend/dist/steps.js");
const live = [
  ["browser_swipe", { direction: "left", ref: 5 }, "Swiping left on [5] in the browser"],
  ["browser_swipe", { direction: "up" }, "Swiping up in the browser"],
  ["browser_swipe", { direction: "sideways" }, "Swiping in the browser"],
  ["browser_watch", { seconds: 30 }, "Watching the browser's page for 30s"],
  ["browser_watch", {}, "Watching the browser's page for 20s"],
  ["browser_watch", { seconds: 9999 }, "Watching the browser's page for 120s"],
  ["browser_tabs", {}, "Checking the browser's tabs"],
  ["browser_tabs", { action: "close", ids: ["a", "b", "c"] }, "Closing 3 browser tabs"],
  ["browser_tabs", { action: "close", ids: ["a"] }, "Closing a browser tab"],
  ["close_view", { view: "browser" }, "Closing Browser"],
];
for (const [n, a, want] of live) { const got = S.describe(n, J(a)); ok(got === want, `live ${n} ${J(a)}: ${got}`); }
const row = (n, a, r) => { const x = S.row(n, J(a), r); return (x.verb + " " + x.obj).trim(); };
ok(row("browser_swipe", { direction: "left" }, "Swiped left on the page; it scrolled.").startsWith("Swiped left"), "swipe row: " + row("browser_swipe", { direction: "left" }, "Swiped"));
ok(row("browser_watch", { seconds: 10 }, "Watched x").startsWith("Watched the browser's page"), "watch row: " + row("browser_watch", { seconds: 10 }, "Watched"));
ok(row("browser_tabs", {}, "3 tab(s):").startsWith("Checked the browser's tabs"), "tabs row: " + row("browser_tabs", {}, ""));
ok(row("close_view", { view: "music" }, "Closed Music.").startsWith("Closed Music"), "close_view row: " + row("close_view", { view: "music" }, ""));

// ---- the page
async function load() {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600;
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  return w;
}
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

(async () => {
  const w = await load();
  for (let i = 0; i < 100 && !(w.__ev && w.__ev["view:close"]); i++) await tick();
  const handlers = (w.__ev && w.__ev["view:close"]) || [];
  ok(handlers.length > 0, "views.js listens for view:close");
  ok(typeof w.eval("ArgusViews.close") === "function", "ArgusViews.close exists");
  const fire = id => handlers.forEach(f => f(id));
  w.eval(`window.__shown = []; window.__realShow = show; show = function (v, a) { window.__shown.push([v, a]); };`);

  // Desktop mode: the app's window closes.
  w.eval(`window.__realAW = window.AppWin; window.__closed = []; window.AppWin = { handles: v => v === "browser" || v === "music", appOf: v => v, close: id => window.__closed.push(id) };`);
  fire("browser");
  ok(J(w.eval("window.__closed")) === J(["browser"]), "Desktop mode: close_view browser closes the Browser window: " + J(w.eval("window.__closed")));
  ok(w.eval("window.__shown.length") === 0, "…and switches no page");
  fire("chat");
  ok(J(w.eval("window.__closed")) === J(["browser"]) && w.eval("window.__shown.length") === 0, "the chat is never closed");

  // Not Desktop mode: the view on screen goes back to the chat; one not on screen is left alone.
  w.eval(`window.AppWin = { handles: () => false, close: id => window.__closed.push(id) }; window.__closed.length = 0;`);
  w.eval(`view = "music"`);
  fire("music");
  ok(J(w.eval("window.__shown")) === J([["work", null]]) || (w.eval("window.__shown.length") === 1 && w.eval("window.__shown[0][0]") === "work"), "the view on screen goes back to the chat: " + J(w.eval("window.__shown")));
  w.eval("window.__shown.length = 0");
  fire("browser");
  ok(w.eval("window.__shown.length") === 0 && w.eval("window.__closed.length") === 0, "a view not on screen is left alone");
  w.eval(`view = "work"; window.AppWin = window.__realAW;`);

  // ---- browser.js: the last tab closes the browser.
  const src = fs.readFileSync(path.join(dist, "browser.js"), "utf8");
  const m = src.match(/if \(ev\.target\.closest\("\.ab-tx"\)\) \{([\s\S]*?)afterNav\(\); return;\s*\}/);
  ok(!!m, "browser.js has the tab close handler");
  if (m) {
    // Run the handler's body with stand-ins: st (tabs), api(), take, afterNav, ArgusViews.
    const body = m[1];
    const runClose = async (nTabs) => {
      const calls = [];
      const fn = new Function("st", "api", "take", "afterNav", "window", "ArgusViews", "el", "queuedFrame",
        "return (async () => {" + body + " afterNav(); return 'nav'; })();");
      const AV = { close: id => { calls.push("views.close:" + id); return true; } };
      const r = await fn({ tabs: Array.from({ length: nTabs }, (_, i) => ({ id: "t" + i })) },
        () => ({ BrowserCloseTab: async id => { calls.push("closeTab:" + id); return {}; } }),
        () => calls.push("take"), () => calls.push("afterNav"), { ArgusViews: AV }, AV, { dataset: { id: "t0" } }, null);
      return { r, calls };
    };
    const one = await runClose(1);
    ok(J(one.calls) === J(["closeTab:t0", "take", "views.close:browser"]), "the only tab: closes it, then closes the browser: " + J(one.calls));
    const two = await runClose(2);
    ok(J(two.calls) === J(["closeTab:t0", "take", "afterNav"]) && !two.calls.some(c => c.startsWith("views.close")), "one of two tabs: the browser stays: " + J(two.calls));
  }

  if (fails) { console.log(fails + " failure(s)"); process.exit(1); }
  console.log("all close_view checks passed");
  process.exit(0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
