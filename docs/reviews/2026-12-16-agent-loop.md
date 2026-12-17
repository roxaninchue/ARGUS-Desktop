# Review checklist: the agent loop (2026-12-16)

From the owner's report: the agent doesn't follow the loop in `Argus_Loop.md`, circles on the same kind of call for a
long time, and feels like many disconnected agents instead of one working toward the answer. Found by reading the
main chat's turn (`pure.go` runPure), the notepads (`pure_notes.go`, `internal/notepad`), the gateway route code
(`internal/cloudai`) and the gateway's live settings. Each box is ticked in the commit that lands its fix on main.

## The loop

- [x] 1. The model doing the work never reads the loop. Its system line is identity, voice and tools; the stages live only in the app's after-the-fact guards. Send the loop on every tool turn and let the model keep its own plan (Done when, a few steps) with a plan tool, kept as data by the app. `e6ae353`
- [x] 2. Only a "deep" request (a regex on words like verify, thorough, production) gets a plan, and it is written by a separate model call. Most action requests (fix, build, open, send) are "light" and get no Done when at all. The plan tool covers every tool turn. `e6ae353`
- [x] 3. No way to step out for a small thing and come back: a side lookup becomes the new direction of the turn. Add a detour with a small budget that returns to the step it left. `e6ae353`
- [x] 4. Circling: a turn ends only after 15 steps with nothing new, or 30 minutes. Count tool steps that move no plan step; say so at 5 and wrap up at 10. `e6ae353`
- [x] 5. With the plan tool on, the separate task-note pass is a second planner. Skip it when the turn keeps its own plan (one to three fewer model calls and up to 45 s at the start of a deep turn). (726fc9b)
- [x] 6. After an answer, up to six send-backs can follow (verify gate, answer review twice, hand-figure check, continue), each a full round trip written as a message from the user. Fold them into the loop's one Check stage. (726fc9b)

## One agent, not many

- [x] 7. The side passes (task note, its refreshes, the answer review, the session summary) are separate model calls routed by their own lane, so they can land on other models than the turn's. Pin them to the turn's route. Found while fixing: since 11c6a85 no gateway request sends the turn headers at all, so every step is routed on its own. (a718067)
- [x] 8. Gateway: `hedge_ms` is 500, so a second model is raced whenever the first byte takes longer than half a second, and a request may try 5 models. Steps of one turn land on different models with different tool habits. Raise the hedge for the agent lane and keep failover for errors only. (gateway setting hedge_ms 8000, no commit)

## Every model, every runner

- [x] 10. Background agents (`internal/agents`), bots (`bots_run.go`) and phone requests (`pair.go`) have their own loops with no plan, no loop line and no wrap-up on idle steps. Bring them into the same loop, so the gateway, the user's own keys and local models all follow it. (3fa4740)

## Rerun

- [ ] 9. Rerun the slow cases from the browser benchmark and record steps, time and models per turn.

  Partial, 17 Dec 2026: the bench is `TestPureBrowserBench` (`pure_bench_live_test.go`, 6077383 and 7f3c537), each case one real
  chat turn on argus-auto with the production tools, Full access and a headless Chromium. Two cases ran clean; the other six were
  stopped by the gateway itself in three separate runs (Cloudflare 1102 "Worker exceeded resource limits" pages and
  `blaze_models_busy`, both as HTTP 503, and replies with no content), so the box stays open. A plain 5-token request failed 2
  times in 5 and a 20 KB one 3 times in 3 while this ran. Models are the gateway's route tokens (`X-Blaze-Route`), first 4 hex
  digits: `4a37`, `7d79`, `02d2`, `ef25`. "Best attempt" is the run that got furthest.

  | Case | Bar | Time | Steps | Tool calls | Models per turn | Pass |
  |---|---|---|---|---|---|---|
  | local-read | 6 s, 1 call | 10.5 s (model 9.8 s, tools 0.7 s) | 2 | 1 | 4a37, 4a37 (1) | yes, over the time bar |
  | status-codes | 30 s | 17.7 s (model 16.1 s, tools 1.6 s) | 3 | 2 | 4a37 x3 (1) | yes, in bar |
  | infinite-scroll | 60 s | stopped at 16 s, 5 s, 7 s | 2 | 0 to 1 | 7d79, 4a37 (2) | blocked: 503, 503, empty reply |
  | drag-drop | 60 s | stopped at 25 s, 8 s, 9 s | 2 | 0 to 1 | 4a37, 4a37 (1) | blocked: 503, 503, empty reply |
  | iframe-editor | 90 s | stopped at 12 s, 23 s, 7 s, 5 s | 2 | 1 | 7d79, 7d79 (1) | blocked: 503 after the first page read |
  | problem-user | 60 s | stopped at 29.3 s | 6 | 5 | 7d79 x5, ef25 (2) | blocked: 503; the read had already said "6 of 6 are the same picture" |
  | checkout-bike-light | 120 s | 15.2 s | 4 | 1 | 02d2 x4 (1) | no: reply cut at "Signed in as standard_user with an"; started on the case before's signed-in tab (fixed in 7f3c537) |
  | google-flights | 120 s | stopped at 18 s, 12 s, 6 s | 0 | 0 to 1 | none | blocked: 503 |

  What the rerun showed, for the next items:
  - Model round trips are the time: 4 to 7 s per step, 93% of local-read and 91% of status-codes; browser tools took 0.1 to 0.7 s.
  - local-read still takes two model steps (open, then answer) and misses its 6 s bar; the first step alone is about 5 s.
  - Steps of one turn still change model: 7d79 to ef25 at step 6 (problem-user), 7d79 to 4a37 at step 2 (infinite-scroll), 4a37 to 7d79 and back (status-codes, first run).
  - A gateway reply with no content ends the turn with "The model sent back an empty reply." with no retry (3 cases).
  - A reply cut mid-sentence ("…with an") was accepted as the final answer.
  - No case called `plan`: every turn ran with no Done when, and the only loop event was the "5 tool steps and no plan" nudge (problem-user; status-codes in the first run).
  - browser_steps was called before find_tools had loaded its schema, with made-up argument names (`type`, `element`), and failed one step.
  - problem-user took a browser_screenshot after the page read had already flagged the repeated picture.
  - When Chromium couldn't load a site (first run, proxy auth), the agent opened the same address three times (same tab, new tab, throwaway profile) before reading it with curl.
