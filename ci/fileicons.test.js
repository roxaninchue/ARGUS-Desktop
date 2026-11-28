// Unit tests for file-type icons and @ folder discovery (frontend/dist/fileicons.js).
// Run: node ci/fileicons.test.js
const FI = require("../frontend/dist/fileicons.js");
const PickFilter = require("../frontend/dist/filter.js");

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
const eq = (a, b, msg) => ok(JSON.stringify(a) === JSON.stringify(b), msg + (JSON.stringify(a) === JSON.stringify(b) ? "" : `\n     got ${JSON.stringify(a)}\n     want ${JSON.stringify(b)}`));

// ---- icon classification ----
eq(FI.kind("Blaze-Projects/index.html"), "html", "html file -> html");
eq(FI.kind("page.HTM"), "html", "uppercase .HTM -> html");
eq(FI.kind("Blaze-Projects/", false), "folder", "trailing slash -> folder");
eq(FI.kind("Blaze-Projects", true), "folder", "isDir=true -> folder");
eq(FI.kind("assets/logo.png"), "image", "png -> image");
eq(FI.kind("photo.JPEG"), "image", "jpeg -> image");
eq(FI.kind("banner.webp"), "image", "webp -> image");
eq(FI.kind("mark.svg"), "image", "svg -> image");
eq(FI.kind("style.css"), "css", "css -> css");
eq(FI.kind("app.js"), "js", "js -> js");
eq(FI.kind("main.tsx"), "ts", "tsx -> ts");
eq(FI.kind("server.go"), "code", "go -> code");
eq(FI.kind("AGENTS.md"), "doc", "md -> doc");
eq(FI.kind("package.json"), "config", "json -> config");
eq(FI.kind("sales.csv"), "sheet", "csv -> sheet");
eq(FI.kind("Applications/Freebuff.AppImage"), "pkg", "AppImage -> pkg");
eq(FI.kind("mystery.unknownext"), "file", "unknown extension -> normal file");
eq(FI.kind("plainfile"), "file", "no extension -> normal file");

// ---- SVG rendering & nosquare safety ----
for (const [sample, isDir, cls] of [
  ["index.html", false, "fic-html"],
  ["Blaze-Projects", true, "fic-folder"],
  ["shot.png", false, "fic-image"],
  ["weird.xyz", false, "fic-file"],
]) {
  const s = FI.svg(sample, isDir);
  ok(s.includes(cls) && s.includes("<svg") && s.includes('stroke-linecap="round"') && !/stroke-linecap="square"|stroke-linejoin="miter"/.test(s),
    `svg(${sample}): renders ${cls} with round caps/joins`);
}

// ---- folder discovery ----
const files = [
  "AGENTS.md",
  "Applications/Freebuff.AppImage",
  "Applications/Paper-Desktop.AppImage",
  "Blaze-Projects/design/mixed.html",
  "Blaze-Projects/design/option-a.html",
  "Blaze-Projects/index.html",
  "Pictures/cat.png",
];
const opts = { root: "/home/luke", home: "/home/luke", rank: PickFilter.rank, matchName: PickFilter.matchName };

// 1. Empty "@" puts top-level folders first with file counts, then files
const atEmpty = FI.discover(files, "", opts);
const topDirs = atEmpty.items.filter(x => x.dir).map(x => [x.label, x.count]);
eq(topDirs, [["Applications", 2], ["Blaze-Projects", 3], ["Pictures", 1]], "@ empty: lists top-level folders with counts");
ok(atEmpty.items[0].dir && atEmpty.items[3].name === "AGENTS.md", "@ empty: folders first, then root files");

// 2. Drilling into "Blaze-Projects/" shows "..", child folder "design", and "index.html"
const drilled = FI.discover(files, "Blaze-Projects/", opts);
eq(drilled.items.map(x => [x.label, x.dir, !!x.isUp]), [
  ["..", true, true],
  ["design", true, false],
  ["index.html", false, false],
], "@Blaze-Projects/: parent .., child folder design, and index.html");

// 3. Typing "@/home" discovers /home/luke AND its top-level folders (fixes screenshot 3!)
const atHome = FI.discover(files, "/home", opts);
ok(!atHome.externalPath, "@/home: recognized as prefix of /home/luke, not external dead-end");
ok(atHome.items[0].dir && atHome.items[0].fullPath === "/home/luke", "@/home: surfaces /home/luke root folder first");
ok(atHome.items.some(x => x.dir && x.label === "Blaze-Projects"), "@/home: includes subfolders under /home/luke");

// 4. Typing "@/home/luke/Blaze-Projects/des" finds the design folder and its html files
const atFull = FI.discover(files, "/home/luke/Blaze-Projects/des", opts);
ok(atFull.items.some(x => x.dir && x.label === "design"), "@/home/luke/Blaze-Projects/des: finds design folder");
ok(atFull.items.some(x => !x.dir && x.name === "Blaze-Projects/design/mixed.html"), "@/home/luke/Blaze-Projects/des: finds html files inside");

// 5. Typing "@~/Pictures/" drills directly into Pictures
const atTilde = FI.discover(files, "~/Pictures/", opts);
ok(atTilde.items.some(x => !x.dir && x.name === "Pictures/cat.png"), "@~/Pictures/: finds cat.png");

// 6. Typing an external path "@/etc" returns externalPath for folder discovery actions
const atExt = FI.discover(files, "/etc", opts);
eq(atExt.externalPath, "/etc", "@/etc: exposes externalPath for direct attach/browse actions");

console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
