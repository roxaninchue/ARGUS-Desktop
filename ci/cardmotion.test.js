// jsdom test: a card that appears in or leaves the chat grows or shrinks over 200 ms instead of moving the chat in one
// frame (2026-12-15 review, item 14), and is instant with Reduce motion. Run: NODE_PATH=<jsdom> node ci/cardmotion.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  const M = w.ArgusMotion;
  ok(typeof M.grow === "function" && typeof M.dismiss === "function", "ArgusMotion has grow and dismiss");
  // jsdom can't animate: a stub that records keyframes and finishes when told, like a real Animation.
  const runs = [];
  w.Element.prototype.animate = function (frames, opts) { const a = { frames, opts, onfinish: null, oncancel: null, finish() { this.onfinish && this.onfinish(); } }; runs.push(a); return a; };
  M.enabled = true;

  if (typeof w.newChat === "function") await w.newChat(); await tick(150);
  // A connect card arrives: it grows from nothing instead of pushing the chat down in one frame.
  w.fire("connector_reauth", { id: "google", name: "Google" }); await tick(60);
  const card = [...d.querySelectorAll(".card.conn")].pop();
  const g = runs.find(a => a.frames[0].height === "0px" && a.frames[0].opacity === 0);
  ok(card && g && g.opts.duration === 200, "a chat card grows in over 200 ms from 0 px");
  ok(g && ["paddingTop", "marginTop", "borderTopWidth"].every(k => k in g.frames[0] && k in g.frames[1]), "it grows its padding, margin and border too (no 1-frame step at the end)");
  if (g) g.finish();
  ok(card.style.overflow === "", "overflow is restored once it has grown");

  // Dismissed: it shrinks to nothing, stays until the shrink ends, then leaves; a second tap does nothing more.
  runs.length = 0;
  card.querySelector(".conn-x").click();
  ok(card.isConnected && runs.length === 1 && runs[0].frames[1].height === "0px" && runs[0].opts.fill === "forwards", "the X shrinks the card to 0 px first");
  card.querySelector(".conn-x").click();
  ok(runs.length === 1, "a second tap while it leaves starts nothing new");
  runs[0].finish();
  ok(!card.isConnected, "and it leaves once the shrink ends");

  // "Not now" does the same.
  w.fire("connector_suggest", { id: "google", name: "Google", action: "connect", reason: "x" }); await tick(60);
  const c2 = [...d.querySelectorAll(".card.conn")].pop(); runs.length = 0;
  c2.querySelector(".no").click();
  ok(c2.isConnected && runs.length === 1, "Not now shrinks the card too");
  runs[0].finish(); ok(!c2.isConnected, "and removes it after");

  // Reduce motion: instant, nothing animates.
  M.enabled = false; runs.length = 0;
  w.fire("connector_reauth", { id: "google", name: "Google" }); await tick(60);
  const c3 = [...d.querySelectorAll(".card.conn")].pop();
  c3.querySelector(".conn-x").click();
  ok(runs.length === 0 && !c3.isConnected, "with Reduce motion a card appears and leaves at once");
  // A page that can't animate at all also just removes it.
  M.enabled = true; delete w.Element.prototype.animate;
  const lone = d.createElement("div"); d.body.append(lone); M.dismiss(lone);
  ok(!lone.isConnected, "without element.animate, dismiss removes at once");

  // Every chat card kind uses it: no card in the chat is removed in one frame any more.
  const files = ["connectors.js", "apps.js", "browser.js", "app.js", "designs.js", "agents.js", "specialists.js"];
  const raw = files.filter(f => /\bcard\.remove\(\)/.test(fs.readFileSync(path.join(dist, f), "utf8")));
  ok(raw.length === 0, "no chat card is removed without the shrink: " + raw.join(", "));
  const app = fs.readFileSync(path.join(dist, "app.js"), "utf8"), con = fs.readFileSync(path.join(dist, "connectors.js"), "utf8");
  ok((app.match(/ArgusMotion\.grow\(card\)/g) || []).length >= 3 && /ArgusMotion\.grow\(card\)/.test(con) && /ArgusMotion\.grow\(card\)/.test(fs.readFileSync(path.join(dist, "designs.js"), "utf8")),
    "update, design, approval and connect cards all grow in");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
