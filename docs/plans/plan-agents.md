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
   - A new message while a turn works: today the turn stops and only red files go to a verifier. Proposal: the
     unfinished turn itself moves to a background agent with its history so far, and the chat answers the new
     message at once. The agent's result comes back into the chat. (Owner decision 1.)
   - A turn that reaches the progress budget (stall 5 / 30 min) hands the rest to an agent instead of ending.
2. **By the model, through a tool it is offered every turn**: `agent_start` (brief, folder, `isolated` for
   parallel code work in a worktree) and one `agent` tool for list / message / stop / apply. Plain descriptions of
   what the tool does, no "only when". Two tools, not nine, to keep the count down.
3. **By the user**: "Run in background" on a message (the send button's menu) starts an agent with that message as
   the brief.
- Depth stays 1: agents can't start agents (today's rule, kept as structure in `agentExec`).

### C. What the user sees

- The agent card in the chat (exists, `agents.js`), live steps, approvals and questions on the card.
- The result lands in the chat as Argus's message, with the receipt under it.
- The rail lists running agents across chats; Stop / Resume / Discard as today.

### D. The eval is the gate

Cases (live, 3 runs each): "do X in the background" starts exactly one agent; a short question starts none (spawn
rate on the normal eval set must be ~0); "split this across three" starts three isolated agents on separate files;
a new message mid-task hands off and both finish; Stop mid-agent; an approval on the agent card; a result with a
claim the receipt can't back is marked. Score per model; nothing ships that lowers the chat eval.

### E. Later

Cloud runs (the gateway's loop) and Design's Directions on the same agent loop; the overhaul's team/jobs queue
(docs/overhaul/05-agent-ecosystem.md) builds on B.

## Needs the owner

1. Mid-turn message: move the whole unfinished turn to a background agent (proposal), or keep today's stop +
   verifier-for-red-files only?
2. Should the model get `agent_start` on every turn (and we measure how often it misuses it), or only the app and
   the user start agents for now?

## Status

| Step | State |
|---|---|
| Audit | Done (this doc) |
| A. One loop | Next |
| B. When | Waiting on owner decisions 1 and 2 |
| C. UI | Mostly exists; follows B |
| D. Eval | Follows A |
| E. Later | Not started |
