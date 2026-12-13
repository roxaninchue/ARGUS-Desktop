// Argus_Loop.md Invariant 7 jsdom test: a Full access floor card nobody answers in time (confirm_expired, from
// askWithin in connectors.go) folds to "No answer", loses its buttons, and the step that asked stops waiting.
// Run: NODE_PATH=<jsdom> node ci/floorexpiry.test.js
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
  const answered = [];
  const api = w.go && w.go.main && w.go.main.App;
  if (api && api.AnswerChoice) { const orig = api.AnswerChoice; api.AnswerChoice = (id, ch) => { answered.push(id); return orig(id, ch); }; }
  await w.eval('sendText("publish it", [], [])'); await tick(20);
  w.fire("tool", { id: "f1", name: "run_shell", args: '{"command":"npm publish"}' }); await tick(10);
  w.fire("confirm", { id: "x1", title: "Run a risky command?", detail: "npm publish" }); await tick(20);
  const card = last().querySelector(".card.confirm");
  ok(!!card && !!card.querySelector(".yes"), "the floor card shows with its buttons");
  w.fire("confirm_expired", { id: "x1" }); await tick(20);
  ok(card.classList.contains("done") && !card.querySelector(".actions button"), "expired: the buttons are gone");
  ok(/No answer/.test(card.textContent), "expired: it says no answer came: " + card.textContent.replace(/\s+/g, " ").slice(0, 80));
  ok(card.classList.contains("folded"), "expired: it folds like an answered card");
  ok(!last().querySelector(".step.wait"), "expired: the step stops saying Needs your OK");
  ok(!answered.includes("x1"), "expiring sends no answer of its own");
  w.fire("confirm_expired", { id: "x1" }); w.fire("confirm_expired", { id: "nope" }); await tick(10);
  ok(last().querySelectorAll(".cf-sum").length === 1, "a repeat or unknown expiry changes nothing");
  // An answered card isn't touched by a late expiry.
  w.fire("confirm", { id: "x2", title: "Run a risky command?", detail: "git push" }); await tick(20);
  const c2 = [...last().querySelectorAll(".card.confirm")].pop();
  c2.querySelector(".yes").click(); await tick(10);
  w.fire("confirm_expired", { id: "x2" }); await tick(10);
  ok(/Approved/.test(c2.querySelector(".actions").textContent), "a late expiry leaves an approved card as Approved");
  ok(answered.includes("x2"), "the answer spy sees a real tap (so the no-answer check above means something)");
  w.fire("done", { route: "Argus Cloud", seconds: 1 }); await tick(30);

  ok(!errs.length, "no script errors: " + errs.slice(0, 3).join(" | "));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
