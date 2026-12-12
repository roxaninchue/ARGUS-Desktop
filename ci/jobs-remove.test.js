// Unreleased (Finn, 12 Dec 2026): remove jobs from Background Tasks (run: node ci/jobs-remove.test.js, jsdom on
// NODE_PATH). "Finished jobs stay there forever."
//  1. jobs-logic.js: parsing job_log's list, and the removal store (a row hides at once, comes back only when the app
//     couldn't remove it, and a poll that was already on its way can't bring a removed row back).
//  2. The Overview card (rails.js): each row has an × (aria-label "Remove task", keyboard-focusable) that removes it
//     without opening the Jobs page; Clear beside the count removes every finished job and shows only while one is
//     listed; a running job is removed through JobDismiss, which stops it first (jobs_dismiss_app.go).
//  3. The Jobs page ("See all"): the same × per row and a Clear button.
const fs = require("fs"), path = require("path");
const dist = path.join(__dirname, "..", "frontend", "dist");
const L = require(path.join(dist, "jobs-logic.js"));

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

// A stand-in for the Go side: the same rules as tools.Jobs.Dismiss / ClearFinished.
function fakeBackend(jobs) {
  const B = { jobs: jobs.map(j => Object.assign({}, j)), calls: [], stuck: new Set() };
  B.list = () => B.jobs.length ? B.jobs.map(j => `Job ${j.id} [${j.state}] ${j.cmd}\n   ${j.last || ""}`).join("\n") + "\n" : "No background jobs.";
  B.api = {
    Jobs: async () => B.list(),
    JobDismiss: async id => {
      B.calls.push(["dismiss", id]);
      const j = B.jobs.find(x => x.id === id);
      if (!j) return { removed: false, stopped: false, error: `No job ${id}.` };
      const running = /^running/.test(j.state);
      if (running && B.stuck.has(id)) return { removed: false, stopped: true, error: `Job ${id} didn't stop yet, so it stays listed.` };
      if (running) B.killed = (B.killed || []).concat(id);
      B.jobs = B.jobs.filter(x => x !== j);
      return { removed: true, stopped: running };
    },
    JobsClear: async () => {
      B.calls.push(["clear"]);
      const before = B.jobs.length;
      B.jobs = B.jobs.filter(j => !/^exited/.test(j.state));
      return before - B.jobs.length;
    },
  };
  return B;
}
const seed = () => [
  { id: 1, state: "exited -1", cmd: "perchm login google 2>&1" },
  { id: 2, state: "exited 0", cmd: "perch login github 2>&1" },
  { id: 3, state: "running 4m12s", cmd: "pnpm dev", last: "ready on http://localhost:5173" },
];

