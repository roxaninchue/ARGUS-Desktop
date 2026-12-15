// jsdom test: every step row has the same icon column (an app's logo, or a plain step's kind glyph), the same finished
// step again folds into one row with a ×N count that opens the folded rows, and the app's guide reads as "the guide",
// not "Used argus docs" (2026-12-15 screenshot: five "Used argus docs" rows, a plug 4.5px under its name).
// Run: NODE_PATH=<jsdom> node ci/steprows.test.js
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

  if (typeof w.show === "function") { w.show("work"); await tick(80); }
  await w.eval('sendText("pin my latest on Life", [], [])'); await tick(30);
  const T = (id, name, a, res = "ok here") => { w.fire("tool", { id, name, args: JSON.stringify(a) }); w.fire("tool_done", { id, result: res }); };
  T("a", "app_tools", {}); T("b", "app_run", { name: "gmail_search", summary: "Finding your latest mail" });
  T("c", "recall", {}); T("d", "recall", {}); T("e", "recall", {});
  T("f", "argus_docs", { query: "pin" }); T("g", "argus_docs", { query: "pin" });
  T("h", "file_search", { pattern: "life" }); T("i", "run_shell", { command: "sqlite3 data.db 'select 1'" });
  T("j", "recall", {});
  await tick(60);
  const turnEl = [...d.querySelectorAll("#log .msg.argus")].pop(), rows = [...turnEl.querySelectorAll(".step")], shown = rows.filter(r => !r.classList.contains("hide"));
  ok(rows.every(r => r.querySelector(".head > .skind svg, .head > .aplogo")), "every row has an icon in the same column");
  ok(!turnEl.querySelector(".aplogo.none"), "the plug is not a .none (style.css pads every .none)");
  const icon = r => (r.querySelector(".skind svg") || {}).outerHTML || "";
  const byText = t => shown.find(r => r.querySelector(".head").textContent.includes(t));
  ok(byText("guide") && !shown.some(r => /argus docs/i.test(r.textContent)), "the guide reads as the guide: " + (byText("guide") || {}).textContent);
  const mem = byText("Checked your memory");
  ok(mem && mem.querySelector(".rep") && mem.querySelector(".rep").textContent === "×3", "three identical memory checks fold into one row ×3");
  ok(shown.filter(r => /Checked your memory/.test(r.textContent)).length === 2, "a later, separate check keeps its own row (folding is only for neighbours)");
  ok(byText("guide").querySelector(".rep").textContent === "×2", "two identical guide searches fold ×2");
  ok(shown.length === 7, "seven rows on screen for ten calls: " + shown.length);
  mem.querySelector(".rep").click(); await tick(10);
  ok(rows.filter(r => r.classList.contains("hide")).length === 1 && mem.classList.contains("dupsopen"), "the count opens the folded rows, each with its own call and output");
  mem.querySelector(".rep").click(); await tick(10);
  ok(rows.filter(r => r.classList.contains("hide")).length === 3, "and folds them again");
  ok(icon(byText("Searched the files")) !== icon(byText("Checked your memory")), "a file search and a memory check have different glyphs");
  ok(/Queried\s*the database/.test(byText("database").querySelector(".ph").textContent), "a database query reads Queried the database, not Ran querying: " + byText("database").querySelector(".ph").textContent);
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
