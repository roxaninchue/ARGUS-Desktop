// Argus_Loop.md, Stopping partway jsdom test: a turn that stopped or failed after changing things lists what it
// changed under the reply (stoppartway.go sends it as "changed"); one that changed nothing shows no list.
// Run: NODE_PATH=<jsdom> node ci/stoppartway.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0; const n0 = () => n;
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
  await w.eval('sendText("build it", [], [])'); await tick(20);
  w.fire("stopped", { resumable: true, changed: ["Writing site/index.html (site/index.html)", "Running a command (npm run build)"] }); await tick(20);
  let n = last().querySelector(".stopchanges");
  ok(!!n, "a stop after changes lists them");
  ok(n && /2 changes, nothing undone/.test(n.querySelector("summary").textContent), "the summary counts them: " + (n && n.querySelector("summary").textContent));
  ok(n && n.querySelectorAll("li").length === 2 && /npm run build/.test(n.textContent), "each change is a line");
  ok(n && !n.open, "it starts folded");

  await w.eval('sendText("again", [], [])'); await tick(20);
  w.fire("stopped", { resumable: true }); await tick(20);
  ok(!last().querySelector(".stopchanges"), "a stop with no changes shows no list");

  await w.eval('sendText("deploy", [], [])'); await tick(20);
  w.fire("error", { message: "Stopped after 40 steps without finishing.", kind: "steps", changed: ["<b>x</b>"] }); await tick(20);
  n = last().querySelector(".stopchanges");
  ok(n && /1 change,/.test(n.textContent), "an early error lists its changes too");
  ok(n && !n.querySelector("b") && /<b>x<\/b>/.test(n.querySelector("li").textContent), "a change line is text, never markup");

  ok(!errs.length, "no script errors: " + errs.slice(0, 3).join(" | "));
  console.log(`${n0() - fails}/${n0()} passed`);
  process.exit(fails ? 1 : 0);
})();
