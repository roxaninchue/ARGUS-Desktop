# Push B (Full access floor) — work in progress, NOT gated green

Branch `floor-b-wip`, based on main f6c11f60. Rebuilt from scratch on 2026-12-14 because the earlier
Push B diff only lived in another session. Do not merge until gate and a fresh review are both green.

## State at handoff (2026-12-14 07:05 CAT)
Gate (gofmt, vet, go test root + ./internal/tools/..., all ci/*.test.js, built with `-tags webkit2_41`):
- gofmt: RED — `floor_agents_test.go` and `internal/tools/tools.go` need `gofmt -w`.
- vet: clean.
- internal/tools: ok (88 tests).
- root: 832 tests; 3 of 4 shards pass. FAIL `TestFloorAgentLegacyToolUsesRunContext`: panic "assignment to entry in nil map"
  at bgagents.go:334 in `agentEnv` — the test's fake App/agent lacks a map that agentEnv writes; initialise it in the test
  (or make agentEnv nil-safe).
- ci/*.test.js: not finished in the last run (timed out); rerun.
- Frontend (spec item 6) NOT done yet; no `ci/floorexpiry_agents.test.js` yet.

## What is in this branch
- `internal/tools/guard_expand.go` (new): `runsOf(cmd)` — a small shell lexer/expander that turns a command into what
  actually runs before the floor checks it: unwraps sh/bash -c (option values like `-euo pipefail`, `-O x`, `+o` consumed),
  env, sudo -E, time, nohup, exec, command, xargs, strace, parallel, nice, ionice, timeout, stdbuf; keeps heredoc bodies
  when the heredoc feeds an interpreter directly or through a pipe; reads run_code argument lists
  (`subprocess.run(['git','push'])`, `execFileSync('git',['push'])`) as commands; drops commit messages
  (`git commit -m ...`) and quoted text given to non-executing commands, and `command -v` / `which` / `type`.
- `internal/tools/guard.go`: FloorReason/risky read `runsOf(cmd)`; tests in `guard_runs_test.go`
  (TestFloorReadsWhatRuns, TestFloorGitClean, TestFloorIgnoresText, TestRunsOf).
- `pure_tools.go`: `pureFloor` / `pureFloorWhy` / `pureFloorAsk` — card "Run a risky command?", no Always allow, waits
  `floorWait` then counts as no and emits `confirm_expired`; a no is held for the rest of the turn. Applied to run_shell,
  git, run_code; `withFloor(ctx, why)` marks agent/bot asks so Full access never auto-approves them.
- `pure_jobs.go`: job_input to a running shell goes through the floor. `pure_programs.go`, `pure_stage5.go`: model programs.
- `pure_browser.go`, `pure_browser_api.go`: submit/buy/post clicks ask in Full access.
- `modes.go`: legacy gate asks on `risky || FloorReason` and on delete titles without the word "risky".
- `bgagents.go`, `bots_run.go`, `bots_app.go`: agent and bot askers always ask on floor cards; legacy agentGate waits on
  the run's context so Stop ends the wait.
- `connectors.go`, `term_tools.go`, `internal/tools/{files,more,organize,riskrules,shell,tools}.go`: plumbing.
- Tests: `floor_runner_test.go`, `floor_agents_test.go`.

## How to continue
1. `gofmt -w floor_agents_test.go internal/tools/tools.go`.
2. Fix the `agentEnv` nil-map panic in TestFloorAgentLegacyToolUsesRunContext.
3. Frontend: route `confirm_expired` / `confirm_gone` in agents.js, bots.js, specialists.js, app.js so floor cards fold;
   bot cards fold on Stop; agent floor cards show the FloorReason text. Add `ci/floorexpiry_agents.test.js`.
4. CHANGELOG entry.
5. Re-run the full gate (node stage may need splitting into thirds to fit time limits).
6. Fresh adversarial review. Re-check every blocker from the last round: run_code arg lists, heredoc into an interpreter,
   `bash -euo pipefail -c`, plus negatives `command -v rm` and `git commit -m 'Fix git push docs'`. Also the earlier
   should-fixes (job_input, held no, pureBrowserAsk, git -C path) and nits (Stop releases legacy agent cards, bot cards
   fold on Stop, strace/parallel, card says why).
7. Push to main only when gate and review are both green, then delete this file.
