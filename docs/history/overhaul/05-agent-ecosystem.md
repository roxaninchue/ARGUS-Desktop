# 05 — Agent ecosystem on desktop

> Slice 5 of the desktop overhaul (see `overhaul.md`). Owner: Specialist 5 (agent systems architect). Status: **v1 plan, 2026-11-12**. Planning doc only: nothing here is implemented, and no code changes come with it.
> Scope: the **same** ecosystem as mobile (ARGUS the Manager + 14 life-domain agents + workers, soul/memory, bot-to-bot hop ≤ 3, computers, models), ported to Argus Desktop's Go runtime, plus what the PC adds: computers that live on it, long jobs while it is on, an MCP host for Claude/Cursor, and **one team shared by phone and desktop**.
> Mobile source of truth: argus-mobile `docs/overhaul/05-agent-ecosystem.md` (called **M05** here; §-numbers refer to it), `overhaul.md` decisions D1–D12 (all taken as recommended; D12 gateway work stays on Blaze-agent branches), and the landed Kotlin in `app/src/main/java/com/blaze/assistant/team/` (`Models.kt`, `TeamSchema.kt` v2, `TeamJson.kt`, `Bot.kt`, `Rows.kt`, `Jobs.kt`, `JobQueue.kt`, `BotThreads.kt`, `JobsRuntime.kt`, `TeamDb.kt`) and `agent/engines/BotEngine.kt`, as of 2026-11-12.
> Desktop source: Blaze-dekstop `main` (0.20.0): `app.go` (`App.run` turn loop), `sessions.go`, `internal/agents` (background agents, specialists, isolation, Mainline), `bgagents.go`, `runs_app.go` + `internal/bgrun` (Cloud runs, device tools), `modes.go`, `internal/tools` (`guard.go`, `riskrules.go`, memory, shell, phone), `internal/mind` (`mind.db`), `internal/store` (`argus.db`, shared with Argus CLI), `cloudsync_app.go` + `internal/cloudsync`, `pair.go` (Argus Link), `internal/sched`, `watch.go`, `internal/connect` (MCP client), `internal/router` (ArgusRouter), `models.go`, `internal/persona`.

## Contents
0. Summary and the calls this slice makes
1. The rule: same bots, same data, Go runtime
2. `team.db` on desktop (same schema, same file)
3. Data formats (Go mirror of `Models.kt` / `TeamJson.kt`)
4. BotEngine in Go over the desktop agent loop
5. Threads and rows
6. Jobs queue
7. Policy, approvals, audit
8. Memory scopes, SOUL / MEMORY / USER files
9. Manager, routing, bot-to-bot, rooms, workers
10. The 14 domains on desktop
11. Routines and proactivity on a PC
12. Models on desktop
13. What desktop adds — computers
14. What desktop adds — long jobs while the PC is on
15. What desktop adds — MCP host
16. One team on phone and desktop (sync, placement, approvals anywhere, pairing)
17. Package layout (plan)
18. Build order E0–E10
19. Parity table (mobile → desktop)
20. Cross-repo asks to argus-mobile and Blaze-agent
21. Risks and open questions

---

## 0. Summary and the calls this slice makes

**One sentence:** desktop runs the exact same team as the phone — same `Bot` records, same `team.db` schema, same row/job/approval JSON, same Manager and 14 domains — on a Go port of the team layer over the desktop's existing agent loop, and the two devices share it through the end-to-end-encrypted CloudSync they already share, with Argus Link as the fast lane when both are on the same network.

Top architecture calls (each is argued in its section):

| # | Call | Why |
|---|---|---|
| A1 | **One schema, one codec, two languages.** `team.db` on desktop is byte-for-byte mobile's `TeamSchema` (v2 today, same `user_version`, FK on, WAL). JSON columns are written by a Go codec that matches `TeamJson.kt` key-for-key, checked by golden fixtures exported from the Kotlin tests. Schema changes land in mobile's `TeamSchema` first and are vendored into desktop, never the other way. | "Same team" is only true if a row written by one device reads the same on the other. Two schemas drift in one release. |
| A2 | **Team sync rides CloudSync E2E as new item kinds** (`bot`, `soul`, `job`, `routine`, `approval`, `policy`, `row`, `memscope`, `device`), using the item's `t` = the record's `u` for last-writer-wins. `argus-agents-api` v2 stays what M05 §6.4 says: a redacted projection for MCP clients, other apps and cloud routines — never the device-to-device record. | Keeps briefs, prompts, souls and transcripts end-to-end encrypted (the gateway sees blobs), reuses a sync engine both apps already ship and test, and stops two sync paths from both being the truth. |
| A3 | **Every job has one runner device**, chosen when it is queued by a deterministic placement rule (what the job needs × which devices are online), stored on the job and changed only by an explicit hand-over. No first-come claiming over an eventually-consistent channel. | CloudSync rounds are minutes apart; claim races would run a job twice. A named runner can't. |
| A4 | **Approvals are answerable on either of the user's own devices** (phone or desktop, both hold the E2E key); only the runner device applies a decision, and only while the approval is still `pending`. Decisions travel by Link (instant, LAN/Tailscale), then a "hot sync" poll of `/v1/sync/meta` while something is pending, then the normal round. MCP/PAT clients answer only through agents-api v2 and never for SPEND/DELETE. | Answering where you are is the point of one team; applying only on the runner keeps "pending → decided" single-writer. |
| A5 | **LocalEngine wraps `App.run` through a bot-bound session**, the same seam mobile used for `Agent.Session` (`team-<bot>-g<gen>` chats, hidden). `CloudRunEngine` wraps the desktop's existing Cloud runs (`runs_app.go`/`bgrun`), which already answer device tool calls. The loop itself is not rewritten. | Desktop's loop is mature (intent proof, autopilot, guard, traces); porting it into a new engine would fork it. |
| A6 | **The PC is the team's computer.** UBUNTU on desktop = one shared Ubuntu 24.04 workspace (WSL2 distro on Windows, rootless Podman/Docker container on Linux and macOS) with a home + tmux window per bot (D4 mirrored). CLOUD/SELF_HOSTED = the desk image (Xvfb + fluxbox + Chrome + x11vnc + noVNC) run by Docker on the PC, one screen per bot, watchable and take-over-able from the desktop window or the phone (D8's "self-hosted desk on your PC"). | Zero budget, real Chrome and x86, no proot limits; the phone gets a real computer without paying for one. |
| A7 | **Desktop is the team's MCP host**: a local MCP server (stdio + Streamable HTTP on 127.0.0.1, PAT-gated) exposing the team tools to Claude/Cursor on the same PC, and the per-bot relay `mcp://argus/<botId>` served locally (no gateway hop) for a Hermes engine on the PC. Jobs created over MCP land `confirmed = false`. | Mobile can only serve MCP through a gateway relay; the PC can serve it directly and privately. |

---

## 1. The rule: same bots, same data, Go runtime

