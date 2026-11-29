// Model picker maker logos (v0.24.3). A logo marked `inv` is recoloured to one ink colour by
// `.mp-logo.mp-inv { filter: brightness(0) [invert(1)] }`, so any filled tile behind its mark turns
// into a solid square (the xAI rows showed a plain white square). This guard fails if an `inv` logo
// paints white or a full-size background, or if a logo file the picker names is missing.
// Plain node, no packages:  node ci/makericons.test.js
const fs = require("fs"), path = require("path");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

const src = fs.readFileSync(path.join(dist, "modelpicker.js"), "utf8");
const rows = [...src.matchAll(/(\w+):\s*\{\s*title:\s*"([^"]+)"[^}]*icon:\s*"([^"]+)"([^}]*)\}/g)]
  .map(m => ({ key: m[1], title: m[2], icon: m[3], inv: /inv:\s*true/.test(m[4]) }));
ok(rows.length >= 30, `read ${rows.length} maker logos from modelpicker.js`);

const WHITE = /fill\s*[:=]\s*["']?\s*(white|#fff\b|#ffffff\b|rgb\(\s*255\s*,\s*255\s*,\s*255\s*\))/i;
for (const r of rows) {
  const file = path.join(dist, r.icon);
  if (!fs.existsSync(file)) { ok(false, `${r.key}: ${r.icon} exists`); continue; }
  if (!r.inv) continue;
  const svg = fs.readFileSync(file, "utf8");
  const vb = (svg.match(/viewBox="([^"]+)"/) || [, "0 0 24 24"])[1].split(/[\s,]+/).map(Number);
  const fullRect = [...svg.matchAll(/<rect\b[^>]*>/g)].some(t => !/clipPath/.test(t[0]) &&
    Number((t[0].match(/width="([\d.]+)"/) || [])[1]) >= vb[2] && Number((t[0].match(/height="([\d.]+)"/) || [])[1]) >= vb[3]);
  ok(!WHITE.test(svg) && !fullRect && !/<mask\b/.test(svg),
    `${r.key} (${r.title}): ${r.icon} is a bare mark (no white or full tile, which the ink filter turns into a square)`);
}
ok(rows.some(r => r.key === "grok" && r.icon === "icons/xai.svg"), "Grok models use the xAI logo");

console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
