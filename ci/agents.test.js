// jsdom test for background agents (0.34.0, agents plan): an agent the model started with agent_start gets its card in
// the chat, and a finished card shows the receipt and the claim check under its report, Apply / Discard for an isolated one.
// Run: npm i jsdom (anywhere on NODE_PATH), then node ci/agents.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

// ---- the real page with the CI fake backend ----
(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  // Inline the page's scripts and styles and give it a real-looking origin, so localStorage
  // works (file:// is opaque) and no resource loader is needed.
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
  if (!d.querySelector("#input")) { console.log(errs.slice(0,5).join("\n")); w.eval("show(\"work\")"); await tick(100); }
  // A saved chat: the model-started agent's card sits right after the turn that started it.
  w.eval("loadConv(window.__agentConv)"); await tick(200);
  const card = d.querySelector('.agcard[data-h="count-the-liquid"]');
  ok(!!card, "agents: the agent_start agent has a card");
  ok(card && card.previousElementSibling && card.previousElementSibling.classList.contains("msg"), "agents: the card follows the turn that started it");
  ok(![...d.querySelectorAll(".step")].some(s => /agent_start/.test(s.textContent)), "agents: agent_start is not a plain step row");
  card.querySelector(".ag-now").click(); await tick(60);
  const rep = card.querySelector(".ag-report");
  ok(rep && /12 Liquid sections/.test(rep.textContent), "agents: the report shows");
  ok(rep && rep.querySelector(".receipt") && /1 tool call/.test(rep.querySelector(".receipt summary").textContent), "agents: the receipt shows under the report");
  ok(rep && rep.querySelector(".unproven") && /I ran the tests/.test(rep.querySelector(".unproven").textContent), "agents: the claim check shows under the report");
  // A live agent the model starts in the open chat appears at once.
  w.fire("agent", { handle: "live-one", task: "Run the linter", conv: w.eval("convId"), status: "running", n: 0, started: Date.now() }); await tick(60);
  ok(!!d.querySelector('.agcard[data-h="live-one"]'), "agents: a model-started agent appears in the open chat");
  // An isolated agent's pending changes offer Apply and Discard.
  w.fire("agent", { handle: "live-one", task: "Run the linter", conv: w.eval("convId"), status: "done", isolated: true, review: "pending", changes: [{ op: "modified", path: "a.js" }], n: 1, started: Date.now() - 1000, ended: Date.now(), result: "Fixed" }); await tick(60);
  const iso = d.querySelector('.agcard[data-h="live-one"] .ag-acts');
  ok(iso && /Apply/.test(iso.textContent) && /Discard/.test(iso.textContent), "agents: an isolated agent offers Apply and Discard");
  // Interactive questions: an agent's ask_user card shows on its card with every question and one Submit.
  w.fire("agent", { handle: "asker", task: "Order a shirt", conv: w.eval("convId"), status: "running", n: 0, started: Date.now() }); await tick(60);
  w.fire("agent_question", { id: "q-1", agent: "asker", question: "Your shirt", title: "Your shirt", questions: [{ id: "color", prompt: "What color?", options: [{ label: "Red" }], allow_free_text: true }, { id: "size", prompt: "What size?", options: [{ label: "M" }], allow_free_text: false }] }); await tick(60);
  const qc = d.querySelector('.agcard[data-h="asker"] .qcard');
  ok(qc && qc.querySelectorAll("fieldset").length === 2 && qc.querySelectorAll(".qc-submit").length === 1, "agents: a question card shows both questions with one Submit");
  // Run in background (step B3): Alt+Enter hands the message to an agent and clears the box; the send button's menu offers it.
  const inp = d.querySelector("#input"); inp.value = "tidy the README";
  inp.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Enter", altKey: true, bubbles: true })); await tick(60);
  ok((w.__bgSent || []).includes("tidy the README") && inp.value === "", "agents: Alt+Enter runs the message in the background");
  d.querySelector("#send").dispatchEvent(new w.MouseEvent("contextmenu", { bubbles: true, cancelable: true })); await tick(60);
  ok(/Run in background/.test((d.querySelector("#menu") || {}).textContent || ""), "agents: the send button's menu offers Run in background");
  const real = errs.filter(e => !/Could not load|Not implemented|canvas|getContext|globalAlpha|ResizeObserver/i.test(e));
  ok(!real.length, "no page errors" + (real.length ? ": " + real.slice(0, 3).join(" | ") : ""));
  console.log(`\n${n - fails}/${n} passed`);
  w.close();
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL crashed: " + (e && e.stack || e)); process.exit(1); });
