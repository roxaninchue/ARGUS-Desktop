// 0.24.3 jsdom test: steps sit between the words, in the order they ran (live and in a saved chat),
// the "Worked for" line folds them, and the old single list comes back with inline_steps=false.
// Run: NODE_PATH=<jsdom> node ci/inlinesteps.test.js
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
  await w.eval('sendText("open github.com on the desktop", [], [])'); await tick(30);
  w.fire("delta", "Opening the browser first."); await tick(30);
  w.fire("tool", { id: "a1", name: "run_shell", args: '{"command":"firefox &"}' }); await tick(10);
  w.fire("tool_done", { id: "a1", result: "ok" });
  w.fire("tool", { id: "a2", name: "file_read", args: '{"path":"/tmp/x.txt"}' }); await tick(10);
  w.fire("tool_done", { id: "a2", result: "hello" });
  w.fire("delta", "Firefox is up. Typing the address."); await tick(30);
  w.fire("tool", { id: "a3", name: "run_shell", args: '{"command":"xdotool type github.com"}' }); await tick(10);
  w.fire("tool_done", { id: "a3", result: "ok" });
  w.fire("delta", "Done: github.com is open."); await tick(30);
  w.fire("done", { route: "Argus Cloud", seconds: 4 }); await tick(40);
  const el = last();
  ok(shape(el) === "T S2 T S1 T", "live: words and steps in the order they happened: " + shape(el));
  const segs = [...el.querySelectorAll(".md.mdseg")].map(x => x.textContent.trim());
  ok(segs[0] === "Opening the browser first." && segs[1] === "Firefox is up. Typing the address.", "each step group sits right after the words that announced it: " + JSON.stringify(segs));
  ok(el.querySelector(".md:not(.mdseg)").textContent.trim() === "Done: github.com is open.", "the last words stay last");
  ok(el.querySelector(".steps:not(.inline)").children.length === 0, "nothing goes in the old single list");
  ok(el.querySelectorAll(".steps.inline .step.ok").length === 3, "every step finished in place");
  const work = el.querySelector(".work");
  ok(work.style.display !== "none" && /Worked for/.test(work.textContent), "the Worked for line is still there: " + work.textContent.trim());
  work.click(); await tick(10);
  ok(el.classList.contains("hidesteps") && w.getComputedStyle(el.querySelector(".steps.inline")).display === "none", "Worked for folds the steps");
  work.click(); await tick(10);
  ok(!el.classList.contains("hidesteps"), "and shows them again");
  // copy keeps the whole answer
  ok(/Opening the browser first\.[\s\S]*Firefox is up[\s\S]*github.com is open/.test(el.__turn.text), "the turn's whole text is kept for copy");

  // 2. a saved chat draws the same order
  w.eval(`loadConv({ messages: [
    { role: "user", content: "open github.com" },
    { role: "assistant", content: "Opening the browser first.", tool_calls: [{ id: "b1", type: "function", function: { name: "run_shell", arguments: "{\\"command\\":\\"firefox &\\"}" } }] },
    { role: "tool", tool_call_id: "b1", content: "ok" },
    { role: "assistant", content: "Typing the address.", tool_calls: [{ id: "b2", type: "function", function: { name: "run_shell", arguments: "{\\"command\\":\\"xdotool type github.com\\"}" } }] },
    { role: "tool", tool_call_id: "b2", content: "ok" },
    { role: "assistant", content: "github.com is open." }
  ] })`); await tick(30);
  ok(shape(last()) === "T S1 T S1 T", "saved chat: same order as it ran: " + shape(last()));

  // 3. a reply with no steps is unchanged
  await w.eval('sendText("hey", [], [])'); await tick(20);
  w.fire("delta", "Hey! What's up?"); w.fire("done", { route: "Argus Cloud", seconds: 1 }); await tick(40);
  ok(shape(last()) === "T" && !last().querySelector(".steps.inline, .md.mdseg"), "plain reply: one block of words");

  // 3b. 0.24.5: an approval card stays where it appeared (right after the step that asked), and the steps and
  // words that come after it go below it, not above it.
  await w.eval('sendText("push it", [], [])'); await tick(20);
  w.fire("delta", "Checking the remotes."); await tick(20);
  w.fire("tool", { id: "p1", name: "run_shell", args: '{"command":"git remote -v"}' }); await tick(10);
  w.fire("tool_done", { id: "p1", result: "origin x" });
  w.fire("tool", { id: "p2", name: "run_shell", args: '{"command":"git push"}' }); await tick(10);
  w.fire("confirm", { id: "k1", title: "Run a risky command?", detail: "git push" }); await tick(20);
  last().querySelector(".card.confirm .yes").click(); await tick(10);
  w.fire("tool_done", { id: "p2", result: "pushed" });
  w.fire("tool", { id: "p3", name: "run_shell", args: '{"command":"git log -1"}' }); await tick(10);
  w.fire("tool_done", { id: "p3", result: "abc" });
  w.fire("delta", "Pushed."); await tick(20);
  w.fire("tool", { id: "p4", name: "run_shell", args: '{"command":"go build ./..."}' }); await tick(10);
  w.fire("tool_done", { id: "p4", result: "ok" });
  w.fire("delta", "All good."); w.fire("done", { route: "Argus Cloud", seconds: 3 }); await tick(40);
  const kinds = [...last().children].filter(c => c.matches(".md.mdseg, .steps.inline, .card.confirm, .md:not(.mdseg)") && (c.textContent.trim() || c.matches(".steps.inline")))
    .map(c => c.matches(".card.confirm") ? "C" : c.matches(".steps.inline") ? "S" + c.querySelectorAll(".step").length : "T").join(" ");
  ok(kinds === "T S2 C S1 T S1 T", "approval stays right after the step that asked; later steps go below it: " + kinds);

  // 4. inline_steps=false brings back the single list above the words
  w.eval("S.prefs.inline_steps = false; S.prefs.show_steps = true");
  await w.eval('sendText("list files", [], [])'); await tick(20);
  w.fire("delta", "Looking."); await tick(20);
  w.fire("tool", { id: "c1", name: "run_shell", args: '{"command":"ls"}' }); await tick(10);
  w.fire("tool_done", { id: "c1", result: "a b" });
  w.fire("delta", "Two files."); w.fire("done", { route: "Argus Cloud", seconds: 1 }); await tick(40);
  ok(!last().querySelector(".steps.inline") && last().querySelector(".steps:not(.inline) .step"), "off: the old single list");

  ok(!errs.length, "no script errors: " + errs.slice(0, 3).join(" | "));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
