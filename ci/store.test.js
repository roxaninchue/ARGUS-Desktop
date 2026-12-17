// jsdom test for the Store (store.js, storeapps_app.go): the optional apps are not added on a fresh install, an app
// that isn't added leaves the lists and opens on its Store page, adding one saves it on the Go side, the first start
// after an update keeps the apps in use (less any removed on the earlier Extensions page), and Doctor and Design stay
// built in. An app's files load only once it is added (placeholders in index.html), in the placeholder's place, and
// opening an added app before its files are in waits for them. Run: npm i jsdom (anywhere on NODE_PATH), then node ci/store.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

async function page(setup) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const doc = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(doc, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      setup(w);
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 150 && !(w.ArgusStore && w.ArgusStore.ready); i++) await tick(30);
  return { w, d, tick, errs };
}

(async () => {
  // ---- a fresh install: nothing added ----
  {
    const { w, d, tick, errs } = await page(w => { w.__storeApps = { known: false, on: [], in_use: [] }; });
    const S = w.ArgusStore;
    ok(S.ready, "fresh: the Store knows the apps added");
    ok(S.EXT.every(x => !S.installed(x.id)), "fresh: no app is added");
    ok(!S.EXT.some(x => x.id === "doctor" || x.id === "design"), "Doctor and Design are built in, not Store apps");
    ok(S.EXT.some(x => x.id === "csv"), "CSV report is a Store app");
    ok(JSON.stringify(w.__storeAppsSaved) === "[]", "fresh: the empty choice is saved on the Go side");
    const ids = () => w.ArgusViews.LIST.map(v => v.id);
    ok(!["bots", "learn", "archive", "phone", "music", "video", "postkit"].some(id => ids().includes(id)), "fresh: no app is in the launcher's list");
    ok(ids().includes("doctor") && ids().includes("design"), "fresh: Doctor and Design are in the list");
    w.eval('show("bots")'); await tick(60);
    const det = d.querySelector("#view .xs-detail");
    ok(det && /Bots/.test(det.querySelector("h1").textContent), "fresh: opening Bots shows its Store page");
    ok(det && /Add/.test(det.querySelector(".xs-dact").textContent) && !/Remove/.test(det.querySelector(".xs-dact").textContent), "fresh: its page offers Add, not Remove");
    w.eval('show("doctor")'); await tick(60);
    ok(!d.querySelector("#view .xs-side"), "fresh: Doctor opens as itself");
    // The composer's + has no CSV row, the rail no team tabs.
    ok(!w.eval("plusItems()").some(i => /CSV/.test(i.name)), "fresh: no CSV report row in the composer's +");
    const rail = d.querySelector("#teamRail");
    const team = () => rail && rail.querySelector('[data-a="new"], [data-f="teams"], [data-f="agents"]');
    ok(rail && rail.innerHTML && !team(), "fresh: the side rail has no team tabs or New bot");
    // Adding Bots: saved on the Go side, back in the lists, the rail gets its tabs, the page offers Open and Remove.
    w.eval('show("store", "bots")'); await tick(60);
    d.querySelector("#view .xs-dact .xs-btn.pri").click(); await tick(600);
    ok(S.installed("bots"), "add: Bots is added");
    ok(JSON.stringify(w.__storeAppsSaved) === '["bots"]', "add: the choice is saved on the Go side");
    ok(ids().includes("bots"), "add: Bots is back in the launcher's list");
    ok(/Remove/.test(d.querySelector("#view .xs-dact").textContent), "add: its page offers Remove");
    await tick(100);
    ok(!!team(), "add: the side rail gets New bot and its team tabs");
    // Removing it again.
    [...d.querySelectorAll("#view .xs-dact .xs-btn")].find(b => /Remove/.test(b.textContent)).click(); await tick(100);
    ok(!S.installed("bots") && JSON.stringify(w.__storeAppsSaved) === "[]" && !ids().includes("bots"), "remove: Bots leaves the lists and the saved choice");
    // CSV added: its row comes back.
    S.setInstalled("csv", true);
    ok(w.eval("plusItems()").some(i => /CSV/.test(i.name)), "csv added: the composer's + has CSV report");
    ok(!errs.length, "fresh: no page errors " + errs.slice(0, 3).join(" | "));
  }

  // ---- the first start after an update: what is in use stays, less what the earlier page removed ----
  {
    const { w } = await page(w => {
      w.__storeApps = { known: false, on: ["bots", "music", "archive"], in_use: ["bots", "music", "archive"] };
      w.localStorage.setItem("argus.ext.main", JSON.stringify({ music: false }));
    });
    const S = w.ArgusStore;
    ok(S.installed("bots") && S.installed("archive") && !S.installed("music") && !S.installed("learn"), "update: apps in use stay added, the removed one stays removed");
    ok(JSON.stringify(w.__storeAppsSaved) === '["bots","archive"]', "update: the kept apps are saved on the Go side");
    ok(w.localStorage.getItem("argus.ext.main") === null, "update: the earlier page's list is cleared");
  }

  // ---- a saved choice is used as it is ----
  {
    const { w } = await page(w => { w.__storeApps = { known: true, on: ["learn"], in_use: ["bots"] }; });
    const S = w.ArgusStore;
    ok(S.installed("learn") && !S.installed("bots"), "saved: the saved choice wins over what is in use");
    ok(w.__storeAppsSaved === undefined, "saved: nothing is saved again at start");
  }


  // ---- an app's files load only once it is added ----
  {
    const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
    const files = ["bots.js", "bots.css", "music.js", "music.css", "video.js", "learnapp.js", "postkit.js", "link.js", "mind.js", "csvkit.js", "media-store.js"];
    ok(files.every(f => !new RegExp(`[ ](src|href)="${f.replace(".", "\\.")}"`).test(html) && new RegExp(`data-(src|href)="${f.replace(".", "\\.")}"`).test(html)), "start: the apps' files are placeholders in index.html, not tags");
    // Simulate the browser loading an injected script: run the file, then fire its load event.
    const run = async (w, f) => { const el = w.document.querySelector(`script[src="${f}"]`); if (!el) return false; w.eval(fs.readFileSync(path.join(dist, f), "utf8")); el.dispatchEvent(new w.Event("load")); await new Promise(r => setTimeout(r, 20)); return true; };
    const loadCss = w => w.document.querySelectorAll('link[rel="stylesheet"]').forEach(l => l.dispatchEvent(new w.Event("load")));
    const { w, d, tick, errs } = await page(w => { w.__storeApps = { known: true, on: ["learn"], in_use: [] }; });
    const S = w.ArgusStore;
    ok(!w.Bots && !S.loaded("bots"), "start: Bots isn't loaded");
    const before = d.querySelector('meta[data-href="bots.css"]').previousElementSibling;
    S.setInstalled("bots", true); await tick(20);
    const link = d.querySelector('link[href="bots.css"]');
    ok(link && link.previousElementSibling === before && !d.querySelector('meta[data-href="bots.css"]'), "add: the stylesheet goes in its placeholder's place in the cascade");
    loadCss(w); await tick(20);
    ok(await run(w, "bots.js"), "add: bots.js is injected once its stylesheet is in");
    await tick(40);
    ok(S.loaded("bots") && !!w.Bots && typeof w.VIEWS.bots === "function", "add: Bots is loaded");
    ok(w.ArgusViews.LIST.filter(v => v.id === "bots").length === 1, "add: one Bots row in the launcher's list");
    // Learn is added but its file isn't in: opening it waits, then draws the app.
    for (let i = 0; i < 100 && !d.querySelector('script[src="learnapp.js"]'); i++) { loadCss(w); await tick(30); } // added apps load after start
    w.eval('show("learn")'); await tick(20);
    ok(!!d.querySelector("#view > .xs-wait"), "open before load: a quiet wait in the app's place");
    loadCss(w); ok(await run(w, "learnapp.js"), "open before load: learnapp.js was injected");
    await tick(80);
    ok(!d.querySelector("#view > .xs-wait") && d.querySelector("#view").children.length > 0 && d.querySelector("#view .lx-app") && !d.querySelector("#view .xs-side"), "open before load: the app draws once its file is in");
    ok(w.ArgusViews.LIST.filter(v => v.id === "learn").length === 1, "open before load: one Learn row in the list");
    ok(!d.querySelector('script[src="music.js"]') && !d.querySelector('script[src="postkit.js"]'), "apps that aren't added never load");
    ok(!errs.length, "lazy: no page errors " + errs.slice(0, 3).join(" | "));
  }

  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
