// Benchmark 2026-12-15 #19 jsdom test: the model chip changed mid-session (Auto to a small model) with no note. When
// the model that answers is not the one that answered before, the answer says so in one quiet line (with the reason
// when there is one) and the chip's tooltip says what it changed from. The same model again, the first answer, and a
// model the user just picked say nothing.
// Run: NODE_PATH=<jsdom> node ci/modelnote.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, cnt = 0;
const report = () => { console.log(`\n${cnt - fails}/${cnt} passed`); process.exit(fails ? 1 : 0); };
const ok = (cond, msg) => { cnt++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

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

  if (typeof w.show === "function") { w.show("work"); await tick(80); }
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  const turn = async (q, route, note) => {
    await w.eval(`sendText(${JSON.stringify(q)}, [], [])`); await tick(30);
    w.fire("delta", "Done."); w.fire("route", { route, note: note || "" }); w.fire("done", { seconds: 1, route, note: note || "" }); await tick(50);
  };
  await turn("open the first page", "Auto");
  ok(!last().querySelector(".modelnote"), "the first answer says nothing");
  await turn("open the second page", "Auto");
  ok(!last().querySelector(".modelnote"), "the same model again says nothing");
  await turn("open the third page", "Compact", "the first choice was busy");
  const n = last().querySelector(".modelnote");
  ok(n && /Answered by Compact, not Auto/.test(n.textContent), "a different model is named, and what it replaced: " + (n && n.textContent));
  ok(n && /busy/.test(n.textContent), "with the reason");
  ok(d.querySelector("#routeText").textContent === "Compact" && /Changed from Auto to Compact/.test(d.querySelector("#route").title), "the chip shows it and says what it changed from");
  ok(last().querySelectorAll(".modelnote").length === 1, "one line, though route and done both name it");
  w.fire("model", { label: "Large", selection: { auto: false, label: "Large" } }); await tick(20);
  await turn("open the fourth page", "Large");
  ok(!last().querySelector(".modelnote"), "a model the user just picked says nothing");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  report();
})();
