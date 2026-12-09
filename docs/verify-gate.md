# Verify gate, critic and streaming file writes

Status: on `main` (`pure_verify.go`, `pure_review.go`); the `verify-gate` branch is gone. Notes last updated 6 Dec 2026.

## What the owner asked for

1. Files being written stream to the screen as the model types them, instead of appearing when the call ends.
2. After every write, automatic checks fitting the language: syntax, logic, standards, and "does what was asked".
3. The agent can't leave a file until it is green and tested at least once. The app holds it there.
4. Goal: correct physics, correct 3D, high-quality code from non-frontier models.
5. If the lock stops Argus from answering the user, move the write-and-check loop into a sub-agent instance and tell the
   main Argus when it's green (the owner's suggestion; a better design is welcome).

## Pieces

| File | What it does |
|---|---|
| `internal/llm/llm.go` | `ParseStreamCalls` + `WithToolDelta`: tool-call argument deltas reach the app while the model streams. |
| `internal/cloudai/client.go` | Passes the delta hook from the context into the stream parser. |
| `pure_stream.go` | `fileStreamer`: turns a streaming write call's partial JSON into `file_stream` events (path, appended text, done + line count). Throttled to 60 ms / 512 chars. |
| `pure_verify.go` | The gate. Per changed code file: version, syntax result, stubs found, last passing check. `afterWrite` runs the language's syntax checker and appends a status line to the write result. `afterRun` marks files tested when an exit-0 command covers them. `block()` holds the final reply while any file is red, sends one "[Argus check]" note, and retracts the held text. A critic pass (separate model call, max 2 rounds) reviews green files against the request. Hard cap: 8 gate rounds, then the turn ends and the files are marked unverified on the done event. Also: when the request names code files (e.g. `csvsum.sh`) and the reply only pastes code, the gate sends it back once to write the files. |
| `pure.go` | Wires gate + streamer into the main chat turn. |
| `frontend/dist/app.js`, `chat.css` | Live file card for `file_stream`; gate and critic rows; verify summary on done. |
| `pure_verify_test.go` | Unit tests (stream parsing, gate holds/releases, syntax+failing test, cap → unverified, non-code ignored, critic, pasted code). |
| `pure_code_eval_live_test.go` | Live eval, 23 tasks, 8 languages, each graded by a hidden test the model never sees. |

Switches: `pureVerifyOn`, `pureCriticOn` (env `ARGUS_VERIFY=0`, `ARGUS_CRITIC=0` in the eval).

## Does the gate block the user?

No. In Argus Desktop a new message mid-turn stops the running turn (`SendWith`), so the user is never locked out.
The real risk is the opposite: interrupting a gated turn throws away the verification and leaves red files behind.

Design chosen (better than always using a sub-agent, which would lose the main chat's context and double the cost):

- Normal case: the loop stays inline in the main turn, where the model has the full context.
- When the user interrupts while files are still red, the red files are handed to a background verifier agent
  (`internal/agents`), seeded with the same gate state. It is held by the same gate (new `Runtime.After` / `Runtime.Hold`
  hooks) until green, then its result is delivered to the chat that started it (existing `OnResult` path).
- Background agents get the same gate for their own writes.

Implemented in `pure_handoff.go` (test: `pure_handoff_test.go`). The UI shows a toast on the `handoff` event; the verifier's report lands in the chat like any background agent's.

## Live eval (argus-auto via the Argus gateway, 6 Dec 2026)

Run: `ARGUS_LIVE_PROVIDER=argus ARGUS_EVAL_OUT=out.json go test -tags 'webkit2_41 live' -run 'TestPureCode$' -v .`

Tasks: projectile with drag, spring energy conservation, 1D collisions, RK4 pendulum period, 1D heat equation, 2D orbit
(symplectic), bouncing-ball physics module, quaternions + slerp, OpenGL look_at/perspective, vec3 module, ray-sphere +
Moller-Trumbore, C++ AABB slab test, Three.js shadowed cube page, A*, Go generic ring buffer, Go LRU, Go word-frequency
CLI, C bracket matcher (ASan), C matmul + det3, bash CSV sum, SQLite top-customer query, polygon area/centroid,
streaming stats.

Results for every round are in `docs/verify-gate-eval.md`. Summary as of round 4 (6 Dec 2026, MR !67): with the gate on,
23/23 tasks pass across rounds 3 and 4. On the nine tasks run in both arms the same day, gate ON 9/9, gate OFF 6/9. All
three OFF misses (js-vec3, js-astar, cpp-aabb) pasted the code into the reply and wrote no file.

Grader fixes in round 4 (MR !67): c-matmul's det3 matrix had determinant 0 (now 6); sql-orders runs the script through
`.read` (a leading `-- comment` was parsed as a sqlite3 option); a provider "empty reply" is retried like a 503 instead
of being scored as a model failure. Earlier c-matmul and sql-orders scores used the broken graders.

## How to continue

Setup (Linux, arm64 or amd64):
1. Go 1.26+, plus GTK3 and WebKit2GTK 4.1 dev packages (`libgtk-3-dev libwebkit2gtk-4.1-dev`).
2. Build: `go build -tags webkit2_41 .`
3. Unit tests: `go test -tags webkit2_41 -count=1 .` (whole suite ~40 s; gate tests: `-run 'TestGate|TestPureWriteStreams|TestPartialJSON|TestFileStreamer'`).
4. Live eval: needs `ARGUS_API_KEY` (gateway, an `sk-argus-` key; the admin token is refused on /v1) or `ARGUS_LIVE_PROVIDER=nvidia` + `NVIDIA_API_KEY`. Note that
   `testenv_test.go` unsets provider keys unless `ARGUS_LIVE_PROVIDER` is set, so set it (`argus` for the gateway).
   Subset: `ARGUS_EVAL_ONLY=py-lookat,Go`. A/B: run once with `ARGUS_VERIFY=0`.

Next steps (in order):
1. ~~Hand-off to a verifier agent~~ (done). Still to do: render the verifier's gate/critic events on its agent card
   (`agent_gate`, `agent_critic` events carry `{handle, data}`; no frontend handler yet).
2. ~~`retract` handler~~ (exists since 0.24.5).
3. ~~Re-run the nine dropped tasks, both arms~~ (round 4, done). Still to do: one full 23-task run with both arms on the
   same day, since the round 1 OFF arm and round 3 ON arm ran hours apart.
4. Try a weaker model (`argus-nvidia`, or a small NIM model) to measure the gate where it matters most.
5. Open question: whether the critic should run on every turn or only when files changed meaningfully (cost).
