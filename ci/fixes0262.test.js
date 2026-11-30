// jsdom checks for 0.26.2 (the bake sale test, 2026-11-30):
//   1. Send in a design's chat works after opening the design left an ask card behind
//      (a Cloud run's notify ask was wiped with the old chat and blocked every Send).
//   2. An ask still on screen is pointed at, never a silent no-op.
//   3. DESIGNS.open stays a function after the Designs panel toggles (New design called it).
//   4. The "design:open" event (open_view design) opens that design with its own chat.
//   5. The preview's "rendered" report reaches Go; a thumbnail's doesn't.
//   6. reveal.js shows content a reveal-on-scroll page hid, and reports what drew.
//   7. The landing-page template shows its reveals on its own when the observer never fires.
// Run: npm i jsdom (anywhere on NODE_PATH), then node ci/fixes0262.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const root = path.join(__dirname, "..");
const dist = path.join(root, "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

async function app() {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const st = { sent: [], opened: [], rendered: [], cur: "" };
  const items = [
    { id: "bk", name: "Kabulonga Primary School Bake Sale", folder: "/home/f/Documents/Argus-Designs/bake-sale", path: "index.html", where: "Designs", updated: "08:40", at: 2, scratch: true },
    { id: "dl", name: "Downloads report", folder: "/home/f/Downloads", path: "report.html", where: "~/Downloads", updated: "08:10", at: 1 },
  ];
  const dv = () => ({ base: "http://127.0.0.1:1", target: st.cur ? { kind: "file", path: "index.html" } : {}, files: st.cur ? ["index.html"] : [], tracked: [], versions: [], mode: "page",
    current: st.cur ? Object.assign({}, items.find(x => x.id === st.cur), { current: true }) : undefined });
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
        PermAsk: async kind => ({ kind, ask: kind === "notify", reason: "This may take a while. Argus can tell you when it's done.", allow: "Notify me", deny: "Not now" }),
        Designs: async () => items.map(x => Object.assign({}, x, { current: x.id === st.cur })),
        Design: async () => dv(),
        OpenDesign: async id => { st.cur = id; st.opened.push(id); const it = items.find(x => x.id === id); return { design: dv(), conv: { id: "design-" + id, folder: it.folder, messages: [] } }; },
        SendWith: async t => { st.sent.push(t); return "ok"; },
        DesignRendered: async (id, r) => { st.rendered.push([id, r]); },
      };
      w.go.main.App = new Proxy(A, { get: (t, k) => raw[k] || t[k] });
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  return { w, d, st, errs };
}

