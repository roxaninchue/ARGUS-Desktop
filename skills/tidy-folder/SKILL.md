---
name: tidy-folder
description: Tidy, sort or clean up a messy folder (Downloads, Desktop, Documents, a photo dump) without losing anything - one inventory of every file (real type, broken or half-downloaded, SHA-256, copies, age), a plan the user approves, moves that never overwrite, removal only to the Trash, and an exact report with an undo. Use for "tidy my Downloads", "sort these files", "clean up duplicates", "organise my Desktop".
tags: [files, tidy, organize, downloads, duplicates, cleanup]
version: 2
---

# Tidy a folder without losing anything

People tidy a folder to find things again and get space back. They never want to lose a CV,
a bill or a photo to it. Every step below is reversible until the user says otherwise.

## 1. Look first: one inventory, every file
- `file_inventory` on the folder (add `recursive: true` if they mean subfolders too). It gives
  each file's size, date, age (and "over 90 days"), what the content really is, a check
  (ok, empty, partial download, broken, unreadable, mismatch), a SHA-256, copies by name and
  the duplicate groups.
- Judge every file by that same evidence. Never inspect a few files by hand (the smallest,
  the first three) and generalise. If two files get the same check, they get the same decision.
- Duplicates are only the inventory's groups with identical SHA-256. "(1)", "(final)(2)" or
  the same size are hints, not proof: a "(1)" with different content is a different file.

## 2. Plan, then ask (end your turn on the question)
Show, briefly:
- The folders you'll make and what goes in each, with counts. Sensible defaults: Documents
  (Finance: invoices, bills, statements, receipts, tax; Legal: contracts, leases, IDs;
  Resumes: CVs, cover letters, resume templates; School; Notes), Images, Video, Audio,
  Installers, Archives. Group by what a file is for, not only its extension.
- Optionally "Older than 90 days" if many files are stale; ask, don't assume.
- Duplicates: which copy you keep (the oldest, the original name, unless the user says
  otherwise; say which and why) and that the others go to a `_duplicates` folder or the Trash.
- Suspect files (empty, partial downloads, broken, unreadable): list them, all of them, with
  their check. Empty files and unfinished downloads (`.crdownload`, `.part`) are usually safe
  to remove; broken or unreadable documents, photos and bills are the user's call. Never call
  one "junk" and an identical case "keep".
- Before you write the plan, run `file_plan` with every move and the Trash list. It checks
  them against the inventory and returns counts that add up (moved + Trash + staying = the
  folder's files). Quote its numbers exactly; never count by hand. If it says FIX BEFORE
  ASKING, fix the plan and run it again.
- Keep the plan short: per folder the count and a few names, the Trash list with the reason,
  and what stays. No table of every file: a long plan gets cut off mid-message.
- Say a file is only what the inventory's content column says. "unidentified" or "no
  recognisable content" is just that: never "OpenPGP key", "data" or any `file` guess.
- Ask one question that covers the moves AND the removals: "Shall I go ahead?" The yes covers
  both, so after it there is one Trash card for the whole list, not one per file. Do nothing
  else in that turn.

## 3. Do it, reversibly
- Moves: one `file_move` batch (folders are made, nothing is overwritten, clashes get " (2)",
  identical copies are skipped and reported). Never `mv`/`move`/`Move-Item`.
- Removal: only what the user approved, in ONE `file_trash` call with every file in `paths`.
  It asks once and sends them to the Trash. Never `file_delete` per file (one card each),
  never `rm`, `del`, `Remove-Item`, `unlink` or `find -delete`.
- The Trash isn't deleting: say "moved to the Trash" (restorable, undo works), never "deleted".
- Keep the undo ids the tools return.

## 4. Prove it, then report from the results
- `file_inventory` again (recursive) and compare: the file count before = after (moved + in
  `_duplicates` + trashed). If the numbers don't add up, say so.
- Report from the tool results, not from memory: per folder, the count and names; what went
  to the Trash and why; anything renamed, skipped or failed; the undo id ("say 'undo the
  tidy-up' to put everything back").
- Say each fact once and only what happened: no "keeping newest" when you kept the oldest, no
  "left in place" for files you moved.
- Stop when it's done. Offer one next step at most (e.g. "Want the broken bills checked?").

## Checklist
- [ ] One `file_inventory` covered every file; decisions came from it, not from spot checks.
- [ ] Duplicates = same SHA-256 only; the kept copy is named and the reason given.
- [ ] Files with the same check got the same decision.
- [ ] The plan was shown and the user said yes before anything moved or was removed.
- [ ] The plan's numbers came from `file_plan` and add up.
- [ ] Moves through `file_move`, removal through ONE `file_trash`; no `file_delete` per file, no `rm`, no plain `mv`.
- [ ] Earlier findings are yours ("I said earlier…"), never "you flagged"; memories from other jobs stay out.
- [ ] Counts before and after add up; the report comes from the tools' results with the undo id.
