// jsdom test: the error card after a gateway outage (benchmark 2026-12-15 #16). Eight failed attempts used to draw
// eight identical "Argus can't reach Argus" rows over the card. Now: one plain line, one Retry, and the attempts
// (the same one folded with a ×N count) only behind Details.
// Run: NODE_PATH=<jsdom> node ci/outagecard.test.js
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

  if (typeof w.show === "function") { w.show("work"); await tick(80); }
  await w.eval(`sendText("open the flights page", [], [])`); await tick(40);
  const line = "Argus can't reach the model gateway. Check your internet connection, then try again.";
  const failures = Array.from({ length: 8 }, () => ({ name: "Argus", message: line }));
  w.fire("error", { message: line, detail: "No model could answer:\n• Argus: dial tcp: no such host", kind: "model", failures });
  await tick(60);
  const card = [...d.querySelectorAll("#log .msg.argus")].pop().querySelector(".card.err") || [...d.querySelectorAll("#log .card.err")].pop();
  ok(!!card, "an error card is drawn");
  const vis = el => el && w.getComputedStyle(el).display !== "none" && (!el.closest(".errmore") || w.getComputedStyle(el.closest(".errmore")).display !== "none");
  const text = card.querySelector(".msgtext").textContent;
  ok(!/can't reach Argus\b/.test(text), "the line names the gateway, not the app twice: " + text);
  const buttons = [...card.querySelectorAll(".actions button")].map(b => b.textContent.trim());
  ok(buttons.filter(b => /Retry/.test(b)).length === 1, "one Retry: " + buttons.join(", "));
  const rows = card.querySelectorAll(".fails > div");
  ok(rows.length === 1 && /×8/.test(rows[0].textContent), "eight same attempts fold into one row with ×8 (" + rows.length + " rows)");
  ok(!vis(card.querySelector(".fails")), "the attempts are hidden until Details");
  const det = [...card.querySelectorAll(".actions button")].find(b => /Details/.test(b.textContent));
  ok(!!det && det.title === "8 attempts", "Details says how many attempts");
  det.click(); await tick(10);
  ok(vis(card.querySelector(".fails")) && vis(card.querySelector("pre")), "Details opens the attempts and the raw text");
  // one failure with no raw text beyond the line: no Details at all
  w.fire("error", { message: "The model gateway took too long to answer. Try again.", detail: "The model gateway took too long to answer. Try again.", kind: "model", failures: [{ name: "Argus", message: "x" }] });
  await tick(40);
  const one = [...d.querySelectorAll("#log .card.err")].pop();
  ok(![...one.querySelectorAll(".actions button")].some(b => /Details/.test(b.textContent)), "a single attempt with nothing more has no Details");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
