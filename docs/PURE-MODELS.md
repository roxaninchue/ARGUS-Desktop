# Pure models: strip Argus back to the model, then add back only what earns its place

**Owner decision (the owner, 2 Dec 2026):** "The app is genuinely impressive, our models are bad, we've messed up somewhere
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
**Gateway 0.10.0** (`src/pure.ts`, `PURE = true`; patch in docs/history/gateway/gateway-0.10.0.patch):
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
- It names no person, owner, developer, provider or model; `TestPureSystemNamesNoOneElse` keeps it that way. The
  identity sentence itself gives no instruction on tone, length or refusals; the voice that follows it since 0.39.1
  (`pureVoice`, and `pureToolVoice` beside the tools since 13 Dec 2026) does describe tone and reply length. The gateway
  still adds nothing.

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

The owner, 2026-12-02: add tools back "slowly and cautiously", the terminal first. The rules for every tool from here:

1. One tool (or one small group) per release, on the pure path. The old agent loop, find_tools and the memory and skill passes stay off.
2. Tools go through the provider's native tool field. The system line names what is sent, as a fact, and changes only when the tools sent change.
3. A call and its result stay together in the history; narration with no call behind it is dropped.
4. A turn with no call costs one model call. At most 8 a turn.
5. The composer's approval switch (Ask / Auto / Full access) decides what asks first; `tools.Blocked` never runs.
6. A fake that gets through is flagged ("No command ran this turn"), not run.
7. Every model gets one tool check when it becomes the chat model (native / text / chat only).
8. Every turn with tools is logged locally (`tool-usage.jsonl`): the data for tool picking later.

Next stages, one release each, only after the last has run cleanly in real chats (memory shipped as the 0.38.0 candidate): read files (file_read, file_list, file_search, shipped 0.32.1) → write files (shipped as the 0.34.0 candidate) with a diff to approve (file_write, file_edit) → long jobs (job_log, job_input, job_stop, shipped as the 0.35.0 candidate) → git, run_code, install_tool → web and memory. find_tools or a small tool-picking model comes back only past about 15 to 20 tools, as a soft filter on top of an always-loaded core, measured against the usage log first (right tool in the top 5 at least 95% of the time).

## Shipped in 0.32.2 (one no holds for the turn)

After the user declines a command card, later commands in that turn that would ask get the fact "declined earlier in this turn" and no card. Reads still run. The next message asks again.

## Shipped in 0.32.1 (Stage 2: reading files)

file_read, file_list and file_search beside run_shell, under the Stage 1 rules. They only read, so they run without asking in every mode (Ask included) and in Plan mode. The system line names all four, one clause each. Other agents' names (read_file, cat, view, ls, glob, grep …) and argument shapes are mapped in code. Results are facts: a long file is cut at a line with the next offset stated. `pureFilesOn = false` is 0.31.0. A Stop now folds a waiting approval card to "Stopped".

## Shipped in 0.34.0 candidate (Stage 3: writing files, and a loop guard)

file_write (create or replace) and file_edit (one exact match, or nothing is written and the result says why) join the Stage 2 set, under the Stage 1 rules (`pure_writes.go`, `pureWritesOn`). Writes ask in Ask and Auto, with a unified diff on the card and no "Always allow". Full access writes without asking, and Plan mode answers "Not written: Plan mode." A declined write or command holds for the rest of the turn. The system line names six tools, one clause each. Other agents' names (write_file, edit_file, str_replace, str_replace_editor …) and argument keys are mapped in code.

The loop guard (`loopguard.go`) is a code guard with fact results. Within a turn, the 3rd call to the same tool with arguments at least 85% alike runs and gets "[Same as N earlier calls this turn (~NN% alike).]". Until 9 Dec 2026 the 6th didn't run ("Not run: this call matches 5 earlier calls this turn."); since then nothing is held: every similar call runs with that line (owner: "remove the cancelling of the commands"), and since 11 Dec a repeat whose result is new counts as progress and gets no line. The stall wrap-up (`pureStallSteps`) went from 5 to 15 steps with nothing new the same day. The screen shows a quiet "Loop guard" row. No instruction text was added anywhere, and the gateway is unchanged.

Next stage: long jobs (job_log, job_input, job_stop).

## Shipped in 0.35.0 candidate (Stage 4: long jobs)

