// The in-app file viewer's pure rules (viewer.js; Go side viewer_app.go). Node-testable: ci/viewer-logic.test.js.
(function (root) {
  // CSV / TSV: RFC 4180 quoting, CRLF or LF, a delimiter guessed from the first lines unless given.
  function sniffDelim(text, ext) {
    if (ext === "tsv") return "\t";
    const head = String(text).split(/\r?\n/, 5).join("\n");
    let best = ",", bestN = 0;
    for (const d of [",", "\t", ";", "|"]) {
      const n = head.split(d).length - 1;
      if (n > bestN) { best = d; bestN = n; }
    }
    return best;
  }
  function parseCSV(text, delim, maxRows) {
    text = String(text || "").replace(/^\uFEFF/, "");
    const rows = [];
    let row = [], cell = "", q = false, i = 0, truncated = false;
    const max = maxRows == null ? Infinity : maxRows;
    const endRow = () => { row.push(cell); cell = ""; if (rows.length < max) rows.push(row); else truncated = true; row = []; };
    while (i < text.length && !truncated) {
      const c = text[i];
      if (q) {
        if (c === '"') { if (text[i + 1] === '"') { cell += '"'; i += 2; continue; } q = false; i++; continue; }
        cell += c; i++; continue;
      }
      if (c === '"' && cell === "") { q = true; i++; continue; }
      if (c === delim) { row.push(cell); cell = ""; i++; continue; }
      if (c === "\r" && text[i + 1] === "\n") { endRow(); i += 2; continue; }
      if (c === "\n" || c === "\r") { endRow(); i++; continue; }
      cell += c; i++;
    }
    if (!truncated && (cell !== "" || row.length)) endRow();
    const cols = rows.reduce((m, r) => Math.max(m, r.length), 0);
    return { rows, cols, truncated };
  }

  // A hex dump: 16 bytes a line, the offset, the bytes and their printable ASCII.
  function hexDump(hex, cols) {
    cols = cols || 16;
    const bytes = [];
    for (let i = 0; i + 1 < String(hex || "").length; i += 2) bytes.push(parseInt(hex.substr(i, 2), 16));
    const out = [];
    for (let o = 0; o < bytes.length; o += cols) {
      const b = bytes.slice(o, o + cols);
      out.push({
        off: o.toString(16).padStart(8, "0"),
        hex: b.map(x => x.toString(16).padStart(2, "0")).join(" "),
        ascii: b.map(x => (x >= 32 && x < 127 ? String.fromCharCode(x) : ".")).join(""),
      });
    }
    return out;
  }

  // The highlight.js language for a file, or "" for plain text.
  const LANG = {
    js: "javascript", mjs: "javascript", cjs: "javascript", jsx: "javascript", ts: "typescript", tsx: "typescript",
    go: "go", py: "python", rb: "ruby", rs: "rust", java: "java", kt: "kotlin", kts: "kotlin", swift: "swift",
    c: "c", h: "c", cc: "cpp", cpp: "cpp", cxx: "cpp", hpp: "cpp", hh: "cpp", cs: "csharp", m: "objectivec",
    php: "php", pl: "perl", lua: "lua", r: "r", scala: "scala", dart: "dart", sql: "sql", graphql: "graphql", gql: "graphql",
    sh: "bash", bash: "bash", zsh: "bash", fish: "bash", ps1: "powershell", bat: "dos", cmd: "dos",
    html: "xml", htm: "xml", xml: "xml", svg: "xml", plist: "xml", xsl: "xml", vue: "xml",
    css: "css", scss: "scss", less: "less", json: "json", ipynb: "json", geojson: "json", webmanifest: "json",
    yaml: "yaml", yml: "yaml", toml: "ini", ini: "ini", cfg: "ini", conf: "ini", env: "bash", properties: "properties",
    md: "markdown", markdown: "markdown", diff: "diff", patch: "diff", dockerfile: "dockerfile", makefile: "makefile", mk: "makefile",
    gradle: "gradle", proto: "protobuf", tf: "ini", nix: "nix", ex: "elixir", exs: "elixir", erl: "erlang", hs: "haskell",
    clj: "clojure", jl: "julia", zig: "zig", vb: "vbnet", asm: "x86asm", s: "x86asm", wasm: "wasm", tex: "latex", cmake: "cmake",
  };
  function langOf(name) {
    const n = String(name || "").toLowerCase(), base = n.split(/[\\/]/).pop();
    if (base === "dockerfile" || base.startsWith("dockerfile.")) return "dockerfile";
    if (base === "makefile" || base === "gnumakefile") return "makefile";
    if (base === "cmakelists.txt") return "cmake";
    if (base === ".bashrc" || base === ".zshrc" || base === ".profile" || base === ".bash_profile") return "bash";
    if (base === "go.mod" || base === "go.sum") return "go";
    const i = base.lastIndexOf(".");
    return i > 0 || (i === 0 && base.length > 1) ? LANG[base.slice(i + 1)] || "" : "";
  }

  function fmtBytes(n) {
    n = +n || 0;
    if (n < 1024) return n + " B";
    const u = ["KB", "MB", "GB", "TB"];
    let i = -1;
    do { n /= 1024; i++; } while (n >= 1024 && i < u.length - 1);
    return (n >= 100 ? Math.round(n) : n >= 10 ? n.toFixed(1).replace(/\.0$/, "") : n.toFixed(1).replace(/\.0$/, "")) + " " + u[i];
  }

  // JSON: the value, or where it broke (line and column, from 1). Engines word their errors differently and
  // WebKit gives no position, so the place is found by a small scanner of our own.
  function jsonErrorAt(s) {
    let i = 0;
    const ws = () => { while (i < s.length && " \t\n\r".includes(s[i])) i++; };
    const fail = () => { throw i; };
    const lit = w => { if (s.startsWith(w, i)) i += w.length; else fail(); };
    function str() {
      i++;
      while (i < s.length) {
        const c = s[i];
        if (c === '"') { i++; return; }
        if (c === "\\") { const e = s[i + 1]; if (e === "u") { if (!/^[0-9a-fA-F]{4}$/.test(s.substr(i + 2, 4))) fail(); i += 6; } else if ('"\\/bfnrt'.includes(e)) i += 2; else { i++; fail(); } continue; }
        if (c < " ") fail();
        i++;
      }
      fail();
    }
    function num() { const m = /^-?(0|[1-9]\d*)(\.\d+)?([eE][+-]?\d+)?/.exec(s.slice(i)); if (!m || !m[0] || m[0] === "-") fail(); i += m[0].length; }
    function val() {
      ws();
      const c = s[i];
      if (c === "{") { i++; ws(); if (s[i] === "}") { i++; return; } for (;;) { ws(); if (s[i] !== '"') fail(); str(); ws(); if (s[i] !== ":") fail(); i++; val(); ws(); if (s[i] === ",") { i++; continue; } if (s[i] === "}") { i++; return; } fail(); } }
      if (c === "[") { i++; ws(); if (s[i] === "]") { i++; return; } for (;;) { val(); ws(); if (s[i] === ",") { i++; continue; } if (s[i] === "]") { i++; return; } fail(); } }
      if (c === '"') return str();
      if (c === "t") return lit("true");
      if (c === "f") return lit("false");
      if (c === "n") return lit("null");
      if (c === "-" || (c >= "0" && c <= "9")) return num();
      fail();
    }
    try { val(); ws(); if (i < s.length) fail(); return -1; } catch (at) { return typeof at === "number" ? Math.min(at, s.length) : 0; }
  }
  function parseJSON(text) {
    const s = String(text || "").replace(/^\uFEFF/, "");
    try { return { ok: true, value: JSON.parse(s) }; } catch (e) {
      let pos = jsonErrorAt(s);
      if (pos < 0) pos = 0;
      const before = s.slice(0, pos).split("\n");
      return { ok: false, error: String(e && e.message || e), pos, line: before.length, col: before[before.length - 1].length + 1 };
    }
  }

  // Image zoom: steps between 10% and 800%.
  const ZOOMS = [0.1, 0.25, 0.33, 0.5, 0.67, 0.75, 1, 1.25, 1.5, 2, 3, 4, 6, 8];
  function nextZoom(z, dir) {
    if (dir > 0) return ZOOMS.find(s => s > z + 1e-6) || ZOOMS[ZOOMS.length - 1];
    return [...ZOOMS].reverse().find(s => s < z - 1e-6) || ZOOMS[0];
  }

  // The file before or after `cur` in a list of paths (no wrap), or "" at either end.
  function neighbor(list, cur, dir) {
    const i = (list || []).indexOf(cur);
    if (i < 0) return "";
    return list[i + dir] || "";
  }

  // An archive's entries as rows: the depth (for the indent), the last part of the name, a folder flag.
  function archiveRows(entries) {
    return (entries || []).map(e => {
      const parts = String(e.name).replace(/\/+$/, "").split("/");
      return { name: e.name, base: parts[parts.length - 1] || e.name, depth: Math.max(0, parts.length - 1), dir: !!e.dir, size: e.size || 0, mod: e.mod || "" };
    });
  }

  // Every place `q` appears in `text` (case-insensitive), as [start, end] pairs; capped.
  function findAll(text, q, cap) {
    const out = [];
    if (!q) return out;
    const t = String(text).toLowerCase(), s = String(q).toLowerCase();
    cap = cap || 10000;
    for (let i = t.indexOf(s); i >= 0 && out.length < cap; i = t.indexOf(s, i + s.length)) out.push([i, i + s.length]);
    return out;
  }

  // Column letters as a spreadsheet names them: 0 → A, 25 → Z, 26 → AA.
  function colName(i) {
    let s = "";
    for (i = i + 1; i > 0; i = Math.floor((i - 1) / 26)) s = String.fromCharCode(65 + ((i - 1) % 26)) + s;
    return s;
  }

  // What a kind is called in the viewer's header.
  const KIND_LABEL = { image: "Image", video: "Video", audio: "Audio", pdf: "PDF", doc: "Document", markdown: "Markdown", csv: "Table",
    json: "JSON", html: "HTML", text: "Text", archive: "Archive", font: "Font", binary: "File", folder: "Folder", error: "File" };
  function kindLabel(kind, ext) {
    if (kind === "doc") return ({ docx: "Word document", xlsx: "Excel workbook", xlsm: "Excel workbook", pptx: "PowerPoint deck" })[ext] || "Document";
    if (kind === "text" && langOf("x." + ext)) return (ext || "").toUpperCase() + " source";
    return KIND_LABEL[kind] || "File";
  }

  const api = { sniffDelim, parseCSV, hexDump, langOf, fmtBytes, parseJSON, jsonErrorAt, ZOOMS, nextZoom, neighbor, archiveRows, findAll, colName, kindLabel };
  if (typeof module !== "undefined" && module.exports) module.exports = api;
  else root.ArgusViewerLogic = api;
})(typeof window !== "undefined" ? window : this);
