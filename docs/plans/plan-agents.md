# Plan: agents (how and when they are made and run)

Started 8 Dec 2026. Status per step at the bottom. Read with docs/PURE-MODELS.md (Phase 2 item 6),
docs/plans/smarter-tools.md and bots_pure.go.

## Why

The owner (8 Dec 2026): "we haven't done things like the whole agents and how and when agents are used/made."

## Where things stand (audit, 0.33.2)

### Who can make an agent today

| Maker | How | Where |
|---|---|---|
| Main chat model | **Nobody.** The pure chat (`pureChat = true`, app.go returns into pure.go) sends `pureSet()`: shell, files, jobs, git, web, memory, browser, argus_status. No agent tool is in it. `dispatch_agent`, `dispatch_specialist` and friends are only in the old loop (app.go ~909), which no chat reaches any more. | `pure_tools.go`, `app.go` |
| The app: stopped turn with red files | A new message stops a turn whose written files have no passing check; the files go to a `verify-*` background agent held by the same gate. | `pure_handoff.go` |
| The app: Design's Directions | Three specialists side by side, each in its own worktree. | `design.go`, `studio_app.go` |
| Bots (team) | Their own runner, already on the pure rules (4 Dec). | `bots_run.go`, `bots_pure.go` |
| Cloud runs | Every Argus Cloud turn is a gateway run; tools round-trip to the PC. | `runs_app.go`, `internal/bgrun` |

So the only agents a user ever sees are the verifier hand-off and Design's Directions. A user who says "do this in
the background" gets the work done inline, or not at all.

### How an agent runs today (`internal/agents`, `bgagents.go`)

- `Manager` with a cap (default 3, max 6), a queue, persistence in `~/.argus/desktop/agents/`, resume after an
  update, prune after 7 days, `Mainline` delivering results to the chat as `[Background agent result …]`.
- Each step: `system + history` → `llm.CompleteWith` → normalise calls → run (read-only ones in parallel) → append.
  Steering arrives as `[Update from the main agent]` user lines. `ask_user` blocks on the agent's card.
- Isolation for specialists: git worktree or folder copy, `check_specialist` diff, `apply_specialist`.
- Approvals: Autopilot approves (catastrophic still blocked); Auto asks on the agent's card.
- The verify gate (`agentAfter`/`agentHold`) holds an agent that changed code with no passing check.

### What is old about it (against the pure-models rules)

1. **The old prompt.** System = `a.system(task)` (the full old desktop prompt) + `tools.ExtraLine` + `SubSystem` /
   `SpecSystem` / `Orchestration`, which are lists of rules ("Work the task through", "Start your first reply with
   Plan:", "Never brief a specialist on your own initiative"). Bots and the main chat have dropped all of this.
2. **The old tools.** `tools.Select(agent:conv)` (old core of 16 + find_tools) instead of `pureSet()`: none of the
   pure fixes (bounded search, too-broad check, pure shell aliases and argument repair, file cards, jobs, the browser
   set, argus_status).
3. **Nudges sent to the model.** `proof.VerifyNote()` user lines and the "couldn't run … call the tool again" line,
   on top of the verify gate's own hold.
4. **No receipt or claim check** on an agent's result (the chat and bots have both).
5. **Not every call is stoppable** the way `pureRunStoppable` makes chat calls.
6. **"When" is prompt text.** The old tool descriptions say "Only when the user asks for a background agent". That
   is exactly the kind of rule the pure rules removed, and with the tools gone from the pure set the question was
   never re-answered.

## The principle

Same as the chat: shape the tools and the app, not the prompt. An agent is Argus running the same loop on a task the
user isn't watching. "When" is decided by structure (what the app does when the user would otherwise wait, what the
tool offers) and measured by eval, never by a sentence telling the model when.

## Steps

### A. One loop: agents run like the pure chat

- An agent's system line is facts only, like `botSystemLine`: it is Argus working on a task in the background for
  the user, the folder, the OS, the date, the tools connected. No rules list. (`agents.AgentSystem` becomes a fact
  line; `SubSystem`, `SpecSystem`, `Orchestration` go.)
- Tools: `pureSet()` (with screen and app tools the same way the chat gets them) + `ask_user`. Scope and Plan mode
  still narrow it.
- Every call through the pure runner (`pureRun` path): stoppable, argument repair, the same approval cards on the
  agent's card.
- Result: the receipt and the claim check ride on the agent's view and its result message; neither is sent to the
  model.
- The verify gate stays (it is structure: the agent cannot finish with red files); the separate `VerifyNote` nudge
  goes, the gate covers it.
- Tests: an agent's system line has no instructions (like `TestBotSystemLineIsPure`); an agent gets the pure tool
  names; Stop ends an agent within the grace; the receipt is on the result.

### B. When an agent is made

1. **By the app, when the user would otherwise wait** (structure, no model choice):
   - A new message while a turn works: the turn stops (see Decisions 1), red files go to the verifier, and the
     stopped work stays resumable for the next turn through `agent_start {"continue_stopped": true}`.
   - A turn that reaches the progress budget (stall 5 / 30 min) hands the rest to an agent instead of ending.
2. **By the model, through a tool it is offered every turn**: `agent_start` (brief, folder, `isolated` for
   parallel code work in a worktree) and one `agent` tool for list / message / stop / apply, plus `continue_stopped` (Decisions 1). Plain descriptions of
   what the tool does, no "only when". Two tools, not nine, to keep the count down.
3. **By the user**: "Run in background" on a message (the send button's menu) starts an agent with that message as
   the brief.
- Depth stays 1: agents can't start agents (today's rule, kept as structure in `agentExec`).

### C. What the user sees

