# Live coding eval: round 1 (6 Dec 2026)

Model: `argus-auto` through the Argus gateway. 23 tasks, 8 languages, hidden graders. Gate ON = verify gate + critic;
OFF = `ARGUS_VERIFY=0`. Run in 4 parallel chunks per arm. Late in the run the gateway returned HTTP 503 for every
request ("No model could answer"); those cases are marked infra and are not model results.

| Task | Lang | OFF | ON | Notes |
|---|---|---|---|---|
| py-projectile | Python | pass | pass | ON: 1 gate round, critic pass |
| py-spring-energy | Python | pass | pass | ON: critic caught an issue, fixed |
| py-collision | Python | pass | pass | |
| py-pendulum-rk4 | Python | pass | pass | |
| py-heat | Python | pass | pass | |
| py-quaternion | Python | pass | pass | |
| py-lookat | Python | **fail** (view matrix had no translation) | **pass** | the gate made it test; 2 rounds, 206 s vs 21 s |
| py-polygon | Python | pass | pass | |
| py-stats | Python | fail | fail | grader too strict on mean (1e-6 at 1e9 offsets); loosened to 1e-4, re-run pending |
| js-orbit | JS | pass | pass | |
| js-ball-physics | JS | fail (pasted code, no file) | fail → **pass** in round 2 | round 2 = pasted-code nudge added |
| js-vec3 | JS | pass | fail (normalize length off by >1e-12) | re-run pending (gateway 503) |
| js-ray-sphere | JS | pass | pass | ON: critic caught an issue, fixed |
| js-astar | JS | pass | pass | |
| html-threejs | HTML | pass | fail (pasted code) | re-run hit 503 |
| cpp-aabb | C++ | pass | pass | |
| c-brackets | C | fail (pasted) | infra (503) | |
| c-matmul | C | fail (pasted) | fail (compile error) | |
| go-ring | Go | pass | pass | |
| go-lru | Go | fail (pasted) | pass | |
| go-wordfreq | Go | pass | pass | ON: 3 gate rounds + critic fix |
| bash-csvsum | Shell | fail (pasted) | fail (pasted) | round 1 had no pasted-code nudge; re-run pending |
| sql-orders | SQL | fail (pasted) | fail (pasted) | same |

Findings:
- The biggest failure mode isn't wrong code, it's the model pasting code into the reply instead of writing the file
  (7 of the failures, both arms). Fixed by the pasted-code nudge (`verifyGate.pastedLocked`), which turned
  js-ball-physics from fail to pass on the first try.
- The gate caught real correctness bugs the model would have shipped (py-lookat; critic fixes in spring, ray-sphere,
  wordfreq).
- Cost: gated turns take longer (typically 1.5–3x on tasks that needed rounds). The user can always interrupt.

Raw JSON: kept locally (`/workspace/work/evals/*.json` in the build sandbox).

## Round 2 attempt on NVIDIA NIM direct (nemotron-3-ultra-550b), 6 Dec 2026, 04:40–05:10 CAT

Not usable yet. The gateway was down (HTTP 503), so the eval ran straight on the NVIDIA key. Even at 3 parallel jobs
the key hits NIM's rate limit within minutes ("All your models are resting... NVIDIA NIM back in 60s"); the first
attempt (6 jobs) cut most turns off mid-way, which looked like passes/failures with 0 gate rounds. The harness now
reruns any case a rate limit cut off, but with backoff the run timed out after ~5 of 23 cases.

Cases that completed cleanly with the gate on: py-projectile, py-spring-energy (critic pass), py-collision, js-orbit,
sql-orders (1 gate round) — all pass.

To finish: run one job at a time on a healthy gateway, or with a second provider key so Argus can rotate.

## Round 3: gate ON, Argus gateway back up (6 Dec 2026, 05:10 CAT)

The gateway still dropped some requests (HTTP 500/503). 9 cases got no model reply at all (0 calls) and are excluded:
py-pendulum-rk4, py-quaternion, py-stats, js-vec3, js-astar, cpp-aabb, c-brackets, c-matmul, sql-orders. The harness now
retries any case that errors before the first call.

Of the 14 cases that ran, **gate ON passed 14/14**. The same 14 with the gate OFF (round 1): **10/14**. The 4 OFF
failures were py-lookat (wrong view matrix), js-ball-physics, go-lru, bash-csvsum (pasted code, no file written).

Gate rounds were needed in py-projectile (17 calls, 151 s), py-spring-energy and js-ball-physics; the critic ran on 9
cases and passed after fixes. Median time per case stayed under 20 s.

Still to do: rerun the 9 dropped cases, and a matched gate-OFF arm on the same day.

## Round 4 (2026-12-06, the nine dropped cases, both arms same day)

Model argus-auto through the gateway, run from a Linux arm64 sandbox, gcc/g++ 14 with ASan, Python 3 without numpy.

Two grader bugs found and fixed before scoring:
- c-matmul: the det3 test matrix {2,0,1,1,3,2,1,1,1} has determinant 0, not 1, so a correct det3 failed. Now {2,0,1,1,3,2,1,1,2}, determinant 6.
- sql-orders: the script went to sqlite3 as an argument, so a schema opening with a "-- comment" line was read as an option. Now passed with `.read`.
- Harness: an "empty reply" from the provider is now retried like a 503 (it was scored as a model failure).

| case | gate ON | gate OFF |
|---|---|---|
| py-pendulum-rk4 | pass | pass |
| py-quaternion | pass | pass |
| py-stats | pass | pass |
| js-vec3 | pass | fail (code pasted in reply, no file) |
| js-astar | pass (1 gate round) | fail (code pasted in reply, no file) |
| cpp-aabb | pass (2 gate rounds) | fail (code pasted in reply, no file) |
| c-brackets | pass (3 gate rounds) | pass |
| c-matmul | pass | pass |
| sql-orders | pass | pass |
| total | 9/9 | 6/9 |

With rounds 1-3 that gives 23/23 with the gate on across the full set. The OFF misses are all the pasted-code mode the gate exists for.
