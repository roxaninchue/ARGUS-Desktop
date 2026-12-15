// jsdom test for the page scripts in internal/pagesense (benchmark 2026-12-15 #7 and #8), run as the browser runs
// them. Images (#7): a store page that shows one photo for every product, or pictures that didn't load, is surveyed so the
// page read can say so. Layout is stubbed (jsdom has none): every picture is 120x120 on screen.
// Clicks (#8): the item a click was in, what its words became, and which cart or count changed.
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
// A Go string expression (raw strings, constants and fmt.Sprint(ref) joined with +), as click.go builds its scripts.
const CLICK_GO = fs.readFileSync(path.join(__dirname, "..", "internal", "pagesense", "click.go"), "utf8");
function goExpr(expr, ref) {
  let out = "", i = 0;
  while (i < expr.length) {
    const c = expr[i];
    if (/\s|\+/.test(c)) { i++; continue; }
    if (c === "`") { const j = expr.indexOf("`", i + 1); out += expr.slice(i + 1, j); i = j + 1; continue; }
    const m = /^[\w.]+(\([^)]*\))?/.exec(expr.slice(i));
    if (m[0].startsWith("fmt.Sprint")) out += String(ref);
    else out += goExpr(constExpr(m[0]), ref);
    i += m[0].length;
  }
  return out;
}
function constExpr(name) {
  const m = new RegExp("(?:const|var)? *" + name + " = ([\\s\\S]*?)\\n(?:\\n|//|func|type|const)").exec(CLICK_GO);
  if (!m) throw new Error("no " + name);
  return m[1];
}
const clickBefore = ref => goExpr(/func ClickBeforeJS\(ref int\) string \{\s*return ([\s\S]*?)\n\}/.exec(CLICK_GO)[1], ref);
const CLICK_AFTER = goExpr(constExpr("ClickAfterJS"));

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

// A store list: two items, each with its Add to cart. Clicking one turns it to Remove and shows the cart badge.
{
  const item = (id, name) => `<div class="inventory_item"><div class="inventory_item_name">${name}</div><div class="pricebar"><div class="price">$9.99</div><button id="b${id}" data-argus-ref="${id}">Add to cart</button></div></div>`;
  const w = page(`<div class="header"><a class="shopping_cart_link" href="/cart"></a></div>` + item(11, "Sauce Labs Bike Light") + item(12, "Sauce Labs Bolt T-Shirt"));
  const d = w.document;
  for (const b of d.querySelectorAll("button")) b.onclick = () => {
    const was = b.textContent === "Add to cart"; b.textContent = was ? "Remove" : "Add to cart";
    const link = d.querySelector(".shopping_cart_link"); let badge = link.querySelector(".shopping_cart_badge");
    const n = (badge ? +badge.textContent : 0) + (was ? 1 : -1);
    if (n > 0) { if (!badge) { badge = d.createElement("span"); badge.className = "shopping_cart_badge"; link.append(badge); } badge.textContent = String(n); } else if (badge) badge.remove();
  };
  ok(w.eval(clickBefore(12)) === true, "the before script finds element 12");
  d.getElementById("b12").click();
  const r = w.eval(CLICK_AFTER);
  ok(r && r.item === "Sauce Labs Bolt T-Shirt", "the click names the item it was in: " + (r && r.item));
  ok(r && r.was === "Add to cart" && r.now === "Remove" && !r.gone, "and what its words became: " + JSON.stringify(r));
  ok(r && r.counts.length === 1 && r.counts[0].name === "shopping cart badge" && r.counts[0].was === "" && r.counts[0].now === "1", "and the cart badge that appeared: " + JSON.stringify(r && r.counts));
  w.eval(clickBefore(12)); d.getElementById("b12").click();
  const r2 = w.eval(CLICK_AFTER);
  ok(r2 && r2.counts[0] && r2.counts[0].was === "1" && r2.counts[0].now === "", "removing it: the badge went away");
  ok(w.eval(CLICK_AFTER) === null, "no note, no result (a click that loaded another page)");
  ok(w.eval(clickBefore(99)) === false, "a number not on the page is said so");
}

console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
