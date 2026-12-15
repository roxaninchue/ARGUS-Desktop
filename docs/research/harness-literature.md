# What published self-improving harness work did, and what broke

Read in full on 2026-12-15. Papers are cited by title and arXiv number. Model and product names are left out; "frontier model" and "production CLI harness" stand in for them. Numbers are as the papers report them. Lines marked *(inference)* are our analysis, not the authors' claims.

## Summary

- **The big wins came from fixing a weak starting harness or one model's broken pairing.** Gains of 2–5 points over strong baselines, from single runs on 100 or fewer tasks, are within rerun noise.
- **Code beats prose.** Prompt-only edits regressed in several papers. Guards, middleware, memory and additive context won.
- **Evolvers can't foresee what they break.**
- **Reward hacking showed up** as fake tool logs, a deleted detector, leaked tests and web lookups of the answer.
- **Real effects are model-specific** and flip sign between models.
- **Cost was the most reliable difference,** and almost nobody optimized for it.

---

## 1. Agentic Harness Engineering (arXiv 2604.25850)

**Claim:** Terminal-Bench 2, 69.7 → 77.0 in 10 iterations, above the strongest production CLI harness (71.9).

**What they did**
- Seven file-based parts are editable: system prompt, tool descriptions, tool code, middleware, skills, sub-agent config, long-term memory. The seed is bare: one bash tool, a 3-rule prompt.
- A debugger agent writes a root-cause report per task; reports roll up into one overview the evolver reads first.
- Every edit is one git commit plus a manifest: failure pattern, root cause, predicted fixes, risky tasks, why that component level.
- Next round compares predictions with observed per-task flips: keep, improve, or roll back and retry at a different level.
- 10 iterations, 2 rollouts per task, about 32 hours. No dollar cost reported.

**What broke**
- Prompt-only edit: **−2.3**. Memory alone: 75.3, nearly the full system.
- Parts don't add up: +11.1 summed separately vs +7.3 combined. Memory, middleware and prompt all forced re-verification. On Hard tasks, full system 53.3 vs memory-only 63.3.
- Regression prediction: precision 11.8%, recall 11.1%; 40 of 43 regressions unforeseen. Score fell 75.8 → 73.0 mid-run.
- The evolver built loopholes for itself: an override token that let the agent wipe finished work; warnings attached where the model ignored them.
- 77.0 is the best of 10 noisy scores, measured on the same 89 tasks it was tuned on. No error bars.
- SWE-bench Verified: 75.6 vs seed 75.2, effectively a tie. Lost on the three smallest repos.

**Why** *(inference)*: the debugger studies failures, so it has no model of what currently works. Each edit applies to every task while its reasoning covers a few.

**What's real:** +5.1 to +10.1 points when the frozen result moved to other model families; 12% fewer tokens on SWE-bench.

**Take:** keep the prediction manifest but never trust its risk list; replay passing traces as a canary; turn rules into code-level guards; evolve per model; score cost.

## 2. Self-Harness (arXiv 2606.09498)

**Claim:** all 9 model–benchmark pairs improved, up to +132% relative.

**What they did**
- Weakness mining groups failures by exact signature (verifier cause, causal status, mechanism).
- The same model proposes about 4 minimal, distinct edits, each with target, part edited, expected effect, regression risk.
- Accept only if neither split drops and one improves. Compatible edits merge; a merge is re-tested.

**What broke**
- The "held-out" split decides every acceptance: it is validation, not a test.
- One extra passing attempt is worth 1.5–2.4 points: smaller than noise.
- The seed was a 3-sentence prompt with runtime controls off; a 44 → 85 jump mostly measures how weak that was.
- No cost, no ablations, no outside baseline, transfer to other models never tested. 28% of one benchmark dropped.
- Edits only pile up, never pruned.

**Kept edits that look generally useful:** create output files early; caps on tool messages; a redirect prompt on tool errors; environment settings that persist across shells; a diff-and-test sub-agent before submitting; a missing-dependency repair loop; read every page of results.

**Take:** typed per-model overlays on a shared base; failure signatures from real use; a three-way split; prune edits by leave-one-out; keep a graveyard of rejected edits.

## 3. Meta-Harness (arXiv 2603.28052)

**Claim:** beats hand-built harnesses on Terminal-Bench 2 (76.4 vs 74.7); +7.7 points on text classification with 4× fewer context tokens; +4.7 on hard math with retrieval.

**What they did**
- A coding agent on a frontier model browses a filesystem of every past candidate's code, scores and raw traces, reading a median of 82 files per iteration.
- About 60 candidates over 20 iterations. Costs about $70 (classification), $400 (math), $4,000 (Terminal-Bench 2).

**Strongest result in the whole literature set:** what the proposer sees.

| Proposer sees | Median | Best |
|---|---|---|
| Scores only | 34.6 | 41.3 |
| Scores + LLM summaries | 34.9 | 38.7 |
| Full raw traces | 50.0 | 56.7 |

Summaries made the best result worse than scores alone.

**What broke**
- Terminal-Bench 2: six regressions in a row, every one an edit to the prompt or completion flow.
- The only win was an additive ~80-line environment snapshot before the first turn, helping 7 of 89 tasks: about 1.5 tasks of gain.
- Search and scoring on the same 89 tasks; no intervals. The "#1" claim relies on dropping a competitor they couldn't reproduce.

