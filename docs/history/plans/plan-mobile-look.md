# Argus Mobile look on the desktop (branch `feat/mobile-look`)

The owner, 2026-11-26: "we're changing the look. Have a look at the Argus-mobile look and reproduce it."
Frontend only (`frontend/dist`). No Go, `internal/`, prefs or `~/.argus` change. Built as 0.21.0 on the owner's word.

## Source on mobile
`ui/argus/ArgusTokens.kt` (palette, type scale, radii, glass levels, motion), `ui/argus/kit/*` (ShellSpec: top bar,
composer 58 dp, chips), argus-mobile `docs/overhaul/04-design-ia.md` §2 (A-team v2 + liquid glass). That is the only look on mobile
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

## Work steps, Antigravity style (the owner's reference shots, 2026-11-26)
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
- Released as 0.21.0 (the owner said merge and build, 2026-11-26).

## 0.23 pass (feat/mobile-look-2)
The owner, 2026-11-27: "Please have a look at Argus-mobile look and give desktop a change, push frequently." Frontend only
(`frontend/dist`), branch `feat/mobile-look-2` from main 811a27e8 (0.22.1). Not merged, VERSION not bumped, no release.

| Mobile | Desktop |
| --- | --- |
| `icons/LucidePaths.kt` (Lucide 0.460, 102 icons, `LucideSpec.strokeFor`: 2.25 at ≤ 16 px) | `lucide.js`: the same paths and names plus 29 the desktop needs (chevron-up, external-link, file, folder, sliders-horizontal, eye-off, route, layout-grid, film, …). `Lucide.svg(name, cls)` draws a 24-unit glyph; `Lucide.fix(dict)` swaps the old 16-unit `IC` / `CIC` entries for a `<g class="lc" transform="scale(.6667)">` of the Lucide paths, so every `icon(n)` caller keeps working. `style.css`: `svg.i.lc, svg.i .lc { stroke-width: 2.25px }`. Inline, no CDN. |
| `ArgusSettings.GROUPS` + `YouPage` (name on top, groups) | `app.js` `SETTINGS_GROUPS` / `settingsNav()`: account card (letter avatar, name, e-mail; opens Account), then "" (Usage, Memory), Argus (Models, Behaviour), Apps & skills (Accounts, MCP servers, Skills), You & this computer (Notifications, Appearance, This computer), System (Updates, About). A section no group names is added to System, so a module's new section is never dropped. |
| `SettingsGroup` / `SettingsRow` (caps title 16 dp in, Surface card, icon 20 · label · value · chevron, hairline from 50 dp) | `settings.css`: `.sgroup`, `.scard`, `.srow` (icon 18 · `.stl` · `.sval` · `.schev`), hairline from 42 px; chosen row = ink 8 % + 600. Values: Models (Argus Cloud / Custom / Auto), Appearance (Match system / Dark / Light), Updates (version), NEW badge kept. Nav 284 px (232 under 900 px, values hidden). |
| Page cards, `SpaceToggleRow` (switch at the end) | `settings.css`: `.spage .group` titles inset 16 px; `.box`, `.rows`, `.choice > button` as glass cards (`--r-card`); `.box.formgrid` children as rows with hairlines, `.toggle` row-reversed so the switch ends the row. |
| `ArgusAppearanceSection` (Theme segmented, Reduced motion row) | `setAppearance`: Match system / Dark / Light (Mobile's order), Reduce motion in its own "Motion" card. |
| `MenuRow` (44 dp glass disc, title 600, sub mute) | `kit.css`: avatar menu `.pop.shmenu .opt .on-mark` and + menu `#menu .mi .mn svg` as 32 / 28 px glass discs; + menu titles in Inter 500 (were mono). |
| `EmptyState` (30 dp icon at 55 %, title, body, centred) | `kit.css` `.empty`: Lucide "inbox" as a `data:` mask at 55 % ink, title 600, body mute; a one-line status without `<b>` keeps no icon. |
| `BotChatRow` (avatar disc, name 620, preview, hairlines) | Home › Recent (`home.js` `.hric` disc, `.hrecrows` card) and Projects rows (`onechat.js` `.prow`: folder disc, name 600, path, chevron in place of 01 / OPEN). All `.rows` are glass cards. |
| — | Fix: the project chat crumb's back chevron sat above the name (`.pcrumb .btn` inline-flex, chevron-left). |

### Checks run here
- `ci/contrast.test.js` 24/24, `ci/nosquare.test.js` 6/6, `ci/runevents.test.js` 58/58, `ci/steps.test.js` 80/80, `ci/media.test.js` ok: the same as main.
- jsdom suites (run with jsdom installed locally): identical results on main and on this branch. Already failing on main 811a27e8: avatar 8/11 (menu shows who you are; Add picture and Sign out; page error), design 33/35 (empty state greeting; page error), picker 47/48, postkit 27/28, reveal 8/9, specs 50/51, usage 6/7, whathappened 14/15, writing 11/12 — every "page error" is `Cannot read properties of null (reading 'clearRect')` (no canvas in jsdom). handles 19/19 and workpills 30/30 pass.
- `ci/shots.py` (light, first ~135 shots before the local 2-minute limit): no radius-guard or page errors, the same as main. Focused before/after shots of Home, Chat, Projects, menus and Settings pages in both themes, checked by eye for overflow, clipping and contrast.

### Still not done
- Media player (`music.js` / `video.js`), memory graph controls (`memory.js`), Design studio tools (`studio.js` / `dstudio.js`), the window controls and a few one-off glyphs keep their hand-drawn 16 px icons.
- Settings search (Mobile's floating "Search settings" pill) and Mobile's labels ("Apps & connectors", "Wallet & logins") — desktop keeps its own section names.
- Bot orbs, Need-you banner, approval cards: features the desktop doesn't have.
- Chips and the slash-command menu are unchanged (mono command names kept on purpose).
- The jsdom suites above still fail as on main (canvas in jsdom).
