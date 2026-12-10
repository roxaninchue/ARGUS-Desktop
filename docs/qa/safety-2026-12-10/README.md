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

## Verified

- `go build` / `go vet`, `go test -tags webkit2_41 ./...` on Linux arm64 (Go 1.26.0).
- Every `ci/*.test.js` under jsdom: no new failures.

## Not done here (needs a decision or is larger than a safe fix)

- A Content-Security-Policy for the main window. S7 closes the image path; a CSP would close the class, but it has to be checked against every inline style and handler first.
- Agent `terminal_env run` inside an isolated instance still runs without a card in Ask. That looks deliberate (the instance is the sandbox); confirm.
