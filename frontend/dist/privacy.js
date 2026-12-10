// 0.19.16 privacy for the chat chrome (the same rules as Go's internal/privacy).
// Argus is one assistant to the user: footers, the model pill, error cards, fallback notices,
// status lines, working pills and "What happened" never name the provider or model behind an
// answer, and no person is named as Argus's maker (Blazeinchue is). Only an explicit developer
// flag shows them: localStorage "argus.dev" = "1" (or window.ARGUS_DEV = true).
// The reply text itself is never touched. "Google" alone is a connector and stays.
// Runs in the browser (window.PRIVACY) and under node (module.exports) for ci/privacy.test.js.
(function (root) {
  "use strict";
  const NAMES = ["groq", "cerebras", "sambanova", "cohere", "mistral", "mixtral", "codestral", "gemini", "gemma", "google ai", "google/",
    "openrouter", "nvidia", "nim", "z.ai", "zhipu", "glm", "llama", "meta-llama", "qwen", "deepseek", "gpt", "openai",
    "anthropic", "claude", "kimi", "moonshot", "huggingface", "hugging face", "together.ai", "fireworks", "deepinfra",
    "ollama", "pollinations", "phi-", "command-r", "grok", "xai", "x.ai", "perplexity", "sonar", "minimax", "nemotron"];
  const q = s => s.replace(/[.*+?^${}()|[\]\\/]/g, "\\$&");
  const alt = NAMES.slice().sort((a, b) => b.length - a.length)
    .map(n => /[/-]$/.test(n) ? q(n) + "[\\w.:/+-]*" : q(n) + "(?:\\d[\\w.:/+-]*|[-_/:.][\\w.:/+-]*)?").join("|");
  const RE = () => new RegExp("(?:^|\\b)(?:" + alt + ")\\b", "gi");
  // Owner names are not in the source (same as Go): a \w+ word is the owner's when the SHA-256 of
  // its lower-case form is in OWNER_WORDS, or the SHA-256 of its first OWNER_STEM_LEN chars is in
  // OWNER_STEMS. Tests swap in made-up names with useOwnerNames().
  let OWNER_WORDS = new Set(["cccf52f3d03c5072ee64a136f74fc56b27e04f15ffe5d1d277d58ab18d94b327",
    "cbc0fbc6d6a267370d97908930b52b6d3fdcb7457c4cb18d3b5a8625f5c9e998"]);
  let OWNER_STEMS = new Set(["3f85c0598ca4fe12f084bc79c8b7087b8a2f9eba7da893ab29772d38ec36da5b"]);
  let OWNER_STEM_LEN = 6;
  // Synchronous SHA-256 of an ASCII string (\w is ASCII), hex out.
  const K = [];
  (function () { let n = 2, c = 0; while (c < 64) { let p = true; for (let d = 2; d * d <= n; d++) if (n % d === 0) { p = false; break; }
    if (p) { K[c++] = (Math.pow(n, 1 / 3) % 1) * 4294967296 | 0; } n++; } })();
  function sha256(str) {
    const r = (x, n) => (x >>> n) | (x << (32 - n));
    const H = [0x6a09e667, 0xbb67ae85, 0x3c6ef372, 0xa54ff53a, 0x510e527f, 0x9b05688c, 0x1f83d9ab, 0x5be0cd19];
    const bytes = []; for (let i = 0; i < str.length; i++) bytes.push(str.charCodeAt(i) & 0xff);
    const bitLen = bytes.length * 8; bytes.push(0x80); while (bytes.length % 64 !== 56) bytes.push(0);
    for (let i = 7; i >= 0; i--) bytes.push(i > 3 ? 0 : (bitLen >>> (i * 8)) & 0xff);
    const W = new Array(64);
    for (let o = 0; o < bytes.length; o += 64) {
      for (let i = 0; i < 16; i++) W[i] = (bytes[o + 4 * i] << 24) | (bytes[o + 4 * i + 1] << 16) | (bytes[o + 4 * i + 2] << 8) | bytes[o + 4 * i + 3];
      for (let i = 16; i < 64; i++) { const a = W[i - 15], b = W[i - 2];
        W[i] = (W[i - 16] + (r(a, 7) ^ r(a, 18) ^ (a >>> 3)) + W[i - 7] + (r(b, 17) ^ r(b, 19) ^ (b >>> 10))) | 0; }
      let [a, b, c, d, e, f, g, h] = H;
      for (let i = 0; i < 64; i++) {
        const t1 = (h + (r(e, 6) ^ r(e, 11) ^ r(e, 25)) + ((e & f) ^ (~e & g)) + K[i] + W[i]) | 0;
        const t2 = ((r(a, 2) ^ r(a, 13) ^ r(a, 22)) + ((a & b) ^ (a & c) ^ (b & c))) | 0;
        h = g; g = f; f = e; e = (d + t1) | 0; d = c; c = b; b = a; a = (t1 + t2) | 0;
      }
      H[0] = (H[0] + a) | 0; H[1] = (H[1] + b) | 0; H[2] = (H[2] + c) | 0; H[3] = (H[3] + d) | 0;
      H[4] = (H[4] + e) | 0; H[5] = (H[5] + f) | 0; H[6] = (H[6] + g) | 0; H[7] = (H[7] + h) | 0;
    }
    return H.map(x => (x >>> 0).toString(16).padStart(8, "0")).join("");
  }
  const isOwnerWord = w => { w = w.toLowerCase(); return OWNER_WORDS.has(sha256(w)) ||
    (w.length >= OWNER_STEM_LEN && OWNER_STEMS.has(sha256(w.slice(0, OWNER_STEM_LEN)))); };
  function useOwnerNames(words, stems) {
    const prev = [OWNER_WORDS, OWNER_STEMS, OWNER_STEM_LEN];
    OWNER_WORDS = new Set(words.map(x => sha256(x.toLowerCase())));
    OWNER_STEMS = new Set(stems.map(x => sha256(x.toLowerCase())));
    if (stems.length) OWNER_STEM_LEN = stems[0].length;
    return () => { [OWNER_WORDS, OWNER_STEMS, OWNER_STEM_LEN] = prev; };
  }
  const MAKER = "Blazeinchue";

  function dev() {
    try { if (root && root.ARGUS_DEV === true) return true; } catch (e) {}
    try { return typeof localStorage !== "undefined" && localStorage.getItem("argus.dev") === "1"; } catch (e) { return false; }
  }
  const leaks = s => RE().test(String(s || ""));
  const leaksOwner = s => (String(s || "").match(/\w+/g) || []).some(isOwnerWord);
  function scrub(s) {
    s = String(s == null ? "" : s);
    if (dev() || !leaks(s)) return s;
    return s.replace(RE(), "the model").replace(/\b(the model)(?:[\s,/·|-]+the model\b)+/gi, "$1")
      .replace(/\(the model\)/g, "").replace(/\s{2,}/g, " ").trim();
  }
  // The footer / model pill: kept when clean, else "Argus".
  const route = s => (!dev() && leaks(s)) ? "Argus" : String(s || "");
  // "X didn't answer, so Y did": never shown.
  const note = s => (!dev() && leaks(s)) ? "" : String(s || "");

  const api = { NAMES, MAKER, dev, leaks, leaksOwner, scrub, route, note, sha256, useOwnerNames };
  if (typeof module === "object" && module.exports) module.exports = api;
  if (root) root.PRIVACY = api;
})(typeof window !== "undefined" ? window : null);
