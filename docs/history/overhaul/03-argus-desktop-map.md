# 03 · Argus Desktop inventory, architecture & merge map

> Slice 3 of the desktop ARGUS overhaul (see `overhaul.md`). Author: Specialist 3 (Hark), 2026-11-12.
> Source read: `Blaze-dekstop@main` (Argus Desktop **0.20.0**, `VERSION`, `wails.json`; tree at `1c69a8c6`, code at `38a5161d`).
> The model for format and depth is argus-mobile's `docs/overhaul/03-argus-mobile-map.md`; the target is mobile's
> `docs/overhaul/05-agent-ecosystem.md` (Bot, team.db, BotEngine, Rows, Jobs) and the code that already landed on
> argus-mobile `main` under `app/src/main/java/com/blaze/assistant/team/` (`TeamSchema.kt` v2, `TeamJson.kt`, `Bot.kt`,
> `Rows.kt`, `Jobs.kt`, `JobQueue.kt`, `BotThreads.kt`, `TeamStore.kt`…).
> Status: **complete first pass** (sections a–f). Planning only: nothing was built, run or changed in code (owner rule:
> "just make the full plan, not code"; no build).

Paths below are relative to the repo root. Go module `github.com/lacksonkapapahue/argus-desktop`.
Size of the app: **710 files**; Go **~92k lines** (74 non-test root `*.go` in `package main`, 38 `internal/` packages,
122 `*_test.go`); frontend **55 JS files (~12.6k lines) + 30 CSS (~3k lines)** hand-written in `frontend/dist` (no
bundler, no `package.json`; `dist` *is* the source, README "Why frontend/dist is committed"); 16 jsdom suites in `ci/`;
40 bundled skills in `skills/`; a Cloudflare Worker (`cloud/`, blaze-auth) in TypeScript. **329 exported `(*App)` methods**
are Wails bindings (one bound struct, `Bind: []interface{}{app}` in `main.go`).

---

## (a) Feature inventory (AD-01 … AD-78)

### a.1 Shell, window, navigation, look
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-01 | Wails app shell | One 1180×780 window (min 760×520), frameless on Windows with custom title buttons, hidden-inset title bar on macOS, single-instance lock `com.argus.desktop` (2nd launch → `secondInstance`), file drop onto the window, `argus://` protocol (`wails.json` `protocols`), asset handler for `/media/*` and `/csvkit/chart/*` | `main.go`, `wails.json`, `app.go` (`startup`, `shutdown`, `routeURL` in `connectors.go`) |
| AD-02 | Top bar + tabs | Logo, **Home \| Chat \| Projects** tabs, Search (Ctrl K), ArgusRouter dot, private-chat ghost button, usage chip, update pill, avatar with plan pill and account menu | `frontend/dist/shell.js`, `shell.css`, `app.js` (`updPill`), `usage.js`, `account.js`, `docs/history/PROGRESS-shell-home.md` |
| AD-03 | `/views` picker | One picker for every page that left the sidebar: memory, jobs, schedule, accounts, doctor, settings, design, router, archive, learn, phone, skills, usage; `/command` shortcuts still work | `frontend/dist/views.js`, `view_app.go` |
| AD-04 | `open_view` tool | The agent switches the window into a view itself (Design without asking for visual work, others ask first); top bar shows `DESIGN · Exit` | `view_app.go`, `view_app_test.go` |
| AD-05 | Search (Ctrl K) | Chats, earlier chats, projects, views, commands; "Search the conversation" jumps to a message | `shell.js`, `onechat.js`, `onechat_app.go` (`SearchHistory`) |
| AD-06 | Home board | Greeting, quick-ask box, three starters, recent chats, cards: weather, news, prices, sports, GitHub, schedule, deadlines, pick-up; add cards in plain words; keyless sources (Open-Meteo, Google News RSS, CoinGecko, er-api, Yahoo chart, TheSportsDB, GitHub) | `internal/home/*` (`model.go`, `parsers.go`, `sources.go`, `store.go` → `~/.argus/desktop/home.json`), `home_app.go`, `home.js`, `home.css` |
| AD-07 | Onboarding (2 steps) | Sign in, optional folder; resumable | `onboarding.go`, `onboard.js` |
| AD-08 | Just-in-time permissions | Folder, risky command, notifications asked the first time a task needs them, one-line why, honest fallback on "no" | `permissions.go`, `perms.js` |
| AD-09 | Look: glass + ARGUS palette | Frosted glass, paper/cobalt light, cobalt-night dark, rounded everything (`ci/nosquare.test.js`), contrast guard (`ci/contrast.test.js`), motion with reduce-motion, edge particles while working, ARGUS emblem canvas | `style.css`, `glass.css`, `round.css`, `motion.css`, `polish.css`, `duo.js` (emblem), `edge.js`, `motion.js`, `theme.js`, `brand.js`, `brandname.js` |
| AD-10 | Brand in one place | `brand.NAME` in Go and `BrandName` in JS; kept wire names listed in `docs/RENAME-ARGUS.md` | `internal/brand/brand.go`, `frontend/dist/brandname.js` |
| AD-11 | Tray | Quick ask, Open Argus, status line, Lock Argus, Quit; light/dark/template icons | `tray.go`, `tray_darwin.go/.m`, `tray_linux.go`, `tray_windows.go`, `tray_other.go`, `build/tray/*` |
| AD-12 | Global hotkey + orb (quick ask) | Ctrl+Shift+Space / Option+Space opens a compact orb window; tiling Wayland (Hyprland/sway) handled | `hotkey.go`, `hotkey_mod_*.go`, `shell.go`, `tiling_linux.go` |
| AD-13 | Background mode + start at login | Close hides to tray; LaunchAgent / autostart .desktop / HKCU Run | `shell.go`, `autostart_{darwin,linux,windows}.go` |
| AD-14 | Native notifications | Probe once, cache method in `~/.argus/notify.json` (native via Wails or exec template), history, click opens the related chat | `internal/notify/*`, `notify_app.go`, `notify.js`, `jobnotify.go` |
| AD-15 | Self-update (signed) | Reads `blazeinchue.pages.dev/dl/desktop/latest/SHA256SUMS`, ed25519-verifies `SHA256SUMS.sig` (`updsig.TrustedKeys`), installs per platform, `/update` and `update_argus` tool, resumes agents after restart | `update.go`, `update_verify.go`, `update_{unix,windows}.go`, `selfupdate.go`, `selfupdate.js`, `internal/updsig`, `ci/sign`, `ci/verify` |
| AD-16 | Doctor | Health page (missing tools, notification method, tiling WM rule…) | `views.js` (`doctor`), `app.go` `State().Missing`, `InstallTool` |

