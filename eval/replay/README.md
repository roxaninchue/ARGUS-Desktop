# Replay tasks

Coding tasks mined from this repo's own history by `cmd/replaytasks`. Each line of `tasks.jsonl` is one task:
start from `base_sha` with `test_patch` applied, change the code (not the tests) so `grader` passes.

- Every task was checked: its `fail_to_pass` tests fail (or don't build) at the base and pass at `fix_sha`.
- `base_result` says how the base fails: `build_fail` (the tests call code that isn't there yet) or `test_fail`.
- `files_changed` and `lines_changed` count the non-test Go files the real fix touched: a rough difficulty.
- The prompt is the commit message as an issue, with code, links and names removed.

Write a task out as a plain tree, with no history after the base:

    go run ./cmd/replaytasks export -repo . -tasks eval/replay/tasks.jsonl -id <id> -dir /tmp/task

Add `-hide-tests` to leave the test patch out and apply it only when grading.

Environment the tasks were validated in: Linux arm64, Go 1.27.5, `-tags webkit2_41`, GTK 3 and WebKitGTK 4.1
headers, Chromium, and a virtual display (`xvfb-run`). Root-package graders need the same; `./internal/...`
graders need only Go.

Regenerate or continue (results are written as they land; `-resume` picks up where a run stopped):

    xvfb-run -a go run ./cmd/replaytasks mine -resume -repo . -tags webkit2_41 \
        -redact <words-file> -out tasks.jsonl -skips skips.jsonl

The words file lists names to keep out of prompts and test patches and lives outside the repo. In a test
patch the module path is written `{{module}}` (export puts the base commit's module path back before applying
it), and the words are replaced on added lines; the scrubbed tests are what validation grades. A patch that
still names someone on a line the base already has is skipped as `test patch names someone`.

## Splits

`splits.json` divides the tasks into train (157), validation (62) and locked test (96), with 17 outsized
fixes (more than 2000 changed lines) kept out of all three. Each set has the same mix of graded package
(root or internal) and base result (build fails or test fails); within each group tasks are dealt by
`sha256(salt + id)`. Rebuild it with:

    go run ./cmd/replaytasks split -tasks eval/replay/tasks.jsonl -out eval/replay/splits.json

The locked set is scored once per claim and never shown to a tuning loop or used to accept an edit. Changing
the salt, the shares or the size limit makes a new split; a claim names the split it was scored on.
