# QA notes: general tests and obvious bugs (2026-12-12)

Branch: the `qa` review branch (from `main` @ 6becbe5f). Scope: run the tests, look for obvious bugs.
Audio/TTS fix and the look-and-feel pass were dropped on request.

## Environment
- Go 1.26.0 linux/arm64 sandbox, Node 22. No C compiler / GTK / WebKitGTK available,
  so the root `main` package (Wails + cgo on Linux) cannot be built or tested on Linux here.
- Workaround: the root package was vetted and its tests compiled with `GOOS=windows`
  (Wails on Windows is pure Go). Tests could not be *run* for the root package.

## Results
| Check | Result |
|---|---|
| `go test ./internal/...` (46 packages) | all pass |
| `go vet ./internal/...` | clean |
| `GOOS=windows go vet .` | clean |
| `GOOS=windows go test -c .` (root tests compile) | ok |
| `node --check frontend/dist/*.js` | all parse |
| `staticcheck -checks SA*` | 18 findings, no crashers (see below) |
| `govulncheck ./...` | 36 reachable vulns: 2 in golang.org/x/net, the rest in the Go stdlib |

## Fix pushed on this branch
- **Bump golang.org/x/net v0.62.0 -> v0.64.0** (GO-2026-7051, GO-2026-7052). `go get` also moved
  x/sys 0.49 -> 0.50, x/crypto 0.58 -> 0.60, x/text 0.43 -> 0.44. Rechecked after the bump:
  internal tests pass, windows vet + root test compile ok.

## Needs your action (not changed)
- **Build releases with Go >= 1.26.12.** Every other govulncheck hit (net/http, crypto/x509, ...)
  is fixed in a newer 1.26 patch release, not in this repo. Consider adding
  `toolchain go1.26.12` to go.mod so CI and local builds can't use an older patch.
- **Run the root package tests on a real Linux/macOS/Windows box** (`go test .`), since they
  could not run here. Most of the code lives in that package.
- The API token can't read pipelines (403), so CI status wasn't checked.

## staticcheck findings worth a look (low severity)
- `term_app.go:1540`, `term_box.go:626,821`, `term_desktop.go:712,889,955`:
  `termSandboxCommand(nil, ...)` passes a nil `context.Context`. Works only while the callee
  never touches it; pass `context.Background()` to be safe.
- Dead assignments (no behaviour change, just noise): `internal/tools/shell.go:503` (`t`),
  `pure_browser.go:442` and `pure_signin.go:181` (`args := map...{}` overwritten in every branch),
  `term_app.go:1471` (`shName`), `term_app.go:1743` (`alive`, re-read later under the lock).
- Test-only: `internal/vault/vault_test.go:279` checks a func value for nil (always non-nil,
  so the assertion can never fail; probably meant to call it). `internal/tools/secrets_test.go:101`
  nil ctx. Empty critical sections in `convsave_qa_test.go:34`, `term_desktop_ui_test.go:47`
  (likely intentional lock barriers).
- False positive: `cmdflags.go:245` `!readDelimited(d) || !readDelimited(d)` is intentional
  (the closure advances `i`; sed `s`/`y` take two delimited parts).

## Other scans
- Lock/Unlock pairing scan and `defer resp.Body.Close()` before err-check scan: nothing real found.
