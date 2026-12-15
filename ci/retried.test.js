// Benchmark 2026-12-15 #18 jsdom test: long runs of "Ran a Python script" with red "Failed" rows read as broken.
// The same kind of step folds whether it worked or failed (×N), a group that ended well reads "Retried" in a calm
// tone, a failed step that a later one of its kind got past is calm too, and a step that still fails stays red.
// Run: NODE_PATH=<jsdom> node ci/retried.test.js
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
  await w.eval('sendText("edit the text in the frame", [], [])'); await tick(30);
  const T = (id, name, a, res = "ok here") => { w.fire("tool", { id, name, args: JSON.stringify(a) }); w.fire("tool_done", { id, result: res }); };
  const py = n => ({ code: "print(" + n + ")", language: "python" });
  T("a", "run_code", py(1), "Error: NameError: frame"); T("b", "run_code", py(2), "Error: TimeoutError");
  T("c", "run_code", py(3), "Error: NameError: frame"); T("d", "run_code", py(4), "done");
  T("e", "file_read", { path: "/tmp/a.txt" });
  T("f", "run_shell", { command: "ls /nope" }, "exit 2: no such file");
  T("g", "file_read", { path: "/tmp/b.txt" });
  T("h", "run_shell", { command: "ls /tmp" }, "a.txt");
  T("i", "web_fetch", { url: "https://example.org" }, "Error: 404");
  await tick(60);
  const turnEl = [...d.querySelectorAll("#log .msg.argus")].pop(), rows = [...turnEl.querySelectorAll(".step")], shown = rows.filter(r => !r.classList.contains("hide"));
  const py4 = shown.find(r => r.dataset.tool === "run_code");
  ok(shown.filter(r => r.dataset.tool === "run_code").length === 1, "four Python runs, some failed, fold into one row");
  ok(py4 && py4.querySelector(".rep") && py4.querySelector(".rep").textContent === "×4", "with a ×4 count");
  ok(py4.classList.contains("retried") && !py4.classList.contains("bad") && py4.querySelector(".sum").textContent === "Retried", "a group that ended well is calm and reads Retried: " + py4.className + " / " + py4.querySelector(".sum").textContent);
  const ls = rows.find(r => r.dataset.tool === "run_shell");
  ok(ls && !ls.classList.contains("bad") && ls.classList.contains("retried") && ls.querySelector(".sum").textContent === "Retried", "a failed command a later command got past is calm, not red");
  ok(/no such file/.test(ls.querySelector(".res").textContent), "its output still says what failed");
  const wf = rows.find(r => r.dataset.tool === "web_fetch");
  ok(wf.classList.contains("bad") && wf.querySelector(".sum").textContent === "Failed", "a step that still fails stays red Failed");
  py4.querySelector(".rep").click(); await tick(10);
  const opened = rows.filter(r => r.dataset.tool === "run_code" && r !== py4);
  ok(opened.every(r => !r.classList.contains("hide") && !r.classList.contains("bad")), "the opened rows are calm too");
  // A group whose last try failed reads Failed, in red.
  w.fire("done", { seconds: 3 }); await tick(40);
  await w.eval('sendText("again", [], [])'); await tick(30);
  T("k", "run_code", py(5), "done"); T("l", "run_code", py(6), "Error: boom"); await tick(40);
  const t2 = [...d.querySelectorAll("#log .msg.argus")].pop().querySelector(".step:not(.hide)");
  ok(t2 && t2.classList.contains("bad") && t2.querySelector(".sum").textContent === "Failed", "a group whose last try failed is red Failed");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
