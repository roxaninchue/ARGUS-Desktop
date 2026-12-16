# Experiment B handoff: the Type 1 trainer

Status 2026-12-16. Read `harness-proof-plan.md` first; its rules win over this file.

## Where things stand

- Pilot (runner and scorecard): stopped early, recorded as not complete. Runner and scorecard are treated as validated.
- Experiment A: not run (budget). Its win is assumed for planning only. Never cite it as a result.
- Before-launch boxes: all ticked (weights file, traces with weights ID, signed receipts, replay factory, scorecard, environment snapshot, reply continuation).
- Tasks: `eval/replay/tasks.jsonl`, split in `eval/replay/splits.json`: 157 train, 62 validation, 96 locked, 17 outsized (skip). The locked set has never been run. Keep it that way until the final claim.

## Done in this step

- `internal/weights`: `ARGUS_WEIGHTS=<file>` makes the whole process run a candidate weights file without a rebuild (a bad file stops the process, never a silent default). `Weights.Set(key, value)` makes a candidate with one changed field, validated. Test: `TestOverrideAndSet`.

## What the trainer must do (cmd/tune: built against a fake model)

One pinned model. 10 iterations. Each iteration:

1. **Propose** one change to one field of `weights.json`, with a written hypothesis and the train tasks it expects to fix. Source of ideas: failing train traces (`traces/turns.jsonl`, receipts, the replay rows' `Error`, `Steps`, `Tools`, tokens). Only code-level settings; no prompt prose.
2. **Train check**: replay the expected-fix tasks plus a regression canary (the train tasks that passed under the current champion in the last run) with `ARGUS_WEIGHTS` set to the candidate.
3. **Gate on validation**: replay the 62 validation tasks, 1 run for the candidate, paired with the champion's validation rows on the same tasks. Accept only if the paired gain's 95% bootstrap interval is above zero and above the baseline-vs-baseline noise band, or the pass rate is the same at 15% or more lower cost per solved task. Otherwise reject.
4. **Log** every candidate, accepted or not, to `eval/tune/log.jsonl`: iteration, field, old and new value, hypothesis, expected tasks, weights IDs of champion and candidate, validation numbers, decision.
5. An accepted candidate becomes the champion; write it to `eval/tune/champion.json`.

After 10 iterations: confirm the champion on fresh validation runs (corrects for picking the best iteration), then score champion vs baseline once on the locked 96, 3 runs each. That is the only claim.

## How to run pieces today

- Setup if /tmp was wiped: `/workspace/work/run/setup.sh` (Go, WebKitGTK 4.1, xvfb).
- One replay chunk: `MIN=<minutes> LIMIT=<n> /workspace/work/run/replay.sh <model-group> <run> [attempt-minutes]`. For a candidate, export `ARGUS_WEIGHTS=/path/candidate.json` first. Pick tasks with `ARGUS_REPLAY_ONLY=id1,id2,...`.
- Rows land in `/workspace/work/run/replay/pilot.jsonl` (use a new file per experiment). Each row carries `Model`, `Weights` (the ID), `Run`, `Pass`, `Infra`.
- Score: `go run ./cmd/scorecard -by weights <rows.jsonl>` (use `-by model` across models). Infra rows are dropped; each task gets at most 3 reruns.
- The runner backs off (30 s, doubling to 4 min) while the gateway fails.

## Measurement rules to keep

- Measure noise first: run the baseline weights on validation 3 times with the pinned model before any candidate.
- Compare tokens only within one model.
- Offline: no web access during evaluation.
- One change per candidate. A rule changed after seeing results doesn't count.

## Known problems

- Model capacity is the blocker. Free providers on the gateway cap at a few requests a minute or per day and cannot hold an agent loop; Kenari is out of credits. One validation pass is 62 attempts at up to 10 minutes each, so about 10 hours on one lane. Plan for paid capacity or several lanes on separate keys.
- Each model-group named `eval-*` on the gateway uses only its own members, with no fallback, so a down provider fails fast instead of switching models mid-experiment.
- Choose the pinned model by capacity first: whichever provider you can pay for. GLM and Qwen add about 6,000 provider-side prompt tokens per call.

## The trainer as built (2026-12-16)

- `go run ./cmd/tune -fake` runs the whole loop on a scripted model: noise runs, propose, train check, validation gate, log, champion, confirm, and with `-locked` the claim. State is in `-dir` (rows, log, baseline, champion, candidate files), and a stopped run continues where it was. The exact rules are in `harness-proof-plan.md`, "Experiment B decision rules".
- The fake's tasks follow rules tied to weights fields (a cut output cap, a short stall limit or command timeout, an overflow when the cap is too big), with outcomes that flip between runs. Tests: TestGate, TestTrainCheck, TestProposer, TestFakeModel, TestTunerFindsTheFix, TestTunerResumes.
- On the real split (62 validation tasks) at 5% flip, the fake shows the power problem: the 2x output-cap step, worth about 15 points on its tasks, measured +9.1 points [-1.1, +19.9] and was rejected; the 4x step passed at +14.0 [+3.8, +24.2]. Fixes worth about 5 points (stall limit, command timeout) never clear the gate. Expect the real run to accept only large effects unless validation grows.
- Real runs: `go run ./cmd/tune -model <pinned model>` from the repo root (needs `ARGUS_API_KEY` or `-provider` with its key, WebKitGTK and xvfb). State in `eval/tune`.
- Not done: an LLM proposer (the rule proposer only knows the symptoms listed in `propose.go`).

## Suggested build order

1. Done: `cmd/tune` with a `-fake` model: a scripted stand-in that passes or fails tasks by a rule tied to a weights field, so propose, gate, log and champion logic are tested at no cost.
2. Wire the real replay runner behind it (it already writes the rows the scorecard reads).
3. Noise runs on validation, then the 10 iterations, then the locked claim.
