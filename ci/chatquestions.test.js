// jsdom test for interactive questions in the main chat (Unreleased, pure_ask.go): ask_user's card (questions.js) shows
// inline in the running answer, Submit sends the answers through AnswerAgent and locks the card with the picks, Stop
// or a message sent instead folds it, a refused call still gets a step row, and a reopened chat draws a saved card
// answered (and the card a running turn waits on, live again).
// Run: NODE_PATH=<jsdom> node ci/chatquestions.test.js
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
      w.CSS = w.CSS || { escape: v => String(v).replace(/[^\w-]/g, c => "\\" + c) };
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  if (typeof w.show === "function") { w.show("work"); await tick(80); }

  const answers = [];
  w.go.main.App.AnswerAgent = async (id, t) => { answers.push([id, t]); };
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  const type = (inp, v) => { inp.focus(); inp.value = v; inp.dispatchEvent(new w.Event("input", { bubbles: true })); };
  const args = JSON.stringify({ question: "Your site", questions: [{ id: "host", prompt: "Where should it run?", options: [{ label: "Netlify", description: "Free tier" }, "Vercel"] }, { id: "color", prompt: "Main color?", options: ["Blue", "Green"] }] });
  const ev = (id, call) => ({ id, call, conv: "main", title: "Your site", question: "Your site", choices: null,
    questions: [{ id: "host", prompt: "Where should it run?", options: [{ label: "Netlify", description: "Free tier" }, { label: "Vercel" }], allow_free_text: true },
      { id: "color", prompt: "Main color?", options: [{ label: "Blue" }, { label: "Green" }], allow_free_text: true }] });

  // ---- a card in the running answer, answered ----
  await w.eval('sendText("set up the site", [], [])'); await tick(20);
  w.fire("delta", "Two quick choices before I start."); await tick(40);
  w.fire("tool", { id: "q1", name: "ask_user", args }); await tick(10);
  w.fire("chat_question", ev("Q1", "q1")); await tick(20);
  let card = last().querySelector(".card.chat-q.qcard");
  ok(!!card, "the card shows inside the running answer");
  ok(card && card.querySelectorAll("fieldset.qc-q").length === 2 && card.querySelector(".qc-title").textContent === "Your site", "it holds the call's questions and title");
  ok(!last().querySelector('.step[data-tool="ask_user"]'), "the card is the step: no step row for ask_user");
  ok(card && card.compareDocumentPosition(last().querySelector(".md:not(.mdseg)")) & w.Node.DOCUMENT_POSITION_FOLLOWING, "the card sits above the live reply, after the words that asked");
  w.fire("chat_question", ev("Q1", "q1")); await tick(10);
  ok(last().querySelectorAll(".card.chat-q").length === 1, "the same question twice draws one card");
  card.querySelector(".qc-submit").click();
  ok(answers.length === 0, "an unanswered card isn't sent");
  card.querySelectorAll('fieldset')[0].querySelectorAll('input[type=radio]')[0].click();
  type(card.querySelectorAll('fieldset')[1].querySelector(".qc-other .qc-text"), "Teal");
  card.querySelector(".qc-submit").click(); await tick(10);
  ok(answers.length === 1 && answers[0][0] === "Q1" && answers[0][1] === JSON.stringify({ answers: [{ id: "host", choice: "Netlify" }, { id: "color", text: "Teal" }] }),
    "Submit sends the card's answers through AnswerAgent: " + JSON.stringify(answers[0]));
  ok(card.classList.contains("locked") && card.classList.contains("answered") && card.querySelector(".qc-status").textContent === "Answered", "the card locks and reads Answered");
  ok([...card.querySelectorAll("input")].every(i => i.disabled) && card.querySelectorAll("fieldset")[0].querySelector("input").checked &&
    card.querySelectorAll("fieldset")[1].querySelector(".qc-other .qc-text").value === "Teal", "the picks stay on the locked card");
  w.fire("tool_done", { id: "q1", result: 'The user answered 2 questions:\n- host ("Where should it run?"): chose option "Netlify"\n- color ("Main color?"): typed their own answer "Teal"' }); await tick(10);
  ok(!last().querySelector('.step[data-tool="ask_user"]'), "its result adds no step row");
  w.fire("delta", "Netlify and teal it is."); w.fire("done", {}); await tick(40);
  ok(last().querySelector(".card.chat-q.answered"), "the answered card stays in the finished answer");

  // ---- Stop while it waits ----
  await w.eval('sendText("again", [], [])'); await tick(20);
  w.fire("tool", { id: "q2", name: "ask_user", args }); w.fire("chat_question", ev("Q2", "q2")); await tick(20);
  card = last().querySelector(".card.chat-q");
  w.fire("chat_question_gone", { id: "Q2", call: "q2", why: "stopped" }); await tick(10);
  ok(card.classList.contains("locked") && card.querySelector(".qc-status").textContent === "Stopped", "Stop folds the card to Stopped");
  card._qcSubmit();
  ok(answers.length === 1, "a stopped card can't be answered");
  w.fire("stopped", { resumable: true }); await tick(20);

  // ---- a message sent instead ----
  await w.eval('sendText("third", [], [])'); await tick(20);
  w.fire("tool", { id: "q3", name: "ask_user", args }); w.fire("chat_question", ev("Q3", "q3")); await tick(20);
  card = last().querySelector(".card.chat-q");
  w.fire("chat_question_gone", { id: "Q3", call: "q3", why: "message" }); await tick(10);
  ok(card.querySelector(".qc-status").textContent === "Answered in chat", "a message sent instead folds it to Answered in chat");

  // ---- a refused call shows a step row ----
  w.fire("tool", { id: "q4", name: "ask_user", args: "{}" }); await tick(10);
  w.fire("tool_done", { id: "q4", result: "Not asked: write the question." }); await tick(10);
  ok(!!last().querySelector('.step[data-tool="ask_user"]'), "a call that showed no card gets a step row with its result");
  w.fire("done", {}); await tick(30);

  // ---- a saved chat ----
  const res = 'The user answered 2 questions:\n- host ("Where should it run?"): chose option "Vercel"\n- color ("Main color?"): chose option "Green"';
  w.loadConv({ id: "c1", messages: [
    { role: "user", content: "set up the site" },
    { role: "assistant", content: "Two quick choices.", tool_calls: [{ id: "s1", function: { name: "ask_user", arguments: args } }] },
    { role: "tool", tool_call_id: "s1", name: "ask_user", content: res },
    { role: "assistant", content: "Vercel and green." }] });
  await tick(30);
  card = d.querySelector("#log .card.chat-q");
  ok(card && card.classList.contains("answered") && card.querySelector(".qc-status").textContent === "Answered", "a saved chat draws the card answered");
  ok(card && card.querySelectorAll("fieldset")[0].querySelectorAll("input[type=radio]")[1].checked && card.querySelectorAll("fieldset")[1].querySelectorAll("input[type=radio]")[1].checked &&
    [...card.querySelectorAll("input")].every(i => i.disabled), "with its picks, read-only");
  ok(!d.querySelector('#log .step[data-tool="ask_user"]'), "and no step row for it");

  // ---- a chat reopened while its turn waits on the card ----
  answers.length = 0;
  const live = w.loadConv({ id: "c2", running: true, asking: ev("Q9", "s9"), messages: [
    { role: "user", content: "pick for me" },
    { role: "assistant", content: "One choice first.", tool_calls: [{ id: "s9", function: { name: "ask_user", arguments: args } }] }] });
  await tick(30);
  card = d.querySelector("#log .card.chat-q");
  ok(card && !card.classList.contains("locked") && !card.querySelector("input").disabled, "the waiting card is live again");
  card.querySelectorAll('fieldset')[0].querySelectorAll('input[type=radio]')[1].click();
  card.querySelectorAll('fieldset')[1].querySelectorAll('input[type=radio]')[0].click();
  card.querySelector(".qc-submit").click(); await tick(10);
  ok(answers.length === 1 && answers[0][0] === "Q9" && /"choice":"Vercel"/.test(answers[0][1]), "and answers the running turn");
  ok(card.classList.contains("answered"), "then locks");
  ok(!!live, "the running turn stays the live answer");

  ok(!errs.length, "no script errors: " + errs.slice(0, 3).join(" | "));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
