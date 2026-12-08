// perf guard (Dec 2026, docs/PERF.md): typing, splitter drags and scrolling stay cheap in a long chat.
// It loads the real app in jsdom with a thread of 400 rows and counts the expensive work a burst of input causes:
// forced layouts per key, page-wide watcher work per class change, writes per drag frame, blocking wheel listeners.
// A count over budget is a regression: something went back to doing per-event work that should be per-frame.
// Run: NODE_PATH=<jsdom> node ci/perf.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
const read = f => fs.readFileSync(path.join(dist, f), "utf8");

// ---------- static guards (cheap, no DOM) ----------
const js = fs.readdirSync(dist).filter(f => f.endsWith(".js")).map(f => [f, read(f)]);
const css = fs.readdirSync(dist).filter(f => f.endsWith(".css")).map(f => [f, read(f)]);

// 1. Every page-wide subtree MutationObserver is a known one that batches its work (rAF / filter first).
//    Adding a new one means adding it here after making sure it does no per-record selector work.
const WIDE_OK = { "polish.js": 1, "looks.js": 1, "pwreveal.js": 1, "stream.js": 1, "browser.js": 1, "dstudio.js": 1, "theme.js": 1 };
const wide = {};
js.forEach(([f, s]) => {
  const re = /\.observe\(\s*document\.(documentElement|body)\s*,\s*\{[^}]*subtree:\s*true/g;
  const c = (s.match(re) || []).length; if (c) wide[f] = c;
});
Object.entries(wide).forEach(([f, c]) => ok(WIDE_OK[f] === c, `page-wide subtree observer in ${f} is on the reviewed list (${c})`));

// 2. No blocking wheel / touch / scroll listener on the window or document outside the Ctrl-zoom guard.
js.forEach(([f, s]) => {
  const bad = s.split("\n").filter(l => /addEventListener\(\s*["'](wheel|mousewheel|touchmove|touchstart|scroll)["']/.test(l) && /passive:\s*false|,\s*opts\)/.test(l) && !/zoomGuard|guardOn/.test(l) && /^\s*(window\.|document\.)?addEventListener/.test(l));
  ok(!bad.length, `${f}: no always-on blocking wheel/touch/scroll listener on the window` + (bad.length ? " → " + bad[0].trim() : ""));
});

// 3. The chat log skips off-screen rows, and drags turn off glass.
const perfCss = read("perf.css");
ok(/#log \.col > \.msg[^{]*\{[^}]*content-visibility:\s*auto/.test(perfCss), "perf.css: off-screen chat rows use content-visibility:auto");
ok(/contain-intrinsic-size:\s*auto/.test(perfCss), "perf.css: rows remember their real height (contain-intrinsic-size: auto)");
ok(/body\.pg-sizing[^{]*\{[^}]*backdrop-filter:\s*none/.test(perfCss), "perf.css: no backdrop blur while a splitter drags");
ok(/@supports \(overflow-anchor: auto\)\s*\{\s*#log \.col > \.msg/.test(perfCss), "perf.css: content-visibility only where the engine has scroll anchoring (WebKit would jump mid-scroll)");
ok(/#log\.scrolling\s*\{[^}]*mask-image:\s*none/.test(perfCss), "perf.css: the log's fade mask is lifted while it scrolls");
ok(/\.sovl\s*\{[^}]*overflow:\s*hidden/.test(read("polish.css")), "polish.css: the stream overlay is clipped to the reply, so it adds no scroll height");
const links = [...read("index.html").matchAll(/<link rel="stylesheet" href="([^"]+)">/g)].map(m => m[1]);
ok(links.includes("perf.css"), "index.html loads perf.css");

// 4. Descendant :has() on the whole chat pane makes every streamed mutation re-check it; scope them to the composer.
css.forEach(([f, s]) => {
  const bad = (s.match(/\.chatpane:has\((?!\s*>)[^)]*\)/g) || []);
  ok(!bad.length, `${f}: .chatpane:has() is scoped with '>'` + (bad.length ? " → " + bad[0] : ""));
});

// 5. Still step marks aren't visibility-watched (an IntersectionObserver re-checks every target on each scrolled frame).
const duo = read("duo.js");
ok(!/connectedCallback\(\)\s*\{[^}]*io\.observe/.test(duo) && /if \(this\.live && motion\(\)\) \{ if \(io && !this\._io\)/.test(duo), "duo.js: only live emblems are watched for visibility");

// ---------- live checks (jsdom) ----------
(async () => {
  const html = read("index.html");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + read(f).replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + read(f) + "</style>" : "");
  const wheel = [];   // window-level wheel listeners: [passive?]
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      const add = w.addEventListener.bind(w), rem = w.removeEventListener.bind(w);
      w.addEventListener = (t, fn, o) => { if (t === "wheel") wheel.push({ fn, passive: !!(o && o.passive) || !(o && o.passive === false) && false, blocking: !!(o && o.passive === false) }); return add(t, fn, o); };
      w.removeEventListener = (t, fn, o) => { if (t === "wheel") { const i = wheel.findIndex(x => x.fn === fn); if (i >= 0) wheel.splice(i, 1); } return rem(t, fn, o); };
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  const frame = () => new Promise(r => w.requestAnimationFrame(() => r()));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  if (typeof w.show === "function") { w.show("work"); await tick(60); }

  // A long thread: 400 rows, each argus row with a step mark, the way a full day of work looks.
  const col = d.querySelector("#log .col");
  ok(!!col, "chat log is on screen");
  if (col) {
    const rows = [];
    for (let i = 0; i < 400; i++) {
      const m = d.createElement("div");
      m.className = i % 2 ? "msg argus" : "msg user"; m.dataset.at = String(Date.now() - (400 - i) * 600000);
      m.innerHTML = i % 2 ? `<div class="who"><span class="mk"></span></div><div class="step ok"><span class="st"></span><div class="body">ran a thing</div></div><div class="md">answer ${i}</div>` : `<div class="bubble"><span class="utext">question ${i}</span></div>`;
      rows.push(m);
    }
    col.append(...rows);
    await tick(80); await frame(); await frame();
  }

  // ---- typing: no forced layout per key, at most one per frame ----
  const input = d.querySelector("#input");
  let heightReads = 0;
  const desc = Object.getOwnPropertyDescriptor(w.Element.prototype, "scrollHeight");
  Object.defineProperty(input, "scrollHeight", { configurable: true, get() { heightReads++; return desc.get.call(this); } });
  // Count the step-mark liveness walk (polish.js isLive → closest(".work.live…")) caused by typing.
  let liveWalks = 0;
  const closest = w.Element.prototype.closest;
  w.Element.prototype.closest = function (sel) { if (typeof sel === "string" && sel.indexOf(".work.live") >= 0) { liveWalks++; if (liveWalks === 1 && process.env.PERF_TRACE) console.log(new Error().stack); } return closest.call(this, sel); };

  heightReads = 0; liveWalks = 0;
  const text = "make the terminal pane resize smoothly and keep typing instant\nsecond line";
  for (const ch of text) { input.value += ch; input.dispatchEvent(new w.Event("input", { bubbles: true })); }
  ok(heightReads === 0, `typing ${text.length} keys forces no layout before the frame (read scrollHeight ${heightReads}×)`);
  await frame(); await frame();
  ok(heightReads <= 2, `typing measures the box at most once per frame (${heightReads} reads)`);
  ok(liveWalks === 0, `typing doesn't walk the chat's step marks (${liveWalks} liveness checks)`);

  // ---- page-wide watchers: 300 class flips on the composer and a terminal-like subtree cost nothing per flip ----
  liveWalks = 0;
  const ib = d.querySelector(".inbox");
  for (let i = 0; i < 300; i++) ib.classList.toggle("has-text");
  const xt = d.createElement("div"); xt.className = "xterm"; d.body.append(xt);
  let qsa = 0; const QSA = w.Element.prototype.querySelectorAll;
  w.Element.prototype.querySelectorAll = function (s) { qsa++; return QSA.call(this, s); };
  for (let i = 0; i < 300; i++) { const r = d.createElement("div"); r.className = "xterm-row"; r.textContent = "line " + i; xt.append(r); }
  await tick(10); await frame(); await frame();
  w.Element.prototype.querySelectorAll = QSA;
  ok(liveWalks === 0, `300 composer class flips walk no step marks (${liveWalks})`);
  ok(qsa < 20, `300 terminal rows cost no per-row selector scans (${qsa} querySelectorAll calls)`);
  xt.remove();

  // ---- the step marks still follow their work ----
  if (col) {
    const live = d.createElement("div"); live.className = "msg argus"; live.innerHTML = `<div class="work live"><span class="sq"></span></div>`;
    col.append(live); await tick(10); await frame(); await frame();
    const em = live.querySelector("argus-emblem");
    ok(!!em, "a new work card gets its mark");
    ok(!!(em && em.hasAttribute("live")), "a live work card's mark runs");
    live.querySelector(".work").classList.remove("live"); await tick(10); await frame(); await frame();
    ok(!!(em && !em.hasAttribute("live")), "the mark stops when the work ends");
    live.remove();
  }
  w.Element.prototype.closest = closest;

  // ---- regrouping a long thread touches only what changed ----
  if (col) {
    await tick(400); await frame();
    let gmQ = 0; const QS = w.Element.prototype.querySelector;
    w.Element.prototype.querySelector = function (s) { if (typeof s === "string" && s.indexOf(".gm") >= 0) gmQ++; return QS.call(this, s); };
    const last = col.lastElementChild; last.querySelector(".md") && (last.querySelector(".md").textContent += " more");
    await tick(400); await frame(); await frame();
    w.Element.prototype.querySelector = QS;
    ok(gmQ < 10, `a change in the newest row regroups a few rows, not all 400 (${gmQ} meta lookups)`);
  }

  // ---- scrolling the chat: no layout read per scroll event, and #log.scrolling comes and goes ----
  const log = d.querySelector("#log");
  if (log) {
    let reads = 0; const sh = Object.getOwnPropertyDescriptor(w.Element.prototype, "scrollHeight");
    Object.defineProperty(log, "scrollHeight", { configurable: true, get() { reads++; return sh.get.call(this); } });
    for (let i = 0; i < 50; i++) log.dispatchEvent(new w.Event("scroll"));
    ok(reads === 0, `50 scroll events read no layout before the frame (${reads})`);
    ok(log.classList.contains("scrolling"), "the log is marked as scrolling while it moves");
    await frame(); await frame();
    ok(reads <= 2, `then one jump-button check for the frame (${reads})`);
    await tick(400);
    ok(log.classList.contains("scrolling"), "the mark holds between slow wheel notches (no mask flip per notch)");
    await tick(600);
    ok(!log.classList.contains("scrolling"), "the mark clears once scrolling stops");
    delete log.scrollHeight;
  }

  // ---- wheel: nothing blocks scrolling unless Ctrl/Cmd is held ----
  ok(!wheel.some(x => x.blocking), `no blocking wheel listener on the window by default (${wheel.filter(x => x.blocking).length})`);
  w.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Control", ctrlKey: true }));
  ok(wheel.some(x => x.blocking), "holding Ctrl arms the zoom guard");
  const ev = new w.WheelEvent("wheel", { ctrlKey: true, cancelable: true, bubbles: true }); d.body.dispatchEvent(ev);
  ok(ev.defaultPrevented, "Ctrl+wheel still doesn't zoom the window");
  w.dispatchEvent(new w.KeyboardEvent("keyup", { key: "Control" }));
  ok(!wheel.some(x => x.blocking), "releasing Ctrl disarms it");

  // ---- splitter: widths are written once per frame, not once per pointer event ----
  const edge = d.querySelector(".pg-edge");
  if (edge && edge.parentElement) {
    const c = edge.parentElement; let writes = 0;
    const st = c.style; const sp = Object.getOwnPropertyDescriptor(w.CSSStyleDeclaration.prototype, "width");
    if (sp && sp.set) Object.defineProperty(st, "width", { configurable: true, get() { return sp.get.call(this); }, set(v) { writes++; sp.set.call(this, v); } });
    edge.setPointerCapture = () => {};
    const pe = (t, x) => { const e = new w.MouseEvent(t, { bubbles: true, cancelable: true, clientX: x, clientY: 200, button: 0 }); e.pointerId = 1; edge.dispatchEvent(e); };
    pe("pointerdown", 500);
    for (let i = 1; i <= 40; i++) pe("pointermove", 500 - i);
    ok(writes === 0, `40 pointer moves in one frame write no width yet (${writes})`);
    await frame(); await frame();
    ok(writes <= 1, `then one width write for the frame (${writes})`);
    pe("pointerup", 460); await tick(20);
  } else {
    const p = read("panels.js");
    ok(/function wireEdge[\s\S]{0,1600}requestAnimationFrame\(apply\)/.test(p), "panels.js: splitter writes widths once per frame (static check, no column on screen)");
  }

  // ---- terminal refits after a drag pauses, not every frame ----
  ok(/pg-sizing[\s\S]{0,400}setTimeout\(\(\) => \{ settle = 0; fitAndResize\(\); \}/.test(read("terminal.js")), "terminal.js: refits once the splitter pauses");

  // ---- streaming: a slow render backs off ----
  ok(/turn\._cost > 6/.test(read("app.js")), "app.js: long replies back off their re-render when a frame's render is slow");

  const real = errs.filter(e => !/getContext|Not implemented|canvas/i.test(e));
  ok(!real.length, "no script errors" + (real.length ? ": " + real[0].slice(0, 200) : ""));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL crashed: " + (e && e.stack || e)); process.exit(1); });
