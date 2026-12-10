# ARGUS Overhaul — Desktop (Argus-desktop × A-team × Bot HQ)

> Living handoff. If you're picking this up mid-way: read **Status** and **Handoff log** first, then the slice docs in `docs/history/overhaul/`.
> Rules: commit straight to `main`, every commit title ends with `[skip ci]`, no build until the owner says build.
> Sister plan: [argus-mobile `overhaul.md`](https://gitlab.com/blazeinchue/argus-mobile/-/blob/main/overhaul.md) and its `docs/history/overhaul/`. Desktop does the same overhaul; where mobile already decided something (D1–D12, the agent ecosystem, team.db, rows, jobs, the design language), desktop follows it unless a desktop reason says otherwise, and that reason is written down.

## Goal
One unified ARGUS desktop app (this repo, `Blaze-dekstop` / Argus Desktop, Go + Wails, `frontend/dist`) that contains:
1. **Everything in Argus Desktop** today (0.20.0: chat, one mind, projects, sessions, background agents, runs, design studio, artboard, media, memory graph, long chat, learning, connectors, cloud sync, phone pairing, biometric unlock, tray, hotkey, self-update…).
2. **Everything in A-team** (`gitlab.com/blazeinchue/a-team`): team of bots as chats, Manager bot, jobs/approvals inline, Compose graph, Ubuntu workspace per bot, cloud computer, connectors, vault, skills, `argus-agents-api`.
3. **Everything in Bot HQ** (`github.com/nickvasilescu/bot-hq`, MIT): many bots in a texting UI + voice + X search, editable soul/memory files, per-agent computer you can watch/take over, Hermes engine, apps with approval cards, routines/tasks/Library, bots talking to bots.

**Design:** A-team's design language is the base, laid out for a large screen, mouse, keyboard and windows. Every feature reachable neatly and in few clicks, with keyboard shortcuts and a command palette.
**Vision:** the same ecosystem of specialist agents as mobile — one per task and per part of the person's life — orchestrated by ARGUS (the Manager), and the **same team** on phone and desktop.

## Specialist slices (each writes its own doc, then this file is merged)
| # | Slice | Doc | Status |
|---|---|---|---|
| 1–2 | Bot HQ + A-team inventories (reuse mobile's 01/02) + desktop port notes for every feature | `docs/history/overhaul/01-02-sources-desktop.md` | in progress |
| 3 | Argus Desktop inventory, architecture & merge map | `docs/history/overhaul/03-argus-desktop-map.md` | in progress |
| 4 | Design system + information architecture for desktop (A-team look, every feature placed) | `docs/history/overhaul/04-design-ia.md` | in progress |
| 5 | Agent ecosystem on desktop (mobile's 05 + Go runtime, desktop computers, parity and sync with mobile) | `docs/history/overhaul/05-agent-ecosystem.md` | in progress |
| 6 | Integrated team plan: phases, workstreams, owners, milestones, risks, tests | `docs/history/overhaul/06-team-plan.md` | waits on 1–5 |

## Status
- 2026-11-12: Desktop overhaul kicked off from argus-desktop@main (0.20.0, 38a5161d). Slices 1–5 dispatched in parallel.

## Handoff log
Append one line per session: date, who, what changed, what's next.
- 2026-11-12 · Specialist · Created this file and the slice table, modelled on argus-mobile's overhaul.md. Next: slices 1–5 land, then slice 6 merges them into the Unified plan.

## Unified plan
Filled by slice 6.
