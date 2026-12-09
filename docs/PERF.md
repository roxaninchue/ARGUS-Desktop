# UI performance: typing, splitter drags, scrolling (Dec 2026)

Made on branch `perf/smooth-ui` (from `main` at `a8c8130b`), now on main; the branch was deleted on 2026-12-09. Frontend only (`frontend/dist`). No Go changes, and `VERSION` stays
0.33.0.

## What the owner saw

After a full day in one chat:

- Typed characters showed up in the composer one or two seconds after the keys were pressed.
- Dragging the splitter between the terminal and the chat, or moving a panel, lagged behind the pointer.
- Scrolling the chat stuttered.

## Why it happened

All three came from the same cause. The main thread had per-event work that scaled with the size of the whole page,
and a long chat made the page large. Nothing here was a slow algorithm on its own. The problem was work that ran on
every key press, every pointer event or every DOM change, and walked everything in the window each time.

| # | Cause | Where | Cost before |
|---|---|---|---|
| 1 | The step-mark watcher observed **every class change in the window** (subtree, `attributes: class`) and synchronously walked **every mark in the chat**, with four `closest()` lookups each | `polish.js` | Each key press toggles composer classes (`has-text`, `tall`), so a 400-row chat did 800 lookups per key. Splitter drags and xterm repaints triggered it too |
| 2 | A document-wide `childList` watcher ran `watch()` plus a document-wide `querySelectorAll(".hhero")` on every mutation batch | `looks.js` | Ran on every streamed frame and every terminal row |
| 3 | The password-eye watcher ran `querySelectorAll('input[type=password]')` **on each added node** anywhere | `pwreveal.js` | 300 terminal rows came to about 900 selector scans |
| 4 | The composer's auto-height (`height=auto`, then `scrollHeight`) forced a **synchronous layout of the whole page on every key** | `app.js` `grow()` | 136 forced layouts for a 74-character prompt. With a long log, each one was expensive |
| 5 | Every chat row was laid out and painted, even off screen. Each step mark is its own `<canvas>` in a shadow root | CSS | Thousands of rows re-laid on each composer resize or splitter frame |
| 6 | The splitter's `pointermove` wrote the column width and then **measured the other columns** (`getBoundingClientRect`) on **every pointer event**, sometimes several per frame. This thrashed layout | `panels.js` `wireEdge` | 40 width writes and 40 forced layouts for 40 moves in one frame |
| 7 | Dragging a panel ran the hit test (which measures every column) on every pointer event | `panels.js` `startDrag` | Same as #6 |
| 8 | The terminal refit its grid (re-measure plus a repaint of every row) on every frame of a splitter drag | `terminal.js` | Main cost when the terminal sits beside the chat |
| 9 | Answer cards each had a ResizeObserver that read `scrollHeight` and then wrote classes, card by card. That was one forced layout per card per resize | `app.js` `cardRO` | Every answer card in the chat during a drag |
| 10 | A **non-passive `wheel` listener on the window** (it blocks Ctrl+wheel zoom) made every scroll wait for the main thread before moving | `native.js` | Scroll jitter whenever the app was busy |
| 11 | Every still step mark (thousands) was registered with an IntersectionObserver, which re-checks all its targets on every scrolled frame | `duo.js` | Scroll cost that grew with the chat |
| 12 | Bubble grouping re-ran class edits, `:scope` queries and meta-line checks on **every row** whenever anything changed, up to every 300 ms while streaming | `bubbles.js` `regroup` | 424 meta lookups when only the newest row changed |
| 13 | While streaming, the whole answer was re-rendered with `MD.render` on every frame, however long it was | `app.js` `on("delta")` | Long replies took most of each frame, so typing during a reply lagged |
| 14 | `.chatpane:has(.inbox.…)` used descendant `:has()` over the whole pane, so every streamed mutation in the log re-checked it | `argus.css` | Extra style invalidation per stream frame |
| 15 | The theme-button and Design colour-wheel watchers did DOM queries or timers on every mutation in the window | `theme.js`, `dstudio.js` | Small, but on every streamed frame and terminal repaint |
| 16 | A finished turn's "Working · 1m 12s" timer kept running when its card left the page (switching chats, stopping mid-call) | `app.js` `liveMeta` | One stray 1 s timer per such turn for the rest of the session |
| 17 | Backdrop blur re-ran on every frame while a splitter was dragged | CSS | GPU cost during drags |

## What changed

- **Per frame, not per event.** Items 1, 2, 3, 4, 6, 7, 9 and 15 now batch into one `requestAnimationFrame`. Pointer moves
  keep only the newest position. The composer's height is measured once per frame, and not at all while the text is
  short and on one line.
- **Filter before working.** The page-wide watchers skip records from the terminal (`.xterm`), the chat log (which has
  its own watcher) and drag ghosts before any selector runs. The step-mark watcher reacts only to class changes on work
  that carries a mark (`.work`, `.step`, `.thinking`, `.acard`, `.sprow`), and to added nodes that bring a new mark.
- **Measure once.** The splitter measures the other columns and the workspace once, at pointer down. They can't change
  during the drag.
- **Read, then write.** Answer-card fitting reads every height first and writes the classes after, in one frame.
- **Skip what's off screen** (`perf.css`): chat rows except the newest three use `content-visibility: auto` with
  `contain-intrinsic-size: auto 160px`. The browser remembers each row's real height once it has been shown, so
  scrolling, jump-to-newest and find-in-page still work.
- **Terminal refits when the drag pauses** (90 ms of quiet, or the drop), not on every frame. The PTY resize was
  already debounced.