### a.2 Chat and the agent
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-17 | One endless chat (one mind) | Chat tab = the one main conversation `main`; pages older turns as you scroll; earlier chats page in under "Earlier chat" dividers; `/clear` = fresh context (`ContextFrom`), nothing deleted | `onechat_app.go`, `internal/chatpage`, `onechat.js`, `mind_app.go`, `app.go` (`OpenMain`, `ClearContext`), chats in `~/.argus/desktop/chats/` |
| AD-18 | Agent loop (lead turn) | `App.run(ctx, session)`: system prompt (stable + live, `speed.go`), tools via `find_tools`, streaming, parallel read batches, intent guard (`tool_choice:"required"` for action asks), text-tool-call guard, empty-reply nudge, follow-up pills, keep-partial on stop | `app.go` (`run` ~350 lines, `systemStable`, `systemLive`, `replyExtras`), `speed.go`, `intent.go`, `textcalls_app.go`, `internal/llm/*` (`batch.go`, `textcalls.go`, `textguard.go`, `require.go`, `budget.go`) |
| AD-19 | Chats run on their own | Each chat has its own Mainline/turn runner; switch chats while a turn runs; live dot; notification when it lands elsewhere | `sessions.go`, `internal/agents/mainline.go` |
| AD-20 | Ack now, work in background (runs) | Action requests become gateway Cloud runs (`POST /v1/runs`), template "Got it…" ack in <1 s, `needs_device` tool calls answered here, exactly one final (Done ✓ only if a device tool really ran), pending runs resumed at start (`~/.argus/runs-pending.json`) | `runs_app.go`, `internal/bgrun/*` (`client.go`, `manager.go`, `follow.go`, `final.go`) |
| AD-21 | Working pill + delivery status | One plain-words pill under the reply; Sending / Sent / Read dots from run events (STEPS_DELIVERY_CONTRACT) | `internal/runevents/*`, `runEvents.js`, `pills.js`, `steps.js`, `progress.js` |
| AD-22 | Background agents | `dispatch_agent / message_agent / cancel_agent / list_agents`; cap 3 (max 6), queue, Waiting on approvals/questions, persisted to `~/.argus/desktop/agents/`, Resume/Discard after restart | `internal/agents/agents.go`, `bgagents.go`, `agents.js` |
| AD-23 | Specialists (lead + parallel workers) | `dispatch/check/message/cancel/apply_specialist`; modes build / direct / plan (never above the lead); each build specialist in its own **git worktree or folder copy** (`~/.argus/desktop/worktrees`), lead reviews diff then applies/discards | `internal/agents/specialists.go`, `isolate.go`, `tools.go`, `specialists.js`, `docs/plans/plan-v0.6.0.md` |
| AD-24 | Composer | Pill composer, + menu (Image, File, Folder, Voice, @ File, Plan, Autopilot, Model, Views, Commands), rotating local hints, drag/drop/paste attachments, slash commands | `composer.js`, `composer.css`, `attach.go`, `internal/llm/attach.go` |
| AD-25 | Modes & approvals | Work mode **Plan / Build**; approval mode **Auto / Autopilot** (step/time budget, daily spend cap, auto "decide yourself"); confirm cards answer `once / always / no`; hard blocklist in every mode | `modes.go`, `internal/tools/guard.go`, `guard_net.go`, `riskrules.go`, `app.go` (`gate`, `confirm`, `AnswerChoice`) |
| AD-26 | Messaging bubbles & rich replies | Grouped bubbles, Copy · Quote · Retry, follow-up pills, step-flow lists, picture decks, mermaid, Details fold for long replies, jump-to-newest | `bubbles.js`, `chat.css`, `md.js`, `stream.js`, `cards_test.go`, `reply_images_css_test.go` |
| AD-27 | "What happened" trace | Per reply: turn id (`X-Blaze-Turn`), TTFT, steps, tools and timings, gateway headers, p50/p95; providers scrubbed | `trace_app.go`, `whathappened.js`, `trace_scrub_test.go` |
| AD-28 | Privacy of the engine | Providers/models never named in chrome (only with `ARGUS_DEV=1`) | `internal/privacy`, `owner_guard_test.go` |
| AD-29 | Private chat | Ghost chat never written anywhere; memory/skill tools refused; no specialists | `private_app.go`, `private.js`, `private_test.go` |
| AD-30 | Chat titles | Auto titles from the dominant theme, cheap model, never blocks | `titles.go` |
| AD-31 | Personality + shared persona | Persona from `blazeinchue.pages.dev/persona.json` as first system message (bundled 1.0.2 fallback); personality presets/custom | `internal/persona` (`v1.json`), `app.go` (`personality`, `SetPersonality`) |
| AD-32 | Self-knowledge | ABOUT YOU block every turn + `about_argus` tool (apps, version, account, Link, router, views, `~/.argus` layout, PC) | `internal/selfknow`, `selfknow_app.go` |
| AD-33 | Tool registry & routing | ~49 core tools `register()`ed in `internal/tools` (files, shell, `run_code`, git, web_search, fetch_page, http, download, install, jobs, schedule, memory, skills, notify, screen, flashcards, `phone_ask`, csv, media, artifacts…), `find_tools` with an FTS index (`argus.db` `tools`), per-chat `active_tools`, strict-schema test; plus agent/specialist tools, ~35 connector tools and MCP tools | `internal/tools/*` (`tools.go`, `select.go`, `ext.go`, `parallel.go`), `tool_routing_test.go`, `tool_schema_test.go` |
| AD-34 | Parallel tool calls | Consecutive read-only calls run up to 6 at once, results in model order, per-call 2 min limit, panic isolation | `internal/llm/batch.go`, `internal/tools/parallel.go` |
| AD-35 | Stop is instant | Kills the process group / `taskkill /T` | `internal/tools/kill_{unix,windows}.go` |

### a.3 Models and gateways
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-36 | Argus Cloud (default) | Every call via `https://ai.blaze-app.workers.dev/v1`, model `blaze-auto` + task hint (vision/long/agent/code/quick/chat), `X-Blaze-Turn`/`X-Blaze-Prefer` route pinning, prewarm `/v1/warm`, HTTP/2, think budget, empty-reply policy | `internal/cloudai/*` (`client.go`, `cloud.go`, `route.go`, `turn.go`, `think.go`, `prewarm.go`, `settings.go`), `cloudmodels_app.go`, `cloudmodels.js` |
| AD-37 | Custom models | Own providers & keys, pin a model for chat/code/vision, Cloud as backup; Ollama/custom loopback servers | `models.go`, `internal/llm/router.go`, `catalog.go`, `quota.go`, `internal/config` |
| AD-38 | ArgusRouter | Local OpenAI-compatible gateway `127.0.0.1:20128` (OmniRoute port): `auto/*` presets, combos, LKGP, chaos, Anthropic/Gemini translation, dashboard | `internal/router/*` (+ `web/`), `router_app.go`, `router.js`, `THIRD_PARTY_NOTICES.md` |
| AD-39 | Usage meter + own daily cap | Messages/tokens left from gateway headers and `GET /v1/usage`; amber/red; user cap stops before going over | `usage_app.go`, `internal/cloudai/usage.go`, `usage.js` |
| AD-40 | Plan badge | `GET /v1/billing/me` → Insight/Oracle/Panoptes pill | `internal/cloudai/plan.go`, `account.js` |
| AD-41 | Weather from one source | `get_weather` via gateway `/v1/weather`, same reading as the Home card | `weather_app.go`, `internal/cloudai/weather.go` |
| AD-42 | Private vision | Images OCR'd locally (Windows.Media.Ocr / Vision / Tesseract); cloud gets text only | `internal/llm/private.go`, `internal/ocr/*`, `vision_app.go` |

