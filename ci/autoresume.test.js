// jsdom test: a reconnect started from the chat's Reconnect card carries on by itself. Once the account shows
// connected, the card says so and the request resumes with a "✓ Google connected" chip, with no "say continue";
// an older card or a busy turn never fires one. Run: NODE_PATH=<jsdom> node ci/autoresume.test.js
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
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  if (typeof w.show === "function") { w.show("work"); await tick(80); }
  const sent = [];
  w.eval(`(() => { const s = sendText; window.__sent = []; sendText = (t, f, a, n) => { window.__sent.push(t); return s(t, f, a, n); }; })()`);
  const google = () => w.eval("go.main.App.Connectors()").then(v => v.connectors.find(c => c.id === "google"));
  (await google()).status = "expired";
  await w.eval('sendText("please check my mail", [], [])'); await tick(30);
  w.fire("connector_reauth", { id: "google", name: "Google" }); await tick(30);
  const card = [...d.querySelectorAll("#log .card.conn.reauth")].pop();
  ok(!!card, "the Reconnect card shows in the turn");
  w.fire("done", { seconds: 2.6 }); await tick(60);
  card.querySelector(".go").click(); await tick(60);
  ok(!/say/i.test(card.textContent) && /carries on once you're connected/.test(card.textContent), "the card never asks the user to type continue: " + card.querySelector(".actions").textContent.trim());
  const before = w.__sent.length;
  w.fire("connectors", null); await tick(60);
  ok(w.__sent.length === before, "nothing resumes while the account is still connecting");
  (await google()).status = "connected";
  w.fire("connectors", null); await tick(120);
  const last = w.__sent[w.__sent.length - 1] || "";
  ok(w.__sent.length === before + 1 && /^\[Continue\] Google is connected now\./.test(last) && /Call its tools again/.test(last), "the request carries on once connected: " + last.slice(0, 60));
  ok(/Google is connected/.test(card.textContent), "the card says it's connected");
  const chip = [...d.querySelectorAll("#log .msg.user.cont .bubble")].pop();
  ok(chip && /Google connected/.test(chip.textContent) && !/Continue/.test(chip.textContent), "the resume reads as a connected chip: " + (chip && chip.textContent.trim()));
  w.fire("connectors", null); await tick(60);
  ok(w.__sent.length === before + 1, "it resumes once, not on every later change");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
