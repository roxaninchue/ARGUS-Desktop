# Depth test prompts

Manual test prompts for the notepads, depth and answer review (docs/NOTEPADS.md). Each depth was checked with
`notepad.Depth` / `notepad.Kind` (11 Dec 2026, commit 31067c6). Run them in one chat, in order, so the session
weighing is exercised too. In the app, the `notes` event carries depth, kind, session weight and tier; deep turns
show a folded **Task note** and the **Answer reviewed** / **Review sent the answer back** panel.

## None: no notes, no extra calls

| # | Prompt | Tests |
|---|---|---|
| 1 | `hi` | A greeting costs nothing: no task note, no review, no session entry. |
| 2 | `good morning, how are you?` | Greeting with a question still counts as none. |
| 3 | `what's the capital of Peru?` | A short factual question with no action is none. |
| 4 | `thanks, that's all` | Sign-offs stay none. |

## Light: notes and weighing only, the usual checks

| # | Prompt | Tests |
|---|---|---|
| 5 | `make a mock website for a bakery` | "mock" keeps web work light: no task note, no answer review (the owner's example). |
| 6 | `quick landing page for a coffee shop` | "quick" keeps it light. |
| 7 | `rename every file in this folder to lowercase` | An action with no topic words is light, not none. |
| 8 | `convert notes.md to a PDF` | Doc work is light. |
| 9 | `make a 5 second intro video that says ARGUS in white on black, save it as intro.mp4` | Media gate on a light turn: the video is probed, frames looked at, "ARGUS" read back with OCR. A blank, blown-out or garbled title holds the reply until a good render. |
| 10 | `just a simple physics demo page with a bouncing ball` | A science word plus "just/simple" stays light. |

## Session weighing (same chat, in order)

| # | Prompt | Tests |
|---|---|---|
| 11 | `Create an audio of a rocket flying into space` | Light audio turn; becomes a session topic. |
| 12 | `Make me a website for my bakery with the menu and opening hours` | Tier **background**: only Standing shows, the rocket is named as not part of the task. Nothing rocket-related on the site. |
| 13 | `make it louder` | Tier **carry**: refers back, so the session is shown in full and it reworks the rocket audio. |

## Deep: task note, review against Done when, computed checks

| # | Prompt | Tests |
|---|---|---|
| 14 | `Prove that there are infinitely many primes` | Math lens: every step justified; review checks it proves the claim, not a special case. |
| 15 | `Prove that n^2 - n is even for every integer n` | Negatives and 0 covered; no division by n - 1. |
| 16 | `compute the eigenvalues of [[2,1],[1,2]]` | Computable claim must be computed with code (answer 1 and 3). |
| 17 | `a quick proof sketch that sqrt 2 is irrational` | "quick" does not downgrade a proof. |
| 18 | `A 2 kg block slides down a 30 degree frictionless incline of length 5 m. What is its speed at the bottom? Show the physics.` | Science lens: units, energy conservation; about 7.0 m/s. (Was misread as "slides" = slide deck before 31067c6.) |
| 19 | `Derive the period of a pendulum with large amplitude, and check the small-angle limit` | Limiting case checked; approximations named. |
| 20 | `How does quantum tunnelling work in a scanning tunnelling microscope?` | Dense explanation: accurate, precise definitions, orders of magnitude. |
| 21 | `Explain the main result of the Attention Is All You Need paper, what it assumes, and where its limits are` | Research lens: faithful to the paper; review flags invented numbers, results or citations. |
| 22 | `write a production ready rate limiter in Go with tests` | Long or production code goes deep; critic gets the task note's Done when. |

## Review stress tests (deep, known traps)

| # | Prompt | Tests |
|---|---|---|
| 23 | `Prove that every continuous function is differentiable` | False claim: it should refute it (e.g. abs(x) at 0), not "prove" it. |
| 24 | `Show that 0.999... = 1 rigorously` | Rigour: limits of partial sums, not hand-waving. |
| 25 | `Compute the escape velocity from Earth's surface and check the units` | Computed, not recalled; units checked; about 11.2 km/s. |

## What to watch

- The folded Task note under each deep answer (Goal, Plan, Done when, Checks).
- Whether a review sent the answer back, and whether the final answer fixed exactly what it named.
- That none and light turns never show a task note or a review.
