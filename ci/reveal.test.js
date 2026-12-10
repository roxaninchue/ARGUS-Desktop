// jsdom test (v0.19.7): every password field gets a show/hide eye. (Its "What happened" checks went with the
// 27 Nov 2026 redesign, which removed that panel.) Run: node ci/reveal.test.js (jsdom on NODE_PATH)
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
      w.__startSignedOut = true; // the sign-in gate has the password field
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  // Sign-in page: the password field gets an eye that toggles it.
  w.eval('show("signin")'); await tick(300);
  const pw = d.querySelector('input[name="password"]');
  const eye = pw && pw.parentElement.querySelector(".pweye");
  ok(!!eye && pw.parentElement.classList.contains("pwbox"), "sign-in password has an eye");
  eye.click(); await tick(10);
  ok(pw.type === "text" && eye.getAttribute("aria-pressed") === "true", "eye shows the password");
  eye.click(); await tick(10);
  ok(pw.type === "password", "eye hides it again");
  // A field added later is covered too.
  const late = d.createElement("input"); late.type = "password"; d.body.append(late); await tick(30);
  ok(late.parentElement.classList.contains("pwbox"), "fields added later get an eye");
  // The "What happened" panel under replies went with the 27 Nov 2026 redesign (whathappened.js removed); its
  // checks went with it. The trace is still recorded by the backend (trace_app.go).
  ok(!errs.length, "no page errors" + (errs.length ? ": " + errs.slice(0, 3).join(" | ") : ""));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL crashed: " + (e && e.stack || e)); process.exit(1); });
