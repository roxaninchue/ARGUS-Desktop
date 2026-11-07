# Argus self-knowledge (v0.12.0)

## Why
Luke asked Argus Desktop "how can I connect my phone and desktop apps?" and it asked him which apps he was building. Argus had no idea it *is* the app. Goal: Argus knows every nook and cranny of itself, read live, never invented.

## What
- `internal/selfknow` (shared shape with Argus CLI, names match Android `agent/SelfKnowledge.kt`):
  - `Facts`: filled by the host from live state.
  - `Brief(f)`: the ABOUT YOU block (identity, version, apps and how they connect, Argus Link, ArgusRouter, account, OS) plus `Rule`. Test keeps it under ~330 words.
  - `Report(f, section)`: the `about_argus` answer. Sections: identity, apps, version, account, link, router, views, commands, data, connectors, mcp, skills, memory, system (aliases: phone/pairing, os/pc, folders, presets…).
  - `Devices(dir)` reads `~/.argus/pair/devices.json` (Argus Link's file); `Layout(dir)` lists the real data folder; `DesktopEnv` reads XDG/Wayland/Hyprland env; `Views`/`Commands` parse the embedded `frontend/dist` registries (`ArgusViews` LIST, `COMMANDS` + every `COMMANDS.splice/push`).
- `selfknow_app.go`: `selfFacts(full)` reads the Argus account (cloudState), key-sync time, ArgusRouter (`routerView`, `router.AutoPresets`), sysinfo, connectors + MCP (`conn.Views()`), skills (`tools.SkillStatus()`), memory (`store.Default()`); `aboutYou()`; registers `about_argus` (core tool).
- `app.go system()`: ABOUT YOU goes right after RULES.

## Argus Link honesty
The PC side of Argus Link (pairing server on 7377 + Phone view) was built in PR #3 (`feature/phone-pairing`) but never merged. `linkInBuild = false` in `selfknow_app.go` makes ABOUT YOU and `about_argus` say so, give the phone-side location (Argus Android › Settings › Argus Desktop), and list what works now (Argus account key sync, Design › Phone preview). When the PC side lands, flip the constant and the pairing steps become the answer.

## Next
- Port PR #3 (Argus Link PC side) onto current main; flip `linkInBuild`.
- Desktop skill sync with the account (`/v1/skills` exists on the Worker; only Android uses it).