(async () => {
  // ---------- 1. logic ----------
  const p = L.parse("Job 2 [exited 0] perch login github 2>&1");
  ok(p && p.id === 2 && p.finished && !p.running && p.cmd === "perch login github 2>&1", "parse a finished job: " + JSON.stringify(p));
  ok(L.parse("Job 3 [running 4m12s] pnpm dev").running && !L.isFinished("Job 3 [running 4m12s] pnpm dev"), "parse a running job");
  ok(L.isFinished("Job 1 [exited -1] perchm login google 2>&1"), "exited -1 (killed) counts as finished");
  ok(L.parse("   ready on :5173") === null && L.jobId("No background jobs.") === 0, "non-job lines aren't jobs");

  {
    const B = fakeBackend(seed());
    const S = L.Removals();
    const lines = B.list().split("\n").filter(l => /^Job/.test(l));
    let draws = 0, seenDuring = null;
    const redraw = () => { draws++; if (seenDuring === null) seenDuring = S.visible(lines).map(L.jobId); };
    const r = await L.removeJob(B.api, S, 1, redraw);
    ok(r.removed && !r.stopped, "removeJob on a finished job: " + JSON.stringify(r));
    ok(JSON.stringify(seenDuring) === "[2,3]", "the row hides at once, before the app answers: " + JSON.stringify(seenDuring));
    ok(draws === 2, "redrawn when it starts and when it settles (" + draws + ")");
    // A poll that left before the removal returns the old list: the row stays gone.
    ok(JSON.stringify(S.visible(lines).map(L.jobId)) === "[2,3]", "a stale poll can't bring the removed row back");
    const r3 = await L.removeJob(B.api, S, 3, null);
    ok(r3.removed && r3.stopped && (B.killed || []).includes(3), "a running job is stopped, then removed: " + JSON.stringify(r3));
    // Stuck: a running job that didn't stop stays listed.
    const B2 = fakeBackend(seed()); B2.stuck.add(3);
    const S2 = L.Removals();
    const r4 = await L.removeJob(B2.api, S2, 3, null);
    ok(!r4.removed && /didn't stop/.test(r4.error), "a running job that won't stop isn't removed: " + JSON.stringify(r4));
    ok(S2.visible(B2.list().split("\n")).some(l => L.jobId(l) === 3), "…and its row comes back (no process without a row)");
    // The call itself failing puts the row back too.
    const S3 = L.Removals();
    const r5 = await L.removeJob({ JobDismiss: async () => { throw new Error("binding gone"); } }, S3, 2, null);
    ok(!r5.removed && S3.visible(["Job 2 [exited 0] x"]).length === 1, "a failed call puts the row back");
    // An id the app no longer has counts as gone.
    const S4 = L.Removals();
    await L.removeJob(B.api, S4, 99, null);
    ok(S4.gone.has(99), "'No job 99.' counts as already removed");
    const r6 = await L.removeJob({}, L.Removals(), 2, null);
    ok(!r6.removed && r6.error, "no JobDismiss binding: nothing hidden, an error back");
  }
  {
    const B = fakeBackend(seed());
    const S = L.Removals();
    const lines = B.list().split("\n").filter(l => /^Job/.test(l));
    let during = null;
    const nn = await L.clearFinished(B.api, S, lines, () => { if (during === null) during = S.visible(lines).map(L.jobId); });
    ok(nn === 2 && JSON.stringify(during) === "[3]", "clearFinished hides finished rows at once and the app removes 2 (" + nn + ", " + JSON.stringify(during) + ")");
    ok(B.jobs.length === 1 && B.jobs[0].id === 3 && !(B.killed || []).length, "Clear leaves the running job alone");
    ok(await L.clearFinished(B.api, S, B.list().split("\n"), null) === 0 && B.calls.filter(c => c[0] === "clear").length === 1, "nothing finished: Clear makes no call");
    const S2 = L.Removals();
    const bad = await L.clearFinished({ JobsClear: async () => { throw new Error("x"); } }, S2, lines, null);
    ok(bad === 0 && S2.visible(lines).length === 3, "a failed Clear puts the rows back");
  }

  // ---------- 2/3. the Overview card and the Jobs page (jsdom) ----------
  let JSDOM, VirtualConsole;
  try { ({ JSDOM, VirtualConsole } = require("jsdom")); } catch (e) {
    console.log("FAIL jsdom isn't on NODE_PATH (npm i jsdom; export NODE_PATH=<that>/node_modules)");
    console.log(`${n - fails}/${n + 1} passed`); process.exit(1);
  }
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  ok(/<script src="jobs-logic.js"><\/script>[\s\S]*<script src="app.js"><\/script>[\s\S]*<script src="rails.js"><\/script>/.test(html), "index.html loads jobs-logic.js before app.js and rails.js");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const B = fakeBackend(seed());
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark";
      w.innerWidth = 1400;
      w.localStorage.setItem("argus-overview-rail", "open");
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      Object.assign(w.go.main.App, B.api);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !w.Rails; i++) await tick(30);
  ok(!!w.ArgusJobsLogic, "jobs-logic.js is loaded in the page");
  await w.Rails.refreshOverview(); await tick();
  const card = () => d.querySelector("#overviewRail");
  const sec = () => [...card().querySelectorAll(".ov-sec")].find(s => /Background Tasks/.test(s.textContent));
  ok(!!card() && !!sec(), "the Overview's Background Tasks section is drawn");
  const rows = () => [...sec().querySelectorAll(".ov-jrow")];
  ok(rows().length === 3, "three rows (" + rows().length + ")");
  ok(sec().querySelector(".ov-cnt").textContent.trim() === "3", "count 3");
  const xs = () => rows().map(r => r.querySelector("button.ov-x"));
  ok(xs().every(x => x && x.getAttribute("aria-label") === "Remove task" && x.tabIndex >= 0 && x.type === "button"), "each row has a focusable × button with aria-label 'Remove task'");
  ok(rows().every(r => r.querySelector(".ov-task") && !r.querySelector(".ov-task .ov-x")), "the × isn't nested inside the row's own button");
  ok(xs()[2].title === "Stop and remove" && xs()[0].title === "Remove", "the running job's × says it stops it: " + xs()[2].title);
  const clr = () => sec().querySelector(".ov-sechd .ov-clear");
  ok(!!clr() && clr().textContent.trim() === "Clear", "Clear shows in the header while a finished job is listed");
  ok(clr().previousElementSibling && clr().previousElementSibling.classList.contains("ov-cnt"), "Clear sits next to the count");
  // CSS: hidden until hover / focus-within.
  const css = fs.readFileSync(path.join(dist, "rails.css"), "utf8");
  ok(/\.ov-x \{[^}]*opacity: 0;/.test(css) && /\.ov-jrow:hover \.ov-x, \.ov-jrow:focus-within \.ov-x \{ opacity: 1;/.test(css), "rails.css: × hidden until the row is hovered or has focus");

  // × on a finished row: removed, the Jobs page doesn't open.
  let opened = [];
  const realShow = w.show; w.show = v => { opened.push(v); return Promise.resolve(); };
  xs()[0].dispatchEvent(new w.MouseEvent("click", { bubbles: true, cancelable: true }));
  await tick(60);
  ok(B.calls.some(c => c[0] === "dismiss" && c[1] === 1), "JobDismiss(1) called");
  ok(opened.length === 0, "the × doesn't open the Jobs page (" + JSON.stringify(opened) + ")");
  ok(rows().length === 2 && !/perchm login google/.test(sec().textContent), "the row is gone");
  ok(sec().querySelector(".ov-cnt").textContent.trim() === "2", "count 2");
  // A poll after it (the 15 s timer, jobs_changed) doesn't bring it back.
  await w.Rails.refreshOverview(); await tick();
  ok(rows().length === 2, "still 2 after a poll");
  // A click on the row itself still opens the Jobs page.
  rows()[0].querySelector(".ov-task").click(); await tick();
  ok(opened.includes("jobs"), "clicking the row (not the ×) still opens the Jobs page");
  opened = [];

  // Clear: removes the finished one, keeps the running one, then hides.
  clr().click(); await tick(60);
  ok(B.calls.some(c => c[0] === "clear"), "JobsClear called");
  ok(rows().length === 1 && /pnpm dev/.test(sec().textContent), "Clear left only the running job");
  ok(!clr(), "Clear is gone with no finished job listed");
  ok(opened.length === 0, "Clear doesn't open the Jobs page");

  // A running job that won't stop stays listed and says why.
  B.stuck.add(3);
  xs()[0].click(); await tick(60);
  ok(rows().length === 1, "a running job that didn't stop keeps its row");
  ok(/didn't stop yet/.test(sec().textContent), "…and the card says so: " + (sec().querySelector(".ov-jnote") || {}).textContent);
  B.stuck.delete(3);
  xs()[0].click(); await tick(60);
  ok((B.killed || []).includes(3) && rows().length === 0 && /No running tasks/.test(sec().textContent), "× on a running job stops it and removes it");
  ok(sec().querySelector(".ov-cnt").textContent.trim() === "0", "count 0");

  // ---------- 3. the Jobs page ("See all") ----------
  w.show = realShow;
  B.jobs = seed().map(j => Object.assign({}, j, { id: j.id + 10 }));
  B.calls = []; B.killed = [];
  await w.show("jobs"); await tick(120);
  const jrows = () => [...d.querySelectorAll(".rows .r.jobrow")];
  ok(jrows().length === 3, "Jobs page lists 3 (" + jrows().length + ")");
  const jx = () => jrows().map(r => r.querySelector("button.jobx"));
  ok(jx().every(x => x && x.getAttribute("aria-label") === "Remove task"), "each Jobs page row has an × with aria-label 'Remove task'");
  const pclr = () => d.querySelector(".jobs-clear");
  ok(pclr() && pclr().style.display !== "none", "Jobs page shows Clear while a finished job is listed");
  jx()[0].click(); await tick(80);
  ok(B.calls.some(c => c[0] === "dismiss" && c[1] === 11) && jrows().length === 2, "× on the Jobs page removes the row");
  pclr().click(); await tick(80);
  ok(jrows().length === 1 && /pnpm dev/.test(jrows()[0].textContent), "Clear on the Jobs page leaves the running job");
  ok(pclr().style.display === "none", "Clear hides with no finished job");
  jx()[0].click(); await tick(80);
  ok(B.killed.includes(13) && jrows().length === 0, "× on a running job on the Jobs page stops and removes it");
  const scss = fs.readFileSync(path.join(dist, "style.css"), "utf8");
  ok(/\.rows \.jobrow:hover \.jobx, \.rows \.jobrow:focus-within \.jobx \{ opacity: 1; \}/.test(scss), "style.css: the Jobs page × shows on hover / focus-within");

  console.log(`${n - fails}/${n} passed`);
  d.body.innerHTML = "";
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
