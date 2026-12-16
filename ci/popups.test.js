// Pop-ups in the agent browser (browser_popups.go) and stable element numbers (desk_cdp.go's webSnapshotJS), run on
// the page scripts exactly as the Go source holds them, over the pages in ci/fixtures/popups (jsdom has no layout:
// each element's box comes from its data-box="x y w h"). The pop-ups each page reports are kept in
// ci/fixtures/popups/<page>.find.json, which browser_popups_test.go plans over; UPDATE=1 rewrites them.
// Run: NODE_PATH=<jsdom> node ci/popups.test.js
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
const root = path.join(__dirname, ".."), fx = path.join(__dirname, "fixtures", "popups");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

// ---- the Go constants: backquoted strings and other constants joined with + ----
// desk_cdp.go joins in internal/pagesense constants (pagesense.ImagesJS): those files are read too, and the package
// name is dropped from a qualified name.
const goSrc = ["browser_popups.go", "desk_cdp.go", "internal/pagesense/images.go", "internal/pagesense/click.go"].map(f => fs.readFileSync(path.join(root, f), "utf8")).join("\n");
const consts = {};
function goConst(name) {
  name = name.replace(/^\w+\./, "");
  if (consts[name] !== undefined) return consts[name];
  const m = new RegExp("(?:^|\\n)(?:const\\s+)?" + name + "\\s*=\\s*").exec(goSrc);
  if (!m) throw new Error("no const " + name);
  let i = m.index + m[0].length, out = "";
  for (;;) {
    while (/\s/.test(goSrc[i])) i++;
    if (goSrc[i] === "`") { const j = goSrc.indexOf("`", i + 1); out += goSrc.slice(i + 1, j); i = j + 1; }
    else { const id = /^[A-Za-z_]\w*(?:\.[A-Za-z_]\w*)?/.exec(goSrc.slice(i))[0]; out += goConst(id); i += id.length; }
    let k = i; while (goSrc[k] === " " || goSrc[k] === "\t") k++;
    if (goSrc[k] === "+") { i = k + 1; continue; }
    break;
  }
  return (consts[name] = out);
}
// fmt.Sprintf for the verbs these scripts use (%d %t %s %%).
const sprintf = (f, ...a) => { let k = 0; return f.replace(/%[dts%]/g, v => v === "%%" ? "%" : String(a[k++])); };

function page(file) {
  const dom = new JSDOM(fs.readFileSync(path.join(fx, file), "utf8"), { runScripts: "dangerously", pretendToBeVisual: true });
  const w = dom.window;
  w.innerWidth = 1024; w.innerHeight = 768;
  Object.defineProperty(w.HTMLElement.prototype, "innerText", { get() { return this.textContent; }, configurable: true });
  w.Element.prototype.getBoundingClientRect = function () {
    const b = (this.getAttribute("data-box") || "").split(/\s+/).map(Number);
    let hidden = false; for (let e = this; e && e.nodeType === 1; e = e.parentElement) if (w.getComputedStyle(e).display === "none") hidden = true;
    if (hidden || b.length !== 4 || b.some(isNaN)) return { left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0, x: 0, y: 0 };
    return { left: b[0], top: b[1], width: b[2], height: b[3], right: b[0] + b[2], bottom: b[1] + b[3], x: b[0], y: b[1] };
  };
  // jsdom has no elementFromPoint (webPopupFindJS asks it whether a pop-up blocks, webPointJS whether a target is
  // covered). Here the hit is the element with a data-box over the point that paints last: the highest z-index on it
  // or an ancestor, then the latest in document order. Elements that are hidden, visibility:hidden, or
  // pointer-events:none (on themselves or an ancestor) are passed over, as a browser does.
  const style = (e, p) => w.getComputedStyle(e).getPropertyValue(p);
  w.document.elementFromPoint = function (x, y) {
    let hit = null, hitZ = -Infinity;
    for (const e of w.document.querySelectorAll("[data-box]")) {
      const r = e.getBoundingClientRect();
      if (r.width <= 0 || r.height <= 0 || x < r.left || x >= r.right || y < r.top || y >= r.bottom) continue;
      let skip = false, z = 0;
      for (let a = e; a && a.nodeType === 1; a = a.parentElement) {
        if (style(a, "pointer-events") === "none" || style(a, "visibility") === "hidden") { skip = true; break; }
        const zi = parseInt(style(a, "z-index"), 10); if (!isNaN(zi) && z === 0) z = zi;
      }
      if (!skip && z >= hitZ) { hit = e; hitZ = z; }
    }
    return hit || w.document.body;
  };
  return w;
}
const run = (w, js) => w.eval(js);
const snapshot = w => run(w, sprintf(goConst("webSnapshotJS"), 60, 4000, false));
const find = w => run(w, goConst("webPopupFindJS"));
const act = (w, i, how, j) => run(w, sprintf(goConst("webPopupActJS"), i, JSON.stringify(how), j));
const still = (w, i) => run(w, sprintf(goConst("webPopupStillJS"), i));
const refs = p => Object.fromEntries(p.els.map(l => { const m = /^\[(\d+)\] (.*)$/.exec(l); return [m[2], +m[1]]; }));
const ctrl = (p, re) => p.ctrls.find(c => re.test([c.label, c.text, c.title].join(" ")));

