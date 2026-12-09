// jsdom test for the top bar's side toggles (run: node ci/raildock.test.js, jsdom on NODE_PATH). Finn, 2026-12-09:
//   "Notice the right dock expander has a green dot but nothing is docked there."
//   "can we make the docker on the side with nothing dissapear and appear only when somethinng is actually there"
// 1. The green dot is the Overview's activity, and it sits on the toggle that opens the Overview, with the tooltip
//    saying what is going on ("1 job running").
// 2. Dock the Overview on the left too: the right side has nothing, so its toggle is gone, and the dot moves left.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole();
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "light";
      w.innerWidth = 1400;
      w.localStorage.setItem("argus-overview-rail", "closed"); // the Overview is closed, as in Finn's screenshot
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock); // its Jobs() reports one running job
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#overviewRailBtn"); i++) await tick(30);
  const left = d.querySelector("#teamRailBtn"), right = d.querySelector("#overviewRailBtn");
  ok(!!left && !!right, "both side toggles are in the top bar");
  const R = w.Rails;
  ok(R && typeof R.refreshOverview === "function", "Rails.refreshOverview is there");
  await R.refreshOverview();
  await tick(30);
  const shown = el => !el.hidden && w.getComputedStyle(el).display !== "none";

  // 1. Default layout: Team left, Overview right (closed), one job running.
  ok(shown(right), "right toggle shows while the Overview belongs on the right");
  ok(shown(right.querySelector(".rail-dot")), "the dot shows on the right toggle while a job runs");
  ok(/1 job running/.test(right.title), "its tooltip says what is going on: " + right.title);
  ok(!shown(left.querySelector(".rail-dot")), "no dot on the left toggle");

  // 2. Overview docked on the left with Team: the right side has nothing.
  w.Panels = Object.assign(w.Panels || {}, { groupOf: () => ({ place: "left", members: ["team", "overview"] }) });
  w.dispatchEvent(new w.Event("panels:layout"));
  await tick(10);
  ok(right.hidden && w.getComputedStyle(right).display === "none", "right toggle is gone with nothing docked on the right");
  ok(shown(left), "left toggle still shows");
  ok(shown(left.querySelector(".rail-dot")), "the dot moved to the left toggle, which now opens the Overview");
  ok(/Team and Overview/.test(left.title) && /1 job running/.test(left.title), "left tooltip: " + left.title);

  // 3. Back to the default layout: the right toggle comes back.
  w.Panels.groupOf = id => ({ place: id === "team" ? "left" : "right", members: [id] });
  w.dispatchEvent(new w.Event("panels:layout"));
  await tick(10);
  ok(shown(right) && shown(right.querySelector(".rail-dot")), "the right toggle and its dot come back when the Overview docks right again");

  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
