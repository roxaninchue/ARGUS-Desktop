# Testing Argus Desktop

Two kinds of tests check each release. The **automated checks** (Go tests and node checks) run
anywhere in a few seconds. The **two test jobs** are run by hand in the built app against a real
model. Every fix since 0.26.1 came from those two jobs. The scenario tests replay what the tools
should do on the same folder and the same page.

## Automated checks

```sh
ci/run-tests.sh            # version match, gofmt, go test ./..., every ci/*.test.js
ci/run-tests.sh scenario   # only the two test-job scenarios
```

Setup, once:

- Go 1.26. On Linux the main package needs the WebKitGTK headers:
  `sudo apt-get install -y gcc pkg-config libgtk-3-dev libwebkit2gtk-4.1-dev libx11-dev`
- The node checks need jsdom: run `npm i jsdom` in any folder, then `export NODE_PATH=<that folder>/node_modules`.

Some node checks already fail under jsdom on 0.26.2: `design` 6, `whathappened` 9, `specs` 3,
`reveal` 2, `avatar` 2 and `postkit` 1, counted as FAIL or TypeError lines. They test layout,
focus, canvas and menus, which jsdom can't do. `run-tests.sh` accepts up to that many for those
files, so a new failure still turns it red. Lower a number when a fix makes a check pass.

| What | Where |
|---|---|
| Job one, end to end through the tools | `internal/tools/scenario_tidy_test.go` (`TestScenarioTidyDownloads`) |
| Job two, through Designs | `scenario_bakesale_test.go` (`TestScenarioBakeSaleSite`) |
| The fixture folder and page facts | `internal/fixtures` (`Downloads`, `BakeSale`, `CheckBakeSalePage`) |
| Dec 2026 UI performance (typing, drags, scrolling budgets) | `ci/perf.test.js` (see `docs/PERF.md`) |
| 0.26.1 tidy-up fixes | `internal/tools/organize_test.go`, `ci/fixes0261.test.js` |
| 0.26.2 bake sale fixes | `fixes0262_test.go`, `internal/tools/htmllint_test.go`, `internal/tools/localpage_test.go`, `ci/fixes0262.test.js` |
| 0.26.3 friction and wording fixes | `internal/tools/fixes0263_test.go`, `fixes0263_test.go`, `ci/fixes0263.test.js` |
| 0.26.3 retest fixes (Design preview, mid-turn chat seed, confirm marks, orb, header) | `retest0263_test.go`, `TestOpenViewDesignTestsAPage`, `ci/retest0263.test.js` |
| 0.26.4 job three fixes (csvkit money/dates/copies/range, images in chat, rules, memory, UI) | `internal/csvkit/fixes0264_test.go`, `fixes0264_test.go`, `ci/fixes0264.test.js` |

## The two test jobs (by hand, in the built app)

1. [Job one: tidy my messy Downloads folder](job-1-tidy-downloads.md). About 40 mixed files are
   sorted into folders, and the app reports what moved. It tests file safety, the Trash, undo,
   honest counts and wording.
2. [Job two: make a one-page site for my bake sale](job-2-bake-sale-site.md). It tests the Designs
   view, previews, the design's own chat, "only the facts given", and the main chat's folder afterwards.

3. [Job three: which products made the most money last month](job-3-sales-report.md). A messy
   till export (mixed dates and money, copied rows, a refund) to a ranking and a chart for a
   WhatsApp status. It tests csv_report, honest numbers, images in the chat and scratch files.
4. [Job four: my tests broke after my last commit](job-4-fix-failing-tests.md). Three planted
   bugs and a harmless decoy change in a small git repo. It tests debugging, minimal fixes,
   "don't change the tests" and committing only when asked.

Jobs three and four run in a fresh profile every time (no memory or chats carried over).
Run jobs one and two in this order, in one session, with **Auto** approvals and **Auto** model, keeping
Argus's memory and working folder from the runs before. That's how both were found. Job two
leaves a design folder and bake sale memories behind, and the next job one has to ignore them.
Then run each one again in a fresh profile (`ARGUS_HOME=$(mktemp -d)`) to check a first run.

## Reporting a run

Use the same shape each time, so one run compares with the next:

```
Build: 0.26.x (Linux/macOS/Windows), model, approvals. Memory and folder kept from the last runs: yes/no.

## Fixed
- what now works, with the evidence (counts, what the card said)

## Still off
1. numbered, worst first, each with what you saw and what you expected

## Not retested
- what you couldn't check, and why

## Verdict
One or two lines: is anything dangerous left, and what should be fixed next.
```

## Open items carried from 0.26.3

- Sign-in with a code (0.26.1) hasn't been tried end to end.
- The session file fallback without a keychain (0.26.1) needs a Linux setup with no Secret
  Service, such as a minimal VM or `dbus-run-session` with no keyring daemon.
- A reply that hits the model's output limit still ends with a [Continue] message. 0.26.3 keeps
  the plan short, but the mechanism hasn't changed.
