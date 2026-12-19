// Voice in the Browser (Dec 2026: "a fast voice input feature so users can speak rather than type requests, and it
// should have a keybinding"). The mic in the toolbar, or Ctrl+Shift+M (Cmd+Shift+M on a Mac), anywhere in the
// Browser view, even while a page has the keyboard (browser_native.go, browserVoiceKey):
//  - tap it to start and tap again to send, or hold it while you speak and let go to send;
//  - what you said goes to Argus as a request about the page in front, after a short moment to cancel or edit it,
//    and you stay in the browser to watch Argus work;
//  - with the address bar (or the start page's search box) focused, it fills that box and goes there instead.
// Escape cancels. The words never leave this computer: the chat's own mic (composer.js, local Whisper) records and
// transcribes them, and its one-time setup card shows here when voice isn't set up yet.
const ArgusBrowserVoice = (() => {
  const ic = (name, cls = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "");
  const q = (s, el) => (el || document).querySelector(s);
  const E = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const NAME = () => (typeof BrandName !== "undefined" && BrandName.NAME) || "Argus";
  const MAC = /Mac/i.test(navigator.platform || navigator.userAgent || "");
  const KEY = MAC ? "⌘⇧M" : "Ctrl+Shift+M";
  const isBlank = u => !u || u === "about:blank" || /^chrome:\/\/newtab/.test(u);
  const HOLD_MS = 450;     // held at least this long, letting go sends (hold to talk); shorter is a tap (toggle)
  const REVIEW_MS = 1400;  // the moment to cancel or edit before a request goes to Argus

  let H = null;            // hooks from browser.js
  let bar = null, btn = null, vin = null;
  let phase = "idle";      // idle | card | rec | busy | review | edit | sent | note
  let target = "ask";      // ask (a request to Argus) | addr (the address bar) | home (the start page's search box)
  let down = false, downAt = 0;
  let timer = 0, tick = 0, idleT = 0, t0 = 0;
  let heard = "";          // the words waiting in the review moment

  const live = () => !!(H && H.live() && bar && bar.isConnected);
  const borrowed = () => !!(window.ComposerState && ComposerState.recBot() === "browser");

  // ---------- the bar above the page ----------
  function paint(html, cls) {
    if (!bar) return;
    const was = bar.hidden;
    bar.className = "ab-voice " + (cls || phase);
    bar.innerHTML = html;
    bar.hidden = false;
    if (was && H) H.bounds(false); // the native page steps down for the bar
  }
  function hide() {
    clearTimeout(timer); clearInterval(tick); clearTimeout(idleT);
    timer = tick = idleT = 0;
    phase = "idle";
    if (!bar || bar.hidden) return;
    bar.hidden = true; bar.innerHTML = ""; bar.className = "ab-voice";
    if (H) H.bounds(false);
  }
  const clock = () => { const s = Math.floor((Date.now() - t0) / 1000); return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`; };

  function paintRec() {
    paint(`<span class="abv-dot" aria-hidden="true"></span><span class="abv-lab">Listening</span><span class="abv-time">${clock()}</span>
      <span class="abv-tip">${E(target === "ask" ? `Speak your request for ${NAME()}` : "Say a site or a search")} · ${down ? "let go to send" : E(KEY) + " to send"} · Esc cancels</span>
      <button type="button" class="btn line sm abv-x">Cancel</button><button type="button" class="btn accent sm abv-go">${ic("check", "i sm")}Done</button>`, "rec");
    q(".abv-x", bar).onclick = () => cancel();
    q(".abv-go", bar).onclick = () => finish();
  }

  // ---------- what the mic reports (composer.js micState / micSay) ----------
  function onState(s) {
    clearTimeout(idleT); idleT = 0;
    if (s === "card") { phase = "card"; bar.hidden = false; bar.className = "ab-voice card"; if (H) H.bounds(false); return; }
    if (s === "rec") {
      phase = "rec"; t0 = Date.now();
      paintRec();
      clearInterval(tick);
      tick = setInterval(() => { const t = bar && q(".abv-time", bar); if (t) t.textContent = clock(); }, 500);
      return;
    }
    clearInterval(tick); tick = 0;
    if (s === "busy") {
      phase = "busy";
      paint(`<span class="abv-spin" aria-hidden="true"></span><span class="abv-lab">Transcribing on this PC…</span>`, "busy");
      return;
    }
    // idle: the transcript or a note follows at once when there is one; otherwise the recording was thrown away.
    if (phase === "rec" || phase === "busy" || phase === "card") idleT = setTimeout(() => { if (phase === "rec" || phase === "busy" || phase === "card") hide(); }, 0);
  }
  function onSay(t) {
    if (!t || !bar) return;
    if (/^Transcribing/.test(t)) return; // the busy line says it
    if (phase === "rec" && /ready/i.test(t)) return;
    clearTimeout(idleT); idleT = 0;
    if (phase === "rec" || phase === "busy") return note(t);
    if (phase === "card" || phase === "idle") return note(t);
  }
  function note(t) {
    phase = "note";
    paint(`<span class="abv-ic">${ic("mic", "i sm")}</span><span class="abv-msg">${E(t)}</span><button type="button" class="ab-ib abv-x" title="Hide" aria-label="Hide">${ic("x")}</button>`, "note");
    q(".abv-x", bar).onclick = () => hide();
    clearTimeout(timer); timer = setTimeout(hide, 5000);
  }

  // The transcript arrives in vin (composer.js insertText).
  function onWords() {
    const text = (vin.value || "").trim();
    vin.value = "";
    clearTimeout(idleT); idleT = 0;
    if (!text) { hide(); return; }
    if (target === "ask") return review(text);
    hide();
    const box = target === "addr" ? H.host() && q(".ab-addr", H.host()) : H.host() && q(".ab-hq input", H.host());
    if (box && box.isConnected) {
      box.value = text;
      const f = box.closest("form");
      if (f && f.requestSubmit) f.requestSubmit(); else if (H.navigate) H.navigate(text);
    } else if (H.navigate) H.navigate(text);
  }

  // ---------- a request to Argus ----------
  function review(text) {
    phase = "review"; heard = text;
    paint(`<span class="abv-ic">${ic("sparkles", "i sm")}</span><button type="button" class="abv-said" title="Edit before sending">“${E(text)}”</button>
      <span class="abv-tip">Sending to ${E(NAME())}…</span><span class="abv-bar" aria-hidden="true"><i style="animation-duration:${REVIEW_MS}ms"></i></span>
      <button type="button" class="btn line sm abv-x">Cancel</button><button type="button" class="btn accent sm abv-go">${ic("send", "i sm")}Send</button>`, "review");
    q(".abv-x", bar).onclick = () => hide();
    q(".abv-go", bar).onclick = () => send(text);
    q(".abv-said", bar).onclick = () => edit(text);
    clearTimeout(timer); timer = setTimeout(() => { if (phase === "review") send(text); }, REVIEW_MS);
  }
  function edit(text) {
    clearTimeout(timer);
    phase = "edit";
    paint(`<span class="abv-ic">${ic("pencil", "i sm")}</span><form class="abv-form" autocomplete="off"><input class="abv-in" spellcheck="true" aria-label="Request for ${E(NAME())}"></form>
      <button type="button" class="btn line sm abv-x">Cancel</button><button type="button" class="btn accent sm abv-go">${ic("send", "i sm")}Send</button>`, "edit");
    const inp = q(".abv-in", bar), go = () => { const v = inp.value.trim(); if (v) send(v); else hide(); };
    inp.value = text;
    q(".abv-form", bar).onsubmit = ev => { ev.preventDefault(); go(); };
    inp.onkeydown = ev => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); hide(); } };
    q(".abv-x", bar).onclick = () => hide();
    q(".abv-go", bar).onclick = go;
    setTimeout(() => { inp.focus(); inp.setSelectionRange(inp.value.length, inp.value.length); }, 0);
  }

  // request is the words plus the page they were said on, so "summarize this" or "sign me in here" means this page.
  function request(text) {
    const st = H ? H.state() : {};
    if (isBlank(st.url)) return text;
    return `${text}\n\n(Said in the Browser, on ${st.url})`;
  }
  function send(text) {
    clearTimeout(timer);
    const msg = request(text);
    if (typeof sendText === "function") sendText(msg, [], [], false); // the chat stays where it is; the browser stays on screen
    else {
      if (window.Shell && Shell.go) Shell.go("chat");
      setTimeout(() => { const i = document.getElementById("input"); if (!i) return; i.value = msg; i.dispatchEvent(new Event("input", { bubbles: true })); if (typeof submit === "function") submit(); }, 80);
    }
    phase = "sent";
    paint(`<span class="abv-ic ok">${ic("check", "i sm")}</span><span class="abv-msg">Sent to ${E(NAME())}: “${E(text)}”</span>
      <button type="button" class="btn line sm abv-chat">${ic("message-circle", "i sm")}Open chat</button>`, "sent");
    q(".abv-chat", bar).onclick = () => { hide(); if (window.Shell && Shell.go) Shell.go("chat"); else if (typeof window.show === "function") window.show("work"); };
    timer = setTimeout(() => { if (phase === "sent") hide(); }, 3500);
  }

  // ---------- start, finish, cancel ----------
  function whereTo() {
    const host = H && H.host(), a = document.activeElement;
    if (host && a && a === q(".ab-addr", host)) return "addr";
    if (host && a && a === q(".ab-hq input", host)) return "home";
    return "ask";
  }
  function start() {
    if (!window.ComposerState || !ComposerState.micClickFor) { note("Voice input isn't available in this build."); return; }
    if (phase === "review" || phase === "edit" || phase === "sent" || phase === "note") hide();
    target = whereTo();
    vin.value = "";
    ComposerState.micClickFor(vin, btn, "browser", { host: bar, say: onSay, state: onState });
  }
  function finish() { if (borrowed()) ComposerState.stop(false); }
  function cancel() { if (borrowed()) ComposerState.stop(true); hide(); }

  // press / release: the toolbar button and the shortcut, from the app or from a page (browser_voice_key).
  function press() {
    if (!live()) return;
    downAt = Date.now(); down = true;
    if (phase === "review") { send(heard); return; } // pressed again while it waits: send now
    if (borrowed()) { finish(); return; }
    if (window.ComposerState && ComposerState.starting && ComposerState.starting()) return;
    start();
  }
  function release() {
    if (!down) return;
    down = false;
    if (phase === "rec" && borrowed() && Date.now() - downAt >= HOLD_MS) finish();
    else if (phase === "rec") paintRec(); // a tap: the tip now says to press again
  }
  function escape() {
    if (borrowed() || phase === "rec" || phase === "busy") { cancel(); return true; }
    if (phase === "review" || phase === "sent" || phase === "note" || phase === "card") { hide(); return true; }
    return false;
  }

  const isVoiceKey = e => (e.ctrlKey || e.metaKey) && e.shiftKey && !e.altKey && ((e.key || "").toLowerCase() === "m" || e.code === "KeyM");
  // The Browser view has the keys when focus is inside it, or when it is the view on screen and nothing else has focus.
  function ours() {
    if (!live()) return false;
    const host = H.host(), a = document.activeElement;
    if (host && a && host.contains(a)) return true;
    const onScreen = typeof viewShown === "function" ? viewShown("browser") : (typeof view !== "undefined" && view === "browser"); // a window in desktop mode too
    return onScreen && (!a || a === document.body);
  }
  function onKeyDown(e) {
    if (isVoiceKey(e)) {
      if (!ours()) return;
      e.preventDefault(); e.stopImmediatePropagation();
      if (!e.repeat && !down) press();
      return;
    }
    if (e.key === "Escape" && ours() && phase !== "idle" && phase !== "edit" && escape()) { e.preventDefault(); e.stopImmediatePropagation(); }
  }
  function onKeyUp(e) {
    if (!down) return;
    if ((e.key || "").toLowerCase() === "m" || e.code === "KeyM") { e.preventDefault(); e.stopImmediatePropagation(); release(); }
  }
  let globalOn = false;
  function listen() {
    if (globalOn) return;
    globalOn = true;
    window.addEventListener("keydown", onKeyDown, true);
    window.addEventListener("keyup", onKeyUp, true);
    window.addEventListener("blur", () => { if (down) release(); });
    if (typeof on === "function") on("browser_voice_key", k => {
      if (!live()) return;
      if (k === "down") { if (!down) press(); }
      else if (k === "up") release();
      else if (k === "esc") escape();
    });
  }

  // wire: called by browser.js each time the view is drawn.
  function wire(el, hooks) {
    H = hooks;
    bar = q(".ab-voice", el); btn = q(".ab-mic", el);
    if (!bar || !btn) return;
    phase = "idle"; down = false;
    vin = document.createElement("textarea");
    vin.className = "abv-sink"; vin.hidden = true; vin.tabIndex = -1; vin.setAttribute("aria-hidden", "true");
    bar.after(vin);
    vin.addEventListener("input", onWords);
    btn.title = `Talk to ${NAME()} · ${KEY} (tap, or hold while you speak)`;
    btn.onclick = () => { if (borrowed()) finish(); else start(); };
    // Drawn again while it records: the mic hands its result to the new field and button.
    if (borrowed() && window.ComposerState.micClickFor.rebind) ComposerState.micClickFor.rebind(vin, btn);
    listen();
  }

  return { wire, KEY, _test: { request: t => request(t), phase: () => phase, press, release, escape, onState, onSay, isVoiceKey } };
})();
window.ArgusBrowserVoice = ArgusBrowserVoice;