### a.4 Memory and long context
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-43 | One mind store | `~/.argus/desktop/mind.db`: `journal` (+FTS5) of every turn, `memories(kind, subject, text, related, source_turn, mirror)` (+FTS5), kinds profile/preference/person/project/decision/fact; pinned core + subject index in the prompt; `memory_search/save/update`; save-as-you-go + idle review on `auto/best-free` | `internal/mind/*`, `mind_app.go`, `docs/plans/plan-one-mind.md` |
| AD-44 | CLI-shared store | `~/.argus/argus.db` (modernc SQLite, pure Go): `memories` (+FTS5), `skills`, `tools`, `active_tools`, `meta`; refuses newer schema; one mind mirrors into it (`mirror` column) | `internal/store/*` |
| AD-45 | Long chat engine | `longchat.db`: `chat_fts`, rolling state note, project brief (`update_brief`), artifacts >4k chars to `~/.argus/artifacts` (`read_artifact`), `search_chat` / `read_turn`, token meter | `internal/longchat/*`, `longchat_app.go` |
| AD-46 | Topic-aware memory | Per-topic state notes; only the active topic in the prompt; important lines carried over; topic chip | `internal/topics/*`, `topics_app.go`, `topics.js`, `docs/history/PROGRESS-topic-memory.md` |
| AD-47 | Learning | Rules for silent saves, end-of-turn reflection gate, fact filter, skill auto-save (`write_skill`) | `internal/learn`, `learn_app.go` |
| AD-48 | Memory graph | Memories, skills and projects as a graph; local links, optional AI sort | `memgraph.go`, `memory.js`, `memory.css` |
| AD-49 | Archive | Pre-one-mind chats read-only | `mind.js`, `app.go` (`ArchivedConversations`) |

### a.5 Skills, projects, work tools
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-50 | Skill library | 40 bundled `skills/<name>/SKILL.md` (+assets), seeded into `~/.argus/skills` (version-aware, never overwrites edits), `load_skill/use_skill/write_skill`, skills combine, synced via blaze-auth `/v1/skills` (encrypted blob) | `skills/*`, `skills/index.json`, `internal/skillpack`, `internal/tools/skills.go`, `learn_app.go`, `cloud/src/skills.ts` |
| AD-51 | Projects | A folder with its own chats, instructions and pinned brief; Working chip | `projects.go` (`~/.argus/desktop/projects.json`), `frontend` projects view |
| AD-52 | Shell & background jobs | `run_shell`, `run_code`, `git`, `install_tool`, background `Jobs` with `job_log/job_input/job_stop` (Jobs view) | `internal/tools/shell.go`, `more.go`, `app.go` (`Jobs`, `JobLog`, `JobStop`) |
| AD-53 | OS-scheduled jobs | `schedule` tool → Task Scheduler / crontab entry `argus run-job <name>`; runs unattended (approvals declined), logs `~/.argus/logs`, `once` reminders, job notification | `internal/sched`, `main.go` (`runJob`), `jobnotify.go`, Schedule view |
| AD-54 | Proactive watcher | Every ~10 min while present, reads cached screen text, one strict model question, backs off when ignored, quiet hours, hourly cap | `watch.go`, `watch_test.go` |
| AD-55 | Screen vision | `read_screen` (UIA / AX / AT-SPI tree in a crash-isolated `__screen` helper) and `see_screen` (downscaled shot), cache + warm loop | `internal/screen/*`, `vision_app.go` |
| AD-56 | Voice input | Local whisper.cpp (downloaded once), push-to-talk in the composer | `stt.go`, `stt_{unix,windows}.go` |
| AD-57 | Design studio | Live preview at widths, write-back edits, Directions as live branches (uses specialists), brand kit, taste memory, critic, visual history, phone preview (QR), comments, ship to Cloudflare/GitHub Pages | `design.go`, `studio_app.go` (1,309 lines), `design_studio.go`, `internal/studio/*`, `studio.js`, `dstudio.js`, `colorwheel.js` |
| AD-58 | Artboards + 3D mockups | Fixed-size scratch designs, PNG/PDF export; Three.js mockups with pickable parts written back | `artboard_app.go`, `internal/studio/artboard.go`, `parts.go`, `artboard.js`, `skills/three-d-design` |
| AD-59 | Music & Video | Library, player, queue, EQ, lyrics, mixes, Wrapped, Store (YouTube/Jamendo/Archive), downloads, subtitles, resume; `music_play/music_ops/video_ops/media_download` tools | `internal/media/*`, `media_app.go`, `music.js`, `video.js`, `media-*.js`, `docs/history/PROGRESS-media.md` |
| AD-60 | Post kit | Photo/idea → `argus.postkit/1` kit (hook, 3 hashtags, alt, captions per platform, crops); never posts | `internal/postkit`, `postkit_app.go`, `postkit.js` |
| AD-61 | CSV reports | Clean, summarise by group, chart, PDF/Markdown; model fills the summary only | `internal/csvkit`, `csv_app.go`, `csvkit.js` |
| AD-62 | Writing tools | Select → Rewrite / Translate, Accept/Undo/Reject, placeholder-safe | `internal/writing`, `writing_app.go`, `writing.js` |
| AD-63 | Student pack | Learn view (SM-2 flashcards `~/.argus/flashcards.json`), low-data mode, Classroom tools, 6 student skills | `student_app.go`, `learn.js`, `internal/flashcards`, `internal/connect/classroom.go` |
| AD-64 | Marketer pack | 6 seller skills (content-calendar, product-listing, ad-lab, research-brief, whatsapp-replies, weekly-digest) | `skills/*`, `docs/plans/plan-marketer-pack.md` |

