// Push B jsdom test (Argus_Loop.md Invariant 7): a Full access floor card shown on a background agent's card, a
// specialist's row or a bot's thread says why it still asks (the FloorReason line), offers no Always allow, and folds
// when Stop ends it (confirm_gone) or nobody answers in time (confirm_expired): the buttons go, it says what happened,
// and a late tap sends nothing. The main chat's floor card says why too, and Stop clears its "Needs your OK".
// Run: NODE_PATH=<jsdom> node ci/floorexpiry_agents.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
// The Team view's fake bots, shared with ci/bots_shots.py.
const BOTS = (() => { const s = fs.readFileSync(path.join(__dirname, "bots_shots.py"), "utf8"); return /BOTS = r"""\n([\s\S]*?)\n"""/.exec(s)[1]; })();
const WHY = "Full access still asks for this: it publishes outside this computer. No answer in 10 minutes counts as No.";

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
      w.eval(BOTS);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  if (typeof w.show === "function") { w.show("work"); await tick(80); }

  const answered = [];
  // The Team view's fake bots wrap the API in a Proxy that ignores sets, so the spy wraps it in another.
  const inner = w.go.main.App;
  w.go.main.App = new w.Proxy({}, { get: (t, k) => k === "AnswerChoice" ? (id, ch) => { answered.push(id); return inner.AnswerChoice(id, ch); } : inner[k] });
  const conv = () => w.eval("convId");
  await w.eval('sendText("tidy and publish", [], [])'); await tick(20);

  // ---- A background agent's card.
  w.fire("agent", { handle: "pub-1", task: "Publish the package", conv: conv(), status: "running", n: 0, started: Date.now() }); await tick(60);
  const agCard = d.querySelector('.agcard[data-h="pub-1"]');
  ok(!!agCard, "agent: the live agent has a card");
  w.fire("confirm", { id: "a1", agent: "pub-1", title: "Run a risky command?", detail: "npm publish", floor: true, why: WHY, always: true }); await tick(30);
  const a1 = agCard && agCard.querySelector('.ag-ask .ag-q[data-id="a1"]');
  ok(!!a1 && !!a1.querySelector(".yes"), "agent: the floor card shows on the agent's card with its buttons");
  ok(a1 && a1.querySelector(".ag-why") && a1.querySelector(".ag-why").textContent === WHY, "agent: the floor card shows the FloorReason line");
  ok(a1 && !a1.querySelector(".al"), "agent: a floor card has no Always allow (even if the payload asks for one)");
  ok(!d.querySelector("#log .msg.argus .card.confirm"), "agent: nothing lands in the main chat");
  w.fire("confirm_expired", { id: "a1", agent: "pub-1" }); await tick(20);
  ok(a1 && a1.classList.contains("done") && a1.classList.contains("folded") && !a1.querySelector(".actions button"), "agent expired: it folds and the buttons go");
  ok(a1 && /No answer/.test(a1.textContent), "agent expired: it says no answer came: " + (a1 ? a1.textContent.replace(/\s+/g, " ").slice(0, 90) : ""));
  ok(a1 && a1.isConnected, "agent expired: the folded card stays on the agent's card");
  ok(!answered.includes("a1"), "agent expired: expiring sends no answer of its own");
  w.fire("confirm_expired", { id: "a1", agent: "pub-1" }); w.fire("confirm_gone", { id: "a1", agent: "pub-1" }); await tick(10);
  ok(a1 && /No answer/.test(a1.textContent) && !/Stopped/.test(a1.textContent), "agent: a repeat or a late Stop changes nothing");

  w.fire("confirm", { id: "a2", agent: "pub-1", title: "Delete permanently?", detail: "~/stuff", floor: true, why: WHY }); await tick(30);
  const a2 = agCard.querySelector('.ag-q[data-id="a2"]');
  w.fire("confirm_gone", { id: "a2", agent: "pub-1" }); await tick(20);
  ok(a2 && a2.classList.contains("gone") && /Stopped/.test(a2.textContent) && !a2.querySelector(".actions button"), "agent stopped: the card folds to Stopped");
  ok(!d.querySelector("#log .card.confirm .cf-sum"), "agent: the main chat's cards are untouched by an agent's events");

  w.fire("confirm", { id: "a3", agent: "pub-1", title: "Run a risky command?", detail: "chmod -R 755 dist", always: true }); await tick(30);
  const a3 = agCard.querySelector('.ag-q[data-id="a3"]');
  ok(a3 && a3.querySelector(".al") && !a3.querySelector(".ag-why"), "agent: an ordinary card keeps Always allow and has no why line");
  a3.querySelector(".yes").click(); await tick(10);
  ok(answered.includes("a3") && !a3.isConnected, "agent: a tap answers an ordinary card and removes it (the spy works)");

  // ---- A specialist's row.
  w.fire("agent", { handle: "spec-ui", kind: "specialist", task: "Build the UI", conv: conv(), status: "running", n: 0, started: Date.now() }); await tick(80);
  w.fire("confirm", { id: "s1", agent: "spec-ui", title: "Run a risky command?", detail: "git push --force", floor: true, why: WHY }); await tick(40);
  const s1 = d.querySelector('.sp-ask .ag-q[data-id="s1"]');
  ok(!!s1 && s1.querySelector(".ag-why") && /publishes outside/.test(s1.querySelector(".ag-why").textContent), "specialist: the floor card shows on its row with the why line");
  w.fire("confirm_gone", { id: "s1", agent: "spec-ui" }); await tick(20);
  ok(s1 && s1.classList.contains("gone") && /Stopped/.test(s1.textContent) && !s1.querySelector(".actions button"), "specialist stopped: the card folds to Stopped");
  w.fire("confirm", { id: "s2", agent: "spec-ui", title: "Run a risky command?", detail: "npm publish", floor: true, why: WHY }); await tick(40);
  const s2 = d.querySelector('.sp-ask .ag-q[data-id="s2"]');
  w.fire("confirm_expired", { id: "s2", agent: "spec-ui" }); await tick(20);
  ok(s2 && /No answer/.test(s2.textContent) && !s2.querySelector(".actions button") && !answered.includes("s2"), "specialist expired: the card folds to No answer");

  // ---- The main chat: a floor card says why; Stop folds it and the step stops waiting.
  w.fire("tool", { id: "m0", name: "run_shell", args: '{"command":"npm publish"}' }); await tick(10);
  w.fire("confirm", { id: "m1", title: "Run a risky command?", detail: "npm publish", kind: "floor", floor: true, why: WHY }); await tick(20);
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  const m1 = [...last().querySelectorAll(".card.confirm")].pop();
  ok(m1 && m1.querySelector(".cf-why") && m1.querySelector(".cf-why").textContent === WHY, "main chat: a floor card (kind floor) shows its why line");
  ok(last().querySelector(".step.wait"), "main chat: the step says Needs your OK");
  w.fire("confirm_gone", { id: "m1" }); await tick(20);
  ok(m1.classList.contains("done") && m1.classList.contains("folded") && /Stopped/.test(m1.textContent), "main chat stopped: the card folds to Stopped");
  ok(!last().querySelector(".step.wait"), "main chat stopped: the step stops saying Needs your OK");
  // A specialist from another chat has no row here, so its card falls back to the chat; Stop still folds it there.
  w.fire("agent", { handle: "spec-far", kind: "specialist", task: "Elsewhere", conv: "another-chat", status: "running", n: 0, started: Date.now() }); await tick(60);
  w.fire("confirm", { id: "f1", agent: "spec-far", title: "Run a risky command?", detail: "git push origin far", floor: true, why: WHY }); await tick(30);
  const f1 = [...last().querySelectorAll(".card.confirm")].find(x => /git push origin far/.test(x.textContent));
  ok(!!f1 && f1.querySelector(".yes"), "fallback: a specialist card with no row shows in the chat");
  w.fire("confirm_gone", { id: "f1", agent: "spec-far" }); await tick(20);
  ok(f1 && f1.classList.contains("done") && /Stopped/.test(f1.textContent) && !f1.querySelector(".actions button"), "fallback: Stop folds it in the chat");
  w.fire("done", { route: "Argus Cloud", seconds: 1 }); await tick(30);

  // ---- A bot's thread.
  w.show("bots", "nova"); await tick(300);
  ok(!!d.querySelector(".bot-thread"), "bot: the thread opens");
  w.fire("confirm", { id: "b1", bot: "nova", bot_name: "Nova", title: "Run a risky command?", detail: "npm publish", floor: true, why: WHY }); await tick(60);
  const b1 = () => [...d.querySelectorAll(".bot-ask")].find(x => /npm publish/.test(x.textContent));
  ok(b1() && b1().querySelector(".yes") && b1().querySelector(".cf-why") && b1().querySelector(".cf-why").textContent === WHY, "bot: the floor card shows on the thread with its why line");
  w.fire("confirm_gone", { id: "b1", bot: "nova" }); await tick(60);
  ok(b1() && b1().classList.contains("gone") && /Stopped/.test(b1().textContent) && !b1().querySelector(".actions button"), "bot stopped: the card folds to Stopped");
  ok(!answered.includes("b1"), "bot stopped: Stop sends no answer of its own");
  w.fire("confirm", { id: "b2", bot: "nova", bot_name: "Nova", title: "Delete permanently?", detail: "rm -rf ~/stuff", floor: true, why: WHY }); await tick(60);
  w.fire("confirm_expired", { id: "b2", bot: "nova" }); await tick(60);
  const b2 = [...d.querySelectorAll(".bot-ask")].find(x => /rm -rf/.test(x.textContent));
  ok(b2 && /No answer/.test(b2.textContent) && !b2.querySelector(".actions button"), "bot expired: the card folds to No answer");
  w.fire("bot_idle", { id: "nova" }); await tick(60);
  ok(![...d.querySelectorAll(".bot-ask")].some(x => /npm publish|rm -rf/.test(x.textContent)), "bot idle: folded cards leave with the run");

  ok(!errs.length, "no script errors: " + errs.slice(0, 3).join(" | "));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
