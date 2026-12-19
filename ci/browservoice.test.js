// Voice in the Browser (browser-voice.js). Run: node ci/browservoice.test.js (jsdom on NODE_PATH).
//  - the toolbar has a mic and the shortcut is Ctrl+Shift+M, which never reaches the page;
//  - a tap starts and a second press sends; holding it and letting go sends; Escape cancels;
//  - the words go to Argus with the page they were said on, after a short moment to cancel or edit them;
//  - with the address bar focused, the words go there instead;
//  - the same keys from a native page (browser_voice_key) work the same way;
//  - the chat's mic (composer.js) reports its state to the surface that borrowed it and shows its notes there.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

(async () => {
  const dom = new JSDOM(`<!doctype html><body><div id="v"></div></body>`, {
    url: "http://argus.test/", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
  });
  const w = dom.window, d = w.document;
  w.esc = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  w.ResizeObserver = class { observe() {} disconnect() {} unobserve() {} };
  w.BrandName = { NAME: "Argus" };
  w.view = "browser";
  const handlers = {};
  w.on = (n, f) => { handlers[n] = f; };
  const sentToPage = [], navs = [], sent = [];
  const view = { ok: true, native: false, name: "Chromium", url: "https://shop.example/cart", title: "Cart", current: "1", tabs: [{ id: "1", url: "https://shop.example/cart", title: "Cart" }] };
  w.go = { main: { App: new Proxy({}, { get: (_, k) => async (...a) => {
    if (k === "BrowserSend") { sentToPage.push(...a[0]); return; }
    if (k === "BrowserNavigate") { navs.push(a[0]); return Object.assign({}, view, { url: "https://example.com/" }); }
    return /^Browser(Open|Tabs|NewTab|SwitchTab)$/.test(k) ? view : k === "BrowserAgentTabs" ? [] : {};
  } }) } };
  w.sendText = (text, files, att, now) => { sent.push({ text, files, att, now }); };
  // The chat's mic, as composer.js lends it: who borrowed it and what it was told.
  const mic = { calls: [], stops: [], rec: false, opts: null, input: null };
  w.ComposerState = {
    recBot: () => (mic.rec ? "browser" : ""),
    starting: () => false,
    micClickFor: (input, btn, bot, opts) => { mic.calls.push(bot); mic.input = input; mic.opts = opts; },
    stop: cancel => { mic.stops.push(!!cancel); mic.rec = false; mic.opts.state("idle"); },
  };
  w.ComposerState.micClickFor.rebind = () => {};
  const recNow = () => { mic.rec = true; mic.opts.state("rec"); };
  const words = t => { mic.opts.state("busy"); mic.opts.state("idle"); mic.input.value = t; mic.input.dispatchEvent(new w.Event("input")); };

  w.eval(fs.readFileSync(path.join(dist, "browser.js"), "utf8") + "\nwindow.ArgusBrowser = ArgusBrowser;");
  w.eval(fs.readFileSync(path.join(dist, "browser-voice.js"), "utf8") + "\nwindow.ArgusBrowserVoice = ArgusBrowserVoice;");
  const el = d.getElementById("v");
  w.ArgusBrowser.mount(el);
  for (let i = 0; i < 60 && !el.querySelector(".ab-tab"); i++) await tick();
  const bar = el.querySelector(".ab-voice"), btn = el.querySelector(".ab-mic"), sink = el.querySelector(".ab-sink");
  ok(btn && /Ctrl\+Shift\+M/.test(btn.title), "the toolbar has a mic that names its shortcut: " + (btn && btn.title));
  ok(bar && bar.hidden, "the voice bar is hidden until it's used");

  const key = (type, o, at = sink) => { const e = new w.KeyboardEvent(type, Object.assign({ bubbles: true, cancelable: true }, o)); at.dispatchEvent(e); return e; };
  const M = { key: "M", code: "KeyM", ctrlKey: true, shiftKey: true };

  // 1. A tap starts listening; the key never reaches the page.
  sink.focus();
  const e1 = key("keydown", M);
  ok(e1.defaultPrevented && mic.calls.length === 1 && mic.calls[0] === "browser", "Ctrl+Shift+M in the page starts the mic for the browser");
  key("keyup", M);
  await tick();
  ok(!sentToPage.some(x => /m/i.test(x.key || x.text || "")), "the shortcut isn't typed into the page");
  recNow();
  ok(!bar.hidden && bar.classList.contains("rec") && /Listening/.test(bar.textContent), "the bar says it's listening");
  ok(/to send/.test(bar.textContent) && /Esc cancels/.test(bar.textContent), "after a tap the bar says how to send and cancel");
  ok(mic.stops.length === 0, "a tap doesn't stop the recording");
  key("keydown", M); key("keyup", M);
  ok(mic.stops[0] === false, "a second press stops and transcribes");

  // 2. The words go to Argus with the page, after a moment.
  words("summarize this page");
  ok(bar.classList.contains("review") && /summarize this page/.test(bar.textContent), "the words show before they're sent");
  ok(sent.length === 0, "nothing is sent at once");
  await tick(1550);
  ok(sent.length === 1 && sent[0].text === "summarize this page\n\n(Said in the Browser, on https://shop.example/cart)", "sent to Argus with the page: " + JSON.stringify(sent[0] && sent[0].text));
  ok(bar.classList.contains("sent") && /Sent to Argus/.test(bar.textContent), "the bar confirms it was sent");

  // 3. Hold to talk: letting go sends.
  mic.stops.length = 0;
  key("keydown", M); recNow();
  await tick(520);
  key("keyup", { key: "m", code: "KeyM", ctrlKey: true });
  ok(mic.stops[0] === false, "holding the shortcut and letting go sends (Shift let go first)");

  // 4. Escape cancels a review: nothing is sent.
  words("close all tabs");
  const esc = key("keydown", { key: "Escape" });
  await tick(1550);
  ok(esc.defaultPrevented && sent.length === 1 && bar.hidden, "Escape cancels before it's sent");

  // 5. Pressing again during the moment sends at once; clicking the words edits them.
  key("keydown", M); recNow(); key("keyup", M); key("keydown", M); key("keyup", M);
  words("add milk to the cart");
  key("keydown", M); key("keyup", M);
  ok(sent.length === 2 && /^add milk to the cart/.test(sent[1].text), "pressing again during the moment sends now");
  key("keydown", M); recNow(); key("keyup", M); key("keydown", M); key("keyup", M);
  words("find red shoe");
  bar.querySelector(".abv-said").click();
  await tick();
  const inp = bar.querySelector(".abv-in");
  ok(inp && inp.value === "find red shoe", "clicking the words opens them to edit");
  await tick(1550);
  ok(sent.length === 2, "editing stops the countdown");
  inp.value = "find red shoes in size 10";
  bar.querySelector(".abv-form").dispatchEvent(new w.Event("submit", { cancelable: true }));
  ok(sent.length === 3 && /^find red shoes in size 10\n/.test(sent[2].text), "the edited words are sent");

  // 6. With the address bar focused, the words go there.
  const addr = el.querySelector(".ab-addr");
  addr.focus();
  key("keydown", M, addr); recNow(); key("keyup", M, addr); key("keydown", M, addr); key("keyup", M, addr);
  words("wikipedia.org");
  await tick(60);
  ok(navs.includes("wikipedia.org") && sent.length === 3, "with the address bar focused, the words open the page: " + JSON.stringify(navs));

  // 7. From a native page: Go's browser_voice_key events.
  const before = mic.calls.length;
  ok(typeof handlers.browser_voice_key === "function", "the view listens for the shortcut from a native page");
  d.activeElement && d.activeElement.blur && d.activeElement.blur();
  handlers.browser_voice_key("down"); recNow();
  ok(mic.calls.length === before + 1, "a native page's Ctrl+Shift+M starts the mic");
  handlers.browser_voice_key("esc");
  ok(mic.stops[mic.stops.length - 1] === true && bar.hidden, "a native page's Escape cancels the recording");
  handlers.browser_voice_key("up");

  // 8. Other keys stay the page's; the mic's notes show in the bar.
  const n = mic.calls.length;
  sink.focus();
  key("keydown", { key: "M", code: "KeyM", ctrlKey: true, shiftKey: true, altKey: true });
  key("keydown", { key: "m", code: "KeyM", ctrlKey: true });
  ok(mic.calls.length === n, "Ctrl+Alt+Shift+M and Ctrl+M are left to the page");
  btn.click();
  mic.opts.say("Nothing was recorded. Check that a microphone is connected and allowed.");
  ok(mic.calls.length === n + 1 && /Nothing was recorded/.test(bar.textContent), "the toolbar mic starts it, and the mic's notes show in the bar");

  // 9. composer.js lends the mic with state and notes, and puts its setup card on the borrower's host.
  const comp = fs.readFileSync(path.join(dist, "composer.js"), "utf8");
  ok(/function micClickFor\(input, btn, bot, opts\)/.test(comp) && /micState\(onOff \? "rec" : "idle"\)/.test(comp) && /micState\(b \? "busy" : "idle"\)/.test(comp), "composer.js reports rec, busy and idle to a borrower");
  ok(/micTo\.host && micTo\.host\.isConnected \? micTo\.host/.test(comp), "the setup card goes where the borrower is");
  ok(!/toastLine\("Didn't catch/.test(comp) && /micSay\("Didn't catch/.test(comp), "the mic's notes go to the borrower");
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  ok(/browser-voice\.js/.test(html) && /browser-voice\.css/.test(html), "index.html loads browser-voice.js and its css");

  if (fails) { console.log(fails + " failed"); process.exit(1); }
  console.log("all browser voice checks passed");
})();
