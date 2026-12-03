# Pure models: strip Argus back to the model, then add back only what earns its place

**Owner decision (Finn, 2 Dec 2026):** "The app is genuinely impressive, our models are bad, we've messed up somewhere
and we keep stacking errors. Strip everything Argus in gateway and in app … Start now by removing all tools and
leaving only the model replies, this includes whatever our gateway sends it. Gateway now only acts as what serves the
models, no interference."

This is the follow-through on docs/MODEL-FIRST.md. Model-first trimmed the wrapper; this removes it, measures the
bare models, and rebuilds one layer at a time with a test that shows each layer helps.

## Why
Every bug since 0.19 got a fix in the layer nearest to it: a prompt line, a regex, a retry with an order, a guard on
the reply. Two layers did this independently (the app and the gateway), each without seeing the other's text, so one
turn could carry: Argus's persona, the lean core, agent lines, topic notes, carried-over lines, memory lines, a focus
note, the gateway's assistant rules, an identity rule, a calendar hint, a YouTube note, a pruned history, trimmed
tools, a default temperature, then a normalizer that re-asked the model with `tool_choice: required`, a markup guard
and a model-name scrub on the way back. When a reply was bad nobody could say which layer made it bad. So: none of
them, then one at a time.

## Phase 0 (shipped: app 0.29.0, gateway 0.10.0, deployed 2 Dec 2026)
**Gateway 0.10.0** (`src/pure.ts`, `PURE = true`; patch in docs/gateway/gateway-0.10.0.patch):
- Off: `insertSystem` (every server system line), `ensureAssistantRules`, `guardIdentity`, `selfMessage`,
  `addDateHint`, YouTube notes, `pruneContext`, `trimTools`, catalog tool drop, Design re-tasking, language re-route,
  `defaultTemperature`, DeepSeek thinking off, gpt-oss low effort, the tool and plain normalizers (and their forced
  retries), `markupGuard`, `scrubModel`.
- On (serving): auth, plans, quotas, model routing and failover, key rotation, `max_tokens` fitted to the model,
  usage counting, the clean SSE error frame on a broken stream.
- Rollback: Cloudflare version `4e98ef89-9d44-4f82-976e-9a5e116d0da9` is 0.9.70; or set `PURE = false` and deploy.

**App 0.29.0** (`pure.go`, `pureChat = true`):
- A chat turn sends the conversation only: the user's messages (with attached files) and the model's earlier
  replies. No system message, no persona, no tools, no topic or memory context, no notes.
- One call per turn. The reply streams as the model writes it and is saved as it came. No text guard, no
  continue/proof/verify/untested retries, no owner-name rewrite.
- No after-turn memory or skill passes (`mindAfterTurn`, `maybeReflect`). Titles still run.
- Kept: Stop, Retry, Continue on a cut reply, shrinking older turns when a chat outgrows a model's context, the model
  picker, the Direct lane and the gateway's own failover.
- Not touched yet: bot teams (`bots_run.go`), background agents and Cloud runs (server-side tools in the gateway's
  `runs.ts`/`loop.ts`), Design studio. They still use the old loop; Phase 1 decides each.
- Rollback: set `pureChat = false` in pure.go.

## Shipped in 0.29.1 (from the first live test)
- Date line (a fact), runaway-loop stop (a guard), one model per chat (routing). Nothing that tells the model how to answer.
- Live result: the date is known and no chat switched models; wrong facts and weak reasoning remain the models' own.

## Shipped in 0.29.2 (the name)
- The system line now opens with one identity sentence, "You are Argus, an AI assistant in the Argus app." (`brand.NAME`),
  then the date. It is the only system text besides the date, and it stays one message (`pureSystem` in pure.go).
- Why: with no system text a new chat asked "what's your name" answered with the provider's identity ("I'm GLM,
  trained by Z.ai"); older chats said Argus only because earlier replies in their history did. The name is a fact the
  model can't know and the user sees on every screen, so it is critical in the same way the date is.
- It names no person, owner, developer, provider or model, and gives no instruction on tone, length or
  refusals; `TestPureSystemNamesNoOneElse` keeps it that way. The gateway still adds nothing.

## Shipped in 0.30.1 (claims with no tool behind them)
- Live, 2 Dec 2026: in a chat with no tools a reply read "Let me write it… Reading it back… All four checks pass. The
  game is ready at ~/Projects/snake-game/index.html", and nothing had been written. Not the gateway (0.11.0, PURE on).
- Cause in the app: `pureHistory` dropped old tool calls and results but kept the narration around them, so earlier
  agent turns read as the model doing work with nothing in between, and it copied that. Now an assistant step that
  called a tool is left out with its call; each old turn keeps its final answer.
