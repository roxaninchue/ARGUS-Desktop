# Hark audit notes (branch `hark/audit`)

Working notes, newest at the bottom of each section. Base: `main` @ 6becbe5.

## 1. Voice recording (mic → Whisper)

The "TTS" ask is the composer/studio mic (speech-to-text via local whisper.cpp). Paths:
- Window mic: `composer.js` startRec → getUserMedia → AudioContext + ScriptProcessor → `wavB64` → `Transcribe`.
- Native recorder (WebKitGTK has no mic): `RecStart`/`RecStop` in `stt.go` (pw-record, parecord, arecord, sox rec, ffmpeg).
- Studio "hold to talk": `studio.js` voiceStart/voiceStop (reuses composer's `wavB64`).

### Bugs found and fixed
1. **Silent recordings: AudioContext left suspended.** WebKit/Chromium create an AudioContext in the
   "suspended" state when it isn't made inside a user gesture. `micClick` awaits `STTStatus()` first (activation is
   gone by then), and `stt_ready` calls `startRec()` with no gesture at all. A suspended context never fires
   `onaudioprocess`, so `chunks` stayed empty and the user got "Nothing was recorded". Fix: new
   `webMicStart()` in composer.js calls `ctx.resume()` and falls back to the native recorder if the context
   still isn't running.
2. **Mic left on after a failed start.** If getUserMedia succeeded but AudioContext/ScriptProcessor threw, the
   stream was never stopped (mic indicator stays on). `webMicStart` now releases the stream and context on failure.
3. **Double click while the mic opens started two recordings** (`rec` was set only after the await). Added a
   `recStarting` guard.
4. **Studio hold-to-talk stuck "Listening".** Releasing the button before getUserMedia resolved hit
   `voiceStop` with `vrec == null`; the late start then recorded forever. Release is now remembered (`vwant`) and
   the clip is discarded as soon as the mic opens. Studio also now uses `webMicStart`/`webMicStop`.
5. **Garbled audio below 16 kHz.** `wavB64` averaged an empty slot to 0 when the source rate was under 16 kHz
   (Bluetooth headset in HFP mode at 8 kHz), writing silence every other sample. It now takes the nearest sample.
6. **Empty web recording sent to Whisper.** Now caught in the UI with a clear message instead of a backend error.
7. **Native recorder dying at once went unnoticed.** `RecStart` returned success even when ffmpeg/arecord exited
   immediately (no pulse device, busy card), so the timer ran and only "Nothing was recorded" came later.
   `RecStart` now waits 400 ms (`recStartGrace`) and reports the recorder's own stderr. The single `c.Wait()` now
   lives in RecStart's goroutine; `stopGently(c, done)` uses its channel (calling Wait twice was a latent race).

### Verification
- `go vet -tags webkit2_41 .` clean (Go 1.26, WebKitGTK 4.1 headers).
- New `stt_rec_test.go`: a recorder that dies at once is reported with its own stderr and not left as
  "recording"; a normal recorder stops on SIGINT well inside the kill timeout and a cancelled clip is deleted.
- New `ci/voice.test.js` (8 checks, node + vm, no jsdom needed): suspended AudioContext is resumed, a context that
  won't run releases the mic, a failed audio graph releases the mic, a refused mic reads as denied, 8 kHz input
  keeps every sample, 48 kHz still lands at 16 kHz, studio release-during-start discards, composer double-click guard.
- `go test ./internal/...`: 46 packages ok (run before the scope was narrowed to voice only).

### Not verified (needs a real machine)
- Actual capture on macOS WKWebView / Windows WebView2 / Linux pw-record. The fixes target the code paths that
  produce silent or stuck recordings; please try: click mic → speak → click; Studio hold-to-talk with a quick tap;
  a Bluetooth headset.

### Scope
Per Finn (12 Dec 2026): voice recording only. The general test sweep and look/feel consistency pass were dropped.
