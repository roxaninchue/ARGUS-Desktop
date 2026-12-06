# Debugging eval

28 small broken apps, 10 languages (Python, JavaScript, Go, C, Rust, Java, Shell, SQL, Ruby, PHP), 21 categories:
startup crash, state bug, encoding, time zones, crash on big input, resource leak, numeric/money, async, closures,
server crash on bad input, memory leak, data race, hang/deadlock, nil crash, memory corruption (ASan), panic,
shell scripting, data bug (SQL fan-out), broken config, performance, regression hunt in git history, flaky test,
log forensics, crash on edge case.

Each case gives the symptom a user would report (crash log, panic, stack trace, "it got slow"). Hidden graders check
behaviour only: the bug is gone (harder inputs than the report), the normal path still works, and every file the user
asked to leave alone is byte-for-byte unchanged.

    go test -tags 'webkit2_41 live e2e' -run 'TestPureDebugSelfCheck' .        # no model: graders fail the bug, pass a reference fix
    ARGUS_E2E_BASE=… ARGUS_API_KEY=… ARGUS_LIVE_PROVIDER=argus ARGUS_EVAL_ONLY=<ids|categories|languages> \
    ARGUS_EVAL_OUT=out.json go test -tags 'webkit2_41 live e2e' -run 'TestPureDebug$' -count=1 -v .

## Results (6 Dec 2026, argus-auto, verify gate and reviewer on)

- Round 1: 26/28. Misses: SQL report (grader too strict on an honest zero row, grader fixed); worker counted JSON `true` as a number.
- Fixes in the app, none in the gateway:
  - The code reviewer checks bug fixes: root cause fixed rather than hidden, every listed case handled, exact type checks (bool is not a number), evidence files untouched.
  - Pure chat: a reply that breaks off mid-sentence or is cut is taken back and the model goes on to finish the task (a turn had ended on `The docstring says "` with no fix made). An empty reply gets one silent retry before an error shows.
  - debugging skill v2: edge inputs and wrong types, keep the feature, leave evidence alone, an applications-and-crashes section.
  - Harness: every protected file is named in the user's message.
- Round 3 (after fixes, run in chunks because of gateway 503s): 28/28. The worker case passed 4 of 4 reruns; the git bisect case passed after the break-off guard.
- The model never called load_skill on these tasks. The app-side reviewer is what moved results, not the skill text.

## Next

- Run all 28 in one go once the gateway is calm, with the gate and reviewer both on and both off, to measure what the app adds.
- Try a weaker model.
