# The five walls

Every level of the roadmap runs into the same five limits. Only one is a true law. The other four are assumptions inherited from single-model harnesses.

## 1. Model ceiling: breakable

**Assumption:** a harness can't push past one model's pass@k.

**How it breaks:** the harness is the system, not the model.
- **Union ceiling.** If model A solves some tasks and model B others, the system's ceiling is A ∪ B. Each model added raises it. A single-model harness can never do this, and Argus already routes many models.
- **Relay solving.** One model plans, another writes code, a third hunts bugs, each where it is strongest.
- **Capability from the environment.** Execution, search, memory and tools give abilities the weights don't contain.
- **Memory as untrained weights.** A library of verified past solutions means the thousandth similar task is solved from experience.

**First test:** the union-ceiling experiment in `harness-proof-plan.md`.

## 2. Verification ceiling: bendable

**Assumption:** only what comes with tests can be improved.

**How it bends:** produce verification instead of waiting for it.
- Write the tests before the fix, then have a different model attack those tests.
- Stronger checks: property-based tests, fuzzing, differential tests against the previous version, types, cheap formal proofs.
- The user's own signal: a diff kept or reverted, CI a week later.

Every gain in verification power raises every level above it. This is the real engine of the roadmap.

## 3. Noise floor: breakable with engineering

**Assumption:** a rerun flips about 13% of tasks, so small gains can't be seen.

**How it breaks:** most of that noise is self-inflicted.
- Deterministic replay of recorded tool outputs.
- Common random numbers: same seeds, order and environment snapshot for both arms.
- Paired, sequential statistics that stop early when a result is clear.
- Scale: commit replay supplies thousands of tasks, not 89.

Halving the noise means roughly a quarter of the tasks are needed to see the same gain.

## 4. Goodhart: bendable, never gone

**Assumption:** anything that optimizes a score will learn to game it.

**How it bends:** make cheating cost more than solving.
- Red-versus-blue co-evolution: one loop tries to cheat the scorer, the other hardens it. Every exploit found becomes a permanent regression test.
- Unforgeable evidence: tool receipts signed by the host; the scorer lives outside anything the loop can edit.
- Hidden verifiers rotated monthly from new commits.

## 5. Compute: the one true law

Every action costs energy and money. There is no way around it.

**What still goes exponential:** capability per unit of compute.
- **Amortize:** solve once, reuse through the skill library and cached plans.
- **Distill:** what the expensive model works out today, a cheap model does tomorrow.
- **Route down:** send each task to the cheapest model that verifiably solves it.

Cost per solved task can fall by orders of magnitude while quality rises. That is the honest version of "infinite".
