// OS shell (docs/design/OS-SHELL-PLAN.md) steps 1 and 2 in jsdom: run with jsdom on NODE_PATH, node ci/osshell.test.js.
// 1. Desktop mode on: the frosted border layers and the earth wallpaper are drawn; off: nothing changes.
// 2. The rail: mark, workspaces 1-9 and 0, Chat/Terminal/Files/Browser and +, badge, power. Opening an app marks
//    the workspace, Ctrl+2 switches to an empty workspace (Home), Ctrl+1 brings the app back, power opens the picker.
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

(async () => {
  const w = await load(true), d = w.document, root = d.documentElement;
  for (let i = 0; i < 100 && !d.querySelector("#osRail"); i++) await tick();
  ok(root.classList.contains("os-desktop"), "Desktop mode: <html> gets os-desktop");
  ok(!!d.getElementById("osWall") && !!d.getElementById("osTint"), "frosted border layers are drawn");
  ok(/earth-graphite/.test(root.style.getPropertyValue("--os-wall")), "wallpaper is the Look's earth (Night Lights by default)");
  const rail = d.getElementById("osRail");
  ok(!!rail && root.classList.contains("os-rail"), "the rail is on the desktop");
  ok(rail && rail.querySelectorAll("[data-ws]").length === 10 && rail.querySelector('[data-ws="0"]'), "workspaces 1-9 and 0");
  ok(rail && ["chat", "terminal", "files", "browser"].every(a => rail.querySelector(`[data-app=${a}]`)) && rail.querySelector(".or-more"), "Chat, Terminal, Files, Browser and +");
  ok(rail && rail.querySelector(".or-badge") && rail.querySelector(".or-power"), "user badge and power button");
  ok(rail && rail.querySelector('[data-ws="1"]').classList.contains("on"), "workspace 1 is current at first");
  await tick(80);
  rail.querySelector("[data-app=terminal]").click(); await tick(60);
  ok(w.eval("view") === "terminal", "Terminal opens from the rail");
  ok(rail.querySelector("[data-app=terminal]").classList.contains("on"), "Terminal shows as the open app");
  ok(rail.querySelector('[data-ws="1"]').classList.contains("has"), "workspace 1 gets its dot");
  key(w, "2"); await tick(60);
  ok(rail.querySelector('[data-ws="2"]').classList.contains("on") && w.eval("view") === "home", "Ctrl+2: an empty workspace shows Home");
  ok(!rail.querySelector('[data-ws="2"]').classList.contains("has"), "an empty workspace has no dot");
  key(w, "1"); await tick(60);
  ok(w.eval("view") === "terminal", "Ctrl+1 brings workspace 1's Terminal back");
  ok(/"cur":"1"/.test(w.localStorage.getItem("argus.os.ws.u1") || ""), "workspaces are saved per user");
  rail.querySelector(".or-power").click(); await tick(120);
  ok(!!d.querySelector(".userpick"), "power opens the user picker");

  const w2 = await load(false), d2 = w2.document;
  for (let i = 0; i < 60 && !d2.querySelector("#avatar"); i++) await tick();
  await tick(100);
  ok(!d2.documentElement.classList.contains("os-desktop") && !d2.getElementById("osRail"), "Desktop mode off: the normal window, no rail");
  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