### a.6 Accounts, connectors, sync, phone
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-65 | Argus account | Email/password, Google/GitHub one-click (loopback PKCE via blaze-auth), 2FA, device flow, avatar, delete; session in OS keychain | `account.go`, `internal/cloud`, `account.js`, `accounts.js`, `cloud/src/*`, `docs/SECURITY-auth.md` |
| AD-66 | Biometric unlock | Windows Hello (WinRT, key-bound) / Touch ID (presence-only unsigned), lock screen, crash tripwire | `internal/biolock/*`, `biolock_app.go`, `docs/history/HANDOFF-argus-desktop.md` |
| AD-67 | Connectors | Google (Gmail, Calendar, Drive, Contacts, Classroom), GitHub, Spotify, Notion, Slack: tokens **on this PC** in the keychain; per-tool approval; read-only mode | `internal/connect/*` (`catalog.go`, `apps.go`, `google.go`, `oauth.go`, `broker.go`, `readonly.go`, `store.go`), `connectors.go`, `connectors.js` |
| AD-68 | MCP client | Streamable HTTP, legacy SSE **and stdio**; shared `~/.argus/mcp.json`; per-tool Ask/Always/Off | `internal/connect/mcp.go`, `mcpconfig.go`, `manager.go` |
| AD-69 | Key store + key sync | Keychain service `argus-cli` shared with CLI, `keys.json` fallback, merge with account copy (`/v1/keys`) | `internal/keystore`, `keysync.go` |
| AD-70 | Cloud sync (E2E) | Opt-in passphrase; PBKDF2 600k + AES-256-GCM, AAD `blaze-sync-v1|kind|id`; kinds `chat`, `msg`, `react`, `memory` (desktop ignores `settings`, `design`); golden vectors shared with mobile | `internal/cloudsync/*` (`testdata/mobile_vectors.json`), `cloudsync_app.go`, `cloudsync.js` |
| AD-71 | Argus Link (phone pairing) | HTTPS :7377, pinned self-signed cert, QR with one-time code (5 min); phone→PC `POST /v1/task` (own conversation per phone, approvals on phone), PC→phone `phone_ask` via `/v1/inbox` long-poll; Wi-Fi or Tailscale; sends always need a yes on both sides; link `blaze://pair` | `pair.go` (834 lines), `internal/tools/phone.go`, `link.js`, `docs/plans/plan-argus-link.md` |
| AD-72 | Config & prefs | `~/.argus/config.json` (CLI-shared, unknown fields kept), `desktop.json` prefs, `ARGUS_HOME` | `internal/config`, `app.go` (`Prefs`, `savePrefs`) |

### a.7 Repo components outside the app
| # | Feature | What it does | Where |
|---|---|---|---|
| AD-73 | blaze-auth Worker | Accounts, OAuth broker, 2FA, device flow, `/v1/keys`, `/v1/skills`, avatar, comments; KV only; tests v090–v095 | `cloud/` (`src/index.ts`, `wrangler.toml`, `test/*`) |
| AD-74 | Packaging | NSIS/portable (Windows), universal .dmg, .deb, tar.gz, Arch `PKGBUILD`, `argus.desktop`, hicolor icons, icon generator | `packaging/*`, `build/*`, `build/icon/main.go` |
| AD-75 | CI | GitLab: security scans only (Secret Detection, SAST, osv-scanner, govulncheck); GitHub mirror `build.yml` (windows/macos/linux/arch/release/shots) and `pr-shots.yml` | `.gitlab-ci.yml`, `.github/workflows/*`, `ci/*.test.js`, `ci/shots.py`, `ci/design_shots.py`, `ci/media_shots.py`, `ci/mock.js` |
| AD-76 | Docs & plans | 27 plan docs, STATUS, security, rename list, backlog | `docs/plans/*`, `docs/*.md`, `notes/backlog-quality.md` |
| AD-77 | Handoff/progress | 0.20.0 handoff (untested Hello/Touch ID, kept Blaze names), v0.19 workstream logs | `docs/history/HANDOFF-argus-desktop.md`, `PROGRESS-{cloud,media,shell-home,topic-memory}.md`, `CHANGELOG.md` (v0.2.0 → v0.20.0) |
| AD-78 | Command-line modes | `argus run-job <name>`, `argus __screen`, flags `--background`, `--orb`, `--relaunch` | `main.go`, `app.go` (`parseFlags`) |

**Count: 78 features (AD-01 … AD-78).**

---

## (b) Architecture

```
┌──────────── Wails v2 window (WebKit/WebView2), frontend/dist vanilla JS, 55 <script>s, globals ─────────────┐
│ shell.js: Home │ Chat │ Projects · /views (13 pages) · Ctrl K · orb · Design/Studio · Music/Video · Settings │
└───────────────┬───────────────────────────────── window.go.main.App.* (329 bound methods) + EventsEmit ─────┘
                │
       ┌────────▼─────────┐  one bound struct  App{cfg, prefs, env, live map[conv]*session, agents, conn, cloud,
       │ package main     │                     router, pair, pending confirm chans, questions}
       │ app.go  run()    │── prompt: persona.json → systemStable (rules, ABOUT YOU, personality, project, PC, accounts,
       │ sessions.go      │           skills, learning, delegation) → systemLive (folder, memory core, clock) → MORE TOOLS
       │ (Mainline/chat)  │           → long-chat summary / topic note
       └─┬──────┬──────┬──┘
         │      │      └── runs_app.go / internal/bgrun ── POST /v1/runs (gateway) ── needs_device → local tools
         │      └── internal/agents: background agents + specialists (cap 3/6, worktrees, persisted JSON)
         ▼
  internal/tools (Env: Root, Shell, Jobs, Confirm=gate, Approve, Phone=pair.askPhone, Status)
    files · shell · git · web · jobs · sched · memory · skills · screen · notify · media · csv · phone_ask · connectors · MCP
         │
  internal/llm.CompleteWith ─┬─ cloudai (ai.blaze-app.workers.dev, blaze-auto + task hint)   [default]
                             ├─ llm router (user providers, key ring, cool-downs)              [Custom]
                             └─ ArgusRouter 127.0.0.1:20128 (OmniRoute port)                  [Custom / idle review]
  Stores (~/.argus): argus.db (CLI-shared) · desktop/mind.db · desktop/longchat.db · desktop/chats/*.json ·
                     desktop/agents/*.json · runs-pending.json · schedule.json · keychain (keys, session, connector tokens)
  Outbound: blaze-auth (accounts, OAuth broker, /v1/keys, /v1/skills) · gateway (/v1/runs, /v1/sync/*, /v1/usage,
            /v1/weather, /v1/billing/me) · persona.json + updates from blazeinchue.pages.dev
  Inbound:  Argus Link :7377 (phone) · ArgusRouter :20128 (local OpenAI clients) · design preview server (random port)
```

### b.1 Wails bindings
- One struct, `App` (`app.go:81`), bound in `main.go`. Methods are grouped by file: `media_app.go` 47, `app.go` 35,
  `studio_app.go` 28, `models.go` 21, `shell.go` 15, `connectors.go` 15, `account.go` 12… Events go out with
  `runtime.EventsEmit` (`status`, `chat:*`, `agent:*`, `media:*`, `trace`, run events). The frontend calls
  `API().X()`; `ci/mock.js` mirrors the surface for jsdom tests and shots.
- `startup` order (`app.go:129`): config → sysinfo → prefs → preview → studio → pair hub → env → connectors → cloud
  account → cloud models → bg runs → composer → agents → shell/tray → notify → ArgusRouter → learning (skill seed) →
  mind → tool index. `waitReady` guards early UI calls.

