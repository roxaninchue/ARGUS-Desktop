// jsdom test: Argus behaves like an app, not a web page (0.24.3, native.js + native.css).
// Live 29 Nov 2026: a double click on empty space highlighted the whole message box.
// Run: npm i jsdom (anywhere on NODE_PATH), then node ci/native.test.js
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

// ---- wiring ----
const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
const links = [...html.matchAll(/<link rel="stylesheet" href="([^"]+)">/g)].map(m => m[1]);
ok(links[links.length - 1] === "native.css", "native.css is the last stylesheet (nothing re-enables selection after it)");
const scripts = [...html.matchAll(/<script src="([^"]+)"><\/script>/g)].map(m => m[1]);
ok(scripts.indexOf("native.js") >= 0 && scripts.indexOf("native.js") < scripts.indexOf("app.js"), "native.js loads before app.js");

const css = fs.readFileSync(path.join(dist, "native.css"), "utf8");
ok(/html,\s*body\s*\{[^}]*user-select:\s*none/.test(css), "the window selects nothing by default");
ok(/textarea[\s\S]*?\.md,[\s\S]*?pre,[\s\S]*?user-select:\s*text/.test(css), "fields, replies and code stay selectable");
ok(/-webkit-user-drag:\s*none/.test(css) && /overscroll-behavior:\s*none/.test(css), "no dragging pictures out, no rubber-band scroll");

// ---- behaviour in a page ----
const dom = new JSDOM(`<!doctype html><body>
  <div id="empty" style="height:200px"></div>
  <div class="md" id="reply"><p id="para">The bridge listens on 127.0.0.1:8765.</p></div>
  <textarea id="ta">hello</textarea>
  <a id="link" href="https://example.com"><img id="pic" src="x.png"></a>
  <button id="btn">Send</button>
</body>`, { runScripts: "dangerously", url: "http://argus.test/" });
const w = dom.window, d = w.document;
w.eval(fs.readFileSync(path.join(dist, "native.js"), "utf8"));

const fire = (target, type, init, Ctor) => { const ev = new (Ctor || w.Event)(type, Object.assign({ bubbles: true, cancelable: true }, init)); target.dispatchEvent(ev); return ev.defaultPrevented; };
const key = (target, k, mods) => fire(target, "keydown", Object.assign({ key: k }, mods || {}), w.KeyboardEvent);
const mouse = (target, type, init) => fire(target, type, init, w.MouseEvent);

ok(mouse(d.getElementById("empty"), "mousedown", { detail: 2 }), "double click on empty space selects nothing");
ok(mouse(d.getElementById("btn"), "mousedown", { detail: 2 }), "double click on a button selects nothing");
ok(!mouse(d.getElementById("para"), "mousedown", { detail: 2 }), "double click in a reply still selects a word");
ok(!mouse(d.getElementById("ta"), "mousedown", { detail: 2 }), "double click in the message box still selects a word");
ok(!mouse(d.getElementById("empty"), "mousedown", { detail: 1 }), "a single click is left alone");
ok(fire(d.getElementById("empty"), "selectstart"), "no selection starts on empty space");
ok(!fire(d.getElementById("para"), "selectstart"), "selection starts in a reply");

ok(key(d.body, "r", { ctrlKey: true }), "Ctrl+R doesn't reload");
ok(key(d.body, "F5"), "F5 doesn't reload");
ok(key(d.body, "p", { ctrlKey: true }), "Ctrl+P doesn't print");
ok(key(d.body, "u", { ctrlKey: true }), "Ctrl+U doesn't show the source");
ok(key(d.body, "s", { metaKey: true }), "Cmd+S doesn't save the page");
ok(key(d.body, "=", { ctrlKey: true }) && key(d.body, "-", { ctrlKey: true }) && key(d.body, "0", { ctrlKey: true }), "Ctrl +/-/0 don't zoom the window");
ok(key(d.body, "I", { ctrlKey: true, shiftKey: true }), "Ctrl+Shift+I doesn't open the inspector");
ok(key(d.body, "a", { ctrlKey: true }), "Ctrl+A on the window selects nothing");
ok(!key(d.getElementById("ta"), "a", { ctrlKey: true }), "Ctrl+A in the message box selects its text");
ok(!key(d.getElementById("ta"), "c", { ctrlKey: true }) && !key(d.getElementById("ta"), "v", { ctrlKey: true }) && !key(d.getElementById("ta"), "z", { ctrlKey: true }), "copy, paste and undo work in fields");
ok(!key(d.body, "Tab", { ctrlKey: true }) && !key(d.body, "m", { ctrlKey: true, shiftKey: true }), "app shortcuts (Ctrl+Tab, Ctrl+Shift+M) are untouched");
ok(!key(d.body, "k", { ctrlKey: true }), "other Ctrl keys are left to the app");

ok(fire(d.body, "wheel", { ctrlKey: true }, w.WheelEvent), "Ctrl+wheel doesn't zoom the window");
ok(!fire(d.body, "wheel", {}, w.WheelEvent), "plain scrolling works");

ok(fire(d.getElementById("pic"), "dragstart"), "pictures don't drag out");
ok(fire(d.getElementById("link"), "dragstart"), "links don't drag out");

ok(fire(d.getElementById("empty"), "contextmenu", {}, w.MouseEvent), "no browser menu (Back, Reload, Inspect) on the window");
ok(!fire(d.getElementById("ta"), "contextmenu", {}, w.MouseEvent), "the message box keeps cut / copy / paste");
const r = d.createRange(); r.selectNodeContents(d.getElementById("para")); w.getSelection().removeAllRanges(); w.getSelection().addRange(r);
ok(!fire(d.getElementById("para"), "contextmenu", {}, w.MouseEvent), "selected reply text keeps Copy");
const own = d.getElementById("btn"); own.addEventListener("contextmenu", e => e.preventDefault());
ok(fire(own, "contextmenu", {}, w.MouseEvent), "an app menu (its own preventDefault) still wins");

console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
