// jsdom test for 0.26 Designs (designs.js): the Designs panel lists every design, opening one
// loads its own chat, the "design" event after a turn opens the design Argus worked on (not
// the one on screen before), leaving Design goes back to the chat you came from, and with no
// design open the canvas is a gallery.
// Run: npm i jsdom (anywhere on NODE_PATH), then node ci/designs.test.js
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
  // The fake backend's designs.
  const lib = {
    items: [
      { id: "aaa", name: "Summer Poster", folder: "/home/u/.argus/designs/summer-poster", path: "index.html", where: "Designs", updated: "09:02", at: 3, format: "Poster A4", scratch: true },
      { id: "bbb", name: "Flyer", folder: "/home/u/Desktop", path: "flyer.html", where: "~/Desktop", updated: "Yesterday", at: 2 },
    ],
    cur: "",
    opened: [],
  };
  const dv = () => ({ base: "http://127.0.0.1:1", target: lib.cur ? { kind: "file", path: lib.items.find(x => x.id === lib.cur).path } : {}, files: [], tracked: [], versions: [], mode: "page",
    current: lib.cur ? Object.assign({}, lib.items.find(x => x.id === lib.cur), { current: true }) : undefined });
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.CSS = w.CSS || { escape: s => String(s).replace(/["\\]/g, "\\$&") };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      const A = w.go.main.App;
      const raw = {};
      raw.Designs = async () => lib.items.map(x => Object.assign({}, x, { current: x.id === lib.cur }));
      raw.Design = async () => dv();
      raw.OpenDesign = async id => { lib.cur = id; lib.opened.push(id); const it = lib.items.find(x => x.id === id); return { design: dv(), conv: { id: "design-" + id, folder: it.folder, messages: id === "aaa" ? [{ role: "user", content: "make a summer poster" }, { role: "assistant", content: "Done." }] : [] } }; };
      raw.RenameDesign = async (id, nm) => { lib.items.find(x => x.id === id).name = nm; return raw.Designs(); };
      raw.RemoveDesign = async id => { lib.items = lib.items.filter(x => x.id !== id); if (lib.cur === id) lib.cur = ""; return raw.Designs(); };
      w.go.main.App = new Proxy(A, { get: (t, k) => raw[k] || t[k] });
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  ok(!!w.DESIGNS, "designs.js loaded");

  // Into Design with nothing open: the panel and the gallery.
  w.eval('convId = "main"');
  w.eval('show("design")'); await tick(200);
  ok(!!d.querySelector(".design.studio .dlib"), "Designs panel beside the canvas");
  ok(d.querySelectorAll(".dlrow").length === 2, "every design is listed");
  ok(!!d.querySelector("#dstage .dgallery") && d.querySelectorAll(".dgcard").length === 3, "no design open: a gallery with New design");
  ok(!!d.querySelector("#drdesigns"), "the rail has a Designs button");

  // Search.
  const q = d.querySelector(".dlsearch input"); q.value = "fly"; q.oninput(); await tick();
  ok(d.querySelectorAll(".dlrow").length === 1 && d.querySelector(".dlrow .dlname").textContent.includes("Flyer"), "search filters the list");
  q.value = ""; q.oninput(); await tick();

  // Open a design from the list: its page and its own chat.
  d.querySelector('.dlrow[data-id="aaa"]').click(); await tick(200);
  ok(w.eval("convId") === "design-aaa", "opening a design opens its own chat");
  ok(d.querySelector('.dlrow[data-id="aaa"]').classList.contains("on"), "the open design is marked in the list");
  ok(!d.querySelector("#dstage .dgallery"), "the canvas shows the design, not the gallery");
  ok(/Summer Poster/.test((d.querySelector("#dtarget .pk") || {}).textContent || ""), "the picker names the design");
  ok(/make a summer poster/.test(d.querySelector("#log").textContent), "its chat shows its own history");

  // A turn worked on another design: Design follows it.
  (w.__ev.design || []).forEach(f => f({ id: "bbb", name: "Flyer", created: true, target: { kind: "file", path: "flyer.html" } }));
  await tick(250);
  ok(w.eval("convId") === "design-bbb" && lib.cur === "bbb", "the design event opens the design Argus worked on");
  ok(!!d.querySelector("#log .dhello"), "an empty design chat says what it is about");

  // Leaving Design goes back to the chat you came from.
  w.eval('show("work")'); await tick(250);
  ok(w.eval("convId") === "main", "leaving Design returns to the main chat");
  ok(w.eval("view") === "work", "and to the chat view");

  // From the chat view, the event offers to open that design.
  (w.__ev.design || []).forEach(f => f({ id: "aaa", name: "Summer Poster", created: false, target: { kind: "file", path: "index.html" } }));
  await tick(100);
  const card = [...d.querySelectorAll(".card.confirm")].pop();
  ok(card && /Summer Poster/.test(card.textContent), "the chat card names the design");
  card.querySelector(".yes").click(); await tick(300);
  ok(w.eval("view") === "design" && w.eval("convId") === "design-aaa", "Open Design opens that design and its chat");

  // Rename.
  w.DESIGNS.refresh(); await tick(100);
  const row = d.querySelector('.dlrow[data-id="aaa"]');
  row.querySelector(".dlacts .btn").click(); await tick();
  const inp = d.querySelector(".dlrename"); ok(!!inp, "rename field");
  inp.value = "Poster v2"; inp.onkeydown({ key: "Enter", stopPropagation() {} }); await tick(100);
  ok(d.querySelector('.dlrow[data-id="aaa"] .dlname').textContent.includes("Poster v2"), "renamed in the list");

  // A design's chat opened from elsewhere (notifications, search) opens in Design.
  w.eval('show("work")'); await tick(250);
  w.eval('openChat("design-bbb")'); await tick(300);
  ok(w.eval("view") === "design" && w.eval("convId") === "design-bbb", "openChat of a design chat opens the design");

  const bad = errs.filter(e => /designs\.js|DESIGNS|dlib|dlrow/.test(e));
  ok(!bad.length, "no errors from designs.js" + (bad.length ? ": " + bad[0] : ""));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
