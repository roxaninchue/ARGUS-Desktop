# Lean tools (Desktop 0.22, ported from Argus Mobile's lean harness)

> **Old loop only (12 Dec 2026).** Chat turns run on the pure chat (`pureChat = true`, pure.go), which sends every
> tool and has `find_tools` off (`pureLookupOn = false`, pure_lookup.go). This page describes the old turn loop and
> the Cloud-run path (`chatRuns = false`, runs_app.go); neither runs in a chat today.

Owner rule (the owner, Mobile 2026-11-24, Desktop 2026-11-26): don't add tools to every turn. Every tool in a turn's
list costs input tokens on every step, slows the first token and makes smaller models choose worse. New features put
their tools in the **tool table**; the model finds them with `find_tools` when a request needs them.

## What a turn sends
| Part | What | Where |
|---|---|---|
| Core (15) | `run_shell`, `file_read`, `file_write`, `file_edit`, `file_list`, `file_search`, `web_search`, `fetch_page`, `job_log`, `memory_search`, `memory_save`, `forget`, `search_chat`, `load_skill`, `find_tools` (`remember`/`recall` hidden since 0.27.2: one memory store) | `internal/tools/select.go` `core` |
| Always added | `get_weather` (Mobile put weather back in its core after a regression), the main agent tools, connector meta tools | `app.go`, `runs_app.go` |
| Turned on | what `find_tools` (or a call by exact name) turned on in this chat | argus.db `active_tools` |
| Prompt pointer | one fixed `MORE TOOLS` line: no list of names, the same text every turn, so provider prompt caches hit | `tools.ExtraLine` |

The tool table is argus.db's tools index (`tools.SyncIndex`, FTS): every registered tool, including the ones that left
the core in 0.22: `git`, `forget`, `notify`, `open_view`, `about_argus`, `memory_update`, `read_turn`, `read_artifact`,
`update_brief`, `update_argus`. `find_tools` with an exact tool name turns that tool on first, so a prompt line that
names a table tool still works.

## Cloud runs
A run's tool list is set when it starts. When `find_tools` (or `connector_tools`) runs inside a run, the desktop sends
the tools it turned on with the tool results (`POST /v1/runs/{id}/tool_results` with `tools`, gateway 0.8.41+), and
the run can call them from its next step (`runNewTools` in `runs_app.go`, `bgrun.Follower.NewTools`). This replaced
the 0.19.14 keyword pre-activation (a regex on ".csv" that turned `csv_report` on): no keyword routing.

## Cloud tools in runs (gateway 0.9.44)
A Cloud run's create carries `argus_cloud_tools: ["web_search", "fetch_page"]` (`runCloudTools`), and the gateway runs
those two itself inside the run, with the same runners, charging and rate limits as Mobile's cloud tool loop. A search
or page read no longer round-trips through the PC. An older gateway ignores the field and sends them here as before.
`find_tools` and `load_skill` stay on the desktop: the gateway's catalog and skill bodies are Mobile's.

## The rule
1. Do not add to `core`. Growing it needs the owner's go, recorded here with the date.
2. Register the tool (`tools.Register`) and stop there: registration puts it in the tool table.
3. Write the description for search: start with what the user would say it's for, use the words people use, keep it
   short. No "ALWAYS" / "MUST", no routing instructions.
4. One tool per area with an `action` enum rather than one tool per verb.
5. No keyword routing: no regex on the user's text that picks a tool or turns one on.
6. No prompt text per tool. What the model needs to know goes in the tool's description or a skill (`load_skill`).
   Since 0.26.5 that includes the work rules that used to sit in every prompt (docs/LEAN-PROMPT.md).

## Approved exceptions
None yet.

## Next
- `remember`/`recall` (argus.db memories) and `memory_search`/`memory_save` (the mind) are both core while both memory
  systems are live; folding them into one pair would bring the core to 14.
