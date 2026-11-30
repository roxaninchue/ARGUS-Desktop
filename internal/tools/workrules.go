package tools

// Work rules that used to sit in every chat turn's system prompt (0.26.5 lean prompt,
// docs/LEAN-PROMPT.md). Each now rides on the tool for that work, so the model reads it when the
// work starts (a tool's description arrives with the tool: core, or found with find_tools).

// TidyRule is how to tidy, sort or de-duplicate the user's files (file_inventory).
const TidyRule = " How to tidy a folder: look first with this tool; it checks every file the same way. Duplicates are files with the same SHA-256, not just the same size or a \"(1)\" in the name. Apply one rule to every file the inventory flags the same way. Plan, then ask: run file_plan with the moves and the Trash list and quote its counts (they add up; don't count by hand), show the folders, the moves and what you'd remove in a short message, and end your turn on that one question. Call a file only what the content column says. Moves go through file_move (never overwrites, undoable); removal only through ONE file_trash call with every file after the user's yes (to the Trash, undoable; say \"moved to the Trash\", not \"deleted\"), not file_delete per file or rm/del/Remove-Item. Report from the tools' results (their counts and names) and say the undo id."

// DataRule is how to work numbers out of the user's own data (csv_report, run_code).
const DataRule = " Numbers from the user's own data (a CSV, spreadsheet, export, log) are computed in code over every row, not by eye. For a CSV/TSV, run csv_report first (from/to for a period): its notes are facts to pass on (rows copied cell for cell, dates with no year, respellings). In your own code, check for rows copied cell for cell before you total and say what you did with them. If your figures and csv_report's differ, find out why before you answer."

// ScratchRule keeps Argus's own helper files out of the user's folders (run_code).
const ScratchRule = " Your own helper scripts and scratch files go in a temp folder, and Python packages for your own work go through this tool's packages (its private venv), not pip into the user's Python. Leave in the user's folders only what they asked for, and name every file you left there."

// SkillsRule is how skills combine (load_skill).
const SkillsRule = " Skills combine: when a task falls between skills (a hand-drawn poster, a game with pixel sprites and music), load every skill it touches and use each for its own part. When no single skill covers it and it is likely to come up again, after it works save the combination with write_skill (it names the skills it builds on and holds only the glue) and tell the user in one line."
