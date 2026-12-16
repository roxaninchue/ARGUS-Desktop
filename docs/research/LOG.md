# Checkpoint log

Newest first. One entry per session, experiment or decision. Write what went well, what went wrong and what we learned, with numbers, error bars and the commit it ran on. Failures stay in.

Template:

```
## YYYY-MM-DD: title
- Level: Type N
- Commit:
- What we did:
- What went well:
- What went wrong:
- Numbers (with intervals and noise band):
- Decision / next step:
```

---

## 2026-12-16: Locked test split
- **Level:** Type 0.5, measurement.
- **What we did:** `replaytasks split` and `eval/replay/splits.json`. 332 tasks: 17 outsized (fix over 2000 lines, about the top 5%) kept out; 315 split 157 train, 62 validation, 96 locked test, stratified by package (root/internal) and base result (build_fail/test_fail), dealt by sha256 of a salt plus the task id (salt `argus-split-v1`).
- **Why these numbers:** the plan needs the locked set scored once per claim. With 96 tasks and 3 runs, only gains of roughly 10 points or more will show; Experiment A can use all 315 non-outsized tasks, since it tunes nothing.
- **What went well:** deterministic, tested, and the rule lives in code.
- **Next step:** the runner. It needs model access through the gateway and a headless one-task mode.

## 2026-12-16: Scorecard
- **Level:** Type 0.5, measurement.
- **What we did:** `cmd/scorecard` scores results files. Per group (model, weights, or both): pass rate with a 95% task-bootstrap interval, any-run rate, noise band, cost/tokens/seconds per solved task. Union ceiling for Experiment A, compared against the best model's any-run rate so extra attempts don't count as routing headroom. Paired comparison for Experiment B. Fixed bootstrap seed (10,000 resamples).
- **Decision:** the noise band is the larger of half the flip share and the mean run-to-run difference, so a claim has to clear the stricter of the two. Experiment A's win needs the gap above twice that band with the interval above zero, as the plan says.
- **What went well:** tested on synthetic results with known answers; no model calls.
- **Not done:** the runner that produces results. It needs model access (gateway keys) and a headless way to run one task: export the base tree, let the harness work offline, run the grader.
- **Next step:** split a locked test set off the 332 tasks, then the runner.

## 2026-12-16: Environment snapshot before the first step
- **Level:** Type 0.5, one of the cheap proven wins in the roadmap.
- **What we did:** before a turn's first step, the chat's own shell reports installed toolchains (Go, Python, Node, git with versions) and the git state of the folder (branch, commit, uncommitted file count). One sentence of facts joins the system line. Once per turn; cached 10 minutes per chat and folder; dropped if it takes over 4 seconds; skipped when the turn has no shell.
- **What went well:** runs through the same shell as the model's commands, so it describes the right machine and folder. The short root suite shows only the two known browser failures.
- **What is not known yet:** whether it saves steps or raises pass rate. That is a measured claim for the scorecard, not assumed here.
- **Next step:** the scorecard, then the locked split.

## 2026-12-16: Traces kept with their weights ID
- **Level:** Type 0.5 groundwork.
- **What we did:** each turn's trace now carries the weights ID and end time and is appended to `traces/turns.jsonl` in the app folder (one JSON line per turn, rotated at 20 MB). Private chats keep none. The trace holds models, tools, timings, token counts and errors, not the chat's words.
- **What went well:** small change in one place (`emitTrace`); the new test and the weights wiring test pass.
- **What went wrong:** the sandbox restarted again and lost the toolchain; `setup.sh` outside the repo now rebuilds it in one step. The same two browser tests fail here before and after, as in the last entry.
- **Next step:** environment snapshot before the first turn.

## 2026-12-16: Names out of the changelog
- **Commit:** this one. Docs only.
- **What we did:** took the remaining personal and company names out of `CHANGELOG.md` (16 mentions across 13 old entries): a person's name in two quoted user lines, the maker's name, and the maker's site address, now written as "the downloads site" or "the site". Meaning of each entry kept.
- **What is left:** the maker's name and site address are still in code (`internal/brand`, the updater, the persona and postkit fetches, the manual page) and in about 14 other docs. They are live addresses and shipped text, so changing them changes behaviour; not done without a decision.
- **Next step:** tag run traces with the weights ID.

