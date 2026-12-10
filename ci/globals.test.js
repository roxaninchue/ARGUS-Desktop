// A top-level let/const in a classic script is visible to other scripts by name but is NOT a property of window, so
// `window.S && S.prefs` is always false. That silently broke the working folder for new terminals, low-data WebGL,
// the Changes cache and project-aware chat moves. This check fails if any script reads window.<name> for a name that
// app.js declares with let/const and never assigns to window. Run: node ci/globals.test.js
const fs = require("fs"), path = require("path");
const dist = path.join(__dirname, "..", "frontend", "dist");
const app = fs.readFileSync(path.join(dist, "app.js"), "utf8");
const names = new Set([...app.matchAll(/^(?:let|const)\s+([A-Za-z_$][\w$]*)\s*=/gm)].map(m => m[1]));
const bad = [];
for (const f of fs.readdirSync(dist).filter(f => f.endsWith(".js"))) {
  const src = fs.readFileSync(path.join(dist, f), "utf8");
  for (const name of names) {
    if (new RegExp("window\\." + name.replace(/\$/g, "\\$") + "\\s*=[^=]").test(app)) continue; // app.js publishes it
    const re = new RegExp("window\\." + name.replace(/\$/g, "\\$") + "(?![\\w$])(?!\\s*=[^=])", "g");
    let m; while ((m = re.exec(src))) bad.push(`${f}:${src.slice(0, m.index).split("\n").length} window.${name}`);
  }
}
bad.forEach(b => console.log("FAIL " + b + " is always undefined (app.js declares it with let/const)"));
console.log(`${bad.length ? 0 : 1}/1 passed`);
process.exit(bad.length ? 1 : 0);
