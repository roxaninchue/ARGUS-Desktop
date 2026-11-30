// jsdom checks for 0.26.1: the notify ask goes away when the work ends (and stops blocking the
// composer), the orb can be drawn as SVG (Linux WebKitGTK), and Sign in with a code shows the code.
// Run: npm i jsdom (anywhere on NODE_PATH), then node ci/fixes0261.test.js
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
  let codeState = null;
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.CSS = w.CSS || { escape: s => String(s) };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      const A = w.go.main.App, raw = {
        PermAsk: async kind => ({ kind, ask: kind === "notify", reason: "This may take a while. Argus can tell you when it's done, even if the window is closed.", allow: "Notify me", deny: "Not now" }),
        AccountSignInCode: async () => { codeState = { code: "ABCD-EFGH", url: "https://e/device", full: "https://e/device?code=ABCD-EFGH" }; return codeState; },
        AccountState: async () => ({ signed_in: false, online: true, login: { email: true, google: true, github: false }, pending: codeState ? "code" : "", code: codeState }),
      };
      w.go.main.App = new Proxy(A, { get: (t, k) => raw[k] || t[k] });
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  // 1. The notify ask: shown while working, gone when the work is done.
  w.eval('show("work")'); await tick(100);
  const g = w.Perms.gate("notify", "", d.querySelector("#log .col"));
  await tick(50);
  ok(!!d.querySelector(".permask"), "notify ask shows during a long task");
  (w.__ev.done || []).forEach(f => f({ seconds: 40 }));
  await tick(400);
  ok(!d.querySelector(".permask"), "it goes away when the task is done");
  ok((await g) === false, "the ask resolves (the composer isn't blocked)");

  // 2. The orb as SVG.
  const cv = d.createElement("canvas"); cv.className = "hmorb"; cv.style.width = cv.style.height = "56px";
  d.body.append(cv); w.orbToSVG(cv, 56); await tick(80);
  const svg = d.querySelector("svg.hmorb");
  ok(!!svg && !cv.isConnected, "orb canvas swapped for SVG");
  ok(svg && svg.querySelectorAll("rect").length === 60 && svg.style.width === "56px", "SVG orb keeps its size and draws its dots");
  ok(svg && /^[0-9.]+$/.test(svg.querySelector("rect").getAttribute("x") || ""), "dots have positions");

  // 3. Sign in with a code.
  w.eval('show("signin")'); await tick(200);
  const btn = [...d.querySelectorAll(".obtn")].find(b => /with a code/.test(b.textContent));
  ok(!!btn, "Sign in with a code is offered");
  if (btn) { btn.click(); await tick(300); }
  ok(/ABCD-EFGH/.test((d.querySelector(".devcode") || {}).textContent || ""), "the code is shown to approve");

  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
