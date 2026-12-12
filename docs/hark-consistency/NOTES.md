# Argus Desktop — consistency audit (look, feel, flow, code)

Branch: `hark/consistency` (off `main`, 2026-12-12). Notes only; no code changes yet.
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

### 2.2 Four different confirm patterns for destructive actions (H)
- Native browser `confirm()`: `chats.js:229` (delete chat), `learn.js:152,158` (reset skill), `terminal.js:1014` (delete instance) — OS-styled dialog, ignores theme/Look.
- Local `function confirm(` re-defined in `agents.js:146`, `bots.js:307`, `specialists.js:198` (shadows `window.confirm`, three copies).
- `bots.js:1485 confirmDeleteModal`, `music.js:346 confirmDelete`, `app.js:1555 foldConfirm`.
Result: deleting a chat, a bot, a playlist and a terminal instance look and behave differently (some one click, some modal, some native).
Fix: one shared `askConfirm({title, body, danger, okLabel})` in kit.js.

### 2.3 Eight+ toast implementations (M)
`toast()` in connectors.js:292, files.js:574, home.js:385, learn.js:57, osnotify.js:48, viewer.js:122; plus `showToast` (scale.js:49), `toastLine` (composer.js:364), `toastErr` (specialists.js:129), `toastNote/noteToast` (notify.js:42,65). Position, timing and styling differ by surface.

### 2.4 Dismiss/destroy labels vary (M)
Dismiss: "Close" ×24, "Cancel" ×30, "Not now" ×13, "Dismiss" ×6, "Done" ×7, "Back" ×5, "OK"/"Ok" ×3.
Destroy: "Remove" ×16, "Delete" ×12, "Discard" ×6, "Clear" ×4, "Forget" ×3, "Trash" ×1 — sometimes for the same kind of thing (removing a routine vs deleting a bot vs forgetting a memory).
Suggest rule: Cancel = abort a dialog, Close = leave a view, Not now = defer a prompt; Delete = gone for good, Remove = take out of a list (still exists elsewhere).

### 2.5 Ellipsis — consistent ✓
All 135 progress strings use "…" (U+2026); no "..." found. Keep it.

---

(sections 3 Flow and 4 Code in progress)
