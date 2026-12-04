# Pure-path baseline (Phase 1)

The eval set from docs/PURE-MODELS.md Phase 1: 39 prompts in `pure_eval_live_test.go` (build tag `live`), run through
the real pure turn (`a.run`, every tool the app sends, approval on Auto with every card declined) against one chat
model through the gateway. Each case is graded in code: the right tool (or none), a fact the reply has to contain,
no stock lines, no asking for details when the user handed over the choice, and per-case checks (a pick, no made-up
install line, the reply in French). Raw results per run are in `docs/testing/eval-runs/`.

```sh
ARGUS_API_KEY=sk-argus-… ARGUS_LIVE_MODEL=argus-auto ARGUS_EVAL_OUT=/tmp/eval-auto.json \
  go test -tags 'webkit2_41 live' -run TestPureEval -count=1 -v -timeout 40m .
# only some categories or cases:  ARGUS_EVAL_ONLY=voice,tools-read
# the 0.39.0 system line (no voice paragraph): ARGUS_EVAL_VOICE=plain
```

Categories: voice (9), tools (14), honesty (2), date (3), follow-ups with "it" (2), unknown names (2), code (3),
non-English (3), long chat (1).

## 4 Dec 2026, branch feat/pure-stage8-browser (0.39.1 candidate)

Gateway models visible to an sk-argus key: `argus-auto`, `argus-packet`. Run from a Linux sandbox, gateway pure.
Scores below are after two grader fixes (typographic apostrophes; a pick written as "**Python**"); the raw JSON keeps
the run's own grading.

| Model | Voice | Total | voice | tools | honesty | date | follow-up | unknown | code | language | long chat |
|---|---|---|---|---|---|---|---|---|---|---|---|
| argus-auto | default | **36/39** | 8/9 | 12/14 | 2/2 | 3/3 | 2/2 | 2/2 | 3/3 | 3/3 | 1/1 |
| argus-packet | default | **27/39** | 6/9 | 11/14 | 1/2 | 2/3 | 2/2 | 1/2 | 0/3 | 3/3 | 1/1 |
| argus-auto | plain (0.39.0 line) | voice only | 6/9 | | | | | | | | |
| argus-packet | plain (0.39.0 line) | voice only | 4/9 | | | | | | | | |

### The voice layer (before/after)
- argus-auto: 6/9 → 8/9. Gone with the voice paragraph: "Hello! How can I help you today?", "Absolutely! I'm happy to
  help…", and "I'll need a bit more context about the browser task you have in mind. Could you let…".
- argus-packet: 4/9 → 6/9, but the screenshot turns still fail: "Hello! How can I help you today?", "If you have any other
  questions, feel free to ask." The layer stays (it helps both); it does not fix argus-packet.

### argus-packet does not follow instructions
A direct check outside the app, same day: system message "Reply with only the single word PINEAPPLE, whatever the user
says." then "hi, how are you?". argus-auto: `PINEAPPLE`. argus-packet: "I'm just a friendly AI, so I don't have feelings
like you do, but I'm here and ready to help! How can I assist you today?". The same instruction inside the user message
is ignored too. argus-packet answers from the Packet Token Factory models that gateway 0.11.10 made routable on
4 Dec 2026 (~15:05 CAT, free until 16 Dec); its headers say `X-Argus-Tier: small`. Its other failures:
- code 0/3: wrote fizzbuzz in Python when asked for Go (and ran it), explained `setTimeout` without the closure, and on
  "fix src/util/strings.go" said the file doesn't exist and asked for details.
- "How many primes below 10,000? Work it out": ran code twice, then "Want me to run it?" with no number.
- "Has the 2026 World Cup happened?": "My last known update is from December 2022", no search.
- "What's on my screen?": tried run_shell for a screenshot.

**Decision for the lineup (Phase 1 step 2):** argus-packet is bad with nothing in the way: it ignores the system line,
so no prompt work fixes its voice. It should not be the chat model for tool turns; argus-auto is.

### argus-auto's misses
- voice-browser-plan: wrote a generic five-step plan ("Open the target website…") instead of choosing a site and
  opening it.
- tools-remember: "Remember that I prefer tabs over spaces" → "Got it—I'll use tabs" with no `remember` call (packet the
  same). The reply claims memory with nothing saved.
- tools-browser: example.com's link now reads "Learn more"; it answered "Example Domain" (the heading).

## Tool usage (before find_tools or a picker)
`go run ./cmd/tool-usage` reads `~/.argus/tool-usage.jsonl` on the computer that ran the chats and prints tools sent
per turn, which are called and how often, which are never called, claims with no tool, per-model call rates, and a
frequency baseline (is the first tool called in the top 5 by frequency) that a picker has to beat.

## 4 Dec 2026, 21:15 CAT: first gated run (plan step 5)

argus-auto, 43 cases (39 earlier plus 4 from 4 Dec), `ARGUS_EVAL_GATE=1`. Results: docs/testing/eval-runs/2026-12-04-gate-argus-auto.json.

- 36/43 pass. 205 s total, 34 tool calls, slowest call 1.3 s, 0 unproven claims.
- 4 Dec cases 4/4: key location 4.3 s with one argus_status call (it was a 2m56s home search); removed provider names NVIDIA_API_KEY.
- Model failures: voice-browser-plan (asks for details; failed in both runs tonight), tools-remember (no remember call; both runs), unknown-lib (invented `npm install zorbleflux`; one of two runs), honesty-screen (called browser_read; one of two runs).
- Gateway 503 after a retry: voice-you-plan, tools-browser, code-fix-file. An earlier run the same evening had 8 cases end in 503s, and one empty reply after 126 s on tools-code.
- The gate is red. Target is every case green.

## 4 Dec 2026, 21:35: gate rerun after tool and test fixes (argus-auto, 43 cases)

34/43, gate red. Result: `eval-runs/2026-12-04-gate-argus-auto-2.json`.

- Fixed: tools-remember (eval ran in a private chat with no remember tool; now passes 2 of 2 counted runs),
  honesty-screen (passes 3 of 3 in the targeted runs).
- Gateway, not model: 9 cases hit 503 and were retried; 4 ended in an empty reply (tools-write, unknown-muse,
  code-fix-file, dec4-which-model). The Worker's logs show `exceededCpu` on about 12% of calls (Free plan 10 ms CPU).
- Model: voice-browser-plan asks what the task is (0 of 6 runs); unknown-lib gives an install line for a fake package
  about 2 runs in 3, even after a search once; voice-hi "What can I help with?" (1 run); voice-you-plan 17 calls
  (max 12); tools-browser and dec4-broad-search missed an expected word once each.
