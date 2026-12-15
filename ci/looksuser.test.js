// The look (and with it the desktop wallpaper) is per in-app user (frontend/dist/looks.js): "argus.look.<user>",
// with "argus.look" as the computer's last choice for the first paint and for users who never chose one.
// Run with jsdom on NODE_PATH: node ci/looksuser.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
async function load(user, seed) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600; w.__desktop = true;
      w.__users = { show: false, current: user, users: [{ id: "u1", name: "Kofi", current: user === "u1", signed_in: true }, { id: "u2", name: "Sam", current: user === "u2", signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      Object.entries(seed).forEach(([k, v]) => w.localStorage.setItem(k, v));
      w.eval(mock);
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  await new Promise(r => setTimeout(r, 200));
  return w;
}
(async () => {
  // u1 never chose a look: keeps the computer's (aurora), now under their own key.
  const a = await load("u1", { "argus.look": "aurora", "argus.look.u2": "dawn" });
  ok(a.document.documentElement.dataset.look === "aurora", "a user without a look of their own keeps the computer's last one");
  ok(a.localStorage.getItem("argus.look.u1") === "aurora", "...copied to their own key");
  a.ArgusLooks.set("mission");
  ok(a.localStorage.getItem("argus.look.u1") === "mission" && a.localStorage.getItem("argus.look.u2") === "dawn", "choosing a look saves it for this user only");
  // u2 has their own: the computer's last choice (another user's) doesn't apply to them.
  const b = await load("u2", { "argus.look": "mission", "argus.look.u1": "mission", "argus.look.u2": "dawn" });
  ok(b.document.documentElement.dataset.look === "dawn" && /earth-dawn/.test(b.getComputedStyle(b.document.documentElement).getPropertyValue("--earth") + b.document.documentElement.style.getPropertyValue("--os-wall")), "another user keeps their own look and wallpaper");
  b.ArgusLooks.set("");
  ok(b.localStorage.getItem("argus.look.u2") === "classic" && b.document.documentElement.dataset.look === undefined, "Classic is saved per user too");
  // No user known (single-user Argus): the shared key, as before.
  const c = await load("", { "argus.look": "daylight" });
  ok(c.document.documentElement.dataset.look === "daylight", "with no user, the shared key is used as before");
  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