### b.2 Agent loop and concurrency
- A **session** per conversation (`sessions.go`), each with its own Mainline (`internal/agents/mainline.go`); turns in
  different chats run concurrently; Stop/new message affect only the chat on screen.
- `App.run` builds history (topic note / rolling summary / ladder), calls `llm.CompleteWith` with tools picked by
  `tools.Select` (core + `find_tools` + intent activation, e.g. CSV), runs tool batches (`llm/batch.go`), checks
  intent/proof (`intent.go`), journals into mind.db, then learning and titles run after the turn.
- **Background agents and specialists** (`internal/agents`): host-agnostic `Runtime{Complete, Tools, Known, Exec,
  System, Describe, MaxSteps, Guard, Parallel}`; `Agent{Handle, Task, Scope, Conv, Folder, Status, Steps, History,
  Kind, Mode, Workdir, Iso, Review, Changes}`; statuses queued/running/waiting/done/failed/cancelled/interrupted;
  results go back into the dispatching chat and wake its lead. Each agent gets its own `tools.Env` (`App.envs`).
- **Cloud runs** (`internal/bgrun`): ack now, gateway keeps the loop, desktop answers `needs_device` calls and
  posts `tool_results`; one final.

### b.3 Stores (all local, all under `~/.argus`)
| Store | Owner | Shared with |
|---|---|---|
| `argus.db` (memories, skills, tools, active_tools, meta) | `internal/store` | Argus CLI (refuses newer schema → no new tables here) |
| `desktop/mind.db` (journal, memories kind/subject) | `internal/mind` | schema documented for Android (`plan-one-mind.md`) |
| `desktop/longchat.db` (chat_fts, chat_state, project_brief, chat_topics) | `internal/longchat` | desktop only |
| `desktop/chats/*.json`, `projects.json`, `agents/*.json`, `home.json`, `router.json`, `cloudsync.json`, `biolock.json`, `usage.json`, `taste.json` | root files | desktop only |
| `config.json`, `mcp.json`, `skills/`, `keys.json`/keychain `argus-cli`, `flashcards.json`, `schedule.json`, `logs/` | `internal/config`, `connect`, `skillpack`, `keystore`, `sched` | CLI (note: CLI still uses `~/.blaze`, HANDOFF "still open") |
| `media/`, `designs/`, `artifacts/`, `whisper/`, `pair/`, `cloudsync/` | per package | desktop only |

### b.4 Cloud / gateway calls
- **blaze-auth** `https://blaze-auth.blaze-app.workers.dev` (source in `cloud/`): `/v1/auth/*`, `/oauth/redeem`,
  `/v1/me`, `/v1/keys`, `/v1/skills`, `/v1/me/avatar*`, `/v1/account/delete`, `/v1/providers`, `/v1/comments/*`.
- **AI gateway** `https://ai.blaze-app.workers.dev/v1`: `/chat/completions`, `/runs` (+`/{id}`, `/tool_results`),
  `/warm`, `/usage`, `/weather`, `/billing/me`, `/models`. Wire names stay `blaze-auto`, `X-Blaze-*`, `blaze_*`.
- **Sync** `https://blaze-gateway.blaze-app.workers.dev` `/v1/sync/{meta,push,pull}` (`internal/cloudsync/client.go`).
- **Site** `https://blazeinchue.pages.dev`: persona.json, postkit schema, updates.
- Not called today: argus-connect, argus-agents-api, Orgo/Codespaces, Hermes.

### b.5 Pairing with the phone (Argus Link)
PC server :7377 (only when a phone is paired), QR = addresses + cert SHA-256 + one-time code; phone gets a long-lived
token in `~/.argus/pair`. Phone→PC tasks run as a desktop turn in a per-phone conversation; approvals are relayed to
the phone (`POST /v1/confirm`). PC→phone `phone_ask` waits on the phone's inbox reply; any send in the user's name asks
here (`Env.Approve`, even in Autopilot) **and** on the phone. Protocol = Android `link/DesktopLink.kt`.

### b.6 Safety today
`gate` (modes.go) + `guard.go` blocklist/risky + `riskrules.go` + per-connector-tool modes + MCP Ask/Always/Off +
Plan-mode tool filter + Autopilot budgets + daily spend cap + `phone_ask` send rule + biolock for account deletion.
It is pattern matching on command text, not a sandbox (`guard.go` header). No audit log, no per-actor policy.

---

## (c) Merge map: A-team + Bot HQ team-of-bots → Argus Desktop

**Ground rule.** Desktop follows mobile's 05 model and mobile's decisions D1–D12 (argus-mobile `overhaul.md`) unless a
desktop reason is written down. A bot is data (`Bot` record in **team.db**), every bot runs on the same runtime
(`BotEngine`), every chat is **Rows**, every delegated piece of work is a **Job**. Desktop is a Go port of the
mobile `team/` package with the **same schema and JSON**, so phone and PC show the same team.

Legend — **Keep** unchanged · **Wrap** existing code becomes an implementation behind a new interface · **Extend** grow
it · **Replace** superseded (kept only as a compatibility path) · **New** new package/module.

### c.1 Subsystem table

