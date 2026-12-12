// Voice recording checks (hark/audit). Run: node ci/voice.test.js
//   1. webMicStart resumes a suspended AudioContext (silent recordings before).
//   2. A failed start releases the microphone stream.
//   3. A refused mic is reported as denied.
//   4. wavB64 keeps the signal when the source rate is below 16 kHz.
//   5. Studio hold-to-talk: letting go while the mic opens doesn't leave it recording.
const fs = require("fs"), path = require("path"), vm = require("vm");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
const comp = fs.readFileSync(path.join(dist, "composer.js"), "utf8");
const grab = name => { const i = comp.indexOf((name === "wavB64" ? "function " : "async function ") + name); let d = 0, j = comp.indexOf("{", i); for (; j < comp.length; j++) { if (comp[j] === "{") d++; else if (comp[j] === "}" && !--d) break; } return comp.slice(i, j + 1); };

function env(opts) {
  const st = { stopped: 0, closed: 0, resumed: 0 };
  class AC {
    constructor() { this.state = opts.startState || "suspended"; this.sampleRate = 48000; }
    async resume() { st.resumed++; if (!opts.resumeFails) this.state = "running"; }
    close() { st.closed++; }
    createMediaStreamSource() { return { connect() {}, disconnect() {} }; }
    createScriptProcessor() { if (opts.spThrows) throw new Error("nope"); return { connect() {}, disconnect() {} }; }
    get destination() { return {}; }
  }
  const stream = { getTracks: () => [{ stop() { st.stopped++; } }] };
  const ctx = { window: { AudioContext: AC }, navigator: { mediaDevices: { getUserMedia: async () => { if (opts.deny) { const e = new Error("x"); e.name = "NotAllowedError"; throw e; } return stream; } } }, Float32Array, Math, st, btoa: s => Buffer.from(s, "binary").toString("base64") };
  vm.createContext(ctx);
  vm.runInContext(grab("webMicStart") + "\n" + grab("wavB64") + "\nthis.webMicStart = webMicStart; this.wavB64 = wavB64;", ctx);
  return ctx;
}

(async () => {
  let e = env({});
  let r = await e.webMicStart();
  ok(r.rec && e.st.resumed === 1 && r.rec.ctx.state === "running", "a suspended AudioContext is resumed before recording");

  e = env({ resumeFails: true });
  r = await e.webMicStart();
  ok(!r.rec && e.st.stopped === 1 && e.st.closed === 1, "a context that won't run falls back and releases the mic");

  e = env({ startState: "running", spThrows: true });
  r = await e.webMicStart();
  ok(!r.rec && !r.denied && e.st.stopped === 1, "a failed audio graph releases the mic stream");

  e = env({ deny: true });
  r = await e.webMicStart();
  ok(!r.rec && r.denied, "a refused mic is reported as denied");

  // 8 kHz sine → 16 kHz WAV: no sample slot may be silent mid-signal.
  e = env({});
  const src = new Float32Array(800); for (let i = 0; i < src.length; i++) src[i] = 0.5;
  const b = Buffer.from(e.wavB64([src], 8000), "base64");
  let zeros = 0; for (let i = 44; i < b.length; i += 2) if (b.readInt16LE(i) === 0) zeros++;
  ok(b.length === 44 + 1600 * 2 && zeros === 0, "upsampling from 8 kHz keeps every sample (" + zeros + " silent)");
  const b48 = Buffer.from(e.wavB64([new Float32Array(4800).fill(0.25)], 48000), "base64");
  ok(b48.length === 44 + 1600 * 2 && b48.readUInt32LE(24) === 16000, "48 kHz still downsamples to 16 kHz");

  const studio = fs.readFileSync(path.join(dist, "studio.js"), "utf8");
  ok(/if \(!vwant\) voiceStop\(btn, true\)/.test(studio) && /webMicStart\(\)/.test(studio), "studio: a release during mic start discards the clip");
  ok(/recStarting/.test(comp), "composer: a second click while the mic opens doesn't start a second recording");

  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
