// Live command output (15 Dec 2026): a running command's lines show in its expanded step as they land (an install
// is watched, not waited on); a progress bar's \r rewrites its line; the finished result replaces the live text.
// Run: NODE_PATH=<jsdom> node ci/liveout.test.js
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
      w.CSS = w.CSS || { escape: v => String(v).replace(/[^\w-]/g, c => "\\" + c) }; // jsdom has no CSS.escape
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  if (typeof w.show === "function") { w.show("work"); await tick(80); }
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  // Kinds of the reply's parts in DOM order: T = words, S = a step group (with its row count).
  const shape = el => [...el.children].filter(c => c.matches(".md.mdseg, .steps.inline, .md:not(.mdseg)") && (c.textContent.trim() || c.matches(".steps.inline")))
    .map(c => c.matches(".steps.inline") ? "S" + c.querySelectorAll(".step").length : "T").join(" ");

  // 1. live: words, two steps, words, one step, words

  await w.eval('sendText("install the agent", [], [])'); await tick(30);
  w.fire("tool", { id: "c1", name: "run_shell", args: '{"command":"pip install hermes-agent"}' }); await tick(20);
  const step = () => d.querySelector('#log .msg.argus:last-of-type .step.run, #log .step.run');
  let s = step();
  ok(!!s, "the step is running");
  const out = () => s.querySelector(".blk.out");
  ok(w.getComputedStyle(out()).display === "none", "no output block before anything is printed");
  w.fire("tool_out", { id: "c1", text: "Collecting hermes-agent\n" }); await tick(10);
  ok(s.classList.contains("live") && w.getComputedStyle(out()).display !== "none", "the first line shows the output block while it runs");
  ok(s.querySelector(".res").textContent === "Collecting hermes-agent\n", "the first line is there: " + JSON.stringify(s.querySelector(".res").textContent));
  ok(/live/.test(out().querySelector(".label").textContent), "the label says it is live");
  w.fire("tool_out", { id: "c1", text: "Downloading 10%\r" }); w.fire("tool_out", { id: "c1", text: "Downloading 80%\r" }); w.fire("tool_out", { id: "c1", text: "Downloading 100%\n" }); await tick(10);
  const txt = s.querySelector(".res").textContent;
  ok(/Downloading 100%/.test(txt) && !/Downloading 10%|Downloading 80%/.test(txt), "a progress bar rewrites its own line: " + JSON.stringify(txt));
  w.fire("tool_out", { id: "c1", text: "\x1b[32mSuccessfully installed\x1b[0m\n" }); await tick(10);
  ok(/Successfully installed\n$/.test(s.querySelector(".res").textContent) && !/\x1b/.test(s.querySelector(".res").textContent), "colour codes don't show as junk");
  w.fire("tool_out", { id: "nope", text: "other\n" }); await tick(10);
  ok(!/other/.test(s.querySelector(".res").textContent), "another call's output doesn't land here");
  w.fire("tool_done", { id: "c1", result: "exit 0 · cwd /home\nSuccessfully installed hermes-agent-1.0" }); await tick(20);
  ok(!s.classList.contains("live") && !s.classList.contains("run"), "finished: no longer live");
  ok(/^exit 0/.test(s.querySelector(".res").textContent) && out().querySelector(".label").textContent === "Output", "the finished result replaces the live text");
  w.fire("tool_out", { id: "c1", text: "late line\n" }); await tick(10);
  ok(!/late line/.test(s.querySelector(".res").textContent), "a late chunk after the end changes nothing");
  // A huge output keeps the newest part, not the whole of it.
  w.fire("tool", { id: "c2", name: "run_shell", args: '{"command":"yes | head -n 100000"}' }); await tick(20);
  for (let i = 0; i < 40; i++) w.fire("tool_out", { id: "c2", text: ("y".repeat(99) + "\n").repeat(30) + "chunk" + i + "\n" });
  await tick(10);
  const s2 = [...d.querySelectorAll(".step")].find(x => x.classList.contains("run"));
  const t2 = s2 ? s2.querySelector(".res").textContent : "";
  ok(t2.length <= 64000 && /chunk39\n$/.test(t2), "a long output keeps its newest 64 KB: " + t2.length);
  ok(!errs.length, "no page errors: " + errs.join(" | "));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
