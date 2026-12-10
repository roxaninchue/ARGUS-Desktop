// A failing backend no longer floods unhandled rejections from the 4 s job poll, and a rejection nobody caught is
// shown to the user once instead of vanishing. Run: NODE_PATH=<jsdom> node ci/rejections.test.js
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
  const unhandled = [];
  w.addEventListener("unhandledrejection", e => unhandled.push(String(e.reason && e.reason.message || e.reason)));
  const api = w.eval("API()"), realJobs = api.Jobs;
  api.Jobs = async () => "Job 1 [running] npm run dev";
  await w.eval("refreshJobCount()");
  const jc = d.querySelector("#jobCount");
  ok(!jc || /1/.test(jc.textContent), "job count shows running jobs: " + (jc && jc.textContent));
  api.Jobs = async () => { throw new Error("backend down"); };
  let threw = false;
  try { await w.eval("refreshJobCount()"); } catch (e) { threw = true; }
  await tick(30);
  ok(!threw && !unhandled.some(m => /backend down/.test(m)), "a failing Jobs() call is caught by the poll");
  ok(!jc || /1/.test(jc.textContent), "the last count stays when a poll fails");
  api.Jobs = realJobs;
  // jsdom doesn't raise unhandledrejection itself, so send the event the browser would.
  const reject = reason => { const ev = new w.Event("unhandledrejection", { cancelable: true }); ev.reason = reason; w.dispatchEvent(ev); };
  reject(new w.Error("save failed: disk full"));
  await tick(60);
  const hint = d.querySelector("#hint");
  ok(hint && /disk full/.test(hint.textContent), "an uncaught rejection is shown to the user: " + (hint && hint.textContent));
  hint.textContent = "";
  reject(new w.Error("save failed: disk full"));
  await tick(60);
  ok(!/disk full/.test(hint.textContent), "the same message within 30 s isn't shown twice");
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("Error " + (e && e.stack || e)); process.exit(1); });
