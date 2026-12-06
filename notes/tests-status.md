# Where the tests stand (6 Dec 2026, branch `feat/voice-brief`)

Branch is from `main` at `b0ffc5f5` and is not merged. Latest commit before this note: `98aa780a`.

## Passing now

- `go test -tags webkit2_41 ./internal/llm/`: all pass at `98aa780a`.
- Root package, `-run 'Program|Provider'`: all pass.
- Add a program: `TestLocateProgram*` (paths read loosely) and `TestDesktopApp*`, `TestTerminalAppImageIsAProgram`
  (desktop apps read without starting them; bundled CLI or local API). Fake AppImage, nothing opens.

Build env: `PATH=<go>/bin:$PATH GOFLAGS=-mod=mod CGO_ENABLED=1`, tags `webkit2_41`. Run the full suite with
`timeout 600`; the live evals need `ARGUS_LIVE_PROVIDER=nvidia ARGUS_LIVE_MODEL=nvidia/nemotron-3-ultra-550b-a55b`
and `NVIDIA_API_KEY`. The NIM per-minute limit often cuts runs mid-turn: run one eval at a time.

## Live model evals

| Suite | File | Result |
|---|---|---|
| Real tasks (`TestPureReal`) | `pure_real_eval_live_test.go` | 21 of 21 pass |
| Fresh (`TestPureFresh`, 18 cases) | `pure_fresh_eval_live_test.go` | 16 of 17 measured pass |
| Held-out (`TestPureHeldout`, 20 cases) | `pure_heldout_eval_live_test.go` | not run yet |

Fresh details:

- **lic-linux: fail.** Right answer (GPL-2.0 WITH Linux-syscall-note) but 5 calls against a cap of 4, three of them
  `run_shell` where the web tools fit. Open question: tighten the tool choice, or is the cap wrong for this case.
- **sources-differ: not measured.** Cut by the rate limit in both reruns, after 3 and then 4 file calls (cap 3)
  while looking for the wiki. Already over its cap before the limit hit. Needs one clean run, alone.

## Next, in order

1. Rerun `sources-differ` alone; decide on lic-linux.
2. Fresh suite passes in full, then run held-out (`TestPureHeldout`). Held-out is deferred for now by request.
3. Only after both pass: clear the "unproven" flags (`tools-code`, `tools-csv`, `voice-you-plan`).
4. Open: bundled persona `internal/persona/v1.json` is 1.0.2, live is 1.0.7.
5. Merge `feat/voice-brief` to `main` only when asked.

## Known gaps

- An old (type 1) AppImage that can't unpack itself is assumed windowed; choosing ACP or plain command skips the read.
- Outside Linux, the local-API check tries the usual ports and says the server "may be this app".
