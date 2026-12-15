# Argus research: the self-improving harness

This folder is the map and the checkpoint for one question: how far can the Argus harness go, and how do we get there with proof rather than hope.

## The method

1. **Picture the end state.** The best outcome we can imagine, with no limits but real ones.
2. **Decompile it.** Work down level by level until we reach where Argus stands today.
3. **Build back up.** Climb the same levels in order, each with a test that says we crossed it.

## Files

| File | What it holds |
|---|---|
| `harness-roadmap.md` | The levels from Type 0 (today) to Type Ω, what crosses each one, and where we stand now. |
| `harness-walls.md` | The five limits every level runs into, which ones are real laws and which can be broken. |
| `harness-literature.md` | What published self-improving harness work did, what broke, why, and what to take from it. |
| `harness-proof-plan.md` | The experiments that decide whether this works: decision rules fixed before any run. |
| `LOG.md` | The checkpoint log: what went well, what went wrong, what we learned. Newest first. |

## How to continue this work

- **Every experiment gets its rule before it runs.** Write the win condition and the kill condition in `harness-proof-plan.md` first. A rule changed after seeing results doesn't count.
- **Every result goes in `LOG.md`,** good or bad, with its numbers, its error bars and the commit it ran on. A failure written down is worth more than a success remembered.
- **Move the "We are here" marker** in `harness-roadmap.md` only when a level's crossing test passes.
- **No claim without a held-out number.** "Better than other harnesses" needs a locked test set, reruns and a confidence interval. See the measurement rules in `harness-proof-plan.md`.
- The repo rules hold here too: no personal, company or product names; one change per commit; update the CHANGELOG under Unreleased.
