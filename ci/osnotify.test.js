// Notifications in the shell (OS shell plan step 6, frontend/dist/osnotify.js) in jsdom: node ci/osnotify.test.js.
// A "notified" event slides a toast in at the top right; the rail's bell counts unseen ones and opens the history
// panel (NotifyHistory merged with live ones, newest first); clicking opens the chat it came from; Clear empties it.
// Desktop mode off: no toasts, no bell.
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
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Finn", current: true, signed_in: true }] };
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

const fire = (w, e) => (w.__ev.notified || []).forEach(f => f(e));

(async () => {
  const w = await load(true), d = w.document;
  for (let i = 0; i < 100 && !d.querySelector("#osRail .or-bell"); i++) await tick();
  await tick(100);
  const bell = d.querySelector("#osRail .or-bell");
  ok(!!bell && bell.nextElementSibling && bell.nextElementSibling.classList.contains("or-badge"), "the rail has a bell above the account badge");
  ok(bell.classList.contains("has") && bell.dataset.n === "3", "it counts the notifications not seen yet (3 in history)");

  let opened = "";
  w.openChat = id => { opened = id; };
  fire(w, { id: "x1", kind: "task", title: "Argus finished", body: "Deployed to staging.", chat: "c7", at: new Date().toISOString() });
  await tick(40);
  const toasts = () => [...d.querySelectorAll("#osToasts .ostoast")];
  ok(toasts().length === 1 && /Argus finished/.test(toasts()[0].textContent) && /Deployed to staging/.test(toasts()[0].textContent), "a notification slides in as a toast");
  ok(bell.dataset.n === "4", "the bell counts it");
  fire(w, { id: "x1", kind: "task", title: "Argus finished", at: new Date().toISOString() }); await tick();
  ok(toasts().length === 1 && bell.dataset.n === "4", "the same notification twice shows once");
  for (let i = 2; i <= 5; i++) fire(w, { id: "x" + i, kind: "job", title: "Job " + i, at: new Date().toISOString() });
  await tick(260);
  ok(toasts().length === 3 && /Job 5/.test(toasts()[0].textContent), "at most three toasts, newest on top");
  toasts()[0].click(); await tick(260);
  ok(toasts().length === 2, "clicking a toast dismisses it");
  toasts()[0].querySelector(".ot-x").click(); await tick(260);
  ok(toasts().length === 1, "the x dismisses one");
  fire(w, { id: "x9", kind: "task", title: "Open me", chat: "c9", at: new Date().toISOString() }); await tick(40);
  toasts()[0].click(); await tick(80);
  ok(opened === "c9", "clicking opens the chat it came from");

  bell.click(); await tick(80);
  const P = d.getElementById("osNotes");
  ok(P && !P.hidden && P.getAttribute("role") === "dialog", "the bell opens the panel");
  ok(!bell.classList.contains("has"), "opening it marks everything seen");
  const rows = [...P.querySelectorAll(".on-r")];
  ok(rows.length === 9 && /Open me/.test(rows[0].textContent) && /backup-notes/.test(rows[rows.length - 1].textContent), "live ones and history, newest first (" + rows.length + ")");
  ok([...P.querySelectorAll(".on-h")].map(h => h.textContent).join(",") === "Today,Earlier", "grouped Today and Earlier");
  w.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Escape" })); await tick();
  ok(P.hidden, "Esc closes the panel");
  w.ArgusNotes.open(); await tick(40);
  P.querySelector(".on-clear").click(); await tick(40);
  ok(!P.querySelector(".on-r") && /No notifications/.test(P.textContent) && (await w.go.main.App.NotifyHistory()).length === 0, "Clear empties it, here and in the history");
  d.body.dispatchEvent(new w.MouseEvent("pointerdown", { bubbles: true })); await tick();
  ok(P.hidden, "a click outside closes it");
  w.localStorage.clear();

  const APPS = "terminal|files|browser|music|video|bots|settings|memory|jobs|schedule|accounts|connector|connectors|mcp|doctor|learn|phone|archive";
  const bad = fs.readdirSync(dist).filter(f => f.endsWith(".js") && f !== "appwin.js").flatMap(f => fs.readFileSync(path.join(dist, f), "utf8").split("\n")
    .map((l, i) => new RegExp(`view (===|!==) "(${APPS})"`).test(l) && !/viewShown|Dock\.kind/.test(l) ? f + ":" + (i + 1) : "").filter(Boolean));
  ok(!bad.length, "no view === checks for apps that open as windows (use viewShown): " + bad.join(", "));
  fire(w, { id: "z2", kind: "task", title: "Toast then panel", at: new Date().toISOString() }); await tick(40);
  w.ArgusNotes.open(); await tick(300);
  ok(!d.querySelector("#osToasts .ostoast"), "opening the panel clears the toasts");

  const w2 = await load(false), d2 = w2.document;
  for (let i = 0; i < 60 && !d2.querySelector("#avatar"); i++) await tick();
  await tick(200);
  fire(w2, { id: "y", kind: "task", title: "Hi", at: new Date().toISOString() }); await tick(40);
  ok(!d2.getElementById("osToasts") && !d2.querySelector(".or-bell"), "Desktop mode off: no toast, no bell");
  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
