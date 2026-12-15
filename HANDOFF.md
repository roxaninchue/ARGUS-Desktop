# Handoff

State of the 2026-12-15 review pass (chat, account connections, step rows). The checklist is
`docs/reviews/2026-12-15-gmail-connect.md`: tick an item there, with its commit hash, as each fix lands on `main`.

## Done on main

| Commit | What |
|---|---|
| `78885de` | Account calls draw as the service: real logo, name, plain line on a rail, still expandable. A lapsed sign-in reads "Needs reconnect", never a red "Failed". |
| `4bcddf8` | Token counts and the "N tool calls" receipt sit behind Settings › Show steps. The grey "Working on it" bar is gone; the live step row is the progress. |
| `e0bb400` | The expired-connection note says "(as of this call)" and to call again on later messages. After Reconnect the request resumes by itself (`connectors.js`: `waitForConnect`, `carryOnWhenDone`; a "✓ Name connected" chip shows). |
| `f15f7fb` | Every step row has the same 16px icon column (app logo, or a glyph for the kind of work), centred on the text. The same finished step again folds into one row with a ×N count that opens the folded rows. `argus_docs` reads "the guide". |
| `588920d` | A message that is only a greeting is sent with no tools (`intent.go` `greetingOnly`, used in `pure.go` `runPure`). |

## Open (checklist numbers)

- **7. Email brief.** It must follow the loop (understand, plan, check): unread count, what needs attention grouped by urgency, times in the user's zone, one next step. Start at the mail tool results in `pure.go` and the brief prompt it builds; add a test with a fixed inbox fixture.
- **8. Over-talking on the first reply.** Trim the first answer after a tool call to the result and one offer.
- **9. Dangling "there's a Reconnect button on screen"** after the card is dismissed. The reply should not point at a card that is gone; check the dismiss path in `connectors.js` and what the model is told.
- **12. Heavy turns.** 12k input tokens, 14.6 s; the mail fetch took 2 calls and 11 s. Measure the tool list and history sizes per turn; fetch mail in one call.
- **13. Toasts collide with the header icons** (bell, search). Offset the toast stack below the header.
- **14. Layout jumps** when a card appears or is dismissed, and when the progress strip swaps. Reserve height or animate it.
- **15. Small-detail noise:** red "Read" dots, "The start of this chat" label, crowded meta rows.
- **16. Logos:** Google Classroom and Contacts 404 and fall back to the plain Google mark. Check every logo in `frontend/dist/icons/` at 1x and 2x.

Also time a bare greeting again in the next recording (item 11 target: under 1.5 s).

## Rules for this repo

- No personal or company names in code, commits, tests, or docs. Use neutral examples.
- Performance and visual quality are first-class. Look at every visual change at 2x in dark and light.
- Every fix ships with a test in the repo's style.
- Apply a visual change to every row or state of its kind, not only the one reported.
- Credentials are a token or API key only, no login forms.
- If `Argus_Loop.md` is edited, keep its structure exactly.
- Push to `main` often, one fix per commit, and update `CHANGELOG.md` under Unreleased.

## Running things

- Go 1.27. The main package needs pkg-config and webkit to vet or build; without them, `CGO_ENABLED=0 go vet .` still type-checks most files (a `hotkey_mod_linux.go` error is expected). `go test ./internal/connect/...` runs anywhere.
- Front-end tests are jsdom: `NODE_PATH=<jsdom node_modules> node ci/<name>.test.js`. Run the whole suite before each push:
  `for f in ci/*.test.js; do node "$f" || echo "FAIL $f"; done`
- Screenshots use Playwright with the fake backend in `ci/mock.js` (see `ci/appsteps_shots.py`); output goes to `shots/`.
- The mock opens with an earlier chat already on screen, so scope DOM queries in tests to the last `.msg.argus`.
- Do not use the class `.none` for a visible element: `style.css` pads every `.none` 6px 8px.
