# Continue here

Pick-up point for the self-improving harness work. Read this first, then `README.md` in this folder.

Last updated: 2026-12-15, main at ebef1ae.

## Goal in one line

Take Argus from a hand-built harness (Type 0) to an instrumented one (Type 0.5) before launch on 2026-12-25, then prove or kill self-tuning with Experiments A and B. Full picture: `plan-paper.md` (shareable version of the plan).

## Where things stand

Done:

- Research map in `docs/research/` (fb63012a): roadmap, walls, literature, proof plan, LOG.
- Proof-of-work receipts with claim checks (`pure_receipt.go`) — already existed.
- Continuation of cut-off replies (`internal/llm.Result.Truncated`, `app.go`, `pure.go`) — already existed.
- Commit-replay task factory `cmd/replaytasks`: 47728f4d (factory, tests, CHANGELOG), 28652462 (stream results, `-resume`), 2f260ab5 (package named by `./dir` path), 3246361 (names scrubbed from test patches; module path as `{{module}}`).
- First 55 tasks in `eval/replay/tasks.jsonl` (1070da4a, ebef1ae) from the first 64 candidates; factory box ticked.

In progress when this was written:

- Factory run, partial: 64 of 412 candidates judged; 55 tasks committed, 7 can't be scrubbed (the name-removal commits), 2 skipped. 348 candidates still unjudged; resume with `-resume` and the same outside `-redact` list toward Experiment B's 250. Counts and skip reasons in `LOG.md`.

## Next steps, in order

1. Resume the factory over the remaining 348 candidates (`-resume`, same `-redact` list); commit new tasks and log the counts.
2. Versioned settings file: move scattered tunable constants into one weights file with a version.
3. Tag every run trace with the settings version and persist it.
4. Environment snapshot: OS, toolchain and repo state handed to the model before its first step.
5. Scorecard: pass rate, rerun noise band and cost per solved task, per model, with a 95% task-bootstrap interval.
6. After launch: Experiment A (union ceiling), then Experiment B (self-tuning). Rules are in `harness-proof-plan.md`; do not start B without its decision rule fixed.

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
- Keep any prompt redaction list out of the repo.

## Other open threads

- Browser benchmark checklist (`docs/reviews/2026-12-15-browser-benchmark.md`): items 2, 3, 6, 11, 13, 14, 20 still open.
- UI review loop: send videos or screenshots; findings come back as a list and are fixed one per commit.

## To resume in a fresh session

Paste this: "Continue the Argus self-improving harness work from `docs/research/CONTINUE.md` on main. Start at the first unchecked next step."
