// jsdom test: every logo a row or tile asks for is bundled, Google Contacts and Classroom draw their own marks (they fell
// back to the plain Google G), and near-black marks are lifted on the dark theme. Run: NODE_PATH=<jsdom> node ci/logos.test.js
// The pixel check at 1x and 2x is ci/logos_shots.py.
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
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  const icons = path.join(dist, "icons");
  const has = f => fs.existsSync(path.join(icons, f + ".svg"));
  const S = w.STEPS;
  for (const id of ["gmail", "calendar", "drive", "contacts", "classroom", "youtube", "slack", "spotify", "linear", "google", "github", "notion"]) {
    const l = S.appLogo(id);
    ok(l && has(l.file), `account row logo for ${id} is bundled: ${l && l.file}`);
  }
  ok(S.appLogo("contacts").file === "gcontacts" && S.appLogo("classroom").file === "gclassroom", "Contacts and Classroom draw their own marks, not the plain Google G");
  const cls = S.appInfo("app_run", JSON.stringify({ name: "classroom_list_courses" }));
  ok(cls && cls.id === "classroom" && cls.name === "Google Classroom", "a Classroom call is a Google Classroom row: " + JSON.stringify(cls));
  ok(/icons\/gclassroom\.svg/.test(w.appMark(cls)), "and its row shows the Classroom logo");
  const con = S.appInfo("app_connect", JSON.stringify({ app: "classroom" }));
  ok(con && con.id === "classroom", "connecting Classroom names it too: " + JSON.stringify(con));
  ok(["github", "notion", "linear"].every(id => S.appLogo(id).mono) && !S.appLogo("gmail").mono, "near-black marks (GitHub, Notion, Linear) are lifted in the dark theme; colour marks are not");
  const hub = w.eval("HUB_ICON");
  ok(Object.values(hub).every(f => has(f) && w.eval("BRAND")[f]), "every Apps gallery icon is bundled and known to logo(): " + Object.values(hub).filter(f => !has(f) || !w.eval("BRAND")[f]).join(", "));
  ok(hub.gmail === "gmail" && hub.google_contacts === "gcontacts" && hub.google_classroom === "gclassroom" && hub.youtube === "youtube", "Apps gallery uses each product's own mark where one is bundled");
  const svgs = fs.readdirSync(icons).filter(f => f.endsWith(".svg"));
  const broken = svgs.filter(f => { const t = fs.readFileSync(path.join(icons, f), "utf8"); return !/<svg[\s>]/.test(t) || !/viewBox=/.test(t); });
  ok(broken.length === 0, `all ${svgs.length} bundled logos are SVGs with a viewBox (they scale cleanly at 1x and 2x): ${broken.join(", ")}`);
  const lic = fs.readFileSync(path.join(icons, "LICENSE.md"), "utf8");
  ok(/gclassroom/.test(lic) && /gcontacts/.test(lic), "the new marks are credited in icons/LICENSE.md");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
