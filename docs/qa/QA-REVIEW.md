# QA review (strict), started 2026-12-10

Impartial review of ARGUS Desktop against main at `5e3a0ff4`. Look, feel, responsiveness, timing and code.
main is not touched; fixes live on `argus/qa-review`, one commit per fix. Each finding: severity, where, what's wrong,
status (open / fixed on branch `<sha>` / fixed on main).

Severity: **S1** broken or data-losing, **S2** clearly wrong or visibly off, **S3** polish.

## Findings

| # | Sev | Area | Finding | Status |
|---|-----|------|---------|--------|
| 1 | S2 | CI / code | `gofmt -l` flags `handoff_cli_test.go` (one-line func literal) and `pure_heldout_test.go` (comment column). `ci/run-tests.sh` fails its gofmt gate on main before any test runs. | fixed on branch |
| 2 | S2 | Timing / tools | `run_code` with Go on a cold build cache takes >15 s to compile, so the 15 s foreground wait expires and the user gets "Job 1 started … No output yet" for a hello-world. `TestPureRunCode` fails on any fresh machine for the same reason (fails here, `pure_stage5_test.go:340`). Compile time shouldn't count against the run wait: build first (`go build` with its own budget), then run with the 15 s wait. | open |
| 3 | info | Build | `go vet -tags webkit2_41 .` clean; `go build -tags desktop,production,webkit2_41` OK on linux/arm64 (40.7 MB binary). All 37 `internal/` packages pass. | — |
| 4 | S3 | Look | Two new square corners broke the "rounded everything" rule (`ci/nosquare.test.js` red on main, not in the known-failures list): `.mpmenu .mprow.add` (model picker "add" row) and the float-panel resize grip `.pg-edge::after`. | fixed on branch |
| 5 | S2 | CI | 24 node checks fail on main and are waved through by a "known failures" allow-list in `ci/run-tests.sh` (design 7 vs 6 allowed, whathappened 9, specs 3, reveal 2, postkit crash, avatar 2). An allow-list of red tests hides new breakage inside an already-red file. Each must be fixed or deleted with a reason; design.test.js already exceeds its allowance. | open |
| 6 | S2 | CI | `ci/writing.test.js` is flaky: crashed once (`Cannot read properties of null (reading 'click')`), 17/17 on rerun. Timing-dependent test. | open |
