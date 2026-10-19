// v0.19 Call Blaze: the pure parts of the call (no DOM, no audio), shared by call.js and ci/call.test.js.
// The VAD is the same algorithm as internal/voicecall/vad.go and reads its thresholds from Go (CallStart).
(function (root) {
  const DEFAULT_VAD = {
    frame_ms: 30, min_level: 0.012, ratio: 2.6, start_ms: 120, end_silence_ms: 850, min_turn_ms: 300,
    max_turn_ms: 30000, no_speech_ms: 12000, barge_ratio: 2.0, barge_ms: 300,
    floor_attack: 0.02, floor_release: 0.15, pre_roll_ms: 300, calibrate_ms: 450, speech_drift: 0.0003,
  };

  class VAD {
    constructor(c) { this.c = Object.assign({}, DEFAULT_VAD, c || {}); this.floor = this.c.min_level / this.c.ratio; this.heard = 0; this.talking = false; this.reset(); }
    reset() { this.inSpeech = false; this.loud = 0; this.quiet = 0; this.turn = 0; this.idle = 0; this.barge = 0; this.sum = 0; this.gaps = 0; this.n = 0; }
    threshold() { let t = Math.max(this.c.min_level, this.floor * this.c.ratio); if (this.talking) t *= this.c.barge_ratio; return t; }
    // One frame's RMS (0..1); ms = how long the frame was (the window's audio callback size).
    push(level, ms) {
      const c = this.c; ms = ms || c.frame_ms;
      if (this.heard < c.calibrate_ms) {
        const k = Math.floor(this.heard / ms) + 1;
        this.floor = this.heard === 0 ? level : this.floor + (level - this.floor) / k;
        this.floor = Math.max(this.floor, c.min_level / c.ratio / 4);
        this.heard += ms; return "none";
      }
      const speech = level >= this.threshold();
      if (this.inSpeech && level > this.floor) this.floor += (level - this.floor) * c.speech_drift;
      if (!this.inSpeech && !speech) this.floor += (level - this.floor) * (level > this.floor ? c.floor_attack : c.floor_release);
      if (this.talking) {
        if (!speech) { this.barge = 0; return "none"; }
        this.barge += ms;
        if (this.barge < c.barge_ms) return "none";
        this.barge = 0; this.talking = false;
        Object.assign(this, { inSpeech: true, loud: c.barge_ms, quiet: 0, turn: c.barge_ms, idle: 0 });
        return "barge_in";
      }
      if (!this.inSpeech) {
        if (speech) {
          this.loud += ms;
          if (this.loud >= c.start_ms) { Object.assign(this, { inSpeech: true, quiet: 0, turn: this.loud, idle: 0 }); return "speech_start"; }
          return "none";
        }
        this.loud = 0; this.idle += ms;
        if (c.no_speech_ms > 0 && this.idle >= c.no_speech_ms) { this.idle = 0; return "no_speech"; }
        return "none";
      }
      this.turn += ms; this.sum += level; this.n++;
      if (speech) { this.loud += ms; this.quiet = 0; } else { this.quiet += ms; this.gaps += ms; }
      if (this.turn >= c.max_turn_ms) {
        if (this.gaps * 20 < this.turn && this.n) this.floor = this.sum / this.n; // a gapless "turn" is a steady noise
        this.reset(); return "max_length";
      }
      if (this.quiet >= c.end_silence_ms) {
        const spoken = this.turn - this.quiet; this.reset();
        return spoken < c.min_turn_ms ? "too_short" : "turn_end";
      }
      return "none";
    }
  }

  // RMS of float samples (-1..1) and the 0..1 level the orb grows with (vad.go Level).
  function rms(buf) { if (!buf || !buf.length) return 0; let s = 0; for (let i = 0; i < buf.length; i++) s += buf[i] * buf[i]; return Math.sqrt(s / buf.length); }
  function level(r) { if (!(r > 0)) return 0; return Math.max(0, Math.min(1, (20 * Math.log10(r) + 50) / 40)); }

  // A turn's audio: a pre-roll ring from before speech started, then everything until the turn ends.
  class Turn {
    constructor(c, frameMs) { this.c = Object.assign({}, DEFAULT_VAD, c || {}); this.frameMs = frameMs || this.c.frame_ms; this.pre = []; this.frames = []; this.on = false; }
    add(frame, ev) {
      const f = Float32Array.from(frame);
      if (ev === "speech_start" || ev === "barge_in") { this.on = true; this.frames.push(...this.pre); this.pre = []; }
      if (this.on) { this.frames.push(f); return; }
      this.pre.push(f);
      const keep = Math.ceil((this.c.pre_roll_ms + this.c.start_ms) / this.frameMs);
      if (this.pre.length > keep) this.pre.splice(0, this.pre.length - keep);
    }
    take() { const out = this.frames; this.frames = []; this.on = false; return out; }
    drop() { this.frames = []; this.pre = []; this.on = false; }
  }

  // What the screen shows for a state (CallScreen.kt status + caption).
  const STATUS = {
    connecting: "Connecting", listening: "Listening", hearing: "Listening", thinking: "Thinking",
    speaking: "Blaze is talking · click to cut in", muted: "Muted", ended: "Call ended", blocked: "Can't start the call",
  };
  function status(s) { return STATUS[s] || STATUS.connecting; } // the step itself shows as the caption
  function caption(s, heard) {
    if (s === "muted") return "You're muted. Blaze can't hear you.";
    if (s === "listening" || s === "hearing") return heard || "Go ahead, I'm listening.";
    return "";
  }

  function timer(secs) {
    secs = Math.max(0, Math.floor(secs || 0));
    const h = Math.floor(secs / 3600), m = Math.floor(secs / 60) % 60, s = secs % 60, p = n => (n < 10 ? "0" : "") + n;
    return h ? `${h}:${p(m)}:${p(s)}` : `${m}:${p(s)}`;
  }

  // The voice queue: pieces from call_say play in order; the reply is over once the final piece played.
  class Queue {
    constructor() { this.items = []; this.final = false; this.playing = null; }
    push(p) { if (p.final) this.final = true; if (p.text) this.items.push(p); }
    next() { this.playing = this.items.shift() || null; return this.playing; }
    played() { this.playing = null; }
    done() { return this.final && !this.playing && !this.items.length; }
    clear() { this.items = []; this.playing = null; this.final = false; }
    busy() { return !!this.playing || this.items.length > 0; }
  }

  // Voices for the menu: the UI language first, local before network, at most n.
  function pickVoices(voices, lang, n) {
    const l = (lang || "en").slice(0, 2).toLowerCase();
    return (voices || []).slice().sort((a, b) =>
      ((b.lang || "").toLowerCase().startsWith(l) - (a.lang || "").toLowerCase().startsWith(l)) ||
      ((b.localService ? 1 : 0) - (a.localService ? 1 : 0)) || (b.default ? 1 : 0) - (a.default ? 1 : 0) ||
      String(a.name).localeCompare(String(b.name))).slice(0, n || 8);
  }

  const api = { DEFAULT_VAD, VAD, Turn, rms, level, status, caption, timer, Queue, pickVoices };
  if (typeof module === "object" && module.exports) module.exports = api; else root.CallLogic = api;
})(typeof window !== "undefined" ? window : globalThis);