What must be identical on both devices (and is tested to be):
- **Records:** `Bot`, `Job`, `JobStep`, `Row`, `BotMessage`, `Routine`, `Suggestion`, `Approval`, `MemScope` and the nested `Avatar`, `Voice`, `ModelPolicy`, `EngineSpec`, `ComputerSpec`, `Permissions`, `BotAppGrant`, with the same enum spellings (`BotKind`, `EngineKind`, `ComputerKind`, `CloudProvider`, `Autonomy`, `ActionClass`, `Rule`, `SendScope`, `JobRun`) and `DEFAULT_RULES`.
- **Rules:** `BotRules` (Manager id `manager`, locked fields via `lockedDiff`, only Manager undeletable, Tempo/Inbox seeded and switched off rather than removed, `worker-<specialist>` id space reserved, `nameProblem`), the job queue rules (`JobQueue` order and guards), row seq/updatedSeq rules (`RowStore`), the A-team brief text (`JobQueue.brief`), hop cap 3, thread budget 20, runaway guard 12 starts / 10 min.
- **Files:** `bots/<id>/SOUL.md` with the same front matter and headings (M05 §1.2); `MEMORY.md` / `USER.md` projections with the `§` separator.

What may differ (and is written down in §19): where a loop runs, which computer backs a `ComputerKind`, concurrency caps, how a routine is woken, UI.

**How sameness is enforced (plan, no code yet):** mobile's JVM tests already round-trip every record through `TeamJson`. A fixture export (one JSON file per record kind, plus a `team.db` built at a fixed clock) is added to argus-mobile and vendored into desktop under `internal/team/testdata/mobile/`. Desktop's Go tests must (a) decode every fixture, (b) re-encode it byte-identically, (c) open the fixture `team.db`, and (d) produce a fresh `team.db` whose `sqlite_master` matches the fixture's. A mobile change that breaks desktop shows up as a fixture diff in review.

---

## 2. `team.db` on desktop (same schema, same file)

- **Path:** `config.Dir()/desktop/team.db` (i.e. `~/.argus/desktop/team.db`), next to `mind.db`. Not in `argus.db`: that file is shared with Argus CLI, which refuses a newer schema (`internal/store`, `UpdateNotice`).
- **Driver:** `modernc.org/sqlite` (pure Go, already used by `internal/store` and `internal/mind`, so Windows/macOS cross-builds keep working).
- **Schema:** mobile `TeamSchema.MIGRATIONS` verbatim — v1 (M05 §9.2: `bots, bot_soul_versions, bot_apps, rows, jobs, job_steps, bot_threads, routines, suggestions, proactivity, approvals, policies, spend_ledger, audit_log, screens`) and v2 (indexes `bots_parent, jobs_bot_run, jobs_parent, bot_threads_pair, routines_due, suggestions_state, approvals_status, audit_bot`). Statements are vendored as plain SQL text files, one per version, generated from the Kotlin list.
- **Same file rules as `TeamDb.kt`:** `PRAGMA foreign_keys=ON`, WAL, migration steps applied in one transaction and `user_version` set only after commit, a file newer than this build is opened read-only with a "please update ARGUS" notice (the `NewerSchema` behaviour) — never migrated down or rewritten.
- **"Same file format so it can sync":** a `team.db` copied from the phone (backup/restore, the A-team import, a support case) opens on desktop unchanged, and the reverse. Day-to-day sync does not copy the file (§16); it moves records.
- **Desktop-only state goes outside `team.db`** so the schema stays shared: per-device sync state (`desktop/team-sync.json`), workspace/desk runtime state (`desktop/computers/`), MCP tokens (OS keychain via `internal/keystore`).

**Shared schema v3 (asked of mobile, §20):** the one-team features need four additions. They are proposed for mobile's `TeamSchema` as V3 and adopted by both apps in the same release; until then desktop runs single-device (no team sync).

| v3 change | For |
|---|---|
| `jobs.runner TEXT` (device id, null = this device) and `jobs.lease_until INTEGER` | A3 placement and hand-over |
| `rows.origin TEXT NOT NULL DEFAULT ''` (device id + origin seq, e.g. `pc-7f3a.41`) | rows written on another device keep a stable sync id after local re-sequencing |
| `mem_scope.sync_id TEXT` (= CloudSync `MemoryID(text)`) | scopes travel with memory lines whose local ids differ per device (§8) |
| `CREATE TABLE devices(id TEXT PRIMARY KEY, name TEXT NOT NULL, platform TEXT NOT NULL, caps TEXT NOT NULL DEFAULT '[]', last_seen INTEGER NOT NULL, u INTEGER NOT NULL)` | placement, "PC is on", approvals `resolved_by` device names |

---

## 3. Data formats (Go mirror of `Models.kt` / `TeamJson.kt`)

Plan for `internal/team` types (described, not written here):
- Go structs with the same field names as Kotlin, JSON tags in **camelCase exactly as `TeamJson` writes them** (`soulPath`, `toolGroups`, `toolGrants`, `reportsTo`, `routingHints`, `createdAt`, `u`; engine `{kind, model{lane,tier,pinned,effort,zeroRetention}, hermesUrl, hermesSecretRef}`; computer `{kind, provider, askEachSession, idleStopMin}`; permissions `{autonomy, actions{CLASS:RULE in ActionClass order}, spendCapMonthlyMinor, currency, sendScope, dataScopes, maxStepsPerTurn, maxJobMinutes, maxHops}`).
- **Key order matters** (golden bytes, and CloudSync envelopes are compared by content): the codec writes keys in `TeamJson`'s `linkedMapOf` order and never HTML-escapes (`internal/cloudsync`'s `marshal` already does `SetEscapeHTML(false)` for the same Android reason).
- **Decode defaults match `TeamJson`:** absent `reportsTo` → `"manager"`, explicit null stays null; unknown enum → the Kotlin `enumOr` default; a job of unknown provenance decodes `confirmed = false`; `permissionsOf` starts from `DEFAULT_RULES` and overlays; unknown `actionClass` on an approval is an error (row skipped, not crashed).
- **Clock `u`:** mobile writes wall-clock ms today. Both apps move to the HLC M05 §6.4 describes (`u = max(wall, last+1)`, per device) in v3; desktop implements it from day one since it only ever produces values ≥ wall time, so mixing is safe.
- **Row bodies** exactly as `RowBodies`: message `{from, text, streaming?, via?{kind,id,name}}`, event `{type, text, ref?}`, notice `{level, text}`, tool-call `{callId, name, args, state, output}`, card `{card: approval|question|connect|draft|handoff…, …}`; previews and unread rules as `RowBodies.preview` / `countsUnread` (preview max 140).

---

## 4. BotEngine in Go over the desktop agent loop

### 4.1 Contract (same as mobile `agent/engines/BotEngine.kt`)
- `Kind()` → `LOCAL | CLOUD_RUN | HERMES`.
- `Turn(bot, input, sink)` → a stream of `TurnEvent` (`Started`, `RowOut`, `Activity`, `Done{reply, reason}`, `Failed{error}`); every row also goes to `sink` (persisted).
- `Cancel(turnID)`, `Steer(turnID, text)` (read at the next step), `Capabilities()` → `{kind, localTools, maxContextTokens, voice, steer, cancel}`.
- `TurnInput{turnId, threadId, text, generation, firstSeq, byVoice, untrusted}` — `untrusted` names where text came from when it isn't the user at this keyboard (another device, MCP, a routine, a bot), feeding taint (§7).

