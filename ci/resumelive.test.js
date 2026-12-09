// jsdom test: opening a chat whose turn is still running (run: node ci/resumelive.test.js, jsdom on NODE_PATH).
// Finn, 2026-12-09: "when I leave the chat and return the current final steps are replaced with "still working" and the
// time. Can we make it so I return to what I left or how far we've moved while I was away".
// 1. The running turn stays one live answer: its words and steps so far, the step in progress still running, its clock
//    from when the turn started, no second "Still working…" answer, and it isn't collapsed behind "Worked · N steps".
// 2. What happens next lands in that same answer (tool_done finishes the step in progress).
// 3. A saved chat (not running) still collapses its turns as before.
// 4. A running chat with no reply yet gets the empty "Still working…" answer, as before.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "light"; w.innerWidth = 1400;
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
  if (!d.querySelector("#input")) { w.eval("show('work')"); await tick(100); }
  ok(!!d.querySelector("#log .col"), "page: the chat log is up");

  const call = (id, cmd) => ({ id, type: "function", function: { name: "run_shell", arguments: JSON.stringify({ command: cmd }) } });
  const msgs = [
    { role: "user", content: "install zephium" },
    { role: "assistant", content: "Building the engine first.", tool_calls: [call("c1", "cargo build -p zephium-engine")] },
    { role: "tool", tool_call_id: "c1", name: "run_shell", content: "exit 0" },
    { role: "assistant", content: "Now the desktop crate.", tool_calls: [call("c2", "cargo build -p zephium-desktop")] },
  ];
  w.__conv = { id: "c-live", messages: msgs, running: true, running_since: Date.now() - 50000 };
  w.eval("window.__lt = loadConv(window.__conv); resumeLive(window.__lt);");
  await tick(30);
  const answers = d.querySelectorAll("#log .col .msg.argus");
  ok(answers.length === 1, "one answer for the running turn, not a second empty one (" + answers.length + ")");
  const cur = w.eval("current");
  ok(cur && cur === w.__lt, "the running turn is the live answer");
  ok(cur.order.length === 2, "both steps so far are in it");
  ok(cur.steps.c2 && cur.steps.c2.classList.contains("run"), "the step in progress is still running");
  ok(cur.steps.c1 && cur.steps.c1.classList.contains("ok"), "the finished step is done");
  ok(!cur.finished && !cur.workEl.classList.contains("done"), "not collapsed behind Worked · N steps");
  ok(!/Still working/.test(answers[0].textContent), "no Still working… placeholder");
  ok(/Building the engine first\./.test(answers[0].textContent) && /Now the desktop crate\./.test(answers[0].textContent), "its words so far are there");
  ok(Math.abs(cur.started - w.__conv.running_since) < 5, "the clock runs from when the turn started");
  ok(w.eval("busy") === true, "the composer shows the turn is busy");

  // 2. The step in progress finishes in the same answer.
  (w.__ev.tool_done || []).forEach(fn => fn({ id: "c2", result: "exit 0" }));
  await tick(10);
  ok(cur.steps.c2.classList.contains("ok"), "tool_done finishes the step in that same answer");

  // 3. A saved chat collapses as before.
  w.__conv2 = { id: "c-saved", messages: msgs.concat([{ role: "tool", tool_call_id: "c2", name: "run_shell", content: "exit 0" }, { role: "assistant", content: "Done." }]) };
  w.eval("window.__lt2 = loadConv(window.__conv2);");
  await tick(10);
  ok(w.__lt2 === null, "a saved chat has no live turn");
  const a2 = d.querySelectorAll("#log .col .msg.argus");
  ok(a2.length === 1 && a2[0].__turn.finished, "its turn is collapsed as before");

  // 4. Running, nothing written yet.
  w.__conv3 = { id: "c-new", messages: [{ role: "user", content: "hi" }], running: true };
  w.eval("window.__lt3 = loadConv(window.__conv3); resumeLive(window.__lt3);");
  await tick(10);
  const a3 = d.querySelectorAll("#log .col .msg.argus");
  ok(w.__lt3 === null && a3.length === 1 && w.eval("current") === a3[0].__turn, "no reply yet: one fresh live answer");

  // 5. The Chat tab's chats (onechat.js openMain) take the same path.
  const App = w.go.main.App;
  App.OpenMainConv = async () => ({ id: "main", messages: msgs, start: 0, total: msgs.length, running: true, running_since: Date.now() - 20000, chat: 1, chat_from: 0, conv: "chat-x" });
  await w.OneChat.openConv("chat-x");
  await tick(30);
  const a5 = d.querySelectorAll("#log .col .msg.argus");
  const c5 = w.eval("current");
  ok(a5.length === 1 && c5 === a5[0].__turn, "Chat tab: one live answer, the running turn");
  ok(c5.order.length === 2 && c5.steps.c2.classList.contains("run") && !c5.finished, "Chat tab: steps so far, the one in progress still running");
  ok(!/Still working/.test(a5[0].textContent), "Chat tab: no Still working… placeholder");

  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
