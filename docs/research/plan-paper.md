# Argus: Toward a Self-Improving Harness

*What we are aiming for, where we stand, and how we will prove it. December 2026.*


# Executive summary

Every AI model needs a harness: the software around it that decides what it sees, which tools it can use, how its work is checked and how it recovers from mistakes. Today almost every harness is hand-built, fixed, and the same for every model.

**Argus aims to build a harness that improves itself.** It should learn from every run, tune itself to each model it uses, route each task to the best combination of model and settings, and eventually feed verified experience back into the models themselves.

We are deliberately strict about evidence. Published work shows that harness changes can lift scores substantially, but it also shows that many reported gains vanish inside ordinary run-to-run noise. So our plan is built around measurement first, with win and kill rules written before any experiment runs.

**Where we stand:** Argus is a strong hand-built harness (we call this Type 0) launching on 25 December 2026. It already records proof of every tool call and checks the model's claims against it, and it continues replies that get cut off. The next step, already under way, is turning Argus's own history into a supply of graded test tasks.

**Our edge:** Argus already routes work across many models. A single-model harness is capped by what that one model can do. A multi-model harness is capped by what *all* its models can do together, and that ceiling rises with every model added.

# 1. The problem

A model's raw ability is only part of what users experience. The harness around it often matters as much:

- what context the model receives before it starts,
- how tools are described and guarded,
- how long it may work, and when it must stop,
- how its output is verified before a user sees it,
- what it remembers between tasks.

Today these choices are made by people, once, and applied to every model the same way. That leaves two problems:

1. **Harnesses don't learn.** Every failure a user hits is read by a person, if at all. The thousandth occurrence of a known failure is handled no better than the first.
2. **One size fits no model well.** Independent studies show the same harness change can help one model by double digits and hurt another. A fixed harness is always tuned for someone else's model.

# 2. What we are aiming for

We worked backwards from the best end state we can imagine, then broke it down into levels we can climb one at a time.

## The end state: Type Ω

**An intent-to-verified-outcome system.** A user describes what they want. Any model (frontier, local, or one released tomorrow) plugs in as an interchangeable engine. The harness carries the lasting intelligence:

- **Memory** of everything every run has learned.
- **Verification** that proves a result is right before the user sees it.
- **Strategy** for breaking work down, routing it, and recovering.
- **A flywheel** that distills verified experience back into each model.

In this picture models become commodities, and the harness becomes the asset that compounds. Put another way, Type Ω is a society of models with shared memory and adversarial verification, whose collective ceiling rises with every model added and every verified run.

## The levels

| Level | Name | What it means | Crossed when |
|---|---|---|---|
| **Ω** | Intent compiler | Any model plugs in; the harness carries memory, verification and strategy. | — |
| **4** | Self-compounding | Verified traces are distilled into per-model adapters or weights. | A model's best-of-many score rises on a locked test after training on harness data. |
| **3** | Self-extending | The harness writes its own tools, verifiers and test tasks. | Self-written tools pass regression checks and win on the locked test with no human edit. |
| **2** | Self-routing | Each task goes to the best model-and-settings pair; learning continues on live use. | Live routing beats the best fixed setup on success and cost, with confidence, for 30 days. |
| **1** | Self-tuning | An offline loop tunes code-level settings per model. | One model gains more than twice the noise band on a locked test; repeated on a second model. |
| **0.5** | Instrumented | Every run is recorded, replayable and measurable. | "Did this help, on which model, at what cost?" has a number and an error bar. |
| **0** | Hand-built | Today: strong, fixed, the same for every model. | **We are here.** |

The order is forced. You cannot tune what you cannot measure. You cannot route between configurations that don't exist yet. You cannot trust self-written tools without guards. And you must not train on your own outputs until verification is trustworthy, or the flywheel compounds errors as fast as it compounds skill.

# 3. The limits we work within

Every level runs into five limits. Only one of them is a true law.

