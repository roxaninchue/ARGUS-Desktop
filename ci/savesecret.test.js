// save_secret's card (pure_savesecret.go, Unreleased) jsdom test: the agent saves a login it already holds and the
// user confirms on a card titled "Save <label>?" that shows the label, kind, host and username with the password
// masked, offers Save / Not now, says when it replaces a saved secret, and folds like any approval card. It is a
// floor card, so an unanswered one expires to "No answer". The step names what is saved and never a value.
// Run: NODE_PATH=<jsdom> node ci/savesecret.test.js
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
  const last = () => [...d.querySelectorAll("#log .msg.argus")].pop();
  const answers = [];
  const api = w.go && w.go.main && w.go.main.App;
  if (api && api.AnswerChoice) { const orig = api.AnswerChoice; api.AnswerChoice = (id, ch) => { answers.push([id, ch]); return orig(id, ch); }; }
  const rows = [
    { label: "Label", value: "Kitani AI login" }, { label: "Kind", value: "login" }, { label: "Only sent to", value: "kitani.ai" },
    { label: "Username or email", value: "finn@example.com", secret: "false" }, { label: "Password", value: "••••••••", secret: "true" },
  ];
  const card0 = id => ({ id, title: "Save Kitani AI login?", detail: "Kitani AI login · login · only sent to kitani.ai · username or email: finn@example.com · password: ••••••••",
    why: "Argus keeps it in your keychain so you don't have to type it again; it is only ever sent to kitani.ai.", floor: true, kind: "save_secret", rows, yes: "Save", no: "Not now" });

  await w.eval('sendText("keep that login", [], [])'); await tick(20);
  // The step: sealed arguments (Go took the values out), so the label is all there is to show.
  w.fire("tool", { id: "s1", name: "save_secret", args: '{"label":"Kitani AI login","kind":"login","host":"kitani.ai","values":"sealed:sv_0123456789abcdef","fields":["password","username"]}' }); await tick(10);
  const step = last().querySelector(".step");
  ok(!!step && /Saving your Kitani AI login/.test(step.textContent), "the step names what is saved: " + (step ? step.textContent.replace(/\s+/g, " ").slice(0, 60) : "none"));
  w.fire("confirm", card0("k1")); await tick(20);
  const card = last().querySelector(".card.confirm.secretcard");
  ok(!!card, "the save card shows");
  ok(card && /Save Kitani AI login\?/.test(card.querySelector(".title").textContent), "titled Save <label>?");
  const yes = card && card.querySelector(".yes"), no = card && card.querySelector(".no");
  ok(yes && yes.textContent === "Save" && no && no.textContent === "Not now", "Save / Not now: " + (yes && yes.textContent) + " / " + (no && no.textContent));
  ok(card && !card.querySelector(".al"), "no Always allow on a save card");
  const text = card ? card.textContent : "";
  ok(/Kitani AI login/.test(text) && /login/.test(text) && /kitani\.ai/.test(text) && /finn@example\.com/.test(text), "label, kind, host and username are shown");
  ok(card && card.querySelector(".cf-v.masked") && card.querySelector(".cf-v.masked").textContent === "••••••••", "the password is masked");
  ok(card && !card.querySelector(".detail"), "the rows replace the one-line detail");
  ok(!card.querySelector(".cf-replaces"), "a new secret says nothing about replacing");
  yes.click(); await tick(10);
  ok(answers.some(a => a[0] === "k1" && a[1] === "once"), "Save answers yes");
  ok(card.classList.contains("done") && card.classList.contains("folded") && /Approved/.test(card.querySelector(".actions").textContent), "a saved card folds as Approved");
  w.fire("tool_done", { id: "s1", name: "save_secret", result: "Saved Kitani AI login, only sent to kitani.ai. Secret id kitani_ai_login_1a2b: use {{secret:kitani_ai_login_1a2b.username}}" }); await tick(10);

  // Replacing a saved secret says so; Not now declines.
  w.fire("tool", { id: "s2", name: "save_secret", args: '{"label":"GitHub OAuth app","kind":"multi","host":"github.com","values":"sealed:sv_aaaaaaaaaaaaaaaa"}' }); await tick(10);
  w.fire("confirm", Object.assign(card0("k2"), { title: "Replace GitHub OAuth app?", replaces: "Replaces your saved GitHub OAuth app (multi-value secret, github.com)", rows: [{ label: "Client secret", value: "••••••••", secret: "true" }] })); await tick(20);
  const c2 = [...last().querySelectorAll(".card.confirm.secretcard")].pop();
  ok(c2 && c2 !== card && /Replaces your saved GitHub OAuth app \(multi-value secret, github\.com\)/.test(c2.querySelector(".cf-replaces").textContent), "a replacing save says what it replaces");
  c2.querySelector(".no").click(); await tick(10);
  ok(answers.some(a => a[0] === "k2" && a[1] === "no") && /Declined/.test(c2.querySelector(".actions").textContent), "Not now answers no");
  w.fire("tool_done", { id: "s2", name: "save_secret", result: "Not saved: the user said no." }); await tick(10);

  // A floor card: nobody answers in time, it expires to No answer and loses its buttons.
  w.fire("tool", { id: "s3", name: "save_secret", args: '{"label":"Kitani AI login","kind":"login","host":"kitani.ai","values":"sealed:sv_bbbbbbbbbbbbbbbb"}' }); await tick(10);
  w.fire("confirm", card0("k3")); await tick(20);
  const c3 = [...last().querySelectorAll(".card.confirm.secretcard")].pop();
  w.fire("confirm_expired", { id: "k3" }); await tick(20);
  ok(c3 && c3.classList.contains("done") && !c3.querySelector(".actions button") && /No answer/.test(c3.textContent), "an unanswered save card expires to No answer");
  ok(!answers.some(a => a[0] === "k3"), "expiring sends no answer");
  w.fire("done", { route: "Argus Cloud", seconds: 1 }); await tick(30);

  ok(!errs.length, "no script errors: " + errs.slice(0, 3).join(" | "));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
