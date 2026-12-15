// Launcher search (OS shell plan step 5, frontend/dist/launcher.js) in jsdom: node ci/launcher.test.js with jsdom on NODE_PATH.
// Ctrl+Space and the rail mark open it; it finds apps, settings and actions, chats by title and by message content;
// Enter opens the top result; arrows move; no match offers "Ask ARGUS", which sends the query in Chat; Esc closes.
// Desktop mode off: Ctrl+Space does nothing and there is no launcher.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

async function load(desktop) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600; w.__desktop = desktop;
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
const key = (w, k) => w.dispatchEvent(new w.KeyboardEvent("keydown", { key: k, ctrlKey: true, bubbles: true }));

const space = (w, t) => (t || w).dispatchEvent(new w.KeyboardEvent("keydown", { key: " ", code: "Space", ctrlKey: true, bubbles: true }));
const type = async (w, inp, v) => { inp.value = v; inp.dispatchEvent(new w.Event("input", { bubbles: true })); await tick(20); };
const enter = (w, inp, k = "Enter") => inp.dispatchEvent(new w.KeyboardEvent("keydown", { key: k, bubbles: true }));

(async () => {
  const w = await load(true), d = w.document;
  for (let i = 0; i < 100 && !d.querySelector("#osRail"); i++) await tick();
  await tick(150);
  space(w); await tick(60);
  const L = d.getElementById("osLaunch"), inp = L && L.querySelector(".ol-in");
  ok(L && !L.hidden && d.activeElement === inp, "Ctrl+Space opens the launcher with the cursor in it");
  ok(L.querySelectorAll(".ol-r").length >= 5 && /Chat/.test(L.querySelector(".ol-r").textContent), "empty query lists apps, Chat first");
  enter(w, inp, "Escape"); await tick();
  ok(L.hidden, "Esc closes it");
  d.querySelector("#osRail .or-mark").click(); await tick(60);
  ok(!L.hidden, "the rail's ARGUS mark opens it");

  await type(w, inp, "term");
  ok(/Terminal/.test(L.querySelector(".ol-r.on").textContent), "\"term\": Terminal is the top result");
  enter(w, inp); await tick(120);
  const term = d.getElementById("aw-terminal");
  ok(L.hidden && term && !term.classList.contains("wm-hidden"), "Enter opens it: the Terminal window");

  space(w); await tick(40);
  await type(w, inp, "wallpaper");
  const heads = [...L.querySelectorAll(".ol-h")].map(h => h.textContent);
  ok(heads.includes("Settings and actions") && /Change wallpaper/.test(L.querySelector(".ol-r.on").textContent), "\"wallpaper\" finds Change wallpaper under Settings and actions");
  enter(w, inp); await tick(150);
  const set = d.getElementById("aw-settings");
  ok(set && !set.classList.contains("wm-hidden") && /Appearance/.test(set.textContent), "it opens Settings at Appearance");

  space(w); await tick(80);
  await type(w, inp, "add account");
  ok(/Add account/.test(L.querySelector(".ol-r.on").textContent), "\"add account\" finds the action");
  await type(w, inp, "float"); await tick(40);
  ok([...L.querySelectorAll(".ol-h")].some(h => h.textContent === "Chats") && /Float Rounding/.test(L.textContent), "chats are found by title");
  await type(w, inp, "postgres 16"); await tick(260);
  ok([...L.querySelectorAll(".ol-h")].some(h => h.textContent === "In messages") && /Postgres 16 container/.test(L.textContent), "chats are found by what was said in them");
  { const m = [...L.querySelectorAll(".ol-r")].find(r => /Postgres 16 container/.test(r.querySelector(".ol-t").textContent));
    ok(m && m.querySelector(".ol-d").textContent === "You · Set up a Postgres container", "a message row says who said it and where (" + (m ? m.querySelector(".ol-d").textContent : "none") + ")"); }
  await type(w, inp, "p"); await type(w, inp, "po"); await type(w, inp, "zzzqx"); await tick(260);
  ok(![...L.querySelectorAll(".ol-h")].some(h => h.textContent === "In messages"), "a slow answer for an older query is dropped");

  const rows = () => [...L.querySelectorAll(".ol-r")];
  ok(rows().length === 1 && rows()[0].classList.contains("ol-ask") && /Ask ARGUS: zzzqx/i.test(rows()[0].textContent), "no match: the only row is Ask ARGUS");
  await type(w, inp, "settings");
  const first = L.querySelector(".ol-r.on");
  enter(w, inp, "ArrowDown"); await tick();
  ok(L.querySelector(".ol-r.on") !== first, "arrow down moves the selection");
  enter(w, inp, "ArrowUp"); await tick();
  ok(L.querySelector(".ol-r.on") === first, "arrow up moves it back");
  { const ad = () => inp.getAttribute("aria-activedescendant");
    ok(inp.getAttribute("role") === "combobox" && inp.getAttribute("aria-controls") === L.querySelector("[role=listbox]").id && ad() === first.id && first.id, "the input names the selected row (aria-activedescendant)");
    enter(w, inp, "ArrowDown"); await tick();
    ok(ad() === L.querySelector(".ol-r.on").id && ad() !== first.id, "aria-activedescendant follows the arrow keys");
    enter(w, inp, "ArrowUp"); await tick(); }
  ok(rows().pop().classList.contains("ol-ask"), "with matches, Ask ARGUS is the last row");

  let sent = "";
  const orig = w.go.main.App.Send; w.go.main.App.Send = async function (t) { sent = typeof t === "string" ? t : JSON.stringify(t); return orig ? orig.apply(this, arguments) : null; };
  await type(w, inp, "zzzqx what is the weather");
  enter(w, inp); await tick(250);
  ok(L.hidden && (/zzzqx what is the weather/.test(sent) || /zzzqx what is the weather/.test(d.querySelector("#log") ? d.querySelector("#log").textContent : "")), "Ask ARGUS sends the query in Chat");

  // Typing in the launcher draws one list per keystroke, not one per section.
  space(w); await tick(40);
  let draws = 0; const mo = new w.MutationObserver(m => draws += m.length); mo.observe(L.querySelector(".ol-out"), { childList: true });
  await type(w, inp, "s"); await type(w, inp, "se"); await type(w, inp, "set");
  mo.disconnect();
  ok(draws <= 6, "three keystrokes redraw the list three times (" + draws + " mutations)");
  space(w); await tick(); ok(L.hidden, "Ctrl+Space again closes it");

  const w2 = await load(false), d2 = w2.document;
  for (let i = 0; i < 60 && !d2.querySelector("#avatar"); i++) await tick();
  await tick(100); space(w2); await tick(60);
  ok(!d2.getElementById("osLaunch"), "Desktop mode off: Ctrl+Space opens no launcher");
  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
