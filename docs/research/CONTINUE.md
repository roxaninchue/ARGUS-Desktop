# Continue here

Pick-up point for the self-improving harness work. Read this first, then `README.md` in this folder.

Last updated: 2026-12-16.

## Goal in one line

Take Argus from a hand-built harness (Type 0) to an instrumented one (Type 0.5) before launch on 2026-12-25, then prove or kill self-tuning with Experiments A and B. Full picture: `plan-paper.md` (shareable version of the plan).

## Where things stand

Done:

- Research map in `docs/research/` (fb63012a): roadmap, walls, literature, proof plan, LOG.
- Proof-of-work receipts with claim checks (`pure_receipt.go`) — already existed.
- Continuation of cut-off replies (`internal/llm.Result.Truncated`, `app.go`, `pure.go`) — already existed.
- Commit-replay task factory `cmd/replaytasks`: 47728f4d (factory, tests, CHANGELOG), 28652462 (stream results, `-resume`), 2f260ab5 (package named by `./dir` path), 3246361 (names scrubbed from test patches; module path as `{{module}}`).
- First 55 tasks in `eval/replay/tasks.jsonl` (1070da4a, ebef1ae) from the first 64 candidates; factory box ticked.
- Factory run finished: all 412 candidates judged, 332 tasks in `eval/replay/tasks.jsonl` (d491204); 80 skipped. Counts in `LOG.md`.
- Versioned weights file: `internal/weights/weights.json` (7e4fe22), read by the loop guard and tool loop (cc19d40).
- Run traces: every turn appends a JSON line with its weights ID to `traces/turns.jsonl` in the app folder (`trace_app.go`).
- Environment snapshot: `internal/envsnap` + `pure_envsnap.go`, one sentence in the system line before the first step.
- Scorecard: `cmd/scorecard` (pass rate, noise band, cost per solved, union ceiling, paired comparison).
- Host-signed tool receipts and the output check (`pure_receipt_sign.go`); reply continuation tested on the main harness. Both pre-launch boxes ticked.
- Long agent turns fit small windows: `llm.Fit` trims inside the current turn.
- Splits: `eval/replay/splits.json` (157 train, 62 validation, 96 locked, 17 outsized), from `replaytasks split`.

In progress when this was written:

- Nothing half-done.

## Next steps, in order

1. Runner: export each task's base, run the harness offline on it with a given model and weights, grade it, write one result line per attempt (format in `cmd/scorecard`). Needs gateway keys.
2. After launch: Experiment A (union ceiling), then Experiment B (self-tuning). Rules are in `harness-proof-plan.md`; do not start B without its decision rule fixed.

## Rules for this work

- No personal, company or product names anywhere in code, commits, tests or docs. It's all Argus.
- One change per commit, each with a test. Update CHANGELOG Unreleased. Push to main often.
- Keep `Argus_Loop.md` in its exact format.
- Visual changes: check at 2× in dark and light, across every row and state of that kind.
- Measurement: baseline rerun at least 3× per model, paired tests, 95% task-bootstrap intervals, correct for best-iteration picking, offline only.
- Claim only what locked-test evidence shows. Never "better than every harness".

## Factory notes

- Run it on internal packages first; the root package needs the GUI toolchain (gtk-3, webkit2gtk-4.1, chromium, xvfb, build tag `webkit2_41`) and about 48 MB of build cache per commit, so trim the cache between commits.
- Use `-resume` after an interrupted run; results are written as they land.
- Keep any prompt redaction list out of the repo, and list each name in every case it appears in; check the tasks file for list words before every push.

## Other open threads

- Browser benchmark checklist (`docs/reviews/2026-12-15-browser-benchmark.md`): items 2, 3, 6, 11, 13, 14, 20 still open.
- UI review loop: send videos or screenshots; findings come back as a list and are fixed one per commit.

## To resume in a fresh session

Paste this: "Continue the Argus self-improving harness work from `docs/research/CONTINUE.md` on main. Start at the first unchecked next step."


## Replay pilot (2026-12-16)

Runner: `replay_live_test.go` (`TestReplayRun`, live tag); env vars documented at the top of the file. Pilot: train split, first 50 tasks, 4 pinned models, runs 1-3, one JSONL results file; rerunning skips recorded attempts. Score with `go run ./cmd/scorecard -by model <file>`. Smoke test passed on one internal task for two models.
