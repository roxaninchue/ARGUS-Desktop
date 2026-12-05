# Model-first: build the system around the model

**Owner rule, from Argus Android (16 Nov 2026), adopted for Desktop in 0.26.5. It applies to everything built in
this repo, by any person or agent.**

> Unlike previous versions of the app, where we tried to force the model: none of that. We build the system around
> the model, not put in contradictory instructions and try to bend every model.

Desktop grew the same way Mobile did. Each bug got a prompt rule or a regex. By 0.26.4, a plain chat turn sent about
16.5k characters of stable prompt plus about 2.4k of agent rules every turn. Design, file-tidying and CSV rules rode
along on "hi", beside a second personality block. A keyword regex on the user's words (`actionIntent`) forced
`tool_choice: "required"` on the first step. The gateway then added its own rulebook and a second keyword check of
its own on top. The models looked dumb because of what was wrapped around them.

## Do
- **Give the model the user's words as they are, in order, with what it needs to act:** the conversation, the tools
  with clear schemas, the results, and facts about the situation.
- **Let the model decide what a message means:** a stop, a correction, a new ask, a search, or small talk.
- **Guarantee behaviour with structure, not prompt orders:** approval cards, the Stop button, step budgets, the
  proof check on claims, undo for file moves, the Trash instead of delete.
- **Keep prompt text short, factual and consistent.** Describe the tools, the user and the situation. If two lines can
  pull in different directions, delete one.
- **Put a rule for one kind of work where that work starts:** the tool's description or a skill (docs/LEAN-PROMPT.md).
- **When a model gets something wrong, first fix what it was given** (missing context, a confusing tool result, a bad
  schema, a contradictory line). Add a rule only as a last resort, and then in the tool or skill it concerns.

## Don't
- Regex or keyword routers that decide intent before the model reads the message in the main chat ("google X" goes
  to search, "run X" forces a tool call, "is this chit-chat?" lanes).
- `tool_choice: "required"` or a forced function picked from the user's wording.
- Prompt lines in capitals or absolutes added to override a behaviour (ALWAYS, NEVER, EVERY, MUST). `TestModelFirst`
  checks the lean core, Design's rules and the work rules.
- Rules that contradict each other or the model's own judgement, or that are tuned to bend one particular model.
- Hiding the user's words from the model or rewriting them before it sees them. Gateway 0.9.55 stopped the gateway
  dropping earlier turns. 0.9.56 stopped its rulebook and keyword tool-forcing for Argus apps.

## Still fine (structure, not mind-reading)
- Safety and permission gates that don't guess intent: approvals, the secrets vault, the owner guard.
- Exact, explicit UI actions: buttons, Stop, chips the user taps, `[Continue]` and `[Design edit]` messages the app
  writes.
- Checks on the model's **output** with structure behind them: a reply that claims work while no tool ran is sent
  back once (`claimsDone`, intent.go), tool syntax written as text is run or held back, an untested change is sent to
  be tested.

## What 0.26.5 changed
| Before | Now |
|---|---|
| `actionIntent` forced `tool_choice: "required"` on step 1 | Removed. The model picks its tools (`TestRunRecoversTextToolCall` pins it) |
| About 16.5k-char stable prompt, the same for every turn | About 8k for a plain chat (`leanBudget` 9,000 in lean_prompt_test.go) |
| Design, Views and studio rules every turn | Only on a design turn (Design tab, a design's chat, `[Design edit]`); others get one VISUAL WORK line |
| Tidy, CSV, scratch-file and skill-combining rules every turn | In the descriptions of `file_inventory`, `csv_report` and `run_code`, `load_skill` (internal/tools/workrules.go) |
| BACKGROUND AGENTS and SPECIALISTS blocks every turn | When to use them is in `dispatch_agent` / `dispatch_specialist`; the blocks show once this chat has one |
| Default PERSONALITY beside the shared persona (two voices) | Only the shared persona; a custom personality still applies |

## What 0.26.6 changed
| Before | Now |
|---|---|
| `bgAction` (actionIntent + questionCue regex) sent "do something" turns to an ack-and-background Cloud run | Every chat turn streams. Long work goes to a background agent when the model or the user asks (`dispatch_agent`). The run route stays behind `chatRuns` (off) for saved runs and its tests |
| `gaveUpUnknown` regex on the reply ("I don't know X", "want me to search?") wiped the reply and sent it back to search | Removed. The lean core tells the model to web_search what it doesn't recognize |

Trade-off: an action turn no longer survives closing the app mid-turn. A background agent does, and the model can
start one.

## What 0.26.7 changed
| Before | Now |
|---|---|
| Nothing told the model when it had enough; the verify rule asked for tests "until it passes", from a new shell in another folder, and a try of every looked-up fact | A "take the direct route" line in the lean core; the verify rule asks for one check that shows it. Prompt and tool descriptions only, no new guard or route |
| `web_search` said "then fetch_page the best links" on every search | Answer from snippets when they're enough, else one or two links |

## What 0.27.2 changed
| Before | Now |
|---|---|
| The model was told to save as it goes, while three background passes saved the same facts too | Saving is automatic after the turn (one pass that sees what is saved); the model saves only when asked, and `forget` is in its core tools. Plumbing and prompt text; no rule forces a tool |
| One shared word could move a message into the wrong topic | The topic judge decides when the words are mostly new; its prompt says a shared word is not the same subject |

## What 0.27.1 changed
| Before | Now |
|---|---|
| A busy picked model ended the turn with "Argus Cloud is busy" | The pick gives way to Auto in the same call, then one more round; plumbing only, the model's choices are untouched |

## What 0.27.0 changed
| Before | Now |
|---|---|
| Reads ran together; every command waited for the one before it, and the model waited for the slowest call | Calls of one reply start together; after 8 s the results that are in go back. The model decides to go on or `wait_for_calls`; a late result comes with what it did meanwhile. Structure only: no rule tells it which to pick |

## Still open
- `actionIntent` still gates the proof check (a "Done" with no tool behind it) and the keyless plain fallback. This
  is a check on output with structure behind it, so it is kept for now.
- `privacy.AsksOwner` holds an owner question's reply for the owner guard.
- `bgAction` and `bgrun.LocalAck` are dormant behind `chatRuns`. Delete them after the owner's phone check if nobody
  misses the ack-and-background route.
- The weather and fresh-info lines (weather_app.go) are still in every turn.
