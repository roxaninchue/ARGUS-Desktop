# v0.19 workstream E: Call Blaze (hands-free voice call)

Branch `feat/v019-voice-call` from `feat/v0.19.0` (a8915b6). Clone: /workspace/work/ws-call.
"Voice call" = a two-way spoken conversation with Blaze in the app, not phone calls.

## Done
- **Call buttons**: `Call` chip in the top bar (before the avatar) and a phone button next to the composer mic. Ctrl+Shift+L opens or ends a call.
- **Call screen** (call.js / call.css), ported from mobile `ui/CallScreen.kt`: full-window glass screen, CALL · Blaze · timer, the big live emblem (`<blaze-emblem>` in a glass core) with halos that react to the state:
  - listening / hearing: blue halos grow with the mic level (`--lvl`), partial words as an italic caption
  - thinking: gold arc spins; the caption shows the plain step ("Searching the web for …")
  - Blaze speaking: gold halos breathe, "Blaze is talking · click to cut in"
  - muted: grey emblem, "You're muted"
  - blocked: a plain line with a button (Set up voice input / Close)
  - Live captions of both sides (You / Blaze), the last ~3 lines.
  - Buttons: Mute (M), End (Esc, red), Voice (popover: Automatic, the PC's speechSynthesis voices for the UI language first, System voice; speed Slow/Normal/Quick/Fast; "Say hello when a call starts"; "“Bye” hangs up"). Settings are stored in localStorage `blaze-call-*`.
  - "Are you sure?" confirmations show on the call screen too; Yes/No clicks the chat's own confirm card.
  - Reduced motion (OS or Blaze's toggle): `.still`, no breathing/spinning; the mic level shows as brightness instead of size.
  - Follows the app theme (mobile's call screen is always dark).
- **The loop**:
  1. Mic: one `getUserMedia` stream for the whole call (echo cancellation on). Where the window has none (WebKitGTK), Go records raw PCM with parecord/arecord/pw-record/sox/ffmpeg (`CallMicStart`) and runs the same VAD.
  2. VAD (`CallLogic.VAD` in the window, `voicecall.VAD` in Go, same thresholds from `CallStart().vad`): calibrates on the room for 450 ms, adaptive noise floor, 120 ms of speech starts a turn, 850 ms of quiet ends it, bursts < 300 ms dropped, 30 s cap, a gapless "turn" (fan/music) becomes the floor, 300 ms pre-roll kept so the first syllable isn't lost.
  3. STT: local Whisper (`CallTranscribe` = existing `Transcribe`) → else the window's SpeechRecognition → else a plain line + "Set up voice input" (opens the existing Whisper setup card). Blaze Cloud STT is wired into routing (`Caps.CloudSTT`) but **the gateway has no speech endpoint** (only /v1/models and /v1/chat/completions), so it is never picked yet.
  4. `CallClassify`: blank (incl. Whisper's "you"/"Thank you." on silence) → listen again; "bye/that's all/hang up" → "Talk soon." then hang up; "stop/cancel" → Stop + listen; else the words go to the chat with the normal `sendText` (one infinite chat, topic memory, Blaze Cloud routing, tools, saved like any turn). The call switches to the Chat tab first.
  5. While the call is on, Go adds `voicecall.PromptLine` to the system prompt (short spoken answers, plain words, code → "It's in the chat") and taps the reply stream: `temit` → `callTap` → `voicecall.Streamer` (SpeechChunker port: whole sentences as they stream, first piece short, code blocks never spoken) → `call_say {id, text, final}` events.
  6. TTS: speechSynthesis (the chosen voice/speed) → else the system voice in Go (`CallSay`: say / espeak-ng / spd-say / festival / PowerShell SAPI, queued, `call_spoken` events) → else captions only. Blaze Cloud TTS: same as STT, routed but not offered by the gateway.
  7. Barge-in: talking over Blaze (VAD with a 2× threshold for 300 ms, so Blaze's own voice leaking in doesn't count) or clicking the orb / Space stops the voice, `CallHush` drops the rest of that reply, and the caller's turn is heard. Clicking while thinking stops the answer and listens.
  8. After the final piece plays, the mic reopens after 250 ms (mobile's loop).
- **Go**: new package `internal/voicecall` (chunk.go, vad.go, route.go, words.go, ostts.go, capture.go, prompt.go) with tests; `voicecall_app.go` (+ test) in package main. Bound methods: CallCaps, CallRoute, CallStart, CallEnd, CallHush, CallClassify, CallTranscribe, CallSay, CallStopSpeaking, CallMicStart, CallMicStop, CallMicTalking, CallMicMute.
- **Tests**: `go test ./internal/voicecall` (chunking, streaming with code fences, VAD turn/clicks/no-speech/max/noisy room/barge-in, RMS/level, routing table, OS voice commands, call words, WAV/raw capture, pre-roll), `voicecall_app_test.go` (callTap: streamed + final pieces, hush, empty/error turns, silent after hang-up, prompt line only during a call), `node ci/call.test.js` (window VAD mirrors the Go cases, frame sizes, Turn, Queue, labels, voices).
- **Shots** (ci/call_shots.py + ci/call-mock.js, called from ci/shots.py), dark + light: call-listening, call-thinking, call-speaking, call-muted, call-voice, call-blocked, plus call-speaking-reduced-motion-dark. They also check: Call buttons present, greeting spoken, turn sent to and shown in the chat, cut-in stops the voice and drops the rest, mute, speed saved, "bye" hangs up, End closes, no-STT line.

## Not done / follow-ups
- Blaze Cloud speech: the gateway needs `/v1/audio/transcriptions` and `/v1/audio/speech` (OpenAI-shaped); then set `CloudSTT/CloudTTS` in `CallCaps` and add the two calls (routing and UI already handle them).
- Whisper latency: each turn runs whisper-cli once (base model ≈ 1-3 s on a laptop CPU). No partial words with Whisper (only with the browser recognizer). A streaming whisper server would be faster.
- "My voice" (mobile's on-device voice clone) is not ported.
- Background-agent results that arrive during a call are shown in the chat but not spoken.
- No real-audio end-to-end test in this sandbox (no mic/speaker); the loop is covered by unit tests + mocked shots. WebKitGTK path (Go mic + espeak) untested on hardware.
- Mobile's call_control tool (Blaze muting / hanging up by tool) isn't ported; "bye" and the buttons do it.

## How to run
```
. /workspace/work/ws-call-env.sh   # Go 1.26 arm64 toolchain + NODE_PATH
CGO_ENABLED=1 go vet -tags webkit2_41 ./... && go test -tags webkit2_41 ./... && go build -tags webkit2_41 ./...
node ci/steps.test.js; node ci/picker.test.js; node ci/specs.test.js; node ci/call.test.js
CHROME=/usr/bin/chromium python3 ci/shots.py
```

## Shared files touched (small)
- app.go: 1 line in `system()` (`a.callLine()`).
- sessions.go: 1 line in `temit` (`a.callTap(ev, d)`).
- index.html: call.css link, call-logic.js + call.js scripts.
- ci/shots.py: 2 lines calling ci/call_shots.py.

## CLI follow-up
None: nothing new in ~/.blaze (call settings are window localStorage).

## Decisions for the user
- Call screen follows the app theme (mobile is always dark). Easy to force dark.
- Mic stays open during the call for barge-in, relying on echo cancellation; on speakers without good echo cancellation, Blaze could cut itself off → the barge threshold (2× for 300 ms) may need tuning on real hardware.
- The call moves to the Chat tab (the one conversation) even if a project chat was open.
- Greeting on by default ("Hey <name>, go ahead." using the name from memory); "Bye" hangs up by default.