## 2026-12-16: One weights file for the harness's numbers
- **Level:** Type 0 → 0.5 groundwork.
- **Commit:** 7e4fe22 (`internal/weights`, `weights.json`), cc19d40 (loop guard and tool loop read it).
- **What we did:** gathered 14 tunable numbers (8 loop-guard thresholds, 6 tool-loop budgets) into one embedded `weights.json` with a hand-bumped version. `ID()` gives `v1-` plus a hash of the values, so two files with the same values share an ID and any change makes a new one. A file with an unknown or missing field, or a value out of range, is refused. The harness now reads these values instead of its own constants.
- **What went well:** same values as before, so no behaviour change; the root package builds and the new wiring test passes.
- **What went wrong:** the machine restarted and lost the toolchain, reinstalled. In the short root-package run, TestNativeWebKitLinux and TestSettleSpeedLive fail, and fail the same way on the commit before this change: an environment gap here, not this change.
- **Numbers:** 14 settings, 1 version. No model runs.
- **Decision / next step:** prompt wording stays out of the file, by the proof plan's rule. Next: tag every run trace with the weights ID.

## 2026-12-16: All 412 candidates judged, 332 tasks in
- **Level:** Type 0 → 0.5 groundwork.
- **Commit:** 770a243, 0db4047, fee60ef, 9827978, d491204 (tasks pushed after each chunk of the resumed run).
- **What we did:** resumed `cmd/replaytasks` over the 348 unjudged candidates in four chunks of about 17 minutes, trimming the build cache after each and pushing the tasks file after each.
- **What went well:** 277 of 348 validated (80%). 332 tasks in all, past Experiment B's 250. Tasks now span 10 Oct to 15 Dec 2026, not one three-day slice.
- **What went wrong:** the redaction list had only the capitalised form of one first name, so 3 tasks went to main (fee60ef) with it in lowercase inside a banned-word list. Pulled in 9827978, the lowercase form added to the outside list, and the 3 re-judged clean. The push step now refuses to commit if any list word appears in a task. fee60ef stays in history; nothing was force-pushed.
- **Numbers:** of 412 candidates: 332 kept (273 build-fail at base, 59 test-fail; 216 root package, 116 internal), 80 skipped (24 test patch names someone, 18 test does not run here, 13 fix does not compile here, 10 tests already pass at base, 7 test skips at fix, 7 test fails at fix, 1 cgo). Changed lines per task (`lines_changed`, all files): median 166, range 1 to 8431. No noise band yet: nothing run against a model.
- **Decision / next step:** factory run done. Before Experiment B, split off a locked test set and drop outsized fixes if they skew the score. Next: the versioned settings file.

## 2026-12-15: Names scrubbed, 55 tasks in
- **Level:** Type 0 → 0.5 groundwork.
- **Commit:** 3246361 (scrub in `cmd/replaytasks`), ebef1ae (21 tasks added to `eval/replay/tasks.jsonl`).
- **What we did:** chose to scrub names in the factory rather than in old commits, so every base and fix SHA stays valid. The module path in a test patch becomes `{{module}}` and is put back from the base's `go.mod` at export; words from the outside `-redact` list are replaced on added lines only. Validation now grades the scrubbed tests at both the fix and the base. Re-judged the 30 uncommitted candidates of the first 64 with `-resume`.
- **What went well:** 21 of 30 validated with scrubbed tests, none naming anyone. 55 tasks in all, past the 50 target before launch.
- **What went wrong:** 7 can't be scrubbed: they are the commits that removed names, so the names are on removed and context lines that must match the base. 3 name-free candidates the first run skipped validate here (different machine and toolchain build), a reminder that validation itself has environment noise.
- **Numbers:** of 30 re-judged: 21 kept (18 build-fail at base, 3 test-fail; 15 root package, 6 internal), 7 `test patch names someone`, 1 test skips at fix (live test), 1 test does not run here. Total committed: 55 (34 + 21). 348 candidates still unjudged. No noise band yet: nothing run against a model.
- **Decision / next step:** tick the factory box. Resume over the other 348 candidates with the same `-redact` list for Experiment B's 250, then the versioned settings file.

