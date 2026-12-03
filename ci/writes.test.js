// 0.34.0: Stage 3 writes and the loop guard on screen (run: node ci/writes.test.js).
//  - steps.js: a write that wrote nothing ("Not written: …") is a step that didn't run, with a short why.
//  - steps.js: the loop guard's row reads "Loop guard · near-identical calls ×N (tool)" / "Argument similarity ~NN%. …".
//  - steps.js: file_write / file_edit rows are past tense ("Wrote x.go", "Edited x.go").
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
ok(S.notRun("Not written: Plan mode."), "Not written: is a step that didn't run");
ok(!S.notRun("Wrote 3 lines to x.go (new file)."), "a write that ran is done");
const why = [["Not written: Plan mode.", "Plan mode"],
  ["Not written: the user declined this change.", "Declined"],
  ["Not written: the user declined a file change earlier in this turn (a.txt). No card was shown for this one.", "Skipped after your no"],
  ["Not run: the user declined a file change earlier in this turn (a.txt). No card was shown for this one.", "Skipped after your no"],
  ["Not written: old_text not found in x.go.", "No match"],
  ["Not written: old_text matches 3 places in x.go.", "Several matches"],
  ["Not run: this call matches 5 earlier calls this turn.", "Loop guard"]];
for (const [res, want] of why) ok(S.notRunWhy(res) === want, `${want} ← ${res.slice(0, 50)} (${S.notRunWhy(res)})`);
let r = S.row("file_write", JSON.stringify({ path: "src/x.go", content: "a" }), "Wrote 1 line to src/x.go (new file).");
ok(r.verb === "Wrote" && r.obj === "x.go" && r.file, "file_write row: Wrote x.go (" + r.verb + " " + r.obj + ")");
r = S.row("file_edit", JSON.stringify({ path: "x.go" }), "Edited x.go: 3 lines replaced with 5.");
ok(r.verb === "Edited" && r.obj === "x.go", "file_edit row: Edited x.go (" + r.verb + " " + r.obj + ")");
r = S.notDone("file_edit", JSON.stringify({ path: "x.go" }));
ok(r.verb === "Didn't" && r.obj === "edit x.go", "not written edit: Didn't edit x.go (" + r.obj + ")");
let g = S.loopGuard({ name: "file_read", count: 5, sim: 89, ran: true });
ok(g.title === "Loop guard · near-identical calls ×5 (file_read)", "loop guard title: " + g.title);
ok(g.sub === "Argument similarity ~89%. Ran; result noted as a repeat.", "loop guard ran: " + g.sub);
g = S.loopGuard({ name: "run_shell", count: 6, sim: 100, ran: false });
ok(g.sub === "Argument similarity 100%. Not run.", "loop guard held: " + g.sub);
for (const t of [g.title, g.sub, S.loopGuard({ name: "x", count: 3, sim: 90, ran: true }).sub])
  ok(!/verify|should|must|do not|don't|\btry\b|instead/i.test(t), "no instruction words: " + t);
console.log(fails ? `${fails} failed` : "all passed");
process.exit(fails ? 1 : 0);
