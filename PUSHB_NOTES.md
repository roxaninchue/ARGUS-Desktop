# Push B (Full access floor) — work in progress, NOT merged

Branch `floor-b-wip`, based on main f6c11f60. Rebuilt from scratch on 2026-12-14 because the earlier
Push B diff only lived in another checkout. Do not merge until gate and a fresh review are both green.

## State (2026-12-14 ~13:30 CAT): review findings B1–B5 + should-fixes fixed, test-first
Every fix: failing test committed first and run on the unfixed code, then the fix, then the passing run (evidence with
the failing/passing output: /workspace/work/pushb_fix_evidence.md in the Hark sandbox, not in the repo).
- B1 regression vs main — tests 9825497, fix 0e8c36b. runsOf appends the raw text whenever it stops reading
  (256 KiB cut, nesting past expandDepth, 32 wrappers), so FloorReason, risky and riskyExtra's publish see at least
  what main saw. xargs <shell> (incl. `-I{} sh -c '{}'`) is an interpreter for pipedToInterp; `echo … > f; sh f`
  (also `. f`, `source f`, `./f`, `python f`) reads what was written as commands; `{}` inside a word is a letter;
  an unquoted `sh -c git push` also reads the joined words. Parity: guard_parity_test.go holds every review probe main
  floored (204 + 11 long/deep) and the 30 it marked risky; all pass, minus the listed deliberate drops (parityDrops).
