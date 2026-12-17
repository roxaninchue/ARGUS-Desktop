// Typing stays light (Dec 2026, "typing took forever"): node ci/typingperf.test.js.
// The Argus orb redrew 20-30 times a second while you typed, and with software rendering each frame re-blurs the
// frosted panels, so keys waited behind it. It now holds still while you type and stops while Argus is quiet.
// The Home box measures itself once a frame, not on every key.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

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
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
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
  const w = await load(), d = w.document;
  for (let i = 0; i < 100 && typeof w.particleOrbSVG !== "function"; i++) await tick();
  await tick(200);
  // One orb on the page, counting its attribute writes.
  const svg = d.createElementNS("http://www.w3.org/2000/svg", "svg");
  d.body.append(svg);
  let writes = 0;
  const set = w.Element.prototype.setAttribute;
  w.Element.prototype.setAttribute = function (k, v) { if (this.parentNode === svg) writes++; return set.call(this, k, v); };
  w.particleOrbSVG(svg, 120);
  await tick(100); writes = 0; await tick(400);
  ok(writes > 0, `the orb turns when nothing is happening (${writes} writes in 400 ms)`);

  // Typing: a key every 100 ms for 800 ms.
  w.dispatchEvent(new w.KeyboardEvent("keydown", { key: "a", bubbles: true }));
  await tick(20); writes = 0;
  for (let i = 0; i < 8; i++) { w.dispatchEvent(new w.KeyboardEvent("keydown", { key: "a", bubbles: true })); await tick(100); }
  ok(writes === 0, `the orb holds still while you type (${writes} writes)`);
  await tick(1700); writes = 0; await tick(300);
  ok(writes > 0, `it turns again after you stop (${writes} writes)`);

  // Quiet (quiet.js): no drawing at all, then it picks up when Argus wakes.
  const realOn = w.ArgusQuiet && w.ArgusQuiet.on;
  ok(!!realOn, "quiet.js is loaded");
  w.ArgusQuiet.on = () => true;
  w.dispatchEvent(new w.CustomEvent("argus-quiet", { detail: { quiet: true } }));
  await tick(100); writes = 0; await tick(400);
  ok(writes === 0, `the orb stops while Argus is quiet (${writes} writes)`);
  w.ArgusQuiet.on = realOn;
  w.dispatchEvent(new w.CustomEvent("argus-quiet", { detail: { quiet: false } }));
  await tick(300); writes = 0; await tick(300);
  ok(writes > 0, `it picks up when Argus wakes (${writes} writes)`);
  w.Element.prototype.setAttribute = set;

  // The Home box: measuring is once a frame, and a short line isn't measured.
  const home = fs.readFileSync(path.join(dist, "home.js"), "utf8");
  ok(/addEventListener\("input", \(\) => \{ if \(!fitQ\) fitQ = requestAnimationFrame\(fit\); \}\)/.test(home), "home.js: the box measures itself once a frame");
  ok(!/addEventListener\("input", fit\)/.test(home), "home.js: no measuring on every key");

  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
