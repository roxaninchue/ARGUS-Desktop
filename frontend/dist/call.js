// v0.19 Call Blaze: a hands-free, two-way spoken conversation with Blaze, ported from Blaze Mobile's
// CallScreen.kt (and Voice.kt's conversation loop). Full-window glass screen: the live emblem reacts to who
// is speaking, call timer, mute, voice menu, end call, live captions of both sides.
//
// The loop:  mic (getUserMedia, or Go's recorder on WebKitGTK) → VAD with silence end-of-turn (CallLogic.VAD,
// thresholds from Go) → speech-to-text (local Whisper, else the window's SpeechRecognition) → CallClassify
// ("bye", "stop", silence) → the normal chat turn (sendText: same agent, topic memory, Blaze Cloud routing,
// saved in the one chat; Go adds a spoken-style line to the prompt while the call is on) → Go streams the
// reply back as call_say sentences → speechSynthesis or the system voice (CallSay) → listen again.
// Barge-in: talking over Blaze (or clicking) stops its voice and the rest of that reply.
const Call = (() => {
  const L = window.CallLogic;
  const API = () => window.go.main.App;
  const ls = (k, d) => { try { const v = localStorage.getItem("blaze-call-" + k); return v == null ? d : v; } catch (e) { return d; } };
  const lset = (k, v) => { try { localStorage.setItem("blaze-call-" + k, v); } catch (e) {} };
  const PHONE = '<svg class="i" viewBox="0 0 16 16"><path d="M4.2 1.8h2.2l.9 3.1-1.4 1.1a8 8 0 0 0 4.1 4.1l1.1-1.4 3.1.9v2.2c0 .8-.7 1.5-1.5 1.4C7.2 12.8 3.2 8.8 2.8 3.3c0-.8.6-1.5 1.4-1.5z"/></svg>';
  const IC = {
    mic: '<rect x="6" y="1.5" width="4" height="8" rx="2"/><path d="M3.5 7.5a4.5 4.5 0 0 0 9 0M8 12v2.5"/>',
    micoff: '<rect x="6" y="1.5" width="4" height="8" rx="2"/><path d="M3.5 7.5a4.5 4.5 0 0 0 9 0M8 12v2.5M2 2l12 12"/>',
    voice: '<path d="M2 6h2.5L8 3v10L4.5 10H2z"/><path d="M10.5 5.5a3.5 3.5 0 0 1 0 5M12.5 3.5a6.5 6.5 0 0 1 0 9"/>',
    end: '<path d="M1.6 9.6c3.6-3.1 9.2-3.1 12.8 0l-.4 2.1-2.9-.6-.4-1.8a6.6 6.6 0 0 0-5.4 0l-.4 1.8-2.9.6z"/>',
  };
  const ico = n => `<svg class="i" viewBox="0 0 16 16">${IC[n]}</svg>`;

  let C = null; // the call in progress

  // ---------------- the screen ----------------
  function screen() {
    const el = document.createElement("div");
    el.id = "callScreen"; el.className = "callscreen"; el.setAttribute("role", "dialog"); el.setAttribute("aria-label", "Call with Blaze");
    el.dataset.state = "connecting";
    el.innerHTML = `<div class="cbg" aria-hidden="true"></div>
      <div class="chead"><span class="label">CALL</span><div class="cname">Blaze</div><div class="ctime" aria-live="off">0:00</div></div>
      <button class="corb" aria-label="Cut in and talk" title="Click to cut in">
        <span class="chalo h3"></span><span class="chalo h2"></span><span class="chalo h1"></span><span class="carc"></span>
        <span class="ccore glass"><blaze-emblem size="112" live aria-hidden="true"></blaze-emblem></span>
      </button>
      <div class="cstatus label" aria-live="polite">Connecting</div>
      <div class="ccaps" aria-live="polite"><div class="cline you"><span class="cwho label">You</span><span class="ctext"></span></div><div class="cline blaze"><span class="cwho label">Blaze</span><span class="ctext"></span></div></div>
      <div class="cnote" hidden><div class="cnt"></div><div class="cnacts"></div></div>
      <div class="cask" hidden></div>
      <div class="cbar">
        <div class="cbtn"><button class="cb mute" aria-pressed="false" title="Mute (M)">${ico("mic")}</button><span class="label">Mute</span></div>
        <div class="cbtn"><button class="cb hang" title="End call (Esc)" aria-label="End call">${ico("end")}</button><span class="label">End</span></div>
        <div class="cbtn"><button class="cb voicebtn" title="Voice and speed" data-pop="1">${ico("voice")}</button><span class="label cvl">Voice</span></div>
      </div>`;
    $(".hang", el).onclick = () => end("button");
    $(".mute", el).onclick = () => setMute(!C.muted);
    $(".voicebtn", el).onclick = e => { e.stopPropagation(); voiceMenu($(".voicebtn", el)); };
    $(".corb", el).onclick = () => cutIn();
    return el;
  }

  function paint() {
    if (!C) return;
    const el = C.el, s = C.muted ? "muted" : C.state;
    el.dataset.state = s;
    el.classList.toggle("still", !(window.Duo ? Duo.motion() : true));
    $(".cstatus", el).textContent = L.status(s, C.work).toUpperCase();
    const you = $(".cline.you .ctext", el), bl = $(".cline.blaze .ctext", el);
    const live = L.caption(s, C.partial);
    you.textContent = (s === "listening" || s === "hearing" || s === "muted") && !C.you ? live : (C.you || live);
    you.classList.toggle("live", (s === "listening" || s === "hearing") && !C.you);
    const tail = t => t.length > 260 ? "…" + t.slice(-258).replace(/^\S*\s/, "") : t;
    bl.textContent = tail(C.blaze || (s === "thinking" ? (C.work || "Thinking…") : ""));
    $(".cline.blaze", el).hidden = !bl.textContent;
    const m = $(".mute", el); m.innerHTML = ico(C.muted ? "micoff" : "mic"); m.setAttribute("aria-pressed", C.muted ? "true" : "false");
    m.classList.toggle("on", C.muted); m.nextElementSibling.textContent = C.muted ? "Unmute" : "Mute";
    el.style.setProperty("--lvl", (s === "listening" || s === "hearing") ? C.level.toFixed(3) : "0");
  }
  const set = (state, extra) => { if (!C) return; C.state = state; if (extra !== undefined) C.work = extra; paint(); };

  function note(text, actions) {
    const n = $(".cnote", C.el);
    if (!text) { n.hidden = true; return; }
    n.hidden = false; $(".cnt", n).textContent = text;
    const a = $(".cnacts", n); a.innerHTML = "";
    (actions || []).forEach(([label, fn, cls]) => { const b = document.createElement("button"); b.className = "btn sm " + (cls || "line"); b.textContent = label; b.onclick = fn; a.append(b); });
  }

  // ---------------- start / end ----------------
  async function open() {
    if (C) return;
    const el = screen();
    C = { el, state: "connecting", muted: false, level: 0, secs: 0, you: "", blaze: "", partial: "", work: "", q: new L.Queue(),
      gen: 0, turnOpen: false, byeHangs: ls("bye", "1") === "1", greet: ls("greet", "1") === "1", rate: +ls("rate", "1") || 1 };
    document.body.append(el); document.body.classList.add("incall");
    requestAnimationFrame(() => el.classList.add("in"));
    paint();
    C.timer = setInterval(() => { if (!C) return; C.secs++; $(".ctime", C.el).textContent = L.timer(C.secs); }, 1000);
    // The call is a turn of the one conversation: be on it so the reply streams to the screen.
    try { if (window.Shell && (typeof convId === "undefined" || convId !== "main" || view !== "work")) await Shell.go("chat"); } catch (e) {}
    let v = null; try { v = await API().CallStart(); } catch (e) { v = null; }
    if (!C) return;
    if (!v) { set("blocked"); note("Calls aren't available in this build."); return; }
    C.view = v;
    const caps = await gatherCaps(v);
    if (!C) return;
    let r; try { r = await API().CallRoute(caps); } catch (e) { r = { stt: "none", tts: "none", capture: "none", line: String(e) }; }
    C.route = r;
    if (r.stt === "none") { blocked(r); return; }
    if (r.line) note(r.line);
    const ok = await startCapture();
    if (!C) return;
    if (!ok) return;
    if (C.greet && v.greeting && r.tts !== "none") { C.blaze = v.greeting; C.q.push({ id: "hello", text: v.greeting, final: true }); C.hello = true; play(); }
    else listen();
  }

  function blocked(r) {
    set("blocked");
    const acts = [];
    if (r.fix === "stt_setup") acts.push(["Set up voice input", () => { end("setup"); if (typeof micClick === "function") micClick(); }, "accent"]);
    acts.push(["Close", () => end("blocked")]);
    note(r.line || "Blaze can't hear you on this PC yet.", acts);
  }

  async function gatherCaps(v) {
    const sr = window.SpeechRecognition || window.webkitSpeechRecognition;
    let voices = [];
    if (window.speechSynthesis) {
      voices = speechSynthesis.getVoices() || [];
      if (!voices.length) await new Promise(res => { const t = setTimeout(res, 700); speechSynthesis.addEventListener?.("voiceschanged", () => { clearTimeout(t); res(); }, { once: true }); });
      voices = speechSynthesis.getVoices() || [];
    }
    C.voices = voices;
    let mic = false;
    const md = navigator.mediaDevices;
    if (md && md.getUserMedia) {
      try {
        C.stream = await md.getUserMedia({ audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true, autoGainControl: true } });
        mic = true;
      } catch (e) {
        C.micErr = e && e.name;
      }
    }
    return { whisper: !!v.whisper, cloud_stt: !!v.cloud_stt, browser_stt: !!sr, mic, native_mic: !!v.native && !mic,
      cloud_tts: !!v.cloud_tts, browser_tts: voices.length > 0, os_tts: !!v.os_voice, prefer_tts: ls("tts", "") };
  }

  async function end(why) {
    if (!C) return;
    const c = C; C = null;
    clearInterval(c.timer);
    try { if (window.speechSynthesis) speechSynthesis.cancel(); } catch (e) {}
    stopCapture(c);
    try { API().CallEnd(); } catch (e) {}
    closePopover();
    c.el.classList.remove("in"); c.el.classList.add("out");
    document.body.classList.remove("incall");
    setTimeout(() => c.el.remove(), Duo && Duo.motion && Duo.motion() ? 260 : 0);
    if (why === "bye" || why === "button") { try { toastLine && toastLine(`Call ended · ${L.timer(c.secs)}`); } catch (e) {} }
  }

  // ---------------- the microphone ----------------
  async function startCapture() {
    const r = C.route;
    if (r.capture === "window" && C.stream) return windowMic();
    if (r.capture === "native") {
      const err = await API().CallMicStart();
      if (err) { blocked({ line: err, fix: "mic" }); return false; }
      C.native = true; return true;
    }
    if (r.stt === "browser") { C.browser = true; return true; }
    if (C.micErr === "NotAllowedError") blocked({ line: "Blaze isn't allowed to use the microphone. Allow it in your system's privacy settings, then call again.", fix: "mic" });
    else blocked({ line: "Blaze can't find a microphone on this PC. Connect one and call again.", fix: "mic" });
    return false;
  }

  function windowMic() {
    const AC = window.AudioContext || window.webkitAudioContext;
    const ctx = new AC();
    const src = ctx.createMediaStreamSource(C.stream);
    const node = ctx.createScriptProcessor(1024, 1, 1);
    const ms = 1024 / ctx.sampleRate * 1000;
    C.vad = new L.VAD(Object.assign({}, C.view.vad, { frame_ms: ms }));
    C.turn = new L.Turn(C.view.vad, ms);
    C.audio = { ctx, src, node, rate: ctx.sampleRate };
    let n = 0;
    node.onaudioprocess = ev => {
      if (!C) return;
      const buf = ev.inputBuffer.getChannelData(0);
      const r = L.rms(buf);
      if (n++ % 2 === 0) { C.level = L.level(r); if (C.state === "listening" || C.state === "hearing") C.el.style.setProperty("--lvl", C.level.toFixed(3)); }
      onFrame(buf, r, ms);
    };
    src.connect(node); node.connect(ctx.destination);
    return true;
  }

  // One window audio frame through the VAD.
  function onFrame(buf, r, ms) {
    const s = C.state;
    if (C.muted || s === "thinking" || s === "connecting" || s === "blocked") { C.turn.drop(); C.vad.reset(); return; }
    C.vad.talking = s === "speaking";
    const ev = C.vad.push(r, ms);
    C.turn.add(buf, ev);
    vadEvent(ev);
  }

  function vadEvent(ev) {
    switch (ev) {
      case "barge_in": cutIn(true); break;
      case "speech_start": if (C.state === "listening") { C.you = ""; set("hearing"); } break;
      case "too_short": if (C.turn) C.turn.drop(); if (C.state === "hearing") set("listening"); break;
      case "no_speech": break; // keep listening: a call stays open until the caller hangs up
      case "turn_end": case "max_length": if (C.native) set("thinking", "Catching that…"); else heardAudio(); break;
    }
  }

  async function heardAudio() {
    const frames = C.turn.take();
    const gen = C.gen;
    C.state = "thinking"; C.work = "Catching that…"; paint();
    let t;
    try { t = await API().CallTranscribe(wavB64(frames, C.audio.rate)); } catch (e) { t = { error: String(e) }; }
    if (!C || gen !== C.gen) return;
    if (t.error) { note(t.error); listen(); return; }
    heard(t.text || "");
  }

  function stopCapture(c) {
    try { if (c.audio) { c.audio.node.disconnect(); c.audio.src.disconnect(); c.audio.ctx.close(); } } catch (e) {}
    try { if (c.stream) c.stream.getTracks().forEach(t => t.stop()); } catch (e) {}
    try { if (c.rec) c.rec.abort(); } catch (e) {}
    if (c.native) try { API().CallMicStop(); } catch (e) {}
  }

  // The window's own recognizer (no Whisper): one phrase per listen, partial words as captions.
  function browserListen() {
    const SR = window.SpeechRecognition || window.webkitSpeechRecognition;
    const rec = new SR();
    rec.interimResults = true; rec.continuous = false;
    if (C.view.lang) rec.lang = C.view.lang;
    let final = "", gen = C.gen;
    rec.onresult = e => {
      let p = ""; for (let i = 0; i < e.results.length; i++) { if (e.results[i].isFinal) final = e.results[i][0].transcript; else p += e.results[i][0].transcript; }
      if (C && gen === C.gen) { C.partial = final || p; if (C.state === "listening") set("hearing"); else paint(); }
    };
    rec.onerror = e => { if (C && (e.error === "not-allowed" || e.error === "service-not-allowed")) blocked({ line: "Blaze isn't allowed to use speech recognition here. Set up Whisper for voice input (free, on this PC).", fix: "stt_setup" }); };
    rec.onend = () => { if (!C || gen !== C.gen || C.rec !== rec) return; C.rec = null; if (C.state === "blocked") return; if (C.muted) return; heard(final || C.partial || ""); };
    C.rec = rec;
    try { rec.start(); } catch (e) { setTimeout(() => C && C.state === "listening" && browserListen(), 400); }
  }

  // ---------------- turns ----------------
  function listen() {
    if (!C) return;
    C.partial = ""; C.q.clear();
    set("listening", "");
    if (C.native) try { API().CallMicTalking(false); } catch (e) {}
    if (C.browser && !C.muted) browserListen();
  }

  async function heard(text) {
    if (!C) return;
    const gen = ++C.gen;
    let kind = "say";
    try { kind = await API().CallClassify(text, C.byeHangs); } catch (e) {}
    if (!C || gen !== C.gen) return;
    if (kind === "blank") { listen(); return; }
    if (kind === "hangup") {
      C.you = text; C.blaze = C.view.goodbye || "Talk soon.";
      C.bye = true; C.q.clear(); C.q.push({ id: "bye", text: C.blaze, final: true });
      if (C.route.tts === "none") { setTimeout(() => end("bye"), 700); paint(); return; }
      play(); return;
    }
    if (kind === "stop") { C.you = text; try { API().Stop(); API().CallHush(); } catch (e) {} listen(); return; }
    C.you = text; C.blaze = ""; C.partial = ""; C.q.clear();
    set("thinking", "Thinking…");
    C.turnOpen = true;
    if (typeof sendText === "function") sendText(text, []);
    else API().SendWith(text, [], []);
  }

  // Click on the orb (or talking over Blaze): stop the voice and listen now (CallScreen.kt barge-in).
  function cutIn(byVoice) {
    if (!C || C.muted) return;
    if (C.state === "speaking") {
      stopVoice();
      if (C.turnOpen) try { API().CallHush(); } catch (e) {}
      C.turnOpen = false; C.q.clear();
      if (byVoice) { C.you = ""; C.partial = ""; set("hearing"); return; }
      listen(); return;
    }
    if (C.state === "listening" || C.state === "hearing") return;
    if (C.state === "thinking" && !C.native) { try { API().Stop(); } catch (e) {} C.turnOpen = false; listen(); }
  }

  function setMute(m) {
    if (!C) return;
    C.muted = m;
    if (C.native) try { API().CallMicMute(m); } catch (e) {}
    if (C.stream) C.stream.getAudioTracks().forEach(t => t.enabled = !m);
    if (m && C.rec) { try { C.rec.abort(); } catch (e) {} C.rec = null; }
    if (!m && C.state === "listening" && C.browser) browserListen();
    if (C.vad) C.vad.reset(); if (C.turn) C.turn.drop();
    paint();
  }

  // ---------------- Blaze's voice ----------------
  function onSay(p) {
    if (!C || !p) return;
    if (!C.turnOpen && !C.bye) return; // not the call's turn (or the caller cut in)
    if (p.text) C.blaze = C.blaze ? C.blaze + " " + p.text : p.text;
    C.q.push(p);
    if (p.final) C.turnOpen = false;
    if (C.route.tts === "none") { paint(); if (C.q.final) { C.q.clear(); setTimeout(() => C && listen(), 400); } return; }
    if (!C.q.playing) play();
  }

  function play() {
    if (!C) return;
    const p = C.q.next();
    if (!p) {
      if (C.q.done() || C.q.final) { C.q.clear(); afterReply(); }
      return;
    }
    set("speaking", "");
    if (C.native) try { API().CallMicTalking(true); } catch (e) {}
    const gen = C.gen;
    const done = () => { if (!C || gen !== C.gen || C.q.playing !== p) return; C.q.played(); play(); };
    if (C.route.tts === "os") {
      C.osWait = { id: p.id, done };
      API().CallSay(p.id, p.text, ls("voice", ""), C.rate).then(err => { if (err) { note(err); done(); } });
      return;
    }
    const u = new SpeechSynthesisUtterance(p.text);
    const vn = ls("voice", ""); const v = vn && (C.voices || []).find(x => x.name === vn);
    if (v) u.voice = v; else if (C.view.lang) u.lang = C.view.lang;
    u.rate = C.rate;
    u.onend = done; u.onerror = done;
    C.utter = u; // keep a reference: some engines drop callbacks of collected utterances
    speechSynthesis.speak(u);
  }

  function afterReply() {
    if (!C) return;
    if (C.bye) { end("bye"); return; }
    if (C.hello) C.hello = false;
    C.you = ""; // the next caption starts fresh; Blaze's last line stays until the caller talks
    setTimeout(() => { if (C && C.state === "speaking") listen(); }, 250);
  }

  function stopVoice() {
    try { if (window.speechSynthesis) speechSynthesis.cancel(); } catch (e) {}
    try { API().CallStopSpeaking(); } catch (e) {}
    if (C && C.native) try { API().CallMicTalking(false); } catch (e) {}
  }

  // ---------------- voice menu ----------------
  function closePopover() { const p = $("#callVoicePop"); if (p) p.remove(); }
  function voiceMenu(anchor) {
    if ($("#callVoicePop")) { closePopover(); return; }
    const pop = document.createElement("div"); pop.id = "callVoicePop"; pop.className = "pop cpop";
    const tts = (C.route && C.route.tts) || "none";
    const vs = L.pickVoices(C.voices || [], C.view && C.view.lang || navigator.language, 7);
    const cur = ls("voice", "");
    const row = (val, title, sub, on) => `<button class="opt${on ? " sel" : ""}" data-v="${esc(val)}"><span class="col2"><span class="ot">${esc(title)}</span>${sub ? `<span class="od">${esc(sub)}</span>` : ""}</span></button>`;
    let rows = "";
    if (vs.length) rows += row("", "Automatic", "This PC's default voice", !cur && tts !== "os") + vs.map(v => row(v.name, v.name.replace(/^(Microsoft|Google|Apple)\s+/, ""), v.lang + (v.localService ? "" : " · online"), cur === v.name && tts !== "os")).join("");
    if (C.view && C.view.os_voice) rows += `<button class="opt${tts === "os" ? " sel" : ""}" data-os="1"><span class="col2"><span class="ot">System voice</span><span class="od">${esc(C.view.os_voice.split(/[\\/]/).pop())}</span></span></button>`;
    if (!rows) rows = `<div class="od cpnone">No voice on this PC: answers show as captions.</div>`;
    const rates = [["0.8", "Slow"], ["1", "Normal"], ["1.2", "Quick"], ["1.5", "Fast"]];
    pop.innerHTML = `<div class="label cph">Blaze's voice</div><div class="cpv">${rows}</div>
      <div class="label cph">Speed</div><div class="seg crate">${rates.map(([v, t]) => `<button data-r="${v}" class="${+v === C.rate ? "on" : ""}">${t}</button>`).join("")}</div>
      <label class="toggle crow"><input type="checkbox" class="cgreet"${C.greet ? " checked" : ""}><span>Say hello when a call starts</span></label>
      <label class="toggle crow"><input type="checkbox" class="cbye"${C.byeHangs ? " checked" : ""}><span>\u201cBye\u201d hangs up</span></label>`;
    $$(".cpv .opt", pop).forEach(b => b.onclick = async () => {
      if (b.dataset.os) { lset("tts", "os"); lset("voice", ""); } else { lset("tts", "browser"); lset("voice", b.dataset.v); }
      C.route = await API().CallRoute(await capsAgain());
      closePopover(); preview();
    });
    $$(".crate button", pop).forEach(b => b.onclick = () => { C.rate = +b.dataset.r; lset("rate", b.dataset.r); $$(".crate button", pop).forEach(x => x.classList.toggle("on", x === b)); preview(); });
    $(".cgreet", pop).onchange = e => { C.greet = e.target.checked; lset("greet", C.greet ? "1" : "0"); };
    $(".cbye", pop).onchange = e => { C.byeHangs = e.target.checked; lset("bye", C.byeHangs ? "1" : "0"); };
    C.el.append(pop);
    const r = anchor.getBoundingClientRect(), pr = pop.getBoundingClientRect();
    pop.style.left = Math.max(12, Math.min(innerWidth - pr.width - 12, r.left + r.width / 2 - pr.width / 2)) + "px";
    pop.style.top = Math.max(12, r.top - pr.height - 12) + "px";
    setTimeout(() => document.addEventListener("click", function off(e) { if (!pop.contains(e.target)) { closePopover(); document.removeEventListener("click", off); } }), 0);
  }
  async function capsAgain() {
    const v = C.view;
    return { whisper: !!v.whisper, cloud_stt: !!v.cloud_stt, browser_stt: !!(window.SpeechRecognition || window.webkitSpeechRecognition), mic: !!C.stream,
      native_mic: !!C.native, cloud_tts: !!v.cloud_tts, browser_tts: (C.voices || []).length > 0, os_tts: !!v.os_voice, prefer_tts: ls("tts", "") };
  }
  function preview() {
    if (!C || C.state !== "listening") return;
    C.q.clear(); C.q.push({ id: "preview", text: "This is how I sound.", final: true }); C.hello = true; play();
  }

  // ---------------- events ----------------
  const onEv = (ev, fn) => { try { window.runtime.EventsOn(ev, fn); } catch (e) {} };
  onEv("call_say", p => onSay(p));
  onEv("call_spoken", p => { if (C && C.osWait && p && p.id === C.osWait.id) { const d = C.osWait.done; C.osWait = null; d(); } });
  onEv("call_level", p => { if (!C) return; C.level = p.level || 0; if (C.state === "listening" || C.state === "hearing") C.el.style.setProperty("--lvl", C.level.toFixed(3)); });
  onEv("call_vad", p => { if (!C || !p) return; if (p.ev === "barge_in") cutIn(true); else if (p.ev === "speech_start" && C.state === "listening") { C.you = ""; set("hearing"); } else if (p.ev === "turn_end" || p.ev === "max_length") set("thinking", "Catching that…"); });
  onEv("call_heard", p => { if (!C || !p) return; if (p.error) { note(p.error); listen(); return; } heard(p.text || ""); });
  onEv("status", t => { if (C && C.state === "thinking" && C.turnOpen) { const s = window.STEPS && STEPS.plainStatus ? STEPS.plainStatus(t) : ""; if (s) set("thinking", s); } });
  onEv("tool", t => { if (C && C.state === "thinking" && C.turnOpen && typeof friendly === "function") set("thinking", friendly(t.name, t.args) || "Working on it"); });
  // "Are you sure?" still needs a click: show it on the call screen too (answers the chat's own card).
  onEv("confirm", c => {
    if (!C || (c && c.agent)) return;
    const box = $(".cask", C.el); box.hidden = false;
    box.innerHTML = `<div class="label">${esc(c.title || "Blaze needs your OK")}</div><div class="cad">${esc((c.detail || "").slice(0, 220))}</div><div class="cnacts"><button class="btn accent sm y">Yes, do it</button><button class="btn line sm n">No</button></div>`;
    const answer = yes => { box.hidden = true; const card = [...document.querySelectorAll("#log .card.confirm:not(.done)")].pop(); const b = card && card.querySelector(yes ? ".yes" : ".no"); if (b) b.click(); else API().AnswerChoice(c.id, yes ? "once" : "no"); };
    $(".y", box).onclick = () => answer(true); $(".n", box).onclick = () => answer(false);
    set("thinking", "Waiting for your OK");
  });
  onEv("done", () => { if (C) { $(".cask", C.el).hidden = true; } });

  addEventListener("keydown", e => {
    if (!C) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); if ($("#callVoicePop")) closePopover(); else end("button"); }
    else if ((e.key === "m" || e.key === "M") && !e.ctrlKey && !e.metaKey && !/^(INPUT|TEXTAREA)$/.test((e.target || {}).tagName)) setMute(!C.muted);
    else if (e.key === " " && e.target === document.body) { e.preventDefault(); cutIn(); }
  }, true);
  addEventListener("blazemotion", () => paint());

  // ---------------- the Call buttons ----------------
  function mount() {
    const top = $("#top");
    if (top && !$("#callBtn")) {
      const b = document.createElement("button"); b.id = "callBtn"; b.className = "chip callbtn"; b.title = "Call Blaze: talk hands-free (Ctrl+Shift+L)";
      b.innerHTML = `${PHONE}<span>Call</span>`; b.onclick = e => { e.stopPropagation(); open(); };
      const av = $("#avatar"); if (av) av.before(b); else top.append(b);
    }
    const mic = $("#mic");
    if (mic && !$("#ccall")) {
      const b = document.createElement("button"); b.id = "ccall"; b.className = "plusbtn ccall"; b.title = "Call Blaze · talk hands-free";
      b.innerHTML = PHONE.replace('class="i"', 'class="i sm"'); b.onclick = e => { e.preventDefault(); open(); };
      mic.after(b);
    }
  }
  mount();
  try { new MutationObserver(() => { if ($("#mic") && !$("#ccall")) mount(); }).observe(document.getElementById("view") || document.body, { childList: true, subtree: true }); } catch (e) {}
  addEventListener("keydown", e => { if ((e.ctrlKey || e.metaKey) && e.shiftKey && (e.key || "").toLowerCase() === "l") { e.preventDefault(); C ? end("button") : open(); } });

  return { open, end, get state() { return C ? (C.muted ? "muted" : C.state) : "idle"; }, get call() { return C; }, _set: set, _paint: paint, _say: onSay, _heard: heard, mount };
})();
