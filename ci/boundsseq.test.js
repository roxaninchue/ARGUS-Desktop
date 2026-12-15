// Finn, 15 Dec 2026: the in-app browser stayed black after the app's page process crashed and was reloaded. The
// reloaded browser.js counted BrowserSetBounds' seq from 1 again, and Go dropped every call at or below the last
// one it applied, the reloaded page's show included. The count now starts from the clock, so a reloaded page's
// calls are always newer than the old page's. Run: node ci/boundsseq.test.js
const fs = require("fs"), path = require("path"), vm = require("vm");
const src = fs.readFileSync(path.join(__dirname, "..", "frontend", "dist", "browser.js"), "utf8");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

const m = src.match(/let boundsSeq = ([^,;]+)[,;]/);
ok(!!m, "browser.js declares boundsSeq");
ok(/BrowserSetBounds\([^)]*\+\+boundsSeq\)/.test(src), "each BrowserSetBounds call sends ++boundsSeq");
const start = now => vm.runInNewContext(m ? m[1] : "0", { Date: { now: () => now } });

// The old page ran for a minute and sent 20000 moves; the page reloads a moment after it died.
const t0 = 1765800000000;
const oldLast = start(t0) + 20000;
const fresh = start(t0 + 60000 + 300) + 1;
ok(fresh > oldLast, `a reloaded page's first seq (${fresh}) is above the old page's last (${oldLast})`);
ok(Number.isSafeInteger(start(Date.now()) + 1e6), "seq stays an exact integer (Go reads it as int64)");
ok(start(t0) > 0, "seq is positive (0 means unordered to Go)");

if (fails) { console.log(fails + " failed"); process.exit(1); }
console.log("5/5 passed");
