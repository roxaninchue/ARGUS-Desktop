// jsdom test for the two 0.35.0 candidate fixes the owner reported (run: node ci/fixes035.test.js, jsdom on NODE_PATH).
// 1. Changes: a folder that isn't a git repository, where this chat wrote hello.py, shows "1" under Changes in the
//    Overview (not "Clean"), the chat's changes strip says "1 file changed", and clicking the row lists hello.py in
//    the diff review.
// 2. The composer picker (#menu: the model menu, the "/" menu and its pickers, @ files): scrolling the list with the
//    wheel and moving over rows never moves scrollTop back and never calls scrollIntoView; ↑/↓ and opening still do.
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
  const sivCalls = [];
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.innerWidth = 1400;
      w.localStorage.setItem("argus-overview-rail", "open");
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () { sivCalls.push(this); };
      // The chat wrote hello.py (file_write, then file_edit) in ~/Argus test, which isn't a git repository.
      w.__fmChanges = { is_repo: false, root: "", branch: "", total_added: 2, total_removed: 0, chat_files: 1, files: [
        { path: "/home/sam/Argus test/hello.py", rel: "hello.py", status: "A", added: 2, removed: 0,
          lines: [{ kind: "hunk", text: "@@ -0,0 +1,2 @@" }, { kind: "add", new_ln: 1, text: "print('hello')" }, { kind: "add", new_ln: 2, text: "print('bye')" }] }] };
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  if (!d.querySelector("#input")) { w.eval("show('work')"); await tick(100); }
  ok(!!d.querySelector("#input"), "page: composer is up");

  // ---------------- 1. Changes ----------------
  await w.Changes.refresh(true);
  await tick(50);
  ok(w.Changes.state.files.length === 1 && !w.Changes.state.is_repo, "changes: the state holds the chat's file outside git");
  // Open the Overview if it isn't, then read its Changes row.
  let ov = d.querySelector("#overviewRail .ov-card");
  if (!ov) { const btn = d.querySelector("#overviewRailBtn"); if (btn) btn.click(); await tick(80); ov = d.querySelector("#overviewRail .ov-card"); }
  w.dispatchEvent(new w.CustomEvent("arguschanges", { detail: w.Changes.state }));
  await tick(30);
  const row = d.querySelector('#overviewRail [data-a="diffs"]');
  ok(!!row, "overview: Changes row is there");
  const right = row ? row.querySelector(".ov-right").textContent.trim() : "";
  ok(row && !/Clean/.test(right), "overview: Changes doesn't read Clean (" + right + ")");
  ok(row && row.querySelector(".ov-badge") && row.querySelector(".ov-badge").textContent.trim() === "1", "overview: Changes shows a count of 1");
  ok(row && /\+2/.test(right), "overview: Changes shows +2");
  const strip = d.querySelector("#composer .chgrow");
  ok(strip && strip.classList.contains("show") && /1 file changed/.test(strip.textContent), "chat strip: '1 file changed'");
  // Click the row in Chat: the diff review lists hello.py with its lines.
  if (row) row.click();
  await tick(120);
  const card = d.querySelector(".diff-drawer .diff-card");
  ok(!!card && /hello\.py/.test(card.querySelector(".diff-name").textContent), "click: the review lists hello.py");
  ok(!!d.querySelector(".diff-drawer .dl.dl-add"), "click: hello.py's added lines are shown");
  ok(!/Not a git repository/.test((d.querySelector(".diff-drawer .diff-dlist") || {}).textContent || ""), "click: no 'Not a git repository' over the chat's files");
  // A clean non-repo folder still says so.
  const box = d.createElement("div");
  w.Changes.renderDiffList(box, { is_repo: false, files: [] });
  ok(/Not a git repository/.test(box.textContent), "renderDiffList: an empty non-repo folder still says Not a git repository");
  if (w.Changes.setDrawer) w.Changes.setDrawer(false);

  // ---------------- 2. The picker doesn't fight the wheel ----------------
  const items = Array.from({ length: 40 }, (_, i) => ({ name: i ? "bazaarlink/model-" + i : "argus-auto", desc: "tools", run() {} }));
  sivCalls.length = 0;
  await w.eval("openMenu")("sub", items, "Argus");
  await tick(20);
  const m = d.querySelector("#menu");
  ok(m && m.style.display !== "none" && m.querySelectorAll(".mi").length === 40, "picker: opens with 40 rows");
  ok(sivCalls.length === 1, "picker: opening brings the selected row into view once");
  // Pretend the list scrolls (jsdom has no layout): the user wheels down to 600.
  let top = 0;
  Object.defineProperty(m, "scrollTop", { configurable: true, get: () => top, set: v => { top = v; } });
  sivCalls.length = 0;
  const rows = () => [...m.querySelectorAll(".mi")];
  // The pointer comes to rest over row 5 (a real move: it highlights).
  rows()[5].dispatchEvent(new w.MouseEvent("mousemove", { clientX: 200, clientY: 300, bubbles: true }));
  for (let step = 1; step <= 5; step++) {
    m.dispatchEvent(new w.WheelEvent("wheel", { deltaY: 120, bubbles: true }));
    top = step * 120;
    m.dispatchEvent(new w.Event("scroll"));
    // Rows slide under a still pointer: WebKit fires mouseenter/mouseover for each, with the same coordinates.
    const r = rows()[30 - step];
    r.dispatchEvent(new w.MouseEvent("mouseenter", { clientX: 200, clientY: 300 }));
    r.dispatchEvent(new w.MouseEvent("mouseover", { clientX: 200, clientY: 300, bubbles: true }));
    r.dispatchEvent(new w.MouseEvent("mousemove", { clientX: 200, clientY: 300, bubbles: true }));
  }
  ok(top === 600, "picker: wheel scrolling to 600 stays at 600 (got " + top + ")");
  ok(sivCalls.length === 0, "picker: no scrollIntoView while scrolling over rows");
  ok(m.querySelector(".mi.on") && m.querySelector(".mi.on").dataset.i === "5", "picker: rows sliding under a still pointer don't move the highlight");
  // Something redraws the open list mid-scroll (an async update): it stays where the user scrolled it.
  w.eval("drawMenu()");
  ok(top === 600 && sivCalls.length === 0, "picker: a redraw mid-scroll keeps scrollTop and doesn't scroll to the selected row");
  // The pointer really moves over a row: it highlights, nothing scrolls.
  const target = rows()[22];
  target.dispatchEvent(new w.MouseEvent("mouseover", { clientX: 210, clientY: 340, bubbles: true }));
  target.dispatchEvent(new w.MouseEvent("mousemove", { clientX: 210, clientY: 340, bubbles: true }));
  ok(target.classList.contains("on") && rows().filter(r => r.classList.contains("on")).length === 1, "picker: hovering highlights the row under the pointer");
  ok(top === 600 && sivCalls.length === 0, "picker: hover doesn't scroll (scrollTop " + top + ", scrollIntoView " + sivCalls.length + ")");
  // ↑/↓ still move the selection and bring it into view.
  await tick(650);
  const input = d.querySelector("#input");
  input.dispatchEvent(new w.KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
  await tick(10);
  const on = m.querySelector(".mi.on");
  ok(on && on.dataset.i === "23", "picker: ↓ moves the selection from the hovered row (got " + (on && on.dataset.i) + ")");
  ok(sivCalls.length === 1 && sivCalls[0] === on, "picker: ↓ brings the selected row into view");
  ok(top === 600, "picker: the redraw on ↓ doesn't reset scrollTop to the top (jsdom: scrollIntoView is stubbed)");
  // The same code serves the "/" menu: hover there doesn't scroll either.
  w.eval("closeMenu()");
  await w.eval("openMenu")("root", [], "");
  await tick(20);
  const m2 = d.querySelector("#menu");
  sivCalls.length = 0;
  const r2 = [...m2.querySelectorAll(".mi")][3];
  r2.dispatchEvent(new w.MouseEvent("mousemove", { clientX: 50, clientY: 50, bubbles: true }));
  ok(r2.classList.contains("on") && sivCalls.length === 0, "/ menu: hover highlights without scrollIntoView");
  ok(!/onmouseenter\s*=\s*\(\)\s*=>\s*\{\s*menu\.idx/.test(fs.readFileSync(path.join(dist, "app.js"), "utf8")), "source: rows no longer take a mouseenter that moves the selection");
  w.eval("closeMenu()");

  const real = errs.filter(e => !/Not implemented|getContext|canvas|scrollTo/i.test(e));
  ok(real.length === 0, "no page errors" + (real.length ? ": " + real.slice(0, 3).join(" | ") : ""));
  console.log(`\n${n - fails}/${n} passed`);
  w.close();
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL crashed: " + (e && e.stack || e)); process.exit(1); });