## 2026-12-15: The commit-replay factory and its first tasks
- **Level:** Type 0 → 0.5 groundwork.
- **Commit:** 47728f4d (factory), 28652462 (stream results, `-resume`), 2f260ab5 (package by `./dir`), 1070da4a (`eval/replay/tasks.jsonl`).
- **What we did:** built `cmd/replaytasks`. A candidate is a commit that changes non-test Go code and adds or changes Test functions; its task is the parent plus only the commit's test-side changes, graded by `go test -run` on those tests, kept only if they fail (or don't build) at the base and pass at the fix. Ran it over the repo's 885 non-merge commits on Linux arm64 with the GUI toolchain (gtk-3, webkit2gtk-4.1, Chromium, a virtual display, tag `webkit2_41`).
- **What went well:** a high yield: 53 of the first 64 candidates validated (83%), root package included once the GUI headers were in. An exported task fails its grader at the base and passes with the real fix applied. No model calls, no spend.
- **What went wrong:** the first full run filled the disk (about 48 MB of build cache per root-package commit) and lost everything because results were written only at the end; fixed with streaming output and `-resume`, plus trimming the cache. The run was stopped at 64 of 412 candidates to save budget. 19 of the 53 tasks are held back from the repo because their test patch carries a person's name or the module owner's import path, so only 34 are committed. Many prompts are one subject line, thin as issue text.
- **Numbers:** 885 commits scanned; 412 candidates (not candidates: 363 no Go change, 66 no test change, 40 tests only, 2 helper-only test change, 1 root, 1 unparsable test file). Judged 64: 53 validated (37 build-fail at base, 16 test-fail), 11 skipped (5 tests already pass at base, 4 fix doesn't compile here, 1 test skips, 1 test doesn't run on Linux). Committed: 34 name-free (13 root package, 21 internal). Fix size, all 53: median 41 changed Go lines (2 to 784). All from 13 to 15 Dec 2026: one narrow slice of history. No noise band yet: nothing was run against a model.
- **Decision / next step:** resume the run (`-resume`) over the other 348 candidates; at this rate expect about 250 more validated, enough for Experiment B's 250. Decide how to keep name-carrying test patches (scrub the old test comments in the repo, or ship patches by reference). Then Experiment A: pick 3–4 routed models, 3 runs each, offline, on a fixed task list.

## 2026-12-15: The map is drawn
- **Level:** Type 0. Launch is 2026-12-25.
- **What we did:** read six self-improving harness papers in full plus the counter-evidence; drew the levels from Type 0 to Type Ω; named the five walls; wrote the proof plan with rules fixed in advance.
- **What went well:** a clear order of work, and an edge no single-model harness has: Argus routes many models, so the system's ceiling can be the union of theirs.
- **What went wrong:** the first proof plan used 60 tasks, which can only see gains of about 11 points. Replaced by about 250 commit-replay tasks with three runs and a locked test.
- **What we learned:** published gains mostly came from weak seeds or one model's broken pairing; prompt-only edits regress; code-level guards win; evolvers can't predict regressions; reward hacking appears quickly; cost is the most reliable difference.
- **Decision / next step:** reach Type 0.5 before launch; run Experiment A (union ceiling) first after launch, then Experiment B.

## 2026-12-16 — Replay runner

- Added `TestReplayRun` (live tag). Per task: export the base, download its modules before the clock starts, run the harness with web, browser, screen and install tools removed, grade with `replaytasks grade`, append one result line.
- First attempt at grading with `GOPROXY=off` failed every task: old commits need modules the cache does not hold. Modules are now downloaded before each attempt instead.
- Smoke test on one internal-package task: both pinned models fixed it (93 s and 113 s); the unsolved base fails its test as it should.
- Pilot set: first 50 tasks of the train split (33 root, 17 internal), 4 pinned models, 3 runs each. Locked set untouched.
- Gateway note: two of the four models report about 6,000 extra prompt tokens per call from the provider side, so token counts compare within a model, not across models.
