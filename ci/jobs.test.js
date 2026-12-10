// 0.35.0: Stage 4 long jobs on screen (run: node ci/jobs.test.js).
//  - steps.js: job rows read in the past tense with the job's number ("Read job 2's output", "Sent input to job 2",
//    "Stopped job 2"), live phrases name it too, and a command that went on as a job reads "Started … · job 2".
//  - steps.js: input that wasn't sent ("Not sent: …") and an unknown id ("No job 7 in this chat.") are steps that
//    didn't run, with a short why.
//  - rails.js: Background Tasks counts each job once (job_log's list has a header line and a last-output line per job).
//  - app.js: an input card (kind "input") names its job under the text.
const fs = require("fs");
const path = require("path");
const S = require("../frontend/dist/steps.js");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const J = o => JSON.stringify(o);

// Live phrases.
ok(S.describe("job_log", J({ id: 2 })) === "Reading job 2's output", "live job_log: " + S.describe("job_log", J({ id: 2 })));
ok(S.describe("job_log", J({})) === "Checking this chat's jobs", "live job_log, no id: " + S.describe("job_log", J({})));
ok(S.describe("job_input", J({ id: 2, text: "y" })) === "Sending input to job 2", "live job_input: " + S.describe("job_input", J({ id: 2 })));
ok(S.describe("job_stop", J({ id: 2 })) === "Stopping job 2", "live job_stop: " + S.describe("job_stop", J({ id: 2 })));
ok(S.describe("job_stop", J({ shell_id: "shell_4" })) === "Stopping job 4", "an older call's shell_id: " + S.describe("job_stop", J({ shell_id: "shell_4" })));

// Finished rows, past tense.
const row = (n, a, r) => { const x = S.row(n, J(a), r); return (x.verb + " " + x.obj + (x.range ? " · " + x.range : "")).trim(); };
const cases = [
  ["job_log", { id: 2 }, "Job 2 is running (4m12s). Last 40 lines:\nok", "Read job 2's output"],
  ["job_log", {}, "Jobs in this chat:\nJob 2 is running (4s): npm run dev", "Checked this chat's jobs"],
  ["job_input", { id: 2, text: "y" }, "Sent 1 line to job 2. Output since:\nok", "Sent input to job 2"],
  ["job_stop", { id: 2 }, "Stopped job 2.", "Stopped job 2"],
  ["job_stop", { id: 2 }, "Job 2 had already exited with code 0.", "Found job 2 already ended"],
  ["run_shell", { command: "npm run dev" }, "Job 2 started: npm run dev. It is running (15s) and serves on http://localhost:5173. First output:\nready", "Started the dev server · job 2"],
  ["run_shell", { command: "echo building; sleep 30" }, "Job 3 started: echo building; sleep 30 was still running after 60 seconds, so it keeps running. Output so far:\nbuilding", "Started job 3"],
  ["run_shell", { command: "ls" }, "exit 0 · cwd ~/x\na", "Ran ls"],
];
for (const [n, a, r, want] of cases) { const got = row(n, a, r); ok(got === want || (n === "run_shell" && a.command === "ls" && /^(Ran|Listed|Looked)/.test(got)), `${n} row: ${got}`); }

// Not sent / not ours.
const nr = [["Not sent: Plan mode.", "Plan mode"],
  ["Not sent: the user declined this input.", "Declined"],
  ["Not sent: the user declined a command earlier in this turn (touch y). No card was shown for this one.", "Skipped after your no"],
  ["Not run: the user declined input to a job earlier in this turn (rm x). No card was shown for this one.", "Skipped after your no"],
  ["Not sent: job 2 exited with code 1.", "Job ended"],
  ["No job 7 in this chat.", "No such job"]];
for (const [r, want] of nr) {
  ok(S.notRun(r), "not run: " + r.slice(0, 48));
  ok(S.notRunWhy(r) === want, `${want} ← ${r.slice(0, 48)} (${S.notRunWhy(r)})`);
}
ok(!S.notRun("No jobs in this chat."), "an empty list is a read that ran");
ok(!S.notRun("Stopped job 2."), "a stop that ran is done");
let d = S.notDone("job_input", J({ id: 2, text: "y" }));
ok(d.verb === "Didn't" && d.obj === "send input to job 2", "not sent: Didn't send input to job 2 (" + d.obj + ")");
d = S.notDone("job_stop", J({ id: 7 }));
ok(d.obj === "stop job 7", "unknown: Didn't stop job 7 (" + d.obj + ")");

// Background Tasks: one entry per job.
const rails = fs.readFileSync(path.join(__dirname, "../frontend/dist/rails.js"), "utf8");
const src = /function parseJobs\(raw\) \{[\s\S]*?\n  \}/.exec(rails);
ok(!!src, "parseJobs found");
const parseJobs = src ? new Function(src[0] + "; return parseJobs;")() : () => [];
const list = "Job 2 [running 4s] npm run dev\n   VITE ready on http://localhost:5173\nJob 3 [exited 0] make build\n   done\n";
const got = parseJobs(list);
ok(got.length === 2 && got[0] === "Job 2 [running 4s] npm run dev", "two jobs counted twice before, now " + got.length + ": " + J(got));
ok(parseJobs("No background jobs.").length === 0, "no jobs → empty");
// The Overview shows "npm run dev · running 4s", and only running jobs count as running.
const lbl = /function jobLabel\(l\) \{[\s\S]*?\n  \}/.exec(rails);
const jobLabel = lbl ? new Function(lbl[0] + "; return jobLabel;")() : () => "";
ok(jobLabel("Job 2 [running 4s] npm run dev") === "npm run dev · running 4s", "job label without brackets: " + jobLabel("Job 2 [running 4s] npm run dev"));
ok(/runningJobs > 0 \? plural\(runningJobs, "job running"/.test(rails), "finished jobs aren't counted as running");
ok(/EventsOn\("jobs_changed"/.test(rails), "the Overview refreshes when a chat starts or stops a job");

// The input card names its job.
const app = fs.readFileSync(path.join(__dirname, "../frontend/dist/app.js"), "utf8");
ok(/c\.kind === "input" && c\.job \? `<div class="cf-job">/.test(app), "input card has the job line");

// No instruction words in what the rows say.
for (const [n, a, r] of cases) ok(!/verify|should|must|do not|don't|\btry\b|instead/i.test(row(n, a, r)), "no instruction words: " + row(n, a, r));
console.log(fails ? `${fails} failed` : "all passed");
process.exit(fails ? 1 : 0);
