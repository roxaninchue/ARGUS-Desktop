// jsdom checks for the 0.26.3 retest (the owner, 2026-11-30): the Design frame names its design
// (/__d/<id>/), the orb is SVG on Linux even when WebKitGTK says it is a Mac, and the folder
// chip is kept clear of the centred switcher.
// Run: npm i jsdom (anywhere on NODE_PATH), then node ci/retest0263.test.js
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
      Object.defineProperty(w.navigator, "userAgent", { get: () => "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Safari/605.1.15" });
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

  // 1. The Design frame reads the design's own folder.
  w.eval('D = { base: "http://localhost:4000", target: { kind: "file", path: "index.html" }, current: { id: "abc123" }, versions: [] }');
  const u = w.eval("frameURL(0)"), v = w.eval("frameURL(2)");
  ok(u.startsWith("http://localhost:4000/__d/abc123/index.html?"), "a library design's frame is /__d/<id>/<page>: " + u);
  ok(/__v=2/.test(v) && v.includes("/__d/abc123/"), "versions too: " + v);
  w.eval('D = { base: "http://localhost:4000", target: { kind: "file", path: "site/a b.html" }, versions: [] }');
  ok(w.eval("frameURL(0)").startsWith("http://localhost:4000/site/a%20b.html?"), "a plain folder preview keeps its URL");

  // 2. The orb: the OS from Go decides, not the user agent (WebKitGTK says Macintosh).
  w.eval('S.info = Object.assign({}, S.info, { os: "linux" }); S.desktop = Object.assign({}, S.desktop || {}, { os: "linux" })');
  ok(w.eval("orbAsSVG()") === true, "Linux from Go: SVG orb, whatever the user agent says");
  w.eval('S.info.os = "darwin"; S.desktop.os = "darwin"');
  ok(w.eval("orbAsSVG()") === false, "a real Mac keeps the canvas orb");
  w.eval('S.info.os = "linux"; S.desktop.os = "linux"');
  const cv = d.createElement("canvas"); cv.className = "oborb obmini"; cv.style.width = cv.style.height = "72px";
  d.body.append(cv); w.particleOrb(cv, 72); await tick(80);
  ok(!cv.isConnected && !!d.querySelector("svg.oborb"), "the setup header's orb is drawn as SVG on Linux");

  // 3. The folder chip has a width limit and the whole path as its title.
  const css = fs.readFileSync(path.join(dist, "rails.css"), "utf8");
  ok(/#folder\.chip \{[^}]*max-width: var\(--folder-max/.test(css) && /#folderName \{[^}]*text-overflow: ellipsis/.test(css), "folder chip shrinks with an ellipsis");
  ok(/fitFolder/.test(fs.readFileSync(path.join(dist, "shell.js"), "utf8")), "shell.js keeps it left of the switcher");

  ok(!errs.filter(e => !/getContext|Not implemented/.test(e)).length, "no script errors" + (errs.length ? ": " + errs.slice(0, 3).join(" | ") : ""));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
