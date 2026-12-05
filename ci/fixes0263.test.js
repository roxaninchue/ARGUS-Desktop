// Checks for 0.26.3 (the owner's Downloads tidy-up on 0.26.1, 2026-11-30). Run: node ci/fixes0263.test.js
//   1. Removing files reads "Moving … to the Trash", never "Deleting"/"Deleted": they go to the Trash.
//   2. file_trash, file_move, file_undo, file_inventory and file_plan have plain step labels.
//   3. A design's folder doesn't offer "Run the tests in bake-sale…".
const fs = require("fs"), path = require("path"), vm = require("vm");
const S = require("../frontend/dist/steps.js");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

const d = (name, a) => S.describe(name, JSON.stringify(a));
const del = d("file_delete", { path: "/home/f/Downloads/untitled" });
ok(del === "Moving untitled to the Trash", "file_delete step: " + del);
ok(!/Delet/.test(S.past(del).verb + " " + S.past(del).rest), "file_delete finished step never says Deleted: " + JSON.stringify(S.past(del)));
ok(d("file_trash", { paths: ["a", "b", "c", "d"] }) === "Moving 4 files to the Trash", "file_trash: one step for the list");
ok(d("file_trash", { paths: ["/x/old.log"] }) === "Moving old.log to the Trash", "file_trash: one file by name");
ok(d("file_move", { moves: [{}, {}, {}] }) === "Moving 3 files", "file_move");
ok(d("file_undo", { id: "last" }) === "Putting files back", "file_undo");
ok(/^Checking every file in /.test(d("file_inventory", { path: "/home/f/Downloads" })), "file_inventory");
ok(d("file_plan", {}) === "Checking the plan's numbers", "file_plan");
ok(S.describeShell("trash-put a.txt b.txt") === "Moving 2 files to the Trash", "trash-put: " + S.describeShell("trash-put a.txt b.txt"));
ok(S.describeShell("gio trash old.zip") === "Moving old.zip to the Trash", "gio trash: " + S.describeShell("gio trash old.zip"));
ok(S.describeShell("rm -f a.txt") === "Deleting a.txt", "rm still says Deleting (it is permanent)");

// Composer hints: pull the Hints IIFE out of composer.js and run it on its own.
const src = fs.readFileSync(path.join(__dirname, "..", "frontend", "dist", "composer.js"), "utf8");
const m = /const Hints = (\(\(\) => \{[\s\S]*?\n\}\)\(\));/.exec(src);
ok(!!m, "found Hints in composer.js");
if (m) {
  const ctx = { MODES: { work_mode: "build", approval: "auto" }, BrandName: { NAME: "Argus" }, matchMedia: () => ({ matches: false }) };
  const Hints = vm.runInNewContext(m[1], ctx);
  const design = Hints.build({ folder: "/home/f/Documents/Argus-Designs/bake-sale" });
  ok(!design.some(h => /bake-sale/.test(h)), "no bake-sale hints for a design folder: " + JSON.stringify(design));
  const legacy = Hints.build({ folder: "/home/f/.argus/designs/poster" });
  ok(!legacy.some(h => /poster/.test(h)), "no hints for an old design folder");
  const code = Hints.build({ folder: "/home/f/code/homeglow" });
  ok(code.some(h => /Run the tests in homeglow/.test(h)), "a code folder still gets its hints");
}

console.log(`${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
