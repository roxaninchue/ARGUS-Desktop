# Gateway 0.9.55: the model sees the whole conversation again

Deployed to `blaze-gateway` on 2026-11-30 (live bundle edit, script content only; bindings kept).
Includes 0.9.54 (held text no longer lands after the tool call). The patch is against 0.9.53.
**Port into the gateway source before the next deploy.**

## 1. Context pruning is now opt-in (`pruneContext`, src/relevance.ts)
Before, every chat request with 3+ earlier exchanges went through a word-overlap filter. Any
message that shared fewer than two rare words with an earlier exchange counted as a topic
"shift", and the gateway deleted all the earlier turns before the model saw them. Reproduced with the
Debian/luke chat: "Will login fail even in Debian" reached the model as the system prompt plus that
one line (10 messages -> 2). That's why Argus had to guess ("You're asking about the su login...
right?") and why it feels like it forgets things. It now runs only when the client sends
`blaze_context: "prune"`. The app has its own long-chat handling.

## 2. No second rulebook on top of the app's (`ensureAssistantRules`)
The gateway inserted ~2.8k chars of "Assistant rules" into every non-code request that had a
system prompt. Several of them contradict Argus's own prompt: "plain text only, no markup" vs the
app's `<<follow-ups: …>>` line, "you have no memory of your own", and "add no suggestions". It now
skips them when the request's system messages are already over 3,000 characters (a full app
prompt). Small clients with no or short prompts still get them.
