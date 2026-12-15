# Review checklist: browser navigation benchmark (2026-12-15)

Found in the 35-minute screen recording of the browser test run and in the headless benchmark reruns (ten cases,
per-case time bars). Each box is ticked in the commit that lands its fix on main, with that commit's hash beside it.

## Hangs and missing browser abilities

- [x] 1. JS prompt hung: the click that opens alert, confirm or prompt waited on DevTools and the dialog sat on screen; answer it on open, say what it said, and let browser_type answer a prompt. `9cdc51b`
- [ ] 2. iframe editor (TinyMCE) took about 14 minutes: read, click and type don't reach inside frames, so the agent left the browser for shell scripts, Playwright, page downloads and OCR while the browser view never changed. Make read, click and type frame-aware.
- [ ] 3. Drag and drop has no tool: the agent drove a separate Chromium from the shell and checked the result with OCR and pixel diffs. Add a drag tool (CDP Input.dispatchDragEvent with a mouse fallback).
- [x] 4. A failed navigation waits the full 15 s load wait, then the read fails on a null scrollHeight: fail fast on a navigation error and make the read script null-safe. `f2bd966`
- [x] 5. Swipe and scroll return after 0.01 s with no wait for lazy content (infinite scroll took 61 s and 13 calls): settle on DOM quiet after a scroll. `797fd98`
- [ ] 6. Google Flights: the form was never filled (origin stayed Ndola, round trip, no date), the agent said the page was "still loading" and fell back to web search with no answer after about 3 minutes.

## Agent instincts and honesty

- [x] 7. problem_user test: every product showed the same dog photo, and the agent said "all product listings are fully rendered with no broken elements". Flag repeated or broken images in the page read so a wrong page is visible to it. `e31c285`
- [x] 8. Checkout added the Bolt T-Shirt instead of the Bike Light (wrong Add to cart); it caught it only at the overview. A click result should say which item changed (cart count, button text) so a wrong click shows at once. `57f5951`
- [x] 9. Verification overreach: minutes of OCR, crops, thresholds and "proof screenshots" after the DOM already confirmed the result. Trust the DOM check and stop. `aaa2e1f`
- [x] 10. A simple page read (status_codes dead-end) ran a Python script first instead of browser_read. `aaa2e1f`
- [x] 11. The dead-end turn failed with a 400: 56,561 prompt tokens against a model with a 32,768 limit. Fit the prompt to the routed model's context, or route to a larger one. `5d03c3f`
- [x] 12. The task note was printed in full in the chat before the first action (dynamic loading test): keep the plan internal. `d4314b0`

## Speed

- [ ] 13. Model round trips (about 3.5 s each) dominate; browser actions take 0.2 to 0.6 s. Fold the page content into open and click results so a follow-up browser_read isn't needed, and batch clicks into browser_steps.
- [ ] 14. local-read took 7.3 s and 2 calls against a 6 s, 1-call bar.
- [x] 15. Gateway returned 503 on argus-auto in 3 of 18 runs (drag-drop failed twice, injection once). Retry once within the turn before failing. `627395d`

## Errors and look

- [x] 16. Outage card repeats "Argus can't reach Argus" eight times and Retry didn't recover for about 4 minutes. One plain line, one Retry, attempts behind Details, and copy that names the gateway, not "Argus". `fc1a66d`
- [x] 17. Raw tool JSON (browser_watch arguments) and whole Python scripts drawn inline in the chat; collapse them behind the step row. `0c11e98`
- [x] 18. Long runs of "Ran a Python script" and red "Failed" rows during the iframe and drag work read as broken; group repeats and use a calm tone for a step that was retried. `d0a82f1`
- [x] 19. The model chip changed mid-session (auto to a small model) with no note, and the small model then hit its context limit (see 11). `ce98607`

## Rerun

- [ ] 20. Rerun all ten cases until each meets its bar; record times here.

## Added 2026-12-15 (evening)

- [x] 21. Start desktop on Ubuntu failed on apt's lock while the dev tools were still installing: one install per rootfs at a time, the desktop waits for its turn. `55822fa`
- [ ] 22. Check every distro's desktop end to end (alpine, ubuntu, debian, fedora, arch) with TestTermDistrosDesktopLive; the run was stopped before it finished.
- [ ] 23. Downloads button on the rail: what is downloading and installing, with progress, size, speed, time left, Stop and recent finished items, in a professional look. Reusable for songs and videos later. Go side started on branch wip/downloads; the panel (osdownloads.js), the distro download wiring and tests are not done.
- [ ] 24. Turn find_tools on (pureLookupOn) and move the heavy, rarely used tools behind it: documents, secure forms, the extra browser controls, views and programs. Chat keeps shell, files, web, accounts and the basic browser.