### 4.2 LocalEngine (desktop)
Wraps the existing turn loop rather than replacing it:
- A bot's turn runs `App.run` on a **bot-bound session** (`session` in `sessions.go`) whose chat id is `team-<bot>-g<generation>` (the mobile naming). Binding sets: system prompt = persona first message (`internal/persona`, byte-stable) → locked ARGUS core → bot's SOUL.md → domain playbook → skills index → memory blocks (§8) → live context (`systemLive`, `Now:` last). The cache-stable rule from M05 §1.2 holds: nothing clock-dependent above memory.
- Tool list = bot's `toolGroups` ∩ permissions ∩ work mode, capped at 64, through the existing `find_tools`/selection path (`internal/tools/select.go`).
- Per-session `tools.Env` gives each bot its own working folder (its Library dir on the host, or its Ubuntu home when its computer is UBUNTU) and its own approval gate (`App.envs` already does this for sub-agents).
- A **RowMapper** turns the loop's UI events (`temit`: deltas, tool steps, cards, errors) into rows with the `RowStore` seq rule; the trace (`emitTrace`) stays desktop-local.
- `Cancel` = the session's `cancel`; `Steer` = `Mainline.Submit` of a `user` input mid-turn (the v0.19.14 "new message mid-turn" path).
- The **Manager (ARGUS) thread is the main chat** (`mainConv = "main"`), exactly as mobile's `ArgusBridge`: its rows are read from the chat file, not copied into `team.db`.
- Hidden chats: `team-*` and `job-*` chats never show in Conversations, search, memgraph, Learning or the one-mind journal review, and are **excluded from CloudSync chat kinds** on both apps (rows carry them instead, §16). Mobile's P1-TM-02 note ("CloudSync still syncs them as chats, so Desktop would list them") is closed by this.

### 4.3 CloudRunEngine (desktop)
Desktop already has it in all but name: `runs_app.go` posts every Argus Cloud work turn to `/v1/runs`, the gateway keeps going when the window closes, and `deviceFor(conv)` answers device tool calls. The engine wraps that path for a bot thread (`IDPrefix "desk-"` runs, `bgrun.Store` for resume). Use: a bot whose job must outlive the app on a laptop that sleeps. Mobile ships it later (P8); desktop can ship it earlier because the plumbing exists.

### 4.4 HermesEngine
Same as mobile P10 (1.1.0, D7 deferred). Desktop is the natural place to run a user's Hermes gateway (localhost), and it serves ARGUS tools to it over the local per-bot MCP relay (§15) with no gateway hop.

### 4.5 Concurrency
Global cap = `agentCap()` (Settings › Behaviour, `prefs.MaxAgents`), shared by background agents, specialists and team jobs; the job queue's `cap` reads it. A PC default of 4 (vs mobile `AgentBudget` 1–4 by RAM). Cloud runs and Hermes turns don't count against it but count against the gateway's per-user concurrent-run cap (M05 §2.5).

---

## 5. Threads and rows

- One thread per bot (D1), rows in `team.db` `rows`, generations for "fresh start" (`fresh` bumps `bots.generation`; old generations stay for the history drawer).
- Seq rule ported from `RowStore`: next number = `max(updated_seq) + 1` per (bot, generation); update keeps seq, raises updatedSeq; `upsert` replaces only with a higher updatedSeq.
- Unread / preview / last activity on the `bots` row exactly as `BotThreads.account`.
- **Rows from another device** (§16) are appended locally with a fresh local seq in `createdAt` order; their sync id is `rows.origin`, so a re-sync never duplicates. A row streaming on the runner device syncs only when it settles (no `streaming` rows cross devices).
- Live updates to the frontend through Wails events (`team:rows`, `team:bots`, `team:jobs`, `team:approvals`) — the desktop equivalent of mobile's `changes` SharedFlow and Bot HQ's hub.

---

## 6. Jobs queue

Port of `JobStore` + `JobQueue` + `JobsRuntime` with the rules unchanged:
- start only QUEUED (or FAILED with due `retry_at`), `confirmed`, assigned to an enabled bot; deps must be DONE ("blocked" otherwise); **one RUNNING/WAITING job per bot**; a bot whose own thread has a user turn going starts nothing; global cap; runaway guard 12/10 min; order priority → due → age; duplicate open job for the same bot is `Duplicate`, a failed/cancelled one with the same title is `Reopened`.
- `source` values as mobile: `user | manager | routine | mcp | suggestion | bot:<id>`; `job_steps` states `step, task, task_done, task_failed, done, failed, run, waiting`.
- Brief text = `JobQueue.brief` word for word (golden test).
- Finish: `done_job` → DONE; reply without `done_job` → WAITING (the bot asked something); error → FAILED with backoff 1, 5, 15 min; app closed while running → failure "The app closed while this ran" on recover — **unless** the run was a CloudRunEngine run that `bgrun.Resume` can pick up, in which case it is re-attached, not failed.
- **Runner:** a job runs on desktop only when `jobs.runner` is this device (or null and this is the only device) — §16.2.
- **Runtime:** a bot's job runs as an `internal/agents` background agent bound to the bot (its soul, tools, computer) in chat `job-<jobId>-<n>`; its steps land as rows in the bot's thread; Manager jobs run as plain background agents of the main chat (as on mobile). Specialist isolation (worktrees / folder copies, `isolate.go`) is kept for code-changing WORKERs — a desktop extra Forge benefits from.
- Ticks: on change, plus every 30 s while jobs wait (`TICK_MS`).

---

## 7. Policy, approvals, audit

### 7.1 One policy engine
`Policy.Decide(bot, call, ctx)` — the same decision order as M05 §7.1, ported from mobile's P2 policy when it lands (desktop does not invent its own). It merges what desktop already has:

| Desktop today | Becomes |
|---|---|
| Work mode Plan / Build (`modes.go`: Plan filters tools, refuses non-read) | Plan ≈ autonomy ASSIST for the turn; refuse non-READ at dispatch |
| Approval mode Auto / Autopilot | Auto ≈ ACT (cards for ask-classes); Autopilot ≈ AUTOPILOT (non-destructive allowed with Undo, never SEND/SPEND/DELETE unconfirmed from proactive or bot-initiated work) |
| `guard.go` hard blocklist (wipe disk/system/home) | NEVER, every mode (unchanged) |
| `guard.go` risky + `riskrules.go` (pipe-to-interpreter, secret exfil, publish, shell rc edits) | classify `run_shell`/`run_code`/`git` calls to DELETE / SEND / SETTINGS / CREDENTIAL by pattern, so they reach the same cards |
| `IsPhoneSend` (phone_ask that sends) | SEND |
| `install_tool` (always asks) | SETTINGS |
| daily model spend cap (`cfg.DailyCap`, `agentGuard`) | COMPUTE_PAID budget, per bot share |
| connector `Confirm` with "Always allow" (`internal/connect`) | per-tool `policies` rows (`tool`, `bot_id`, `rule`) |