- The system line says, as a fact, that the chat has no tools: "No tools are connected in this chat: you can't run
  commands, read or write files, open websites or see the user's screen." It forbids nothing
  (`TestPureSystemSaysNoTools` checks it has no never/don't/must/always/should).

## Shipped in 0.31.0 (Stage 1: the terminal, one tool)

Finn, 2026-12-02: add tools back "slowly and cautiously", the terminal first. The rules for every tool from here:

1. One tool (or one small group) per release, on the pure path. The old agent loop, find_tools and the memory and skill passes stay off.
2. Tools go through the provider's native tool field. The system line names what is sent, as a fact, and changes only when the tools sent change.
3. A call and its result stay together in the history; narration with no call behind it is dropped.
4. A turn with no call costs one model call. At most 8 a turn.
5. The composer's approval switch (Ask / Auto / Full access) decides what asks first; `tools.Blocked` never runs.
6. A fake that gets through is flagged ("No command ran this turn"), not run.
7. Every model gets one tool check when it becomes the chat model (native / text / chat only).
8. Every turn with tools is logged locally (`tool-usage.jsonl`): the data for tool picking later.

Next stages, one release each, only after the last has run cleanly in real chats: read files (file_read, file_list, file_search, shipped 0.32.1) → write files (shipped as the 0.34.0 candidate) with a diff to approve (file_write, file_edit) → long jobs (job_log, job_input, job_stop, shipped as the 0.35.0 candidate) → git, run_code, install_tool → web and memory. find_tools or a small tool-picking model comes back only past about 15 to 20 tools, as a soft filter on top of an always-loaded core, measured against the usage log first (right tool in the top 5 at least 95% of the time).

## Shipped in 0.32.2 (one no holds for the turn)

After the user declines a command card, later commands in that turn that would ask get the fact "declined earlier in this turn" and no card. Reads still run. The next message asks again.

## Shipped in 0.32.1 (Stage 2: reading files)

file_read, file_list and file_search beside run_shell, under the Stage 1 rules. They only read, so they run without asking in every mode (Ask included) and in Plan mode. The system line names all four, one clause each. Other agents' names (read_file, cat, view, ls, glob, grep …) and argument shapes are mapped in code. Results are facts: a long file is cut at a line with the next offset stated. `pureFilesOn = false` is 0.31.0. A Stop now folds a waiting approval card to "Stopped".

## Shipped in 0.34.0 candidate (Stage 3: writing files, and a loop guard)

file_write (create or replace) and file_edit (one exact match, or nothing is written and the result says why) join the Stage 2 set, under the Stage 1 rules (`pure_writes.go`, `pureWritesOn`). Writes ask in Ask and Auto, with a unified diff on the card and no "Always allow". Full access writes without asking, and Plan mode answers "Not written: Plan mode." A declined write or command holds for the rest of the turn. The system line names six tools, one clause each. Other agents' names (write_file, edit_file, str_replace, str_replace_editor …) and argument keys are mapped in code.

The loop guard (`loopguard.go`) is a code guard with fact results. Within a turn, the 3rd call to the same tool with arguments at least 85% alike runs and gets "[Same as N earlier calls this turn (~NN% alike).]". The 6th doesn't run ("Not run: this call matches 5 earlier calls this turn."). The screen shows a quiet "Loop guard" row. No instruction text was added anywhere, and the gateway is unchanged. VERSION stays 0.33.0 until Finn says.

Next stage: long jobs (job_log, job_input, job_stop).

## Shipped in 0.35.0 candidate (Stage 4: long jobs)

job_log, job_input and job_stop join the Stage 3 set under the Stage 1 rules (`pure_jobs.go`, `pureJobsOn`; off is the 0.34.0 candidate set exactly, run_shell's description included). They act on the old loop's job list (`Env.Jobs`, `internal/tools/shell.go`), so a pure chat's jobs show in the Overview's Background Tasks and on the Jobs page and stop when the app quits. Each chat sees only the jobs it started (owner `chat:<id>`); another chat's job id reads "No job 7 in this chat."

- **run_shell keeps long commands as jobs.** A server (the old loop's `LooksLikeServer` test) starts as a job and the turn gets its id once it prints its address, or after 15 seconds. Any other command still running after 60 seconds keeps running as a job instead of being killed (`tools.Jobs.RunOrKeep`). A call with `background`/`run_in_background` true starts as a job after 2 seconds. The result is a fact: "Job 2 started: npm run dev. It is running (3s) and serves on http://localhost:5173. First output: …" or "Job 3 started: make build was still running after 60 seconds, so it keeps running. Output so far: …". A command that ends in time is the 0.34.0 result. Inside a selected Linux instance run_shell keeps 0.34.0's path.
- **job_log(id, [lines])**: "Job 2 is running (4m12s). Last 40 lines: …", "Job 2 exited with code 1. Last line: …", "Job 2 was stopped. No output.", and with no id "Jobs in this chat: …" or "No jobs in this chat." Never asks, Plan included.
- **job_input(id, text)** writes a line to stdin and returns "Sent 1 line to job 2. Output since: …" (or "No new output within 1.5s."). Input can do anything, so it asks like a command: Ask and Auto show a card naming the job, Full access sends, Plan answers "Not sent: Plan mode." Declined: "Not sent: the user declined this input." No "Always allow".
- **job_stop(id)**: "Stopped job 2.", "Job 2 had already exited with code 0." It ends only a job this chat started, so it never asks, Plan included.
- **Names**: get_output, read_output, check_job, bash_output, kill_shell, kill, stop_job, send_input, write_stdin, process_input and more, with the argument keys id, job_id, shell_id, bash_id and pid ("shell_2" reads as 2), are mapped in code.
- **The system line names nine tools**, one clause each, as facts; run_shell's clause says it returns a job's id when it is a server or still runs after 60 seconds.
- **Loop guard and polling** (a code fact in `loopguard.go`): two job_log calls count as alike only when what they would read is the same (each job's state, exit code and output; the clock isn't part of it). So polling a job whose output moved isn't a repeat; polling a silent job counts like any other repeat (noted at the 3rd, not run at the 6th).
- **Steps**: "Started the dev server · job 2", "Started job 3", "Read job 2's output", "Sent input to job 2", "Stopped job 2"; "Didn't read job 7's output · No such job". Background Tasks now counts each job once (it counted two lines per job).

**Owner decision (Finn, 2 Dec 2026): one declined change holds both kinds for the rest of the turn.** After the user declines a write or a command, the next write or command that would ask in the same turn gets no card, whichever kind it is, because run_shell can write files too (`echo … > file`). Stage 4 counts job input as a command: a declined command holds input, and declined input holds commands and writes ("Not run: the user declined input to a job earlier in this turn (…)"). The next message asks again.

VERSION stays 0.33.0 until Finn says.

## Shipped in 0.36.0 candidate (Complete Pure Toolset)

Every Argus Desktop tool — plus five newly added desktop tools (`clipboard`, `show_image`, `home_board`, `design_tool`, `project_tool`) — is now available inside the pure turn (`pure_catalog.go`, `pure_exec.go`, `pure_newtools.go`, `internal/tools/clipboard.go`; `pureMoreOn = false` restores the 0.35.0 9-tool `pureJobSet()`):

- **Tier 1 (always sent in `pureSet()`, 22 tools):** Stage 1–4 (`run_shell`, `file_read`, `file_list`, `file_search`, `file_write`, `file_edit`, `job_log`, `job_input`, `job_stop`) plus `git`, `run_code`, `install_tool`, `web_search`, `fetch_page`, `browser`, `memory_search`, `memory_save`, `forget`, `read_screen`, `see_screen`, `clipboard`, and `find_tools`.
- **Tier 2 (full Argus catalog, 56+ tools + dynamic OAuth/MCP connectors):** enabled on demand by `find_tools` (available on the very next step of the same turn) or called directly by name/alias. Active isolated Linux workspaces auto-expose `terminal_env`, and connected accounts/MCP servers auto-expose `connector_tools`.
- **Facts only, strict safety:** Every schema description and `pureToolsLine` clause states only facts (no instructions). Plan mode allows only read-only actions, private chats omit and refuse persistent tools, Ask / Auto / Full access + `turnDeclines` govern every side-effecting tool, and `tools.ImageSink` delivers tool screenshots to the next step.

## Shipped in 0.37.0 candidate (Clerk documents, part 1: reading them)

The first batch of the tools Argus still needed: the Clerk (admin) domain's documents. `internal/docs` reads
them with the standard library only, and `internal/tools/docs.go` registers the tools; no prompt text and no
gateway change.

- **`pdf_read`**: a PDF's text page by page from its content streams (zlib/deflate or plain), `pages` for a
  range; a scan says it is a picture and a custom font encoding is flagged in a Note. `docx_read`: Word body
  text with tab-separated table cells. `xlsx_read`: sheet names, then rows with stored values and styled dates
  as dates. `ocr`: an image's text through `internal/ocr`, with its size and main colours.
- All four are Tier 2 (on demand via `find_tools` or a direct call), read-only for Plan mode (`pure_exec.go`
  `pureCatalogReadOnly`), and never ask: they run in Ask, Auto, Full access and Plan, private chats included.

## Shipped in 0.38.0 candidate (Clerk documents, part 2: writing them)

The writing side of the Clerk (admin) documents. `internal/docs/write.go` builds new Word and Excel files and
refills a PDF's form fields, all with the standard library only; `internal/tools/docs_write.go` registers them.

- **`docx_write`** — create or replace a Word document: each line of text is a paragraph (blank lines keep the
  spacing) and `title` is a heading at the top. Returns the path and how many paragraphs it wrote. Replacing an
  existing file asks first with the text change as a unified diff on the card.
- **`xlsx_write`** — create or replace an Excel workbook with one sheet: `rows` is the sheet as lines of
  tab-separated cells, a cell that is a number is stored as a number. Returns the path, sheet name and how many
  rows it wrote. Asking is the same way as `docx_write`.
- **`pdf_fill`** — fill a PDF's text form fields and save the file, with `/NeedAppearances` set so a viewer draws
  the new values. `values` is one field per line as `name=value` or `name: value`; it returns the fields it set and
  the names the form doesn't have. It asks first with the current vs new field values as a unified diff.
- **Safety.** All three change a file, so each asks in Ask and Auto with a unified diff on the approval card, Full
  access writes without asking, and Plan mode answers "Not run: Plan mode." A declined write or fill holds for the
  rest of the turn. No prompt text was added anywhere, and the gateway is unchanged.
- **Wiring.** All three are in the tool table (`internal/tools/docs_write.go`), in `find_tools` groups (`select.go`),
  in the pure catalog's Tier 2 (`pure_catalog.go`), and counted as read-only for Plan when they don't apply
  (Plan answers "Not run: Plan mode." for them), with step labels in `frontend/dist/steps.js`. Deleting the result
  of `docx_write` falls back to the file page's after-save scan because the product is indistinguishable from the
  user's view.
- **Tests.** `internal/tools/docs_write_test.go` checks the tool table, the `find_tools` placement and a `.docx`,
  `.xlsx` and a filled PDF through `Run`; `pure_catalog_test.go` checks the three are in the pure catalog and do not
  run in Plan. The `write.go` code is covered by explicit object-stream and layout checks in `internal/docs` on the
  real fixtures in `/tmp/pdftest`.

## Phase 1: measure the bare models (next)
1. A fixed eval set (about 40 prompts from real failures: unknown names like "Muse Wonder", date questions, follow-ups
   with "it", long chats, code asks, non-English) run against every model in the chat lineup, gateway pure, app pure.
2. Record per model: answer quality (graded against a reference), first-token time, failures. Drop the models that
   are bad with nothing in the way. Keep the result in docs/testing/pure-baseline.md.
3. Decide per surface (bots, background agents, Cloud runs, Design) whether it goes pure now or waits for Phase 2.

## Phase 2: add back, one layer per release, each with a before/after eval
Order (smallest and most useful first). A layer ships only when the eval shows it helps and nothing it touches got
worse; otherwise it stays out.
1. **Facts, not rules**: one short system message with the date/time and the user's name. No instructions.
2. **One tool: web_search**, with a plain schema. No prompt text about when to use it.
3. **Files and shell** (read/write/run) behind the existing approval cards (structure, not prompt).
4. **Memory** as a tool the model calls (recall/remember), not lines injected every turn.
5. **Topic context**: only if long chats measurably fail without it.
6. **Background agents, bots, Design**: each on the same loop, its own tools only.
Never re-added without new evidence: persona/voice blocks, rules in capitals, keyword routing, forced `tool_choice`,
reply-rewriting regexes, gateway-side system text, gateway-side normalizers.

## Rules while this runs
- The gateway serves models; it never writes to a request or a reply. A client that wants something says so itself.
- One place per behaviour: if the app does it, the gateway does not, and the reverse.
- Every add-back names the failure it fixes and the eval line that proves it.

## 0.33.0: "Always allow" for similar commands
A command card can save a rule: the program plus its subcommand (`npm test`), or the program alone (`ls`). A rule covers any command that starts with those words. Rules apply everywhere, in Ask and Auto, and Settings › Behaviour lists them with add and remove. Code guards: a rule never covers chains, pipes, redirects, `$(…)`, multi-line or blocked commands. Shells, interpreters, sudo, deleters and fetchers never get a rule. Plan mode still wins. No prompt text changed. See `allowrules.go` and `allowrules_test.go`.
