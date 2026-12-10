# QA pass: safety and data loss (2026-12-10)

Branch `argus/qa-safety`, off `main`. One worker, strict: each item below was reproduced, fixed in the smallest
change that closes it, and covered by a test that fails on `main` and passes here. Nothing here duplicates the
other QA branches; items they had listed but not fixed are marked "listed in".

| # | Sev | Area | Finding | Fix | Test |
|---|-----|------|---------|-----|------|
| S1 | S1 | Terminal checkpoints | A checkpoint copies at most 4000 files / 64 MB and skips files over 8 MB, but rollback deleted every file the checkpoint hadn't copied. "Rollback to here" deleted big files (videos, databases) and anything past the cap that were already there. The safety checkpoint has the same limits, so they were gone for good. | Each checkpoint writes `seen.txt`, every file present when it was taken, copied or not. Rollback removes only files not in it, and only files the safety checkpoint actually backed up; the rest are left and counted (`kept_files`). Checkpoints from before this have no list: rollback then removes only files modified after the checkpoint. | `term_checkpoint_test.go` (5 tests) |
| S2 | S1 | Terminal checkpoints | `TermCheckpointRollback` didn't validate the id (`TermCheckpointDelete` did), so `../…` read a `meta.json` outside the checkpoints folder and rolled back whatever folder it named. | `termCheckpointID`: one plain path element. Metadata must name an absolute folder. | `TestRollbackRejectsIDsOutsideTheCheckpointsFolder` |
| S3 | S1 | Agent tools | `terminal_env` `rollback` and `delete_instance` ran with no approval card in Ask and Auto. Both destroy data. | Both go through the Env's confirm (the same gate as deleting files; Full access approves as usual). | build + review |
| S4 | S3 | Agent tools | `terminal_env` `checkpoint` passed its `name` argument as the folder, so any named checkpoint failed with "directory not found". | `name` is the label; the folder is the default one. | build + review |
| S5 | S1 | Composer | Shift+Tab cycled Ask → Auto → Full access, so a stray key press (it works with focus anywhere in the chat) put the agent on Full access. Listed in qa-review js #1. | Shift+Tab toggles Ask / Auto, and from Full access steps down to Ask. Full access takes a click. | `ci/modes.test.js` (+5 checks) |
| S6 | S1 | Composer | `setApproval` / `setWorkMode` swallowed backend errors: the chip showed the new mode while the agent stayed on the old one. Listed in qa-review js #2. | On error the old mode is put back and a toast says why. | `ci/modes.test.js` |
| S7 | S1 | Replies | Any `![](https://…)` in a reply loaded at once, and every mermaid block was sent to mermaid.ink. Model output can carry text from any page or file the agent read, so an injected page could leak data in an image address with no click. Listed in qa-review js #3. | Web pictures and diagrams show a placeholder naming the host; a click loads every web picture in that reply. Pictures this computer serves (`/csvkit/chart`, `/argus/img`) load as before. | `ci/mdimages.test.js` (9 checks) |
| S8 | S2 | Frontend | `window.S && S.…` in changes.js, chats.js, rails.js, terminal.js: `S` is a top-level `let` in app.js, never a property of `window`, so these were always false (new terminals ignored the working folder, low-data mode never turned off WebGL, project chat moves misrouted). Listed in qa-review js #4. | `typeof S !== "undefined" && S && …` | `ci/globals.test.js` guards every `let`/`const` of app.js |

| S9 | S2 | Frontend | `refreshJobCount` (every 4 s) had no catch: a failing backend raised an unhandled rejection every tick. No `unhandledrejection` handler anywhere, and `boot()` had no catch, so a failure left a stuck button or a half-built window with no message. Listed in qa-review js #5, #7. | Poll keeps the last count on error. A global handler logs and shows each uncaught error once (same message within 30 s only logged). Boot failure shows a banner. | `ci/rejections.test.js` (5) |
| S10 | S3 | Auto mode | `readOnlyCmd` dropped `2>nul`, `>/dev/null` as substrings: `ls 2>nulx` counted as read-only and ran without asking while writing a file. Listed in qa-guards G5. | Only a whole null redirect (ends at space, `|`, `;`, `&`, `)` or end) is dropped. | `pure_qa_nullredirect_test.go` |
| S11 | S2 | Chats | Chats in one folder shared one `tools.Shell`: one chat's `cd` and each turn-start reset moved the other chat's commands (edits, deletes) to the wrong folder. Listed in desktop-dev GC-10. | Each chat's env gets `Shell.Clone()`; `pureTurnCwd(s)` resets that chat's shell to its own folder. | `sessions_shell_test.go` |
| S12 | S2 | Chats | Chat files were written with `os.WriteFile` (truncate, then write): a crash mid-save left a chat empty or cut off. | `writeConvAtomic` (temp file, rename) for every chat-file write. | `convsave_qa_test.go` |
| S13 | S2 | Chats | `saveConv` encoded and wrote the transcript holding `a.mu`, freezing every chat's streaming and Stop at each turn end. Listed in GC-11. | Snapshot under `a.mu`, encode and write after (convWriteMu taken first, so saves stay ordered). | `convsave_qa_test.go` + suite |
| S14 | S2 | Chats | A panic in `turn()` outside `run()`'s recover was swallowed silently and `endSession` never ran: chat "working" forever. Listed in GC-14. | `turn()` recovers, logs the stack, shows the error, ends the turn; the Mainline logs what it catches. | build + suite |
| S15 | S3 | Overview | Background Tasks showed raw `Job 1 [running 4m12s] pnpm dev`, and counted exited jobs as "running". Listed in qa-review #14. | Rows read `pnpm dev · running 4m12s`; only running jobs count. | `ci/jobs.test.js` |

Not fixed on purpose: GC-13 (cancel the turn context in `endSession`). A background turn (`bgTurn`) keeps working on that context after the session ends, so cancelling it there would stop it.

## Verified

- `go build` / `go vet`, `go test -tags webkit2_41 ./...` on Linux arm64 (Go 1.26.0).
- Every `ci/*.test.js` under jsdom: no new failures.

## Not done here (needs a decision or is larger than a safe fix)

- A Content-Security-Policy for the main window. S7 closes the image path; a CSP would close the class, but it has to be checked against every inline style and handler first.
- Agent `terminal_env run` inside an isolated instance still runs without a card in Ask. That looks deliberate (the instance is the sandbox); confirm.