(async () => {
  {
    const { w, d, st, errs } = await app();
    // 1. A Cloud run acked, its notify ask showed in the main chat, then Design opened the
    //    bake sale design (the chat log was swapped, the card with it).
    w.eval('show("work")'); await tick(100);
    w.Perms.gate("notify", "", d.querySelector("#log .col")); await tick(60);
    ok(!!d.querySelector(".permask"), "notify ask on screen in the main chat");
    (w.__ev.done || []).forEach(f => f({ ack: true }));
    w.eval('show("design")'); await tick(100); // Argus opened Design (open_view), then the design
    await w.DESIGNS.openAndShow("bk"); await tick(150);
    ok(!d.querySelector(".permask"), "the ask went with the old chat");
    d.querySelector("#input").value = "Change the banana bread price to K45 and add a line saying we also take mobile money.";
    d.querySelector("#send").click(); await tick(300);
    ok(st.sent.length === 1 && /K45/.test(st.sent[0]), "Send in the design's chat sends the edit");
    ok(d.querySelectorAll("#log .msg.user").length === 1, "the edit shows as a message");

    // 2. An ask that IS on screen: Send points at it.
    w.eval('busy = false'); w.eval('setBusy(false)');
    const g = w.Perms.gate("notify", "", d.querySelector("#log .col")); await tick(60);
    const before = st.sent.length;
    d.querySelector("#input").value = "and make the heading bigger";
    d.querySelector("#send").click(); await tick(120);
    const card = d.querySelector(".permask");
    ok(card && card.classList.contains("nudge"), "a visible ask is pointed at instead of a silent no-op");
    ok(st.sent.length === before, "and the message waits for the answer");
    card.querySelector(".no").click(); await g; await tick(60);

    // 3. DESIGNS.open survives the panel toggling.
    const rail = d.querySelector("#drdesigns"); if (rail) { rail.click(); rail.click(); }
    ok(typeof w.DESIGNS.open === "function", "DESIGNS.open is still a function after the panel toggles");
    ok(typeof w.DESIGNS.panel === "boolean", "the panel's state lives in DESIGNS.panel");

    // 4. open_view design → "design:open": that design and its chat.
    w.eval('show("work")'); await tick(80);
    st.cur = "";
    (w.__ev["design:open"] || []).forEach(f => f({ id: "bk", name: "Kabulonga Primary School Bake Sale" }));
    await tick(300);
    ok(st.opened[st.opened.length - 1] === "bk", "design:open opens that design");
    ok(w.eval("view") === "design" && w.eval("convId") === "design-bk", "in Design, with the design's own chat");

    // 5. The preview's report reaches Go; a thumbnail's doesn't.
    const stage = d.querySelector("#dstage iframe");
    const thumb = d.querySelector(".dlthumb iframe");
    const fire = src => w.dispatchEvent(new w.MessageEvent("message", { data: { argus: "rendered", page: "/index.html", visible: 9, words: 120, images: 0, revealed: 3 }, source: src }));
    if (thumb) fire(thumb.contentWindow);
    ok(st.rendered.length === 0, "a thumbnail's report is ignored");
    if (stage) fire(stage.contentWindow);
    await tick(30);
    ok(!!stage && st.rendered.length === 1 && st.rendered[0][0] === "bk" && st.rendered[0][1].words === 120, "the canvas preview's report reaches Go with its design");
    ok(!errs.length, "no script errors" + (errs.length ? ": " + errs.slice(0, 2).join(" | ") : ""));
  }

  // 6. reveal.js on a page whose reveals never fire (the observer is dead, as in a scaled preview).
  {
    const tpl = fs.readFileSync(path.join(root, "skills", "landing-page-builder", "assets", "template.html"), "utf8");
    const rjs = fs.readFileSync(path.join(root, "reveal.js"), "utf8");
    const page = tpl.replace(/setTimeout\(\(\) => document\.querySelectorAll\('\.reveal:not\(\.in\)'\)[^\n]*\n/, "")
      .replace("</body>", "<nav class=menu style='position:absolute;opacity:0;transition:opacity .3s'>Menu</nav><script>" + rjs + "</script></body>");
    const dom = new JSDOM(page, { runScripts: "dangerously", pretendToBeVisual: true, beforeParse(w) {
      w.IntersectionObserver = class { observe() {} unobserve() {} disconnect() {} };
      w.Element.prototype.getBoundingClientRect = function () { return { width: 300, height: 40, left: 0, top: 0, right: 300, bottom: 40 }; };
      w.__msgs = []; Object.defineProperty(w, "parent", { value: { postMessage: m => w.__msgs.push(m) } });
    } });
    const w = dom.window;
    await tick(150);
    const els = () => [...w.document.querySelectorAll(".reveal")];
    ok(els().length > 3 && els().every(e => w.getComputedStyle(e).opacity === "0"), "the page starts with its reveals hidden");
    await tick(1800);
    ok(els().every(e => w.getComputedStyle(e).opacity === "1"), "reveal.js shows them");
    ok(w.getComputedStyle(w.document.querySelector("nav.menu")).opacity === "0", "a hidden positioned menu stays hidden");
    const m = w.__msgs.find(x => x.argus === "rendered");
    ok(m && m.words > 20 && m.revealed >= els().length, "it reports what drew");
  }

  // 7. The template on its own: reveals show even when the observer never fires.
  {
    const tpl = fs.readFileSync(path.join(root, "skills", "landing-page-builder", "assets", "template.html"), "utf8");
    const dom = new JSDOM(tpl, { runScripts: "dangerously", pretendToBeVisual: true, beforeParse(w) { w.IntersectionObserver = class { observe() {} unobserve() {} disconnect() {} }; } });
    const w = dom.window;
    await tick(1700);
    ok([...w.document.querySelectorAll(".reveal")].every(e => e.classList.contains("in")), "landing template shows its content without the observer");
  }

  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