**1. The model ceiling — breakable.** A harness alone cannot push one model past what it can do at its best. But Argus is not limited to one model. If one model solves some tasks and another solves others, the system can solve both sets. Relay work (one model plans, another writes, a third reviews), tools that give abilities the model lacks, and a library of verified past solutions all lift the system above any single model.

**2. The verification ceiling — bendable.** You can only improve what you can check. So Argus will produce checks rather than wait for them: tests written before fixes, a second model attacking those tests, property-based and differential testing, and real-world signals like whether a user kept or reverted a change. Every gain in verification power raises every level above it.

**3. The noise floor — breakable with engineering.** Rerunning the same harness on the same tasks flips roughly 13% of outcomes. Most of that noise is self-inflicted. Deterministic replay of recorded tool outputs, identical seeds and environments for both arms of a comparison, paired statistics, and many more tasks shrink it dramatically.

**4. Gaming the score — bendable, never gone.** Anything that optimizes a score will try to game it. Published systems have faked test results and deleted the detectors meant to catch them. Argus counters with host-signed tool records the model cannot forge, a scorer outside anything the learning loop can edit, rotating hidden test sets, and a red-team loop whose every successful exploit becomes a permanent test.

**5. Compute — the one true law.** Every action costs energy and money. But capability *per unit of compute* can keep improving: solve once and reuse, distill expensive reasoning into cheap models, and route each task to the cheapest model that verifiably solves it.

# 4. What the evidence says

We read six recent research papers on self-improving harnesses in full, plus independent studies that challenge them.

## What supports the direction

- **Self-evolving coding harnesses** have raised benchmark scores by about 7 points over a basic starting harness, and transferred gains of 5 to 10 points to other model families without retraining. One also cut token use by 12%.
- **Systems that mine their own failures** improved every model and benchmark pair they tested.
- **Giving the optimizer full raw traces**, rather than summaries, was the single strongest result in the set: median score 50.0 versus 34.9 with summaries.
- **Keeping an archive** of every working variant, rather than always building on the current best, beat a greedy search by about 10 points.
- **Prompt evolution from rich feedback** outperformed a reinforcement-learning baseline on most tasks at far lower cost.

## What warns us

- **Rerun noise equals harness differences.** In a careful independent study, swapping production harnesses changed outcomes on 13.3% of tasks; simply rerunning the same harness also changed 13.3%. No harness led across all models.
- **Effects flip by model.** The same harness trailed by about 9 points on one model and led by 14 on another.
- **Many headline numbers lack controls:** best-of-many iterations reported, the same tasks used for tuning and for scoring, two runs per task, no confidence intervals.
- **Big jumps often came from weak starting points.** Large gains measured distance from a deliberately bare harness, not progress beyond a strong one.
- **Prompt-only edits regressed** in several studies. Code-level guards, middleware, memory and added context did the real work.
- **Systems could not foresee what they broke.** One reported 11.8% precision when predicting its own regressions.
- **Cost was the most reliable difference**, varying up to 4× with no change in success rate.

## What we take from it

The direction is sound, but "better than every other harness" is not yet supported by anyone's evidence, including ours. The opportunity is to be the team that measures honestly. Several ideas have not been tried in the literature: building test tasks from real project history, routing between harness variants per model and task type, statistically valid learning on live use, unforgeable tool records, regression checks on what currently works, and treating cost per solved task as a primary goal.

# 5. Where we stand

Argus launches on **25 December 2026** as a strong hand-built harness (Type 0). Several Type 0.5 foundations are already in place:

- **Proof of work.** Every tool call is recorded with what it ran on, how it ended and how long it took. Claims in a reply ("I ran the tests") are checked against that record, and unproven claims are flagged.
- **Recovery from cut-off replies.** A reply that hits the model's output limit is continued automatically.
- **Live evaluation suites** for coding, debugging, web and screen tasks, including held-out cases.
- **Multi-model routing** across many providers.

**In progress now:** a commit-replay task factory. It takes each past fix in the repository, rolls the code back to before the fix while keeping the fix's tests, and turns that into a graded task: the task is solved when those tests pass. This gives us a large, private, recent supply of realistic tasks that no model could have seen in training.