- B5 browser_api writes — test da1de09, fix b05b92b. Full access POST/PUT/PATCH/DELETE go through pureFloorWhy (the
  click path's card: no Always allow, floorWait, held no) with browserAPIFloor's reason; GET/HEAD unchanged.
- B2 control structures — test 46863ba, fix fc4ff07. then/else/elif/do/!/if/while/until stripped before the command
  name (unwrap, removesIn, movesOrEmptiesIn). Side fix: a redirect to /dev/null, /dev/std*, NUL, >&N empties nothing.
- B3 find -exec/-execdir/-ok/-okdir — test 0e08159, fix 4e650e2 (findExecs: words up to ; \; ';' +).
- B4 run_code deletes with alias-resolved imports — tests 45d06d8, fix 57790e4. internal/tools/guard_code.go:
  per-language import resolvers (Python, Node, Go, Rust use) → module.func, calls read with strings/comments blanked;
  exact call names for Deno, Ruby FileUtils/File/Dir, .NET, PowerShell, Perl/PHP. FloorReasonCode for run_code (pure
  runner, legacy runCode, legacy gate's code titles).
- Should-fixes + false positives — tests 0135e24, fix c0107c0: git globals on lexed words, git aliases (-c alias.x,
  git config alias.x, ! aliases), git reset --hard / checkout -- . / restore / stash drop|clear / branch -D,
  truncate -s 0 / : > f / > f / cp /dev/null f / mv f /dev/null, rsync --delete* / --remove-source-files,
  gh repo|release|gist delete, gh api non-GET (or with fields), gh pr comment|merge|review, gh issue comment,
  git send-email, curl -X DELETE / -F / -T, ssh host <cmd>, cargo +toolchain publish, helm/crane/oras push; shell
  code patterns read on runsOf + masked text + interpreter code (readCmd); dry runs aren't publishes; git log
  -S/-G/--author values dropped; print/log/raise call arguments aren't commands (risky still reads them, runsOfAll).
  False positives are their own group: guard_falsepos_test.go (TestFloorFalsePositives).
Trade-offs (blocker wins):
- Past runsOf's limits the raw text is read again, so a >256 KiB or >6-deep command that merely mentions
  "git push" asks (as on main).
- run_code keeps main's raw-text read: print('git push') or raise ValueError('npm publish failed') in run_code asks
  (main asked); console.log('npm publish') and s = 'Remember to npm publish' don't (main didn't floor them either).
- Dry runs are off the floor but still risky in Auto (as on main). `for d in …; do rm -rf $d; done` asks (variable
  target). parityDrops (on the floor on main, off now, by design): commit messages via heredoc, echo 'git push' >
  notes.md, comments, grep/rg/echo of code words, git log -S, the four dry runs, console.log/s = '…' in run_code.
Accepted limits / not done: hand_to_cli isn't floored (its CLI runs outside the floor's view); git aliases from the
user's real ~/.gitconfig aren't known; kubectl delete, terraform destroy, aws s3 rm/rb, gsutil rm, rclone
delete/purge, DROP TABLE via sqlite3/psql/mysql, sed -i, tar --remove-files, zip -m, git rm, `node -e
"fs.promises.rm('x')"` (Node's predefined fs global without require), hub release create, skopeo copy, make deploy /
npm run deploy are not on the floor (main didn't floor them either; not in the should-fix list). Nits not done:
browserFloorWords additions; main's agentQuestion not folding on Stop.
- Gate fix (test-only, c851af4): TestSpecialistGuardStops (internal/agents) read the results slice without the lock
  OnResult writes it under; the first gate run this round failed on it with DATA RACE, and it reproduces on origin/main
  4102c27 (-race -count=200). Read under f.mu now; -count=200 clean. Worth taking to main on its own.
Gate on c851af4 (same arm64 Debian 13 rootless sysroot, Go 1.27.5, no display, CI's commands): gofmt clean;
go vet -tags webkit2_41 ./... exit 0; go test -race -tags webkit2_41 -count=1 ./... exit 0, 47/47 packages ok, no
DATA RACE. jsdom: agents 12/12, questions 24/24, floorexpiry 10/10, floorexpiry_agents 30/30, specs 51/51,
botchat 27/27, approvals all pass.

## Earlier state (2026-12-14 ~10:00 CAT; supersedes the 09:35 state)
Steps 1–6 done (aa28b11e … 380d8bff), plus 394a0212 (emitHook race fix) and 618d1baa (test race fix below). Gate run
in an arm64 Debian 13 sandbox with a rootless sysroot (gcc-14, libgtk-3-dev, libwebkit2gtk-4.1-dev, libx11-dev,
Go 1.27.5; real golang.design/x/hotkey, no stubs), same commands as CI's Linux step, no display:
- gofmt clean; `go vet -tags webkit2_41 ./...` clean.
- `go test -race -tags webkit2_41 -count=1 ./...` (CI's build.yml step): exit 0, all 47 packages ok, no DATA RACE.
  Root 810 top-level tests pass / 0 fail / 24 skip (Chromium, bwrap sandboxes, Alpine rootfs, no display — as on
  CI); internal packages 675 pass / 0 fail / 5 skip. A second -race run of the root package: same, 810/0/24, clean.
- Fixed (618d1baa, test only): TestJobEndNotReportedWhenStoppedOrSeen. jobReports' cleanup restored
  tools.OnJobDone (and the test set it to nil mid-test) while a job's end goroutine (internal/tools/jobs_pure.go:193)
  could still be reading it. The test now installs one hook up front (held back via a flag instead of nil) and
  waits for each job's hook call before moving on / returning. 5/5 under -race -count=5. The race was also on main
  f6c11f60, so this commit is worth taking to main on its own.
- Push B-caused race found and fixed earlier (394a0212): App.emit calls emitHook; recoverInterrupted's delayed toast
  goroutine (TestInterruptedTurnIsPickedUp) fired into recordFloor's hook during TestFloorRunnerJobInput. emitHook is
  read via loadEmitHook and swapped via setEmitHook (sessions.go, bgagents.go, bots_app.go, floor_runner_test.go,
  perf0390_test.go).
- Flaky, pre-existing, not seen in either run today (seen once each before, also on main):
  TestDeskOldStepsOnlyLookOnBigChanges / TestDeskCloudStopForgetsAndEndsRun race between freshKeychain's cleanup
  (testenv_test.go:89) and mindAfterTurn's background extract goroutine reading keystore.Keychain
  (mind_app.go:199 → llmQuick → internal/keystore/keystore.go:148). That goroutine is untracked and can outlive the
  test that ran the turn, so the reader may come from an earlier test; there is no small fix inside the two named
  tests. A real fix is either a WaitGroup on the extract goroutine that testApp's cleanup waits on, or turning
  learning off (prefs.Learn.Off) in tests that don't exercise memory. Left as is.
- With a display (Xvfb; CI has none, so CI skips these): TestNativeWebKitLinux and TestBrowserProfilesIsolateLive
  pass their checks but fail -race in cleanup (blankWait / deskTest globals restored while WebKit callback
  goroutines — reviveBlank, emitState — still run); TestOpenInProfileChoosesTheTab fails after them
  (browser_profiles_test.go:362, state left by the live tests). All identical on main; none touch Push B files.
  Not re-run this round.
- Sandbox-only adjustments (not code, CI unaffected): -race cgo binaries linked with -no-pie (Debian's default PIE
  puts arm64 TSan shadow past the 48-bit VA limit); tests run with the sysroot overlaid on /usr (WebKit spawns its
  helper processes by fixed path) and NO_PROXY=127.0.0.1,localhost (the sandbox egress proxy caught httptest URLs).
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

Rebased onto main 4102c27 (2026-12-14 ~11:30 CAT; old tip kept as backup/floor-b-wip-pre-rebase). Conflicts:
bgagents.go App.emit (kept main's privacy.Event, read through loadEmitHook), frontend/dist/agents.js (Push B's
askCard/foldAsk/gone kept, main's question() comment kept), CHANGELOG.md (both entries). Floor cards and the new
ask_user question cards stay on separate paths: askAgentWithin/botAskWithin for approvals, agentQuestion/ParseAsk
for questions; questions never go through the floor. ask_user_test.go now sets the hook via setEmitHook.
Gate re-run on the rebased branch (fbc5ea8), same arm64 Debian 13 rootless sysroot setup, Go 1.27.5, no display:
gofmt clean; go vet -tags webkit2_41 ./... exit 0; go test -race -tags webkit2_41 -count=1 ./... exit 0, 47/47
packages ok, no DATA RACE. jsdom: agents, questions, floorexpiry, floorexpiry_agents, specs, botchat, approvals all pass.

Independent review (2026-12-14 ~12:10 CAT, fresh context, probes in a copy): NOT ready. Askers, expiry, Stop, held no,
card folding and separation from ask_user question cards all correct. Findings:
- B1 regression vs main: publishes is matched only on runsOf output, so a depth-limit (7x eval / 7 nested bash -c),
  the 256 KiB cut, `echo git push | xargs -I{} sh -c '{}'` and `echo git push > x.sh; sh x.sh` all miss (main caught
  them). Fix: on truncation/depth limit fall back to the raw text; treat xargs <shell> as an interpreter.
- B2 control structures: `then rm`, `else rm`, `do rm` (if/for/while/until/select) are read with the keyword as the
  command name, so rm is never seen. Strip then/else/elif/do/!/time before the command name.
- B3 `find -exec|-execdir|-ok|-okdir rm` not unwrapped (only -delete is floored).
- B4 run_code deletes missed: os.RemoveAll, fs.rmSync, rmtree via from-import/alias/__import__, Deno.removeSync,
  FileUtils.rm_rf, Directory.Delete, fs::remove_dir_all.
- B5 browser_api POST/PUT/PATCH/DELETE run with no card in Full access (pure_browser_api.go:405).
- Should-fix: git -c "a b" quoted values; git aliases (-c alias.x=push, config alias); same-class gaps (git reset
  --hard, checkout -- ., branch -D, truncate/: >, rsync --delete, gh repo/release delete, gh api -X, curl -X DELETE /
  uploads, ssh host rm); false positives (grep for 'shutil.rmtree', git log -S 'npm publish', run_code strings,
  --dry-run).
- Nits: browserFloorWords coverage; hand_to_cli unfloored (note as limit); main's agentQuestion doesn't fold on Stop.
Probe tables: /workspace/work/pushb_review_probes (Hark sandbox, not in repo).

Remaining before main: a fresh re-review of the fixes (see State above); the owner's approval. Then delete this file. Optional: the keychain-cleanup flake above.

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
