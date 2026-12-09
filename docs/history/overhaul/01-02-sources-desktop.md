# 01–02 · Sources (Bot HQ + A-team) → Argus Desktop port notes

> Slices 1–2 of the desktop overhaul (see `desktop-overhaul.md` / `overhaul.md`). Status: **complete, first full pass** (2026-11-12).
> Inventories are **not redone**: feature ids and descriptions come from argus-mobile `docs/overhaul/01-bothq-inventory.md` (BH-01…BH-89, Bot HQ @HEAD, MIT) and `docs/overhaul/02-ateam-inventory.md` (AT-01…AT-72 = its "Feature index (72)", a-team @7c4b459a). Read those for what each feature does; this doc only says how it lands **here**.
> Checked against `Blaze-dekstop@main` (0.20.0, tree at `1c69a8c6`): every "equivalent today" names a real file in this repo.

## How to read the tables
- **Lands as**: where the work goes. Go backend (`internal/…`, root `*_app.go`), vanilla JS views in `frontend/dist`, the gateway / argus-connect / argus-agents-api (shared with mobile), **local box** = a per-bot container on the PC (Docker/Podman; WSL2 on Windows), **via paired phone** = Argus Link (`pair.go`, `phone_ask` in `internal/tools/phone.go`).
- **Desktop equivalent today**: the closest existing code, or `none`.
- **Eff.**: S ≤ 1 day · M 2–5 days · L > 1 week · `—` not ported.
- **Desktop vs mobile**: where the desktop port differs from the mobile decision (D1–D12 in mobile `overhaul.md`). Where nothing differs it says "Same".
- **DNP**: a row of the do-not-port register (mobile ids, or desktop `D-xx` rows below) that still applies.

## Headline differences from the mobile port
1. **Desktop keeps a web UI.** Wails is a WebView, so A-team's `app/www` JS/CSS can be lifted much more directly than on mobile (which rewrites in Compose). Only A-team's `Native` bridge is replaced (by Wails bindings). AT-01 is therefore a partial do-not-port here.
2. **The computer is local.** Bot HQ's per-agent computer (BH-50…56) and A-team's Ubuntu workspace (AT-41) land as a free **local box** per bot on the user's own PC, which is also the "self-hosted desk on your PC" that mobile's D8 points phones at. Cloud desks (Codespaces / Orgo) stay optional.
3. **Routines already run with the app closed** (`internal/sched` registers jobs with Task Scheduler / launchd / cron), so mobile's D9 deferral does not apply on desktop.
4. **Desktop keeps a model picker** (Custom models + ArgusRouter) as a documented exception to D6, behind "Argus Cloud (recommended)".
5. **Phone-only features** (Needle/Cactus, haptics, edge glow, notch, contacts/SMS/calls) are either skipped or reached **via the paired phone**.

## A. Bot HQ features (BH-01 … BH-89)

