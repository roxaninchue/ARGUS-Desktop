// Unreleased jsdom test (the owner, 2026-12-04): an agent's thread is Argus's chat. The roster isn't beside an open
// thread (the left rail lists the team), the header carries the row's Delete, and the composer has the model pill,
// the Build · Ask chip and the mic; replies have Copy · Quote · Retry, and Quote / Retry reach the bot.
// Run: NODE_PATH=<jsdom> node ci/botchat.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
// The Team view's fake bots, shared with ci/bots_shots.py.
const BOTS = (() => { const s = fs.readFileSync(path.join(__dirname, "bots_shots.py"), "utf8"); return /BOTS = r"""\n([\s\S]*?)\n"""/.exec(s)[1]; })();

(async () => {
  const html = require("./apps.js")(fs.readFileSync(path.join(dist, "index.html"), "utf8"), ["bots"]); // Store apps (store.js)
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const calls = [];
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      Object.defineProperty(w.navigator, "clipboard", { value: { writeText: t => { calls.push(["copy", t]); return Promise.resolve(); } }, configurable: true });
      w.eval(mock);
      w.eval(BOTS);
      w.__calls = calls;
      w.eval(`Object.assign(window.__botA, {
        BotModel: async id => (window.__calls.push(["BotModel", id]), { auto: false, provider: "groq", model: "qwen/qwen3-32b", short: "qwen3-32b", label: "Groq · qwen/qwen3-32b", own: true }),
        SetBotModel: async (id, p, m) => (window.__calls.push(["SetBotModel", id, p, m]), p === "auto" ? { auto: true, provider: "auto", short: "Auto", own: true } : { auto: false, provider: p, model: m, short: m, own: true }),
        BotRetry: async id => (window.__calls.push(["BotRetry", id]), "ok"),
        BotSend: async (id, t) => (window.__calls.push(["BotSend", id, t]), "ok"),
      });`);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  w.show("bots", "nova"); await tick(300);
  const shell = d.querySelector(".bots-shell"), roster = d.querySelector(".bots-roster"), thread = d.querySelector(".bot-thread");
  ok(thread && shell.classList.contains("has-thread"), "an agent's thread opens");
  ok(roster && w.getComputedStyle(roster).display === "none", "the big roster is gone while a thread is open (the rail lists the team)");
  ok(!d.querySelector(".bot-tback"), "no Back arrow beside the X (both went back to the roster)");
  const acts = [...d.querySelectorAll(".bot-tacts .bot-tbtn")].map(b => b.dataset.a);
  ok(acts.join(",") === "fresh,edit,del,close", "header: New conversation, Edit, Delete, Close: " + acts.join(","));
  ok(d.querySelector('.bot-caps [data-a="desk"]') && d.querySelector('.bot-caps [data-a="term"]') && d.querySelector('.bot-caps [data-a="folder"]'), "Desktop, Terminal and Files stay in the header strip");

  const pill = d.querySelector(".bot-composer .bot-mpill"), chip = d.querySelector(".bot-composer .bot-mchip"), mic = d.querySelector(".bot-composer .bot-mic");
  ok(pill && chip && mic, "the composer has the model pill, the mode chip and the mic");
  ok(pill && /qwen3-32b/.test(pill.textContent) && pill.classList.contains("own"), "the pill shows the agent's own model: " + (pill && pill.textContent.trim()));
  ok(calls.some(c => c[0] === "BotModel" && c[1] === "nova"), "the pill reads BotModel for this agent");
  ok(chip && /build/i.test(chip.textContent) && /auto/i.test(chip.textContent), "the chip shows the chat's modes: " + (chip && chip.textContent.trim()));

  pill.click(); await tick(80);
  const menu = d.querySelector("#mpmenu");
  ok(menu && /Applies to this agent/.test(menu.textContent), "the pill opens the model menu for this agent");
  const autoRow = menu && menu.querySelector('.mprow.auto');
  ok(menu && menu.querySelector(".mprow.dflt"), "the menu offers Use my default (the agent has its own model)");
  if (autoRow) { autoRow.click(); await tick(120); }
  ok(calls.some(c => c[0] === "SetBotModel" && c[1] === "nova" && c[2] === "auto"), "picking Auto calls SetBotModel(nova, auto)");
  ok(/Auto/.test(d.querySelector(".bot-composer .bot-mpill").textContent), "the pill then says Auto");

  d.querySelector(".bot-composer .bot-mchip").click(); await tick(60);
  const pop = d.querySelector(".bot-modepop");
  ok(pop && !pop.closest(".inbox"), "the chip opens the mode panel outside the composer box");
  pop.querySelector('[data-m="plan"]').click(); await tick(80);
  ok(w.eval("MODES.work_mode") === "plan" && /plan/i.test(d.querySelector(".bot-composer .bot-mchip").textContent), "Plan in the agent's panel switches the shared work mode");
  pop.querySelector('[data-m="build"]').click(); await tick(60);
  d.body.click(); await tick();
  ok(!d.querySelector(".bot-modepop"), "a click outside closes the panel");

  const gms = [...d.querySelectorAll(".bot-tlog .bot-gm")];
  ok(gms.length >= 1, "replies carry the action row");
  const last = gms[gms.length - 1];
  const kinds = [...last.querySelectorAll(".bga")].map(b => b.dataset.a).join(",");
  ok(kinds === "copy,quote,retry", "the newest reply has Copy · Quote · Retry: " + kinds);
  last.querySelector('[data-a="copy"]').click(); await tick();
  ok(calls.some(c => c[0] === "copy" && /Two of three changed prices/.test(c[1])), "Copy copies the reply");
  last.querySelector('[data-a="quote"]').click(); await tick(60);
  const qrow = d.querySelector(".bot-composer .bot-quote");
  ok(qrow && qrow.classList.contains("show") && /Two of three/.test(qrow.textContent) && /Replying to Nova/.test(qrow.textContent), "Quote puts the reply over the agent's composer");
  ok(!d.querySelector("#composer .quoterow.show"), "and not over Argus's main composer");
  const inp = d.querySelector(".bot-tinput"); inp.value = "Which one is cheapest now?"; inp.dispatchEvent(new w.Event("input"));
  inp.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Enter", bubbles: true })); await tick(120);
  const sent = calls.find(c => c[0] === "BotSend");
  ok(sent && /^> Two of three/.test(sent[2]) && /\n\nWhich one is cheapest now\?$/.test(sent[2]), "the quote goes with the message, as > lines: " + JSON.stringify(sent && sent[2]).slice(0, 80));
  await tick(200);
  const ub = [...d.querySelectorAll(".bot-tlog .bot-umsg .bubble.has-quote")];
  ok(ub.length && /Which one is cheapest/.test(ub[ub.length - 1].textContent), "your message shows the quote above your words");

  // Retry: back to a finished thread (the mock never finishes the send above).
  w.eval("window.__botA.BotGet = async id => ({ bot: Object.assign({}, (await window.__botA.BotsList()).bots.find(b => b.id === id), { running: false }), instructions: '', messages: [{ role: 'user', content: 'hi', at: Date.now() - 9e4 }, { role: 'assistant', content: 'Hello there.', at: Date.now() - 6e4 }] })");
  await w.Bots.openBot("vega"); await tick(200);
  const r = [...d.querySelectorAll(".bot-tlog .bot-gm")].pop();
  const rb = r && r.querySelector('[data-a="retry"]');
  ok(rb, "Retry shows on the newest reply");
  if (rb) { rb.click(); await tick(100); }
  ok(calls.some(c => c[0] === "BotRetry" && c[1] === "vega"), "Retry asks the agent again (BotRetry)");

  w.Bots.openBot("vega"); await tick(150);
  d.querySelector('.bot-tacts [data-a="close"]').click(); await tick(100);
  ok(!d.querySelector(".bot-thread") && w.getComputedStyle(d.querySelector(".bots-roster")).display !== "none", "X goes back to the team page");
  const bad = errs.filter(e => !/canvas|getContext|Not implemented/i.test(e));
  ok(!bad.length, "no script errors" + (bad.length ? ": " + bad.slice(0, 3).join(" | ") : ""));
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("Error " + (e && e.stack || e)); process.exit(1); });