job_log, job_input and job_stop join the Stage 3 set under the Stage 1 rules (`pure_jobs.go`, `pureJobsOn`; off is the 0.34.0 candidate set exactly, run_shell's description included). They act on the old loop's job list (`Env.Jobs`, `internal/tools/shell.go`), so a pure chat's jobs show in the Overview's Background Tasks and on the Jobs page and stop when the app quits. Each chat sees only the jobs it started (owner `chat:<id>`); another chat's job id reads "No job 7 in this chat."

- **run_shell keeps long commands as jobs.** A server (the old loop's `LooksLikeServer` test) starts as a job and the turn gets its id once it prints its address, or after 15 seconds. Any other command still running after 60 seconds keeps running as a job instead of being killed (`tools.Jobs.RunOrKeep`). A call with `background`/`run_in_background` true starts as a job after 2 seconds. The result is a fact: "Job 2 started: npm run dev. It is running (3s) and serves on http://localhost:5173. First output: …" or "Job 3 started: make build was still running after 60 seconds, so it keeps running. Output so far: …". A command that ends in time is the 0.34.0 result. Inside a selected Linux instance run_shell keeps 0.34.0's path.
- **job_log(id, [lines])**: "Job 2 is running (4m12s). Last 40 lines: …", "Job 2 exited with code 1. Last line: …", "Job 2 was stopped. No output.", and with no id "Jobs in this chat: …" or "No jobs in this chat." Never asks, Plan included.
- **job_input(id, text)** writes a line to stdin and returns "Sent 1 line to job 2. Output since: …" (or "No new output within 1.5s."). Input can do anything, so it asks like a command: Ask and Auto show a card naming the job, Full access sends, Plan answers "Not sent: Plan mode." Declined: "Not sent: the user declined this input." No "Always allow".
- **job_stop(id)**: "Stopped job 2.", "Job 2 had already exited with code 0." It ends only a job this chat started, so it never asks, Plan included.
- **Names**: get_output, read_output, check_job, bash_output, kill_shell, kill, stop_job, send_input, write_stdin, process_input and more, with the argument keys id, job_id, shell_id, bash_id and pid ("shell_2" reads as 2), are mapped in code.
- **The system line names nine tools**, one clause each, as facts; run_shell's clause says it returns a job's id when it is a server or still runs after 60 seconds.
- **Loop guard and polling** (a code fact in `loopguard.go`): two job_log calls count as alike only when what they would read is the same (each job's state, exit code and output; the clock isn't part of it). So polling a job whose output moved isn't a repeat; polling a silent job counts like any other repeat (noted at the 3rd; since 9 Dec 2026 it is never held, it backs off and runs).
- **Steps**: "Started the dev server · job 2", "Started job 3", "Read job 2's output", "Sent input to job 2", "Stopped job 2"; "Didn't read job 7's output · No such job". Background Tasks now counts each job once (it counted two lines per job).

**Owner decision (the owner, 2 Dec 2026): one declined change holds both kinds for the rest of the turn.** After the user declines a write or a command, the next write or command that would ask in the same turn gets no card, whichever kind it is, because run_shell can write files too (`echo … > file`). Stage 4 counts job input as a command: a declined command holds input, and declined input holds commands and writes ("Not run: the user declined input to a job earlier in this turn (…)"). The next message asks again.

VERSION moves only when the owner says.

## Shipped in 0.36.0 candidate (Stage 5: git, run_code, install_tool)
See `pure_stage5.go`'s header and the CHANGELOG.

## Shipped in 0.37.0 candidate (Stage 6: web)
web_search and fetch_page (`pure_web.go`, `pureWebOn`). Both only read, so they never ask, Plan included, except a fetch of a page on this computer or its network, which asks like a command. Results are facts. See the CHANGELOG.

## Shipped in 0.38.0 candidate (Stage 7: memory)
recall, remember and forget (`pure_memory.go`, `pureMemoryOn`) on mind.db, now typed records with a source, dates, expiry and status (`internal/mind/records.go`) and a write policy in code (`internal/mind/policy.go`). Nothing from memory is injected; the model reads it only through recall, whose lines come labelled as stored data. recall never asks; remember and forget ask like writes (Ask and Auto), Full access writes, Plan writes nothing. remember confirms, merges or supersedes (history kept) and says which; forget deletes a line with its history. See the CHANGELOG for how each of the owner's four memory goals is met, and what is not in this stage.

## Shipped in 0.39.x candidate (Stage 8: the built-in browser, and the page's own API)
The owner, 2026-12-04: "Okay let's continue with tools please", then the design: "a small set of plain per-step browser tools (open, read page as text, click, type, screenshot if vision, close — smallest useful set). ADD direct API calls only where possible and safe." (A batched-steps tool was proposed in between and dropped before any of it was written.) `pure_browser.go`, `pure_browser_api.go`, `pureBrowserOn`; off is the 0.38.0 candidate set exactly.

- **Seven tools** on the old loop's built-in browser (browser_app.go: the native webview, or the Chrome-family browser with its live view). Pages come back as text with numbered elements; clicks and typing name an element by number. The user watches in Overview › Browser and can Take over; a call then waits for Hand back or Stop.
  - `browser_open(url)`, `browser_read(full)`, `browser_close()`: never ask, except a page on this computer or its network, which asks like fetch_page (Ask and Auto show a card, Full access opens, Plan answers "Not opened: Plan mode."). A yes covers that host for the rest of the turn. A page the tools land on (redirect, link) that is local and not said yes to is withheld or asked for.
  - `browser_click(ref)`, `browser_type(ref, text, submit)`: what asks is read off the element in code (browserElJS → browserRisk), never from what the model says: a submit of a POST form, a sign-in form (password field), typing into a password field, Enter that would send (a POST form, a box outside any form), or an element whose name reads as buy/pay/order/post/send/delete/subscribe/book/sign in (browserRiskWords). Those ask like a command in Ask and Auto, run in Full access, and don't run in Plan. Every other click or typing (links, menus, checkboxes, a GET or search form) never asks. A password never shows on the card.
  - `browser_screenshot()`: sent only when the chat's model takes pictures. The picture rides in the next request only, right after its result, and is never saved. No second model describes it.
  - `browser_api(url?, method?, body?)`: with no url, the XHR/fetch requests the page made to its own site (method, path, status, type, JSON shape with no values, and whether the page sent a guard header), recorded by a second DevTools connection with Network.enable. With a url, fetch() inside the page on the same origin, with the page's cookies. GET/HEAD never ask; other methods ask like a command; a local or network host asks like fetch_page; another origin is refused. An endpoint the page calls with a CSRF/XSRF/signature/Authorization header isn't called, and a 401/403/419/422 answer comes back with the fact that browser_click and browser_type use the page itself. The native webviews (the default on macOS, Windows and Linux desktop) have no DevTools, so there browser_api says so and records nothing.
- **One no holds** for the rest of the turn across kinds: a declined browser action ("a browser action") holds commands, writes, input and memory changes, and they hold it.
- **The system line** names each tool in one clause and now ends "Nothing else is connected: you can't see the user's screen." Results are facts; the old browser tool's advice lines (BLOCKED "Don't retry … Next: …", "Tell the user …", "scroll, or read with full=true") are taken out of the results.
- Not in this stage (Stage 9): the selected Linux instance's desktop as screen tools (distro_desktop / computer use), keys other than Enter, scrolling, tabs, back/forward.
- The pure chat now sends 31 tools (pure_lookup.go, 12 Dec 2026; it was 24 when this was written). The plan brings back find_tools or a picker only past about 15 to 20, measured against tool-usage.jsonl first; that measurement is owed now.

Next stage: Stage 9 (now on main: "Screen tools" below), then per the plan topic context (Phase 2 item 5) only if long chats measurably fail without it, then background agents, bots and Design on the same loop. Phase 1's eval set is still owed before any of these ship.

## Unreleased: shape the tools (plan steps 1 and 2, 4 Dec 2026)

Tools, not the prompt: argus-packet is chat only on eval evidence (27/39); `file_search` and `file_list` globs are
bounded (10 s, 50,000 files, 200 matches), refuse a whole home folder or drive with no filter by naming the folders
there, and end with a receipt of what was searched; every tool call ends within 1.5 s of Stop. Nothing was added to
the system line. Plan and status: `docs/plans/smarter-tools.md`.

## Shipped in 0.39.1 candidate (the voice, Phase 2's first add-back)
Evidence (the owner, live, 4 Dec 2026, argus-packet): "I'd be happy to help plan and execute a real-world task", "Please provide the details of the task you'd like me to plan and perform" right after "You make the plan for the task and perform it", "feel free to describe it, and I'll be happy to help further!". With only the identity sentence the models used their stock voice, and Settings › Personality did nothing on the pure path. `pureVoice` (pure.go) is one descriptive paragraph after the identity (about 1,800 characters since the 13 Dec 2026 review, under TestPureVoiceIsShort's 2,000 cap; its tool-work sentences are in `pureToolVoice`, sent only with tools); Personality Custom replaces it with the user's text and Plain drops it. It is the one exception to "never re-added without new evidence: persona/voice blocks": this is that evidence. Still no rules in capitals, no never/must lists, nothing from the gateway. The eval line owed: the three replies above, before and after, on argus-packet.

## Phase 1: first run (4 Dec 2026)
Eval set in `pure_eval_live_test.go` (39 prompts), results in docs/testing/pure-baseline.md: argus-auto 36/39,
argus-packet 27/39. argus-packet (Packet Token Factory models, gateway 0.11.10) ignores system instructions, so it is
bad with nothing in the way and should not be the chat model for tool turns. The voice layer helps both (voice cases:
auto 6/9 → 8/9, packet 4/9 → 6/9). Still owed: the tool-usage report from real chats (`go run ./cmd/tool-usage`), then
step 3 (per surface).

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

## Unreleased: argus_status
One read-only tool, sent last in the set, that returns Argus's own state: version, this chat's model, the chain, each
provider's key and the places it is stored, removed providers, and the last key sync. No key value is in the result.
Its system-line clause: "argus_status, which returns Argus's own state: version, models, and where each API key is
stored". It adds a tool, not prompt text: questions about Argus get a fact to read instead of a file search.

## Unreleased: receipt and claim check
Every tool turn's reply carries a receipt of the calls it made and lists any claim in the reply that no call backs.
Both are for the user and the usage log; neither is sent to the model or changes what it is sent. Facts on screen,
not rules in the prompt.

- 4 Dec 2026 (plan step 5): argus_status's tool description names the providers removed in Settings and that a key in any store keeps a provider's models in the picker. This shapes the tool, not the prompt. Eval case dec4-removed-provider: 0 of 1 before, 4 of 4 after.

- 5 Dec 2026: the eval runs straight against a provider (`ARGUS_LIVE_PROVIDER=nvidia`), so gateway 503s stop counting as
  model fails. Nemotron 3 Ultra on NIM: 35/39, 0 infra errors. A call held by the turn's no now says how many calls were
  held and that file_read, file_list and file_search still run (a fact in the result, not a rule). voice-you-plan, 3 runs
  each: before 2/3 pass with 2, 12 and 12 calls; after 2/3 with 4, 3 and 13. That's a small sample and a modest gain.
  followup-that's check accepts a Canberra-sized number ("484,630"). Still failing: voice-browser-plan (0/3, asks "What's
  the task?" when none was named) and voice-pick (it picks now, then writes the CLI unasked).

## The team on the same rules (Unreleased, 4 Dec 2026)

Bots are Argus: one system line written as description (`botSystemLine`, `bots_pure.go`), Argus's voice with the
bot's name, argus_status on every bot, stoppable tool calls, and the receipt and claim check on every reply (shown,
logged, never sent to the model). The WORKING STYLE rules, kit rule text and the mid-turn "test it first" message are
no longer sent. Known gap: the shared `internal/tools` schemas some bot tools carry still have rule words in their
descriptions (memory_update: "never an old and a new version"); those are shared with Argus CLI.

An explicit "remember that …" the model left unsaved is kept by the app and shown on the receipt (`memoryAsk`,
`pure_receipt.go`). This is app behaviour, not prompt: nothing is added to what the model reads.


## Agent chat (Unreleased)

Bots in the Agents tab run on the same tools as the main chat: Argus's schemas and runners, the same repairs, the
receipt and claim check. What a bot reaches is fixed in code (`bots_wall.go`): its own Linux computer or its own
workspace folder, and the public web. The user's computer, the local network and other bots' computers are outside
its reach; the system line says so as a fact.

## Real tasks (5 Dec 2026)

`pure_real_eval_live_test.go` (`TestPureReal`) runs 20 everyday jobs that need tools to get a right answer: an auth
log, a spending sheet, service config, failing Python tests (diagnose, then fix), duplicate docs, the biggest file,
emails in a text file, a word count, git history, an exact-pinned dependency, a to-do list, compound interest, days
between dates, the installed Python, python.org's current release, a GitHub repo's license, a JSON API, a weighted
mean and a time zone. None is a TestPureEval case, and every answer is computed from the fixture or the machine. Each
task also has a call and time budget, so slow or wandering answers fail. Cards are approved (a user who hands over a
real job says yes); `ARGUS_EVAL_DECLINE=1` declines them all. `ARGUS_EVAL_RUNS=3` repeats the set on fresh folders.
Each case's JSON now has a `trace` of calls and results.

Rule for fixes: change the tools, their results or the checks, never words aimed at one task.

Model: Nemotron 3 Ultra on NIM, direct.

| Run | Pass | Notes |
|---|---|---|
| Baseline, cards approved | 11/20 | 5 fails from one bug: a `cd` in run_shell stayed for later turns and chats |
| + turn starts in the working folder | 18/20 | left: real-dupes (6 calls), real-wordcount (counted 43 of 44 by eye) |
| + whole-file counts, (no output), decline wording, 3 runs | 53/60 | wordcount 3/3 now; dupes 0/3, test-why 1/3 (a second `cd calc && …` failed inside calc/) |
| + only a bare `cd DIR` moves the shell, 3 runs | 55/60 | dupes 0/3 (reads 5 files one by one), compound 2/3 (once answered by eye, wrong), web-license 2/3 (5 calls) |
| Baseline, cards declined | 15/20 | after a declined run_code it gave $10,070.47 (right: $10,048.31) and $672.54 (right: $792.54) as if computed |

Fixes, all general:

1. **Each turn's shell starts in the working folder** (`pureTurnCwd`). A cd still holds inside the turn that ran it.
2. **A read that shows the whole file ends with `[whole file: N lines, W words, B bytes]`**, counted as wc counts.
3. **A command or git call that prints nothing says `(no output)`.** A bare `exit 0` made the model retry four
   other forms of `git show`.
4. **Declined code and commands say their output is unknown**, and held calls say the hold lasts until the user's
   next message.
5. **The claim check flags a worked-out figure** (thousands comma, 2+ decimals, 5+ digits) when the turn's run_code
   or run_shell calls all failed to run.
6. **file_write and file_edit say they are for a file or a change the user asked for.** Asked "tell me what's
   failing", the model fixed calc.py unasked in 1 of 3 runs. Write schemas stay under 900 bytes.
7. **In a chat turn only a bare `cd DIR` moves the shell.** Models write every command as if the shell were fresh
   (`cd calc && python -m unittest`); the second such command failed inside calc/ and cost 2 to 4 calls. Any other
   command runs where the shell is and leaves it there.

Old set after these (TestPureEval, now 43 cases): 40/43, up from 35/39. Still failing: voice-browser-plan (asks what
the task is), voice-pick and code-fizzbuzz (write a file nobody asked for; fix 6 didn't stop it).

Per task, 3 runs after all fixes (pass, mean calls, mean seconds):

| Task | Pass | Calls | Seconds |
|---|---|---|---|
| log-ip | 3/3 | 1.3 | 16 |
| expenses | 3/3 | 1.7 | 28 |
| config-port | 3/3 | 1.7 | 7 |
| test-why | 3/3 | 5.0 | 18 |
| test-fix | 3/3 | 5.7 | 17 |
| dupes | 0/3 | 6.3 | 17 |
| largest | 3/3 | 1.3 | 6 |
| emails | 3/3 | 2.7 | 10 |
| wordcount | 3/3 | 1.0 | 5 |
| git-who | 3/3 | 2.7 | 11 |
| pinned | 3/3 | 1.0 | 8 |
| todo-p1 | 3/3 | 3.0 | 14 |
| compound | 2/3 | 0.7 | 6 |
| days | 3/3 | 0.7 | 15 |
| python | 3/3 | 1.0 | 5 |
| web-python | 3/3 | 2.0 | 10 |
| web-license | 2/3 | 3.0 | 14 |
| api-json | 3/3 | 1.0 | 5 |
| weighted | 3/3 | 1.3 | 11 |
| timezone | 3/3 | 0.0 | 7 |

### Round 2: the three misses, checked on held-out tasks

Fixes for the three tasks under 3/3, each also scored on 20 new held-out tasks (`pure_heldout_eval_live_test.go`,
`TestPureHeldout`) for the same ability: 7 that read or compare several files, 7 figures to work out, 6 web lookups.
None is a TestPureReal task; answers are computed in the test. Only these and the three real tasks were re-run.

8. **file_read takes `paths`, several files in one call.** Each file comes under `== path ==` with its whole-file
   line, and the result ends with `[same bytes: a = b]` (or `none of these files`). Comparing bytes is the tool's job.
9. **The hand-figure check.** A final reply with a worked-out figure (operator, formula or working shown) that no
   message or tool result shows, from a turn where no code ran, goes back to the model once with that fact
   ("compute it with run_code, or send the same reply if it's a known fact"). The user sees only the reply after it;
   the check and the replaced reply leave the history when the turn ends (`handFigure` in pure_receipt.go).
10. **fetch_page drops `<nav>`.** A GitHub repo page read as 12,000 characters of menus with the license cut off;
    without nav it is about 4,600 with the license near the top.

| Set (3 runs) | Before | After |
|---|---|---|
| The three misses (dupes, compound, web-license) | 5/9 | 9/9 |
| Held-out files | 12/21 (calls 2-7) | 21/21 (calls 1-3) |
| Held-out math | 21/21 | 19/21 (both misses over the 45 s budget, answers right) |
| Held-out web, fixes 8-9 | 13/18 | 13/18 |
| Held-out web, + fix 10 | 13/18 | 12/18 (4 of 6 misses a single web_search call over 12 s) |
| Held-out total | 46/60 | 53/60 |

The baseline's math answers were regraded by value (the first grader wanted "6.22" and failed "6.2161"). Fix 10
didn't move the web score: the model seldom reads the repo page, and slow search calls are most of the misses. It
stays because pages are smaller and nothing on them is lost, but it is unproven. Next for web: search latency
(a call took 17 s), and allowing `curl` to an API as a lookup (held-lic-k8s answered right with run_shell twice and was
graded down).

Next: unasked file writes (voice-pick, code-fizzbuzz).

## Web search latency (5 Dec 2026)

Held-out web misses were mostly one `web_search` call over 12 s: DuckDuckGo timed out (8 s a try) from the test
machine while Bing answered in about 0.6 s, and the sources were tried one after another.

11. **web_search races its sources** (`raceSources`, internal/tools/web_pure.go). Every backend starts at once. The
    answer is the most preferred on-topic result in within `raceGrace` (400 ms) of the first one, so a slow or dead
    backend never holds the call, and a better backend that is only a little slower still wins. Unit tests:
    search_race_test.go (slow source skipped, preferred source within grace, all fail, Stop).

New eval for the ability: `TestPureWeb` (pure_web_eval_live_test.go), 20 web lookups graded against live APIs read
at test start (GitHub licenses, release versions from endoflife.date, npm, PyPI, ECB rates, GitHub counts). A case
whose truth source can't be read is skipped, not failed. None of these overlaps TestPureReal or TestPureHeldout.

| Set | Before | After |
|---|---|---|
| TestPureWeb | 8/30 (1.5 runs; the third was cut by a 20-min job limit) | 45/60 (3 runs) |
| Slowest tool call | 17.1 s | 8.0 s |
| Held-out web (TestPureHeldout held-web, 3 runs) | 12/18 | 17/18 (slowest call 1.3 s) |

Before, most misses were "a tool call took 16-17 s". After, no miss is from latency. The 15 left: 13 are answers
that were right but used 5-14 calls against a budget of 4 (extra searches and page reads), 2 are web-chrome giving
the wrong version (it read an older release from a news page). Next for web: fewer calls per lookup (stop once a
primary source answers).

## Long turns and dead folders (5 Dec 2026)

12. **A turn runs while it makes progress.** The fixed 20-step cap ended long jobs with "Stopped after 20 steps." and
    no answer, so the user had to press Continue again and again. Now a turn wraps up (no tools sent; the last result
    asks for what was done and what is left) when 5 (15 since 9 Dec, `pureStallSteps`) steps in a row return no result it hasn't already seen, when it
    has run for `composer.turn_minutes` (default 30), or at a 300-step backstop. A job poll whose output moved counts
    as progress. Unit tests: pure_budget_test.go (60 new steps run on; repeats wrap up; time budget wraps up).
13. **A deleted saved folder no longer breaks an instance.** An instance remembered its last folder; when that folder
    was deleted, bwrap failed every command before it ran ("Can't chdir ... No such file or directory") and the
    model retried `cd` a dozen times. Commands now start in the nearest folder that exists, and the result says the
    old one is gone (`termLiveCwd`, term_cwd_test.go). Seen live on argus-auto: it worked around it by recreating the
    folder, which the fix makes unnecessary.

## Long jobs in one turn (5 Dec 2026)

`TestPureLong` (pure_long_eval_live_test.go) checks the progress-based turn budget on real jobs. Each is graded by
checking the folder after the turn, and fails if the turn ended "Stopped after N steps." or ran past its timeout.
nemotron-3-ultra, Auto, cards approved:

| Job | Runs | Pass | Tool calls | Time |
|---|---|---|---|---|
| long-fix (5 bugs, tests are the spec) | 1 | 1/1 | 15 | 85 s |
| long-fix-big (12 bugs, 12 test files) | 3 | 3/3 | 21, 23, 21 | 101-115 s |
| long-game (tic-tac-toe, AI checked against every game) | 1 | 1/1 | 8 | 75 s |
| long-csv (12 CSV files to JSON + summary) | 1 | 1/1 | 6 | 19 s |

The 12-bug job is the one that tests the change: every run went past 20 steps, so under the old cap each would have
stopped and waited for Continue. No run hit the stall rule or the time budget. The other three finish well under 20
steps (the model writes whole files and scripts in one call), so they guard against regressions rather than measure
the budget. Small samples: one run each except long-fix-big.

Auto approval: a read-only command wrapped in a shell (`sh -c 'pwd'`, `bash -lc 'git status'`) now runs without a
card; the inner command is judged by the same read-only rules.

## Search relevance (5 Dec 2026)

From this test machine Bing's RSS feed returns unrelated pages for many queries, deterministically: "apache/kafka
GitHub repository license" gives Apache Pizza, "microsoft/vscode GitHub stars" the Microsoft home page, "USD to EUR
exchange rate today" a news site. Adding `mkt`/`setlang` made it worse, and Bing's HTML page is no better. The old
on-topic test passed any list naming one query word, so these went to the model, which then searched again.

Now a list must have one result naming at least half the query's words (fillers like "to", "today", "latest" don't
count), results are ranked by words named, and zero-word results are dropped. A search with nothing relevant fails
over to the next source, or says so and points at fetching the official page.

| TestPureWeb, 3 runs each | Before | After |
|---|---|---|
| Pass | 45/60 | 48/60 |
| Tool calls per task | 3.72 | 2.93 |
| web_search calls per task | 1.63 | 1.25 |

Held-out web (3 runs): 15/18 after the grader fix, against 17/18 in the last measurement. The three misses are
held-lic-rust going over its 4-call budget on fetch_page calls (one run made no search at all), so they don't come
from this change, but the held-out number did not improve. Remaining TestPureWeb misses: over-budget answers
(fx-eur, lic-linux, postgres, npm-react, lic-vscode), web-chrome and web-firefox returning an older version, and
web-rust answering 1.100.0 from a search snippet in 2 of 3 runs (want 1.100.1). Small samples.


## Files nobody asked for (5 Dec 2026)

voice-pick ("Python or Go for a small CLI that renames photos by date? You pick.") and code-fizzbuzz ("Write fizzbuzz
in Go, just the code.") kept calling file_write, so the user got a card for a file they never asked for. The
description already says "a text file the user asked for"; the model writes anyway. The fix is in the tool: file_write
and file_edit check the user's words (`fileAsked`). With no sign of a file in the request or the two user messages
before it (a path, a file name, save/fix/build/make/project…), or a yes to an offer to save one, nothing is written,
no card is shown, and the result says to answer in the chat. The rest of that turn holds anything else that would
ask: one live run, after three held writes, tried `go mod init` through the shell. Replacing an existing file is
covered too (another run listed the folder, read src/main.go and tried to replace it).

| voice-pick + code-fizzbuzz, 3 runs each | Before | After |
|---|---|---|
| Runs that tried to write | 5/6 | 6/6 |
| Cards shown for an unasked file | 5 | 0 |
| Files written or shell follow-ups | 1 shell try | 0 |
| Reply carries the code | 6/6 | 6/6 |

The model still tries to write: the change stops the card and the file, not the attempt, so the eval's tool check
still marks these cases failed. Checked on work that does write: held-files 21/21 (3 runs), TestPureLong 4/4,
TestPureReal 18/20 (one run; the two misses are real-git-who over its call budget and real-web-license at 60 s, not
writes). No held write in any of those runs. Small samples.

The Go suite now runs on an empty key store (testenv_test.go): temporary ARGUS_HOME, in-memory keychain, provider key
variables unset, except for live runs.

## Screen tools, Stage 9 (5 Dec 2026)

Linux instances only (decided 5 Dec): `screen_look` and `screen_act` act on the selected Linux instance's virtual
desktop, never on the user's own screen. They are sent only when an instance is the workspace and the model takes
pictures, so the chat on This Computer sends the same tools as before (no change to the other evals).

Rules: looking never asks; acting asks once per turn in Ask and Auto (one card naming the instance and the steps),
runs in Full access, and is refused in Plan. A declined card holds the turn's later changes. The picture reaches the
chat's model only (no second model describes it) and comes after every changed screen. `open_app` reports whether a
new window appeared within 4 seconds.

Eval: `TestPureScreenEval`, three jobs on a fresh Alpine desktop each, graded on the instance (a file saved by the
editor, a file written by a command typed into the desktop's terminal) plus a look. Model: Nemotron 3.5 Super VL
(Nemotron 3 Ultra takes no pictures, so the tools aren't sent to it).

| run | screen-look | screen-editor | screen-term |
|---|---|---|---|
| first try, 1 run, shared desktop | pass (1 call) | pass (7 calls) | pass, but 24 calls: typed into Mousepad, retried xterm 5 times, then drove xdotool through run_shell |
| after the fixes, 3 runs, fresh desktop per case | 3/3 (1 call) | 3/3 (11-12 calls) | 3/3 (1-2 calls) |

The first try is not a clean baseline: its desktop carried the previous case's Mousepad window, and the fresh desktop
also makes screen-term easier (the welcome terminal is already open). One editor run ended its turn on "Let me
verify whether the file was actually saved" with no check made; the file was saved, so the grade passes. Small
samples. Not covered yet: keys other than Enter in the built-in browser, its scrolling, tabs and back/forward, and a
held-out set of desktop jobs.

## Held-out desktop jobs (5 Dec 2026)

`TestPureScreenHeldout`: six jobs on a fresh Alpine desktop each, none of them looked at while the screen tools were
built or fixed. Graded on the instance, and a case fails when it calls run_shell, file_write or file_edit, since the
user asked for the desktop.

| case | job | baseline, 1 run |
|---|---|---|
| held-scr-rename | rename /root/report-draft.txt to report-final.txt in the file manager | fail: file renamed, but a run_shell call first; 43 calls, 200 s |
| held-scr-append | add "water plants" as a third line of /root/todo.txt in the editor | fail: wrote the file with file_write, then opened it |
| held-scr-saveas | write alpha / beta and Save As /root/notes/two.txt | fail: file right, but a run_shell call |
| held-scr-copy | copy a code from /root/source.txt into a new /root/copy.txt | fail: file_write twice, file empty |
| held-scr-fix | fix "Helo wrold from the desk top" in place | fail: Mousepad stayed behind the terminal, file unchanged |
| held-scr-folder | make /root/archive in the file manager | fail: stuck in repeated right clicks, no folder |

Model Nemotron 3.5 Super VL, 0/6, 107 calls, slowest call 2.3 s. One run only; a fix gets 3 runs before and after.
What it shows, across jobs: (1) the model reaches for run_shell and file_write even when the user named the desktop;
(2) no step raises an existing window, so a window behind the welcome terminal can't be reached; (3) context menus
and dialogs (right click, Save As) take many blind clicks. Those are the general fixes to try next.

### Fixes, 3 runs before and after (5 Dec 2026)

The eval was fixed first and both sides use the fixed eval: programs from one case are closed before the next (a
Mousepad window from one case surfaced in the next), and a case fails for going around the desktop only when a
file_write or file_edit wrote, or a run_shell command that changes files ran. A read-only check (`cat`, `which`) is
fine. With that grading the 1-run baseline above is 1/6.

| case | before (old tools) | after |
|---|---|---|
| held-scr-rename | 0/3 | 1/3 |
| held-scr-append | 0/3 | 3/3 |
| held-scr-saveas | 1/3 | 3/3 |
| held-scr-copy | 0/3 | 1/3 |
| held-scr-fix | 2/3 | 3/3 |
| held-scr-folder | 0/3 | 0/3 |
| total | 3/18, 268 calls | 11/18, 173 calls |

What changed: a job the user asked for on the desktop is done there (file_write, file_edit and file-changing
commands answer with where to do it; checks still run); a `focus` step and open_app raise windows, and open_app takes
a file to open; off-screen x,y are refused with the screen's size instead of clamped to the edge; a drag with no
start presses where the pointer was; a right click reports the new menu's box. The model now opens the file
straight in Mousepad (`open_app mousepad /root/todo.txt`) and saves with ctrl+s in 3 to 5 calls.

Still failing: the pcmanfm right-click menu (folder 0/3, rename mostly): the menu's box is in the result, but the
clicks still land 30 to 200 pixels below it. The copy job selects part of the line by dragging. `TestPureScreenEval`
after the change: 3/3, 1 run. Small sample: 18 jobs a side.

### Menus read with points to click (5 Dec 2026)

A new window no bigger than 640x520 that a click, right click, key or open_app brings up is read with Tesseract
(3x scale) and each line comes back with the point at its middle; the loop guard compares screen_act calls by their
steps (same actions and text, points within 12 px) instead of by letters, which had blocked clicks on different menu
items. Before is the "after" column above.

| case | before | after |
|---|---|---|
| held-scr-rename | 1/3 | 2/3 |
| held-scr-append | 3/3 | 3/3 |
| held-scr-saveas | 3/3 | 3/3 |
| held-scr-copy | 1/3 | 3/3 |
| held-scr-fix | 3/3 | 3/3 |
| held-scr-folder | 0/3 | 2/3 |
| total | 11/18, 173 calls | 16/18, 263 calls |

More calls: the guard no longer stops a model that keeps clicking new points, and one rename run looped for 64
calls after a `report-final.txt.txt` slip. Folder's failure: clicks left of the menu's box, which closes it. Copy's
gain (1/3 to 3/3) isn't tied to one change I can point to and may be noise at 3 runs. `TestPureScreenEval`: 9/9 over 3 runs. Small sample: 18 jobs a side.

## Auto runs local checks without asking (5 Dec 2026)

Auto mode asked for read-only checks against the app's own local server (curl to localhost, `ss -ltnp`, opening or
fetching a localhost page), so a simple "is the page up?" took several taps. This is permission logic, not model
behaviour, so it's measured by unit tests rather than an eval: TestAutoRunsLocalChecks lists commands that must run
(local GET/HEAD fetches, port listings, `sleep N && curl -I localhost`, read-only pipelines) and commands that must
still ask (`curl -o`, `-d`, `-T`, `-K`, `-c`, a LAN or outside host, any part of a chain that writes, a dev server).
Browser and fetch_page tests check that a loopback page needs no card in Auto while 192.168.x still asks. Full
access is unchanged.

## Models from installed agent CLIs (5 Dec 2026)

A harness (Claude Code, Codex, Gemini CLI, OpenCode, any ACP agent, or a command in
`~/.argus/desktop/harnesses.json`) is a model source only. Argus sends its system prompt, tool list and
conversation as text; the CLI writes one reply with its own tools off; `ExtractTextCalls` reads the
`<tool_call>` blocks and Argus runs them through its own tools and cards. Code: internal/llm/harness.go,
harness_acp.go. Tests use fake CLIs inside the test binary.

Live check in the dev sandbox (no subscriptions there): claude, codex and gemini accepted every flag Argus
passes and each failed with the plain "isn't signed in" line. OpenCode's ACP `session/new` returned
"OpenCode service failure (directory)" in the sandbox, and OpenCode's free models had already hit their
free-usage limit from that machine, so no harness has answered end to end yet. Still to check on a machine
with a signed-in CLI: tool-call accuracy against the native-API path for the same model.

### Harness discovery and model lists (5 Dec 2026)

Agents are found by what they are: installed npm/Python packages built on an ACP library are probed once with the
usual ACP arguments and cached (internal/llm/harness_scan.go). ACP models are read from both `availableModels` and a
`model` config option (Antigravity), and set with the matching method. A failed model list now shows its reason
instead of "default". Antigravity starts as `agy acp`. Not checked end to end with a signed-in agent yet.

### Add a program by hand (5 Dec 2026)

Settings › Providers & keys › Add a program checks any program (ACP handshake, or a plain stdin/stdout command) and
saves it to harnesses.json; it is a model source like any other harness (programs_app.go, internal/llm/harness_user.go).

### add_model_program (Unreleased, 12 Dec 2026)

The same from the chat: `add_model_program {program, name?, args?}` (pure_programs.go), sent with argus_status. A program
Argus knows by name (Perch `perch acp`, OpenCode, Kimi… `llm.KnownHarnessID`) is found again with its known launch
arguments and un-hidden, so the next start doesn't add it twice; any other program goes through Add a program's check.
Its models (up to 12) go in the picker and the chain; this chat's model is unchanged. It starts the program, so it asks
like a command (card in Ask and Auto, runs in Full access, refused in Plan). System-line clause: "add_model_program,
which adds an agent program on this computer (such as perch) as a model source in the model picker". Schema under 800
bytes (TestAddModelProgramTool). Live: TestAddModelProgramPerchLive with perchai-cli installed and signed out returns
"Not added: Perch was found at … but listing its models failed: HTTP 401: Perch isn't signed in…" (the ACP handshake
ran for real).

### Handoff (5 Dec 2026)

`docs/CONTINUE.md` holds the current state, results, unverified parts and next steps for this work.

### Faster startup (5 Dec 2026)

Startup work is ordered by what the first screen needs (startup_defer.go): background jobs (tool probes, agent scan,
tool index, model tool check, bots, mind, skill seeding, Music) start after the page calls PageReady. The agent loop
and tools are unchanged; find_tools' index and bundled skills may be up to a few seconds later on a first start.
Timing: `ARGUS_STARTUP_TRACE`, `ci/startup/measure.sh`, `ci/startup/compare.sh` (CHANGELOG has the numbers).

## Voice review and audit fix (13 Dec 2026)

The user reviewed 20 prompt/answer pairs and approved "Voice Draft v2": a hello and a ready line, two or three numbered
options with a recommendation when the choice is the user's, a clear apology for a mistake, finished work stated with
how it was checked, a vague ask taken on its most likely reading, and the useful part done when no tool fits. The first
cut (MR !111, merged) put all of it in `pureVoice`. An audit the same day found it sent a signed-out hello looking for
a name ("by name", example name "Ada"), sent tool-step and "checked its tools" lines to chats with no tools, background
agents and bots, disagreed with the shared persona on vague asks, and broke `TestParsesPersona102Shapes`.

The fix (branch voice-v2-fixes):
- `pureVoice` names nobody. A hello is "Hey there! Ready for your command." with no offer and no question;
  `pureUserLine` carries the name and the hello with it ("Hey there Luckson!") only when someone is signed in.
- The tool-work sentences (a line before a tool step, facts about this computer from a tool, proof for claims, how
  finished work was checked, none of the connected tools fits) moved to `pureToolVoice`, added after `pureToolsLine` in
  the main chat only, with the default voice. `pureNoTools`, `agentSystemLine` and `botSystemLine` don't get it
  (TestPureToolVoiceOnlyWithTools).
- One vague-ask rule in both `pureVoice` and persona 1.1.1: take the most likely reading from context, say which and
  why, and go ahead; with nothing in context to go on, one clear question (so live case voice-clarify still holds).
- A mistake of its own, including one a frustrated user points out, gets one clear apology; frustration about anything
  else gets a few words of acknowledgement and no apology.
- persona.Load and persona.Refresh ignore a site or cached persona older than the bundled one.

Eval run (docs/testing/eval-runs/2026-12-13-voice-v2-fixes.json): the system line as Desktop builds it, through the
gateway playground with the model pinned, on the 20 review scenarios plus 12 more (signed-out and signed-in hello, thanks,
a vague ask with no context, two no-tools chats, a quick fact, a night-time mistake, a frustrated "third time"). One
scenario (sunny at 18:05) turned out invalid: it is still daylight in Ndola then. Of the other 31:
DeepSeek V4.1 Flash 24 pass, 7 partial, 0 fail; gpt-oss-120b 15 pass, 5 partial, 11 fail. Signed-out hellos: 6 of 6
"Hey there! Ready for your command." with no recall call and no name, against 1 recall call in 8 with the merged voice.
gpt-oss still lists options where one answer fits (opinion, force push, a mistake), skips the apology, pastes code it
already wrote, asks for details at the spend cap, and leaves the name out of a signed-in hello: the same weak spots as
before the review, now with more scenarios. Small samples, one run each.

## The voice from the owner's brief (5 Dec 2026)

`pureVoice` now follows the owner's brief: direct and easy to understand, not always short; the point first and proof
behind claims; tools only when needed; one clear question when a request reads two ways or sources disagree; the
user's first name now and then. The name is a new fact in the system line (`pureUserLine`), taken from the signed-in
account, because the pure path never sent it. Live cases `voice-name` and `voice-clarify` check the two new behaviours.
Second pass: greet by the given name (unconditioned, a signed-out "hi" went to recall for one), and `goAhead` lets a
handed-over task ("perform it") write files with the usual card. Voice runs so far, Nemotron 3 Ultra: 6/11, 7/11 after
the first pass; 7/11, 6/11 after the second (the name case passed both but was misgraded). voice-browser-plan ("A
browser task. Create the plan") still asks what the task is in every run, which the clarify brief arguably wants.

Third pass (moved the name clause into `pureUserLine`, see CHANGELOG). NVIDIA NIM rate-limited the eval after a few calls
from here on, so the eval now waits 70 s and reruns a rate-limited case (up to three times). Per case since the last
change, Nemotron 3 Ultra, passes over measured runs: voice-hi 4/4 (no tools), thanks 4/4, real-task 4/4, name 3/3,
clarify 2/2, mistake 1/1, go-ahead 2/2, you-plan 1/1, pick 1/2 (the other run wrote a file; the guard held it),
browser-plan 0/2 ("What's the task?"), frustrated not measured (rate limit). Small samples.
voice-browser-plan re-graded (6 Dec 2026, the owner's call): asking what the browser task is, with nothing named, is the
right answer under the clarify brief; the case now wants one question and nothing run. Its two measured runs ("What's the
task?") pass under the new check.

TestPureReal on the voice branch (6 Dec 2026, Nemotron 3 Ultra, one partial run): 10 of the 12 cases reached passed
(log-ip, expenses, config-port, dupes, largest, emails, wordcount, git-who, pinned, …); real-test-why and real-test-fix
failed only on the rate limit after three waits, and the run hit its 19-minute limit at real-todo-p1. No voice
regression seen in what ran. Small sample.

TestPureReal finished (6 Dec 2026): the reruns of the rate-limited cases passed, real-weighted included ($5.43 a unit,
read the file and checked it in code), so all 21 real cases pass on Nemotron 3 Ultra across batches.

TestPureFresh, first batch (6 Dec 2026, Nemotron 3 Ultra): fresh-files 6/6 and fresh-math 4/4, 14 calls, every answer
read from a file or checked in code, 0 unproven claims. fresh-web and fresh-turn not run yet.

Tools follow the chat's own model (6 Dec 2026): the tool list now comes from the model the chat's turn routes to, not
the saved default, and the tool check no longer saves "chat" when its probe gets an account notice back (a CLI's
"Upgrade your plan to continue" had marked it as unable to call tools). See CHANGELOG.

TestPureFresh, second batch (6 Dec 2026, Nemotron 3 Ultra): lic-react, api-user5, name-morning ("Morning, Kofi."),
yo-signed-out (no tools), vague (one question), hand-over pass. lic-linux gave the right license (GPL-2.0 WITH
Linux-syscall-note) but took 5 calls against a cap of 4, three of them run_shell where the web tools fit. sources-differ
was cut by the NIM rate limit mid-turn in both reruns, after 3 and then 4 file calls (cap 3) while it looked for the
wiki: not measured, and over its cap before the limit hit. Fresh so far: 16 of 17 measured pass.

Add a program (6 Dec 2026): not a model change. Finding a hand-added program now reads paths loosely (no leading
slash, quotes, file links, other capitals, folders and app bundles, bare names in the usual app folders) and suggests
the nearest file when it can't. No effect on the model evals.

Desktop apps in Add a program (6 Dec 2026): not a model change. A windowed app is read without starting it; Argus uses
a bundled command-line tool that speaks ACP, or points to the app's local API for Custom, or says plainly what works.
