# QA pass, argus/desktop-dev (2026-12-10)

Base: main @ 496de48c. Items already covered on `argus/qa-review` (gofmt, run_code 15s wait, square corners, allow-list, writing flake) are not repeated here.

## Fixed and pushed on this branch
| Commit | What |
|---|---|
| 1700daac | postkit.test.js: finds "Copy JSON" by aria-label; 28/28, off the known-failure list |
| fdd00a70 | run-tests.sh: stale whathappened entry removed |
| d4a833de | gorilla/websocket bumped past GO-2026-6278; govulncheck clean |
| c6940ebd | Core GC-01/02/03/04/06/07/12: Stop crash, atomic chat + desktop.json writes, deleted chats resurrecting, delta after done, live list order, ghost jobs |
| 072aebde | Security SEC-01..05: read-only bypasses, Always-allow over-reach, update downgrade, phone tasks ignoring Plan mode |
| c5a81762 | Shell SH-01/04/05/08 + contrast + rail on short screens + unsnap |
| 7d75cfae | Apps A2/A3/A4: orb listener leak, settings double-draw, light accent contrast |

## Still open (need a decision or bigger change)
- SH-02 (S1): only 4 apps have rail icons; a minimised Settings/Music/Video etc. can't be brought back.
- SH-11 (S2): apps take 0.5 to 5.8 s to show; the window frame waits for content.
- No right-click menus anywhere; Ctrl+Space steals focus from Terminal; clock 12h vs 24h; "Due today" marks missed jobs Done; Design/PostKit replace the Chat window.
- A1 (S2): Design studio canvas collapses to 13 px at 1280x820 with panels open. The proposed container-query patch only moves the Designs panel over the canvas, so it was not applied.
- GC-05 (S2) unlocked settings writes (47 call sites); GC-08/09 races on a.info, a.env, llm.PrimaryArg; GC-10 chats share one shell; GC-11 save holds the main lock; GC-13/14 turn ctx leak and swallowed panics.
- internal/connect/mcp.go:614/624 calls cmd.Wait() twice (race, fails TestMCPConfigStdioEnv under -race).
- -race: 14 warnings, 9 tests; 1 production, 1 fragile, rest are test hooks (see findings-gocore.md).
- SEC-06: pairing server binds all interfaces on 7377.
- design.test.js 4 FAIL, specs.test.js studio frame 2 FAIL + crash.
- Not reviewed yet: keystore/keysync crypto, biolock, browser bridges, MCP handling, symlink escapes, secrets in trace exports, internal/bgrun, internal/sched, term_*.go.

Per-area detail with file:line and evidence: findings-*.md. Before/after screenshots: shots/.
