# Gateway 0.9.54: held text no longer lands after the tool call

Deployed to `blaze-gateway` on 2026-11-30 by editing the live Worker bundle (script content only;
bindings, secrets and settings kept). `/health` reports 0.9.54.
**Port this into the gateway source before the next deploy, or the next deploy undoes it.**

## Cause of ")Skip", "arke", "fine."
`markupGuard` (src/markup.ts, `MarkupFilter`) holds back the end of a line it can't decide on yet:
a `<` with no `>` within 40 chars, a trailing `[`, an unclosed `[[` chip, or a short run at a line
start (possible ``` fence). It only released that text in `finishChunk`, i.e. on the chunk with
`finish_reason`. In a tool turn that chunk comes after the `tool_calls` chunk, so the held tail of
the last sentence arrived after the tool call and the app glued it onto the step. `passThrough`'s
`LeakFilter` did the same with a held `<…`. Reproduced offline on the live 0.9.53 bundle: 1,078
of 3,000 fuzzed tool turns put text after the call. With the fix: 0, and the final text is
byte-identical to 0.9.53 for every input without tool markup.

## Change
- `markupGuard`: a chunk carrying `tool_calls` never takes the fast `ShapeBook` path. Before it,
  the filter's held text (`mf.end()`) plus any content in that same delta is sent as its own
  content chunk; the tool_calls chunk goes out without content.
- `passThrough`: same rule for the fast path; on a native `tool_calls` delta (not while tailing a
  text tool call) the `LeakFilter` hold is flushed into that delta's content first.
- `VERSION = "0.9.54"`. Full bundle diff: `gateway-0.9.54.patch`.
