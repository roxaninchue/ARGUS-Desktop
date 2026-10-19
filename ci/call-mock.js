// v0.19 Call Blaze shots: a fake call backend on top of ci/mock.js (loaded after it): Whisper ready, a
// silent fake microphone, two speechSynthesis voices that "speak" instantly unless held.
(() => {
  if (/\/internal\/router\/web\//.test(location.href)) return;
  const A = window.go.main.App;
  const vad = { frame_ms: 30, min_level: 0.012, ratio: 2.6, start_ms: 120, end_silence_ms: 850, min_turn_ms: 300, max_turn_ms: 30000, no_speech_ms: 12000,
    barge_ratio: 2, barge_ms: 300, floor_attack: 0.02, floor_release: 0.15, pre_roll_ms: 300, calibrate_ms: 450, speech_drift: 0.0003 };
  window.__call = { said: [], sent: [], ended: 0, heard: "What's the weather like this afternoon?" };
  Object.assign(A, {
    CallStart: async () => ({ whisper: true, native: "", os_voice: "/usr/bin/espeak-ng", greeting: "Hey Luke, go ahead.", goodbye: "Talk soon.", vad, model: "base", lang: "" }),
    CallRoute: async c => ({ stt: c.whisper && c.mic ? "whisper" : c.browser_stt ? "browser" : "none", tts: c.prefer_tts === "os" ? "os" : c.browser_tts ? "browser" : c.os_tts ? "os" : "none",
      capture: c.mic ? "window" : "none", line: c.whisper && c.mic ? "" : "To hear you, Blaze needs voice input. Set up Whisper once (free, it runs on this PC) and call again.", fix: c.whisper && c.mic ? "" : "stt_setup" }),
    CallEnd: async () => { window.__call.ended++; },
    CallClassify: async (t, bye) => /^\s*$/.test(t) ? "blank" : bye && /^(bye|that's all)[.!]*$/i.test(t.trim()) ? "hangup" : /^stop[.!]*$/i.test(t.trim()) ? "stop" : "say",
    CallTranscribe: async () => ({ text: window.__call.heard }),
    CallHush: async () => {}, CallStopSpeaking: async () => {}, CallSay: async () => "",
    SendWith: async (t) => { window.__call.sent.push(t); return "ok"; },
  });
  // a silent microphone
  const md = navigator.mediaDevices || {};
  md.getUserMedia = async () => { const ctx = new (window.AudioContext || window.webkitAudioContext)(); return ctx.createMediaStreamDestination().stream; };
  try { Object.defineProperty(navigator, "mediaDevices", { value: md, configurable: true }); } catch (e) {}
  // two voices; speak() finishes right away unless window.__call.hold is set
  const voices = [{ name: "Google UK English Female", lang: "en-GB", localService: false, default: false }, { name: "Samantha", lang: "en-US", localService: true, default: true }];
  const synth = { getVoices: () => voices, addEventListener() {}, cancel() { window.__call.cancelled = (window.__call.cancelled || 0) + 1; },
    speak(u) { window.__call.said.push(u.text); if (!window.__call.hold) setTimeout(() => u.onend && u.onend(), 30); else window.__call.pending = u; } };
  Object.defineProperty(window, "speechSynthesis", { value: synth, configurable: true, writable: true });
  window.SpeechSynthesisUtterance = function (t) { this.text = t; };
})();