function fixture(name, f) {
  const w = page(name + ".html");
  const found = find(w);
  const file = path.join(fx, name + ".find.json"), got = JSON.stringify({ pops: found.pops }, null, 1) + "\n";
  if (process.env.UPDATE) fs.writeFileSync(file, got);
  ok(fs.existsSync(file) && fs.readFileSync(file, "utf8") === got, name + ": find matches " + name + ".find.json (UPDATE=1 rewrites it)");
  f(w, found);
}

// ---- × closes the cookie banner; "Accept all" is the biggest button and is never pressed; numbers stay ----
fixture("cookie-close", (w, found) => {
  const before = refs(snapshot(w));
  ok(before['link "Menu"'] && before['button "Add to basket"'] && before['button "Accept all cookies"'], "the banner's buttons are numbered with the page's: " + JSON.stringify(before));
  const p = found.pops[0];
  ok(found.pops.length === 1 && p.kind === "cookie" && !p.ad, "one cookie banner found: " + JSON.stringify(found.pops.map(x => x.kind)));
  const x = ctrl(p, /^Close/);
  ok(x && x.text === "×", "its × is a control: " + JSON.stringify(x));
  act(w, p.i, "click", x.j);
  ok(!still(w, p.i), "the × closed it");
  ok(!w.__accepted, "Accept was never pressed");
  const after = refs(snapshot(w));
  ok(["link \"Menu\"", "link \"Order\"", "button \"Add to basket\"", "link \"About us\""].every(k => after[k] === before[k]), "page numbers unchanged after the banner closed: " + JSON.stringify(after));
  ok(!Object.values(after).some(v => v === before['button "Accept all cookies"']), "the banner's numbers are gone, not given to others");
  const fresh = w.document.createElement("a"); fresh.href = "/new"; fresh.textContent = "New"; fresh.setAttribute("data-box", "10 200 40 20"); w.document.querySelector("main").append(fresh);
  const later = refs(snapshot(w));
  ok(later['link "New"'] > Math.max(...Object.values(before)), "a new element gets the next unused number: " + later['link "New"']);
  ok(later['link "Menu"'] === before['link "Menu"'], "and the old ones keep theirs");
});

// ---- the only button is "Accept all": Escape, then the banner is hidden, nothing accepted ----
fixture("cookie-accept-only", (w, found) => {
  const before = refs(snapshot(w));
  const p = found.pops[0];
  ok(p && p.kind === "cookie" && p.ctrls.length === 1 && /Accept all/.test(p.ctrls[0].text), "cookie banner with Accept only");
  act(w, p.i, "escape", 0);
  ok(still(w, p.i), "Escape didn't close it");
  act(w, p.i, "hide", 0);
  ok(!still(w, p.i), "hidden");
  ok(!w.__accepted, "Accept was never pressed");
  ok(w.document.querySelector("[data-argus-hidden]"), "marked as hidden by Argus");
  const after = refs(snapshot(w));
  ok(after['link "World"'] === before['link "World"'] && after['link "Sport"'] === before['link "Sport"'] && !after['button "Accept all"'], "numbers unchanged, the hidden banner unlisted: " + JSON.stringify(after));
  ok(find(w).pops.length === 0, "a hidden banner isn't found again");
});

// ---- a newsletter modal: "No thanks", never Subscribe ----
fixture("newsletter-modal", (w, found) => {
  const p = found.pops[0];
  ok(found.pops.length === 1 && p.kind === "dialog", "the backdrop and its dialog are one pop-up: " + JSON.stringify(found.pops.map(x => x.kind)));
  const no = ctrl(p, /No thanks/);
  act(w, p.i, "click", no.j);
  ok(!still(w, p.i) && !w.__subscribed, "closed with No thanks, not subscribed");
});

// ---- an ad pop-up: found as an ad, its × is not pressed by the plan, its link isn't numbered ----
fixture("ad-iframe", (w, found) => {
  ok(found.pops.length === 1 && found.pops[0].ad === true, "the ad overlay is marked as an ad: " + JSON.stringify(found.pops));
  const s = snapshot(w);
  ok(!s.els.some(l => /Win a car/.test(l)) && s.els.some(l => /Soup/.test(l)) && s.els.some(l => /Bread/.test(l)), "the ad link isn't numbered: " + JSON.stringify(s.els));
  ok(!s.els.some(l => /"Close"|"×"/.test(l)), "nor the ad's close button: " + JSON.stringify(s.els));
  ok(!w.__adClosed, "nothing in the ad was pressed");
});

// ---- a dialog that closes only with "I agree": left open ----
fixture("agree-only-dialog", (w, found) => {
  const p = found.pops[0];
  ok(p && p.kind === "dialog" && p.ctrls.length === 1, "terms dialog with one button");
  act(w, p.i, "escape", 0);
  ok(still(w, p.i) && !w.__agreed, "Escape leaves it; I agree was never pressed");
});

console.log(`${n - fails}/${n} passed`);
if (fails) process.exit(1);