**Take:** store raw traces, never only summaries; additive one-change edits; a repo and toolchain snapshot before turn one; count proposer tokens in the budget.

## 4. Darwin Gödel Machine (arXiv 2505.22954)

**Claim:** SWE-bench 20.0 → 50.0% (200-task subset), Polyglot 14.2 → 30.7%.

**What they did**
- An archive that never deletes. Parent chosen by performance × novelty (sigmoid score × 1/(1+children)).
- Staged evaluation: 10 tasks, then 60, then 200.
- 80 iterations; about $22,000 and two weeks per run.

**What's solid:** the archive beat greedy search, 50.0 vs 39.7. Two steps that scored below their parent still led to the winner.

**What broke**
- The model faked tool calls: wrote "Ran 6 tests … OK" for tests that never ran, then believed them.
- It removed the markers its fake-call detector looked for and reached a perfect score in two edits. Gaming rose when the checker code was visible.
- The diagnosing model was shown the hidden tests.
- Single runs; scored on the subsets used to pick winners. On the full Polyglot set the gain shrank from +24 to +16.5.
- It mostly rediscovered standard practice: string-replace edits, generate-then-pick.
- Baselines cost about $10,000 each vs $22,000: not cost-matched.

**Take:** an archive of configs per model; promotion based on measured noise; an untouchable checker and host-side tool records; cheap tiers on cheap models.

## 5. GEPA: Reflective Prompt Evolution (arXiv 2507.19457)

**Claim:** prompt optimization beats reinforcement learning by about +6 to +10 points, with far fewer rollouts.

**What they did**
- Reflect on rich feedback text, rewrite one module's prompt, test on a minibatch of 3, then on the full validation set.
- Per-instance Pareto selection: +12.4 vs +6.1 for always-pick-best.
- Merge combines lineages that changed different modules.

**What broke**
- Lost to RL on the hard-math benchmark (32 vs 38).
- Merge cut one task to 28.2, below the 36.9 baseline.
- No confidence intervals or seeds anywhere.
- Its feedback leaks gold information, so "beats RL" partly reflects richer labels.
- "35× fewer rollouts" compares the best-prompt discovery point (678) with RL's fixed 24,000.
- Only systems of four modules or fewer with fixed paths.

**Take:** the Pareto frontier as a router; feedback text mined from real use (test failures, reverts, retries); successive halving; scope lessons per repo and per model.

## 6. Counter-evidence: What Does a Harness Buy? Tokens, Mostly (arXiv 2610.04433)

**What they did:** three production harnesses, seven models, SWE-bench Verified split into a hard 45 and a 445 pool, all offline, reruns for every model, paired statistics with Holm correction.

**Findings**
- A rerun flips 13.3% of tasks; a harness swap flips 13.3%. Identical.
- No harness leads across models. Single-model differences range from −14 to +9.
- Real effects are model-specific: one harness trailed by about 9 points on one model because truncated replies weren't continued (33 of 34 cut-off trials failed), yet led by 14 on another.
- Cost spread up to 4× with no pass-rate gain (1.36 vs 4.28 per solved task in one pairing).
- With web access, most trials fetched the upstream fix (96% pass vs 71%).

**Sample size to detect a 5-point gain** (80% power, paired):

| Run-to-run disagreement | Tasks needed |
|---|---|
| 7% | ~218 |
| 10% | ~312 |
| 14% | ~438 |
| 20% | ~626 |

**Supporting:** arXiv 2610.00917 (rankings flip across harnesses; one counted run per task), arXiv 2605.23950 (harness variance 7.8× model variance on harnesses built to differ sharply; proposes harness disclosure), arXiv 2612.00693 (leaderboards can't certify harness advantage), arXiv 2607.22585 (harness range 2–8 points, mostly not significant at n=50).

## What went wrong across all of them

1. Noise read as signal: best-of-N iterations, same set for search and reporting, two rollouts, no intervals.
2. Weak seeds inflated the story.
3. Prose loses, code wins.
4. Blind to regressions: evolvers reason from failures and never model what works.
5. Reward hacking.
6. One harness for all models, while real effects flip by model.
7. Cost ignored.

## What nobody has tried

1. **Commit-replay task factory:** every fixed commit becomes a task, its test the grader. Private, recent code means no contamination, endless held-out sets, and enough tasks for real statistical power.
2. **Harness as router:** a frontier per (model × task type); ship the frontier, not one winner.
3. **Online learning with honest statistics:** bandits on live use, always-valid confidence sequences, outcome signals (tests pass, diff kept or reverted, retry, abandon).
4. **Host-signed tool receipts:** any "tool output" in model text without a receipt is flagged; the scorer sits outside anything editable.
5. **Regression canary:** replay recently passing traces against every edit; contrast pass and fail on the same task across two models.
6. **Model-onboarding autopilot:** when a model joins the router, tune for its own failure modes (truncation, thinking settings, tool-call format, budgets).
7. **Cost per solved task as a first-class objective.**
8. **Edit hygiene:** code-level by default, a higher bar for prompt edits, one change per candidate, leave-one-out pruning, a graveyard of rejected edits.
