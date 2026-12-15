// Pick a service shows each company's own mark (addprov.js; 15 Dec 2026). jsdom:
//   NODE_PATH=<jsdom>/node_modules node ci/addprov_marks.test.js
// 1. Every known service and agent program has a bundled logo file, never a missing image.
// 2. A program with no public mark gets its initial; Custom and Add a program get line marks.
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const provs = [["argus", "Argus"], ["gemini", "Google Gemini"], ["anthropic", "Claude"], ["openai", "ChatGPT"], ["groq", "Groq"],
  ["cerebras", "Cerebras"], ["openrouter", "OpenRouter"], ["mistral", "Mistral"], ["nvidia", "NVIDIA NIM"], ["deepseek", "DeepSeek"],
  ["moonshot", "Kimi"], ["xai", "Grok"], ["ollama", "Ollama"], ["cli-claude", "Claude Code"], ["cli-codex", "Codex"],
  ["cli-gemini", "Gemini CLI"], ["cli-antigravity", "Antigravity"], ["cli-opencode", "OpenCode"], ["cli-kimi", "Kimi Code"],
  ["cli-cursor", "Cursor Agent"], ["cli-copilot", "GitHub Copilot CLI"], ["cli-grok", "Grok Build"], ["cli-devin", "Devin"],
  ["cli-google-antigravity", "Google Antigravity"], ["cli-pi", "Pi"], ["cli-omp", "Oh My Pi"], ["cli-perch", "Perch"]]
  .map(([id, short]) => ({ id, short, keyless: id.startsWith("cli-") || id === "ollama" }));
const dom = new JSDOM(`<div id=box></div>`, { runScripts: "outside-only" });
const w = dom.window;
w.eval(`var S = { providers: ${JSON.stringify(provs)} }; window.go = { main: { App: {} } };`);
w.eval(fs.readFileSync(path.join(dist, "addprov.js"), "utf8"));
const box = w.document.getElementById("box");
w.AddProv.mount(box, {});
const tiles = [...box.querySelectorAll(".aptile")];
ok(tiles.length === provs.length + 2, "one tile per service plus Custom and Add a program");
const name = t => t.querySelector(".aptext span").textContent;
const noMark = ["Pi", "Oh My Pi", "Perch"];
for (const t of tiles) {
  const img = t.querySelector(".apmark img"), nm = name(t);
  if (img) {
    const f = path.join(dist, img.getAttribute("src"));
    ok(fs.existsSync(f) && /<svg/.test(fs.readFileSync(f, "utf8")), `${nm}: its logo file is bundled (${img.getAttribute("src")})`);
  } else if (noMark.includes(nm)) {
    ok(t.querySelector(".apmark.initial").textContent === nm[0], `${nm}: no public mark, shows its initial`);
  } else {
    ok(t.querySelector(".apmark.line svg"), `${nm}: a line mark`);
  }
}
for (const nm of ["Claude Code", "Codex", "Gemini CLI", "Antigravity", "Google Antigravity", "Cursor Agent", "GitHub Copilot CLI", "Grok", "ChatGPT", "Claude"])
  ok(tiles.some(t => name(t) === nm && t.querySelector(".apmark img")), `${nm} shows the company's real logo`);
console.log(`${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
