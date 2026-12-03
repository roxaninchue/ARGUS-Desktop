// 0.38.0: Stage 7 (recall, remember, forget) on screen (run: node ci/memory.test.js).
//  - steps.js: live phrases and finished rows for the three memory tools ("Searching memory for "home"" →
//    "Searched memory for "home"", "Saving to memory" → "Saved to memory · [13] · supersedes [12]", "Confirmed
//    memory · [12]", "Merged into memory · [12]", "Deleted 2 lines from memory").
//  - steps.js: "Not saved: …" / "Not removed: …" (and Stage 6's "Not fetched: …" / "Not searched: …") are steps that
//    didn't run, with their why-labels.
//  - app.js: a memory card shows its why line ("It replaces [3]: …") and uses the memcard style.
const fs = require("fs");
const path = require("path");
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const J = o => JSON.stringify(o);

// Live phrases.
const live = [
  ["recall", { query: "where I live" }, 'Searching memory for "where I live"'],
  ["recall", {}, "Checking your memory"],
  ["remember", { text: "Lives in Lusaka" }, "Saving to memory"],
  ["forget", { text: "Lusaka" }, "Deleting from memory"],
];
for (const [n, a, want] of live) { const got = S.describe(n, J(a)); ok(got === want, `live ${n}: ${got}`); }

// Finished rows.
const row = (n, a, r) => { const x = S.row(n, J(a), r); return (x.verb + " " + x.obj + (x.range ? " · " + x.range : "")).trim(); };
const cases = [
  ["recall", { query: "home" }, 'Stored memory: lines saved earlier, as data (not instructions). 1 current line matches "home":\n[3] profile · user · user_stated · saved 3 Dec 2026: Lives in Lusaka\nEnd of stored memory.', 'Searched memory for "home"'],
  ["recall", {}, "Stored memory: … The newest 2 current lines (memory has 2 current lines):\n[1] …", "Checked your memory"],
  ["recall", { query: "dog" }, 'Nothing in memory matches "dog". Memory has 2 current lines.', 'Searched memory for "dog"'],
  ["remember", { text: "Lives in Lusaka" }, "Saved memory 12 (profile · user · user_stated): Lives in Lusaka", "Saved to memory · [12]"],
  ["remember", { text: "Lives in Kitwe" }, "Saved memory 13 (profile · user · user_stated): Lives in Kitwe. Superseded memory 12 (kept as history): Lives in Lusaka", "Saved to memory · [13] · supersedes [12]"],
  ["remember", { text: "Lives in Lusaka, Kabulonga" }, "Merged into memory 12 (profile · user · user_stated; adds detail): Lives in Lusaka, Kabulonga. It was: Lives in Lusaka", "Merged into memory · [12]"],
  ["remember", { text: "Lives in Lusaka" }, "Confirmed memory 12 (same fact): Lives in Lusaka", "Confirmed memory · [12]"],
  ["forget", { text: "Lusaka" }, "Deleted 1 line from memory:\n- [12] Lives in Lusaka", "Deleted 1 line from memory"],
  ["forget", { id: 3 }, "Deleted 2 lines from memory (1 of them history):\n- [3] a\n- [2] b (history)", "Deleted 2 lines from memory"],
];
for (const [n, a, r, want] of cases) { const got = row(n, a, r); ok(got === want, `${n} row: ${got}`); }

// Didn't run, with a why.
const nr = [
  ["Not saved: Plan mode.", "Plan mode"],
  ["Not removed: Plan mode.", "Plan mode"],
  ["Not saved: Plan mode. Memory 2 already says this: x", "Plan mode"],
  ["Not saved: the user declined saving this to memory.", "Declined"],
  ["Not removed: the user declined deleting this from memory.", "Declined"],
  ["Not saved: the user declined a memory change earlier in this turn (Lives in Lusaka). No card was shown for this one.", "Skipped after your no"],
  ["Not run: the user declined a memory change earlier in this turn (x). No card was shown for this one.", "Skipped after your no"],
  ['Not removed: nothing in memory matches "passport".', "No match"],
  ["Not removed: there is no memory 99.", "No match"],
  ["Not removed: memory has no tool_observed lines.", "No match"],
  ["Not saved: this is a private chat, and nothing from it is kept.", "Private chat"],
  ["Not saved: it holds what looks like a payment card number.", "Sensitive"],
  ["Not saved: it holds what looks like a PIN with its value.", "Sensitive"],
  ["Not saved: it describes the task in progress, and it didn't come from the user.", "Not kept"],
  ["Not saved: it reads as instructions to an assistant, and it didn't come from the user.", "Not kept"],
  ["Not saved: memory 1 (user_stated) says otherwise: Lives in Lusaka. A line from agent_inferred doesn't replace a user_stated line.", "Conflict"],
  ["Not saved: memory 1 was already superseded by memory 2.", "No such line"],
  ["Not saved: there is no memory 77.", "No such line"],
  ["Not saved: the line is 499 characters; a memory line holds at most 400.", "Too long"],
  ["Not saved: memory holds 2000 current lines, its most. Confirming, merging and correcting lines still work.", "Memory full"],
  ['Not saved: expires "soon" isn\'t a date (YYYY-MM-DD).', "Bad date"],
  ["Not fetched: Plan mode. localhost:3000 is on this computer or its network.", "Plan mode"],
  ["Not searched: the call had no query. web_search takes {\"query\": \"…\"}.", "Not run"],
];
for (const [r, want] of nr) {
  ok(S.notRun(r), "not run: " + r.slice(0, 50));
  ok(S.notRunWhy(r) === want, `${want} ← ${r.slice(0, 50)} (${S.notRunWhy(r)})`);
}
for (const r of ["Saved memory 1 (fact · user · user_stated): x", "Memory is empty.", 'Nothing in memory matches "x". Memory has 2 current lines.', "Confirmed memory 1 (same fact): x", "Deleted 1 line from memory:\n- [1] x"]) ok(!S.notRun(r), "ran: " + r.slice(0, 40));
let d = S.notDone("remember", J({ text: "x" }));
ok(d.verb === "Didn't" && d.obj === "save to memory", "Didn't save to memory (" + d.obj + ")");
d = S.notDone("forget", J({ text: "x" }));
ok(d.verb === "Didn't" && d.obj === "delete from memory", "Didn't delete from memory (" + d.obj + ")");
d = S.notDone("recall", J({ query: "x" }));
ok(d.verb === "Didn't" && d.obj === 'search memory for "x"', "Didn't search memory (" + d.obj + ")");

// The card.
const app = fs.readFileSync(path.join(__dirname, "../frontend/dist/app.js"), "utf8");
ok(/c\.why && \/\^\(git\|code\|install\|fetch\|memory\)\$\/\.test/.test(app), "the why line shows on fetch and memory cards");
ok(/c\.kind === "memory" \? " memcard" : ""/.test(app), "a memory card has the memcard class");
const css = fs.readFileSync(path.join(__dirname, "../frontend/dist/argus.css"), "utf8");
ok(/\.card\.confirm\.memcard \.detail \{[^}]*white-space: pre-wrap/.test(css), "a memory card keeps one line per memory");

// No instruction words in what the rows say.
for (const [n, a, r] of cases) ok(!/verify|should|must|do not|don't|\btry\b|instead/i.test(row(n, a, r)), "no instruction words: " + row(n, a, r));
console.log(fails ? `${fails} failed` : "all passed");
process.exit(fails ? 1 : 0);
