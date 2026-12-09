# Gateway 0.9.56: Argus apps get no rulebook and no forced tool calls from the gateway

Deployed to `blaze-gateway` on 2026-11-30 (live bundle edit, script content only; bindings kept). The patch
(`gateway-0.9.56.patch`) is against 0.9.55. **Port into the gateway source before the next deploy.**
Goes with Argus Desktop 0.26.5 (docs/MODEL-FIRST.md, docs/LEAN-PROMPT.md).

## How a request counts as Argus
`markArgus(req, body)`: the User-Agent starts with `Argus` (Desktop sends `Argus-Desktop`), or the request carries
`X-Argus-Device` or `X-Argus-Ticket`. The direct lane (`directRelay`) and the cloud tool loop (`loopTurn`) are ticket
lanes, so always Argus. A Cloud run created by an Argus app stores `_argus: 1` in its options, and each step's body is
marked from it. The mark is a Symbol property: object spreads (the retry bodies) keep it, and `JSON.stringify` drops
it, so it never reaches a provider.

## What changes for Argus requests
- `ensureAssistantRules` adds nothing. The apps have their own prompts, and the gateway's rules contradicted them
  ("plain text only" vs the follow-ups line, "you have no memory of your own", "add no suggestions"). 0.9.55's
  3,000-character test stays for other clients; it would have brought the rules back once Desktop's prompt got lean.
- `needsToolCall` returns null and the keyword-gated `claimsDone` returns false. Before, a regex on the user's last
  message (`CMD_ASK`, `FILE_ASK`, `MEMSAVE_ASK`, `SAVE_ASK`, `ACT_ASK`) decided that a turn needed a tool. A reply
  without a call was discarded and retried on another model with `tool_choice` "required" or a forced function.
  That is the keyword routing the apps removed (Mobile 0.55.x, Desktop 0.26.5). The apps keep their own proof checks.
- Unchanged: `refusedTool` (a model saying it can't while the tool is in its list) and every stream and shape check.

Other clients behave exactly as in 0.9.55.
