// Desktop widgets (OS shell plan step 6, frontend/dist/oswidgets.js) in jsdom: node ci/oswidgets.test.js.
// Agents (live from "agent" events, waiting first, recent finished when idle), Due today (daily/weekly/once jobs that
// run today, past ones marked Done, flashcards to review) and Now playing (Argus Music with controls). Nothing is drawn
// while a maximised window covers the desktop; it catches up when uncovered. Desktop mode off: no widgets.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

async function load(desktop, setup) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600; w.__desktop = desktop;
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      if (setup) setup(w); // backend fakes in place before the page boots, as the real backend is
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  return w;
}
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
const key = (w, k) => w.dispatchEvent(new w.KeyboardEvent("keydown", { key: k, ctrlKey: true, bubbles: true }));

const fire = (w, ev, v) => (w.__ev[ev] || []).forEach(f => f(v));
const pad = n => String(n).padStart(2, "0");

(async () => {
  const now = new Date(), ymd = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`;
  const day = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"][now.getDay()], tmr = new Date(now.getTime() + 86400000);
  const w = await load(true, w => { const A = w.go.main.App;
    A.Schedules = async () => [
      { name: "late report", when: "daily 23:59", command: "x" },
      { name: "weekly sync", when: "weekly " + day + " 00:00", prompt: "summarise the week" },
      { name: "essay due", when: "once " + ymd + " 23:58", prompt: "remind me" },
      { name: "poll", when: "hourly", command: "y" },
      { name: "tomorrow", when: `once ${tmr.getFullYear()}-${pad(tmr.getMonth() + 1)}-${pad(tmr.getDate())} 09:00`, command: "z" },
      { name: "raw", when: "*/5 * * * *", command: "c" }];
    A.Agents = async () => [];
  }), d = w.document;
  const A = w.go.main.App;
  for (let i = 0; i < 100 && !d.getElementById("osCentre"); i++) await tick();
  await tick(150);
  const centre = d.getElementById("osCentre");
  ok(centre.classList.contains("covered") && ![...centre.querySelectorAll(".ow-b")].some(b => b.innerHTML), "workspace 1: the chat covers the desktop, nothing drawn");
  key(w, "2"); await tick(150);
  const wg = () => centre.querySelector(".oc-widgets");
  ok(wg() && wg().querySelectorAll(".ow").length === 3, "an empty workspace shows three widgets under the clock");
  const card = c => centre.querySelector(".ow-" + c + " .ow-b");

  // Due today
  const due = [...card("due").querySelectorAll(".ow-r")].map(r => r.textContent);
  ok(due.length === 3 && /essay due/.test(due[0]) && /late report/.test(due[1]), "due today: what's still ahead today, in time order (" + due.length + ")");
  ok(!due.some(t => /weekly sync/.test(t)), "past ones leave Home instead of sitting greyed as Done");
  ok(/Argus task/.test(due[0]) && /Job/.test(due[1]), "a prompt is an Argus task, a command a Job");
  ok(/10 flashcards due/.test(due[2]), "flashcards due across decks (7 + 3)");
  ok(!due.some(t => /poll|tomorrow|raw/.test(t)), "hourly, other days and raw cron lines are not due things");
  const T = w.ArgusWidgets.today, at = new Date(2026, 11, 9, 12, 0); // a Wednesday
  ok(T("daily 7:05", at) === 425 && T("weekly wednesday 18:30", at) === 1110 && T("weekly mon 18:30", at) === -1 && T("once 2026-12-09 08:00", at) === 480 && T("daily 25:00", at) === -1, "today() reads daily, weekly (any day spelling), once, and rejects bad times");
  let shown = "";
  w.show = (v, a) => { shown = v + ":" + (a || ""); };
  card("due").querySelector("[data-go=learn]").click();
  ok(shown === "learn:NET103", "the flashcards row opens the first deck with cards due");

  // Agents
  ok(centre.querySelector(".ow-agents").hidden && !card("agents").textContent.trim(), "no agents: the card hides instead of saying so");
  fire(w, "agent", { handle: "a1", task: "Refactor price.ts", conv: "c1", status: "running", started: 1 });
  fire(w, "agent", { handle: "a2", task: "Approve the deploy", conv: "c2", status: "waiting", started: 2 });
  await tick();
  let rows = [...card("agents").querySelectorAll(".ow-r")];
  ok(rows.length === 2 && /Approve the deploy/.test(rows[0].textContent) && /Needs you/.test(rows[0].textContent) && /Running/.test(rows[1].textContent), "an agent event shows at once; one waiting on you comes first");
  ok(centre.querySelector(".ow-agents").classList.contains("live"), "the card lights up while agents work");
  let opened = ""; w.openChat = id => { opened = id; };
  rows[1].click(); await tick(60);
  ok(opened === "c1" && w.ArgusWM.isOpen("main"), "clicking an agent opens the chat window on its chat");
  w.ArgusWM.close("main"); await tick(60);
  fire(w, "agent_removed", "a2"); fire(w, "agent", { handle: "a1", task: "Refactor price.ts", conv: "c1", status: "done", ended: Date.now() });
  await tick();
  rows = [...card("agents").querySelectorAll(".ow-r")];
  ok(rows.length === 0 && centre.querySelector(".ow-agents").hidden, "idle: a finished run leaves Home");
  fire(w, "agent", { handle: "a3", task: "Nightly build", conv: "c3", status: "failed", ended: Date.now() }); await tick();
  rows = [...card("agents").querySelectorAll(".ow-r")];
  ok(rows.length === 1 && /Failed/.test(rows[0].textContent) && centre.querySelector(".ow-agents").classList.contains("alert"), "a recent failure shows, flagged");
  rows[0].click(); await tick(60); w.ArgusWM.close("main"); await tick(60);
  ok(centre.querySelector(".ow-agents").hidden, "once opened, the failure leaves Home");

  // Now playing
  ok(centre.querySelector(".ow-music").hidden, "nothing playing: the card hides");
  let playing = false, calls = [];
  w.ArgusMusic = { cur: () => ({ k: "t1", t: "Teardrop", a: "Massive Attack" }), playing: () => playing, state: () => ({ pos_ms: 30000, dur_ms: 120000 }),
    mi: n => `<svg data-n="${n}"></svg>`, cover: () => '<span class="mzart sm"></span>', toggle: () => { calls.push("toggle"); playing = !playing; }, next: () => calls.push("next"), prev: () => calls.push("prev") };
  w.dispatchEvent(new w.CustomEvent("argusmedia:player")); await tick();
  ok(/Teardrop/.test(card("music").textContent) && /Massive Attack/.test(card("music").textContent) && parseFloat(card("music").querySelector(".ow-bar i").style.width) === 25, "a song shows with its artist and progress");
  card("music").querySelector("[data-m=toggle]").click(); await tick(100);
  ok(calls[0] === "toggle" && card("music").querySelector("[data-m=toggle] [data-n=pause]") && centre.querySelector(".ow-music").classList.contains("live"), "play/pause works and the button follows");
  card("music").querySelector("[data-m=next]").click(); ok(calls.includes("next"), "skip works");

  // Covered: nothing drawn until it shows again
  key(w, "1"); await tick(80);
  ok(centre.classList.contains("covered"), "back to workspace 1: covered");
  const before = card("agents").innerHTML;
  fire(w, "agent", { handle: "a3", task: "Write the changelog", conv: "c3", status: "running", started: 3 }); await tick();
  ok(card("agents").innerHTML === before, "while covered, an agent event draws nothing");
  key(w, "2"); await tick(80);
  ok(/Write the changelog/.test(card("agents").textContent), "uncovered: it catches up at once");

  const w2 = await load(false), d2 = w2.document;
  for (let i = 0; i < 60 && !d2.querySelector("#avatar"); i++) await tick();
  await tick(200);
  ok(!d2.querySelector(".oc-widgets"), "Desktop mode off: no widgets");
  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
