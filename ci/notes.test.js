// The task note and the answer review on screen (app.js, pure_notes.go events task_note and review), in jsdom.
// Run: NODE_PATH=<jsdom> node ci/notes.test.js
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
      w.CSS = w.CSS || { escape: v => String(v).replace(/[^\w-]/g, c => "\\" + c) }; // jsdom has no CSS.escape
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  if (typeof w.show === "function") { w.show("work"); await tick(80); }
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  w.eval("S.prefs = Object.assign({}, S.prefs || {}, { show_steps: true })"); // the note's row is a step detail (benchmark #12)
  await w.eval('sendText("Prove that n^2 - n is even", [], [])'); await tick(30);
  const XSS = '<img src=x onerror="window.__xss=1">';
  w.fire("task_note", { note: "Goal: prove n^2 - n is even " + XSS + "\nPlan: 1. factor\nDone when: every integer" }); await tick(20);
  const tn = last().querySelector(".verifynote.tasknote");
  ok(tn && tn.querySelector("details") && !tn.querySelector("details").open, "the task note shows folded");
  ok(tn && /Task note/.test(tn.textContent) && /prove n\^2 - n is even/.test(tn.querySelector("summary").textContent), "its summary is the goal");
  ok(tn && /Done when: every integer/.test(tn.querySelector("pre").textContent), "the whole note is inside");
  w.fire("review", { state: "running", round: 1 }); await tick(20);
  ok(/Reviewing the answer/.test(d.body.textContent), "a running review says so");
  w.fire("review", { state: "fix", round: 1, issues: [{ where: "step 2", problem: "divides by n - 1, zero at n = 1" }, { problem: "assumes n is even " + XSS }] }); await tick(20);
  const rv = last().querySelector(".verifynote.areview");
  ok(rv && /sent the answer back: 2 problems/.test(rv.textContent) && rv.querySelectorAll("li").length === 2 && /step 2/.test(rv.querySelector("li b").textContent), "a review that sends the answer back lists what it found");
  w.fire("review", { state: "running", round: 2 }); await tick(10);
  w.fire("review", { state: "pass", round: 2 }); await tick(20);
  ok(/Answer reviewed/.test(last().querySelector(".verifynote.areview").textContent), "the second review passes in the same place");
  w.fire("review", { state: "skipped", round: 3 }); await tick(10);
  ok(!w.__xss && !d.querySelector(".verifynote img"), "nothing from a note or an issue runs or injects markup");
  ok(!errs.length, "no script errors: " + errs.join("; "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
