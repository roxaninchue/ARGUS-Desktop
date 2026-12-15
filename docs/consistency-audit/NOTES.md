# Argus Desktop — consistency audit (look, feel, flow, code)

Branch: the `consistency` review branch (off `main`, 2026-12-12). Notes only; no code changes yet.
Scope: `frontend/dist` (54 CSS, ~90 JS), Go app root, `internal/`. Each item: what, where, suggested fix.
Severity: **H** = user sees it often / breaks a Look, **M** = visible in places, **L** = code hygiene.

---

## 1. Look — design tokens

### 1.1 Radius tokens: fallbacks disagree with the definitions (H)
`style.css:40` defines the base scale `--r-xs 8 / --r-sm 12 / --r-md 16 / --r-card 20 / --r-lg 24 / --r-sheet 26 / --r-pill 999`.
Call sites hard-code *different* fallbacks, so any surface that loads before/without `style.css` (or under a Look that omits a token) gets a different shape:
- `panels.css:22,26,33,68,77,80` `var(--r-md, 10px)` (base is 16) and `:54,70` `var(--r-card, 14px)` (base 20)
- `viewer.css:51,69,99` `var(--r-xs, 4px)`, `:118` `var(--r-xs, 3px)` (base 8); `:6` `var(--r-sheet, 22px)` (base 26)
- `accounts.css:282` `var(--r-md, 12px)` and `:293` `var(--r-md, 6px)` — two different fallbacks for the same token in one file
- `private.css:11` `var(--r-md, 12px)`; `polish.css:85` `var(--r-lg, 16px)`
- `csvkit.css`, `postkit.css` use 16/12/8 (these match).
Fix: drop the fallbacks (style.css always loads) or make them equal the base values; add a CI check.

### 1.2 Undefined / partial radius tokens (M)
- `--r-row` is used (`argus.css:131`, `bots.css:108`) but defined nowhere — always the 16px fallback, ignores every Look.
- `--r-sheet`, `--r-btn`, `--r-tool`, `--r-banner` are defined only in `style.css`; the Looks in `looks.css` (lines 27, 52, 78, 100, 120) never override them. So in the square "1px"/"2px" Looks, sheets stay 26px, tools 14px and banners 18px. Only the first Look (`looks.css:27`) sets `--r-btn`; the other four keep the base 13px buttons.
Fix: every Look block sets the full radius set (xs, sm, md, card, lg, sheet, pill, btn, tool, banner, composer, icon).

### 1.3 Hard-coded radii bypass the Looks (M)
~190 `border-radius: Npx` literals (10px ×22, 6px ×21, 12px ×15, 999px ×14, 8px ×14, 9px ×12, 14px ×11, 7px ×9, 11px ×6, 5px, 3px…). Worst files: `terminal.css` 27, `wm.css` 26, `chat.css` 18, `browser.css` 13, `round.css` 13, `rails.css` 11. These surfaces don't change when the user switches Look (e.g. "square" Look still shows 10–14px rounded windows/tabs).
Fix: map each literal to the nearest token.

### 1.4 Type scale: `--ts` only applies in one file (H)
`scale.css` defines `--ts` and 65 `calc(Npx * var(--ts))` rules; the other 45 CSS files use raw px (style.css 50, music.css 53, accounts.css 27, terminal.css 24, wm.css 22, home.css 21, chat.css 20…). Any element not re-declared in `scale.css` ignores the user's text-size setting, so mixed sizes appear after scaling.
Fix: move to size tokens (`--fs-xs … --fs-xl`) that already include `--ts`.

### 1.5 Too many font sizes (M)
In use: 9.5, 10, 10.5, 11, 11.5, 12, 12.5, 13, 13.5, 14, 14.5, 15, 15.5, 16, 17, 18, 20, 22, 26, 28, 30 px (+ scaled variants). 12.5 (116×), 13 (74×), 12 (63×), 11.5 (33×), 11 (31×) carry the UI; half-pixel steps 0.5 apart are visually indistinguishable but make rows misalign.
Suggest scale: 11 / 12.5 / 13.5 / 15 / 17 / 22 / 30.

### 1.6 Status colours hard-coded outside the tokens (H)
`style.css:33/58` define `--error --danger --warning --waiting --success --success-fill --unread` per theme, but files use their own literals, so the light theme shows dark-theme colours:
- greens: `#3ecf8e` (bots, chat, computeruse, terminal), `#4ade80` (argus, changes), `#5ee69a` (wm)
- reds: `#f87171` (argus, changes, terminal), `#e5484d` (style, wm), `#d0453a` (csvkit, postkit), `#ff8085` (argus, changes)
- ambers: `#f5a524` (wm) vs `--waiting #e0a020`
- blues: `#3466ff`, `#0d28ff`, `#6a8fff`, `#60a5fa` and `--unread #2f7bff/#3b82f6`
222 unique hex values across CSS overall.
Fix: replace with tokens; add `--info`. `changes.css` diff colours and `wm.css` window buttons are the most visible.

