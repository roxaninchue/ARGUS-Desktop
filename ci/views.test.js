// open_view (view_app.go) in jsdom: run with jsdom on NODE_PATH, node ci/views.test.js.
// Every id open_view takes must open something real. Before this check, open_view router sent "view:open" and
// nothing opened (no page by that id exists) while the tool said it had, and files, browser, terminal, bots,
// learn, archive, skills, usage and postkit were pages the app has that open_view refused.
// The ids are read from view_app.go itself, so a view added there without a frontend page fails here.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const root = path.join(__dirname, ".."), dist = path.join(root, "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

function goViews() {
  const src = fs.readFileSync(path.join(root, "view_app.go"), "utf8");
  const block = src.slice(src.indexOf("var openableViews"), src.indexOf("\n}\n", src.indexOf("var openableViews")));
  return [...block.matchAll(/"([a-z]+)":/g)].map(m => m[1]);
}

async function load() {
  const html = require("./apps.js")(fs.readFileSync(path.join(dist, "index.html"), "utf8"), ["bots", "music", "video", "learn", "postkit", "phone", "archive", "csv"]); // Store apps (store.js)
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600;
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

(async () => {
  const ids = goViews();
  ok(ids.length >= 18 && ids.includes("music") && ids.includes("video") && ids.includes("chat"), "read open_view's ids from view_app.go (" + ids.length + ")");
  const w = await load();
  for (let i = 0; i < 100 && !(w.__ev && w.__ev["view:open"]); i++) await tick();
  const handlers = (w.__ev && w.__ev["view:open"]) || [];
  ok(handlers.length > 0, "views.js listens for view:open");
  const fire = id => handlers.forEach(f => f(id));
  // Record what each id asks show() to open, without drawing every page in jsdom.
  w.eval(`window.__shown = []; window.__realShow = show; show = function (v, a) { window.__shown.push([v, a]); };`);
  const known = new Set(Object.keys(w.VIEWS || {}).concat(["work", "design", "settings", "doctor", "jobs", "schedule", "memory"]));
  for (const id of ids) {
    w.eval("window.__shown.length = 0");
    fire(id);
    const got = w.eval("window.__shown.slice()");
    ok(got.length === 1, `open_view ${id}: opens exactly one page (got ${JSON.stringify(got)})`);
    if (got.length === 1) ok(known.has(got[0][0]), `open_view ${id}: "${got[0][0]}" is a page the app can draw`);
  }
  // The two that were broken, named, so a regression reads plainly.
  w.eval("window.__shown.length = 0"); fire("music");
  ok(JSON.stringify(w.eval("window.__shown")) === JSON.stringify([["music", null]]) || w.eval("window.__shown[0] && window.__shown[0][0]") === "music", "music opens the Music player");
  w.eval("window.__shown.length = 0"); fire("video");
  ok(w.eval("window.__shown[0] && window.__shown[0][0]") === "video", "video opens the Video player");
  w.eval("window.__shown.length = 0"); fire("router");
  ok(JSON.stringify(w.eval("window.__shown[0]")) === JSON.stringify(["settings", "providers"]), "router opens Settings › providers (models and keys)");
  w.eval("window.__shown.length = 0"); fire("chat");
  ok(w.eval("window.__shown[0] && window.__shown[0][0]") === "work", "chat goes back to the chat");
  // An unknown id opens nothing (the tool refuses it before it gets here; this guards the frontend side).
  w.eval("window.__shown.length = 0"); fire("nope");
  ok(w.eval("window.__shown.length") === 0, "an unknown id opens nothing");
  // No view is listed twice in the /views picker (music.js adds Music and Video itself).
  const all = w.eval("ArgusViews.LIST.map(v => v.id)");
  ok(all.length === new Set(all).size, "no view is listed twice in /views");
  // Every view id is also a row the /views picker can open, or an alias, so the two lists can't drift apart.
  const listIds = new Set(w.eval("ArgusViews.LIST.map(v => v.id)").concat(Object.keys(w.eval("ArgusViews.ALIAS"))));
  const missing = ids.filter(id => id !== "chat" && !listIds.has(id));
  ok(missing.length === 0, "every open_view id is in the /views list or an alias" + (missing.length ? ": missing " + missing.join(", ") : ""));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL crash " + e.stack); process.exit(1); });
