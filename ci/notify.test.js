// Notifications inside the window (frontend/dist/notify.js, app.js reportScreen) in jsdom: node ci/notify.test.js.
// notify_route.go marks a notification in_app when the user is in Argus but not looking at what it is about; it then
// slides in at the top right (newest on top, at most three), a click opens the chat or bot thread it came from, an
// approval or failure stays until closed, the same one twice shows once, and one meant only for the system (in_app
// false) shows nothing here. The window tells the backend what is on screen (SetScreen) and whether it is focused
// (SetFocused). Desktop mode leaves toasts to the shell (osnotify.js), where approvals get the urgent look.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

async function load(desktop) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600; w.__desktop = desktop;
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Finn", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      w.__calls = [];
      const A = w.go.main.App;
      A.SetScreen = async (v, b) => { w.__calls.push(["screen", v, b]); };
      A.SetFocused = async f => { w.__calls.push(["focus", f]); };
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  return w;
}
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
const fire = (w, ev, e) => (w.__ev[ev] || []).forEach(f => f(e));
const now = () => new Date().toISOString();

(async () => {
  const w = await load(false), d = w.document;
  for (let i = 0; i < 60 && !d.querySelector("#avatar"); i++) await tick();
  await tick(200);
  const toasts = () => [...d.querySelectorAll("#noteToasts .ntoast")];

  // what is on screen reaches the backend
  w.__calls.length = 0;
  w.show("settings"); await tick();
  ok(w.__calls.some(c => c[0] === "screen" && c[1] === "settings" && c[2] === ""), "show() reports the view (SetScreen)");
  w.show("work"); await tick();
  ok(w.__calls.some(c => c[0] === "screen" && c[1] === "work"), "back in the chat: reported too");
  w.__calls.length = 0;
  d.hasFocus = () => false; // jsdom's document always has focus; a real blur means another app is in front
  w.dispatchEvent(new w.Event("blur")); await tick();
  ok(w.__calls.some(c => c[0] === "focus" && c[1] === false), "leaving the window reports unfocused (SetFocused false)");
  ok(w.__calls.some(c => c[0] === "screen"), "and what is on screen with it");
  w.__calls.length = 0;
  d.hasFocus = () => true;
  w.dispatchEvent(new w.Event("focus")); await tick();
  ok(w.__calls.some(c => c[0] === "focus" && c[1] === true), "coming back reports focused again");

  // a notification for the system only never shows inside
  fire(w, "notified", { id: "s1", kind: "task", title: "Argus finished", body: "Done.", chat: "c2", at: now(), method: "Windows toast" }); await tick(40);
  ok(toasts().length === 0, "a system-only notification (in_app false) shows no toast");

  // one for elsewhere in Argus does, and opens its chat
  let opened = "";
  w.openChat = id => { opened = id; };
  fire(w, "notified", { id: "a1", kind: "task", title: "Argus finished", body: "Deployed to staging.", chat: "c7", at: now(), in_app: true }); await tick(40);
  ok(toasts().length === 1 && /Argus finished/.test(toasts()[0].textContent) && /Deployed to staging/.test(toasts()[0].textContent), "in_app: a toast with the title and the words");
  fire(w, "notified", { id: "a1", kind: "task", title: "Argus finished", chat: "c7", at: now(), in_app: true }); await tick(40);
  ok(toasts().length === 1, "the same notification twice shows once");
  toasts()[0].click(); await tick(260);
  ok(opened === "c7" && toasts().length === 0, "clicking it opens the chat it came from and dismisses it");

  // a bot's opens its thread
  let shown = null;
  const realShow = w.show;
  w.show = (v, a) => { shown = [v, a]; };
  fire(w, "notified", { id: "b1", kind: "task", title: "Juno: finished", chat: "bot:juno", at: now(), in_app: true }); await tick(40);
  toasts()[0].click(); await tick(260);
  ok(shown && shown[0] === "bots" && shown[1] === "juno", "a bot's notification opens its thread");
  w.show = realShow;

  // the stack
  for (let i = 1; i <= 5; i++) fire(w, "notified", { id: "j" + i, kind: "job", title: "Job " + i, at: now(), in_app: true });
  await tick(260);
  ok(toasts().length === 3 && /Job 5/.test(toasts()[0].textContent), "at most three, newest on top");
  toasts()[0].querySelector(".nx").click(); await tick(260);
  ok(toasts().length === 2 && opened === "c7", "the x dismisses one without opening anything");
  toasts().forEach(t => t.querySelector(".nx").click()); await tick(260);

  // approvals and failures stay until closed; others go by themselves
  fire(w, "notified", { id: "p1", kind: "approval", title: "Agent a1 needs your OK", body: "Run this command?: rm -rf build", chat: "c3", urgency: "critical", at: now(), in_app: true });
  fire(w, "notified", { id: "q1", kind: "job", title: "Background job finished", at: now(), in_app: true });
  await tick(40);
  const appr = toasts().find(t => t.dataset.kind === "approval"), job = toasts().find(t => t.dataset.kind === "job");
  ok(appr && appr.classList.contains("crit") && job && !job.classList.contains("crit"), "an approval gets the urgent look");
  await new Promise(r => setTimeout(r, 7400));
  ok(toasts().length === 1 && toasts()[0].dataset.kind === "approval", "an ordinary toast leaves after a few seconds; the approval stays");
  toasts()[0].click(); await tick(260);
  ok(opened === "c3", "clicking the approval opens the chat that is waiting");

  // the Settings words say when notifications come
  w.show("settings", "notifications"); await tick(200);
  const txt = d.body.textContent;
  ok(/aren't looking at that chat/.test(txt), "Settings explains: only when you aren't looking at that chat");

  // Desktop mode: the shell shows them, not notify.js
  const w2 = await load(true), d2 = w2.document;
  for (let i = 0; i < 100 && !d2.querySelector("#osRail .or-bell"); i++) await tick();
  await tick(100);
  fire(w2, "notified", { id: "d1", kind: "approval", title: "Argus needs your OK", body: "Install ffmpeg?", chat: "c1", urgency: "critical", at: now(), in_app: true }); await tick(60);
  ok(!d2.querySelector("#noteToasts .ntoast"), "Desktop mode: no window toast (the shell has its own)");
  const sh = d2.querySelector("#osToasts .ostoast");
  ok(sh && sh.classList.contains("crit") && /needs your OK/.test(sh.textContent), "the shell's toast shows the approval, urgent");

  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
