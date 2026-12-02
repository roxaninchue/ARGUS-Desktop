// Looks (0.33.1): every look has a light and a dark block, its Earth and fonts ship, and the picker is wired
// in Settings › Appearance and on the Life tab. Plain node: node ci/looks.test.js
const fs = require("fs"), path = require("path");
const dist = path.join(__dirname, "..", "frontend", "dist");
let n = 0, fails = 0; const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const css = fs.readFileSync(path.join(dist, "looks.css"), "utf8"), js = fs.readFileSync(path.join(dist, "looks.js"), "utf8");
const ids = [...js.matchAll(/\{ id: "(\w+)", name: "([^"]+)"/g)].map(m => m[1]);
ok(ids.length === 5, "five looks besides Classic: " + ids.join(", "));
for (const id of ids) {
  ok(css.includes(`:root[data-look=${id}][data-theme=light]`) && css.includes(`:root[data-look=${id}][data-theme=dark]`), `${id} has a light and a dark version`);
  const img = (css.match(new RegExp(`:root\\[data-look=${id}\\] \\{[^}]*--earth: url\\(([^)]+)\\)`)) || [])[1];
  ok(img && fs.existsSync(path.join(dist, img)), `${id} keeps an Earth behind it (${img})`);
}
for (const m of css.matchAll(/url\((looks\/fonts\/[^)]+)\)/g)) ok(fs.existsSync(path.join(dist, m[1])), "font ships: " + m[1]);
ok(/backdrop-filter: blur\(var\(--blur/.test(css), "every look keeps the glass (backdrop blur on panels)");
ok(!/data-theme = l\.mode|dataset\.theme =/.test(js), "a look never pins light or dark");
ok(/hhero/.test(js) && /lk-strip/.test(js), "Life tab gets the look swatches");
ok(/ArgusLooks\.renderGroup/.test(fs.readFileSync(path.join(dist, "app.js"), "utf8")), "Settings › Appearance shows the Look picker");
ok(/reduce-motion/.test(js) && /prefers-reduced-motion/.test(js), "motion layer respects Reduce motion and the system setting");
const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
ok(html.includes('href="looks.css"') && html.includes('src="looks.js"'), "index.html loads looks.css and looks.js");
console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