| ID | Feature | Lands in Argus Desktop as | Desktop equivalent today | Eff. | Desktop vs mobile port | DNP |
|---|---|---|---|---|---|---|
| BH-01 | Bot roster (multi-bot team, max 4) | New `internal/team` (Go: `team.db` schema shared with mobile, bots table) + roster rail in `shell.js` (left column of bot chats, A-team Home-as-chats) | `internal/agents/specialists.go` (transient specialists, no persistent bots) | L | Same team as phone via sync; no 4-bot cap; the wide screen shows the roster as a permanent left rail instead of a Home page | — |
| BH-02 | Primary bot ("Doug · Chief of Staff") | ARGUS = Manager = the existing main chat (`mind_app.go`, `onechat_app.go`) promoted to bot #0, undeletable (D3) | `mind_app.go` + `internal/mind` (one mind = the main assistant) | S | Same as mobile; desktop already has the one-mind main conversation to promote | — |
| BH-03 | Avatar system (25 shapes × 11 colours) | ARGUS orbs drawn in SVG/canvas in a new `orbs.js` (port of mobile `OrbGeometry` math) | `frontend/dist/colorwheel.js`, `brand.js` (halo mark only) | M | SVG instead of Compose Canvas; same geometry and seeds so a bot looks identical on both | BH-ART |
| BH-04 | Bot profile fields: label / description / instructions / mode / effort | Bot editor as a side sheet (`team.js`) bound to Go `team` package; effort → Depth (D6) | `projects.go` (standing instructions per project folder) | M | Editor opens in a side panel next to the chat instead of a full-screen sheet | BH-NOTE (mode kept) |
| BH-05 | SOUL.md persona file | Per-bot `~/.argus/bots/<id>/SOUL.md` generated from fields; editable in an in-app editor and in the user's own editor ("Open in editor") | `internal/persona/persona.go` + `v1.json` (one shared persona) | M | Desktop can expose the real file on disk and watch it (fsnotify) — a better fit than the phone; must stay byte-identical with mobile via sync | — |
| BH-06 | Pin / unread / last preview / status dots | Roster rail rows (`team.js`) + unread counts in Go store; tray badge + taskbar/dock badge | `sessions.go` (turn per chat, running state), `tray.go` | S | Adds dock/taskbar badge and tray dot, which mobile has no equivalent of | — |
| BH-07 | Search palette (⌘K) | Extend existing Ctrl+K picker to bots, bot chats, tasks, Library files and actions (true command palette) | `frontend/dist/shell.js` (Ctrl+K: chats, projects, views, commands), `selfknow/registry.go` | S | Native fit: desktop already has it, mobile has to invent a pull-down; desktop becomes the reference | — |
| BH-08 | Keyboard shortcuts | Central keymap in `shell.js` (⌘/Ctrl+K, B sidebar, ⇧⌘, details, ⌘, settings, ⌘1–9 jump to bot, ⌘N new chat, Esc stop) + Settings › Shortcuts list; global quick-ask stays in `hotkey.go` | `hotkey.go` (global quick ask), `shell.js`, `composer.js` (Enter / Shift+Enter) | S | Desktop-first feature; on phone it is hardware-keyboard only | — |
| BH-09 | Theme (system / light / dark) | Keep, re-skin to A-team tokens | `frontend/dist/theme.js`, `glass.css` | S | Same | — |
| BH-10 | Row-based transcript model | Go chat store emits typed rows (message, step group, card, notice) to `stream.js`; the row model shared with mobile `team.db` | `internal/chatpage`, `runEvents.js`, `steps.js` (parts, not rows) | M | Same model as mobile so sync is row-for-row | — |
| BH-11 | Streaming replies from the engine (SSE) | Keep Wails events from the native Go loop (no Hermes SSE) | `internal/llm/llm.go`, `stream.js`, `internal/cloudai/turn.go` | S | Already done natively | — |
| BH-12 | Trigger types into a turn (user / routine / bot / voice) | `internal/agents/mainline.go` Input gets kinds routine, bot, voice, phone | `internal/agents/mainline.go` (user, background result, retry), `pair.go` (phone task) | S | Desktop adds a "phone" trigger (Argus Link task) that mobile doesn't need | — |
| BH-13 | Live state + rotating activity phrases | Reuse runevents pills; per-bot state on the roster row and in the tray tooltip | `internal/runevents/*`, `friendly.go`, `progress.js` | S | Tray status line already exists on desktop | — |
| BH-14 | "Worked for 2m 10s · 7 steps" collapsible step list | Restyle existing step list to the BH summary line | `steps.js`, `trace_app.go` + `whathappened.js` ("What happened") | S | Desktop already richer (per-step model and timing) | — |
| BH-15 | Stop / interrupt (expires pending approvals) | Existing stop + expire this bot's open cards; Esc shortcut | `sessions.go`, `app.go` cancel, `tools/kill_*.go` (kills process trees) | S | Desktop must also kill child process trees (already does) | — |
| BH-16 | New conversation (generation bump, keep memory) | Per-bot "New chat" = fresh context + history drawer (D1) | `onechat_app.go`, `topics_app.go`, `longchat_app.go` | S | Same | — |
| BH-17 | Message provenance badges (from bot / routine / voice) | Row badge in `bubbles.js`; adds "from phone" | none (job results show as notices) | S | Extra "from your phone" provenance | — |
| BH-18 | Markdown + citation chips | Keep `md.js`; real citation chips from tool sources | `frontend/dist/md.js` | S | Same | BH-DEAD-7 |
| BH-19 | Notices (info / warn / error) | Keep | `notify.js` in-chat notices, `internal/llm/plain.go` (plain errors) | S | Same | — |
| BH-20 | Composer (Enter to send, + menu, mic) | Keep composer; add @mention bot picker, "Message <bot>" placeholder | `composer.js`, `attach.go` (+ menu, drag-drop, paste), `stt.go` | S | Drag-and-drop of files/folders, paste of screenshots: desktop-only strengths | — |
| BH-21 | Date dividers, jump-to-bottom, empty-chat hero | Keep / restyle | `onechat.js`, `chatpage` | S | Same | — |
| BH-22 | Dev fixtures mode (`?fixtures`) | `ci/design_shots.py` fixtures page with every card type | `ci/design_shots.py`, `ci/design.test.js` | S | Desktop already screenshots in CI; add a card gallery | — |
| BH-23 | Approval card (Allow / Always allow / Don't allow) | One card component for shell, file, connector, phone-send and app actions; "Always allow" writes a per-bot policy | `modes.go` (Auto/Autopilot), `permissions.go` (just-in-time), `tools/guard.go`, `riskrules.go`, connector always-allow in `internal/connect/manager.go` | M | Desktop gate is taint-aware like AM; port BH UX on top of it, never instead | — |
| BH-24 | Read-only auto-allow heuristic | Merge BH slug heuristic into existing read-only classifier | `internal/connect/readonly.go`, `tools/parallel.go` (parallelSafe) | S | Already present | — |
| BH-25 | Permissions page (standing "always allow", "Ask again") | Settings › Permissions per bot | `permissions.go`, `perms.js`/`perms.css` | S | Exists app-wide; becomes per bot | — |
| BH-26 | Question card (`ask_user`, ≤6 options) | Promote specialists' `ask_user` to every bot | `internal/agents/specialists.go` (`ask_user`, `agent_question`), `agents.js` | S | Already there for specialists | — |
| BH-27 | Connect card (`request_app_connection`) | Card opening the existing one-click connect (system browser OAuth, loopback redirect) | `connectors.go`, `internal/connect/broker.go`, `connectors.js` | S | OAuth in the system browser with loopback redirect, not an in-app popup | — |
| BH-28 | Draft card (preview, Send/Discard) | New real DraftCard for every outbound send (email, Slack, phone text) | `phone_preview` event in `pair.go`; `writing_app.go` accept/reject | M | Phone sends from desktop show a draft here, then the phone confirms (double gate) | BH-DEAD-4 |
| BH-29 | Hermes engine per bot (primary vs managed) | Native Go loop per bot; optional "external engine" adapter later (D7, after 1.0). Desktop is the one place a user could run Hermes locally (Python) | `internal/llm`, `internal/agents` (native loop) | L (adapter) | Mobile never embeds Hermes; desktop could host it later as an opt-in local engine | — |
| BH-30 | App system prompt (cache-stable) | Add "Team" block (who you are, teammates, your computer, app tools) to the stable prefix | `speed.go` (stable prefix), `internal/mind/prompt.go`, `selfknow` | S | Same | — |
| BH-31 | Model & provider picker per bot | Per-bot Depth + optional own key (D6); desktop keeps its Custom-models picker for power users | `models.go`, `cloudmodels_app.go`, `internal/router` (ArgusRouter) | S | Desktop **keeps** a model picker (Custom models / ArgusRouter) — documented exception to D6's "no model-id picker" | — |
| BH-32 | Subscription sign-in (Claude/ChatGPT/Grok) via terminal on the bot's screen | Skip in-app; ArgusRouter can front a user's own CLI-subscription tools later | `internal/router` (keys only) | — | Same ToS risk as mobile; skip | — |
| BH-33 | Engine status / restart / version | Per-bot status in bot settings (loop health, model in use) | `trace_app.go`, `usage_app.go`, router status dot in `router_app.go` | S | Same | — |
| BH-34 | "Own screen" detector (Hermes private Xvnc) + stop | Only relevant with a local box; detect duplicate X displays in the container | none | S | Desktop-only concern (local box) | — |
| BH-35 | Extra MCP servers for every bot | Existing MCP client; per-bot enable list | `internal/connect/mcp.go`, `mcpconfig.go` (`~/.argus/mcp.json`, shared with CLI) | S | Desktop already supports stdio MCP servers (phone can't) | — |
| BH-36 | Hermes-native tool surface (shell, files, browser, code…) | Capability checklist vs `internal/tools`: gaps are a real browser driver and a PTY terminal | `internal/tools/*` (run_shell, run_code, file_*, web_search, fetch_page, git, http_request, open_url…), `vision_app.go` | M | Desktop has most of it natively; browser automation (CDP) is the gap | — |
| BH-37 | Per-bot MCP endpoint (`/mcp/<botId>`) | Optional local MCP server per bot on 127.0.0.1 (beside ArgusRouter's port) so Cursor/Claude Code can call a bot; cloud copy via argus-agents-api | `internal/router/server.go` (local OpenAI gateway, 20128) | M | Desktop-only: local tools can talk to a bot over MCP | — |
| BH-38 | `save_file` (deliverable to Library) | `file_write` into the bot's Library folder + "Reveal in Finder/Explorer" | `internal/tools/files.go` (`file_write`) | S | Real filesystem; reveal/open with the OS | — |
| BH-39 | `x_search` (xAI) | Gateway tool (D12); BYO xAI key in keystore as fallback | `internal/tools/search.go` (`web_search`), `keystore` (xAI key type) | S | Same as mobile | — |
| BH-40 | `create/list/update/delete_routine` (cron + tz) | Map onto the OS scheduler | `internal/sched/sched.go` (Task Scheduler / launchd / systemd-cron), `schedule` / `schedule_add` tools, Schedule view | S | Desktop routines already run with the app closed (OS scheduler) — mobile's D9 deferral doesn't apply | — |
| BH-41 | Event routines (triggers) | Webhooks → gateway → desktop poll/push; plus local triggers (file changed in a folder, app opened, USB, network) | `watch.go` (screen-based suggestions) | M | Local triggers (fsnotify, process start) are desktop-only | — |
| BH-42 | `stay_silent` | Formal tool for routine / check-in / bot-to-bot turns | `watch.go` (most checks end silent), `jobnotify.go` | S | Same | — |
| BH-43 | `set_checkins` | Manager check-in settings | `internal/notify/policy.go` (quiet hours, full-screen, idle) | S | Respect "presenting / full screen / do-not-disturb" which only desktop can detect | — |
| BH-44 | `create_task` / `update_task` | AT jobs model (AT-17) in Go | Jobs view (`views.js` jobs), `job_log`/`job_input`/`job_stop` tools | M | Same | — |
| BH-45 | `send_to_bot` (hop limit 3) | Go team bus; reply returns as a row | `message_specialist` / `message_agent` (`internal/agents/tools.go`) | M | Same | — |
| BH-46 | `create_group` / `post_to_group` | Group rooms in `team` package | none | M | Same | — |
| BH-47 | `ask_user` | = BH-26 | `internal/agents/specialists.go` | S | Same | — |
| BH-48 | `request_app_connection` | = BH-27 | `connectors.go` | S | Same | — |
| BH-49 | Composio meta-tools (search / multi-execute) | `find_tools` over argus-connect + local connectors + MCP | `find_tools` (`internal/tools/select.go`), `internal/connect/manager.go` | S | Same | BH-75 (Composio) |
| BH-50 | One shared cloud computer, one screen per bot (Orgo) | **Local box**: one container per bot (Docker/Podman; WSL2 on Windows) with Xvfb + a VNC server; cloud desk (Codespaces/Orgo) as an option (D8) | none | L | Desktop can host the computer itself for free; also serves as the phone's "self-hosted desk" (D8 second option) | — |
| BH-51 | Screen dressing (wallpaper, dock, own Chrome profile) | Container image `argus-desk` with wallpaper, panel, Chromium profile per bot | none | M | Only meaningful with the local box | — |
| BH-52 | Live viewer: watch / take control / hand back | noVNC (MPL-2.0) embedded in a Bot › Computer tab or pop-out window; take-over pauses the bot's input | none | L | Big screen + mouse make takeover genuinely usable; pop-out window per bot | — |
| BH-53 | Screenshot endpoint / thumbnails on tool steps | Thumbnails from the container display; for "this computer", reuse `see_screen` | `vision_app.go`, `internal/screen` | S | Exists for the user's own screen | — |
| BH-54 | Computer settings page (screens in use, reset, hibernation) | Settings › Computers: container status, CPU/RAM/disk caps, reset, delete | `internal/sysinfo` (detects Docker/WSL) | M | Desktop-only (resource limits matter on a laptop) | — |
| BH-55 | Idle / hibernation watcher (disabled) | Build new: stop idle containers after N min | none | S | Matters on laptops (battery) | BH-DEAD-5 |
| BH-56 | Primary bot's own Chrome respected (`PRIMARY_CDP_URL`) | When driving the user's own browser, attach to an existing profile only with consent; never kill it | `internal/studio/artboard.go` (finds local Chrome/Edge, headless) | S | Desktop-only concern | — |
| BH-57 | Bot-to-bot messaging | Team bus (BH-45) + "from <bot>" rows | `internal/agents` (lead ↔ specialist) | M | Same | — |
| BH-58 | Group chats (rooms) | Rooms in the roster rail; multi-column view on wide screens | none (`duo.js` side-by-side compare is the closest) | M | Wide screen can show a room next to a bot chat | — |
| BH-59 | Subagents (hidden child bots) | Use the existing engine | `internal/agents/agents.go`, `specialists.go`, `bgagents.go` | S | Desktop already has real subagents with git-worktree isolation | BH-DEAD-1 |
| BH-60 | Hermes delegation inside one task | = specialists | `dispatch_specialist` (`internal/agents/specialists.go`) | S | Same | — |
| BH-61 | Cron routines | = BH-40 | `internal/sched/sched.go`, `main.go runJob` | S | Runs with the app closed today | — |
| BH-62 | Event routines (Composio realtime) | = BH-41 via argus-connect webhooks | none | M | Same + local triggers | BH-75 |
| BH-63 | Proactive check-ins (primary bot) | Manager check-ins on the existing watcher + notify policy | `watch.go`, `internal/notify/policy.go`, `notify_app.go` | S | Desktop already has quiet hours / full-screen rules | — |
| BH-64 | Tasks (per bot + global Tasks view) | Jobs view gets per-bot filter and a detail pane | Jobs view (`views.js`), `runs_app.go`, `internal/bgrun` | M | Master-detail layout on desktop | — |
| BH-65 | Library (bot's files) | Per-bot folder `~/.argus/bots/<id>/library` (or inside the project folder) with a file browser, preview, open/reveal, drag-out | `internal/tools/files.go`, `internal/longchat/artifacts.go`, Archive view | M | Strong desktop fit: real folders, drag files out to other apps | — |
| BH-66 | Skills (per bot, user-written) | Existing skills + per-bot enable list | `internal/skillpack`, `tools/skills.go`, Skills view, `learn_app.go` | S | Desktop skills already shared with CLI in `~/.argus/skills` | — |
| BH-67 | Memory view: MEMORY.md + USER.md, forget one | Memory view gets per-bot scope + file view | `memgraph.go` + `memory.js` (graph), `internal/store/memories.go`, `tools/memmeta.go` | S | Desktop graph is richer; add the BH file view | — |
| BH-68 | Voice agent memory injection | Same recipe when a voice backend lands | `internal/mind/prompt.go` | S | Same | — |
| BH-69 | Voice call (realtime, speaks as the bot) | Call window (pop-out) using WebView mic → gateway realtime (Gemini Live / xAI via D12) or local whisper.cpp + local TTS (Piper) | `stt.go` (whisper.cpp dictation only) | L | WebKitGTK (Linux) mic support is uneven — local whisper.cpp path is the reliable one on Linux | — |
| BH-70 | Per-bot voice settings (voice, speed, language, preview) | Settings per bot; voices from backend or Piper voices | none | M | Local voices possible on desktop | — |
| BH-71 | Dictation (hold-to-talk STT) | Keep local whisper.cpp | `stt.go`, `composer.js` mic | S | Already done (offline, free) | — |
| BH-72 | App marketplace (catalog, categories, search) | Connectors page re-laid as a catalog grid over argus-connect + local connectors + MCP | `connectors.go`, `internal/connect/catalog.go`, `accounts.js` | M | Grid with search on a wide page | BH-75 |
| BH-73 | Per-user Composio sessions + tool execution | argus-connect (server-side creds) + local broker | `internal/connect/broker.go`, `account.go` | S | Same | BH-75 |
| BH-74 | "Add to Slack" suggestion | Optional hideable tip | `connectors.js` (Slack connector exists) | S | Same | — |
| BH-75 | Google sign-in via Composio Gmail | Not ported | `account.go` (Argus account), `internal/connect/google.go` | — | Same | BH-75 |
| BH-76 | `ALLOWED_EMAILS` allow-list | Not ported | gateway waitlist (`internal/cloudai` 403 handling) | — | Same | BH-76 |
| BH-77 | Dev login, owner key, one-time sign-in links | Not ported | `pair.go` (QR pairing) | — | Same | BH-77 |
| BH-78 | 30-day cookie sessions in SQLite | Not ported | `account.go` token in OS keychain, `internal/biolock` (Hello / Touch ID) | — | Desktop uses the OS keychain, not Android Keystore | BH-78 |
| BH-79 | Secrets hygiene (minimal child env) | Child processes, MCP servers and containers get a scrubbed env; keys never exported | `internal/keystore`, `tools/guard_net.go`, `tools/riskrules.go`, `trace_app.go` scrub | S | More important on desktop: real shells and stdio MCP servers inherit env | — |
| BH-80 | Known security gaps (shared computer, ungated browser/shell) | Fix by design: one container per bot, per-bot Library, every shell/browser action through the existing guard | `tools/guard.go`, `internal/agents/isolate.go` | M | Desktop risk is higher (real PC) — isolation is mandatory | — |
| BH-81 | SSE event hub (per user) | Wails events in-app; gateway SSE for phone ↔ desktop sync | Wails `EventsEmit` (`app.go`), `internal/cloudsync` | S | Same | — |
| BH-82 | REST API surface (reference) | Reference for argus-agents-api + optional local API | `internal/router/api.go` (pattern) | — | Reference only | — |
| BH-83 | SQLite schema | `team.db` (same schema as mobile) beside `argus.db` | `internal/store/store.go` (`~/.argus/argus.db`), `internal/longchat/db.go` | M | Pure-Go SQLite already in use | BH-DEAD-3 |
| BH-84 | Install/upgrade on the computer (pack, install script) | Container image build + pull for the local box; app itself keeps signed self-update | `update.go`, `update_verify.go`, `selfupdate.go` | M | Desktop must ship/pull the desk image | — |
| BH-85 | Tests (Playwright e2e) | Use as specs for `ci/*.test.js` + Go tests | `ci/design.test.js`, `ci/handles.test.js`, Go `_test.go` | M | Same | — |
| BH-86 | "Grokbot" branding leftovers | Not ported | `internal/brand/brand.go` | — | Same | BH-86 |
| BH-87 | Muse-style social connections (new) | People graph in `internal/store` + Memory graph view; cross-account bot links via argus-agents-api with consent | `memgraph.go` (memory graph, people inferred) | L | Graph view is a natural desktop surface; contacts come "via paired phone" | — |
| BH-88 | Editable soul + memory files (new) | In-app Markdown editor + "Open in my editor" with file watch, synced with Mind | `internal/store`, `internal/persona` | M | Desktop can edit real files on disk (phone needs an in-app editor only) | — |
| BH-89 | Grok Bot features not carried (templates, drafts, subagents) | Templates (P1-TM-04), drafts (BH-28), subagents exist | `internal/agents` | M | Same | BH-DEAD-6 |

## B. A-team features (AT-01 … AT-72)

| ID | Feature (A-team group) | Lands in Argus Desktop as | Desktop equivalent today | Eff. | Desktop vs mobile port | DNP |
|---|---|---|---|---|---|---|
| AT-01 | WebView shell + `Native` bridge (A1) | Wails bindings (Go methods on `App`) replace the `Native` bridge; the WebView itself stays (Wails is a WebView) | `main.go`, `app.go` (Wails app + bound methods) | — | Unlike mobile (native Compose), desktop keeps a web UI, so A-team's `www/` JS/CSS can be **lifted closely**; only the bridge is replaced | AT-01 (bridge only) |
| AT-02 | Nav stack + reopen last page (A2) | View router remembers last view, bot and scroll per window; Back/Forward on mouse buttons and Alt+←/→ | `views.js` (`show()`), `shell.js` | S | Mouse back buttons + window state restore | — |
| AT-03 | Notch Bots / Chat pill (A3) | Not a notch: top-bar segmented control "Team · Chat" or the left roster rail | `shell.js` top bar (Home / Chat / Projects) | S | Phone-only shape; desktop uses the top bar | see desktop DNP D-03 |
| AT-04 | Chat page bound to the Manager (A4) | Chat tab = ARGUS (Manager) thread | `onechat_app.go`, `onechat.js` | S | Already the default chat | — |
| AT-05 | Chat drawer, saved chats (A5, v2.19) | Collapsible left history column inside a bot's chat (D1) | `sessions.go`, `projects.go`, `chat.css` (chat list), Archive view | S | Persistent column instead of a swipe drawer | — |
| AT-06 | Home: the team as chats (A6) | Roster rail + a "Team" overview page (cards per bot: state, last line, needs-you) | `home_app.go` + `home.js` (widget board — different) | M | Keep the Home widget board as its own tab; team list lives in the rail | — |
| AT-07 | "+" sheet (New) (A7) | "+" menu / ⌘N: new bot, chat, job, routine, room; also in the command palette | `attach.go` (+ menu for attachments) | S | Menu + shortcut instead of a bottom sheet | — |
| AT-08 | Theme: match / dark / light (A8) | Keep; adopt A-team tokens | `theme.js` | S | Follows OS theme on all three platforms | — |
| AT-09 | First-run setup (A9) | Extend onboarding: sign in → folder → meet the team (pick starter bots) | `onboarding.go`, `onboard.js` | S | Same | — |
| AT-10 | Sheets, toasts, long-press, empty states (A10) | Side sheets / dialogs, toasts, **right-click context menus** instead of long-press | `polish.js`, `bubbles.js`, `glass.css` | S | Long-press → right-click + hover actions | — |
| AT-11 | Bots as chats (B1) | Go `team` package bot entity (= BH-01) | `internal/agents/specialists.go` (transient) | L | Same | — |
| AT-12 | Bot editor + look (B2) | Side-sheet editor (= BH-04) with colour wheel | `colorwheel.js`, `projects.go` | M | Same | — |
| AT-13 | Orb avatars, Manager sphere, app icon (B3) | SVG orbs (= BH-03); tray icon keeps the ARGUS A | `brand.js`, `build/tray`, `tray.go` | M | Tray/dock icons are desktop extras | BH-ART |
| AT-14 | Built-in Manager (locked) (B4) | = BH-02 | `mind_app.go` | S | Same | — |
| AT-15 | Manager tools (B5) | Port: create/edit bot, assign job, delegate, approve on behalf (gated) into `internal/agents/tools.go` | `dispatch_agent`, `message_agent`, `list_agents` (`internal/agents/tools.go`) | M | Same | — |
| AT-16 | `update_agent` / `note_team` (B6) | Port as tools with undo | `tools/memory.go` (`memory_update`), `studio_app.go` undo pattern | S | Same | — |
| AT-17 | Jobs model + Jobs page (C1) | Jobs view becomes A-team Jobs (due, deps, owner bot, state) | Jobs view (`views.js`), `internal/bgrun`, `runs_app.go` | M | Table/board layout with sorting on desktop | — |
| AT-18 | Job queue runs + waits-on (C2) | Go queue per bot (one job per bot at a time) on top of bgrun | `internal/bgrun/manager.go`, `bgagents.go` | M | Desktop can run more in parallel (CPU/RAM-based slots) | — |
| AT-19 | Approvals inline / "N need you" (C3) | Approval cards in chat + an "Approvals" inbox in the rail + tray badge + actionable OS notification | `permissions.go`, `modes.go`, `notify_app.go` | M | Approve from the notification (macOS/Windows actions) | — |
| AT-20 | Verified `done_job` (C4) | Verify policy before a job closes | `intent.go` (tool-required turns), specialist review in `internal/agents/specialists.go` | S | Same | — |
| AT-21 | Failed jobs log + retry/backoff (C5) | Port | `internal/runevents/retry.go`, `internal/bgrun/final.go` | S | Same | — |
| AT-22 | Background jobs with completion pings (C6, partial) | Use existing | `bgagents.go`, `jobnotify.go`, `notify_app.go` | S | Desktop already has it | — |
| AT-23 | Compose graph (team org chart + job deps) (C7) | Graph view (SVG/canvas, pan/zoom) reusing the memory-graph renderer | `memgraph.go` + `memory.js` (graph renderer) | M | Much better fit on a big screen with mouse zoom/drag | — |
| AT-24 | Streaming + parts + Stop (D1) | Keep; port A-team edge rules | `internal/llm/llm.go`, `stream.js`, `sessions.go` | S | Same | — |
| AT-25 | Native tool calls + fenced-block fallback (D2) | Merge cases | `internal/llm/calls.go`, `textcalls.go`, `textguard.go`, `textcalls_app.go` | S | Same | — |
| AT-26 | Tool cards + grouped steps (D3) | Restyle | `steps.js`, `friendly.go` | S | Same | — |
| AT-27 | Markdown (D4) | Restyle | `md.js` | S | Same | — |
| AT-28 | Attachments (D5) | Keep; add per-bot Library save | `attach.go`, `internal/llm/attach.go` | S | Drag-drop folders, paste screenshots | — |
| AT-29 | Context window / summary / time zone (D6) | Keep | `longchat_app.go`, `internal/longchat/compact.go`, `topics_app.go` | S | Same | — |
| AT-30 | Home box command router (Needle → gateway → rules) (D7) | Command palette + `@bot` routing; quick rules in Go; no Needle | `intent.go`, `internal/cloudai/think.go`, `shell.js` Ctrl+K | M | No on-device Needle on desktop; desktop CPU can run a small local model via ArgusRouter if wanted | AT-CACTUS |
| AT-31 | Sign-in banner / offline replies (D8) | Keep | `account.go`, `internal/llm/plain.go`, `internal/router` (local free providers) | S | Same | — |
| AT-32 | No filler / unbacked claims / notif summaries (D9) | Merge rules | `internal/persona`, `internal/privacy` | S | Same | — |
| AT-33 | Workspace snapshot, "LOOK FIRST", working set (D10) | Port to project folders | `projects.go`, `internal/sysinfo`, `tools/files.go` | S | Real project folders | — |
| AT-34 | Guard layer (E1) | Merge A-team rules into the Go guard | `tools/guard.go`, `guard_net.go`, `riskrules.go`, `permissions.go` | S | Desktop guard is the stronger base | — |
| AT-35 | Built-in code review (E2) | Reviewer bot + existing specialist review before apply; diff viewer pane | `internal/agents/isolate.go` (worktrees), `apply_specialist`, `internal/studio/diff.go` | M | Desktop already reviews; add a side-by-side diff view | — |
| AT-36 | Live gateway model picking (F1) | Keep | `internal/cloudai/route.go`, `turn.go` | S | Same | — |
| AT-37 | Gemini own key, per bot (F2) | Per-bot key from keystore + cool-down | `internal/keystore`, `keysync.go`, `models.go` | S | Keys shared with Argus CLI | — |
| AT-38 | Needle on-device commands (F3) | Not on desktop | `intent.go`, `internal/cloudai/think.go` | — | Phone-only (Cactus/Needle). Desktop routes via quick rules / ArgusRouter | AT-CACTUS, D-38 |
| AT-39 | Needle fine-tune data (F4) | Keep dataset in a-team / mobile; not a desktop concern | none | — | Skip on desktop | — |
| AT-40 | Plan display (F5) | Keep | `internal/cloudai/plan.go`, `usage_app.go`, `usage.js` | S | Same | — |
| AT-41 | Ubuntu PRoot workspace + tmux per bot (G1) | Local box: per-bot container/WSL2 home; or "direct" mode on the real PC with the guard | `tools/shell.go` (user's own shell), `internal/agents/isolate.go` | L | No PRoot on desktop: Docker/Podman (Linux/macOS), WSL2 (Windows); fallback = per-bot folder on the host | — |
| AT-42 | Terminal (PTY + xterm.js) (G2) | xterm.js in a Terminal tab/pane + Go PTY (`creack/pty` on Unix, ConPTY on Windows); attach to a bot's tmux | none (`run_shell` only, no interactive terminal) | M | Desktop fit: split pane next to chat, real keyboard | — |
| AT-43 | Files: attach / save / preview / share / zip (G3) | Keep tools; "share" = reveal in Finder / Explorer, copy path, drag out | `tools/files.go`, `attach.go`, `export_windows.go` | S | Native file manager integration | — |
| AT-44 | `write_file` (G4) | = `file_write` | `tools/files.go` | S | Exists | — |
| AT-45 | The bots' own browser (G5) | Headless/visible Chromium driven over CDP (bot's own profile), inside the local box or on the host | `internal/studio/artboard.go` (finds Chrome/Edge for headless export), `open_url`, `fetch_page` | L | Desktop has real Chromium available — full automation, unlike the phone | — |
| AT-46 | Cloud computer + lease + guard (G6) | Optional (D8); local box first | none | M | Desktop's own box is free; cloud is for when the PC is off | — |
| AT-47 | Computer view (G7) | = BH-52 noVNC pane / pop-out | `vision_app.go` (reads the user's own screen) | L | Same as BH-52 | — |
| AT-48 | ARGUS sign-in (H1) | Keep | `account.go`, `internal/biolock` | S | Hello / Touch ID unlock is desktop-only | — |
| AT-49 | Connectors page + logos (H2) | = BH-72 catalog over argus-connect | `connectors.go`, `connectors.js`, `accounts.js` | M | Same | — |
| AT-50 | Connector tools for agents (H3) | Keep; per-bot scoping | `internal/connect/manager.go` | S | Same | — |
| AT-51 | My skills + Polish + Argus originals (H4) | Add A-team skill sources to the pack | `internal/skillpack`, `skills/`, `polish.js` | S | Same | — |
| AT-52 | Vault / provider keys (H5) | Keep | `internal/keystore` (OS keychain), `keysync.go` | S | OS keychain instead of Android Keystore | — |
| AT-53 | Hybrid memory, per bot + team (H6) | Add scope column (bot / team / private) to memories | `internal/store/memories.go`, `internal/mind` | M | Same | — |
| AT-54 | Manager profile + auto-learn (H7) | Merge | `internal/learn`, `learn_app.go`, `selfknow` | S | Same | — |
| AT-55 | Two-way team sync (H8) | TeamSync adapter on the existing sync engine (bots, jobs, rooms as item kinds) | `internal/cloudsync/*` (E2E encrypted, ported from Android) | M | Same team on phone and desktop | — |
| AT-56 | Backup / import / erase / demo team (H9) | Export/import `.argus` bundle; A-team import | `cloudmodels_app.go` export, `csv_app.go` exports | M | Save-to-file dialogs | — |
| AT-57 | Removed Connections / gmail helpers (H10) | Not ported | `internal/connect/google.go` (own Gmail tools) | — | Same | AT-57 |
| AT-58 | Routines, closed-app (I1) | OS scheduler | `internal/sched/sched.go`, `main.go runJob`, Schedule view | S | Already runs closed-app on all three OSes | — |
| AT-59 | Daily check + suggestion cards (I2) | Manager daily check on the watcher | `watch.go`, `home_app.go` | S | Same | — |
| AT-60 | Notification list + system notifs (I3) | Keep | `notify_app.go`, `internal/notify/history.go` | S | Same | — |
| AT-61 | Vault-style pings (avatar, edge glow, haptics, pop-up) (I4) | Notification with the bot's orb as icon + optional orb pop-up (`shell.go` orb window); no haptics | `shell.go` (orb quick ask), `notify_app.go` | S | Haptics/edge glow are phone-only → skip; orb window is the desktop pop-up | D-61 |
| AT-62 | REST `/v1` (J1) | Reuse argus-agents-api server | `internal/cloudsync/client.go` (pattern) | S | Same | — |
| AT-63 | MCP `/mcp` + OpenAPI (J2) | Reuse server; plus local per-bot MCP (BH-37) | `internal/connect/mcp.go` (client) | S | Same + local | — |
| AT-64 | Auth / tenancy (J3) | Argus account token | `account.go` | S | Same | — |
| AT-65 | Evals harness (K1) | Keep external; desktop traces as input | `trace_app.go` | S | Same | — |
| AT-66 | Playwright / Java tests (K2) | Specs for `ci/*.test.js` | `ci/` | M | Playwright runs natively against desktop UI | — |
| AT-67 | No-Gradle build (K3) | Not ported | Wails build + `.gitlab-ci.yml` | — | Desktop builds with Wails | AT-67 |
| AT-68 | Per-bot Settings cards (L/Settings) | Settings window with left nav; per-bot pages | `app.js` settings sections (behaviour, appearance, memory…) | M | Two-pane settings | — |
| AT-69 | Step budget + StepGuard (D1/E1) | Merge | `internal/agents/specialists.go` (step budget), `internal/llm/budget.go` | S | Same | — |
| AT-70 | Interrogation bounce / short replies (D6) | Merge | `internal/persona` | S | Same | — |
| AT-71 | Server / `cmd &` detach (E1) | Keep; list running processes per bot with stop | `tools/shell.go`, `tools/kill_*.go`, `internal/hidecmd` | S | Desktop: long-running dev servers are common; show them in a Processes pane | — |
| AT-72 | Parallel tool calls (D1, not started) | Use existing | `internal/llm/batch.go`, `tools/parallel.go` | S | Exists | — |

## C. Desktop-class features to add (not in Bot HQ or A-team as shipped, possible because this is a PC)
| ID | Feature | Why desktop | Lands as | Eff. |
|---|---|---|---|---|
| DX-01 | **Local box per bot**: one container (Docker/Podman; WSL2 on Windows) with Xvfb + VNC + Chromium, per-bot home, CPU/RAM/disk caps, idle stop | Free replacement for Orgo; isolates bots from each other and from the user's files (fixes BH-80) | Go `internal/desk` + Settings › Computers | L |
| DX-02 | **Watch / take over in a pop-out window** (noVNC, one window per bot, can sit on a second monitor) | Mouse + big screen make takeover real | JS pane + Wails secondary window | M |
| DX-03 | **Interactive terminal pane** (xterm.js + PTY/ConPTY), attachable to a bot's tmux, split next to the chat | Real keyboard; no terminal today | Go PTY + `terminal.js` | M |
| DX-04 | **Browser automation over CDP** (bot's own Chromium profile; opt-in attach to the user's browser) | Full Chromium is available on every PC | Go CDP driver + approval cards | L |
| DX-05 | **Desk for the phone** (D8 second option): the paired phone's bots can lease this PC's local box over Argus Link / Tailscale | Turns the PC into the team's always-on computer | `pair.go` extension + gateway relay | M |
| DX-06 | **Local triggers for routines**: file/folder changed, app opened/closed, network/VPN up, USB device, idle/return | OS hooks exist only on desktop | `internal/sched` + fsnotify | M |
| DX-07 | **Per-bot local MCP server** on 127.0.0.1 so Cursor / Claude Code / CLI can talk to a bot | Developer tools live on the PC; ArgusRouter already sits on 20128 | Go, beside `internal/router` | M |
| DX-08 | **Multi-window / multi-pane**: two bot chats or a room side by side, detachable chats | Wide screens | JS layout + Wails windows | M |
| DX-09 | **Global command palette** from the quick-ask hotkey: "@Atlas …" from any app, routed without opening the window | `hotkey.go` + orb already exist | JS + Go | S |
| DX-10 | **Screen-aware bots**: share the front window (`read_screen` / `see_screen`) with a chosen bot, per-bot permission | `internal/screen` already reads the front window on all 3 OSes | Go permission + card | S |
| DX-11 | **Diff / review pane** for code-changing jobs (side-by-side, apply per hunk) | Specialist worktrees already exist | JS on `internal/studio/diff.go` | M |
| DX-12 | **Local models through ArgusRouter** (Ollama / llama.cpp) as a per-bot option for private or offline bots | PC CPU/GPU; desktop's answer to mobile's on-device Needle/Qwen | `internal/router` provider | S |
| DX-13 | **Actionable OS notifications** (Approve / Deny / Reply) and dock/taskbar badges for "N need you" | macOS/Windows notification actions | `notify_app.go` | M |
| DX-14 | **Local voice stack**: whisper.cpp (exists) + Piper/Kokoro TTS for offline calls with a bot | Reliable where WebKitGTK mic/audio is weak | Go helpers | M |
| DX-15 | **Processes pane**: every dev server / background command per bot, with logs and stop | Long-running commands are common on PCs | JS on `tools/shell.go` | S |

## D. Desktop do-not-port register
Copied from argus-mobile `docs/overhaul/do-not-port.md` (13 checked rules + notes), adapted to desktop, plus desktop-only rows. Mobile's checker (`tools/check-do-not-port.mjs`) scans Kotlin paths, so it does not apply here. **Proposed** (plan only, not built in this slice): a desktop checker scanning `*.go`, `internal/`, `frontend/dist/`, `cloud/src/` with the same row ids; until it exists the "Check" column is the intended rule.

| Row | Not ported | Source | Why | Replaced on desktop by | Check |
|---|---|---|---|---|---|
| BH-75 | Google sign-in via Composio Gmail | BH `lib/auth.ts` | ARGUS has its own account; Composio never in the app (D5) | `account.go` Argus account; apps via argus-connect + `internal/connect` | grep `composio` |
| BH-76 | `ALLOWED_EMAILS` allow-list | BH server env | Server-only gate | Gateway waitlist | grep `ALLOWED_EMAILS` |
| BH-77 | Dev login, owner key, one-time sign-in links | BH `lib/auth.ts`, `scripts/` | Dev-only | Argus Link QR pairing (`pair.go`) | grep `/auth/dev`, `/auth/owner`, `sign-in-link` |
| BH-78 | 30-day cookie sessions in SQLite | BH `lib/auth.ts` | No cookie session in a desktop app | Account token in the OS keychain (`account.go`), Hello / Touch ID (`internal/biolock`) | grep `auth_sessions` |
| BH-86 | "Grokbot" branding | BH web + server | Not our name | `internal/brand` | grep `grokbot` (case-insens.) |
| BH-ART | Bot avatar artwork (`shapes/*.svg`, `shapes.gen.ts`, `BotAvatar.tsx`) | BH web | Grok Bot design, **not MIT** | ARGUS orbs drawn from scratch in SVG (same geometry as mobile `OrbGeometry`) | grep `shapes.gen`, `BotAvatar` |
| BH-DEAD-1 | `agent/subagents.ts` as written | BH server | Dead code | `internal/agents` (real subagents with worktree isolation) | grep `createSubagent` |
| BH-DEAD-2 | `/memories/consolidate`, `/compact` stubs | BH server | Stubs | `internal/longchat/compact.go`, memory dedupe | grep `memories/consolidate` |
| BH-DEAD-3 | Unused tables `llm_items`, `pending_turns`, `memory_jobs`, `compactions` | BH `db.ts` | Never used | `team.db` without them | grep table names |
| BH-DEAD-4 | Draft card with no emitter | BH `Cards.tsx` | Nothing sends it | Real DraftCard for every send (BH-28) | no (built new) |
| BH-DEAD-5 | Disabled idle-suspend watcher | BH server | Off in BH | Local-box idle stop (DX-01) | no (built new) |
| BH-DEAD-6 | "Bot templates: coming soon" | BH web | Placeholder | New bot → From a template | no (built new) |
| BH-DEAD-7 | `citations` never filled | BH types | Empty | Real reply sources | no (built new) |
| BH-NOTE | Bot `mode` (personal / teammate) | BH bot record | **Kept on purpose** (`team.db bots.mode`) | Given meaning by templates | no (kept) |
| AT-01 | A-team `Native` JS bridge (~50 methods) | AT `MainActivity.java`, `www/` | Android-only bridge | Wails bound Go methods. **The `www/` UI itself may be lifted** (desktop is a WebView) — the mobile reason "ARGUS is native Compose" does not apply | grep `Native\.` in `frontend/dist` |
| AT-57 | On-phone Connections card, tokens in shell env, `gmail_list` / `cal_list` helpers | AT v2.16b | Removed upstream; tokens in env are unsafe | argus-connect + `internal/connect/google.go` tools | grep `~/.argus/env`, `gmail_list` |
| AT-67 | No-Gradle build | AT `app/build.sh` | Android build | Wails build | n/a on desktop (nothing to grep) |
| AT-CACTUS | `cactus.wasm`, `cactus.js`, `needle-worker.js` | AT `www/` | 37 MB WebView runtime; on desktop it's also unneeded | Quick rules (`intent.go`, `cloudai/think.go`); optional local models via ArgusRouter (DX-12) | grep `cactus`, `needle-worker` |
| D-03 | Notch Bots/Chat pill (AT-03) | AT `www/` | Phone notch shape | Top-bar segmented control / roster rail | no (UI choice) |
| D-38 | Needle on-device command parsing + fine-tune data (AT-38/39) | AT, mobile `FastLane` | Phone-only model path | As AT-CACTUS | grep `libneedle`, `needle3` |
| D-61 | Haptics, edge glow (AT-61 part), phone overlays | AT `www/`, mobile `ScreenGlow` | No hardware on a PC | Notification with bot orb + orb window (`shell.go`) | grep `vibrate`, `edgeGlow` |
| D-PH | On-device phone features run *on* the PC (SMS, calls, contacts, Android notifications, alarms) | AM / AT | Not available on a PC | **Via paired phone** only (`phone_ask`, approval on the phone) | no (routed) |
| D-32 | Consumer-subscription sign-in for agents (BH-32) | BH | Provider ToS risk | Keys / Argus Cloud / ArgusRouter | no (skipped) |

## E. Top findings
1. **Desktop is closer to Bot HQ than mobile is.** It already has subagents with isolation (`internal/agents`), Ctrl+K search (`shell.js`), closed-app routines (`internal/sched`), local STT (`stt.go`), stdio MCP (`internal/connect/mcp.go`), screen reading (`internal/screen`) and a taint-aware guard (`tools/guard.go`, `permissions.go`). Most BH/AT rows here are S.
2. **The three real gaps are the computer, the terminal and the browser**: no VNC viewer, no PTY terminal, no CDP browser driver today. They are the L items (BH-50/52, AT-41/42/45/47, DX-01…04) and the biggest desktop wins.
3. **Persistent bots are the core new work**: desktop has only transient specialists. A Go `team` package with the mobile `team.db` schema, synced through the existing `internal/cloudsync` engine (AT-55), makes it the **same team** on both devices (BH-01, AT-11).
4. **D6 and D9 differ on desktop**: desktop keeps a model picker (Custom models / ArgusRouter) and already runs routines with the app closed. Both should be written into the merged `overhaul.md` decisions as desktop exceptions.
5. **The UI can be lifted, not rewritten.** Wails is a WebView, so A-team's `www/` JS/CSS (design language, cards, Compose graph) can be ported closely. AT-01 is "replace the bridge" only, and BH-ART still bans Bot HQ's avatar art.

## Counts
BH rows: 89 · AT rows: 72 · desktop-only additions: 15 · desktop do-not-port rows: 23.
