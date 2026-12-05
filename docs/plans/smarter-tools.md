# Plan: smarter, faster, provable tool use

Agreed with the owner, 4 Dec 2026. Status per step at the bottom.

## Why

The owner (4 Dec 2026, 20:15 CAT): "find a way to make this … work much smarter with proof of its work, with quick
targeted commands that aren't so random and so broad that it will take ages to run. I need this thing just work and
work well."

What happened that day, live:

- Asked where an NVIDIA key lives, Argus ran `file_search` for `NVIDIA_API_KEY` over every file in `~` (glob `*`).
  It ran for 2m56s, and the key was in the system keychain, which no file search can see.
- Stop didn't end it: the walk never looked at the turn, and the turn waited for the tool.
- Removing a provider's key left its models in the picker: the keychain refused the delete and the error was
  swallowed (fixed in ba94927a).
- Phase 1 eval: argus-auto 36/39, argus-packet 27/39. argus-packet answered a system line asking for one word with a
  stock greeting, wrote Python when asked for Go and ran `run_shell` for a screenshot.

## The principle

Shape the tools, not the prompt. A model reaches for a broad command because a broad command is allowed and costs
it nothing to ask for. docs/PURE-MODELS.md keeps the system line to one short message with no rules in it, so the
levers are:

1. which model gets tool turns (by eval evidence),
2. what each tool accepts and how long it may run,
3. what each result says (facts the next call can narrow from),
4. a check that every claim in a reply matches something that ran,
5. an eval that gates every change.

## Steps

### 1. Route by evidence

- argus-packet is chat only (`Tools: No` in `internal/llm/catalog.go`), so the picker shows it as "Chat only" and it
  gets no tool turns. It comes back when an eval run says so.
- Tool turns go to models that pass the eval; chat-only models stay for chat.

### 2. Every tool is bounded and stoppable

- `file_search`: a time budget (`tools.SearchBudget`, 10 s) and a file budget (`tools.SearchMaxFiles`, 50,000).
  Hitting either returns what was found so far and says where and why it stopped.
- A search or glob listing of a whole home folder or drive with no file filter isn't run. The result names the
  folders that are there, so the next call is targeted (`tools.TooBroad`).
- ripgrep when installed (much faster, skips binary files); the Go walk is the fallback. Same rules for both:
  case-insensitive, hidden files included, `.git`/`node_modules`/build folders skipped, files over 2 MB skipped.
- Every search result ends with a receipt: the folder, files read, seconds, engine, and whether it finished.
- `file_list` with a glob: the same too-broad check and time budget.
- Stop: `pureRunStoppable` wraps every tool call. A tool that looks at the turn ends at once; one that doesn't gets
  1.5 s, then the turn records "Stopped by the user while <tool> was running" and moves on.
- Stop audit (`pure_stop_audit_test.go`): run_shell, run_code, git (a hook) and install_tool are each started on a
  30 s process and stopped 300 ms in, called without the backstop. Each returned in about 0.31 s and its process
  was gone. fetch_page and web_search drop the request at Stop (0.3 s). The browser runs on the turn's context;
  its tests drive a fake page, so the backstop covers it until a real-browser test exists. Memory and file reads are
  local and finish in milliseconds. The old agent path's http_request and download now carry the turn's context too.

### 3. Argus knows itself (done)

One `argus_status` tool answering questions about Argus from Argus: which providers have keys and where each lives
(keychain, keys.json, environment), the chain, the default model, versions, last key sync. "Where's my NVIDIA key?"
becomes one call.

Built (`pure_status.go`): read-only, no card, takes no arguments. It reports the version, this chat's model, the
chain, each provider with a key and every place it is stored now (system keychain read past the cache,
~/.argus/keys.json, old config.json, an environment variable, with a note that Settings can't remove an env var),
extra keys, when each last changed, providers with no key (and when one was removed), and the last key sync. Key
values are never in the result (tested).

### 4. Proof of work in every reply (done)

- Each reply ends with a compact receipt: commands run, exit codes, files changed.
- A claim check before the reply goes out: "I ran it", "it's fixed", "the file says" must match a tool call in the
  turn; when one doesn't, Argus does the work or marks the claim unverified. `cmd/tool-usage` already counts these
  claims after the fact; this moves the check into the turn.

Built (`pure_receipt.go`): the receipt rides on the turn's done (and stopped) event and opens under the reply; the
claim check lists each unbacked claim with what was missing. It marks rather than retries: a second model call to
"do the work" would be a prompt rule, and the pure-models rules keep those out. Neither is sent to the model.

### 5. The eval is the gate (every change)

- Add 4 Dec's failures as cases: find where a key lives, a broad search, Stop mid-search, a removed provider.
- Grade speed: tool calls per task and seconds to answer, not only right or wrong.
- Targets: argus-auto 39/39, no tool call over 10 s without saying so, zero unproven claims. Nothing ships that
  lowers a score.

## Needs the owner

- `go run ./cmd/tool-usage` on his machine, so the budgets come from real usage.
- Retry Remove on NVIDIA NIM with the ba94927a build and report the message.

## Status

| Step | State |
|---|---|
| 1. Route by evidence | Done (Unreleased) |
| 2. Bounded, stoppable tools | Done (Unreleased); real-browser Stop test still owed |
| 3. argus_status | Done (Unreleased) |
| 4. Proof of work | Done (Unreleased) |
| 5. Eval gate | Built (Unreleased); gate fails today: 36/43, see docs/testing/pure-baseline.md |

## 4 Dec 2026, 21:40: bots on the same footing; gate still red

Bots now use the pure rules (bots_pure.go). The gate's biggest cause of failure tonight is the gateway hitting
Cloudflare's Free-plan CPU limit. Next: decide on Workers Paid (or cut the gateway's CPU per call), then rerun; then
voice-browser-plan and unknown-lib, by tool shape only.
