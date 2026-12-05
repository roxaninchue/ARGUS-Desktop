# Lean prompt (Desktop 0.26.5)

The prompt side of the lean harness. docs/LEAN-TOOLS.md (0.22) did it for tools. This does the same for the system
prompt, after Argus Android's lean turn (`LeanTurn.PROMPT`, about 1.2k chars, byte-identical every turn).
The rule behind it: docs/MODEL-FIRST.md.

## What a chat turn's prompt holds
| Part | What | Where |
|---|---|---|
| Shared persona | the voice shared by every Argus app (first system message, from the site, bundled v1) | `internal/persona` |
| Lean core | identity, HOW YOU WORK (find_tools, load_skill, recall, this PC's shell, look before you change, parallel calls, step lines, unknown names, `[Continue]`), the verify rule, the focus line | `leanCore` in app.go, `tools.VerifyRule`, `focusLine` |
| About you, phone | what Argus is and its apps; a paired phone | `aboutYou`, `pair` |
| Personality | only a custom one (the default is the shared persona's voice) | `personality()` |
| Answer shape | cards, rich replies, follow-ups: how the app draws a reply | `answerShape`, `replyExtras` |
| Mode, low data, style, model | facts about this session | `modeLine`, `lowDataLine` |
| Visual work | one line on a plain turn, or Design's rules, Views and studio on a design turn | `visualLine`, `designRules()`, `openViewLine`, `studioPrompt` |
| Project, PC profile, folder | facts about this computer and project | `systemStableFor` |
| Accounts, skills, learning | connected accounts, the skills that match, memory and skill rules | `conn.PromptBlock`, `tools.SkillsFor`, `learnRules` |
| Agents | BACKGROUND AGENTS / SPECIALISTS, once this chat has one | `agentLines` |
| Live tail | workspace, memory block, local time | `systemLive` |

A design turn is the Design tab, a design's own chat, or a `[Design edit]` message. The chat also moves to Design
once `open_view` opens it, and the next step brings Design's rules.

## Rules for one kind of work live with its tool
| Rule | Rides on | Const |
|---|---|---|
| Tidying, sorting, de-duplicating files | `file_inventory` | `tools.TidyRule` |
| Numbers from the user's data | `csv_report`, `run_code` | `tools.DataRule` |
| Helper scripts and packages out of the user's folders | `run_code` | `tools.ScratchRule` |
| Combining skills, saving the glue | `load_skill` | `tools.SkillsRule` |
| When to start a background agent / specialist | `dispatch_agent`, `dispatch_specialist` | their descriptions |

A tool's description reaches the model with the tool (core every turn, the rest once `find_tools` turns it on),
which is when that work starts.

## Budget
`lean_prompt_test.go` caps a plain chat turn's stable prompt at 9,000 characters on the bare test machine. It was
about 16.5k in 0.26.4 and is about 8k now. Adding to the core needs a reason written here. A rule for one kind of
work goes with its tool or skill. The test also checks that the stable part is byte-identical between calls, so
provider prompt caches hit.

## Phone check (for the owner)
1. "hi": a short, warm reply, no stray offers, follow-up chips under it.
2. "tidy my Downloads": Argus finds file_inventory, plans, asks once, then trashes in one call (TidyRule).
3. "Which products made me the most money last month?" with a CSV: csv_report first, the figures in the short answer.
4. "make me a poster for a bake sale": open_view first, then Design's rules (folder under designs, placeholders).
5. "list the files in ~/Documents": file_list without a forced tool call.
