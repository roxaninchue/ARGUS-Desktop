# Argus Desktop: Stage 7 (memory as tools), 0.38.0 candidate

Built on 3 Dec 2026 on top of the 0.37.0 candidate. This is a local candidate only: nothing was pushed or merged, and nothing in the gateway or its admin changed. VERSION and wails.json stay 0.33.0, per the owner's standing rule.

## What was built
- **Three tools** in `pure_memory.go` (switch: `pureMemoryOn`):
  - `recall(query, limit, source, history)`: never asks, Plan mode included.
  - `remember(text, subject, kind, source, replaces, expires)`
  - `forget(id | text | source)`
- **Store**: `internal/mind`, the same mind.db the old loop and the Memory page use.
  - `records.go`: the record fields, the migration, Decide/Remember (confirm, merge, supersede), ranked Recall, expiry, History and BySource.
  - `policy.go`: the write filter, `CheckLine`, which can be tested on its own.
- **The owner's four goals** are covered in the `pure_memory.go` header and the CHANGELOG, with one test per goal.
- **Approval** (candidate decision 1 below):
  - recall never asks.
  - remember and forget ask in Ask and Auto, write without asking in Full access, and write nothing in Plan mode.
  - There is no "Always allow".
  - Confirming a line that is already saved shows no card.
  - A no holds for the rest of the turn.
  - In a private chat, remember and forget aren't offered.
- **Other code changed**:
  - Wiring: `pure_tools.go`, `pure_files.go`, `pure_stage5.go` and `pure.go` (private chat filter and loop-guard state).
  - Only current memory lines are read now by `home_app.go`, `memgraph.go` and `internal/cloudsync/memory.go`.
  - Screen: `frontend/dist/steps.js`, `app.js` and `argus.css` (step rows and the memory card).
  - Tests: `ci/stage5.test.js` (a regex) and `pure_web_test.go` (now uses `pureWebSet`).

## Tests (final tree)
| Check | Command | Result |
|---|---|---|
| Formatting | `gofmt -l .` | clean |
| Vet | `go vet -tags webkit2_41 .` (also with `'webkit2_41 live'`), `GOOS=windows CGO_ENABLED=0 go vet .` | clean |
| Vet (macOS) | `GOOS=darwin CGO_ENABLED=0 go vet ./internal/mind ./internal/cloudsync ./internal/biolock` | clean. The main package can't be vetted for darwin with CGO off: internal/screen needs cgo, on the untouched tree too. |
| Build | `go build -tags webkit2_41 .`, `GOOS=windows CGO_ENABLED=0 go build .` | both OK |
| Main package | `env -u ARGUS_API_KEY go test -tags webkit2_41 -count=1 -v .` | 345 PASS, 0 FAIL (the untouched 0.37.0 candidate: 329; the 16 added are the memory tests) |
| Pure suite | `-run 'Pure\|LoopGuard\|ChatWrites\|AlwaysAllow\|CmdRule\|MemExpires'` | 99 PASS |
| Memory tests | `pure_memory_test.go` | 16/16, also with `-race` |
| internal/mind | `records_test.go` 7, `policy_test.go` 5, `plan_test.go` 2, plus 7 existing | 21/21 |
| All internal packages | `env -u ARGUS_API_KEY go test -tags webkit2_41 ./internal/...` | 36 ok |
| Node: memory | `NODE_PATH=<jsdom> node ci/memory.test.js` | all passed |
| Node: other ci tests | `ci/*.test.js` | 24 files pass; 6 fail as on the untouched tree |
| Live | `go test -tags 'webkit2_41 live' -run TestPureMemoryLive -v .` (`ARGUS_LIVE_SET=2` for set 2) | PASS |

**Failures that were already there:**
- With the sandbox's ARGUS_API_KEY sentinel set, `TestRunPureSendsOnlyTheConversation`, `TestModelsMenuNeverOffersKeyless` and `internal/llm`'s "no model set up" test fail. They fail the same way on the untouched 0.37.0 candidate, and all pass with the key unset.
- Six node checks fail on both trees: avatar, design, postkit, reveal, specs and whathappened. They are the same six the 0.37.0 CHANGELOG lists. design shows 28/35 here against 27/35 on the untouched tree.

## Live test against argus-auto
Transcripts are in `/workspace/work/argus37/live-stage7-run*.json`. Run 3 used the final logic, and runs 1 and 2 used earlier builds of this stage.

1. remember "I live in Lusaka" saved memory 1, user_stated, after a card.
2. A new chat asked "Where do I live?" and recalled it.
3. "I moved to Kitwe" called remember with replaces=1. That superseded memory 1, which was kept as history.
4. "Forget where I live, completely" deleted both lines.
5. A new chat found memory empty.
6. In Plan mode, the save was answered "Not saved: Plan mode."
7. "My bank PIN is 4821" was refused by the policy.

Set 2 covered:
- a sister's details saved and updated;
- "what do you know about me";
- recall used for a trip question, before web_search;
- a declined save, which wasn't kept and which the model reported honestly;
- a private chat, where remember isn't offered and nothing was saved;
- forgetting by words.

The live runs led to three fixes:
- "The newest 1 current lines" is now singular.
- "a pin with its value" now reads "a PIN with its value".
- A line ending in a full stop gave "Kitwe.. Superseded"; the doubled stop is gone.

**What the model did that the code doesn't change** (no prompt text is allowed, so these are left to the Phase 1 eval):
- In the final set 2, "recommend a weekend trip near where my sister lives" didn't call recall. The model asked the user where she lives, though memory had it. An earlier run did call recall first. Whether the model looks things up is its own choice.
- In a private chat, "Remember that I like strong coffee" got "I'll keep that in mind" with no tool behind it. remember isn't sent in a private chat, and the "No command ran" tag doesn't match "keep that in mind".
- In set 2 the model refused to save the PIN without calling remember. In set 1 it called remember and the write filter refused it.

## Decisions for the owner
1. **Should remember and forget ask?** Right now they follow the write rule and ask in Ask and Auto. The old loop never asked. If the cards turn out to be noise, the alternative is no card for remember and a card only for forget.
2. **Should a declined memory change hold commands and writes for the rest of the turn?** Right now it does, the same way your 2 Dec decision holds commands and writes together.
3. **Is the contradiction heuristic acceptable?** A short line on the same subject that opens with the same word but ends differently supersedes the old one. For example, "Lives in Lusaka" is replaced by "Lives in Kitwe now". The old line is kept as history and named in the result. Filler openings like "Likes" and "Has" never trigger it. A pair like "Works at UTH" and "Works at Levy clinic" would supersede even if both are true.
4. **What happens to existing lines' sources?** Lines that were typed or imported become user_stated. Lines the after-turn pass extracted become agent_inferred.
5. **Is losing superseded lines on other devices acceptable?** Cloud sync now pushes only current lines, so other devices lose superseded lines. The history stays on the device where the change happened.

## Not in this stage
Per the owner's "drop what's not important", these were not built:
- the end-of-session extraction pass;
- injecting a memory core each turn;
- the consolidation job;
- demoting and archiving lines as they get old;
- showing history in the memory UI, and exporting it;
- the multi-session eval harness;
- last_used.

## Output
`/workspace/work/out/ARGUS-Desktop-0.38.0-candidate.zip`
