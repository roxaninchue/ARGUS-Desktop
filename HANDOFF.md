# Handoff

State of the 2026-12-15 browser benchmark pass. The checklist is
`docs/reviews/2026-12-15-browser-benchmark.md`: tick an item there, with its commit hash, as each fix lands on `main`.
The earlier review (`docs/reviews/2026-12-15-gmail-connect.md`) is fully ticked.

## Done on main (benchmark checklist)

| Item | Commit | What |
|---|---|---|
| 7 | `e31c285` | The page read adds a line when pictures on screen repeat or fail to load (`internal/pagesense`). |
| 8 | `57f5951` | A click result names the item it hit, what the button now reads, and which counter changed. |
| 9, 10 | `aaa2e1f` | browser_read is described as quicker than a script, download or OCR, and as its own proof. |
| 11 | `5d03c3f` | An overflow error in any common wording triggers fit-and-retry; the limit is read from the full error. |
| 12 | `d4314b0` | The task note stays internal; an echoed note is dropped from the reply. |
| 15 | `627395d` | A gateway 502, 503 or 504 is sent once more after 1.5 s. |
| 16 | `fc1a66d` | The outage card is one line naming the model gateway, one Retry, attempts behind Details. |
| 17 | `0c11e98` | Scripts and tool JSON the reply repeats fold behind their step. |
| 18 | `d0a82f1` | Repeats fold whether they worked or failed; a step a later try got past reads "Retried". |
| 19 | `ce98607` | A change of model ends the answer with one quiet "Answered by X, not Y" line. |

## Open (checklist numbers)

- **2. Frame-aware read, click and type** (TinyMCE took about 14 minutes). Not started.
- **3. Drag tool** (CDP Input.dispatchDragEvent with a mouse fallback). Not started.
- **6. Google Flights form** never filled. Needs a live run.
- **11.** The exact error text from the failing run was not seen; if the provider's wording is still missed, it can recur.
- **13. Fewer model round trips:** fold page content into open and click results, batch clicks into browser_steps. Not started.
- **14. local-read** 7.3 s and 2 calls against a 6 s, 1-call bar. Needs a live run.
- **20. Rerun all ten cases** and record times.
- **22. Every distro's desktop end to end** with TestTermDistrosDesktopLive.
- **23. Downloads panel** on the rail. Go side started on branch wip/downloads; panel, wiring and tests not done.
- **24. find_tools on** (`pureLookupOn`): done (ff7feb2). A turn sends 20 tools instead of 46, about 63% fewer bytes.

## Agent loop checklist (`docs/reviews/2026-12-16-agent-loop.md`)

- **9. Rerun of the slow browser cases:** the bench is in (TestPureBrowserBench, `pure_bench_live_test.go`). Two of eight cases ran
  clean (local-read 10.5 s against 6 s; status-codes 17.7 s against 30 s); the other six were stopped by gateway 503s (Cloudflare
  1102, models busy) and empty replies on 17 Dec. Rerun when the gateway is healthy:
  `ARGUS_LIVE_PROVIDER=argus ARGUS_API_KEY=… ARGUS_EVAL_OUT=/tmp/bench.json xvfb-run -a go test -tags 'webkit2_41 live' -run 'TestPureBrowserBench$' -count=1 -v -timeout 90m .`
  If Chromium shows ERR_INVALID_AUTH_CREDENTIALS, the machine's proxy wants auth Chromium can't give: point HTTPS_PROXY at a local
  proxy that adds it. The findings listed under item 9 are the next items.

## Rules for this repo

- No personal or company names in code, commits, tests, or docs. Use neutral examples.
- Performance and visual quality are first-class. Look at every visual change at 2x in dark and light.
- Every fix ships with a test in the repo's style.
- Apply a visual change to every row or state of its kind, not only the one reported.
- Credentials are a token or API key only, no login forms.
- If `Argus_Loop.md` is edited, keep its structure exactly.
- Push to `main` often, one fix per commit, and update `CHANGELOG.md` under Unreleased.

## Running things

- Go 1.27. The main package needs pkg-config and webkit to vet or build; without them, `CGO_ENABLED=0 go vet .` still type-checks most files (a `hotkey_mod_linux.go` error is expected). `go test ./internal/connect/...` runs anywhere.
- Front-end tests are jsdom: `NODE_PATH=<jsdom node_modules> node ci/<name>.test.js`. Run the whole suite before each push:
  `for f in ci/*.test.js; do node "$f" || echo "FAIL $f"; done`
- Screenshots use Playwright with the fake backend in `ci/mock.js` (see `ci/appsteps_shots.py`); output goes to `shots/`.
- The mock opens with an earlier chat already on screen, so scope DOM queries in tests to the last `.msg.argus`.
- Do not use the class `.none` for a visible element: `style.css` pads every `.none` 6px 8px.

## Research

The self-improving harness map lives in `docs/research/` (start with its README). Record every experiment and decision in `docs/research/LOG.md`, and move the "We are here" marker in `harness-roadmap.md` only when a level's crossing test passes.
