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
