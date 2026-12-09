// Unreleased (the owner, 9 Dec 2026): a long answer's closing words show below its card, not inside it.
// node ci/foldclose.test.js
const fs = require("fs"), path = require("path");
global.window = {};
new Function("window", "document", fs.readFileSync(path.join(__dirname, "..", "frontend", "dist", "md.js"), "utf8"))(global.window, {});
const MD = global.window.MD;
let pass = 0, n = 0;
const ok = (name, c) => { n++; if (c) { pass++; console.log("ok   " + name); } else console.log("FAIL " + name); };
const reply = `Here's how my voice and identity are wired.

## The pure voice

pureSystemVoice (pure.go:656-683): identity + your chosen voice + current date/time. Your first name is added by pureUserLine. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. More detail here about the wiring of the voice. 

## The older shared persona

internal/persona/persona.go loads v1.json as the first system message.

## How a turn runs

- Picks tools for the routed model
- Calls the model up to pureMaxSteps = 300 times
- Runs each tool call
- A reply with no tool call is the answer

The memory tools (recall, remember, forget) read/write mind.db via internal/mind; nothing is injected into prompts.

Version is 0.33.2 (VERSION). That's the bearing: pure.go for my voice/identity/turn loop, pure_tools.go for the connected tools, internal/persona for the legacy shared persona, internal/brand for the name. Want me to dig into any specific file next?`;
let a = MD.answer(reply, { fold: true, final: true });
const last = a.parts[a.parts.length - 1];
ok("auto-folded reply ends with its closing paragraph outside the card", last.text && last.text.startsWith("Version is 0.33.2") && !a.cards[0].body.includes("Version is 0.33.2"));
ok("the detail stays in the card", a.cards[0].body.includes("How a turn runs"));
const carded = "Short answer.\n\n:::card Details\nPara one.\n\n- a\n- b\n\nVersion is 0.33.2. Want me to dig in?\n:::";
a = MD.answer(carded, { fold: true, final: true });
ok("a card the reply ends in gives up its closing paragraph", a.parts.length === 3 && a.parts[2].text === "Version is 0.33.2. Want me to dig in?" && a.cards[0].body === "Para one.\n\n- a\n- b");
a = MD.answer(carded, { fold: true, final: false });
ok("nothing moves while the reply streams", a.parts.length === 2);
a = MD.answer(reply + "\n\n" + "word ".repeat(200), { fold: true, final: true });
ok("a long last paragraph stays detail", a.parts.length === 2);
a = MD.answer("Short.\n\n:::card List\n- a\n- b\n:::", { fold: true, final: true });
ok("a card ending in a list keeps it", a.parts.length === 2 && a.cards[0].body === "- a\n- b");
console.log(pass + "/" + n + " passed");
process.exit(pass === n ? 0 : 1);
