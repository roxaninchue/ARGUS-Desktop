// Benchmark 2026-12-15 #12 jsdom test: the task note was printed in full in the chat before the first action. The
// plan is internal: its row shows only with Settings › Show steps on, and a reply that opens by repeating the note
// shows from after it (nothing of it flashes while it streams). A reply that only looks like a plan stays.
// Run: NODE_PATH=<jsdom> node ci/plannote.test.js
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
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  const note = "Goal: read the text the dynamic loading page shows after Start\nKind: web\nPlan: 1. open the page 2. press Start 3. read the text\nDone when: the loaded text is quoted\nStatus: the loaded text is quoted — open";
  await w.eval('sendText("what text does the dynamic loading page show", [], [])'); await tick(30);
  w.fire("task_note", { note }); await tick(20);
  ok(!last().querySelector(".verifynote.tasknote"), "no task note row with Show steps off");
  // the model repeats the note, streaming, then answers
  w.fire("delta", "**Goal:** read the text the dynamic loading page shows after Start\n"); await tick(40);
  ok(!/Goal/.test(last().querySelector(".md").textContent), "nothing of the note shows while it streams");
  w.fire("delta", "**Plan:**\n1. open the page\n2. press Start\nDone when: the loaded text is quoted\n\n"); await tick(40);
  w.fire("delta", "The page shows **Hello World!** after Start."); await tick(40);
  w.fire("done", { seconds: 4 }); await tick(60);
  const md = last().querySelector(".md").textContent;
  ok(/Hello World!/.test(md) && !/Goal|Plan|Done when|open the page/.test(md), "the reply shows from after the note: " + md.trim());
  // Show steps on: the note's row is there, folded
  w.eval("S.prefs = Object.assign({}, S.prefs || {}, { show_steps: true })");
  await w.eval('sendText("and on the second example?", [], [])'); await tick(30);
  w.fire("task_note", { note }); await tick(20);
  const tn = last().querySelector(".verifynote.tasknote");
  ok(tn && tn.querySelector("details") && !tn.querySelector("details").open, "with Show steps on the note is a folded row");
  // a reply that is a plan the user asked for, with another goal, stays whole
  w.fire("delta", "Goal: lose 2 kg by March\nPlan:\n1. walk daily\n\nThat is a steady pace."); await tick(20);
  w.fire("done", { seconds: 1 }); await tick(60);
  ok(/lose 2 kg/.test(last().querySelector(".md").textContent), "a plan with another goal is not taken for the note");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
