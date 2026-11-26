# Argus Mobile look on the desktop (branch `feat/mobile-look`)

Finn, 2026-11-26: "we're changing the look. Have a look at the Argus-mobile look and reproduce it."
Frontend only (`frontend/dist`). No Go, `internal/`, prefs or `~/.argus` change. Built as 0.21.0 on Finn's word.

## Source on mobile
`ui/argus/ArgusTokens.kt` (palette, type scale, radii, glass levels, motion), `ui/argus/kit/*` (ShellSpec: top bar,
composer 58 dp, chips), `docs/overhaul/04-design-ia.md` §2 (A-team v2 + liquid glass). That is the only look on mobile
since 16 Nov 2026 (`argus_look` switch retired).

## Mapping
| Mobile | Desktop |
| --- | --- |
| `ArgusTokens.Dark` / `.Light` (bg, ink, mute, dim, line, line2, glassFill, glassFill2, glassRim, chrome, sheet, danger, success, waiting, unread, brandCobalt) | `style.css` `:root` / `[data-theme=dark]`; old names kept (`--ground` = bg, `--sub` = mute, `--weak` = dim, `--hair(2)` = line(2), `--raised` = glassFill2) plus `--gl`, `--gl2`, `--glb`, `--glb2`, `--spec`, `--sheet`, `--brand` |
| `Modifier.argusGround()` three blobs | `html, body` background in `style.css` (no cobalt-night gradient any more) |
| Primary = ink, not a hue | `--primary` / `--accent` = ink, `--on-primary` = onInk; cobalt only as `--brand` (focus ring, selection, Autopilot) |
| GlassLevel Surface / Raised / Chrome / Sheet | `argus.css`: cards, starters, code, steps = spec + gl + rim; chips and icon discs = gl2; top bar, Home ask box, composer = chrome + blur 24; menus, popovers, modals, toasts = sheet + blur 30 |
| `ArgusTypeScale.section` (12/650/+1 uppercase) | `.label` is Inter 650 uppercase (was mono); pills, kbd, chips, meta in Inter, tabular numbers |
| Radius card 20, composer 29, sheet 26, banner 18, tool 14, button 13, field 12 | `--r-card`, `--r-composer`, `--r-sheet`, `--r-banner`, `--r-tool`, `--r-btn`, `--r-sm` |
| Notch pill: chosen mode = ink pill | `#pill` / `.tabs`: frosted pill, `.on` = ink |
| `UserBubble` ink 20/20/6/20; `AgentText` no bubble | `argus.css` chat section |
| `Composer` 58 dp pill, 42 dp + disc, ink send | `.inbox`, `.irow` in `argus.css` |
| Wordmark ARGUS, 0.35 em tracking | `#top .brand .bname` |

## Work steps, Antigravity style (Finn's reference shots, 2026-11-26)
- Live: `.work` is one quiet line, the live phrase then the clock (`.wmeta` now sits after `.wt`, "1m 34s", tokens after it); no pill, no dot.
- Done: `STEPS.workedFor(secs)` → "Worked for 14s" / "Worked for 2m"; saved chats keep "Worked · N steps" (no timing saved).
- Rows: `STEPS.row(name, args, result)` turns the live phrase into the past tense (`STEPS.past`: Reading → Analyzed, Running → Ran, …), the verb in mute and the object in ink; a file glyph and `#Lfrom-to` (read from file_read's numbered output) on files; a shield on shell / git / run_code. Chevron › closed, ⌄ open.
- An opened row is one dark terminal box: `$ command`, a hairline, the output.

## Checks run here
`ci/contrast.test.js` 24/24 (light `--faint2` lowered to black 4.5 % so the working pill keeps 4.5:1), `ci/nosquare.test.js` 6/6,
`runevents` 58/58, `steps` 80/80, `media` ok. The jsdom suites (design, avatar, handles, …) fail the same way on `main` and here.
Playwright shots of Home, Chat, Projects, Settings in both themes with `ci/mock.js`.

## Not done yet
- Settings as grouped cards (mobile `SettingsGroup`): only restyled, layout unchanged.
- Bot orbs, Need-you banner, approval cards: features desktop doesn't have yet (overhaul slices).
- Lucide icons in place of the hand-drawn 16 px set.
- Released as 0.21.0 (Finn said merge and build, 2026-11-26).
