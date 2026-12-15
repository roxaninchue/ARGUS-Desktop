// jsdom test for the page scripts in internal/pagesense (benchmark 2026-12-15 #7 and #8), run as the browser runs
// them. Images: a store page that shows one photo for every product, or pictures that didn't load, is surveyed so the
// page read can say so. Layout is stubbed (jsdom has none): every picture is 120x120 on screen.
// Run: NODE_PATH=<jsdom> node ci/pagesense.test.js
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
const goConst = (file, name) => {
  const src = fs.readFileSync(path.join(__dirname, "..", "internal", "pagesense", file), "utf8");
  const m = src.match(new RegExp("const " + name + " = `([\\s\\S]*?)`"));
  if (!m) throw new Error(name + " not found in " + file);
  return m[1];
};
const IMAGES = goConst("images.go", "ImagesJS");

function page(html) {
  const dom = new JSDOM(`<!doctype html><body>${html}</body>`, { url: "https://shop.example/inventory.html", runScripts: "outside-only", pretendToBeVisual: true });
  const w = dom.window;
  w.Element.prototype.getBoundingClientRect = function () { return { width: 120, height: 120, top: 10, bottom: 130, left: 0, right: 120 }; };
  return w;
}
// what the browser reports per picture: loaded (naturalWidth > 0) or not
function loaded(w, map) {
  for (const im of w.document.images) {
    const good = map(im);
    Object.defineProperty(im, "complete", { value: true });
    Object.defineProperty(im, "naturalWidth", { value: good ? 640 : 0 });
  }
}
const survey = w => w.eval(`(() => { const ALL = false; const clean = s => String(s || "").replace(/\\s+/g, " ").trim();\n${IMAGES}\n return imgSurvey(); })()`);

{
  const items = ["Backpack", "Bike Light", "Bolt T-Shirt", "Fleece Jacket", "Onesie", "Red T-Shirt"];
  const w = page(items.map(i => `<div class="item"><img alt="${i}" src="/static/media/sl-404.168b1cce.jpg"><a href="#">${i}</a></div>`).join("") + `<img src="/logo.png">`);
  loaded(w, () => true);
  const r = survey(w);
  ok(r.n === 7 && r.same === 6 && r.src === "sl-404.168b1cce.jpg" && r.broken === 0, "six products with one photo: " + JSON.stringify(r));
}
{
  const w = page(["a", "b", "c", "d"].map(x => `<img alt="Item ${x}" src="/img/${x}.jpg">`).join(""));
  loaded(w, im => !/[cd]\.jpg/.test(im.src));
  const r = survey(w);
  ok(r.n === 4 && r.broken === 2 && r.bad.join(",") === "Item c,Item d" && r.same === 1, "two pictures that didn't load are counted and named: " + JSON.stringify(r));
}
{
  const w = page(`<img src="/icon.png" style="display:none"><img alt="no source">`);
  loaded(w, () => true);
  const r = survey(w);
  ok(r.n === 1 && r.broken === 1, "a hidden picture doesn't count; one with no source is broken: " + JSON.stringify(r));
}

console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
