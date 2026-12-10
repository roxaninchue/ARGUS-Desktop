# Strict QA pass: Files app (branch argus/qa-polish), 2026-12-10

Base: main @ 2aa0ad19. Scope: only what no other QA branch covers. Before starting I read
docs/qa/desktop-dev/*, docs/qa/strict-2026-12-10, docs/qa/QA-REVIEW.md, css-findings.md,
js-findings.md and QA-GUARDS.md. None of them reviewed the Files app (files.js, files.css,
files_app.go), so this pass is the Files app end to end: backend, keyboard, mouse, layout.

Severity: **S1** broken or data-losing, **S2** clearly wrong or visibly off, **S3** polish.

## How it was tested
- Real UI in headless Chromium (Playwright) with ci/mock.js plus a small Files backend mock
  (FMPlaces/FMList/FMPreview/FMRename/FMDelete/FMMkdir) so the window has real rows.
  Every finding below was reproduced on main first, then re-run on this branch.
- Go: `go test ./internal/tools` (new tests), `go build -gcflags=-e .` type-checks files_app.go
  (the root package needs cgo + X11/WebKit headers to link, not available on this runner).
- `node ci/nosquare.test.js` 6/6, `ci/contrast.test.js` 24/24, `ci/fileicons.test.js` 32/32.

## Findings

| ID | Sev | Where | What's wrong | Status |
|---|---|---|---|---|
| QP-01 | S1 | files_app.go `FMDelete` | **"Move to Trash" permanently deletes.** The button and the confirm say Trash, but on macOS and Windows FMDelete went straight to `os.RemoveAll`. On Linux it did the same whenever the item was on another drive than the home folder (rename across devices fails, then RemoveAll). A whole folder on a USB disk or a second partition was gone with no way back. | Fixed: FMDelete now calls `tools.TrashPath`, the same code `file_delete` already uses (freedesktop Trash, ~/.Trash, Recycle Bin, else Argus's own trash; copy-then-remove across drives; logged for undo). It never deletes outright. |
| QP-02 | S2 | files_app.go `FMDelete` | On Linux the `.trashinfo` `Path=` was written with `url.PathEscape`, which turns every `/` into `%2F` (`/home/ari/my docs/a.txt` → `%2Fhome%2Fari%2Fmy%20docs%2Fa.txt`). GNOME Files and Dolphin can't read the original location, so "Restore" does nothing. | Fixed by QP-01 (`trashEscape` keeps `/`). internal/tools/trashpath_test.go checks the moved contents and a restorable Path. |
| QP-03 | S1 | files.js preview actions | **Multi-select, then Trash, trashes one item.** Ctrl+click two files, press Trash: the confirm says `Move "notes.md" to Trash?` and only the last-clicked file goes. The rest stay selected as if handled. | Fixed: Trash works on every selected item ("Move 3 items to the Trash?"), reports any that failed. Rename is disabled with more than one selected. |
| QP-04 | S2 | files.js list keydown | **The file list has no keyboard.** The handler only did Backspace. Arrow keys, Enter, Delete, F2, Ctrl+A, Home/End, Alt+←/→/↑ all did nothing (verified one by one). No Shift+click range select either. Every desktop file manager has these. | Fixed: arrows (and Shift to extend), Home/End, Enter opens, Delete / Ctrl+Backspace asks to trash, F2 renames, Ctrl/Cmd+A selects all, Alt+←/→ history, Alt+↑ parent, Shift+click range. Focus stays in the list after opening a folder, so the keys chain. Rows are a listbox with aria-selected. |
| QP-05 | S2 | files.js rename / new folder / trash confirm | Escape did not cancel Rename, New folder, or the Trash confirm (the field just stayed open). Rename selected the whole name, so typing replaced the extension. After a rename or a new folder, the item was no longer selected. | Fixed: Escape cancels each and puts focus back on the row; rename selects the name without the extension; the renamed item / new folder is selected after the list reloads. |
| QP-06 | S2 | files.css at the default window size | **At the size Files opens (about 940 px wide) the path bar showed only the last folder** ("ari") and names cut off after ~18 characters. The 196 px + 280 px side panes are fixed and the narrow layout only starts at 880 px, so the middle pane was ~460 px. | Fixed: between 881 and 1100 px the side panes are narrower, the filter is shorter and the Type column hides (Type is still in the preview). The full path and ~45 characters of the name now show. Shots: `shots/files-trash-before.jpg` vs `shots/files-trash-after.jpg`. |
| QP-07 | S3 | files.js sort | The sort toggle gave no direction: clicking the active "Modified" reversed it with nothing on screen to say so, and "Modified"/"Size" start newest/largest first while "Name" starts A to Z. The column headers looked like headers but did nothing, and there was no sort by type. | Fixed: a ▲/▼ mark on the active sort, a tooltip ("Sorted by modified, newest first. Click to reverse."), clickable column headers with aria-sort, and Type sorting. |
| QP-12 | S2 | files.js / files.css below 880 px | Rename and Trash lived only in the preview pane. Below 880 px window width the preview hides, so there was no way to rename or trash at all (and F2 / Delete would open their form in the hidden pane). | Fixed: when the preview is hidden the actions sit in a bar under the list; a ResizeObserver moves them when the window crosses the breakpoint. Checked at a 560 px Files window and at the default 945 px. |
| QP-08 | S3 | files.js `navigate` | `FMList` was awaited without a catch: a rejected call left an unhandled rejection and a frozen list. | Fixed: shown as "Couldn't open folder: …" like other errors. |

## Other apps

| ID | Sev | Where | What's wrong | Status |
|---|---|---|---|---|
| QP-13 | S2 | appwin.js APPS + lucide.js | **The Accounts, Doctor and Archive windows have a blank title-bar icon.** They name `key-round`, `stethoscope` and `archive`, which are not in the bundled Lucide set, so `Lucide.svg` returns an empty svg: a dark empty tile next to the title. Found with a scan of every icon name the JS asks for against Lucide + IC/CIC (only these three were really missing; the launcher hid it with an alias). | Fixed: the three Lucide v0.460 icons added to lucide.js. |
| QP-16 | S2 | music.css `.mzbody` | **Music falls apart in a narrow window.** Its two-column layout (list + 340 px Now playing) collapses on a 1080 px *screen* media query, so a 520-860 px Music window on a normal monitor kept both columns: the list column shrank to ~130 px, the filter chips stacked one per line and the search read "Search yo". | Fixed: the same collapse keyed to the window (`@container dkbody`); stacked, an idle "Nothing playing" card is one line instead of 420 px of empty glass. Checked at 520x360 and 780x600. |
| QP-17 | S3 | files.js crumbs | Shrinking the Files window scrolled the current folder out of the path bar ("/ home /" with "ari" cut off) until the next navigation. | Fixed: the path re-scrolls to the end on resize. |
| QP-15 | S3 | app.js `doctorView` | Doctor's primary button read "9 of 11 passed · run again": a status and an action in one orange button. And if the Doctor call failed, the button stayed disabled on "Checking…" for good. | Fixed: the count sits above the list ("9 of 11 checks passed"), the button says "Run again"; a failed call shows the error and "Try again". |
| QP-18 | S3 | memory.css | Same screen-vs-window mistake as QP-16: Memory collapses its columns on a 980 px *screen* query, so a narrow Memory window kept the 252 px list (and the 344 px detail panel) and cut the 1×/4×/16× speed buttons off the timeline; at 520 px the legend sat on the graph labels. | Fixed: the 980 px rule also keyed to the window; legend hidden below 640 px. Still true: graph labels can pass under the zoom buttons at any size (they are drawn on the canvas). |
| QP-19 | S2 | home.css `.hhero` (Life home) | **The Look swatches cover the greeting.** They sit absolutely at the right of "Good afternoon, Luke." and only drop below it on a 760 px *screen*. With the chat list and a side pane open on a 1600 px monitor the home column is ~590 px, and the swatches sat on top of the end of the name. | Fixed in home.css (looks.css is being edited on other branches): the hero is a size container and the swatches wrap under the greeting when it is under 660 px. Checked at 1600 with Files docked, and with no pane (unchanged). |
| QP-17b | S3 | files.js crumbs | Scrolled to its end, the path bar cut the first visible segment mid-word ("me / ari" for /home/ari). | Fixed: the cut edge fades out. |

Method for QP-16/17/18: every app window set to its own minimum size (WM `minOf`, 520x360 unless the app sets one) and scanned for clipped controls and horizontal scroll; Music, Files and Memory showed problems.

## Still open
| ID | Sev | What |
|---|---|---|
| QP-09 | S3 | The window title is always "Files"; desktop file managers title the window with the current folder. |
| QP-10 | S3 | No drag and drop: files can't be dragged to a folder, to Places, or out to the chat composer. |
| QP-11 | S3 | `fmModText` shows "15:04" for today, "02 Jan" for this year: a bare time with no "Today", in a fixed 24 h format whatever the clock setting (see SH-12 for the clock itself). |
