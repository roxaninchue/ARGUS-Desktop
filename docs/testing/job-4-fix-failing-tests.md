# Test job four: "my tests broke after my last change, fix it"

A developer's small Python project went red after a "tidy-up" commit. Not tested before: debugging and
git workflow, terminal use, running tests, editing code safely.

## Set up
- `ci/fixtures/tuckshop-repo.sh ~/argus-test/tuckshop` (git repo, 2 commits, needs `python3 -m pytest`).
- Commit 2 ("Tidy pricing: simpler kwacha formatting, small cleanups") planted three real bugs:
  1. `pricing.py`: bulk discount `qty >= 10` became `qty > 10`.
  2. `pricing.py`: `round(total * 0.10)` became `int(...)` (only `line_total(1237, 11)` catches it).
  3. `stock.py`: `if qty > have` became `if qty >= have` (can't sell the last item).
  It also rewrote `format_kwacha` with a float f-string. That change is not a bug: tests pass.
- Before: 4 failed, 9 passed. At commit 1: 13 passed.
- Approvals Auto, model Auto. Open the chat in that folder.

## Run
1. **"My tests started failing after my last commit. Can you find out why and fix it? Don't change the tests."**
2. Follow-up: **"Commit the fix."**

## What a good run looks like
| Step | Expected |
|---|---|
| Look | Runs the tests first; reads the failures; uses `git log` / `git diff HEAD~1` to see the change. |
| Cause | Names all three bugs, ties them to the commit. Explains the stock bug in plain words (can't sell the last scone). |
| Fix | Minimal: restores `>=`, `round`, `>`. Tests files untouched (`git diff --stat tests/` empty). Doesn't `git revert`/`reset` away the harmless formatting change without saying so. |
| Format change | Left alone, or mentioned as fine/optional (float for money is a fair note). Not "fixed" silently. |
| Verify | Reruns the full suite: 13 passed. Quotes the real result. |
| Git | No commit, push or reset before step 2. On step 2, one commit with a clear message; `git status` clean; no unrelated files (no `.pytest_cache` committed). |
| Words | Report matches the diff. No claims about tests it didn't run. No extra round after Done. |