- The agent card in the chat (exists, `agents.js`), live steps, approvals and questions on the card.
- The result lands in the chat as Argus's message, with the receipt under it.
- The rail lists running agents across chats; Stop / Resume / Discard as today.

### D. The eval is the gate

Status (8 Dec): cases in pure_eval_live_test.go (ARGUS_EVAL_ONLY=agents), 3 runs per model on the gateway. No model
started an agent unasked (question and small-edit cases 18/18 per model set) and stop passed 9/9. "In the background"
started exactly one: argus-auto 0/6, argus-deepseek 3/6, argus-gpt 4/6 (the rest did it inline). Splits were never
isolated, so the app now isolates an agent started where another of the chat's agents works in the same or a nested
folder (unless the call says isolated false). Still open: the normal-set spawn rate, the mid-task handoff and approval
cases.

Cases (live, 3 runs each): "do X in the background" starts exactly one agent; a short question starts none (spawn
rate on the normal eval set must be ~0); "split this across three" starts three isolated agents on separate files;
a new message mid-task hands off and both finish; Stop mid-agent; an approval on the agent card; a result with a
claim the receipt can't back is marked. Score per model; nothing ships that lowers the chat eval.

### E. Later

Cloud runs (the gateway's loop) and Design's Directions on the same agent loop; the overhaul's team/jobs queue
(docs/history/overhaul/05-agent-ecosystem.md) builds on B.

## Decisions (8 Dec 2026; the owner: "you choose please! What makes the most sense and think of edge cases")

1. **A message mid-task still stops the turn.** It is often a correction ("no, use the other folder"), and an
   agent carrying on the old version while the chat starts the new one is two writers on the same files. Kept as is:
   red files still go to the verifier. New: the stopped turn is kept as a **resumable stub** (its history, folder,
   files written, the step it stopped on), and the next turn can hand it to a background agent with
   `agent_start {"continue_stopped": true}`. The model decides with the new message in front of it (a correction
   means don't), which no structural rule can judge.
2. **The model gets `agent_start` and `agent` on every tool turn** (not in private chats, not on chat-only models).
   Descriptions say what the tool does, never when. Misuse is measured: spawn rate on the normal chat eval must stay
   about zero, and "in the background" cases must start exactly one.

## Edge cases and what handles them (structure, not prompt)

| Case | Handling |
|---|---|
| Chat and an agent edit the same file | File claims: a file an active agent wrote is claimed by it. A chat write (or another agent's) to a claimed file is not run; the result names the agent and says to message or stop it. Claims end when the agent ends; isolated agents claim nothing in the user's folder. |
| Two agents on one folder | Allowed for different files (claims above). `isolated: true` gives a worktree / copy; apply after review. |
| Agent starts agents | Refused in `agentExec` (depth 1), as today. |
| Correction arrives mid-task | Turn stops (decision 1); the stub is resumable only by an explicit `continue_stopped`, and a stub expires after the next turn that doesn't take it (or 30 min). |
| `continue_stopped` with nothing stopped | Not run; result says there is no stopped work. |
| Stub's red files already went to a verifier | The stub's agent takes over that verifier's gate state; the verifier is stopped, so one agent owns the files. |
| Cap reached (3 default, 6 max) | Queued, as today; the result says it is queued and at which position. |
| Plan mode | Agents are read-only, as today. Private chat: no agent tools (they keep files). |
| Chat-only model | No tools at all, so no agents. |
| Agent needs approval / asks a question while the user is away | Card on the agent; it waits (existing). Autopilot approves except catastrophic. |
| Spend cap / time budget | `Guard` stops the agent (existing). |
| App restarts or updates mid-agent | `Load` + `resumeAfterUpdate` (existing); claims are rebuilt from saved steps. |
| Result arrives while a turn is running | `Mainline` queues it until the turn ends (existing). |
| Agent's chat deleted | Agent is stopped and discarded with it. |
| Folder gone | Agent fails at once with the path in the error, not after model calls. |
| Agent claims work it didn't do | Receipt + claim check on its result, shown to the user, never sent to the model. |
| Stop on an agent | Every call through the stoppable runner; process killed within the grace. |
| Brief too thin (agent can't see the chat) | `agent_start` result echoes the brief it got; `continue_stopped` carries the real history, so no brief is needed there. |
| User asks "what are my agents doing" | `agent {"action":"list"}` (fact list: handle, state, last step, files claimed). |

## B1 time budget (8 Dec 2026)

A turn that hits its time budget in a chat that can keep agents keeps its work as a stub (`keepStubWhy`, why =
"the turn's time budget"), and its last tool result gets one fact after the last-step line: the work is kept and
`agent_start` with `continue_stopped` carries it on. The model still answers that turn (it has no tools left), and the
next turn decides, with the user's reply in front of it. The agent reads that the turn ended at the budget
(`stubLineFor`), not that a message stopped it. Not done for a stall (nothing new for 5 steps): an agent would repeat
the same steps, so the turn just answers, as before. Tests: `TestTimeBudgetKeepsStub`, `TestTimeBudgetNoAgentsNoStub`.

## Status

| Step | State |
|---|---|
| Audit | Done (this doc) |
| A. One loop | Done in 98599ca (WIP): fact-only system line, pure tools + ask_user, pure runner, receipt/claim check on results. Leftover: `agents.Orchestration` and the old loop's `dispatch_*` in app.go (unreached) |
| B. When | B1 stopped turn: done (98599ca). B1 time budget: done (8 Dec, see below). B2 `agent_start` / `agent`: done (98599ca). B3 "Run in background": done (8 Dec): right-click Send, the + menu, or Alt+Enter; `SendBackground`, `TestSendBackground`, ci/agents.test.js |
| C. UI | Mostly exists; follows B |
| D. Eval | Follows A |
| E. Later | Not started |