Every desktop tool gets an `ActionClass` in the registry (the plan for `register(...)` metadata): `file_read/list/search, recall, web_search, fetch_page, system_info, job_log` READ; `file_write/edit, remember, write_skill, flashcards_*` WRITE_LOCAL; `file_delete, forget, job_stop` DELETE; `phone_ask` READ or SEND by `IsPhoneSend`; `http_request` WRITE_REMOTE (SEND if it posts to a messaging/mail host); `open_url` PHYSICAL; `schedule` SETTINGS; `run_shell/run_code/git` by guard classification; MCP tools by their `Ask/Always/Off` mapping, outputs tainted.

### 7.2 Cards
Same card kinds and rules as mobile/Bot HQ: `approval` (Allow / Always allow / Don't allow), `draft` (Send / Edit / Discard, full draft + recipients), `question`, `connect`, `handoff`. A new user message or timeout closes as `skipped`; "Don't allow" tells the bot not to retry; never two cards at once per bot, one bot's card never stalls another. Each card is (a) a row in the bot's thread, (b) an `approvals` row, (c) on desktop also the existing confirm UI (`App.ask`/`Answer`) so the composer, tray and notification paths keep working. With biometric unlock on (`biolock`), SPEND and CREDENTIAL approvals require it on desktop.

### 7.3 Audit
`audit_log` as M05 §7.6, hash-chained per device: `hash = sha256(prev_hash ‖ canonical JSON of the row's other fields)`, genesis `prev_hash = ""`, `device` = this device id. Chains are per device and stay local; summaries cross devices as `events` (agents-api) and as `event` rows in the bot thread. Settings › Activity reads local + synced summaries. The same canonicalisation is specified once (mobile P2) and golden-tested on both.

### 7.4 Pause all / takeover
"Pause all agents" on desktop: tray menu + global hotkey + command palette; cancels every turn on this device, holds this device's queue and routines, and syncs a `proactivity`-level paused flag so the phone shows it and holds jobs placed on the PC.

---

## 8. Memory scopes, SOUL / MEMORY / USER files

### 8.1 Stores on desktop today
- `mind.db` (`internal/mind`): `memories(kind profile|preference|person|project|decision|fact, subject, text, related, source_turn, …)` + FTS, journal of every turn — desktop's source of truth for what ARGUS knows (plan-one-mind).
- `argus.db` (`internal/store`): CLI-shared memories/skills/tools index; mirrored from mind (`Mirror`).
- CloudSync kind `memory`: one item per line, id `MemoryID(text)`, already shared with the phone (`cloudsync.MindStore`).

### 8.2 Scopes
Scopes and visibility exactly as M05 §4.2 (`user:core`, `user:<kind>`, `team`, `<domain>`, private domains `health, money, admin, health:mind`, `bot:<id>`, `session`; share tags; a bot sees `user:core` + allowed `user:<kind>` + `team` + its domain + `bot:<self>` + non-private scopes of bots that report to it).
- Desktop stores `mem_scope` **in `mind.db`** (desktop-only file; `argus.db` must not change), same columns as M05 §9.2 plus v3 `sync_id`. Keyed locally by `mind.memories.id`; synced by `sync_id = MemoryID(text)` as kind `memscope` so a line's scope is the same on both devices even though local ids differ.
- Migration of existing desktop memories: `profile`/pinned → `user:core`; `person` → `user:people`; `preference` → `user:core` if it reads as a standing rule, else `team`; `project`/`decision`/`fact` → `team`. Nothing private by inference.
- Enforcement is in the memory service and the TeamBus redaction pass, never in prompts. Private scopes sync only with "Sync private memory" on (default off), still E2E.
- Writing: stated vs inferred, `memory_propose` to Manager, secrets refused (`SecretGuards` port + desktop's existing secret patterns in `riskrules.credPath`), narrowness rule — all as M05 §4.3.

### 8.3 Files
- `~/.argus/desktop/team/bots/<id>/SOUL.md` (front matter `id, name, label, version, locked_sections`; headings Who you are / How you sound / What you own / Standing rules / Boundaries), versions in `bot_soul_versions` (last 20). Syncs as kind `soul` (`{botId, version, body, by, at}`); LWW by version then `u`; a locked-section edit from either device is refused on apply.
- `MEMORY.md` per bot and `USER.md` are **projections** rendered from the DB and parsed back on edit (failing parse keeps the DB and shows the diff). On desktop the user can also edit them in their own editor: the app watches the files and parses changes (desktop extra; same parser).
- Mirrored into the bot's Ubuntu home (`/home/<botId>/.argus/SOUL.md`) when it has a workspace, and into a Hermes home for HERMES bots.

---

## 9. Manager, routing, bot-to-bot, rooms, workers

Same as M05 §2, with desktop seams:
- **Manager = ARGUS**, fixed id `manager`, the main chat; tools = A-team Manager tools + desktop's `dispatch_agent / message_agent / cancel_agent / list_agents` + specialist tools (`dispatch_specialist … apply_specialist`) + Bot HQ `create_group`, `ask_user`.
- **Routing order** M05 §2.2: direct chat → room → Manager chat (command fast path → @mention → domain match on `routingHints` ≥ 0.75 silent / 0.5–0.75 announced → fast lane → multi-domain orchestration). Desktop fast path: deterministic parser + the existing `intent.go` action read; Needle (on-device model) is phone-only — desktop uses the gateway `quick` lane or a local Ollama model through ArgusRouter when present.
- **Delegation = a Job** (§6). Never blocks: one line + a pill.
- **TeamBus** `send_to_bot(bot, message, expects_reply, thread)`: `BotMessage` rows, depth carried, refused at depth 3, thread budget 20 model calls, scope redaction on payloads, collapsed "A ↔ B · n messages" line in both threads, no side doors. Cross-device: a message to a bot whose active job runs on the other device is delivered as a synced row and processed there (the target bot's runner).
- **Rooms**: ≤ 3 responders, last 12 messages, `post_to_group` / `stay_silent`, huddle ≤ 3 rounds / ≤ 30 calls, Manager facilitates.
- **Workers**: the desktop's background agents and specialists become WORKER templates (`worker-<id>`, hidden, report to their manager), parent permissions ∩ template groups. **Subagents** (≤ 4 per parent) = hidden child bots on `internal/agents`.

---

## 10. The 14 domains on desktop

Same catalog, same template files (`domain.json`, `SOUL.md`, `PLAYBOOK.md`, `skills/*.md`), vendored from argus-mobile `assets/domains/` so there is one source. Seeded the same way (Manager, Tempo, Inbox on; others via the setup picker or Manager's proposal on the third repeat).

Desktop-specific defaults (only the computer and app hints change; scopes, approvals and souls do not):

| Bot (label) | Desktop computer default | Desktop notes |
|---|---|---|
| Manager (Lead) | NONE | main chat; daily check runs on whichever device is on (§11) |
| Tempo (Time) | NONE | calendar via argus-connect; alarms are phone-only → placed on phone |
| Inbox (Comms) | NONE | mail via connectors; WhatsApp/SMS via `phone_ask` (phone) |
| Pulse (Health) | NONE | Health Connect is phone-only → reads placed on phone |
| Ledger (Money) | NONE | bank SMS parser is phone-only; spreadsheets/receipts on PC |
| Career (Work) | CLOUD/SELF_HOSTED on ask | LinkedIn in the desk's real Chrome |
| **Forge (Founder Dev/Ops)** | **UBUNTU** (+ host repos with worktree isolation) | home of ARGUS dev work: GitLab, CI watch, code review worker; never merges/tags/deploys/pushes protected branches |
| Hearth (Home) | NONE | Home Assistant over MCP works well from the PC |
| Pantry (Food) | PHONE | delivery apps → phone |
| Atlas (Travel) | CLOUD/SELF_HOSTED on ask | booking sites in real Chrome |
| Circle (Social) | NONE | contacts on phone |
| Tutor (Learning) | UBUNTU | desktop already has learn/flashcards/student packs |
| Clerk (Admin) | UBUNTU | PDFs, forms, OCR (`internal/ocr`) |
| Scout (Shopping) | CLOUD/SELF_HOSTED on ask | price watch in Chrome |
| Studio (Creative) | UBUNTU | desktop design studio, artboard, media are its tools |

`ComputerSpec` stays one value per bot (shared record); which physical computer backs it is per device (§13), so the same Forge record means "proot Ubuntu" on the phone and "WSL/container Ubuntu" on the PC.

---

## 11. Routines and proactivity on a PC

- **Routines** (`routines` table, kinds CRON / EVENT / CHECKIN / WATCH, owner bot, tz, `silent_if_nothing`, `silent_streak` back-off) are shared records. Each routine has one **runner device** the same way jobs do (§16.2): default = the device that can do it (phone for phone signals; PC for UBUNTU/desk work and WATCH polls), else the device most likely on at that hour (learned from `devices.last_seen`, inferred, shown to the user). `runs_in` keeps mobile's values (`phone | cloud`); on desktop a routine placed on the PC is `runs_in = "phone"` semantically "on a device" — the v3 `jobs.runner`-style field decides which (asked as a routines column in v3 too, §20).
- **Waking on desktop:** while ARGUS runs (tray-resident with the window closed, autostart on login already exists in `autostart_*.go`), an in-app scheduler fires routines. Backstop when ARGUS isn't running: `internal/sched` registers an OS entry (Task Scheduler / crontab) that launches ARGUS in tray mode at the next due time — it never runs the turn from the CLI, so the same engine, policy and audit apply.
- **Signals (SignalBus):** desktop sources = calendar/mail webhooks via argus-connect, file/folder watches, CI/webhook polls, `watch.go`'s screen-text watcher (kept frugal: ≤ every ~10 min, never full screen, quiet hours, hourly limit, backs off when ignored), app focus, network/power (laptop on charger), and synced phone signals summarised as `event` rows.
- **Arbiter:** one Manager arbiter per team, not per device. Suggestions sync; caps (≤ 3 proactive notifications/day, ≤ 1 per domain/day, quiet hours 22–07, mutes) are counted on the shared `proactivity` row so two devices never each spend the daily cap. A notification shows on the device the user is using (most recent input), not both; `notify` on desktop is one native notification worded like a text from ARGUS (existing rule).
- Morning brief / Today strip / weekly review: same, rendered in the desktop layout.

---

## 12. Models on desktop

- Per-bot `ModelPolicy` identical (lane, tier, pinned, effort, zeroRetention; D6: automatic, per-bot Depth, optional own Gemini key, no model-id picker on bots).
- **Desktop deviation (written down):** the main chat keeps Settings › Models and the model chip (`models.go`, own keys, ArgusRouter `auto/best-free`, local Ollama) because desktop users rely on them today. Bots never show a model-id picker; `pinned` may hold a desktop route (an ArgusRouter combo or a local model). On a device that can't serve that route (the phone), the bot falls back to Auto in its lane and says so once. `zeroRetention` bots prefer a local model on the PC when one is installed.
- Gateway headers/turn ids (`cloudai.NewTurn`, `X-Blaze-Turn`) and live model list as mobile (`/v1/models/live`).

---

## 13. What desktop adds — computers

### 13.1 What backs each `ComputerKind` on the PC

| `ComputerKind` | Phone backing | **Desktop backing** |
|---|---|---|
| NONE | — | — |
| PHONE | a11y phone control, WebView | the paired phone, through `phone_ask` over Link (§16.4); job placed on the phone when the step needs it |
| UBUNTU | shared proot Ubuntu 24.04, home + tmux window per bot | **shared Ubuntu 24.04 workspace on the PC**: Windows → WSL2 distro `argus` (imported from the Ubuntu 24.04 rootfs, ~800 MB, opt-in, D4); Linux / macOS → one rootless Podman (preferred) or Docker container `argus-workspace` (on macOS via Docker Desktop/colima/Podman machine). Per bot: Linux user + `$HOME=/home/<botId>`, own tmux window `term:<botId>`, Library dir `/home/<botId>/library` bind-mounted to `~/ARGUS/Library/<bot>` on the host |
| CLOUD / SELF_HOSTED | the desk on the owner's PC via Link, or a VM | **the desk image on this PC** (Docker: Xvfb + fluxbox + Chrome + x11vnc + noVNC, Bot HQ `box` scripts), one X display per bot, Chrome DevTools on 9200+display, all bound to 127.0.0.1 |
| CLOUD / CODESPACES, ORGO | provider APIs | same providers, same leases; desktop just shows them in a window |
| HERMES_HOST | remote | a Hermes on this PC or elsewhere |

Fallback when no workspace is installed: the host shell in the bot's own folder with today's guard and specialist isolation — offered, never chosen silently for a bot whose spec says UBUNTU.

### 13.2 Rules
- Install is a SETTINGS card with size and time; uninstall is a DELETE card. Nothing installs in the background.
- Locks (`KeyedLocks` port): `term:<botId>`, `desk:<display>`, `browser:<botId>`, `file:<path>` — two bots never drive one screen.
- Leases: `screens` table (shared schema) for desk displays; auto-stop on idle `idleStopMin` (default 10) for every provider, ARGUS-enforced; the PC desk costs nothing but still stops to free RAM.
- Starting a desk is COMPUTE_PAID only for paid providers; the PC desk is SETTINGS on first start per session (so the user knows a browser is running). Proactive routines never start any desk.
- Resource guard: no new workspace/desk start when free RAM < 2 GB or on battery below 20 % (`internal/sysinfo`).

### 13.3 Watch and take over
- **On the PC:** a Computer view per bot — noVNC in a Wails webview for the desk (watch = view-only, input dropped server-side; take over = input on, bot told "the owner has control — wait", resumes with a fresh look); a terminal view attached to the bot's tmux window (watch read-only / take over). Hand back is one click; Esc twice also hands back.
- **From the phone:** the phone opens the same desk over Link (LAN/Tailscale, pinned cert, Link token; VNC password never leaves the PC) or, off-network, over the Blaze-agent VNC relay (mobile P7-API-01) — this is D8's "self-hosted desk on your PC". The PC is the desk host; the phone is a viewer.
- **The user's own screen** is never a bot computer. `internal/screen` stays read-only context (screen text for the watcher); no bot clicks on the user's real desktop.

---

## 14. What desktop adds — long jobs while the PC is on

- **Tray-resident runner:** closing the window keeps ARGUS in the tray; jobs and routines placed on this PC keep running. Quit asks if jobs are running ("3 jobs are running. Hand them to your phone, keep them for later, or stop them?").
- **Longer budgets on the PC:** `maxJobMinutes` stays the bot's permission (default 30) but a job on a PC with mains power may be granted "long" (up to 8 h) per job by the user on its card; Autopilot's time budget (`APMinutes`) applies to specialists as today.
- **Sleep and shutdown:** on sleep/suspend, running jobs checkpoint (`internal/agents` already persists and resumes as *interrupted*); on wake they resume. On a planned shutdown, a job can be handed over (§16.2) if the other device can run it, else it stays queued on the PC.
- **Survive app restarts:** background agents resume; CloudRunEngine runs re-attach through `bgrun.Resume`; a local run that died is FAILED with the mobile wording.
- **Prefer the PC for heavy work:** placement sends long, code, browser and file-heavy jobs to the PC when it is online and the phone has the user's attention for quick ones.

---

## 15. What desktop adds — MCP host

Desktop already is an MCP **client** (`internal/connect/mcp.go`: Streamable HTTP, SSE, stdio — stdio works natively on a PC). It becomes an MCP **server** too.

| Server | Transport | Who uses it | Tools | Auth |
|---|---|---|---|---|
| **Team MCP (local)** | stdio (`argus-desktop mcp` entry for Claude Desktop/Cursor config) and Streamable HTTP on `127.0.0.1:<port>/mcp` | Claude, Cursor, other local agents | the agents-api v2 parity set: roster, `add_job`, `job_status`, `list_jobs`, `list_routines`, `pause_routine`, `list_approvals`, `team_activity`, `send_to_bot` (as a user message from "MCP", untrusted), optional scoped `memory_search` (off by default; never private scopes) | per-client PAT (`aat_`-style, created/revoked in Settings › Sync & devices, stored in the OS keychain), loopback only; HTTP refuses non-loopback origins |
| **Per-bot relay** `mcp://argus/<botId>` | local Streamable HTTP | a HERMES bot's engine on this PC | the bot's own granted tools | per-bot token; approvals happen inside the call (card on desktop or phone; the call waits; Allow / Always / Don't / expired → skipped) |
| **Cloud team MCP** | `argus-agents-api` v2 `/mcp` | any MCP client anywhere | same parity set, no memory | blaze-auth `bz_` + PATs (M05 §6.4) |

Rules: everything created over MCP lands `confirmed = false` (waits for an OK on a device); MCP output is untrusted (taint); `decide_approval` from an MCP client is refused for SPEND/DELETE and `on_device_only` approvals; MCP server off by default, one switch per server, a visible "connected clients" list with last-used times.

---

## 16. One team on phone and desktop

### 16.1 Sync: new CloudSync kinds
Same engine (`internal/cloudsync` on desktop, `connect/SyncEngine.kt` on mobile), same crypto (PBKDF2-SHA256 600k, AES-256-GCM over gzip, AAD `blaze-sync-v1|<kind>|<id>`), same envelope `{"v":1,"kind","id","t","data"}`, same id rule `[A-Za-z0-9._:-]{1,128}`. Item `t` = record `u` (HLC). New kinds (both apps, same names; §20):

| Kind | Id | Data | Delete | Notes |
|---|---|---|---|---|
| `bot` | `<botId>` | `TeamJson.encode(Bot)` (with apps) | tombstone (Manager never) | locked Manager fields re-applied on read (`lockedDiff`) |
| `soul` | `<botId>` | `{version, body, by, at}` | with bot | higher version wins, then `u` |
| `job` | `<jobId>` | `encode(Job)` + v3 `runner`, `leaseUntil` + its `job_steps` | tombstone after 30 days | only the runner moves `run` out of QUEUED |
| `routine` | `<routineId>` | `encode(Routine)` + runner | tombstone | |
| `approval` | `<approvalId>` | `encode(Approval)` | never pushed as delete | first non-pending decision wins; runner applies |
| `policy` | `<tool>:<botId>` | `{rule, setBy, at}` | tombstone | "Always allow" is team-wide per bot |
| `row` | `<botId>:<gen>:<origin>` | `encode(Row)` | never pushed as delete (like `msg`) | only `message`, `card`, `event` rows; newest 300 per thread at once, older backfilled (same budget logic as chats) |
| `memscope` | `<MemoryID(text)>` | `encode(MemScope)` minus local `memId` | with the memory line | private-scope lines only if "Sync private memory" |
| `device` | `<deviceId>` | `{name, platform, caps, lastSeen}` | on sign-out | heartbeat ≤ every 15 min while running |
| `proactivity` | `team` | the singleton row | — | shared daily cap / mutes / paused flag |

Not synced: `audit_log` (per-device chain; summaries go as `event` rows), `spend_ledger` (synced as `event` rows to Ledger's scope instead), `bot_threads` internals, `screens`, workspace/desk state, tool-call and notice rows, `team-*`/`job-*` model-context chats.

**D1 budget:** the gateway free plan is shared (100k row writes/day for everyone, `cloudsync_app.go`). Team kinds must be cheap: rows only when settled, job steps folded into the job item, device heartbeat ≤ 96/day, debounce 60 s like chats. Projected ≤ 500 writes/user/day on a busy day; to be measured in E5 before turning on for everyone.

### 16.2 Which device runs a job (placement)
1. **Capabilities** each device publishes in `device.caps`: `phone` (a11y, SMS, calls, notifications, Health Connect, alarms, location), `ubuntu`, `desk`, `local_model`, `mains_power`, `hermes`.
2. **Need** of a job = its bot's computer + tools the brief implies (cheap classifier: the same intent/tool-group read routing uses).
3. **At enqueue**, the creating device sets `runner`: the device that has every needed cap; ties → the PC if online and on mains for long/heavy jobs, else the device the user is on. No eligible device online → `runner` = best eligible device, job waits ("Waiting for your PC").
4. **Hand-over** is explicit and written as a new `u`: the user ("Run this on my phone"), a planned shutdown/quit, or a lease expiry (`lease_until` passes with no heartbeat from the runner — default 10 min for RUNNING, never for QUEUED) after which the other device may re-place it, logging "Picked up from your PC". A job that needs a step on the other device mid-run (e.g. a PC job needs an SMS read) asks over Link/`phone_ask`, it does not migrate.
5. Same for routines and for each WORKER/SUBAGENT (they run where their parent runs).

### 16.3 Approvals answered on either device
- The runner creates the `approval` (pending) and syncs it at once (push without waiting for the debounce). Both devices show the card; the phone also as a notification, the PC also in the tray.
- Either device decides; the decision is written to the approval item (`status`, `resolvedAt`, `resolvedBy = device name`) and pushed immediately.
- **Delivery lanes, fastest first:** (1) Link: if the devices are paired and reachable, the decision is also posted on the Link channel (`/v1/confirm` already exists in `pair.go`) — instant. (2) **Hot sync:** while any approval it owns is pending, the runner polls `GET /v1/sync/meta` every ~20 s (a read, no D1 writes) and pulls when the account seq moved. (3) The normal round.
- The runner applies only if the approval is still `pending` locally and the deciding device is one of the user's (holds the E2E key, which is implied by being able to write the item); the audit row records `decided_by` + device.
- `on_device_only` (default for SPEND/DELETE) means **the user's own ARGUS devices**, not "the runner only"; it excludes MCP/PAT/agents-api decisions. With biolock on, desktop asks for it on SPEND/CREDENTIAL.
- Timeouts as mobile (expired → skipped); a decision arriving after skip is shown as "came too late; ask again?".

### 16.4 Pairing (Argus Link) in the team
Link (`pair.go`, HTTPS 7377, self-signed cert pinned via QR, one-time code → long-lived token, works over Wi-Fi and Tailscale, no server in the middle) becomes the team's **fast lane**, never its record:
- existing: phone → PC `POST /v1/task` (run a turn on the PC), `/v1/confirm`; PC → phone `phone_ask` inbox.
- added (plan): `team/nudge` (tell the other device to pull now), `team/approval` (decision fast path), `team/handover` (move a job), `team/desk` (open a desk viewer session), `team/presence` (who's on, for placement and notifications).
- Pairing does **not** copy the sync passphrase or key; each device unlocks CloudSync with the passphrase itself. A device that is paired but not in sync gets Link-only features (phone_ask, remote turns, desk viewer) and the team shows "Turn on sync to share your team".
- Pairing also records the phone's `device` id ↔ Link device id, so placement knows Link reachability.

### 16.5 Conflicts
LWW per item by HLC `u`, with these field rules on merge (both apps): Manager locked fields always re-applied; `job.run` transitions out of QUEUED only by the runner; `approval` non-pending never goes back to pending; `soul` by version; `bot.enabled=false` from a domain switch-off wins over a concurrent rename. Two-device conflict tests reuse mobile's planned `TeamSyncTest` cases, run against both codecs.

### 16.6 Relationship to `argus-agents-api` v2
Kept as M05 §6.4 for: MCP clients anywhere, other apps, cloud routines (P10), events feed. Each device pushes a **redacted projection** (no bodies, no memory, no prompts beyond user-authored routine text) after its CloudSync round. If both are on, CloudSync is authoritative for devices; agents-api is authoritative only for decisions made by PATs, which the runner pulls and applies under §16.3 rules.

---

## 17. Package layout (plan)

```
internal/team/        models, codec (TeamJson parity), schema (vendored SQL v1..), store, botrules, rows, threads,
                      jobs, queue, bus (send_to_bot, threads), rooms, policy, audit, memscope, soul, routines,
                      signals, arbiter, placement, devices, hlc, testdata/mobile/ (golden fixtures)
internal/engines/     engine contract, local (App.run binding), cloudrun (bgrun), hermes (1.1)
internal/computer/    workspace (wsl, container), desk (docker image control, displays, leases), vnc proxy, locks
internal/mcpserve/    team MCP server (stdio + HTTP), per-bot relay
internal/cloudsync/   + team adapters (bot, soul, job, routine, approval, policy, row, memscope, device, proactivity)
package main          team_app.go, jobs_app.go, computers_app.go, mcp_app.go, link additions in pair.go
frontend/             Team · Chat · Life · Desk (slice 4) over Wails events team:*
```

---

## 18. Build order E0–E10 (desktop)

Each step ships behind a flag and leaves the 0.20 app working. Mobile phase alignment in brackets.

| Step | Ships | Exit check | Needs |
|---|---|---|---|
| **E0 Team core** [mobile P0–P1] | `internal/team` models + codec + vendored schema v2 + store + BotRules + rows; Manager = main chat; Tempo/Inbox seeded; golden fixtures from mobile pass | fixture `team.db` opens; every fixture record round-trips byte-identical; seeding matches `TeamStore.ensure` | fixture export in argus-mobile |
| **E1 Engine + threads** [P1] | BotEngine contract, LocalEngine over `App.run` bot sessions, RowMapper, per-bot threads, hidden `team-*`/`job-*` chats (incl. CloudSync exclusion), Team UI shell | Manager + 2 bots chat on desktop; nothing new in the chat list or sync | slice 4 shell |
| **E2 Jobs** [P1] | JobStore/JobQueue/runtime on `internal/agents`, delegation as jobs, workers = specialists | brief text golden; queue rules tests port mobile's JobsQueueTest | E1 |
| **E3 Safe hands** [P2] | ActionClass on every tool, Policy.Decide (port of mobile P2), cards in rows + existing confirm UI, audit chain, Pause all (tray/hotkey) | policy decision table tests shared with mobile; audit hash golden | mobile P2 policy |
| **E4 Souls & memory** [P3] | `mem_scope` in mind.db, migration of desktop memories, SOUL/MEMORY/USER projections + editor + file watch, per-bot model policy | scope visibility tests; projection round trip | E0 |
| **E5 One team (sync)** [ahead of mobile P8] | schema v3 (both apps), team CloudSync kinds, devices + heartbeat, placement + hand-over, approvals anywhere, hot sync, Link fast lane, D1 write measurement | two-device conflict suite on both codecs; approval decided on phone applied on PC (and reverse); no job runs twice under a forced partition test | mobile V3 + TeamSync adapters (§20) |
| **E6 Team talk & domains** [P5] | TeamBus (hop ≤ 3, budgets, redaction), rooms + huddle, subagents, 14 domain templates (vendored), setup picker, routing v2 | bus tests port; cross-device send_to_bot delivered to runner | E2, E4 |
| **E7 Proactive team** [P6] | routines per bot with runner device, tray-resident scheduler + OS backstop, SignalBus (incl. watcher), shared arbiter + caps, brief/Today | caps counted once across two devices; routine fires with app window closed | E5 |
| **E8 Computers** [P7] | Ubuntu workspace (WSL2 / Podman / Docker) with per-bot home + tmux, Library, desk image on the PC with screen per bot, leases/idle stop, Computer view watch/take-over, phone viewer over Link | take-over round trip on PC and from phone; watch can't send input; installs only after a card | mobile P7-API-01 image/relay |
| **E9 MCP host + agents-api** [P8] | local team MCP (stdio + HTTP), PATs, per-bot relay, agents-api v2 projection push + PAT decisions, CloudRunEngine for bots | Claude/Cursor see the team; MCP jobs arrive unconfirmed; PAT cannot approve SPEND | agents-api v2 deployed |
| **E10 Open engines** [P10, 1.1.0] | HermesEngine (local Hermes over local relay), cloud routines via agents-api, optional paid adapters | Hermes memory projection round trip | D7 |

E5 sits early on purpose: one team across devices is the desktop's main promise, and everything after it (routines, computers, MCP) assumes a job can be placed on the right device.

---

## 19. Parity table (mobile → desktop)

| Mobile thing | Desktop thing | Same / different | Why |
|---|---|---|---|
| `team/Models.kt`, enums, `DEFAULT_RULES` | `internal/team` Go types | **Same** (fields, spellings, defaults) | one team |
| `TeamJson.kt` | Go codec, golden-tested | **Same bytes** | sync + fixtures |
| `team.db` (`TeamSchema` v2, FK on, WAL, user_version) | `~/.argus/desktop/team.db`, vendored SQL | **Same file** | backups move; one schema owner (mobile) |
| `blaze.db` + `mem_scope` | `mind.db` + `mem_scope` (+ `sync_id`) | Different store, same scope model | desktop memory lives in mind.db; argus.db is CLI-shared |
| `BotEngine` / `LocalEngine` over `Agent.Session` | Go `BotEngine` / LocalEngine over `App.run` | Same contract, different loop | each app keeps its mature loop |
| CloudRunEngine (P8) | CloudRunEngine over `runs_app.go`/`bgrun` | Same, **earlier** on desktop | plumbing exists |
| HermesEngine (1.1) | HermesEngine (1.1), local relay | Same, local hop | PC can host Hermes |
| `BotRules` (Manager lock, seeds, worker ids) | port | **Same** | |
| `RowStore` / `BotThreads` / ArgusBridge | port; Manager thread = `main` chat | **Same** | |
| `JobStore` / `JobQueue` / `JobsRuntime` on BgAgents + TaskWorker | port on `internal/agents` (+ tray-resident) | Same rules, different runner | Go background agents |
| `AgentBudget.cap()` 1–4 by RAM | `prefs.MaxAgents` (default 4) | Different number | PC resources |
| Needle on-device command parser | intent parser + gateway quick lane / local Ollama | Different | Needle is an Android model |
| ConfirmGate / Modes / UndoCenter / SecretGuards | guard.go + riskrules + Plan/Build × Auto/Autopilot, mapped to the same ActionClasses and Policy | Same decisions, different inputs | keep desktop's command guard |
| Approval cards in rows | rows + existing confirm UI + tray; biolock for SPEND | Same cards | |
| audit_log hash chain | same, per-device chain | Same algorithm | |
| SOUL.md in `filesDir/bots/<id>` | `~/.argus/desktop/team/bots/<id>`, also editable in your editor | Same format | |
| 14 domains, `assets/domains/` | vendored templates | **Same** | |
| Domain computer defaults | PC defaults (§10) | Different backing | PC has Ubuntu/desk natively |
| Proot Ubuntu, home + tmux per bot (D4) | WSL2 / Podman / Docker Ubuntu, home + tmux per bot | Same model, different host | no proot on a PC |
| Cloud desk: Codespaces default, PC second (D8) | PC desk image is local default; Codespaces/Orgo same | Different default | the PC *is* the self-hosted desk |
| noVNC watch/take-over via relay | local noVNC view; serves phone over Link/relay | Desktop is host | |
| Phone control (a11y) | `phone_ask` over Link to the paired phone | Different (delegated) | only the phone can |
| Routines: AlarmManager + WorkManager | tray scheduler + OS scheduler backstop (`internal/sched`) | Same records, different wake | |
| Proactive / Jarvis / Triggers / Autopilot | watcher (`watch.go`), file/CI/webhook signals; phone signals via sync | Different sources, **one arbiter** | caps counted once |
| CloudSync (chats, memory) | same engine + team kinds | **Same** (new kinds both sides) | |
| TeamSync → argus-agents-api v2 (P8-API-02) | agents-api v2 as redacted projection only; device↔device via CloudSync kinds | **Different — asks mobile to change** | E2E for prompts/souls/rows, one record path (A2) |
| On-device MCP relay via gateway WebSocket | local MCP server (stdio + HTTP) + local per-bot relay | Different transport | PC can serve directly |
| Model picker: none (D6) | none on bots; main chat keeps Settings › Models | Deviation (main chat only) | existing desktop users, own keys, ArgusRouter |
| Desktop Link (AM-52) | `pair.go` Link + team endpoints | Same protocol, extended | |

---

## 20. Cross-repo asks

**argus-mobile (owner of the team schema and codec):**
1. Export golden fixtures (records + a `team.db`) from the JVM tests into a stable folder for desktop to vendor.
2. `TeamSchema` **V3**: `jobs.runner`, `jobs.lease_until`, `routines.runner` (same meaning), `rows.origin`, `mem_scope.sync_id`, `devices` table.
3. Move `u` to HLC in `TeamStore`/`JobStore` (M05 §6.4 already specifies it).
4. CloudSync kinds of §16.1 in `SyncAdapters.kt`; exclude `team-*`/`job-*` chats from chat kinds.
5. Re-scope P8-API-02 TeamSync: device↔device over CloudSync kinds; agents-api v2 push = redacted projection + PAT decisions.
6. Share the Policy decision table and audit canonicalisation as test vectors (P2).
7. Domain templates in `assets/domains/` stay the single source; desktop vendors them.

**Blaze-agent (D12: branches only, never `main`):** VNC relay (P7-API-01) must accept a PC-hosted desk as an upstream; no other gateway change is needed for E0–E8 (CloudSync routes and `/v1/sync/meta` exist).

---

## 21. Risks and open questions

| Risk | Mitigation |
|---|---|
| Kotlin and Go codecs drift | golden fixtures both ways; schema owned by mobile; desktop opens newer files read-only |
| A job runs twice across devices | single runner at enqueue (A3); explicit hand-over; lease only for RUNNING; partition test in E5 |
| Approval latency off-LAN | hot sync poll of `/v1/sync/meta` while pending; Link when reachable |
| D1 write budget shared by all users | settled rows only, windowing, heartbeats ≤ 96/day, measure in E5 before default-on |
| Workspace install friction (WSL/Podman/Docker) | opt-in with a card; host-folder fallback; one shared image |
| Desk on the PC exposes ports | bind 127.0.0.1; phone reaches it only via Link (pinned cert + token) or the authenticated relay; VNC password never leaves the PC |
| Local MCP server misused by other local software | off by default, loopback only, PAT per client, unconfirmed jobs, no SPEND/DELETE decisions |
| Two arbiters both notify | shared `proactivity` row and "notify where the user is" rule |
| Memory scope ids differ per device | `sync_id = MemoryID(text)` |

**Open questions for the owner** (the plan assumes the first answer):
1. Should a PC job be allowed to run past 30 min automatically when on mains power, or only per job on its card? *(Assumed: per job, on the card.)*
2. Workspace on Linux/macOS: Podman first, Docker if that's what's installed? *(Assumed: yes.)*
3. May the local MCP server offer scoped `memory_search` to Claude/Cursor at all (off by default)? *(Assumed: yes, off by default, never private scopes.)*
4. Team sync before mobile P8 — OK to ask mobile for schema V3 and the sync kinds early, so desktop E5 can ship? *(Assumed: yes; until then desktop runs a single-device team.)*
