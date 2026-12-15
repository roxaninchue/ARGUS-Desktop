// Benchmark 2026-12-15 #17: raw tool JSON (browser_watch arguments) and whole Python scripts were drawn in the reply
// as code blocks. A block that only repeats a step's call folds behind that step: a quiet chip takes its place and
// opens the step. Code the reply wrote for the user (not a step's call) stays.
// Run: NODE_PATH=<jsdom> node ci/echoes.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

const S = require(path.join(dist, "steps.js"));
const script = "import time\nfor i in range(3):\n    print('row', i)\n    time.sleep(0.2)\n";
const watch = { url: "https://shop.example/cart", until: "text", text: "Added to cart", timeout: 20 };
ok(S.echoOf(script, [{ name: "run_code", args: JSON.stringify({ code: script }) }]) === 0, "the script a step ran is an echo");
ok(S.echoOf(JSON.stringify(watch, null, 2), [{ name: "browser_watch", args: JSON.stringify(watch) }]) === 0, "the step's arguments as JSON are an echo");
ok(S.echoOf(JSON.stringify({ name: "browser_watch", arguments: watch }), [{ name: "file_read", args: "{}" }, { name: "browser_watch", args: JSON.stringify(watch) }]) === 1, "a call envelope names its step");
ok(S.echoOf("def add(a, b):\n    return a + b  # for the user", [{ name: "run_code", args: JSON.stringify({ code: script }) }]) === -1, "code written for the user is not an echo");
ok(S.echoOf('{"a": 1}', []) === -1, "no steps, no echo");
ok(S.echoOf("ls", [{ name: "run_shell", args: JSON.stringify({ command: "ls" }) }]) === -1, "a tiny snippet is left alone");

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
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  const T = (id, name, a, res = "ok") => { w.fire("tool", { id, name, args: JSON.stringify(a) }); w.fire("tool_done", { id, result: res }); };
  // The script streams first, then the step that runs it (inline steps).
  await w.eval(`sendText("count the rows", [], [])`); await tick(40);
  w.fire("delta", "I'll run this:\n\n```python\n" + script + "```\n"); await tick(40);
  T("c1", "run_code", { code: script }, "row 0\nrow 1\nrow 2"); await tick(40);
  w.fire("delta", "Watching:\n\n```json\n" + JSON.stringify(watch, null, 2) + "\n```\n\nHere is a helper for you:\n\n```python\ndef add(a, b):\n    return a + b\n```\nThere are 3 rows.");
  T("c2", "browser_watch", watch, "Saw: Added to cart"); await tick(40);
  w.fire("done", { seconds: 2 }); await tick(80);
  const m = last();
  const codes = [...m.querySelectorAll(".md .code pre")].map(p => p.textContent);
  ok(!codes.some(c => /time\.sleep/.test(c)), "the script the step ran is not drawn in the reply");
  ok(!codes.some(c => /Added to cart/.test(c)), "the tool JSON is not drawn in the reply");
  ok(codes.some(c => /def add/.test(c)), "code written for the user stays");
  const chips = m.querySelectorAll(".md .echo");
  ok(chips.length === 2 && /Script/.test(chips[0].textContent) && /Tool call/.test(chips[1].textContent), "a chip stands in for each: " + [...chips].map(c => c.textContent).join(" | "));
  const step = [...m.querySelectorAll(".step")].find(s => s.dataset.tool === "run_code");
  ok(step && !step.classList.contains("open"), "the step starts closed");
  chips[0].click(); await tick(20);
  ok(step.classList.contains("open") && /time\.sleep/.test(step.querySelector(".cmd").textContent), "the chip opens the step, which shows the script");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
