# How to continue (state as of 5 Dec 2026)

> Newer: `docs/HANDOFF-2026-12-09.md` (OS shell, v1.0 target, built-in browser). Read that first.

A short handoff for whoever picks Argus Desktop up next. Release notes are in `CHANGELOG.md`; the design of the
"pure" agent loop, tools and harness models is in `docs/PURE-MODELS.md`. Older handoffs: `docs/history/HANDOFF-argus-desktop.md`
(0.20.0) and the `docs/history/PROGRESS-*.md` files.

## Where things stand

- `VERSION` is 0.33.2. Work since then is in CHANGELOG under "Unreleased" entries, newest first.
- The test suite is green with `go test ./...` (see "Running checks"). `TestBotComputerTakeOverHandBack` skips
  without `bwrap`; `testenv_test.go` gives tests an empty key store unless `ARGUS_LIVE_PROVIDER` is set.
- `main` takes commits from two places: release merges from GitHub and work pushed straight to GitLab. Always pull and
  check the head before a change.

## UI performance (6 Dec 2026)

On main: typing lag, splitter drag lag and scroll jitter in long chats are fixed, frontend only. Read
`docs/PERF.md` before adding a page-wide `MutationObserver`, a window-level `wheel`/`scroll` listener or per-key
layout reads. `ci/perf.test.js` enforces the budgets.

## What landed on 5 Dec 2026

| Area | What | Main files |
|---|---|---|
| Web search | race fixed, relevance gate and ranking | `pure_web.go` |
| Long jobs | progress turn budget (stall 15 since 9 Dec, 30 min, 300-step backstop) | `pure_tools.go` (`pureMaxSteps`, `pureTurnMinutes`, `pureStallSteps`) |
| Writes | no file card for files nobody asked for (`fileAsked`) | `pure_writes.go` |
| Auto mode | read-only commands (also inside `sh -c`) and loopback checks run without a card | `pure_tools.go`, `allowrules.go` |
| Stage 9 | `screen_look` / `screen_act` on Linux instances only, menus and dialogs read with points | `pure_screen*.go` |
| Harness models | installed agent CLIs as model providers `cli-<name>`; Argus stays the leader, the CLI only supplies the model with its own tools off | `internal/llm/harness*.go` |
| Discovery | agents found by what they are: npm/Python packages on an ACP library are probed once and cached; ACP registry; Antigravity starts as `agy acp`; model lists read from the agent's `model` config option | `harness_scan.go`, `harness_acp.go` |
| Add a program | Settings › Providers & keys › Add a program: any program, ACP or plain stdin/stdout command, saved to `~/.argus/desktop/harnesses.json` | `programs_app.go`, `internal/llm/harness_user.go`, `frontend/dist/addprov.js` |

## Startup time (5 Dec 2026, on main)

- Measure: `ARGUS_STARTUP_TRACE=<file>` writes stage marks; `ci/startup/measure.sh <bin> <runs> [warm|cold]` and
  `ci/startup/compare.sh <A> <B> <rounds> [stage]` (alternating, use this for decisions; `SEED_HOME=<dir>` for a
  realistic user). Build with `go build -tags desktop,production,webkit2_41`. Needs an X display (Xvfb).
- Rule: anything the first screen doesn't need goes through `a.afterBoot(...)` (startup_defer.go), never a bare
  `go` in startup. Page modules that need the backend for something off-screen wait for `load` + idle.
- Results and the full list of changes: CHANGELOG "faster startup". Left: ~470 ms from exec to the first script is
  GTK, the webview and WebKit's processes (inside Wails); ~1.3 MB of page JS still parses at every launch (lazy-load
  more modules the way `loadXterm` does); the Linux GPU policy is the zero value (OnDemand) and wasn't tested on real
  hardware.

## Measured results (live, NVIDIA NIM, `nvidia/nemotron-3-ultra-550b-a55b`)

- Tool eval `TestPureEval`: 35/39. Fails: voice-you-plan, voice-browser-plan, voice-pick, followup-that.
- Real tasks `TestPureReal` (20 tasks x 3 runs): 11/20 to 53/60.
- Held-out `TestPureHeldout` (20 tasks x 3): 46/60 to 53/60.
- Web `TestPureWeb`: 8/30 to 48/60, about 2.9 calls per task.
- Desktop held-out (`TestPureScreenHeldout`, vision model `nvidia/nemotron-3.5-super-vl-120b-a12b`): 3/18 to 16/18.

Small samples: treat a one-task change as noise until three runs agree.

## Not verified yet

- No harness model has answered end to end: no signed-in Claude Code, Codex or Gemini CLI was available, OpenCode
  hit its free quota, and its ACP `session/new` failed in the sandbox. `agy acp` follows the Antigravity docs and the
  T3 Code source, but has not run against a signed-in Antigravity.
- "Add a program" passes its tests but has not been clicked through in a built app.
- Scan cost on a machine with many global npm packages (probes are cached; first run may be slow).

## Next steps, in order

1. Run a signed-in agent (Antigravity, Claude Code or Codex) as a harness model and fix what breaks; add a live test.
2. Click through Add a program in a real build (Linux, macOS, Windows paths).
3. Eval fails above: fix by tool shape, never by prompt wording for one task.
4. Stage 9 leftovers: file manager right-click menus (0/3), rename and copy (1/3). Consider reading menus by X window
   type (menu, popup, dialog) instead of the 640x520 size cap, then re-measure on 3 runs.
5. Budgets for real-git-who and held-lic-rust; tool-count measurement (31 tools now: is a picker worth it?).
6. Gateway: move from the Cloudflare Free plan to a free Oracle VM when it is ready. Nothing may require a paid plan.

## Running checks

```sh
export PATH=<go>/bin:$PATH GOFLAGS=-mod=mod
go vet ./... && go test ./...
# live evals (need a provider key in the environment)
ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b \
  go test -tags live -run 'TestPureEval$' -v .            # ARGUS_EVAL_ONLY=<categories> to split
ARGUS_EVAL_RUNS=3 go test -tags live -run 'TestPureReal$' .    # build with go test -c first for long runs
go test -tags live -run 'TestPureHeldout$' .
```

Keep each run under 20 minutes (`-test.timeout 18m`) and split categories over runs.

## House rules

- Fixes must be general (tools, results, checks) and checked on held-out tasks for the same ability.
- The loop guard works on code and facts only; it never tells the model what to do, and since 9 Dec 2026 it never
  holds a call.
- Every push gets a CHANGELOG entry and a note in `docs/PURE-MODELS.md`.
- No personal names in commits, code, tests or docs. Commit author: "Argus Dev".
- Never weaken the network/LAN guard; screen tools never touch the user's own screen.
