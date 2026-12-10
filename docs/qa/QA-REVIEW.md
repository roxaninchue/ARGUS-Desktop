# QA review (strict), started 2026-12-10

Impartial review of ARGUS Desktop against main at `5e3a0ff4`. Look, feel, responsiveness, timing and code.
main is not touched; fixes live on `argus/qa-review`, one commit per fix. Each finding: severity, where, what's wrong,
status (open / fixed on branch `<sha>` / fixed on main).

Severity: **S1** broken or data-losing, **S2** clearly wrong or visibly off, **S3** polish.

## Findings

| # | Sev | Area | Finding | Status |
|---|-----|------|---------|--------|
| 1 | S2 | CI / code | `gofmt -l` flags `handoff_cli_test.go` (one-line func literal) and `pure_heldout_test.go` (comment column). `ci/run-tests.sh` fails its gofmt gate on main before any test runs. | fixed on branch |
| 2 | S2 | Timing / tools | `run_code` with Go on a cold build cache takes >15 s to compile, so the 15 s foreground wait expires and the user gets "Job 1 started … No output yet" for a hello-world. `TestPureRunCode` fails on any fresh machine for the same reason (fails here, `pure_stage5_test.go:340`). Compile time shouldn't count against the run wait: build first (`go build` with its own budget), then run with the 15 s wait. | fixed on branch (go build with its own 2 min budget, then run the binary under the normal wait; TestPureRunCode green) |
| 3 | info | Build | `go vet -tags webkit2_41 .` clean; `go build -tags desktop,production,webkit2_41` OK on linux/arm64 (40.7 MB binary). All 37 `internal/` packages pass. | — |
| 4 | S3 | Look | Two new square corners broke the "rounded everything" rule (`ci/nosquare.test.js` red on main, not in the known-failures list): `.mpmenu .mprow.add` (model picker "add" row) and the float-panel resize grip `.pg-edge::after`. | fixed on branch |
| 5 | S2 | CI | 24 node checks fail on main and are waved through by a "known failures" allow-list in `ci/run-tests.sh` (design 7 vs 6 allowed, whathappened 9, specs 3, reveal 2, postkit crash, avatar 2). An allow-list of red tests hides new breakage inside an already-red file. Each must be fixed or deleted with a reason; design.test.js already exceeds its allowance. | open |
| 6 | S2 | CI | `ci/writing.test.js` is flaky: crashed once (`Cannot read properties of null (reading 'click')`), 17/17 on rerun. Timing-dependent test. | open |
| 7 | S2 | Privacy / house rule | The owner's real name, Gmail address, birth year, city and GitHub handle sit in `ci/mock.js` (lines 47, 53, 108-110, 320), `ci/shots.py:717-720` and `ci/signgate_shots.py:66`, and so in every screenshot in `docs/design/mockups`. Breaks the "no personal names" rule. Replace with a fictional demo user. | fixed on branch (fictional demo user "Sam Rivera"; privacy tests untouched) |
| 8 | S2 | Privacy | `frontend/dist/privacy.js:18` ships the owner-name regex (`luke|lackson|kapapa…`) in the client bundle; the guard that hides who built Argus publishes those names to anyone who opens the app's JS. Same list in `internal/privacy/privacy.go:191` is compiled in (strings in the binary). Move the matcher server-side (gateway) or store only salted hashes of the tokens. | open |
| 9 | S2 | Look (light) | Light theme keeps the night-Earth wallpaper and greys it with a flat white veil: everything sits on a muddy mid-grey (home, working, settings shots). Light should switch to a day wallpaper (`looks/img` has `day`) or the veil should be a gradient that keeps the photo's colour. | open |
| 10 | S2 | Look (light) | User bubbles in light are a muddy tan/brown with a blue outer glow (design-working-light): two unrelated hues on one element, and the glow reads as a focus ring. | open |
| 11 | S2 | Feel | Two different "Auto" chips side by side in the composer: the model picker ("Auto") and the mode ("BUILD · AUTO"). Same word, two meanings, 40 px apart. | open |
| 12 | S3 | Look | Typography mixes three voices in one row: sans for text, letter-spaced mono caps for "BUILD · AUTO", "WEATHER/EXPLORE/THIS PC", "SETTINGS", and mono for paths. Pick one label style. | open |
| 13 | S3 | Feel | The working folder `~/code/homeglow` is shown twice on screen at all times (top bar and composer). | open |
| 14 | S3 | Copy | Overview › Background Tasks renders raw `Job 1 [running 4m12s] pnpm dev`: brackets and a debug format in user-facing UI. Should read "pnpm dev · running 4 min". | open |
| 15 | S3 | Feel | While a run is in progress the step shows twice: "Running the tests 0s" and directly under it a collapsible "Running the tests ›" (design-working). | open |
| 16 | S3 | Look | Settings at 1280×820 with both rails open = five columns (chats, settings nav, settings page, overview, gutters); the page column is ~400 px wide and the nav's last section is cut off. Settings should close the overview rail or open full width. | open |
| 17 | S3 | Copy | Top bar shows a "SETTINGS × Exit" chip: the × already means exit; drop the word or the icon. | open |
| 18 | S2 | Design drift | `ci/design.test.js` encodes the approved spec (round send arrow, four rounded suggestion tries, Copy·Quote·Retry on a reply group, Autopilot placeholder). The app now draws a square orange send button, three un-boxed suggestions, and the checks fail (7). Either the spec changed and the test wasn't updated, or the UI regressed. Needs a decision. | open |
| 19 | S2 | CI | Screenshot scripts broken on main: `ci/bots_shots.py` ("dark files: 0 staged chips, want 2"), `ci/browser_shots.py` (crashes: `TypeError: Failed to fetch` in a mock call), `ci/chatfix_shots.py` ("segment not block"). | open |
| 20 | — | CSS | Full CSS review (38 findings: 2 S1, 20 S2, 16 S3) in [`css-findings.md`](css-findings.md). Headline: 528 cross-file overrides, 113 `!important` (46 in `looks.css`, which is always active since "graphite" is the default Look), 430 hard-coded colours, 71 radius values, 49 z-index values. | open |
| 21 | — | JS | Full frontend JS review (37 findings: 4 S1, 22 S2, 11 S3) in [`js-findings.md`](js-findings.md). S1s: Shift+Tab cycles approval to Full access even inside the composer; mode/approval chips update before the backend confirms and swallow failures; model-output Markdown images load any https URL (exfiltration path) and no CSP; `window.S` is always undefined (`let S` in app.js) so Changes, terminal cwd, low-data WebGL and project handling silently break. | open |
