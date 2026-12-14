# Push B (Full access floor) — work in progress, NOT gated green

Branch `floor-b-wip`, based on main f6c11f60. Rebuilt from scratch on 2026-12-14 because the earlier
Push B diff only lived in another session. Do not merge until gate and a fresh review are both green.

## State at handoff (2026-12-14 ~07:50 CAT, Hark session; previous state 07:05 is superseded)
Steps 1–6 of "How to continue" are done on this branch (commits aa28b11e … 62c784ed, one per item).
Gate as run in an arm64 Linux sandbox with no gcc/cgo (Go 1.27.5, node 22, jsdom):
- version: wails.json = VERSION = 0.33.2.
- gofmt: clean (was red: floor_agents_test.go, internal/tools/tools.go).
- vet: clean, `go vet ./...` with CGO_ENABLED=0.
- go test, every package except root: all ok (internal/tools included).
- root package: 829/829 pass, run as 8 shards of the compiled test binary. NOT the CI build: built CGO_ENABLED=0
  without `-tags webkit2_41`, and with golang.design/x/hotkey replaced by a local stub via a scratch `-modfile`
  (the real one needs cgo). So the webkit/cgo-only files and their tests were not built or run here; CI (or a
  machine with WebKitGTK) must run `ci/run-tests.sh` before main.
- ci/*.test.js: 68/68 pass under run-tests.sh's rule (run in chunks).
Fixed this round: agentEnv creates `a.envs` when nil (the nil-map panic); TestPureBrowserClickApproval expected
Full access to click "Place order" with no card, which Push B deliberately changed (now: one card, a yes clicks);
frontend item 6; CHANGELOG entry.
Review fixes this round: (1) an agent's or bot's floor card that nobody answered was reported to the model as "the
user declined" — withFloor now carries an expired flag (floorMark) set by askAgentWithin/botAskWithin, so the
result says nobody answered; (2) in Ask/Auto (an Always allow rule skipped the first card) an agent's/bot's floor
card had no reason line and no limit — agentGateCtx/botGate now use askWithin(floor, floorWait) whenever the ctx
carries withFloor; (3) frontend: a card that fell back to the main chat (no agent card / specialist row) still folds.
Review: every case in step 6 re-checked against FloorReason/runsOf (run_code arg lists, heredoc into an
interpreter, `bash -euo pipefail -c`, `command -v rm`, `git commit -m 'Fix git push docs'`, git -C path, strace,
parallel, xargs, su/doas/script/watch/flock, eval, `$G push`, quoting tricks) — all correct, plus job_input, held
no, pureBrowserAsk, Stop releasing legacy agent cards and bot cards folding (tests pass).
Known limits, not fixed (judgment calls for the owner): `bash -c "$(echo git push)"` (a script built by command
substitution) isn't read — runsOf can't evaluate it; `find . -name '*.tmp' -delete` is on the floor (conservative:
it deletes in the working folder).
Remaining before main: CI run with `-tags webkit2_41` + cgo (ci/run-tests.sh), a fresh independent review, and the
owner's approval. Then delete this file.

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