| # | Desktop subsystem today | Role in the team-of-bots model | Kind | New home / notes |
|---|---|---|---|---|
| 1 | Main chat `App.run` + `sessions.go` Mainline (AD-17/18/19) | **ARGUS = Manager bot** (fixed id `manager`, kind MANAGER); its thread is the one main conversation read as Rows (mobile P1-TM-02 "ArgusBridge": no data move) | Wrap | `internal/team/engine/local.go` `LocalEngine` drives a session; other bots get sessions with conv id `team-<bot>-g<generation>` (mobile `BotThreads.TEAM_CHAT_PREFIX`). `App.run` stays the loop; only a hook seam is added |
| 2 | Per-chat concurrency (`live map[conv]*session`) | Every bot thread can run at once | Keep | Bot threads are sessions; a global bot-job cap reuses `agents.Manager.Cap()` |
| 3 | Background agents `internal/agents` (AD-22) | **Job runner**: a running Job = an agent entry for that bot; SUBAGENT kind = hidden child agent | Wrap | `internal/team/jobs.go` (durable `jobs`, `job_steps` in team.db) executes on `agents.Manager`; `Agent.Conv` = bot thread; agent JSON in `desktop/agents/` stays as run state only |
| 4 | Specialists + worktree isolation (AD-23) | **WORKER templates** (`worker-<id>` reserved, mobile `BotRules.workerId`); worktree/copy = the "computer" for code workers | Keep + Extend | Same 5 tools stay; Manager's `delegate` maps to them. Desktop-only strength to keep: isolated git worktree + review/apply. Mobile's 10 named specialists become the shared template catalog (desktop has free-named specialists today) |
| 5 | Cloud runs `internal/bgrun` (AD-20) | `CLOUD_RUN` engine (long jobs that survive window close) | Wrap | `internal/team/engine/cloudrun.go`; `needs_device` answered by the bot's own `tools.Env` |
| 6 | Model layer: cloudai, Custom models, ArgusRouter (AD-36–38) | `ModelPolicy` per bot (lane, tier, effort, zeroRetention) → cloudai task hint | Keep, conflict | D6 says no model-id picker; desktop has a picker, Custom providers and ArgusRouter. Proposal: per-bot UI shows Depth only; Custom/ArgusRouter stay under Settings › Advanced as a desktop power-user reason (they also feed Cursor/Claude Code). Owner call (Q1) |
| 7 | Tool registry `internal/tools` + `find_tools` (AD-33) | **One ToolRegistry with groups** + `actionClass`, `claims`, `runsOn` (05 §6.1) | Extend | Add metadata to `def` (group, action class, read-only already exists via `Parallel`); bot exposure = `toolGroups ∩ permissions`, ≤64 in prompt; `active_tools` per conv already fits per-bot threads |
| 8 | Modes, gate, guard, riskrules, confirm cards (AD-25) | **`Policy.decide(bot, call, ctx)`** + `approvals`, `policies`, `spend_ledger`, `audit_log` (hash chain) | Wrap → Replace UI | `internal/policy/` calls guard/riskrules unchanged; Plan/Build/Auto/Autopilot map to Autonomy ASSIST/ACT/AUTOPILOT + Plan as a per-turn filter; `AnswerChoice once/always/no` = Bot HQ Allow/Always/Don't (already the same three) |
| 9 | One mind `mind.db` + `argus.db` (AD-43/44) | Memory service; **scopes** user:core / user:kind / team / domain / bot:id | Extend | `mem_scope` side table goes in **mind.db** (argus.db is CLI-locked); key it by the sync id `MemoryID(text)` as well as local rowid (see e.4) |
| 10 | Long chat + topics (AD-45/46) | Per-bot thread context (session tier) | Keep | Each bot conv gets its own chat_state/topics row automatically (keyed by chat id) |
| 11 | Learning + idle review (AD-47) | Memory **proposals** by bots, Manager arbitrates | Extend | `memory_propose` in the memory group; idle review stays on ArgusRouter `auto/best-free` |
| 12 | Persona + personality (AD-31) | Manager's locked core soul; other bots: SOUL.md layered after persona.json | Extend | `~/.argus/bots/<id>/SOUL.md`, versions in `bot_soul_versions`; persona stays first system message (prompt cache) |
| 13 | Skills `skillpack` + `/v1/skills` (AD-50) | `Bot.skills` refs | Keep, conflict | Same SKILL.md format; sync backend conflict blaze-auth `/v1/skills` vs argus-connect `/v1/me/skills` (mobile c.3 #2). Desktop has 40, mobile 57: one catalog (Q4) |
| 14 | Connectors (AD-67) | `BotAppGrant` per bot, per-tool rule | Keep + Extend, conflict | D5 says third-party apps via argus-connect. Desktop already holds tokens locally via blaze-auth broker. Proposal: keep local connectors (desktop reason: no server holds tokens, already shipped, security doc), add `internal/argusconnect` client for apps only argus-connect has (Q2) |
| 15 | MCP client incl. stdio (AD-68) | MCP servers granted per bot; MCP output = untrusted (taint) | Keep | Desktop can run stdio servers natively, so it is the natural host for Node/Python MCP servers the phone uses (via Link) |
| 16 | — (none) | **ARGUS as MCP server** (05 §6.3) | New | `internal/mcpserve/` on loopback, per-bot tokens, approvals in the call. Desktop serves directly; phone reaches it over Link instead of a gateway relay |
| 17 | OS scheduler `internal/sched` + `run-job` (AD-53) | **Routines** (CRON kind) per bot, `runs_in` = `pc` | Extend | `routines` table is the source; sched entries become a projection that run `argus run-job routine:<id>`; unattended runs keep "declined, nobody to ask" → they post approvals to team.db instead. Gives D9 (routines while the phone is off) a home on the PC |
| 18 | Proactive watcher `watch.go` (AD-54) | A **signal source** for the arbiter (05 §8.2) | Wrap | Output goes to `suggestions` (bot = Manager), shown under the 3/day cap and quiet hours from `proactivity` |
| 19 | Home board (AD-06) | Life / Today page; suggestions and need-you banner | Extend | Keep cards; add "What needs you" (approvals/questions) and running jobs (mobile shell: Team · Life · Chat · Desk) |
| 20 | Notifications + tray + orb (AD-11/12/14) | Per-bot notifications (avatar, name), tray lists running jobs + "Pause all", orb sends to Manager | Extend | One notification per final (bgrun rule) kept per bot |
| 21 | Screen vision, OCR (AD-42/55) | `PC` computer capability (read the user's screen) | Keep | Locked by a `screen` claim so two bots never read/drive at once |
| 22 | Shell, Jobs, files (AD-52) | Per-bot workspace: `~/.argus/bots/<id>/home` + own `tools.Env` + own job list | Extend | Desktop equivalent of mobile's "one rootfs, many homes"; no container. Non-Manager bots default to their home folder, the user's folder only by grant |
| 23 | — (none) | **Computers**: watch/take-over desks (Codespaces default, self-hosted Docker desk, Orgo optional; D8) | New | `internal/computer/` (providers, lease, idle stop, noVNC viewer in the webview). D8's "self-hosted desk on your PC (Desktop link)" lands here: Docker image on the PC, screens offered to phone bots through Link |
| 24 | Argus Link (AD-71) | Phone ↔ PC bridge for the team: phone bots use the PC as a computer; PC bots use the phone (`phone_ask` = PHONE computer); approvals answered on either device | Extend | Keep protocol; add team endpoints only if argus-agents-api v2 can't carry it (approvals/events go through agents-api; execution through Link) |
| 25 | Cloud sync (AD-70) | E2E sync of memory, souls, bot MEMORY.md; team chats | Extend | New kinds needed on all clients (Q5); desktop must hide `team-*` chats that mobile already syncs as ordinary chats |
| 26 | — (none) | **Team sync**: argus-agents-api v2 (roster, jobs, routines, approvals, events; D1 tables, bz_ auth, delta by rev, HLC `u`) | New | `internal/agentsapi/` client; no memory or bodies (05 §6.4) |
| 27 | Account, keystore, biolock (AD-65/66/69) | Same account for all bots; biolock confirms SPEND/DELETE/CREDENTIAL approvals marked on-device-only | Keep + Extend | `approvals.on_device_only` → biolock prompt on the PC |
| 28 | Self-knowledge (AD-32) | ABOUT YOU lists the team (roster, who does what) | Extend | `selfknow.Facts` gains Team |
| 29 | Privacy scrub (AD-28) | Engine pill shows *where* a bot thinks, never model names | Keep | Matches mobile P1-SH-03 |
| 30 | Runevents/pills/trace (AD-21/27) | Row kinds `tool-call`, `event`, activity line ("Worked for 2m · 7 steps") | Wrap | `internal/team/rows.go` writes rows from the same events; trace stays per reply |
| 31 | Frontend shell (AD-02/03/05) | Large-screen layout: bot sidebar (threads), Team · Life · Chat · Desk, command palette, shortcuts | Replace (layout) / Keep (views) | Slice 4 owns the look. New modules `team-*.js` (name clash with `agents.js`, `specialists.js`) |
| 32 | Design studio, artboards, media, postkit, csv, writing, learn (AD-57–63) | Tool groups `design`, `media`, `creator`, `data`, `study` granted to domain bots (Creative, Learning, Work…) | Keep | No change to the features; their tools get group/action-class metadata |
| 33 | Projects (AD-51) | Desk › Projects; a project can be assigned to a bot (its working folder + brief) | Keep + Extend | Optional `bot_id` on a project lives in team.db, not `projects.json` (Q6) |
| 34 | Voice input whisper.cpp (AD-56) | Dictation for any bot thread; later voice calls with a bot | Keep | Voice agent/TTS per E8 of 05; desktop STT stays local |
| 35 | Artifacts, designs, downloads, csv outputs | **Library** per bot | New (thin) | View over `~/.argus/bots/<id>/files` + `artifacts/` + `designs/` + media downloads |
| 36 | — (none) | **TeamBus**: `send_to_bot`, rooms (≤3 answer, `stay_silent`), subagents ≤4, hop cap 3 | New | `internal/teambus/`; rows into both threads; `bot_threads` table |
| 37 | — (none) | Compose graph (who reports to whom, live jobs) | New | `team-graph.js` reusing `memory.js` graph drawing (idle stop) |
| 38 | — (none) | Hermes engine (D7 defer to 1.1) | New, later | `internal/team/engine/hermes.go`; desktop can run Hermes locally, which mobile can't |
| 39 | Update, packaging, CI (AD-15/74/75) | Unchanged | Keep | New packages must stay pure Go (modernc SQLite) so cross-builds keep working |

**Count: 39 merge-map rows.**

### c.2 Overlaps resolved (one line each)
- **Manager vs main chat** → ARGUS main thread is the Manager; no second "Manager" persona (mobile D3).
- **Background agents vs jobs** → jobs are durable records in team.db; `internal/agents` is how they run.
- **Specialists vs bots** → specialists are WORKER templates; persistent bots are DOMAIN/CUSTOM.
- **Desktop modes vs autonomy** → Plan stays a per-turn filter; Auto/Autopilot become per-bot autonomy; the composer's Autopilot applies to the thread on screen.
- **sched jobs vs routines** → routines are the record, OS scheduler is the runner.
- **watch.go vs proactivity** → one arbiter, one cap.
- **Two memory DBs** → mind.db is the team memory; argus.db mirror stays for the CLI only.
- **Link vs agents-api** → agents-api for state (roster, jobs, approvals, events), Link for doing work on the other device.
- **Local connectors vs argus-connect** → both, by app (Q2).

### c.3 Where the new Go packages and frontend modules go
```
(repo root, package main)       thin binding files only:
  team_app.go        roster, bot CRUD, threads (rows paging), soul read/write — bound as a SECOND struct `*TeamAPI`
  jobs_app.go        board, job sheet, retry/cancel;  approvals_app.go  inbox, decide;  computer_app.go  desks, viewer
internal/
  team/              schema.go (port of TeamSchema MIGRATIONS v1+v2, same DDL), models.go, json.go (TeamJson field
                     names and forgiving decode), store.go (ensure/seed Manager+Tempo+Inbox, BotRules), rows.go,
                     threads.go, jobs.go + jobqueue.go (runaway guard, 1/5/15 min backoff as mobile P1-TM-05), routines.go
  team/engine/       engine.go (BotEngine: Turn, Cancel, Steer, Capabilities), local.go (session), cloudrun.go (bgrun), hermes.go (later)
  policy/            decide.go (wraps modes.go rules, guard, riskrules, connector/MCP modes), audit.go (hash chain), spend.go
  teambus/           send_to_bot, rooms, subagents, hop/budget control
  memscope/          scope table in mind.db, SOUL.md / MEMORY.md / USER.md projections and edit parsing
  computer/          provider interface, codespaces, docker desk, orgo, lease + idle stop, VNC relay (loopback)
  agentsapi/         argus-agents-api v2 delta sync client
  argusconnect/      catalog + execute client (if Q2 says yes)
  mcpserve/          ARGUS as MCP server on loopback, per-bot tokens
~/.argus/team.db     (top level, not desktop/, so a future CLI can read it)   ~/.argus/bots/<id>/{SOUL.md,MEMORY.md,home/,files/}
frontend/dist/
  team-shell.js/.css (bot sidebar + tabs), team-thread.js (rows renderer, cards), team-jobs.js (board), team-graph.js,
  team-soul.js (soul/memory editor), team-approvals.js (inbox), team-computer.js (viewer), palette.js (command palette),
  team-rooms.js;  tests ci/team-*.test.js + ci/mock.js entries;  shots via ci/shots.py
```
Rule kept from mobile d.2: the loop file (`app.go`) does not grow; everything new calls in through one hook seam.

---

## (d) Desktop ↔ mobile parity points (data that must match)

| # | Point | Mobile (source of truth today) | Desktop today | Must do |
|---|---|---|---|---|
| P1 | team.db schema | `team/TeamSchema.kt` v2 (v1 = 05 §9.2 DDL, v2 indexes), `user_version`, add-only steps | none | Port the same step list; a golden test reads one shared SQL fixture so the two can't drift |
| P2 | Team JSON | `team/TeamJson.kt`: Kotlin property names, nulls left out, unknown enum → safest (Rule ASK, Autonomy ASSIST, SendScope NONE, BotKind CUSTOM, JobRun QUEUED) | none | Same names and rules in `internal/team/json.go`; shared golden vectors (like `cloudsync/testdata/mobile_vectors.json`) |
| P3 | Enums | `BotKind`, `EngineKind`, `ComputerKind {NONE, PHONE, UBUNTU, CLOUD, HERMES_HOST}`, `ActionClass`, `Rule` | — | Desktop needs a **PC** computer kind; add it to Kotlin first or an old phone decodes it to the safe default |
| P4 | Reserved ids | `manager`; `worker-<specialist>`; seeded Tempo/Inbox (switched off, not deleted) | — | Same seed and ids, or synced rosters duplicate bots |
| P5 | Rows | `(bot_id, generation, seq, updated_seq, kind, body JSON)`; next seq = max(updated_seq)+1 | chats are JSON message lists | Desktop writes rows for bot threads; Manager thread read through a bridge like mobile |
| P6 | Bot chats in CloudSync | `team-<bot>-g<gen>` chats are synced as ordinary chats (mobile P1-TM-02 note) | Desktop lists every synced chat | Hide `team-*` from Archive, Conversations, Search and mind migration; or stop syncing them (Q5) |
| P7 | Memory | blaze.db `memories` + `mind_mem`, `mem_scope` keyed by local `memories.id` | mind.db `memories(kind, subject, text, related)`; sync item id `MemoryID(text)` | Scope must travel with the sync item (by `MemoryID`), not by rowid, which differs per device |
| P8 | Sync crypto | `SyncCrypto.kt` / `SyncMerge.kt`, AAD `blaze-sync-v1|kind|id` | same, golden vectors | New kinds (`soul`, `botmem`, maybe `bot`) added to Android, Desktop, CLI and web `/ai-sync.js` together |
| P9 | LWW clock | HLC `u = max(wall, last+1)` (05 §6.4) | cloudsync uses `t` ms | Use the same HLC for team records |
| P10 | Approvals | Allow / Always / Don't / expired→skipped; on-device-only for money/delete | `once / always / no` | Same three plus expired; decided-by device recorded |
| P11 | Skills | SKILL.md, 57 bundled, `~/skills` | SKILL.md, 40 bundled, `~/.argus/skills` | One catalog and one sync backend |
| P12 | Persona | persona.json shared | same | Manager core soul = persona; bot souls never replace it |
| P13 | Plans & wire names | Insight/Oracle/Panoptes, `blaze-auto`, `X-Blaze-*`, `blaze://pair` | same | Keep until the gateway accepts Argus names |
| P14 | Link protocol | `link/DesktopLink.kt` | `pair.go` | Any team extension versioned on both sides |
| P15 | postkit, keys | `argus.postkit/1`, `/v1/keys` | same | unchanged |

---

## (e) Risks

| Risk | Detail | Mitigation |
|---|---|---|
| e.1 God object | `App` has 329 bound methods; `app.go` 1,374 lines, `run()` ~350 lines | New struct `TeamAPI` bound beside `App`; logic in `internal/*`; one hook seam in `run` |
| e.2 Real PC, no sandbox | Mobile bots live in proot; desktop bots run on the user's real OS; guard is regex (`guard.go`: "not a sandbox") | Non-Manager bots start in their own home folder, Plan or ASSIST by default; folder grants explicit; build workers keep worktree isolation; every SEND/SPEND/DELETE asks |
| e.3 Unattended runs | `run-job` declines every approval today | Routines post approvals to team.db and wait; never auto-approve in unattended runs |
| e.4 Memory key mismatch | mobile `mem_scope` keyed by local rowid; desktop rowids differ | Key scopes by `MemoryID(text)` in sync (P7) |
| e.5 Duplicate bot chats | Mobile syncs `team-*` chats; desktop would show them as chats | P6 before turning sync on for team users |
| e.6 Schema drift | Two languages, one schema | Shared fixtures + golden JSON; add-only migrations (mobile rule) |
| e.7 SQLite engines | Desktop uses modernc (pure Go); WAL with several DBs | One `*sql.DB` per file, `busy_timeout`; never open team.db from two engines |
| e.8 Concurrency/cost | Many bots × agent cap 3 (max 6) × Cloud cap | Bots are data; only jobs consume slots; runaway guard 12 starts/10 min; usage cap applies to all bots |
| e.9 Frontend scale | 55 global scripts, no bundler, jsdom-only tests (9 suites fail on main for lack of canvas, HANDOFF) | Namespaced `team-*` modules, mock entries in `ci/mock.js`, tests per module |
| e.10 Persona/"one assistant" | `internal/privacy` and 0.19.16 say Argus is one assistant | D11 confirms bots as personas on one engine; privacy rule still hides providers |
| e.11 MCP server exposure | A loopback MCP server can be reached by any local process | Per-bot tokens, off by default, approvals in the call |
| e.12 Untested platform code | Windows Hello / Touch ID never run (HANDOFF) | Don't hang team approvals on biolock until tested; fall back to the in-app card |
| e.13 Kept Blaze names / CLI split | CLI on `~/.blaze`, desktop on `~/.argus` | team.db at `~/.argus/team.db`; no CLI promise until CLI moves |
| e.14 CI / build rule | No build; GitLab CI is scans only; builds on the GitHub mirror (`build.yml` exists although CHANGELOG 0.19.7 says it was removed) | Commits `[skip ci]`; slice 6 states how the first build is triggered |

## (f) Open questions for the owner
1. **Models (D6 on desktop):** keep Custom models and ArgusRouter as an Advanced desktop feature while bots only show Depth? (recommended: yes)
2. **Connectors (D5 on desktop):** keep on-PC tokens through blaze-auth for Google/GitHub/Spotify/Notion/Slack and add argus-connect only for the rest, or move everything to argus-connect?
3. **Desktop as a computer:** may phone bots use this PC (screen, shell, Docker desk) over Link, and with which default (ask each session)?
4. **Skills:** one catalog of 57+40 merged, and which sync backend (blaze-auth `/v1/skills` or argus-connect `/v1/me/skills`)?
5. **Sync of bot threads:** keep syncing `team-*` chats through CloudSync (and hide them), or sync bot threads only as rows through a new kind?
6. **Projects ↔ bots:** can a project belong to a bot, and is that synced?
7. **Routines on the PC:** should PC routines run when the app is closed (OS scheduler, as jobs do today)? This is D9's "phone off" case.
8. **Hermes on desktop:** still deferred to 1.1 (D7), even though the PC can run it locally?
9. **CLI:** should Argus CLI see the team (team.db at `~/.argus`), given it still uses `~/.blaze`?

---

## Sources read
`Blaze-dekstop@main`: `overhaul.md`, `README.md`, `docs/history/HANDOFF-argus-desktop.md`, `CHANGELOG.md` (v0.9.2 → v0.20.0 read; older headings),
`docs/history/PROGRESS-*.md` (heads), `docs/plans/STATUS.md`, `wails.json`, `VERSION`, `main.go`, `app.go` (App, startup, run outline),
file headers of every non-test root `*.go`, package docs of all 38 `internal/` packages, `internal/agents/{agents,specialists}.go`,
`internal/store/store.go` and `internal/mind/mind.go` schemas, `internal/longchat` DDL, `internal/cloudsync/item.go` kinds,
`internal/bgrun/client.go`, `pair.go` header, `cloud/README.md` and `cloud/src/index.ts` routes, `.gitlab-ci.yml`,
`.github/workflows/build.yml` job list, `frontend/dist/{views,agents,specialists,duo,mind,edge}.js` headers, tree of 710 files.
`argus-mobile@main`: `overhaul.md` (decisions D1–D12, deviations P0–P1), `docs/overhaul/03-argus-mobile-map.md`,
`docs/overhaul/05-agent-ecosystem.md` (§0–§11), `team/` file list, `team/TeamSchema.kt`, `team/TeamDb.kt`, `team/TeamJson.kt` header.
