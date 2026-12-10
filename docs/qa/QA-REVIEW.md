# QA review (strict), started 2026-12-10

Impartial review of ARGUS Desktop against main at `5e3a0ff4`. Look, feel, responsiveness, timing and code.
main is not touched; fixes live on `argus/qa-review`, one commit per fix. Each finding: severity, where, what's wrong,
status (open / fixed on branch `<sha>` / fixed on main).

Severity: **S1** broken or data-losing, **S2** clearly wrong or visibly off, **S3** polish.

## Findings

| # | Sev | Area | Finding | Status |
|---|-----|------|---------|--------|
| 1 | S2 | CI / code | `gofmt -l` flags `handoff_cli_test.go` (one-line func literal) and `pure_heldout_test.go` (comment column). `ci/run-tests.sh` fails its gofmt gate on main before any test runs. | fixed on branch |
