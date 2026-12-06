---
name: debugging
description: Find and fix the root cause of a bug, crash, failing test, wrong output, build error or "it worked yesterday" - systematically, with a reproduction, one hypothesis at a time, and a regression test. Use whenever something is broken or behaves unexpectedly.
tags: [code, debugging, errors, testing, troubleshooting]
version: 2
---

# Debugging

Rule zero: don't guess-and-patch. Reproduce, locate, understand, fix, prove.

## 1. Reproduce

- Get the exact symptom: full error text and stack trace, command run, input, expected vs. actual, OS, versions, when it started.
- Reproduce it yourself with the smallest command (`go test ./pkg -run TestX`, `pytest tests/test_x.py::test_y -x`, `npm test -- -t "name"`, a curl call). Save it as a script if it takes more than one step.
- If you can't reproduce: collect more (logs, env vars, config, data), compare environments, check whether it's intermittent (run it 20×).

## 2. Read the evidence

- Read the error bottom-up: the first frame in *your* code is usually the place; the message usually says what's wrong. Search the exact message in the codebase (`grep -rn`) and on the web (in quotes) if it comes from a library.
- Check what changed: `git log --oneline -15`, `git diff HEAD~3`, lockfile changes, dependency upgrades, config, environment, data.
- Regression with a known good commit? `git bisect start; git bisect bad; git bisect good <sha>; git bisect run <test-cmd>`.

## 3. Narrow down

- Form one hypothesis at a time and a test that would disprove it. Write them down.
- Halve the search space: comment out / short-circuit half the pipeline, feed known-good input midway, check intermediate values.
- Add temporary logging at boundaries (input, output, branch taken) with clear prefixes (`DEBUG:`), or use a debugger (`dlv test`, `python -m pdb`, `node --inspect`, browser devtools).
- Usual suspects: nil/undefined, off-by-one, wrong types/units, stale cache or build artefacts (clean and rebuild), async ordering/race (`go test -race`), time zones and DST, encoding (UTF-8/CRLF), path separators on Windows, permissions, env differences between shells/CI, version mismatch.

## 4. Fix

- Fix the cause, not the symptom (no `try/except: pass`, no retry loops hiding a bug, no "sleep 2").
- Smallest change that makes the reasoning true; keep unrelated cleanups for later.
- Write a regression test that fails before the fix and passes after. Run the whole relevant suite.
- Test the edges the user named one by one, then the ones next to them: empty input, a single item, very large input, null/None, the wrong type that still "works" (JSON `true` or `"2"` where a number belongs; in Python `bool` is an `int`, so check `isinstance(x, bool)` first), duplicates, unicode, spaces in names. A guard that lets a wrong type through is not fixed.
- Keep the feature: never make the crash go away by removing the code path, swallowing every error, or returning a constant. The normal case must still give the same answer as before.
- Leave the user's evidence alone: logs, crash dumps, data files, tests and anything they said not to touch stay byte-for-byte as they were. Fix the code (or the one config they asked about).
- Remove the temporary logging.

## 5. Report

Tell the user in a few lines: **cause** (one sentence, plain words), **fix** (file and what changed), **proof** (test/command output), and anything left at risk. If you stopped without a fix, say what you ruled out and the next best hypothesis.

## Applications and crashes

- **Crash log or stack trace**: the line in the user's code nearest the bottom is where to start; reproduce with the same input before editing.
- **Server dies on bad input**: validate at the edge and answer an error (400 + message) instead of throwing; then check a good request still works after a bad one, with the server still running.
- **Hang / freeze**: look for unbuffered channels or locks waited on by their own sender, `await` inside `forEach`, and loops whose exit never comes; reproduce with a timeout.
- **Memory grows until killed**: find the collection that only grows (cache, map, listeners); bound it (LRU, TTL) instead of deleting it.
- **Native crash (C/C++)**: build with `-g -fsanitize=address,undefined` and run; it names the bad read or write.
- **Too many open files / connections**: close with `with`/`defer`/`finally`; never keep handles in a list.
- **Wrong only in some places**: time zone (`TZ=...`), locale/encoding (`LC_ALL=C`), hash order (`PYTHONHASHSEED`), CPU count.
- **Data report totals too high**: joins that fan out (one row per item × payment); aggregate each side before joining.

## Environment-specific tips

- **CI only**: read the full job log; compare tool versions; reproduce with the same OS image or container; check secrets/env vars and case-sensitive paths (Linux) vs. Windows paths.
- **Frontend**: browser console + network tab; check the built file actually changed (cache); test with extensions off.
- **Performance bug**: measure first (`time`, profiler, `pprof`, Lighthouse), change one thing, measure again.
- **Works on my machine**: diff `env`, versions (`node -v`, `go version`), config files, and data.

## Checklist

- [ ] Reproduced with one command before changing code.
- [ ] Root cause stated in one sentence and confirmed by evidence, not a guess.
- [ ] Regression test fails before the fix and passes after; full suite green.
- [ ] Edge inputs tried, including wrong types that slip through; normal case unchanged.
- [ ] Logs, tests and data the user didn't ask to change are untouched.
- [ ] Temporary logging removed; the user told cause, fix and proof.
