// The in-app file viewer (Dec 2026). One window over the app shows any file Argus can read: pictures (zoom, pan,
// rotate), video and audio (the WebView's player, seeking through byte ranges), PDFs (PDF.js, with the PDF's text as
// a fallback), Word / Excel / PowerPoint (through internal/dockit), Markdown, CSV and TSV, JSON (a tree), HTML (its
// source, and a preview in a frame with scripts off), code and text (highlight.js, line numbers, wrap, find),
// archives (their entries, nothing extracted), fonts (a type specimen) and anything else as a hex view. Every view has
// "Open with app" for when the system's app does it better.
//
//   ArgusViewer.open("/path/to/file", { list: [paths…] })   from the Files app (← and → walk the list)
//   ArgusViewer.openReply("/argus/file/<key>/<name>")         from a file card in a reply
//
// Go side: viewer_app.go (ViewerOpen, ViewerOpenReply, ViewerDoc, ViewerArchive, the /argus/view/ route).
const ArgusViewer = (() => {
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  const L = window.ArgusViewerLogic;
  const $ = (s, el = document) => el.querySelector(s);
  const $$ = (s, el = document) => [...el.querySelectorAll(s)];
  const esc = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const h = (tag, cls, html) => { const e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; };
  const IC = {
    x: '<path d="M4 4l8 8M12 4l-8 8"/>', prev: '<path d="M10 3 5 8l5 5"/>', next: '<path d="m6 3 5 5-5 5"/>',
    plus: '<path d="M8 3v10M3 8h10"/>', minus: '<path d="M3 8h10"/>', fit: '<path d="M3 6V3h3M10 3h3v3M13 10v3h-3M6 13H3v-3"/>',
    rotate: '<path d="M13 8a5 5 0 1 1-1.5-3.6"/><path d="M13 2.5v2.8h-2.8"/>', app: '<path d="M9 3h4v4M13 3 7.5 8.5M12 9.5V13H3V4h3.5"/>',
    folder: '<path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.8l1.5 1.5h4.7A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z"/>',
    copy: '<rect x="5" y="5" width="8" height="8" rx="1.5"/><path d="M3 10.5V4.5A1.5 1.5 0 0 1 4.5 3h6"/>', wrap: '<path d="M2 4h12M2 8h9.5a2 2 0 0 1 0 4H8m1.5-1.5L8 12l1.5 1.5M2 12h3"/>',
    search: '<circle cx="7" cy="7" r="4.5"/><path d="m10.5 10.5 3 3"/>', up: '<path d="m4 10 4-4 4 4"/>', down: '<path d="m4 6 4 4 4-4"/>',
    note: '<path d="M6 12.5V3.5l7-1.5v9"/><circle cx="4.5" cy="12.5" r="1.8"/><circle cx="11.5" cy="11" r="1.8"/>',
  };
  const ic = (n, cls = "i") => `<svg class="${cls}" viewBox="0 0 16 16" aria-hidden="true">${IC[n] || ""}</svg>`;
  const TEXT_HL_MAX = 400 * 1024; // highlight.js runs on files up to this size; bigger ones are shown plain
  const CSV_ROWS = 5000, PDF_SCALE = 1.25;

  let bg = null, cur = null, list = [], back = null, seq = 0, onKey = null;
  const st = { zoom: 1, rot: 0, fit: true, wrap: false, find: "", hit: 0, mode: "", sheet: "" };

  // ---------------------------------------------------------------- open / close
  async function open(src, opts = {}) {
    list = Array.isArray(opts.list) ? opts.list.slice() : [];
    if (!bg) mount();
    return load(typeof src === "string" ? { path: src } : src || {});
  }
  function openReply(href) { list = []; if (!bg) mount(); return load({ href }); }
  // openImage(url, name): a picture that is already in the page (a chat attachment's preview, a picture in a reply).
  // No Go call: the image view draws the URL itself, so zoom, pan and rotate work. Path, folder and app actions hide,
  // since there is no file behind a web or data URL.
  function openImage(url, name) {
    if (!url) return null;
    list = []; if (!bg) mount();
    seq++; stopMedia();
    Object.assign(st, { zoom: 1, rot: 0, fit: true, find: "", hit: 0, mode: "", sheet: "" });
    const nm = name || (String(url).startsWith("data:") ? "Picture" : decodeURIComponent(String(url).split(/[?#]/)[0].split("/").pop() || "Picture"));
    cur = { src: { url }, kind: "image", url, name: nm, size: 0 };
    paintHead(cur, cur.src);
    $(".vw-s", bg).textContent = "Picture";
    $(".vw-app", bg).hidden = $(".vw-reveal", bg).hidden = $(".vw-copy", bg).hidden = true;
    const body = $(".vw-b", bg);
    body.className = "vw-b k-image"; body.onscroll = null; body.innerHTML = "";
    VIEWS.image(body, cur);
    return cur;
  }
  async function load(src) {
    const my = ++seq;
    Object.assign(st, { zoom: 1, rot: 0, fit: true, find: "", hit: 0, mode: "", sheet: "" });
    stopMedia();
    paintHead({ name: src.path ? src.path.split(/[\\/]/).pop() : "", kind: "", size: 0 }, src);
    const body = $(".vw-b", bg);
    body.className = "vw-b"; body.onscroll = null; body.innerHTML = `<div class="vw-wait"><argus-emblem size="26" live></argus-emblem></div>`;
    let f = null;
    try { f = src.href ? await API().ViewerOpenReply(src.href) : await API().ViewerOpen(src.path); } catch (e) { f = { kind: "error", error: String((e && e.message) || e) }; }
    if (my !== seq || !bg) return null;
    f = f || { kind: "error", error: "The file couldn't be opened." };
    cur = Object.assign({ src }, f);
    paintHead(cur, src);
    body.innerHTML = "";
    body.classList.add("k-" + (cur.kind || "error"));
    try { await (VIEWS[cur.kind] || VIEWS.error)(body, cur, my); } catch (e) { if (my === seq) fallback(body, cur, "This file couldn't be shown: " + ((e && e.message) || e)); }
    return cur;
  }
  function mount() {
    back = document.activeElement;
    bg = h("div", "vw-bg");
    bg.innerHTML = `<div class="vw" role="dialog" aria-modal="true" aria-label="File viewer">
      <div class="vw-h"><span class="vw-ic"></span><div class="vw-m"><div class="vw-n"></div><div class="vw-s"></div></div>
        <div class="vw-tools"></div><span class="vw-sp"></span>
        <div class="vw-acts">
          <button class="vw-btn vw-prev" aria-label="Previous file" title="Previous (←)">${ic("prev")}</button>
          <button class="vw-btn vw-next" aria-label="Next file" title="Next (→)">${ic("next")}</button>
          <button class="vw-btn vw-copy" aria-label="Copy path" title="Copy path">${ic("copy")}</button>
          <button class="vw-btn vw-reveal" aria-label="Show in folder" title="Show in folder">${ic("folder")}</button>
          <button class="vw-pill vw-app" title="Open with this computer's app">${ic("app")}<span>Open with app</span></button>
          <button class="vw-btn vw-close" aria-label="Close" title="Close (Esc)">${ic("x")}</button>
        </div></div>
      <div class="vw-b"></div></div>`;
    document.body.append(bg);
    bg.addEventListener("mousedown", e => { if (e.target === bg) close(); });
    $(".vw-close", bg).onclick = close;
    $(".vw-prev", bg).onclick = () => step(-1);
    $(".vw-next", bg).onclick = () => step(1);
    $(".vw-app", bg).onclick = openWithApp;
    $(".vw-reveal", bg).onclick = reveal;
    $(".vw-copy", bg).onclick = () => { if (cur && cur.path) copy(cur.path, "Path copied"); };
    onKey = e => keys(e);
    document.addEventListener("keydown", onKey, true);
    window.addEventListener("resize", onResize);
    requestAnimationFrame(() => bg && bg.classList.add("in"));
    setTimeout(() => { const c = bg && $(".vw-close", bg); if (c) c.focus(); }, 0);
  }
  function close() {
    if (!bg) return;
    seq++;
    stopMedia();
    document.removeEventListener("keydown", onKey, true);
    window.removeEventListener("resize", onResize);
    bg.remove(); bg = null; cur = null; list = [];
    if (back && back.focus && back.isConnected) back.focus();
    back = null;
  }
  const isOpen = () => !!bg;
  function onResize() { if (cur && cur.kind === "image" && st.fit) applyImage(); }
  // The code tools (find, wrap, copy) only while code is on screen.
  function dropCodeTools() { if (bg) $$(".vw-tools .vw-findb, .vw-tools .vw-wrapb, .vw-tools .vw-copyt", bg).forEach(b => b.remove()); closeFind(); }
  function step(dir) {
    if (!cur || !cur.src.path) return;
    const p = L.neighbor(list, cur.src.path, dir);
    if (p) load({ path: p });
  }
  function stopMedia() { if (bg) $$("video, audio", bg).forEach(m => { try { m.onerror = null; m.pause(); m.removeAttribute("src"); m.load && m.load(); } catch (e) {} }); }
  function openWithApp() {
    if (!cur || cur.src.url) return;
    const p = cur.src.href ? API().OpenReplyFile(cur.src.href) : API().FMOpen(cur.src.path);
    Promise.resolve(p).then(why => { if (why && typeof why === "string") toast(why); }).catch(e => toast(String((e && e.message) || e)));
  }
  function reveal() {
    if (!cur || cur.src.url) return;
    if (cur.src.href) API().RevealReplyFile(cur.src.href); else API().RevealFile(cur.path || cur.src.path);
  }
  function copy(text, msg) {
    // navigator.clipboard is refused in some WebViews (WebKitGTK); fall back to the Wails runtime,
    // as postkit.js and writing.js do, and only say "copied" when something took the text.
    const viaRuntime = () => {
      try { if (window.runtime && window.runtime.ClipboardSetText) return Promise.resolve(window.runtime.ClipboardSetText(text)).catch(() => false); } catch (e) {}
      return Promise.resolve(false);
    };
    const report = ok => toast(ok ? msg : "Couldn't copy");
    try { navigator.clipboard.writeText(text).then(() => report(true), () => viaRuntime().then(report)); } catch (e) { viaRuntime().then(report); }
  }
  function toast(msg) {
    if (!bg) return;
    let t = $(".vw-toast", bg);
    if (!t) { t = h("div", "vw-toast"); t.setAttribute("role", "status"); $(".vw", bg).append(t); }
    t.textContent = msg; t.classList.add("in");
    clearTimeout(t._t); t._t = setTimeout(() => t.classList.remove("in"), 1800);
  }

  function paintHead(f, src) {
    const name = f.name || "";
    $(".vw-ic", bg).innerHTML = window.FileIcons ? FileIcons.svg(name, f.kind === "folder", "vw-fi") : "";
    $(".vw-n", bg).textContent = name; $(".vw-n", bg).title = f.path || name;
    const bits = [];
    if (f.kind) bits.push(L.kindLabel(f.kind, f.ext));
    if (f.kind && f.kind !== "folder" && f.kind !== "error") bits.push(L.fmtBytes(f.size));
    if (f.mod_text) bits.push(f.mod_text);
    $(".vw-s", bg).textContent = bits.join(" \u00b7 ");
    $(".vw-tools", bg).innerHTML = "";
    const many = !!src.path && list.length > 1;
    $(".vw-prev", bg).hidden = $(".vw-next", bg).hidden = !many;
    if (many) { $(".vw-prev", bg).disabled = !L.neighbor(list, src.path, -1); $(".vw-next", bg).disabled = !L.neighbor(list, src.path, 1); }
    $(".vw-copy", bg).hidden = !f.path;
    $(".vw-app", bg).hidden = !f.kind || f.kind === "folder" || (f.kind === "error" && !f.url);
    $(".vw-reveal", bg).hidden = !f.kind || (f.kind === "error" && !f.path && !src.href);
  }
  function tool(icon, label, fn, extra) {
    const b = h("button", "vw-btn" + (extra ? " " + extra : ""), ic(icon)); b.setAttribute("aria-label", label); b.title = label; b.onclick = fn;
    $(".vw-tools", bg).append(b); return b;
  }
  function seg(items, on, fn) {
    const s = h("div", "vw-seg");
    s.innerHTML = items.map(([id, n]) => `<button data-v="${esc(id)}" class="${id === on ? "on" : ""}" aria-pressed="${id === on}">${esc(n)}</button>`).join("");
    $$("button", s).forEach(b => b.onclick = () => { $$("button", s).forEach(x => { x.classList.toggle("on", x === b); x.setAttribute("aria-pressed", x === b); }); fn(b.dataset.v); });
    $(".vw-tools", bg).append(s); return s;
  }
  function fallback(body, f, why) {
    body.innerHTML = `<div class="vw-empty">${window.FileIcons ? FileIcons.svg(f.name || "", false, "vw-bigfi") : ""}<b>${esc(why)}</b>${f.url ? `<button class="vw-pill accent vw-fb-app">${ic("app")}<span>Open with app</span></button>` : ""}</div>`;
    const b = $(".vw-fb-app", body); if (b) b.onclick = openWithApp;
  }

  function keys(e) {
    if (!bg) return;
    const tag = (e.target && e.target.tagName) || "", typing = /INPUT|TEXTAREA|SELECT/.test(tag) || (e.target && e.target.isContentEditable);
    if (e.key === "Escape") {
      if (typing && e.target.closest(".vw-find")) { e.preventDefault(); e.stopPropagation(); closeFind(); return; }
      e.preventDefault(); e.stopPropagation(); close(); return;
    }
    if ((e.ctrlKey || e.metaKey) && (e.key === "f" || e.key === "F") && $(".vw-b .vw-code", bg)) { e.preventDefault(); e.stopPropagation(); openFind(); return; }
    if (typing || /VIDEO|AUDIO/.test(tag) || e.ctrlKey || e.metaKey || e.altKey) return;
    if (e.key === "ArrowLeft") { e.preventDefault(); e.stopPropagation(); step(-1); }
    else if (e.key === "ArrowRight") { e.preventDefault(); e.stopPropagation(); step(1); }
    else if (cur && cur.kind === "image" && (e.key === "+" || e.key === "=")) { e.preventDefault(); zoomBy(1); }
    else if (cur && cur.kind === "image" && e.key === "-") { e.preventDefault(); zoomBy(-1); }
    else if (cur && cur.kind === "image" && e.key === "0") { e.preventDefault(); fitImage(); }
  }

  // ---------------------------------------------------------------- the views
  const VIEWS = {};

  // Pictures: fit to the window, or zoom in steps (buttons, + / -, Ctrl+wheel), drag to pan, rotate a quarter turn.
  VIEWS.image = (body, f) => {
    body.innerHTML = `<div class="vw-stage"><img class="vw-img" alt="${esc(f.name)}" draggable="false"></div>`;
    const img = $(".vw-img", body), stage = $(".vw-stage", body);
    tool("minus", "Zoom out", () => zoomBy(-1));
    const pct = h("button", "vw-pill vw-zoom", "Fit"); pct.title = "Fit to window (0)"; pct.onclick = fitImage; $(".vw-tools", bg).append(pct);
    tool("plus", "Zoom in", () => zoomBy(1));
    tool("rotate", "Rotate", () => { st.rot = (st.rot + 90) % 360; applyImage(); });
    img.onload = () => { img.dataset.w = img.naturalWidth; img.dataset.h = img.naturalHeight; applyImage(); };
    img.onerror = () => fallback(body, f, "This picture's format can't be shown here.");
    img.src = f.url;
    stage.addEventListener("wheel", e => { if (!e.ctrlKey && !e.metaKey) return; e.preventDefault(); zoomBy(e.deltaY < 0 ? 1 : -1); }, { passive: false });
    let drag = null;
    stage.addEventListener("pointerdown", e => { if (st.fit) return; drag = { x: e.clientX, y: e.clientY, l: stage.scrollLeft, t: stage.scrollTop }; stage.classList.add("drag"); try { stage.setPointerCapture(e.pointerId); } catch (x) {} });
    stage.addEventListener("pointermove", e => { if (!drag) return; stage.scrollLeft = drag.l - (e.clientX - drag.x); stage.scrollTop = drag.t - (e.clientY - drag.y); });
    const end = () => { drag = null; stage.classList.remove("drag"); };
    stage.addEventListener("pointerup", end); stage.addEventListener("pointercancel", end);
    applyImage();
  };
  function zoomBy(dir) { st.zoom = L.nextZoom(st.fit ? fitScale() : st.zoom, dir); st.fit = false; applyImage(); }
  function fitImage() { st.fit = true; applyImage(); }
  function fitScale() {
    const img = bg && $(".vw-img", bg), stage = bg && $(".vw-stage", bg);
    if (!img || !stage || !+img.dataset.w) return 1;
    const turned = st.rot % 180 !== 0, w = turned ? +img.dataset.h : +img.dataset.w, hh = turned ? +img.dataset.w : +img.dataset.h;
    const sw = stage.clientWidth - 32, sh = stage.clientHeight - 32;
    if (sw <= 0 || sh <= 0) return 1;
    return Math.min(1, sw / w, sh / hh);
  }
  function applyImage() {
    const img = bg && $(".vw-img", bg); if (!img) return;
    const z = st.fit ? fitScale() : st.zoom;
    img.style.setProperty("--z", z); img.style.setProperty("--r", st.rot + "deg");
    img.style.width = +img.dataset.w ? Math.round(+img.dataset.w * z) + "px" : "";
    img.classList.toggle("fit", st.fit);
    const p = $(".vw-zoom", bg); if (p) p.textContent = st.fit ? "Fit" : Math.round(z * 100) + "%";
    const stage = $(".vw-stage", bg); if (stage) stage.classList.toggle("zoomed", !st.fit);
  }

  // Video and audio: the WebView's own player. Music pauses while a video or song plays here.
  function pauseMusic() { try { if (window.ArgusMusic && ArgusMusic.state().playing) ArgusMusic.toggle(); } catch (e) {} }
  // Where a video or song plays from, in order: the loopback server (f.stream; WebKitGTK and WKWebView stream
  // over http far better than over the app's own scheme), then the same-origin address, then a copy ffmpeg made
  // in a format this WebView plays (ViewerPlayable). Only when all of those fail does the page offer the app.
  function playMedia(el, body, f, why) {
    const tries = [f.stream, f.url].filter(Boolean);
    let i = 0, converted = false;
    el.onerror = async () => {
      if (!el.isConnected) return;
      if (++i < tries.length) { el.src = tries[i]; return; }
      if (!converted && f.url && API().ViewerPlayable) {
        converted = true;
        const wait = h("div", "vw-converting", `<span class="vw-spin"></span><span>Converting for playback…</span>`);
        el.parentNode && el.parentNode.append(wait);
        let p;
        try { p = await API().ViewerPlayable(f.url); } catch (e) { p = { error: String((e && e.message) || e) }; }
        if (!el.isConnected) return;
        wait.remove();
        const more = p ? [p.stream, p.url].filter(Boolean) : [];
        if (more.length) { tries.push(...more); el.src = tries[i]; return; }
        return fallback(body, f, (p && p.error) || why);
      }
      fallback(body, f, why);
    };
    el.src = tries[0] || "";
  }
  VIEWS.video = (body, f) => {
    body.innerHTML = `<div class="vw-media"><video class="vw-video" controls autoplay playsinline preload="metadata"></video></div>`;
    const v = $("video", body);
    v.onplay = pauseMusic;
    playMedia(v, body, f, "This video's format can't be played here.");
  };
  VIEWS.audio = (body, f) => {
    body.innerHTML = `<div class="vw-media audio"><div class="vw-disc">${ic("note")}</div><div class="vw-at">${esc(f.name)}</div><audio class="vw-audio" controls autoplay preload="metadata"></audio></div>`;
    const a = $("audio", body);
    a.onplay = pauseMusic;
    playMedia(a, body, f, "This audio format can't be played here.");
  };

  // PDFs: PDF.js draws each page as it scrolls into view. Without it (or when it fails), the PDF's text.
  let pdfjsP = null;
  function pdfjs() {
    if (ArgusViewer._pdfjs) return Promise.resolve(ArgusViewer._pdfjs());
    if (!pdfjsP) {
      pdfjsP = import(new URL("vendor/pdfjs/pdf.min.js", document.baseURI).href).then(m => {
        m.GlobalWorkerOptions.workerSrc = new URL("vendor/pdfjs/pdf.worker.min.js", document.baseURI).href;
        return m;
      });
      pdfjsP.catch(() => { pdfjsP = null; });
    }
    return pdfjsP;
  }
  VIEWS.pdf = async (body, f, my) => {
    let lib = null;
    try { lib = await pdfjs(); } catch (e) { lib = null; }
    if (my !== seq) return;
    let doc = null;
    if (lib) { try { doc = await lib.getDocument({ url: f.url, isEvalSupported: false }).promise; } catch (e) { doc = null; } }
    if (my !== seq) return;
    if (!doc) return pdfText(body, f, my, "Showing the PDF's text: the pages couldn't be drawn here.");
    const n = doc.numPages;
    seg([["pages", "Pages"], ["text", "Text"]], "pages", v => (v === "text" ? pdfText(body, f, seq) : drawPages()));
    const pos = h("span", "vw-pos", `1 / ${n}`); $(".vw-tools", bg).append(pos);
    let scale = PDF_SCALE;
    tool("minus", "Zoom out", () => { scale = Math.max(0.5, scale - 0.25); drawPages(); });
    tool("plus", "Zoom in", () => { scale = Math.min(4, scale + 0.25); drawPages(); });
    function drawPages() {
      body.innerHTML = `<div class="vw-pdf"></div>`;
      const box = $(".vw-pdf", body), ratio = window.devicePixelRatio || 1;
      const draw = async (holder) => {
        if (holder.dataset.done) return; holder.dataset.done = "1";
        const page = await doc.getPage(+holder.dataset.p);
        const vp = page.getViewport({ scale });
        const c = document.createElement("canvas");
        c.width = Math.floor(vp.width * ratio); c.height = Math.floor(vp.height * ratio);
        c.style.width = Math.floor(vp.width) + "px"; c.style.height = Math.floor(vp.height) + "px";
        holder.style.width = c.style.width; holder.style.height = c.style.height;
        holder.append(c);
        const ctx = c.getContext("2d");
        if (ctx) await page.render({ canvasContext: ctx, viewport: vp, transform: ratio !== 1 ? [ratio, 0, 0, ratio, 0, 0] : null }).promise;
      };
      const holders = [];
      for (let i = 1; i <= n; i++) {
        const d = h("div", "vw-page"); d.dataset.p = i; d.setAttribute("aria-label", `Page ${i}`);
        d.style.width = Math.round(612 * scale) + "px"; d.style.height = Math.round(792 * scale) + "px";
        box.append(d); holders.push(d);
      }
      if (window.IntersectionObserver) {
        const io = new IntersectionObserver(es => es.forEach(e => { if (e.isIntersecting) draw(e.target); }), { root: body, rootMargin: "400px 0px" });
        holders.forEach(d => io.observe(d));
      } else holders.slice(0, 3).forEach(draw);
      // The page counter follows the page at the top of the view.
      body.onscroll = () => {
        const top = body.scrollTop + 40;
        const at = holders.find(d => d.offsetTop + d.offsetHeight > top) || holders[holders.length - 1];
        if (at) pos.textContent = `${at.dataset.p} / ${n}`;
      };
    }
    drawPages();
  };
  async function pdfText(body, f, my, note) {
    body.innerHTML = `<div class="vw-wait"><argus-emblem size="22" live></argus-emblem></div>`;
    let d = null;
    try { d = await API().ViewerDoc(f.url, ""); } catch (e) { d = { error: String(e) }; }
    if (my !== seq) return;
    if (!d || (d.error && !d.text)) return fallback(body, f, (d && d.error) || "This PDF couldn't be read.");
    body.innerHTML = `${note ? `<div class="vw-note">${esc(note)}</div>` : ""}<div class="vw-paper vw-pdftext"></div>`;
    $(".vw-pdftext", body).textContent = d.text;
  }

  // Word, Excel and PowerPoint, read by internal/dockit.
  VIEWS.doc = async (body, f, my) => {
    let d = null;
    try { d = await API().ViewerDoc(f.url, st.sheet); } catch (e) { d = { error: String(e) }; }
    if (my !== seq) return;
    if (!d || d.error) return fallback(body, f, (d && d.error) || "This document couldn't be read.");
    if (d.kind === "docx") {
      body.innerHTML = `<div class="vw-paper vw-md"></div>`;
      $(".vw-md", body).innerHTML = markdown(d.markdown || "");
    } else if (d.kind === "xlsx") {
      if (d.sheets && d.sheets.length > 1 && !$(".vw-tools .vw-seg", bg)) seg(d.sheets.map(s => [s, s]), d.sheet, s => { st.sheet = s; VIEWS.doc(body, f, seq); });
      body.innerHTML = "";
      body.append(grid(d.rows || [], { letters: true, header: false }));
      if (d.total_rows > (d.rows || []).length || d.total_cols > d.cols) body.prepend(h("div", "vw-note", esc(`Showing ${(d.rows || []).length} of ${d.total_rows} rows and ${d.cols} of ${d.total_cols} columns. Open with app to see it all.`)));
      if (!(d.rows || []).length) body.innerHTML = `<div class="vw-empty"><b>This sheet is empty.</b></div>`;
    } else if (d.kind === "pptx") {
      body.innerHTML = `<div class="vw-slides"></div>`;
      const box = $(".vw-slides", body);
      (d.slides || []).forEach(s => {
        const lines = String(s.text || "").split("\n").filter(x => x.trim());
        const c = h("section", "vw-slide");
        c.innerHTML = `<span class="vw-sn">${s.n}</span>${lines.length ? `<h2>${esc(lines[0])}</h2>${lines.slice(1).map(x => `<p>${esc(x)}</p>`).join("")}` : `<p class="weak">No text on this slide</p>`}`;
        box.append(c);
      });
      body.prepend(h("div", "vw-note", "The slides' text. Open with app to see the layout and pictures."));
    } else fallback(body, f, "This document couldn't be shown.");
  };

  function markdown(src) {
    if (window.MD && MD.render) return MD.render(src);
    return `<pre>${esc(src)}</pre>`;
  }
  VIEWS.markdown = (body, f) => {
    const draw = mode => {
      if (mode === "source") return code(body, f, f.text, "markdown");
      dropCodeTools();
      body.innerHTML = `${f.trunc ? truncNote(f) : ""}<div class="vw-paper vw-md"></div>`;
      $(".vw-md", body).innerHTML = markdown(f.text || "");
    };
    seg([["view", "View"], ["source", "Source"]], "view", draw);
    draw("view");
  };

  // CSV and TSV: a table with the first row as its header.
  function grid(rows, o = {}) {
    const wrap = h("div", "vw-grid");
    const cols = rows.reduce((m, r) => Math.max(m, r.length), 0);
    const t = document.createElement("table");
    let html = "";
    if (o.letters) html += `<thead><tr><th class="rn"></th>${Array.from({ length: cols }, (_, i) => `<th>${L.colName(i)}</th>`).join("")}</tr></thead>`;
    else if (o.header && rows.length) html += `<thead><tr><th class="rn"></th>${Array.from({ length: cols }, (_, i) => `<th>${esc(rows[0][i] == null ? "" : rows[0][i])}</th>`).join("")}</tr></thead>`;
    html += "<tbody>";
    const start = o.header ? 1 : 0;
    for (let r = start; r < rows.length; r++) {
      html += `<tr><td class="rn">${o.header ? r : r + 1}</td>`;
      for (let c = 0; c < cols; c++) { const v = rows[r][c] == null ? "" : rows[r][c]; html += `<td${/^-?[\d.,]+%?$/.test(v) ? ' class="num"' : ""}>${esc(v)}</td>`; }
      html += "</tr>";
    }
    t.innerHTML = html + "</tbody>";
    wrap.append(t);
    return wrap;
  }
  VIEWS.csv = (body, f) => {
    const draw = mode => {
      if (mode === "source") return code(body, f, f.text, "");
      dropCodeTools();
      const r = L.parseCSV(f.text || "", L.sniffDelim(f.text || "", f.ext), CSV_ROWS + 1);
      body.innerHTML = "";
      if (!r.rows.length) { body.innerHTML = `<div class="vw-empty"><b>This table is empty.</b></div>`; return; }
      if (r.truncated || f.trunc) body.append(h("div", "vw-note", esc(`Showing the first ${Math.min(r.rows.length - 1, CSV_ROWS)} rows. Open with app to see them all.`)));
      body.append(grid(r.rows, { header: true }));
    };
    seg([["table", "Table"], ["source", "Source"]], "table", draw);
    draw("table");
  };

  // JSON: a tree to fold, or the text; text that isn't valid JSON says where it breaks.
  VIEWS.json = (body, f) => {
    const p = L.parseJSON(f.text || "");
    if (!p.ok || f.trunc) {
      code(body, f, f.text, "json");
      body.prepend(h("div", "vw-note warn", esc(f.trunc ? "This JSON is too big to show as a tree; here is its start." : `Not valid JSON: line ${p.line}, column ${p.col}.`)));
      return;
    }
    const draw = mode => {
      if (mode === "source") return code(body, f, JSON.stringify(p.value, null, 2), "json");
      dropCodeTools();
      body.innerHTML = `<div class="vw-json"></div>`;
      $(".vw-json", body).append(tree(p.value, null, 0));
    };
    seg([["tree", "Tree"], ["source", "Source"]], "tree", draw);
    draw("tree");
  };
  function tree(v, key, depth) {
    const k = key == null ? "" : `<span class="jk">${esc(key)}</span>: `;
    if (v === null || typeof v !== "object") {
      const cls = v === null ? "jn" : typeof v === "string" ? "js" : typeof v === "number" ? "jd" : "jb";
      return h("div", "jl", `${k}<span class="${cls}">${esc(typeof v === "string" ? JSON.stringify(v) : String(v))}</span>`);
    }
    const arr = Array.isArray(v), keys = arr ? v.map((_, i) => i) : Object.keys(v);
    const d = document.createElement("details");
    d.className = "jo"; d.open = depth < 2;
    d.innerHTML = `<summary>${k}<span class="jt">${arr ? `[${keys.length}]` : `{${keys.length}}`}</span></summary>`;
    const kids = h("div", "jc");
    const MAX = 500;
    keys.slice(0, MAX).forEach(i => kids.append(tree(v[i], arr ? i : i, depth + 1)));
    if (keys.length > MAX) kids.append(h("div", "jl weak", esc(`… ${keys.length - MAX} more`)));
    d.append(kids);
    return d;
  }

  // HTML: its source, or a preview in a frame that runs no scripts and can't reach Argus.
  VIEWS.html = (body, f) => {
    const draw = mode => {
      if (mode === "source") return code(body, f, f.text, "xml");
      dropCodeTools();
      body.innerHTML = `<div class="vw-note">Preview with scripts off. Links and forms don't work here.</div><iframe class="vw-frame" sandbox="" referrerpolicy="no-referrer" title="${esc(f.name)}"></iframe>`;
      $(".vw-frame", body).srcdoc = f.text || "";
    };
    seg([["source", "Source"], ["preview", "Preview"]], "source", draw);
    draw("source");
  };

  // Code and text: line numbers, highlight.js for known languages, wrap, find (Ctrl+F).
  VIEWS.text = (body, f) => code(body, f, f.text, L.langOf(f.name));
  function truncNote(f) { return `<div class="vw-note">Showing the first ${esc(L.fmtBytes((f.text || "").length))} of ${esc(L.fmtBytes(f.size))}. Open with app to see it all.</div>`; }
  function code(body, f, text, lang) {
    text = String(text || "");
    const lines = text.split("\n");
    if (lines.length > 1 && lines[lines.length - 1] === "") lines.pop();
    body.innerHTML = `${f.trunc ? truncNote(f) : ""}<div class="vw-code ${st.wrap ? "wrap" : ""}" tabindex="0"><div class="vw-gut" aria-hidden="true"></div><pre class="vw-pre"><code></code></pre></div>`;
    $(".vw-gut", body).textContent = lines.map((_, i) => i + 1).join("\n");
    const c = $("code", body);
    c.dataset.lang = lang || "";
    paintCode(c, text);
    if (!$(".vw-tools .vw-wrapb", bg)) {
      tool("search", "Find (Ctrl+F)", openFind, "vw-findb");
      const w = tool("wrap", "Wrap lines", () => { st.wrap = !st.wrap; w.classList.toggle("on", st.wrap); $$(".vw-code", bg).forEach(x => x.classList.toggle("wrap", st.wrap)); }, "vw-wrapb");
      w.classList.toggle("on", st.wrap);
      tool("copy", "Copy text", () => copy(text, "Copied"), "vw-copyt");
    }
    if (!text.length) body.querySelector(".vw-code").classList.add("empty");
  }
  // perf (Dec 2026): highlight.js (131 KB) loads the first time code is shown, not with the app.
  let hljsP = null;
  function loadHljs() {
    if (window.hljs) return Promise.resolve();
    return hljsP || (hljsP = new Promise(res => {
      const s = document.createElement("script"); s.src = "vendor/hljs/highlight.min.js";
      s.onload = s.onerror = () => res(); document.head.append(s);
    }));
  }
  function paintCode(c, text) {
    const q = st.find, hits = q ? L.findAll(text, q) : [];
    if (hits.length) {
      let html = "", at = 0;
      hits.forEach(([a, b], i) => { html += esc(text.slice(at, a)) + `<mark class="${i === st.hit ? "on" : ""}">${esc(text.slice(a, b))}</mark>`; at = b; });
      c.innerHTML = html + esc(text.slice(at));
      c.className = "";
    } else if (c.dataset.lang && !window.hljs && text.length <= TEXT_HL_MAX) {
      c.textContent = text; c.className = ""; // plain now; highlighted once highlight.js has loaded
      loadHljs().then(() => { if (c.isConnected && c._text === text && !(st.find && L.findAll(text, st.find).length)) paintCode(c, text); });
    } else if (c.dataset.lang && window.hljs && text.length <= TEXT_HL_MAX && hljs.getLanguage(c.dataset.lang)) {
      try { c.innerHTML = hljs.highlight(text, { language: c.dataset.lang, ignoreIllegals: true }).value; c.className = "hljs"; } catch (e) { c.textContent = text; }
    } else c.textContent = text;
    c._text = text;
    const fb = bg && $(".vw-find .vw-fc", bg);
    if (fb) fb.textContent = q ? (hits.length ? `${st.hit + 1} / ${hits.length}` : "No matches") : "";
    const m = c.querySelector("mark.on"); if (m && m.scrollIntoView) m.scrollIntoView({ block: "center" });
    return hits.length;
  }
  function openFind() {
    const v = $(".vw", bg);
    let bar = $(".vw-find", v);
    if (!bar) {
      bar = h("div", "vw-find glass-high", `<input type="search" placeholder="Find" aria-label="Find in file" spellcheck="false"><span class="vw-fc"></span><button class="vw-btn fp" aria-label="Previous match">${ic("up")}</button><button class="vw-btn fn" aria-label="Next match">${ic("down")}</button><button class="vw-btn fx" aria-label="Close find">${ic("x")}</button>`);
      v.append(bar);
      const inp = $("input", bar), c = () => $(".vw-b code", bg);
      const run = () => { const el = c(); if (el) paintCode(el, el._text || ""); };
      inp.oninput = () => { st.find = inp.value; st.hit = 0; run(); };
      const go = d => { const el = c(); if (!el) return; const n = L.findAll(el._text || "", st.find).length; if (!n) return; st.hit = (st.hit + d + n) % n; run(); };
      inp.onkeydown = e => { if (e.key === "Enter") { e.preventDefault(); go(e.shiftKey ? -1 : 1); } };
      $(".fp", bar).onclick = () => go(-1); $(".fn", bar).onclick = () => go(1); $(".fx", bar).onclick = closeFind;
    }
    const inp = $("input", bar); inp.focus(); inp.select && inp.select();
  }
  function closeFind() {
    const bar = bg && $(".vw-find", bg); if (bar) bar.remove();
    st.find = ""; st.hit = 0;
    const el = bg && $(".vw-b code", bg); if (el) paintCode(el, el._text || "");
  }

  // Archives: the entries, folders first by their path; nothing is extracted.
  VIEWS.archive = async (body, f, my) => {
    let d = null;
    try { d = await API().ViewerArchive(f.url); } catch (e) { d = { error: String(e) }; }
    if (my !== seq) return;
    if (!d || (d.error && !(d.entries || []).length)) return fallback(body, f, (d && d.error) || "This archive couldn't be read.");
    const rows = L.archiveRows(d.entries || []);
    const files = rows.filter(r => !r.dir).length;
    body.innerHTML = `<div class="vw-note">${esc(`${d.total} item${d.total === 1 ? "" : "s"} (${files} file${files === 1 ? "" : "s"}) \u00b7 ${L.fmtBytes(d.size)} unpacked \u00b7 ${String(d.format || "").toUpperCase()}`)}${d.more ? esc(` \u00b7 showing the first ${rows.length}`) : ""}${d.error ? `<br>${esc(d.error)}` : ""}</div>
      <div class="vw-grid vw-arc"><table><thead><tr><th>Name</th><th class="num">Size</th><th>Modified</th></tr></thead><tbody></tbody></table></div>`;
    $("tbody", body).innerHTML = rows.map(r => `<tr class="${r.dir ? "dir" : ""}"><td style="padding-left:${10 + r.depth * 16}px">${window.FileIcons ? FileIcons.svg(r.base, r.dir, "vw-afi") : ""}<span title="${esc(r.name)}">${esc(r.base)}</span></td><td class="num">${r.dir ? "" : esc(L.fmtBytes(r.size))}</td><td>${esc(r.mod)}</td></tr>`).join("");
  };

  // Fonts: a specimen in the font itself.
  VIEWS.font = async (body, f, my) => {
    const fam = "vwf" + Math.random().toString(36).slice(2, 9);
    if (!window.FontFace) return fallback(body, f, "Fonts can't be previewed here.");
    let ok = true;
    try { const ff = new FontFace(fam, `url("${f.url}")`); await ff.load(); document.fonts.add(ff); } catch (e) { ok = false; }
    if (my !== seq) return;
    if (!ok) return fallback(body, f, "This font couldn't be loaded.");
    body.innerHTML = `<div class="vw-font" style="font-family:'${fam}',sans-serif">
      <div class="vw-fs a">ABCDEFGHIJKLMNOPQRSTUVWXYZ<br>abcdefghijklmnopqrstuvwxyz<br>0123456789 !?&amp;@#%()[]{}</div>
      ${[12, 18, 28, 48, 72].map(s => `<div class="vw-fs" style="font-size:${s}px"><span class="vw-fsz">${s}</span>The quick brown fox jumps over the lazy dog</div>`).join("")}</div>`;
  };

  // Anything else: the first bytes as a hex view.
  VIEWS.binary = (body, f) => {
    const rows = L.hexDump(f.hex || "");
    body.innerHTML = `<div class="vw-note">${esc(`This file isn't something the viewer can show, so here are its first ${L.fmtBytes(Math.min(f.size, (f.hex || "").length / 2))} as bytes.`)}</div>
      <div class="vw-hex"><pre></pre></div>`;
    $(".vw-hex pre", body).textContent = rows.map(r => `${r.off}  ${r.hex.padEnd(47)}  ${r.ascii}`).join("\n");
  };
  VIEWS.folder = (body, f) => {
    body.innerHTML = `<div class="vw-empty">${window.FileIcons ? FileIcons.svg(f.name, true, "vw-bigfi") : ""}<b>This is a folder.</b>${f.path && window.FileManager && FileManager.openAt ? `<button class="vw-pill accent vw-inf">${ic("folder")}<span>Open in Files</span></button>` : ""}</div>`;
    const b = $(".vw-inf", body); if (b) b.onclick = () => { const p = f.path; close(); FileManager.openAt(p); };
  };
  VIEWS.error = (body, f) => fallback(body, f, f.error || "This file couldn't be opened.");

  return { open, openReply, openImage, close, isOpen, current: () => cur, _pdfjs: null, VIEWS };
})();
window.ArgusViewer = ArgusViewer;
