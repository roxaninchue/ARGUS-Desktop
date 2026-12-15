# The perfect harness, backcast to today

## The end state: Type Ω

**An intent-to-verified-outcome compiler.** The user describes what they want. Any model, whether frontier, local or released tomorrow, plugs in as an interchangeable engine. The harness holds the lasting intelligence:

- **Memory:** everything every run has learned.
- **Verification:** proof the result is right before the user sees it.
- **Strategy:** how to break work down, route it and recover.
- **The flywheel:** verified experience distilled back into each model.

Models become commodities. The harness is the asset that compounds. Seen from the far end, Type Ω is **a society of models with shared memory and adversarial verification, whose collective ceiling rises with every model added and every verified run.**

One truth shapes the whole map: a harness on its own cannot grow a model forever. It reaches the model's latent ceiling (roughly its pass@k). Exponential growth only happens when verified experience flows back into the models, and when many models are combined. See `harness-walls.md`.

## The levels, top down

### Type 4: Self-compounding
Verified traces are distilled into per-model adapters or weights. A better model makes better traces, which make a better model. This is the only stage that lifts a model's ceiling instead of reaching it.
- **Crossed when:** a model's pass@k, not only its pass@1, rises on a locked test after training on harness data.

### Type 3: Self-extending
The harness writes its own tools, verifiers and sub-agents. It writes tests before code. It generates its own fresh tasks (commit replay, adversarial cases, synthetic repos). It closes most of the gap between pass@1 and pass@k by drawing out what models can already do.
- **Crossed when:** tools and verifiers it wrote itself pass the regression canary and win on the locked test with no human edit.

### Type 2: Self-routing and online
The harness is the router. It keeps a Pareto frontier over (model × harness variant × task type) and sends each request to the champion for its kind. It learns from live use with bandits and always-valid statistics. A new model is tuned automatically within hours. It is optimal on cost per solved task.
- **Crossed when:** live routing beats the best single fixed configuration on success and on cost, with a confidence interval, for 30 days.

### Type 1: Self-tuning per model
An offline loop evolves code-level settings for each model: tool descriptions, guards, budgets, memory policy, truncation handling. It is gated by a locked test, aware of rerun noise, and protected by host-signed tool receipts.
- **Crossed when:** one model gains on the locked test by more than twice the rerun noise band, and the loop repeats the result on a second model.

### Type 0.5: Instrumented
Every run is recorded and replayable:
- raw traces tagged with the harness weights version
- host-signed tool receipts
- a commit-replay task factory
- a scorecard that measures rerun noise per model

Nothing improves yet, but everything can be measured.
- **Crossed when:** "did this change help, on which model, at what cost?" has an answer with a number and an error bar.

### Type 0: Argus today  ← **We are here (2026-12-15)**
A strong hand-built harness. One configuration for every model. People read the traces. It does not learn from use.

## Why the order is forced

- No self-tuning (1) without measurement (0.5).
- No routing (2) without per-model tuning to route between (1).
- No trusting self-written tools (3) without the online guards and canaries of (2).
- No training on our own outputs (4) without verification we trust (3). Otherwise the flywheel compounds errors exponentially too.

## The climb

| Window | Target | Work |
|---|---|---|
| Before launch (2026-12-25) | Type 0.5 | `weights.json` for tunable harness settings; traces persisted with the weights version; signed tool receipts; first 50 commit-replay tasks; scorecard under `ci/`. Cheap proven wins: environment snapshot before the first turn, continuation of truncated replies. |
| Weeks 1–4 after launch | Type 1 proof | The experiments in `harness-proof-plan.md`, with kill rules fixed in advance. |
| Months 2–4 | Type 2 | Router frontier, online learning, automatic onboarding of new models. |
| Months 4–12 | Type 3 | Self-written verifier and tool layer. |
| Year 2+ | Type 4 | The weights flywheel. |
