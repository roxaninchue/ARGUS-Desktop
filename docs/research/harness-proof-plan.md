# Proof plan

Every experiment here has its decision rule written before it runs. A rule changed after seeing results doesn't count.

## Measurement rules (all experiments)

- **Measure noise first.** Run the unchanged baseline at least 3 times per model and record the share of tasks that flip between runs.
- **Three splits:** train (the loop learns from it), validation (accept or reject edits), locked test (never seen by the loop or any gate; scored once per claim).
- **Paired comparisons** on the same tasks, with deterministic replay and the same seeds and environment snapshot for both arms where possible.
- **Report:** gain with a 95% task-bootstrap interval, next to the baseline-vs-baseline rerun difference; per model; with tokens, seconds and cost per solved task.
- **Correct for picking the best iteration:** confirm the winner on fresh runs.
- **Offline only.** No web access during evaluation, so nothing can look up the answer.
- **Sample size:** a 5-point gain needs roughly 300–440 paired tasks at 10–14% run-to-run disagreement, or about 200 tasks × 3 runs. With 60 tasks only gains of about 11 points or more are visible.

## Pilot (2026-12-16): not complete

The runner and scorecard pilot on the first 25 train tasks stopped early: the free providers behind the gateway could not keep up an agent loop (per-minute and daily caps, a full admission queue). Scored before it stopped: GLM 5.4 7 attempts, 3 passed; Qwen 4 Max 8 attempts, 3 passed; GPT-6 Luna 1 attempt, passed. No noise band was measured. Decision: treat the runner and scorecard as validated and move on; a pilot result is not a claim. The runner now waits, doubling, while the gateway fails.

## Experiment A: union ceiling (first)

**Question:** how much higher is the ceiling of several routed models together than the best single model?

- Build tasks with the commit-replay factory from the repo's own history: revert a fix; the commit's test is the grader.
- Run 3–4 routed models on the same tasks, 3 runs each, harness unchanged.
- Measure: best single model's pass rate; the union (solved by any model in any run); the gap.
- **Win:** the union beats the best single model by more than twice the rerun noise band, with a 95% interval above zero. That gap is headroom a single-model harness can never reach, and it sets the target for routing.
- **Kill:** the gap sits inside the noise band. Routing then matters for cost, not capability.

**Status (2026-12-16): not run.** Skipped for budget. For planning only, the win is assumed: the union beats the best single model, so routing has headroom. This is an assumption, not a result; nothing may cite it as a claim until the experiment runs.

## Experiment B: Type 1 self-tuning proof

- One pinned model. About 250 commit-replay tasks, split train / validation / locked test.
- Evolve only code-level settings: tool descriptions, loop-guard thresholds, budgets, memory policy, truncation handling. No prose prompt edits.
- 10 iterations. One change per candidate, with a stated hypothesis and the tasks it expects to fix. Every candidate replays recently passing tasks as a regression canary.
- **Win (any one):**
  - locked-test gain with a 95% interval above zero and above the rerun noise band;
  - the same pass rate at 15% or more lower cost per solved task;
  - a fixed model-specific failure (for example truncated replies) worth 5 or more points on that model.
- **Then:** repeat on a second model without retraining, then Terminal-Bench 2, offline.
- **Kill:** no locked-test effect after 10 iterations. Keep the traces, receipts, factory and router; drop the trainer.

### Experiment B decision rules (fixed 2026-12-16, before any run)

Built as `cmd/tune`. These are the rules; changing one after seeing results voids the run.

- **Noise:** the baseline weights on validation, 3 runs, pinned model. Noise band = the larger of half the share of tasks that flip between runs and the mean difference between two runs' pass rates (the scorecard's definition).
- **Propose:** one field of `weights.json`, from symptoms in the champion's failing train rows (cut tool output, timed-out commands, stalled turns, turns out of time, context overflow, repeated calls). Each proposal names its hypothesis and the train tasks it expects to fix. A step already tried is not proposed again; the next step out may be.
- **Train check (tripwire, not the decision):** the candidate runs the expected tasks plus the canary (the train tasks the champion passed in its last full train run). It passes when at least one expected task passes and it loses at most max(2, ceil(2 × noise band × canary size)) canary tasks.
- **Validation gate:** the candidate's one validation run, paired by task with every validation row of the champion. Accept when the paired gain's 95% task-bootstrap interval is above zero and the gain is above the noise band; or when the gain is not negative, its interval's low end is above minus the noise band, and cost per solved task is 15% or more lower (dollars when recorded, else tokens). Otherwise reject. Infra rows never count.
- **Log:** every candidate to `eval/tune/log.jsonl`; an accepted one becomes `eval/tune/champion.json`.
- **Confirm:** after the iterations, the champion's 3 fresh validation runs against the baseline's noise runs, by the same gate.
- **Locked claim:** baseline and champion, 3 runs each on the locked set, by the same gate with the noise band the larger of validation's and the baseline's locked reruns. Only this result is cited.

## Before launch (Type 0.5)

- [x] `weights.json` holding the tunable harness settings, versioned. `internal/weights` (7e4fe22), wired into the loop guard and tool loop (cc19d40); `ID()` names each set as `v1-` plus a hash of the values.
- [x] Traces persisted with the weights version. Each turn's trace goes to `traces/turns.jsonl` in the app folder with its weights ID; private chats keep none.
- [x] Host-signed tool receipts; flag tool output in model text that has no receipt. `pure_receipt_sign.go`: each receipt item carries a digest of its result and an HMAC from a key kept on this computer (`receipt.key`); a reply's output block with no tool result behind it is listed as unproven.
- [x] Commit-replay factory and the first 50 tasks. Factory done (`cmd/replaytasks`); 55 tasks committed in `eval/replay/` from the first 64 candidates, test patches scrubbed of names (3246361, ebef1ae).
- [x] Scorecard that reports pass rate, noise band and cost per solved task per model. Built as `cmd/scorecard` (a Go command beside the factory rather than a script under `ci/`), with the union ceiling and paired comparisons.
- [x] Environment and toolchain snapshot before the first turn. `internal/envsnap` through the chat's own shell; one sentence in the system line.
- [x] Continuation of truncated replies. A cut tool-turn reply leaves the screen and the model is sent back to finish, at most `maxContinue` times, then Continue is offered (`pure.go`, `cont.go`); TestRunPureContinuesACutReply covers the main harness.
