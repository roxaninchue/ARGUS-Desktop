// v0.19 Call Blaze: the window's VAD, turn audio, queue and labels (frontend/dist/call-logic.js).
// The VAD must behave like internal/voicecall/vad.go (same thresholds, same cases as its Go tests).
const assert = require("assert");
const L = require("../frontend/dist/call-logic.js");

function feed(v, level, ms) { const ev = []; for (let i = 0; i < Math.floor(ms / v.c.frame_ms); i++) { const e = v.push(level); if (e !== "none") ev.push(e); } return ev; }

// a turn: calibrate on a quiet room, speech, a mid-sentence pause, silence ends it
{
  const v = new L.VAD();
  assert.deepStrictEqual(feed(v, 0.004, 1500), []);
  assert.ok(v.floor > 0.002 && v.floor < 0.006, "floor learns the room " + v.floor);
  assert.deepStrictEqual(feed(v, 0.08, 1200), ["speech_start"]);
  assert.deepStrictEqual(feed(v, 0.004, 400), [], "a short pause is not the end");
  feed(v, 0.08, 600);
  assert.deepStrictEqual(feed(v, 0.004, v.c.end_silence_ms + 60), ["turn_end"]);
  assert.ok(!v.inSpeech);
}
// clicks, one loud frame, no speech, max length, steady noise
{
  const v = new L.VAD();
  feed(v, 0.004, 900);
  assert.deepStrictEqual([...feed(v, 0.09, 150), ...feed(v, 0.004, 910)], ["speech_start", "too_short"]);
  v.reset(); assert.deepStrictEqual([...feed(v, 0.2, 30), ...feed(v, 0.004, 300)], []);
  v.reset(); assert.deepStrictEqual(feed(v, 0.004, v.c.no_speech_ms + 60), ["no_speech"]);
  v.reset(); const ev = feed(v, 0.1, v.c.max_turn_ms + 300); assert.deepStrictEqual(ev.slice(0, 2), ["speech_start", "max_length"]);
  v.reset(); assert.deepStrictEqual(feed(v, 0.1, 2000), [], "a gapless turn was a noise: now the floor");
}
// a fan the call opened next to
{
  const v = new L.VAD();
  feed(v, 0.03, 6000);
  assert.ok(v.floor >= 0.02, "floor rises to the fan " + v.floor);
  v.reset(); assert.deepStrictEqual(feed(v, 0.03, 2000), []);
  assert.deepStrictEqual(feed(v, 0.15, 300), ["speech_start"]);
}
// barge-in over Blaze's voice; echo at normal speech level doesn't count
{
  const v = new L.VAD();
  feed(v, 0.004, 900);
  v.talking = true;
  assert.deepStrictEqual(feed(v, 0.02, 2000), []);
  assert.deepStrictEqual(feed(v, 0.12, v.c.barge_ms + 30), ["barge_in"]);
  assert.ok(!v.talking && v.inSpeech);
  assert.deepStrictEqual([...feed(v, 0.12, 600), ...feed(v, 0.004, 910)], ["turn_end"]);
}
// the window's frames are ~21 ms (1024 samples at 48 kHz): times still add up
{
  const v = new L.VAD({ frame_ms: 1024 / 48000 * 1000 });
  for (let i = 0; i < 60; i++) v.push(0.004);
  let ev = []; for (let i = 0; i < 10; i++) { const e = v.push(0.1); if (e !== "none") ev.push(e); }
  assert.deepStrictEqual(ev, ["speech_start"], "120 ms of speech starts a turn at any frame size");
}
// turn audio keeps the pre-roll
{
  const c = L.DEFAULT_VAD, v = new L.VAD(c), t = new L.Turn(c);
  let got = null;
  const push = (amp, n) => { for (let i = 0; i < n; i++) { const f = new Float32Array(480).fill(amp); const ev = v.push(L.rms(f)); t.add(f, ev); if (ev === "turn_end") got = t.take(); } };
  push(0.004, 60); push(0.1, 30); push(0.004, 40);
  assert.ok(got && got.length >= 30 + 4 && got.length <= 30 + 14 + 30, "frames " + (got && got.length));
  assert.ok(Math.abs(got[0][0] - 0.004) < 1e-6, "opens on the pre-roll");
  t.drop(); assert.deepStrictEqual(t.take(), []);
}
// rms / level match vad.go
assert.strictEqual(L.rms([]), 0);
assert.ok(Math.abs(L.rms([0.5, -0.5]) - 0.5) < 1e-9);
assert.strictEqual(L.level(0), 0); assert.strictEqual(L.level(1), 1); assert.strictEqual(L.level(0.003), 0);
// queue: pieces play in order, the reply is over after the final one played
{
  const q = new L.Queue();
  q.push({ id: "1", text: "Sure." }); q.push({ id: "2", text: "It's sunny." });
  assert.strictEqual(q.next().id, "1"); assert.ok(!q.done());
  q.push({ id: "3", text: "", final: true });
  q.played(); assert.strictEqual(q.next().id, "2"); assert.ok(!q.done());
  q.played(); assert.strictEqual(q.next(), null); assert.ok(q.done());
  q.clear(); assert.ok(!q.done() && !q.busy());
}
// labels, timer, voices
assert.strictEqual(L.status("speaking"), "Blaze is talking · click to cut in");
assert.strictEqual(L.status("thinking", "Searching the web"), "Thinking");
assert.strictEqual(L.status("nope"), "Connecting");
assert.strictEqual(L.caption("listening", ""), "Go ahead, I'm listening.");
assert.strictEqual(L.caption("hearing", "what's the"), "what's the");
assert.ok(/muted/i.test(L.caption("muted")));
assert.deepStrictEqual([0, 9, 75, 3601, -2].map(L.timer), ["0:00", "0:09", "1:15", "1:00:01", "0:00"]);
const vs = L.pickVoices([{ name: "B", lang: "fr-FR", localService: true }, { name: "Z", lang: "en-US", localService: false }, { name: "A", lang: "en-GB", localService: true }], "en-ZM", 2);
assert.deepStrictEqual(vs.map(v => v.name), ["A", "Z"]);
console.log("call: ok");
