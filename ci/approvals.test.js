// 0.33.1: a command that needs your OK reads right from ask to answer (run: node ci/approvals.test.js).
//  - steps.js: a call that didn't run says what didn't happen ("Didn't write hello.txt") and why ("Declined"),
//    never the past tense of what did ("Wrote hello.txt" under its own Declined card, 0.32.2).
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const sh = cmd => JSON.stringify({ command: cmd });
let r = S.notDone("run_shell", sh("echo hi > hello.txt"));
ok(r.verb === "Didn't" && r.obj === "write hello.txt", "declined write reads Didn't write hello.txt (" + r.verb + " " + r.obj + ")");
r = S.notDone("run_shell", sh("npm test"));
ok(r.verb === "Didn't" && r.obj === "run the tests", "declined tests read Didn't run the tests (" + r.obj + ")");
r = S.notDone("run_shell", sh("git push origin main"));
ok(r.verb === "Didn't" && /^push/.test(r.obj), "declined push reads Didn't push… (" + r.obj + ")");
ok(S.notRun("Not run: the user declined this command."), "Not run: is a step that didn't run");
ok(S.notRun("The user did NOT approve writing there."), "the old loop's refusal counts too");
ok(!S.notRun("exit 0 · ~/code\nNot run: inside output"), "output that only mentions it doesn't count");
const why = [["Not run: the user declined this command.", "Declined"],
  ["Not run: the user declined a command earlier in this turn (echo hi). No card was shown for this one.", "Skipped after your no"],
  ["Not run: the turn was stopped.", "Stopped"],
  ["Not run: the chat is in Plan mode, where only commands that read run. Nothing was changed.", "Plan mode"],
  ["Not run: this would wipe a disk. Argus doesn't run this in any mode.", "Blocked"],
  ["Not run: there is no tool called web_search in this chat.", "Not available"]];
for (const [res, want] of why) ok(S.notRunWhy(res) === want, `${want} ← ${res.slice(0, 50)}`);
console.log(fails ? `${fails} failed` : "all passed");
process.exit(fails ? 1 : 0);
