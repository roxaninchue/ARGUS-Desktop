// 0.36.0: Stage 5 (git, run_code, install_tool) on screen (run: node ci/stage5.test.js).
//  - steps.js: live phrases and past-tense rows for the three tools ("Checking git status" → "Checked git status",
//    "Running a Python script" → "Ran a Python script", "Installing ripgrep" → "Installed ripgrep"), a failed install
//    reads "Couldn't install …", and a long run_code that became a job reads "Started job 3".
//  - steps.js: "Not installed: …" is a step that didn't run, and every why-label for the new results.
//  - app.js: a code card names its language, an install card its packages and manager, and the card's why shows.
const fs = require("fs");
const path = require("path");
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const J = o => JSON.stringify(o);

// Live phrases.
const live = [
  ["git", { args: "status --short" }, "Checking git status"],
  ["git", { args: "diff" }, "Checking what changed"],
  ["git", { args: "log --oneline -5" }, "Checking git history"],
  ["run_code", { language: "python", code: "print(1)" }, "Running a Python script"],
  ["run_code", { language: "node", code: "1" }, "Running a JavaScript script"],
  ["run_code", { language: "go", code: "package main" }, "Running a Go script"],
  ["run_code", { language: "bash", code: "echo" }, "Running a shell script"],
  ["install_tool", { name: "ripgrep" }, "Installing ripgrep"],
  ["install_tool", { name: "requests rich", manager: "pip" }, "Installing requests and rich"],
  ["install_tool", { name: "a b c" }, "Installing 3 packages"],
];
for (const [n, a, want] of live) { const got = S.describe(n, J(a)); ok(got === want, `live ${n}: ${got}`); }
const commit = S.describe("git", J({ args: "commit -m 'x'" }));
ok(/^Committing/.test(commit), "live git commit: " + commit);

// Finished rows, past tense.
const row = (n, a, r) => { const x = S.row(n, J(a), r); return (x.verb + " " + x.obj + (x.range ? " · " + x.range : "")).trim(); };
const cases = [
  ["git", { args: "status" }, "exit 0 · cwd ~/x\nOn branch main", "Checked git status"],
  ["git", { args: "commit -m 'x'" }, "exit 0 · cwd ~/x\n[main 1a2b3c] x", /^Committed/],
  ["run_code", { language: "python", code: "print(1)" }, "exit 0 · cwd ~/x\n1", "Ran a Python script"],
  ["run_code", { language: "python", code: "import time" }, "Job 3 started: python3 .argus-code-ab12.py was still running after 60 seconds, so it keeps running. Output so far:\nworking", "Started job 3"],
  ["install_tool", { name: "ripgrep" }, "Installed ripgrep with pacman: sudo pacman -S --noconfirm --needed ripgrep exited with code 0.", "Installed ripgrep"],
  ["install_tool", { name: "ripgrep" }, "ripgrep wasn't installed: sudo -n pacman -S ripgrep exited with code 1. Last lines:\nsudo: a password is required", "Couldn't install ripgrep"],
];
for (const [n, a, r, want] of cases) { const got = row(n, a, r); ok(want instanceof RegExp ? want.test(got) : got === want, `${n} row: ${got}`); }
ok(S.row("git", J({ args: "status" }), "exit 0").shell === true, "a git row is a shell row (its command shows when opened)");
ok(S.detail("git", J({ args: "status --short" })) === "git status --short", "git detail is the command");
ok(S.detail("run_code", J({ language: "python", code: "print(1)" })) === "print(1)", "run_code detail is the code");

// Didn't run, with a why.
const nr = [
  ["Not run: Plan mode.", "Plan mode"],
  ["Not installed: Plan mode.", "Plan mode"],
  ["Not run: the user declined this git command.", "Declined"],
  ["Not run: the user declined this code.", "Declined"],
  ["Not installed: the user declined this install.", "Declined"],
  ["Not installed: the user declined a command earlier in this turn (git commit -m x). No card was shown for this one.", "Skipped after your no"],
  ["Not run: the arguments have a shell operator (;). git runs without a shell.", "Shell operator"],
  ["Not run: Go isn't installed on this computer.", "Not on this computer"],
  ["Not installed: npm isn't on this computer.", "Not on this computer"],
  ["Not installed: \"x;rm\" isn't a package name.", "Unknown package"],
  ["Not run: it could wipe a disk, the system or your home folder. Argus doesn't run this in any mode.", "Blocked"],
];
for (const [r, want] of nr) {
  ok(S.notRun(r), "not run: " + r.slice(0, 50));
  ok(S.notRunWhy(r) === want, `${want} ← ${r.slice(0, 50)} (${S.notRunWhy(r)})`);
}
ok(!S.notRun("ripgrep wasn't installed: pacman -S ripgrep exited with code 1."), "a failed install ran");
let d = S.notDone("install_tool", J({ name: "ripgrep" }));
ok(d.verb === "Didn't" && d.obj === "install ripgrep", "Didn't install ripgrep (" + d.obj + ")");
d = S.notDone("run_code", J({ language: "python", code: "x" }));
ok(d.verb === "Didn't" && d.obj === "run a Python script", "Didn't run a Python script (" + d.obj + ")");
d = S.notDone("git", J({ args: "commit -m x" }));
ok(d.verb === "Didn't" && /^commit/.test(d.obj), "Didn't commit … (" + d.obj + ")");

// The cards.
const app = fs.readFileSync(path.join(__dirname, "../frontend/dist/app.js"), "utf8");
ok(/c\.kind === "code" && c\.lang \? `<div class="cf-job">/.test(app), "code card names its language");
ok(/c\.kind === "install" && c\.pkgs \? `<div class="cf-job">/.test(app), "install card names its packages and manager");
ok(/c\.why && \/\^\(git\|code\|install(\|\w+)*\)\$\/\.test/.test(app), "the why line shows on git, code and install cards");
const css = fs.readFileSync(path.join(__dirname, "../frontend/dist/argus.css"), "utf8");
ok(/\.card\.confirm\.codecard \.detail \{[^}]*white-space: pre-wrap/.test(css), "a code card keeps the snippet's lines");

// No instruction words in what the rows say.
for (const [n, a, r] of cases) ok(!/verify|should|must|do not|don't|\btry\b|instead/i.test(row(n, a, r)), "no instruction words: " + row(n, a, r));
console.log(fails ? `${fails} failed` : "all passed");
process.exit(fails ? 1 : 0);