### 1.7 Font-family declared ad hoc (L)
Mix of `var(--sans)`, `var(--sans, Inter, system-ui, sans-serif)`, bare `Inter`, `InterTight`, and `var(--mono)` with three different fallbacks (`ui-monospace, monospace` / `monospace` / none). Pick one form.

---

## 2. Feel — copy & components

### 2.1 Brand name hard-coded despite `BrandName` (M)
`brandname.js` says user-facing strings must read `BrandName.NAME/UPPER` so a rename is one line, but ~78 string literals still say "Argus", e.g. `account.js:100,532`, `addprov.js:155`, `app.js:1204,1897,1899,1905`, `bots.js:661,959,997`. Some files mix both (`chats.js:229` uses `BrandName.NAME`).

### 2.2 Destructive actions confirm in four different ways (H)
- Native browser `confirm()` (OS-styled, ignores theme/Look, no danger colour): `chats.js:229` delete chat, `learn.js:152,158` reset/restore skill, `terminal.js:1014` delete instance (comment says it was one click with no undo before v0.23.1).
- Own modal per app: `bots.js:1485 confirmDeleteModal` (buttons "Keep" / "Delete"), `music.js:346 confirmDelete` on `music.js:298 dialog()`, `app.js:1555 foldConfirm`, `terminal.js:918 openEnvModal`.
- Naming clash: `agents.js:146`, `bots.js:307`, `specialists.js:198` each declare a local `function confirm(c)` that is really a permission/approval card, shadowing `window.confirm` in those scopes. Easy to misread; rename to `askApproval`.
Result: deleting a chat, a bot, a playlist and a terminal instance look and behave differently.
Fix: one shared `askConfirm({title, body, danger, okLabel})` built on the existing `.modal` class; Cancel left, danger action right, Escape = cancel.

### 2.2b Modals are built three-plus times, with separate backdrops (M)
A shared `.modal/.sheet` exists (`argus.css:30-34`, `round.css:62,126`) but apps ship their own: `.bot-mbg/.bot-dialog` (bots.css:201), `.mzsheet-bg/.mzsheet` (music.css:160, z-index 70), `.tm-mbg` (terminal.css:246). Different blur, tint, z-index, radius and animation.
Also `.modal` radius is set twice: `argus.css:34` → `var(--r-sheet)` (26px) and `round.css:62` → `var(--r-lg)` (24px); the winner depends on stylesheet order.

### 2.3 Eight+ toast implementations (M)
`toast()` in connectors.js:292, files.js:574, home.js:385, learn.js:57, osnotify.js:48, viewer.js:122; plus `showToast` (scale.js:49), `toastLine` (composer.js:364), `toastErr` (specialists.js:129), `toastNote/noteToast` (notify.js:42,65). Position, timing and styling differ by surface.

### 2.4 Dismiss/destroy labels vary (M)
Dismiss: "Close" ×24, "Cancel" ×30, "Not now" ×13, "Dismiss" ×6, "Done" ×7, "Back" ×5, "OK"/"Ok" ×3.
Destroy: "Remove" ×16, "Delete" ×12, "Discard" ×6, "Clear" ×4, "Forget" ×3, "Trash" ×1 — sometimes for the same kind of thing (removing a routine vs deleting a bot vs forgetting a memory).
Suggest rule: Cancel = abort a dialog, Close = leave a view, Not now = defer a prompt; Delete = gone for good, Remove = take out of a list (still exists elsewhere).

### 2.5 Ellipsis — consistent ✓
All 135 progress strings use "…" (U+2026); no "..." found. Keep it.

---

## 3. Flow — behaviour

