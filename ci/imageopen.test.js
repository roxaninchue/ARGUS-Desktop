// Pictures open full size (Dec 2026): a picture attachment chip and a loaded picture in a reply open in the viewer.
// node ci/imageopen.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 0) => new Promise(r => setTimeout(r, ms));

(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600;
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  await tick(150);
  const V = w.ArgusViewer;
  ok(V && typeof V.openImage === "function", "the viewer opens a picture by URL");

  // Attachment chip -> the file on disk
  let opened = null;
  const realOpen = V.open; V.open = async p => { opened = p; return { kind: "image" }; };
  w.go.main.App.ViewerOpen = w.go.main.App.ViewerOpen || (async () => ({}));
  const chip = w.attachChip({ kind: "image", path: "/tmp/shot.png", name: "shot.png", size: 10, thumb: "data:image/png;base64,iVBORw0KGgo=" });
  d.body.append(chip);
  ok(chip.classList.contains("openable") && chip.getAttribute("role") === "button" && chip.tabIndex === 0, "a picture chip is a button you can tab to");
  chip.click(); await tick(20);
  ok(opened === "/tmp/shot.png", "clicking a picture chip opens its file in the viewer");
  opened = null;
  chip.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Enter", bubbles: true })); await tick(20);
  ok(opened === "/tmp/shot.png", "Enter opens it too");

  // File gone -> the chip's preview
  V.open = async () => ({ kind: "error", error: "gone" });
  let byUrl = null; const realImg = V.openImage; V.openImage = (u, nm) => { byUrl = [u, nm]; };
  chip.click(); await tick(20);
  ok(byUrl && /^data:image\/png/.test(byUrl[0]) && byUrl[1] === "shot.png", "a picture gone from disk falls back to the preview");

  // Remove button keeps its own click
  let removed = false, byUrl2 = false; V.openImage = () => { byUrl2 = true; }; V.open = async () => { byUrl2 = true; return {}; };
  const chip2 = w.attachChip({ kind: "image", path: "/tmp/a.png", name: "a.png", thumb: "data:image/png;base64,AA" }, () => { removed = true; });
  d.body.append(chip2); chip2.querySelector(".ax").click(); await tick(20);
  ok(removed && !byUrl2, "the remove button removes, it doesn't open");

  // A file chip isn't clickable
  const fchip = w.attachChip({ kind: "file", path: "/tmp/a.txt", name: "a.txt", size: 3 });
  ok(!fchip.classList.contains("openable"), "a non-picture chip isn't made openable");

  // Picture in a reply
  V.open = realOpen; V.openImage = realImg;
  const md = d.createElement("div"); md.className = "md";
  md.innerHTML = `<img alt="chart" src="data:image/png;base64,iVBORw0KGgo=">`;
  d.body.append(md);
  const img = md.querySelector("img");
  Object.defineProperty(img, "complete", { value: true }); Object.defineProperty(img, "naturalWidth", { value: 40 });
  img.click(); await tick(20);
  const vimg = d.querySelector(".vw-bg .vw-img");
  ok(vimg && /^data:image\/png/.test(vimg.getAttribute("src") || vimg.src), "clicking a loaded picture in a reply opens it full size");
  ok(d.querySelector(".vw-app").hidden && d.querySelector(".vw-reveal").hidden && d.querySelector(".vw-copy").hidden, "no file behind it: Open with app, Show in folder and Copy path hide");
  V.close();
  let linked = false; V.openImage = () => { linked = true; };
  md.innerHTML = `<a href="#x"><img alt="l" src="data:image/png;base64,AA"></a>`;
  const li = md.querySelector("img"); Object.defineProperty(li, "complete", { value: true }); Object.defineProperty(li, "naturalWidth", { value: 4 });
  li.click(); await tick(20);
  ok(!linked, "a picture inside a link keeps its link");

  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