- **Scrolling never waits for script.** The blocking wheel listener is only attached while Ctrl or Cmd is held (or
  after a ctrl-flagged wheel such as a trackpad pinch). Ctrl+wheel still doesn't zoom the window.
- **Only live marks are watched for visibility** (`duo.js`).
- **Incremental regroup** (`bubbles.js`): each row remembers the grouping it was given (`__gs`). A row is reworked
  only when its grouping, newest flag, live state or day changed, or when its own subtree changed.
- **Streaming backs off when rendering is slow:** if a frame's render took more than 6 ms, the next one waits about
  three times as long (at most 250 ms). Short replies still render every frame, and the final render is unchanged.
- **Scoped `:has()`:** `.chatpane:has(> #composer .inbox.has-…)`. The dead `.topicpop` rule is gone, since nothing
  creates that element.
- **No blur during drags:** `body.pg-sizing *` / `pg-dragging *` turn off `backdrop-filter` and transitions until the
  drop.
- **Lighter glass on by default everywhere** (it used to be Linux only). It only affects Looks with a wallpaper: small
  repeated surfaces inside the scroller (cards, steps, code blocks, the composer) keep their tint without the blur, and
  the big chrome stays frosted. To switch it off, go to Settings › Appearance › Look › Lighter glass.
- **Stray timers stop** when their card leaves the page.

## Lasting tests

`ci/perf.test.js` (jsdom) loads the real app with a 400-row thread and counts the expensive work. It fails when a
change brings per-event work back:

| Check | Budget |
|---|---|
| forced layouts (`scrollHeight` reads) while 74 keys are typed | 0 before the frame, ≤ 2 after |
| step-mark liveness walks caused by typing, or by 300 composer class flips | 0 |
| `querySelectorAll` calls caused by 300 terminal rows | < 20 |
| meta lookups when only the newest of 400 rows changes | < 10 |
| width writes for 40 pointer moves in one frame | 0 before the frame, ≤ 1 after |
| blocking wheel listeners on the window with no modifier held | 0, armed by Ctrl, disarmed on release, Ctrl+wheel still blocked |
| marks still follow their work | a new live card's mark runs, then stops when the work ends |
| static | page-wide subtree observers are on a reviewed list; no always-on blocking wheel/touch/scroll listener; `perf.css` is loaded with `content-visibility`; no unscoped `.chatpane:has()`; only live emblems are IO-watched; terminal refit is debounced while sizing; streaming back-off is present |

Run against the code before this branch, it fails 14 of its checks. On this branch, all of them pass.

```sh
npm i jsdom            # any folder
NODE_PATH=<that>/node_modules node ci/perf.test.js
```

**Adding a page-wide watcher?** A `MutationObserver` on `document.body` / `documentElement` with `subtree: true` runs for
every streamed token and every terminal row. Filter the records first, batch the work into a frame, and then add the
file to `WIDE_OK` in `ci/perf.test.js`.

## Also fixed in the test harness

- `ci/mock.js` now defines `CSS.escape` when jsdom lacks it. Fourteen jsdom suites had been crashing at load with
  `ReferenceError: CSS is not defined` before running a single check. They run again now. The failures they show are
  listed under "Known" below. None of them comes from this branch.
- `index.html`: `modelpick.css` loads before `native.css`, so `native.css` is the last stylesheet again, as
  `ci/native.test.js` requires (`perf.css` loads just before them).

## Chat scrolling on WebKitGTK (6 Dec 2026, after 0.33.0)

0.33.0 fixed typing and splitters; the chat scroll still stuttered on Linux. Causes and fixes:
1. Smooth scrolling was off in the app's WebView (WebKit default under Wails). `argus_host_tune` in
   `browser_native_linux.c` turns it on; `hostTune` (no-op off Linux, `host_tune_other.go`) runs it on DOM ready.
2. `content-visibility: auto` without scroll anchoring: WebKit lacks `overflow-anchor`, so off-screen rows getting their
   real height moved the content under the pointer. Now scoped to `@supports (overflow-anchor: auto)`.
3. The `#log` bottom fade `mask-image` (rails.css) forced full repaints per frame; lifted during `#log.scrolling`.
4. Jump-button scroll handler batched per frame.
5. (0.33.1) The fade came back 180 ms after the last scroll event, so a slow wheel flipped the mask on every notch;
   now 900 ms. The stream drop and glow canvases sit in `.sovl`, clipped to the reply, so a glow left at the end of
   a folded table can't hold `#log` open on blank space.

Diagnostics: the log line `argus: render: webkitgtk=X.Y smooth_scrolling_was=… dmabuf_off=… safe_graphics=…`. If
`safe_graphics=true`, delete `browser-webkit/safe-graphics` in the Argus config folder (`config.Dir()`) and restart: the DMA-BUF renderer was turned off
for the whole process after a built-in browser crash.

Still known: Look wallpapers' `text-shadow` on chat text, `backdrop-filter` and `background-attachment: fixed` in glass
looks cost raster time while scrolling; Lighter glass mitigates. `stream.js` listens to scroll in capture, but its
`kick` is already one rAF at most.

## Known, not changed here

- `:root[data-look] #log .col` puts a 12 px blurred `text-shadow` on all chat text over a wallpaper. That is a raster
  cost, mostly when new text scrolls into view. It's kept for legibility over photos.
- Trackpad pinch on Linux/WebKitGTK: the first ctrl-flagged wheel event isn't blocked (the guard arms on it). Windows
  (WebView2 with zoom control off by default in Wails) and macOS (WKWebView with magnification off) don't zoom anyway.
- jsdom suites that fail on `main` too, unrelated to this branch: `reveal` ("What happened" button), `avatar` (menu
  rows), `handles` (`setbox`), and `nosquare` (one stylesheet with a 0 radius).