### 3.1 Escape doesn't close every dialog (H)
`bots.js:1152` (bot modal) and `terminal.js:1197` close on Escape; `music.js:298 dialog()` (also used by Media Store's "Download by link", `media-store.js:77`) only closes on the X or a backdrop click. No Escape handling at all in `agents.js`, `specialists.js`, `music.js`, `video.js`, `media-store.js`.

### 3.2 Enter and the Save button validate differently (H, bug)
`music.js askName()`: the Save button refuses an empty name (`return false`), but Enter calls `done(f.value.trim())` unconditionally and closes, so Enter on an empty field creates/renames a playlist to "". Same pattern worth checking in other inline-name dialogs.

### 3.3 Shortcuts that ignore Cmd on macOS (M)
Most files check both `ctrlKey` and `metaKey`; `terminal.js:482,487` copy/paste is Ctrl+Shift+C/V only (no Cmd+C/V on Mac), `writing.js:210` select-all watches Ctrl+A only, so the selection bar doesn't appear after Cmd+A.

### 3.4 "No square UI" vs square Looks (M)
`round.css` header: "every surface takes one of the radius tokens … `ci/nosquare.test.js` fails on a zero radius". But the `mission` and `dawn` Looks (`looks.css:78,100`) set every radius to 1–2px, i.e. square in practice. Either the policy or those Looks is out of date; the test passes only because 1px ≠ 0.

### 3.5 Empty-state wording (L)
"Nothing here yet", "Nothing yet", "No skills yet", "No projects yet", "Nothing found", "Nothing archived." / "Nothing downloadable." / "No model yet." (some end in a full stop, most don't). Pick "No X yet" for lists that fill over time and "Nothing found" for searches; no trailing period.

### 3.6 Toast placement/timing differs by app (M)
See 2.3: each toast helper picks its own position and duration (e.g. `media-store.js:82` 4000 ms via `M().toast`). Users get feedback in different corners depending on the app.

## 4. Code

### 4.1 Go error strings (L)
644 `errors.New`/`fmt.Errorf` strings; 58 start with a capital (Go convention is lowercase), mostly platform API names, which is fine, but also user-facing sentences like "Touch ID couldn't save your sign-in (OSStatus %d)". Decide: errors meant for the UI should go through one translator rather than be shown raw.

### 4.2 JSON tag casing mixed (M)
547 snake_case vs 69 camelCase tags. camelCase clusters: `internal/connect/mcp.go` (8), `internal/llm/harness_acp.go` (7), `browser_app.go:596-601` (CDP fields: `sessionId`, `deviceWidth`…), `pure_browser_api.go`, `internal/llm/catalog.go`, `internal/home/parsers.go`, `internal/connect/google.go`, `desk_cdp.go`. Most are external protocols (CDP, MCP, ACP, Google) and must stay — but `internal/home/parsers.go` and `internal/llm/catalog.go` look internal; worth confirming and adding a comment on the external ones.

### 4.3 Same small helpers copied across packages (L)
`clip()` ×10, `itoa()` ×8, `plural()` ×7, `words()` ×7, `oneLine()` ×6, `contains()` ×6, `firstLine()` ×5, `clean()` ×5 — in e.g. `bots_starters.go`, `handoff_cli.go`, `internal/agents`, `internal/bgrun`, `internal/connect`, `internal/learn`, `internal/llm`, `internal/notify`, `internal/vault`, `studio_app.go`, `trace_app.go`. Some may differ subtly (rune vs byte clipping). Move to `internal/textutil` with tests.

### 4.4 Logging has no single path (L)
`log.Printf` ×5, `fmt.Fprintf(os.Stderr` ×4, no `slog`. Fine for now, but there's no levelled log a user can attach to a bug report.

### 4.5 Flat `package main` (L)
186 non-test Go files in the repo root vs 246 in `internal/`. Root files follow `<area>_app.go` for Wails bindings, but many root files aren't bindings (`allowrules.go`, `atomicfile.go`, `cont.go`, `custop.go`…). Candidates to move into `internal/`.

### 4.6 Tests named after versions, not behaviour (L)
`fixes0262_test.go`, `fixes0263_test.go`, `fixes0264_test.go`, `cont_0272_test.go`, `ci/fixes0261..0264.test.js`, `ci/fixes035.test.js`, `ci/retest0263.test.js`, `cloud/test/v090..v0100.test.ts`. Hard to find the test for a feature; when one fails the name says nothing. Rename by area as they're touched.

### 4.7 Versions out of step (L)
`VERSION` = 0.33.2; `cloud/package.json` = 0.10.0. Probably intentional (separate cloud release line) but not stated in README/CHANGELOG.

### 4.8 Stylesheet sprawl / override layers (M)
54 CSS files, including override layers named by release (`polish.css` "v0.4.2 polish", `round.css` "v0.17.1", `perf.css`, `lean.css`) that restyle the same selectors as the base files. 120 `!important` (32 in `looks.css`, 8 `panels.css`). z-index has ~45 distinct values from 0 to 2147483000 with no scale. Suggest a z-index token set (`--z-menu`, `--z-modal`, `--z-toast`, `--z-os`) and folding override layers back into their owners.

---

## Suggested order
1. 3.2 Enter-saves-empty bug (one line).
2. 2.2 + 2.2b + 3.1: one confirm/modal component with Escape.
3. 1.6 status colours → tokens (light theme correctness).
4. 1.1/1.2 radius fallbacks + full radius set per Look; decide 3.4.
5. 1.4/1.5 type tokens with `--ts`.
6. Rest as hygiene when files are touched.
