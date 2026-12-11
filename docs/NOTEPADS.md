# Notepads, depth and the answer review

Status: on `main` (11 Dec 2026). Code: `internal/notepad`, `internal/review`, `internal/mediacheck`, `pure_notes.go`,
`pure_mediagate.go`; UI in `frontend/dist/app.js` (`task_note`, `review` events).

## What the owner asked for

> Two students, two notepads. One notepad is for the turn, the current task; the other is for the whole session.
> They dump notes inside the turn, but after every dump they do one pass for a short summary of exactly what they plan
> to do. The session gets the same: a summary, not the whole dump. Weigh how much the session notes affect the turn
> notes, and how much both affect the output: a rocket sound earlier in the chat must not make the next website a
> rocket website. And checks that go beyond syntax: logic tests and checks that fit the task itself.

Later in the same conversation: not case-specific. It has to work for proofs, physics, dense technical theories and
papers, so Argus with a strong model can do serious work. And simple tasks (hi, a mock website) must not pay for it.

## The pieces

| Piece | Where | What it does |
|---|---|---|
| Turn pad | `notepad.Turn` | The request, every tool step and its result, every check that held the reply. Its summary is the **task note**: Goal, Kind, Plan, Done when, Checks. |
| Session pad | `notepad.Session`, `~/.argus/notepads/<chat>.json` | One entry per finished turn. Its summary is **Standing** (what holds for every task), **Topics** (what earlier tasks were about), **Open**. Private chats keep it in memory only. |
| Weighing | `notepad.Weigh` | How far the session may reach into this request: refers back (+), opens on "it"/"that" (+), shared words (+), same kind of work (+), a different kind with nothing pointing back (−), brings its own subject (−). **carry** ≥ 0.6, **consult**, **background** < 0.3. Background shows only Standing and names earlier topics as not part of the task. |
| Depth | `notepad.Depth` | **none**: greetings and chit-chat, nothing extra. **light**: ordinary work and anything "mock", "quick", "rough", "simple": notes and weighing, no extra model calls in the turn. **deep**: proofs, derivations, math, science, papers and theories, rigour or verification asked for, long specs. |
| Task note pass | `pure_notes.go` `plan` | Deep turns only: written before the first step, and again (at most twice) when a check or review holds the reply, from the new notes. |
| Answer review | `internal/review`, `pure_notes.go` `review` | Deep turns only, once every file is green: a no-tools call judges the reply against the request and the task note's Done when, with the turn's evidence, through a lens for the kind of work (math, science, research, code, media, web, doc). Defects come back with where, what, the fix and the check that settles them. At most two rounds; no verdict means the reply stands. |
| Media evidence | `internal/mediacheck`, `pure_mediagate.go` | A video, picture or sound a command or write made this turn is probed, its frames sampled and looked at (flat, blown out, a white slab glowing into its surroundings), the text the request named read back with OCR, and sound measured (silent, mostly silence, clipping). Problems hold the reply like a failing test. |
| Rubric for the code critic | `pure_review.go` | The existing critic also gets the task note. |

Manual prompts for every depth: docs/DEPTH-TEST-PROMPTS.md.

## Running the tests

```sh
go test -tags webkit2_41 ./internal/notepad ./internal/review ./internal/mediacheck
go test -tags webkit2_41 -run 'TestNotes|TestMediaGate|TestEvidenceAndRubric' .
NODE_PATH=<dir with jsdom> node ci/notes.test.js
```

The package's other tests keep the notepads off (`pure_notes_off_test.go`), because they script the model's replies
one by one and the notepads make their own calls.

## Not done yet

- A live eval of deep turns against a real model (proofs, derivations, paper explanations), scored with and without
  the review, like `docs/verify-gate-eval.md` did for code.
- Harness²-style learning across tasks: keeping what a review caught as lessons the next task of the same kind starts
  from.
- 3D round trips (scene → code → scene) as evidence the way media has it.
