// jsdom test for interactive questions (Unreleased): the ask_user card in questions.js. A card of several questions
// shows radio options and an "Other" field per question, typing selects Other, Submit refuses until every question
// is answered, and the answer goes back as {"answers":[…]} JSON; an old {question, choices} event still answers
// with plain text. Run: npm i jsdom (anywhere on NODE_PATH), then node ci/questions.test.js
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

const dom = new JSDOM(`<!doctype html><body></body>`, { runScripts: "dangerously", url: "http://argus.test/" });
const w = dom.window, d = w.document;
w.eval(fs.readFileSync(path.join(dist, "questions.js"), "utf8"));
const QC = w.QuestionCard;
ok(!!QC && typeof QC.build === "function", "questions: QuestionCard is published on window");

const type = (inp, v) => { inp.focus(); inp.value = v; inp.dispatchEvent(new w.Event("input", { bubbles: true })); };
const key = (el, k, extra) => el.dispatchEvent(new w.KeyboardEvent("keydown", Object.assign({ key: k, bubbles: true, cancelable: true }, extra || {})));

// ---- a card of three questions ----
let sent = [];
const card = QC.build({
  id: "x1", question: "Your order", title: "Your order",
  questions: [
    { id: "color", prompt: "What color?", options: [{ label: "Red", description: "Bright" }, { label: "Blue" }], allow_free_text: true },
    { id: "size", prompt: "What size?", options: [{ label: "S" }, { label: "M" }], allow_free_text: false },
    { id: "note", prompt: "Anything else?", options: [], allow_free_text: true },
  ],
}, t => sent.push(t), { cls: "ag-q" });
d.body.append(card);

const sets = card.querySelectorAll("fieldset.qc-q");
ok(sets.length === 3, "questions: three questions, one card");
ok(card.querySelectorAll(".qc-submit").length === 1, "questions: one Submit for the whole card");
ok(card.getAttribute("role") === "group" && card.getAttribute("aria-labelledby"), "questions: the card is a labelled group");
ok(sets[0].querySelector("legend").textContent === "What color?", "questions: each prompt is its fieldset's legend");
ok(sets[0].querySelectorAll('input[type=radio]').length === 3 && sets[0].querySelector(".qc-other .qc-text"), "questions: options plus an Other radio with a text field");
ok(sets[0].querySelector(".qc-desc") && sets[0].querySelector(".qc-desc").textContent === "Bright", "questions: an option's description shows under it");
ok(sets[1].querySelectorAll('input[type=radio]').length === 2 && !sets[1].querySelector(".qc-other"), "questions: allow_free_text false has no Other field");
ok(!sets[2].querySelector('input[type=radio]') && sets[2].querySelector(".qc-only"), "questions: a question with no options is a text field");
ok(new Set([...sets[0].querySelectorAll('input[type=radio]')].map(r => r.name)).size === 1 && sets[0].querySelector("input").name !== sets[1].querySelector("input").name,
  "questions: one radio group per question (arrow keys move inside it)");

// Submit with nothing answered: refused, every question says why, focus goes to the first.
card.querySelector(".qc-submit").click();
ok(sent.length === 0, "questions: Submit refuses an unanswered card");
ok([...sets].every(s => s.classList.contains("bad") && s.getAttribute("aria-invalid") === "true" && s.querySelector(".qc-err").textContent), "questions: each unanswered question shows an error");
ok(d.activeElement === sets[0].querySelector('input[type=radio]'), "questions: focus goes to the first unanswered question");

// Typing in Other selects it; picking an option and typing a note clear the errors.
const other = sets[0].querySelector(".qc-other .qc-text");
type(other, "Teal");
ok(sets[0].querySelector('.qc-other input[type=radio]').checked, "questions: typing in Other selects it");
ok(!sets[0].classList.contains("bad"), "questions: answering clears that question's error");
const m = sets[1].querySelectorAll('input[type=radio]')[1];
m.click();
ok(m.checked && m.closest(".qc-opt").classList.contains("on"), "questions: clicking an option selects it");
card.querySelector(".qc-submit").click();
ok(sent.length === 0 && sets[2].classList.contains("bad") && !sets[1].classList.contains("bad"), "questions: still refused while one question is open");

// Other selected but emptied: asks for the typed answer.
type(other, "   ");
card.querySelector(".qc-submit").click();
ok(sent.length === 0 && /Type your answer/.test(sets[0].querySelector(".qc-err").textContent), "questions: an empty Other asks for the answer");
type(other, "Teal");

// Enter in the last text field submits the whole card.
const note = sets[2].querySelector(".qc-only");
type(note, "Ship Friday");
key(note, "Enter");
ok(sent.length === 1, "questions: Enter in a text field submits");
const a = sent.length ? JSON.parse(sent[0]) : {};
ok(JSON.stringify(a) === JSON.stringify({ answers: [{ id: "color", text: "Teal" }, { id: "size", choice: "M" }, { id: "note", text: "Ship Friday" }] }),
  "questions: the answer maps each id to the choice or the typed text: " + sent[0]);
card.querySelector(".qc-submit").click();
ok(sent.length === 1 && card.classList.contains("sent"), "questions: a card answers once");

