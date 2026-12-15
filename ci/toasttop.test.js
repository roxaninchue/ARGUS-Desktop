// jsdom test: toasts never sit on the header icons. Their stack starts 12px below the lowest thing the top bar draws
// (icons, the plan pill under the avatar) and the overview rail's header buttons. Run: NODE_PATH=<jsdom> node ci/toasttop.test.js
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
  // jsdom has no layout: give the header, an icon, the plan pill under the avatar and a rail button real boxes.
  const box = (el, top, bottom) => { if (el) el.getBoundingClientRect = () => ({ top, bottom, left: 1000, right: 1040, width: 40, height: bottom - top }); };
  const top = d.querySelector("#top");
  Object.defineProperty(top, "offsetParent", { get: () => d.body });
  box(top, 0, 60);
  for (const el of top.querySelectorAll("*")) box(el, 12, 48);
  const pill = d.createElement("span"); top.append(pill); box(pill, 50, 66);
  w.toast("Google is connected", "ok"); await tick(20);
  const px = () => parseInt(d.documentElement.style.getPropertyValue("--toast-top"), 10);
  ok(px() === 78, "toasts start 12px below the lowest thing the header draws (the plan pill at 66): " + px());
  let rail = d.querySelector("#overviewRail"); if (!rail) { rail = d.createElement("aside"); rail.id = "overviewRail"; d.body.append(rail); }
  for (const el of rail.querySelectorAll("button")) box(el, 400, 430);
  const x = d.createElement("button"); rail.append(x); box(x, 79, 107);
  w.toast("Saved", "ok"); await tick(20);
  ok(px() === 119, "and below the overview rail's header buttons when they sit under the bar: " + px());
  const far = d.createElement("button"); rail.append(far); box(far, 300, 330);
  w.toast("Saved again", "ok"); await tick(20);
  ok(px() === 119, "rail buttons further down never push toasts: " + px());
  pill.remove(); x.remove(); far.remove();
  w.toast("One more", "ok"); await tick(20);
  ok(px() === 72, "without the pill it follows the bar's own bottom: " + px());
  const css = [...d.querySelectorAll("style")].map(s => s.textContent).join("\n");
  ok(/#toasts\s*\{[^}]*top:\s*var\(--toast-top/.test(css) && /#noteToasts\s*\{[^}]*top:\s*var\(--toast-top/.test(css), "both toast stacks read the measured offset");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
