// jsdom test for edgeguard.js (run: node ci/edgeguard.test.js, jsdom on NODE_PATH). Finn, 2026-12-10: "I have the
// app in full screen, and I just can't click the chat box. When I try to, nothing happens."
// Desktop mode launches fullscreen and frameless. The Wails runtime marks a resize edge against window.outerHeight,
// which WebKitGTK can leave at the pre-fullscreen 780px, so a press low on a 1080px screen was taken as a resize and
// preventDefault'd: the chat box never got the caret. The Wails handlers below are copied from the v2 runtime
// (v2/internal/frontend/runtime/desktop/main.js).
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const WAILS = `
window.wails = { flags: { enableResize: true, borderThickness: 6, defaultCursor: null } };
function setResize(c) { document.documentElement.style.cursor = c || window.wails.flags.defaultCursor; window.wails.flags.resizeEdge = c; }
window.addEventListener('mousedown', e => { if (window.wails.flags.resizeEdge) { window.__resized = window.wails.flags.resizeEdge; e.preventDefault(); } });
window.addEventListener('mousemove', e => {
  if (!window.wails.flags.enableResize) return;
  if (window.wails.flags.defaultCursor == null) window.wails.flags.defaultCursor = document.documentElement.style.cursor;
  const r = window.outerWidth - e.clientX < 6, l = e.clientX < 6, t = e.clientY < 6, b = window.outerHeight - e.clientY < 6;
  if (!l && !r && !t && !b && window.wails.flags.resizeEdge !== undefined) setResize();
  else if (r && b) setResize('se-resize'); else if (l && b) setResize('sw-resize'); else if (l && t) setResize('nw-resize');
  else if (t && r) setResize('ne-resize'); else if (l) setResize('w-resize'); else if (t) setResize('n-resize');
  else if (b) setResize('s-resize'); else if (r) setResize('e-resize');
});`;
function page(w, h, sw, sh, ow, oh) {
  const dom = new JSDOM(`<!doctype html><html><head><script>${WAILS}</script></head><body><textarea id="input"></textarea>
    <script>${fs.readFileSync(path.join(dist, "edgeguard.js"), "utf8")}</script></body></html>`, {
    runScripts: "dangerously", pretendToBeVisual: true,
    beforeParse(win) {
      Object.defineProperty(win, "innerWidth", { value: w, configurable: true }); Object.defineProperty(win, "innerHeight", { value: h, configurable: true });
      Object.defineProperty(win, "outerWidth", { value: ow, configurable: true }); Object.defineProperty(win, "outerHeight", { value: oh, configurable: true });
      Object.defineProperty(win, "screen", { value: { width: sw, height: sh }, configurable: true });
    } });
  return dom.window;
}
function press(win, x, y) {
  const ta = win.document.getElementById("input"), o = { bubbles: true, cancelable: true, clientX: x, clientY: y, buttons: 1 };
  ta.dispatchEvent(new win.MouseEvent("mousemove", o));
  const cursor = win.document.documentElement.style.cursor;
  const md = new win.MouseEvent("mousedown", o); ta.dispatchEvent(md);
  return { prevented: md.defaultPrevented, cursor, edge: win.wails.flags.resizeEdge };
}
{ // fullscreen 1920x1080, outer size stale at the launch window's 1180x780
  const win = page(1920, 1080, 1920, 1080, 1180, 780);
  const r = press(win, 1000, 1004); // the chat box in Finn's screenshot
  ok(!r.prevented && !win.__resized, "fullscreen: a press on the chat box low on the screen reaches it (not taken as a resize)");
  ok(!r.cursor || r.cursor === "", "fullscreen: no resize cursor over the chat box");
  ok(!press(win, 1917, 1077).prevented, "fullscreen: even the real screen corner isn't a resize edge");
}
{ // a normal frameless window (F11 out of fullscreen): real edges still resize
  const win = page(1180, 780, 1920, 1080, 1180, 780);
  ok(press(win, 1178, 400).prevented, "windowed: the right edge still resizes");
  ok(press(win, 600, 777).prevented, "windowed: the bottom edge still resizes");
  ok(!press(win, 600, 700).prevented, "windowed: the chat box above the edge takes the press");
}
{ // windowed but outer size stale and smaller than the page: only the page's real edge counts
  const win = page(1400, 900, 1920, 1080, 1180, 780);
  ok(!press(win, 1300, 850).prevented, "stale outer size: a point inside the page isn't an edge");
}
ok(/<script src="edgeguard.js"><\/script>/.test(fs.readFileSync(path.join(dist, "index.html"), "utf8")), "index.html loads edgeguard.js");
console.log(`${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