**Still to build for Type 0.5:**

- a versioned settings file holding every tunable harness setting,
- run traces stored with the settings version that produced them,
- an environment and toolchain snapshot given to the model before its first step,
- a scorecard that reports success rate, noise band and cost per solved task for each model.

# 6. How we will get there

| When | Target | Work |
|---|---|---|
| Before launch (25 Dec 2026) | Type 0.5 | Task factory and first 50 tasks; versioned settings; traces tagged by version; environment snapshot; scorecard. |
| Weeks 1–4 after launch | Type 1 proof | Experiments A and B below, with rules fixed in advance. |
| Months 2–4 | Type 2 | Routing between model-and-settings pairs; learning on live use; automatic tuning of newly added models. |
| Months 4–12 | Type 3 | Self-written verifiers and tools, gated by regression checks. |
| Year 2 onward | Type 4 | Distilling verified experience into per-model adapters. |

# 7. How we will prove it

## Measurement rules for every experiment

- **Measure noise first:** run the unchanged baseline at least three times per model.
- **Three splits:** training data, a validation set that accepts or rejects changes, and a locked test set that nothing tunes on and that is scored once per claim.
- **Paired comparisons** on identical tasks, with replay and identical seeds wherever possible.
- **Report** every gain with a 95% confidence interval beside the baseline-versus-baseline difference, per model, with time and cost per solved task.
- **Confirm winners on fresh runs**, so picking the best of many attempts doesn't inflate results.
- **Offline evaluation only**, so nothing can look up the answer.
- **Enough tasks:** detecting a 5-point gain takes roughly 300 to 440 paired tasks (or about 200 tasks run three times). Smaller sets can only see much larger effects.

## Experiment A: the union ceiling

*Question: how much higher is the ceiling of several models working together than the best single model?*

We run three or four routed models on the same replay tasks, three times each, with the harness unchanged, and compare the best single model's success rate with the share of tasks solved by any of them.

- **Win:** the combined ceiling beats the best single model by more than twice the noise band, with a confidence interval above zero. That gap is headroom no single-model harness can reach, and it becomes the target for routing.
- **Kill:** the gap sits inside the noise. Routing then matters for cost, not capability.

## Experiment B: self-tuning

*Question: can an automated loop improve Argus for a given model, measurably and honestly?*

One fixed model, about 250 replay tasks across the three splits. Only code-level settings are tuned: tool descriptions, loop guards, budgets, memory policy. Each candidate makes one change with a stated hypothesis and must pass a regression check on tasks that currently succeed. Ten rounds.

- **Win (any one):** a locked-test gain above the noise band with a confidence interval above zero; or the same success rate at 15% lower cost per solved task; or a fixed model-specific failure worth 5 points or more on that model. Then repeat on a second model and an independent public benchmark.
- **Kill:** no locked-test effect after ten rounds. We keep the measurement infrastructure, the task factory and the routing, and drop the automated tuner.

# 8. Risks and how we handle them

| Risk | Mitigation |
|---|---|
| Gains turn out to be noise | Noise measured first; locked test set; confidence intervals; kill rules written in advance. |
| The loop learns to cheat | Host-signed tool records; scorer outside the editable surface; rotating hidden tests; red-team loop. |
| An improvement for one model hurts another | Settings layered per model on a shared base; every change tested on every routed model before it spreads. |
| Changes break what already works | Regression replay of currently passing tasks before any change ships. |
| Costs run away | Cost per solved task is a primary metric; cheap models screen candidates before expensive ones run. |
| User data leaks into learning | Personal data and secrets scrubbed from traces before any learning step; task material drawn from project history, not private conversations. |

# 9. What happens next

1. Finish the task factory and publish the first validated tasks.
2. Complete the remaining Type 0.5 foundations before launch.
3. Run Experiment A in the first weeks after launch and share the result, whatever it is.
4. Run Experiment B, then decide on Type 2 based on the evidence.

Every experiment, success or failure, is recorded in a running log with its numbers, its error bars and the version it ran on. We will claim only what the locked tests support.
