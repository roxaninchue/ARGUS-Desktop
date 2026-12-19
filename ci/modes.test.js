// 0.33.0 jsdom test: the composer's mode chip is always shown and clickable (its panel switches Plan/Build and
// Ask/Auto/Full access), and Shift+Tab changes Approval even when focus sits on a button such as +, instead of
// moving focus (the owner, 2026-12-02). Run: NODE_PATH=<jsdom> node ci/modes.test.js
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
  const chip = d.querySelector("#modeChip"), pop = d.querySelector("#modePop");
  const appr = () => w.eval("MODES.approval"), work = () => w.eval("MODES.work_mode");
  ok(chip && chip.tagName === "BUTTON" && chip.style.display !== "none", "mode chip is a visible button in the default mode");
  ok(/build/i.test(chip.textContent) && /ask|auto|full/i.test(chip.textContent), "chip shows both modes: " + chip.textContent.trim());
  ok(pop.style.display === "none", "mode panel starts closed");
  chip.click(); await tick();
  ok(pop.style.display !== "none", "chip click opens the mode panel");
  ok(!pop.closest(".inbox"), "the panel sits outside the composer box, so a Look's clipped glass box can't hide it");
  d.querySelector('#mWork [data-m="plan"]').click(); await tick(60);
  ok(work() === "plan" && /plan/i.test(chip.textContent), "Plan button switches work mode and the chip says so");
  d.querySelector('#mAppr [data-a="auto"]').click(); await tick(60);
  ok(appr() === "auto" && /auto/i.test(chip.textContent), "Auto button switches approval");
  d.querySelector('#mWork [data-m="build"]').click(); await tick(60);
  d.body.click(); await tick();
  ok(pop.style.display === "none", "a click outside closes the panel");
  chip.click(); await tick();
  d.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Escape", bubbles: true })); await tick();
  ok(pop.style.display === "none", "Escape closes the panel");
  const shiftTab = target => { const e = new w.KeyboardEvent("keydown", { key: "Tab", shiftKey: true, bubbles: true, cancelable: true }); target.dispatchEvent(e); return e.defaultPrevented; };
  const plus = d.querySelector("#plus"); plus.focus();
  let before = appr(); let prevented = shiftTab(plus); await tick(60);
  ok(appr() !== before && prevented, `Shift+Tab with focus on + changes approval (${before} -> ${appr()}) and doesn't move focus`);
  d.activeElement && d.activeElement.blur && d.activeElement.blur();
  before = appr(); prevented = shiftTab(d.body); await tick(60);
  ok(appr() !== before && prevented, "Shift+Tab with nothing focused changes approval");
  const inp = d.querySelector("#input"); inp.focus();
  before = appr(); shiftTab(inp); await tick(60);
  ok(appr() !== before, "Shift+Tab in the message box changes approval");
  const other = d.createElement("input"); d.body.append(other); other.focus();
  before = appr(); prevented = shiftTab(other); await tick(60);
  ok(appr() === before && !prevented, "Shift+Tab in another text field moves focus as usual");
  other.remove();
  // Shift+Tab never escalates to Full access: it toggles Ask and Auto, and from Full access steps back to Ask.
  inp.focus();
  const seen = new Set();
  for (let i = 0; i < 6; i++) { shiftTab(inp); await tick(40); seen.add(appr()); }
  ok(!seen.has("autopilot") && seen.has("ask") && seen.has("auto"), "Shift+Tab only toggles Ask and Auto: " + [...seen].join(","));
  d.querySelector('#mAppr [data-a="autopilot"]').click(); await tick(60);
  ok(appr() === "autopilot", "Full access is still reachable by a click on its chip");
  shiftTab(inp); await tick(60);
  ok(appr() === "ask", "Shift+Tab from Full access steps down to Ask (" + appr() + ")");
  // A backend refusal puts the old mode back instead of leaving the chip on a mode the agent isn't in.
  const api = w.eval("API()"), real = api.SetApprovalMode;
  api.SetApprovalMode = async () => { throw new Error("refused"); };
  before = appr(); d.querySelector('#mAppr [data-a="auto"]').click(); await tick(60);
  ok(appr() === before && !/auto/i.test(chip.textContent.replace(/build/i, "")), `refused approval change reverts the chip (${before} -> ${appr()})`);
  api.SetApprovalMode = real;
  const realW = api.SetWorkMode; api.SetWorkMode = async () => { throw new Error("refused"); };
  before = work(); d.querySelector('#mWork [data-m="plan"]').click(); await tick(60);
  ok(work() === before, `refused work-mode change reverts (${before} -> ${work()})`);
  api.SetWorkMode = realW;
  inp.focus();
  before = work(); const ce = new w.KeyboardEvent("keydown", { key: "Tab", ctrlKey: true, bubbles: true, cancelable: true }); inp.dispatchEvent(ce); await tick(60);
  ok(work() !== before, "Ctrl+Tab switches work mode");
  // 2026-12-19: each approval has its own icon on the chip.
  const icons = {};
  for (const a of ["ask", "auto", "autopilot"]) { d.querySelector(`#mAppr [data-a="${a}"]`).click(); await tick(60); icons[a] = (chip.querySelector(".mappr") || {}).outerHTML || ""; }
  ok(chip.dataset.appr === "autopilot" && icons.ask && icons.auto && icons.autopilot && new Set(Object.values(icons)).size === 3, "the chip's icon changes with each approval");
  // The optional cycling shortcut: off by default; once on it steps Ask -> Auto -> Full access -> Ask.
  d.querySelector('#mAppr [data-a="ask"]').click(); await tick(60);
  const cyc = (o = {}) => { const e = new w.KeyboardEvent("keydown", Object.assign({ key: "A", code: "KeyA", ctrlKey: true, shiftKey: true, bubbles: true, cancelable: true }, o)); inp.dispatchEvent(e); return e.defaultPrevented; };
  inp.focus();
  before = appr(); cyc(); await tick(60);
  ok(appr() === before, "the cycling shortcut is off by default");
  w.applyModes(await api.SetApprovalCycleKey("ctrl+shift+a")); await tick();
  const steps = []; for (let i = 0; i < 3; i++) { cyc(); await tick(60); steps.push(appr()); }
  ok(steps.join(",") === "auto,autopilot,ask", "Ctrl+Shift+A cycles Ask -> Auto -> Full access -> Ask: " + steps.join(","));
  ok(/cycles Approval/.test(chip.title), "the chip's title names the shortcut: " + chip.title);
  w.applyModes(await api.SetApprovalCycleKey("alt+a")); await tick();
  before = appr(); cyc(); await tick(60);
  ok(appr() === before, "another choice turns Ctrl+Shift+A off");
  cyc({ key: "å", ctrlKey: false, shiftKey: false, altKey: true }); await tick(60);
  ok(appr() !== before, "Alt+A (by key position, as on a Mac) cycles");
  w.applyModes(await api.SetApprovalCycleKey("")); await tick();
  // Shift+Enter in the message box opens the floating editor with a new line where the caret was.
  inp.value = "first line"; inp.setSelectionRange(10, 10); inp.focus();
  const se = new w.KeyboardEvent("keydown", { key: "Enter", shiftKey: true, bubbles: true, cancelable: true }); inp.dispatchEvent(se); await tick(60);
  const ta = d.querySelector(".cxp-ta");
  ok(se.defaultPrevented && ta && ta.value === "first line\n" && inp.value === "first line\n", "Shift+Enter opens the editor with a new line at the caret");
  ok(ta && ta.selectionStart === 11, "the caret sits on the new line");
  if (w.ComposerExpand) w.ComposerExpand.close();
  inp.value = ""; inp.focus();
  const se2 = new w.KeyboardEvent("keydown", { key: "Enter", shiftKey: true, bubbles: true, cancelable: true }); inp.dispatchEvent(se2); await tick(60);
  ok(d.querySelector(".cxp-ta") && d.querySelector(".cxp-ta").value === "", "an empty box opens an empty editor");
  if (w.ComposerExpand) w.ComposerExpand.close();
  ok(/Shift\+Enter editor/.test((d.querySelector("#hint") || {}).textContent || ""), "the hint line says Shift+Enter opens the editor");
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("Error " + (e && e.stack || e)); process.exit(1); });
