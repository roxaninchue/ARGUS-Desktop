// Checks for 0.26.4 (job three: tuck shop sales export, 2026-11-30). Run: node ci/fixes0264.test.js
//   1. A local image registered by open_view / open_url (/argus/img/<id>.png) draws in the chat;
//      other local paths still don't.
//   2. Once a chat is under way the composer stops rotating starters ("Draw a lion…").
//   3. The team rail starts compact with no saved choice; the live count says what it counts.
const fs = require("fs"), path = require("path");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

const md = fs.readFileSync(path.join(dist, "md.js"), "utf8");
const IMGLINE = eval(/const IMGLINE = (\/.*\/);/.exec(md)[1]);
ok(IMGLINE.test("![top sellers](/argus/img/0123456789abcdef.png)"), "a registered PNG draws");
ok(IMGLINE.test("![photo](/argus/img/0123456789abcdef.jpeg)"), "a registered JPEG draws");
ok(IMGLINE.test("![chart](/csvkit/chart/0123456789abcdef.png)"), "csv_report charts still draw");
ok(!IMGLINE.test("![x](/home/mark/Shop/chart.png)"), "a bare local path doesn't");
ok(!IMGLINE.test("![x](/argus/img/../../etc/passwd)"), "no path tricks");

const comp = fs.readFileSync(path.join(dist, "composer.js"), "utf8");
ok(/inConversation\(\) && defaultMode\(\)/.test(comp) && /Ask a follow-up…/.test(comp), "a chat under way gets one steady placeholder");

const rails = fs.readFileSync(path.join(dist, "rails.js"), "utf8");
// 0.28.0: the rail holds your chats too: open on Chats by default; on Teams / Agents still compact first.
ok(/let teamState = teamSaved \|\| \(onChats0 \? "expanded" : "compact"\)/.test(rails), "team rail starts compact without a saved choice (open on Chats)");
ok(/res\.bots\.length > 1/.test(rails), "it opens wide only for a team with more than its lead");
const mp = fs.readFileSync(path.join(dist, "modelpicker.js"), "utf8");
ok(/\$\{liveCount\} models live/.test(mp), "the live count says models");

console.log(`${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
