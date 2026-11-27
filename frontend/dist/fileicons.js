// File & folder type icons + smart @ folder discovery (plain JS, browser + Node).
// Every SVG uses rounded caps/joins and rounded corners so ci/nosquare.test.js stays green.
const FileIcons = (() => {
  const EXT = {
    html: "html", htm: "html", xhtml: "html",
    png: "image", jpg: "image", jpeg: "image", gif: "image", webp: "image", svg: "image",
    ico: "image", bmp: "image", avif: "image", heic: "image", heif: "image", tif: "image", tiff: "image",
    css: "css", scss: "css", sass: "css", less: "css",
    js: "js", mjs: "js", cjs: "js", jsx: "js",
    ts: "ts", tsx: "ts", mts: "ts", cts: "ts",
    go: "code", py: "code", rs: "code", c: "code", h: "code", cpp: "code", cc: "code", hpp: "code",
    java: "code", kt: "code", swift: "code", rb: "code", php: "code", sh: "code", bash: "code", zsh: "code", fish: "code", sql: "code", lua: "code", zig: "code",
    json: "config", jsonc: "config", yaml: "config", yml: "config", toml: "config", xml: "config", ini: "config", conf: "config", env: "config", lock: "config",
    md: "doc", mdx: "doc", txt: "doc", rst: "doc", log: "doc", pdf: "doc", doc: "doc", docx: "doc", rtf: "doc",
    csv: "sheet", tsv: "sheet", xls: "sheet", xlsx: "sheet", ods: "sheet",
    mp3: "audio", wav: "audio", flac: "audio", ogg: "audio", m4a: "audio", aac: "audio", opus: "audio",
    mp4: "video", mkv: "video", mov: "video", webm: "video", avi: "video", m4v: "video",
    zip: "pkg", tar: "pkg", gz: "pkg", tgz: "pkg", xz: "pkg", zst: "pkg", bz2: "pkg", "7z": "pkg", rar: "pkg",
    deb: "pkg", rpm: "pkg", pkg: "pkg", appimage: "pkg", dmg: "pkg", exe: "pkg", msi: "pkg",
  };

  function kind(p, isDir) {
    const s = String(p || "").trim();
    if (isDir || s.endsWith("/")) return "folder";
    const base = s.split(/[\\/]/).pop() || "";
    const low = base.toLowerCase();
    if (low === "dockerfile" || low === "makefile" || low === "justfile") return "code";
    if (low === "readme" || low === "license") return "doc";
    if (low.startsWith(".env")) return "config";
    const i = low.lastIndexOf(".");
    if (i <= 0 || i === low.length - 1) return "file";
    return EXT[low.slice(i + 1)] || "file";
  }

  // Crisp 24x24 vector glyphs. HTML uses the classic HTML5 shield emblem; folders use a real folder silhouette;
  // images use a framed landscape icon; anything without a clear type uses a clean normal file icon.
  const GLYPH = {
    folder: '<path class="f-fill" d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
    // Classic HTML5 shield badge with the crisp "5"
    html: '<path class="f-solid" d="M4.2 3.2h15.6l-1.45 15.6L12 20.8l-6.35-2L4.2 3.2Z"/><path class="f-cut" d="M16.1 7.6H8.3l.35 3.6h7l-.45 4.4-3.2.95-3.2-.95-.2-2"/>',
    image: '<rect class="f-fill" x="3" y="3" width="18" height="18" rx="3"/><circle cx="9" cy="9" r="1.8"/><path d="m21 15-4.4-4.4a2 2 0 0 0-2.82 0L6 18.4"/>',
    css: '<path class="f-solid" d="M4.2 3.2h15.6l-1.45 15.6L12 20.8l-6.35-2L4.2 3.2Z"/><path class="f-cut" d="M8.2 7.8h7.6l-.5 3.4H9.4m5.7 0-.4 4.3-2.7.85-2.7-.85-.2-1.8"/>',
    js: '<rect class="f-fill" x="3" y="3" width="18" height="18" rx="3.5"/><path d="M10.2 9.5v5.1a1.9 1.9 0 0 1-1.9 1.9h-.5"/><path d="M16.4 10.7a1.8 1.8 0 0 0-1.7-1.2c-1 0-1.7.6-1.7 1.4 0 .9.7 1.3 1.8 1.6 1.1.3 1.8.8 1.8 1.8 0 1-.8 1.7-2 1.7-.9 0-1.6-.4-2-1.1"/>',
    ts: '<rect class="f-fill" x="3" y="3" width="18" height="18" rx="3.5"/><path d="M7 10h4.6M9.3 10v6.5"/><path d="M16.9 11a1.7 1.7 0 0 0-1.6-1c-.9 0-1.6.5-1.6 1.3 0 .8.6 1.2 1.6 1.5 1 .3 1.7.7 1.7 1.7 0 1-.8 1.6-1.9 1.6-.8 0-1.5-.3-1.9-1"/>',
    code: '<path class="f-fill" d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="m10 13-2 2 2 2M14 13l2 2-2 2"/>',
    config: '<path d="M8 4H7a2 2 0 0 0-2 2v3.5A2 2 0 0 1 3.5 11v2A2 2 0 0 1 5 14.5V18a2 2 0 0 0 2 2h1"/><path d="M16 4h1a2 2 0 0 1 2 2v3.5a2 2 0 0 0 1.5 1.5v2a2 2 0 0 0-1.5 1.5V18a2 2 0 0 1-2 2h-1"/>',
    doc: '<path class="f-fill" d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M8 13h8M8 17h5"/>',
    sheet: '<rect class="f-fill" x="3" y="3" width="18" height="18" rx="3"/><path d="M3 9h18M3 15h18M9 3v18"/>',
    audio: '<path d="M9 18V6l11-2v12"/><circle class="f-fill" cx="6.5" cy="18" r="2.5"/><circle class="f-fill" cx="17.5" cy="16" r="2.5"/>',
    video: '<rect class="f-fill" x="2.5" y="4.5" width="19" height="15" rx="3"/><path d="m10 9.5 5 2.5-5 2.5Z"/>',
    pkg: '<path class="f-fill" d="M12 2.5 20 7v10l-8 4.5L4 17V7l8-4.5Z"/><path d="M12 12 20 7.5M12 12v9.5M12 12 4 7.5"/>',
    file: '<path class="f-fill" d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>',
    up: '<path d="M9 14 4 9l5-5"/><path d="M4 9h11a4 4 0 0 1 0 8h-1"/>',
    browse: '<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/><path d="M12 11v6M9 14h6"/>',
  };

  function svg(p, isDir, cls = "") {
    const k = GLYPH[p] && isDir === "glyph" ? p : kind(p, isDir);
    return `<span class="fic fic-${k}${cls ? " " + cls : ""}" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">${GLYPH[k] || GLYPH.file}</svg></span>`;
  }

  // Extract all unique folders and their total file counts from a flat relative file list.
  function folderStats(files) {
    const counts = new Map();
    for (const raw of files || []) {
      const f = String(raw || "").replace(/\\/g, "/").replace(/^\/+/, "");
      let idx = f.indexOf("/");
      while (idx > 0) {
        const dir = f.slice(0, idx);
        counts.set(dir, (counts.get(dir) || 0) + 1);
        idx = f.indexOf("/", idx + 1);
      }
    }
    return counts;
  }

  function joinPath(root, rel) {
    const r = String(root || "").replace(/[\\/]+$/, "");
    const p = String(rel || "").replace(/^[\\/]+/, "");
    if (!r) return p;
    if (!p) return r;
    return r + "/" + p;
  }

  function splitRel(rel) {
    const clean = String(rel || "").replace(/\/+$/, "");
    const i = clean.lastIndexOf("/");
    return i < 0 ? { dir: "", base: clean } : { dir: clean.slice(0, i), base: clean.slice(i + 1) };
  }

  function trimSlash(s) { return String(s || "").replace(/[\\/]+$/, ""); }

  // Discover folders and files for the @ picker.
  // Supports: empty query (top-level folders first + files), folder drill-in ("dir/"),
  // root/home prefix discovery ("/home", "/home/luke/...", "~/..."), fuzzy search across both
  // folders and files, and external filesystem path discovery ("/etc", "/opt/...").
  function discover(files, rawQuery, opts = {}) {
    const list = (files || []).map(f => String(f || "").replace(/\\/g, "/").replace(/^\/+/, "")).filter(Boolean);
    const counts = folderStats(list);
    const root = trimSlash(opts.root || "");
    const home = trimSlash(opts.home || "");
    const qRaw = String(rawQuery || "").replace(/\\/g, "/");
    const rank = opts.rank || ((arr, q) => {
      const lq = q.toLowerCase();
      return arr.filter(x => !lq || x.name.toLowerCase().includes(lq));
    });
    const matchName = opts.matchName || (() => null);

    // Build known root prefixes that map to `files` (e.g. "/home/luke" and "~").
    const rootLower = root.toLowerCase(), homeLower = home.toLowerCase();
    const isHomeRoot = root && home && rootLower === homeLower;
    const displayRoot = root ? (home && root.startsWith(home) ? "~" + root.slice(home.length) : root) : "";

    let q = qRaw;
    let prefixMode = false; // user typed a prefix of root (e.g. "/home" when root is "/home/luke")
    let externalPath = "";

    if (qRaw === "~" || qRaw === "~/") {
      if (isHomeRoot) { q = ""; prefixMode = true; }
      else if (home) externalPath = home;
    } else if (qRaw.startsWith("~/")) {
      if (isHomeRoot) q = qRaw.slice(2);
      else if (root && home && root.startsWith(home + "/")) {
        const tail = qRaw.slice(2);
        const sub = root.slice(home.length + 1);
        if (tail === sub || tail === sub + "/") { q = ""; prefixMode = true; }
        else if (tail.startsWith(sub + "/")) q = tail.slice(sub.length + 1);
        else if (sub.toLowerCase().startsWith(tail.toLowerCase())) { q = ""; prefixMode = true; }
        else externalPath = home + "/" + tail;
      } else if (home) externalPath = home + "/" + qRaw.slice(2);
    } else if (qRaw.startsWith("/")) {
      const ql = qRaw.toLowerCase();
      if (root && (ql === rootLower || ql === rootLower + "/")) {
        q = ""; prefixMode = true;
      } else if (root && ql.startsWith(rootLower + "/")) {
        q = qRaw.slice(root.length + 1);
      } else if (root && rootLower.startsWith(ql.replace(/\/+$/, "") || "/")) {
        q = ""; prefixMode = true;
      } else {
        externalPath = qRaw;
      }
    } else if (qRaw.startsWith("../") || qRaw === "..") {
      externalPath = qRaw;
    }

    const fmtCount = n => `${n} file${n === 1 ? "" : "s"}`;
    const makeDir = (rel, label, meta, extra = {}) => {
      const sp = splitRel(rel);
      return {
        name: rel ? rel + "/" : (displayRoot || "/"),
        label: label || sp.base,
        parent: extra.parent != null ? extra.parent : sp.dir,
        dir: true,
        drill: rel ? rel + "/" : "",
        fullPath: joinPath(root, rel),
        meta: meta || fmtCount(counts.get(rel) || 0),
        count: counts.get(rel) || 0,
        _pos: extra._pos || null,
        ...extra,
      };
    };
    const makeFile = (rel, pos) => {
      const sp = splitRel(rel);
      return {
        name: rel,
        label: sp.base,
        parent: sp.dir,
        dir: false,
        fullPath: joinPath(root, rel),
        meta: "",
        _pos: pos || null,
      };
    };

    // External path outside current working folder (e.g. "/etc", "/opt/Paper")
    if (externalPath) {
      const cleanExt = externalPath.replace(/\/+$/, "") || "/";
      const items = [];
      // Also match saved projects whose folder matches externalPath
      const projects = opts.projects || [];
      for (const pr of projects) {
        const pf = trimSlash(pr.folder || "");
        if (pf && pf.toLowerCase().includes(cleanExt.toLowerCase())) {
          items.push({
            name: pf, label: pr.name || splitRel(pf).base, parent: pf, dir: true,
            drill: "", fullPath: pf, meta: "Project folder", isProject: true,
          });
        }
      }
      return { items, externalPath: cleanExt, dirContext: cleanExt, rootLabel: displayRoot };
    }

    // Drilled into a folder (query ends with "/" like "Blaze-Projects/" or "Blaze-Projects/design/")
    const slashDir = q.endsWith("/") ? q.replace(/\/+$/, "") : "";
    if (!q || slashDir) {
      const items = [];
      // If user typed a prefix of root (e.g. "/home" -> matches "/home/luke"), surface the root folder first!
      if (prefixMode && root) {
        items.push(makeDir("", root, `${list.length} files`, { parent: isHomeRoot ? "Home folder" : "Current folder", isRoot: true }));
      }
      // If drilled into a subfolder, offer a clean ".." parent row
      if (slashDir) {
        const parentDir = splitRel(slashDir).dir;
        items.push({
          name: "..", label: "..", parent: parentDir ? parentDir + "/" : (displayRoot || "Root"),
          dir: true, isUp: true, drill: parentDir ? parentDir + "/" : "", fullPath: joinPath(root, parentDir),
          meta: "Parent folder",
        });
      }
      const prefix = slashDir ? slashDir + "/" : "";
      const directDirs = [...counts.keys()]
        .filter(d => d.startsWith(prefix) && !d.slice(prefix.length).includes("/"))
        .sort((a, b) => a.localeCompare(b));
      const directFiles = list
        .filter(f => f.startsWith(prefix) && !f.slice(prefix.length).includes("/"))
        .sort((a, b) => a.localeCompare(b));
      directDirs.forEach(d => items.push(makeDir(d)));
      directFiles.forEach(f => items.push(makeFile(f)));
      // When at root and there are few direct files, include a preview of nested files too so "@" stays immediately handy
      if (!slashDir && items.length < 30) {
        const seen = new Set(directFiles);
        for (const f of list) {
          if (items.length >= 30) break;
          if (!seen.has(f)) items.push(makeFile(f));
        }
      }
      return {
        items: items.slice(0, 40),
        externalPath: "",
        dirContext: slashDir ? `${displayRoot ? displayRoot + "/" : ""}${slashDir}/` : (displayRoot || ""),
        rootLabel: displayRoot,
      };
    }

    // Filtered search across BOTH folders and files
    const ql = q.toLowerCase();
    const candidates = [
      ...[...counts.keys()].map(d => {
        const sp = splitRel(d);
        return { name: d, base: sp.base, dir: true };
      }),
      ...list.map(f => {
        const sp = splitRel(f);
        return { name: f, base: sp.base, dir: false };
      }),
    ];
    const ranked = rank(candidates, q, { desc: () => "" })
      .map(x => {
        const m = matchName(x.base, ql);
        return { ...x, tier: m ? m.tier : 9 };
      })
      .sort((a, b) => (a.tier - b.tier) || (a.dir === b.dir ? 0 : a.dir ? -1 : 1))
      .slice(0, 35);

    const items = ranked.map(x => {
      // Map full-path highlight positions onto basename where applicable
      const sp = splitRel(x.name);
      const offset = sp.dir ? sp.dir.length + 1 : 0;
      const basePos = x._pos ? x._pos.filter(i => i >= offset).map(i => i - offset) : null;
      return x.dir ? makeDir(x.name, sp.base, null, { _pos: basePos, _fullPos: x._pos }) : makeFile(x.name, basePos);
    });

    return { items, externalPath: "", dirContext: displayRoot, rootLabel: displayRoot };
  }

  return { kind, svg, folderStats, discover, joinPath, splitRel };
})();

if (typeof window !== "undefined") window.FileIcons = FileIcons;
if (typeof module !== "undefined" && module.exports) module.exports = FileIcons;
