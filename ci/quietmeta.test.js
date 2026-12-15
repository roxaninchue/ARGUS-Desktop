// jsdom test: the plain chat keeps plumbing out of sight. No token counts on the live card, no "N tool calls"
// receipt under a reply unless Settings › Show steps is on, and the receipt still shows with it on.
// Run: NODE_PATH=<jsdom> node ci/quietmeta.test.js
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
  const setSteps = v => w.eval(`S.prefs = Object.assign({}, S.prefs || {}, { show_steps: ${v} })`);
  const turn = async q => {
    await w.eval(`sendText(${JSON.stringify(q)}, [], [])`); await tick(30);
    w.fire("tokens", { in: 12100, out: 48 });
    w.fire("tool", { id: q, name: "file_read", args: '{"path":"/home/a/notes.md"}' }); await tick(1100);
  };
  const done = async () => {
    w.fire("done", { seconds: 1.4, receipt: [{ tool: "file_read", on: "notes.md", outcome: "done", ok: true, seconds: 0.04 }], receipt_line: "1 tool call · 0.0s" });
    await tick(60);
  };
  setSteps(false);
  await turn("read my notes");
  const meta = () => [...d.querySelectorAll("#log .work .wmeta")].map(e => e.textContent).join(" | ");
  ok(!/\bin \d|\bout \d|tokens/.test(meta()), "no token counts on the live card: " + meta());
  await done();
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  ok(last() && !last().querySelector(".receipt"), "no tool-call receipt under a plain reply");
  setSteps(true);
  await turn("read them again");
  await done();
  ok(last() && last().querySelector(".receipt") && /1 tool call/.test(last().querySelector(".receipt summary").textContent), "the receipt shows with Show steps on");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