// Picking a real option after typing in Other sends the option.
sent = [];
const c2 = QC.build({ id: "x2", questions: [{ id: "c", prompt: "Color?", options: ["Red", "Blue"] }] }, t => sent.push(t));
d.body.append(c2);
type(c2.querySelector(".qc-other .qc-text"), "Pink");
c2.querySelectorAll('input[type=radio]')[0].click();
key(c2.querySelector(".qc-submit"), "Enter", { ctrlKey: true });
ok(sent[0] === JSON.stringify({ answers: [{ id: "c", choice: "Red" }] }), "questions: options given as strings; the checked radio wins; Ctrl+Enter submits");

// ---- an old event: question and choices only ----
sent = [];
const old = QC.build({ id: "x3", question: "Which file?", choices: ["a.txt", "b.txt"] }, t => sent.push(t));
d.body.append(old);
ok(old.querySelectorAll("fieldset").length === 1 && old.querySelectorAll('input[type=radio]').length === 3, "questions: an old event is one question with its choices and Other");
old.querySelectorAll('input[type=radio]')[1].click();
old.querySelector(".qc-submit").click();
ok(sent[0] === "b.txt", "questions: an old event answers with plain text");

// ---- a card the asker no longer waits on, and a saved one drawn again (the main chat, pure_ask.go) ----
sent = [];
const live = QC.build({ id: "x4", questions: [{ id: "c", prompt: "Color?", options: ["Red", "Blue"] }] }, t => sent.push(t));
d.body.append(live);
QC.lock(live, "Stopped");
ok(live.classList.contains("locked") && [...live.querySelectorAll("input")].every(i => i.disabled), "questions: a locked card's controls are disabled");
ok(!live.querySelector(".qc-submit") && live.querySelector(".qc-status").textContent === "Stopped", "questions: a locked card shows its status instead of Submit");
live._qcSubmit();
ok(sent.length === 0, "questions: a locked card can't be submitted");

const args = JSON.stringify({ question: "Your site", questions: [
  { id: "host", prompt: 'Where "now"?', options: [{ label: "Netlify", description: "Free" }, "Vercel"] },
  { id: "color", prompt: "Main color?", options: ["Blue", "Green"] },
  { id: "note", prompt: "Anything else?" }] });
const result = 'The user answered 3 questions:\n- host ("Where \\"now\\"?"): chose option "Netlify"\n- color ("Main color?"): typed their own answer "Teal"\n- note ("Anything else?"): typed their own answer "Ship Friday"\n[Same as call 1]';
const saved = QC.fromSaved(args, result, { cls: "card chat-q" });
d.body.append(saved);
const ss = saved.querySelectorAll("fieldset.qc-q");
ok(saved.classList.contains("answered") && saved.querySelector(".qc-status").textContent === "Answered", "questions: a saved card reads Answered");
ok(saved.querySelector(".qc-title").textContent === "Your site" && ss.length === 3, "questions: a saved card is drawn from the call's arguments");
ok(ss[0].querySelectorAll('input[type=radio]')[0].checked && ss[0].querySelector(".qc-opt.on .qc-lab").textContent === "Netlify", "questions: a picked option shows picked");
ok(ss[1].querySelector(".qc-other input[type=radio]").checked && ss[1].querySelector(".qc-other .qc-text").value === "Teal", "questions: a typed answer shows in Other");
ok(ss[2].querySelector(".qc-only").value === "Ship Friday", "questions: a text-only answer shows in its field");
ok([...saved.querySelectorAll("input")].every(i => i.disabled), "questions: a saved card is read-only");

const legacy = QC.fromSaved('{"question":"Which branch?","choices":["main","dev"]}', "The user answered: dev");
ok(legacy && legacy.querySelectorAll('input[type=radio]')[1].checked, "questions: an old ask's saved answer picks its option");
const legacyOwn = QC.fromSaved('{"question":"Which branch?","choices":["main","dev"]}', "The user answered: release/2");
ok(legacyOwn && legacyOwn.querySelector(".qc-other .qc-text").value === "release/2", "questions: an old ask's own words show in Other");
const stopped = QC.fromSaved(args, "Not answered: the turn was stopped before the user answered the question card.");
ok(stopped && stopped.querySelector(".qc-status").textContent === "Stopped" && !stopped.querySelector('input:checked'), "questions: a stopped card reads Stopped, nothing picked");
const steered = QC.fromSaved(args, "Not answered: the user sent a message instead of answering the question card. Their message comes next; read it as their answer.");
ok(steered && steered.querySelector(".qc-status").textContent === "Answered in chat", "questions: a card answered by a message reads Answered in chat");
ok(QC.fromSaved("{}", "Not asked: write the question.") === null && QC.fromSaved(args, "The user is away and can't answer.") === null, "questions: no card for a refused call or the away-reply");
ok(JSON.stringify(QC.parseResult(QC.fromArgs('{"questions":"[{\\"prompt\\":\\"Size?\\",\\"options\\":[\\"S\\"]}]"}'), 'The user answered the question:\n- q1 ("Size?"): no answer')) === '[{"id":"q1","index":0}]',
  "questions: questions sent as a JSON string; a question with no answer stays empty");

console.log(`${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
