// The window manager (OS shell plan step 3, docs/design/OS-SHELL-PLAN.md). Desktop mode only (os.js turns it on).
// A window is any element registered here: it gets a title bar to drag (its own bar element), resize edges,
// minimise / maximise / close, double-click to maximise, and snapping: drag to the left or right edge for a half,
// into a corner for a quarter, to the top to maximise. Each workspace keeps which windows are open on it and
// where they sit, saved per user ("argus.os.wm.<user>"). Chat is the first windowed app: the Argus window (#app)
// is registered as "main" and opens maximised, so the desktop looks as before until you move it.
// Behind the windows sits the desktop centre: the ARGUS wordmark, the time and date, and status chips.
const ArgusWM = (() => {
  const MIN_W = 520, MIN_H = 360, EDGE = 10, CORNER = 80;
  // The smallest each window may get. Below these its layout starts hiding things: the Argus window's side rail
  // slides over the composer under 720px and the reading column is a strip under 460px; apps pass their own
  // (appwin.js). A screen smaller than the minimum wins: the window is clamped to the desk instead.
  const MINS = { main: { w: 720, h: 460 } };
  const wins = new Map();          // id -> { el, bar, title, min }
  let L = {};                      // layout: L[ws][id] = { open, state: "max"|"normal"|"min", x, y, w, h, snap }
  let cur = "1", user = "", z = 10, ghost = null, centre = null, onChange = () => {};
  const key = () => "argus.os.wm." + (user || "default");
  const save = () => { try { localStorage.setItem(key(), JSON.stringify(L)); } catch (e) {} };
  const px = v => parseFloat(v) || 0;

  // The desk: the inner rectangle inside the frosted border and the rail.
  function desk() {
    const cs = getComputedStyle(document.documentElement);
    const gap = px(cs.getPropertyValue("--os-gap")) || 12, left = px(cs.getPropertyValue("--os-left")) || gap;
    const top = px(cs.getPropertyValue("--os-top")) || gap; // the window bar along the top when Argus draws the OS buttons
    const W = window.innerWidth || 1280, H = window.innerHeight || 800;
    return { x: left, y: top, w: Math.max(200, W - left - gap), h: Math.max(200, H - top - gap) };
  }
  function snapRect(s) {
    const d = desk(), hw = Math.round(d.w / 2), hh = Math.round(d.h / 2);
    return ({
      left: { x: d.x, y: d.y, w: hw, h: d.h }, right: { x: d.x + hw, y: d.y, w: d.w - hw, h: d.h },
      tl: { x: d.x, y: d.y, w: hw, h: hh }, tr: { x: d.x + hw, y: d.y, w: d.w - hw, h: hh },
      bl: { x: d.x, y: d.y + hh, w: hw, h: d.h - hh }, br: { x: d.x + hw, y: d.y + hh, w: d.w - hw, h: d.h - hh },
      max: d,
    })[s] || null;
  }
  // A window's minimum on this screen: its own, never more than the desk.
  function minOf(id) {
    const w = wins.get(id), m = (w && w.min) || MINS[id] || {}, d = desk();
    return { w: Math.min(d.w, Math.max(MIN_W, m.w || 0)), h: Math.min(d.h, Math.max(MIN_H, m.h || 0)) };
  }
  // A snapped half or quarter narrower than the window's minimum grows to it, from the side it is snapped to.
  function snapFor(id, s) {
    const r = snapRect(s); if (!r || s === "max") return r;
    const m = minOf(id), d = desk(), out = { ...r };
    if (out.w < m.w) { out.w = m.w; if (/right|tr|br/.test(s)) out.x = d.x + d.w - m.w; }
    if (out.h < m.h) { out.h = m.h; if (/bl|br/.test(s)) out.y = d.y + d.h - m.h; }
    return out;
  }
  function defaultRect(id) {
    const d = desk(), m = minOf(id), w = Math.min(d.w, Math.max(m.w, Math.min(d.w - 80, Math.round(d.w * .72)))), h = Math.min(d.h, Math.max(m.h, Math.min(d.h - 60, Math.round(d.h * .78))));
    return { x: d.x + Math.round((d.w - w) / 2), y: d.y + Math.round((d.h - h) / 2), w, h };
  }
  function clamp(r, id) {
    const d = desk(), m = minOf(id), w = Math.max(m.w, Math.min(r.w, d.w)), h = Math.max(m.h, Math.min(r.h, d.h));
    return { x: Math.max(d.x - w + 120, Math.min(r.x, d.x + d.w - 120)), y: Math.max(d.y, Math.min(r.y, d.y + d.h - 40)), w, h };
  }
  const ws = () => (L[cur] = L[cur] || {});
  const st = id => ws()[id];

  // Draw one window from its layout on the current workspace.
  function apply(id) {
    const w = wins.get(id); if (!w) return;
    const s = st(id), el = w.el;
    const shown = !!(s && s.open && s.state !== "min");
    el.classList.toggle("wm-hidden", !shown);
    // A hidden window (another workspace, minimised) keeps its size and place: dropping them would shrink its view to
    // nothing, and views that measure themselves (the memory graph, terminals) would lay out for a 1px window.
    if (shown) {
      el.classList.toggle("wm-max", s.state === "max");
      el.classList.toggle("wm-float", s.state === "normal");
      el.dataset.snap = (s.state === "normal" && s.snap) || "";
      if (s.state === "normal") {
        const r = s.snap ? snapFor(id, s.snap) : clamp(s, id);
        Object.assign(el.style, { left: r.x + "px", top: r.y + "px", width: r.w + "px", height: r.h + "px", right: "auto", bottom: "auto" });
      } else { ["left", "top", "width", "height", "right", "bottom"].forEach(p => el.style.removeProperty(p)); }
    }
    const maxT = s && s.state === "max" ? "Restore" : "Maximise";
    if (w.maxT !== maxT) { w.maxT = maxT; el.querySelectorAll(".winctl [data-w=max]").forEach(b => b.title = maxT); } // not on every drag move
    if (id === "main") sized();
    moved();
  }
  // A window moved, resized, hid or came forward. The native browser view (browser.js) sits above the page and has to
  // follow its window or hide behind one in front; one event per frame at most, however many windows changed.
  let movedRaf = 0;
  const moved = () => { occlude(); if (!movedRaf) movedRaf = requestAnimationFrame(() => { movedRaf = 0; window.dispatchEvent(new Event("argus-wm-move")); }); };
  // A maximised window is solid, as on any desktop: every window under it is hidden (wm-under) until it moves aside.
  // Its glass used to let a window behind it show through, so a terminal's title bar and text sat inside the chat.
  function occlude() {
    let top = -1;
    wins.forEach((w, id) => { const s = st(id); if (s && s.open && s.state === "max") top = Math.max(top, +w.el.style.zIndex || 0); });
    wins.forEach((w, id) => w.el.classList.toggle("wm-under", isOpen(id) && (+w.el.style.zIndex || 0) < top));
  }
  // ---------- window width, not screen width ----------
  // The views were written for a window that fills the screen, so their layout reads the viewport: CSS
  // max-width media queries and window.innerWidth. In desktop mode the Argus window can be half the screen,
  // so each simple (max-width: N) rule is copied under html.ww-lt-N, the original is switched off, and the
  // classes follow the window's own width. A synthetic resize event tells the JS layouts (rails, dock) to re-measure.
  const BPS = new Set();
  let scoped = false, synth = false, raf = 0;
  const scopeSel = (sel, c) => sel.split(",").map(x => {
    x = x.trim();
    if (/^html\b/.test(x)) return x.replace(/^html/, "html." + c);
    if (/^:root\b/.test(x)) return x.replace(/^:root/, ":root." + c);
    return "html." + c + " " + x;
  }).join(", ");
  function scopeMedia() {
    if (scoped) return; scoped = true;
    for (const sh of Array.from(document.styleSheets)) {
      let rules; try { rules = sh.cssRules; } catch (e) { continue; }
      for (let i = rules.length - 1; i >= 0; i--) {
        const r = rules[i];
        if (!(r instanceof CSSMediaRule)) continue;
        const m = /^\(max-width:\s*(\d+)px\)$/.exec((r.conditionText || r.media.mediaText || "").trim());
        if (!m) continue;
        const n = +m[1], c = "ww-lt-" + n; BPS.add(n);
        const copies = [];
        for (const inner of Array.from(r.cssRules)) if (inner instanceof CSSStyleRule) copies.push(scopeSel(inner.selectorText, c) + " { " + inner.style.cssText + " }");
        try { r.media.mediaText = "not all"; } catch (e) {}
        copies.reverse().forEach(t => { try { sh.insertRule(t, i + 1); } catch (e) {} });
      }
    }
  }
  function width() {
    const m = wins.get("main");
    if (!m || !document.documentElement.classList.contains("os-desktop")) return window.innerWidth;
    return Math.round(m.el.getBoundingClientRect().width) || window.innerWidth;
  }
  function sized() {
    cancelAnimationFrame(raf);
    raf = requestAnimationFrame(() => {
      const w = width(), root = document.documentElement;
      BPS.forEach(n => root.classList.toggle("ww-lt-" + n, w <= n));
      root.style.setProperty("--win-w", w + "px");
      synth = true; try { window.dispatchEvent(new Event("resize")); } finally { synth = false; }
    });
  }
  // A real screen change (resolution, a second monitor) re-fits every window.
  addEventListener("resize", () => { if (!synth && wins.size) { wins.forEach((_, id) => apply(id)); sized(); } });

  function applyAll() { wins.forEach((_, id) => apply(id)); paintCentre(); onChange(); }
  function set(id, patch) { const s = ws()[id] = Object.assign(ws()[id] || { open: true, state: "max", ...defaultRect(id) }, patch); save(); apply(id); paintCentre(); onChange(); return s; }
  // The window in front gets wm-front (its title bar reads as active); the others dim a little.
  let front = "";
  function focus(id) {
    const w = wins.get(id); if (!w) return;
    // Every click inside a window lands here (pointerdown, capture): nothing to do when it is already in front.
    if (front === id && w.el.style.zIndex === String(z)) return;
    // Keep every window under the rail (z-index 40) and the launcher: once the counter nears it, renumber the
    // windows in their current order from 11 up (Dec 2026: after ~30 focuses a window covered the rail).
    if (z >= 34) {
      let n = 10;
      [...wins.entries()].sort((a, b) => (+a[1].el.style.zIndex || 0) - (+b[1].el.style.zIndex || 0)).forEach(([, x]) => { x.el.style.zIndex = String(++n); });
      z = n;
    }
    w.el.style.zIndex = String(++z); front = id;
    wins.forEach((x, k) => x.el.classList.toggle("wm-front", k === id));
    window.dispatchEvent(new CustomEvent("argus-wm-focus", { detail: id })); // the rail marks the app in front
    moved();
  }

  // ---------- the public moves ----------
  // open(id, first): first is the layout a window gets the first time it opens on this workspace
  // (default maximised; app windows pass a floating rectangle or a snap, appwin.js).
  function open(id, first) {
    const s = st(id);
    if (!s && first) { set(id, Object.assign({ open: true }, first)); focus(id); return; }
    const state = !s ? "max" : s.state === "min" ? (s.prev && s.prev !== "min" ? s.prev : "normal") : s.state;
    set(id, { open: true, state }); focus(id);
  }
  // The visible window highest in z-order on this workspace gets the focus (after a close, a minimise, a switch).
  function focusTop(skip) {
    let best = "", bz = -1;
    wins.forEach((w, k) => { if (k !== skip && isOpen(k) && (+w.el.style.zIndex || 0) > bz) { bz = +w.el.style.zIndex || 0; best = k; } });
    if (best) { front = ""; focus(best); }
    else { front = ""; wins.forEach(x => x.el.classList.remove("wm-front")); window.dispatchEvent(new CustomEvent("argus-wm-focus", { detail: "" })); }
  }
  function minimise(id) { const s = st(id); if (s && s.state !== "min") { set(id, { prev: s.state, state: "min" }); if (front === id) focusTop(id); } }
  function close(id) { set(id, { open: false }); if (front === id) focusTop(id); }
  // Move a window to another workspace (Ctrl+Shift+N): it keeps its place and size there.
  function moveTo(id, n) {
    n = String(n); const s = st(id); if (!s || !s.open || n === cur) return;
    L[n] = L[n] || {}; L[n][id] = Object.assign({}, s); delete ws()[id]; save(); apply(id); focusTop(id); paintCentre(); onChange();
  }
  function toggleMax(id) { const s = st(id); if (!s || !s.open) return open(id); set(id, s.state === "max" ? { state: "normal" } : { state: "max", snap: "" }); }
  function isOpen(id) { const s = st(id); return !!(s && s.open && s.state !== "min"); }
  function snap(id, where) { if (where === "max") return set(id, { open: true, state: "max", snap: "" }); set(id, { open: true, state: "normal", snap: where }); }

  // Workspaces: switching shows that workspace's windows where they were.
  function workspace(n) { cur = String(n); applyAll(); if (!isOpen(front)) focusTop(); }
  const has = n => Object.values(L[String(n)] || {}).some(s => s && s.open);
  // Windows open on this workspace (minimised ones too), and whether a window is open on any workspace.
  const ids = () => Object.keys(ws()).filter(id => ws()[id] && ws()[id].open);
  const anywhere = id => Object.values(L).some(w => w && w[id] && w[id].open);

  // ---------- drag, snap and resize ----------
  function zoneAt(x, y) {
    const d = desk();
    const l = x <= d.x + EDGE, r = x >= d.x + d.w - EDGE, t = y <= d.y + EDGE, b = y >= d.y + d.h - EDGE;
    if (l) return y < d.y + CORNER ? "tl" : y > d.y + d.h - CORNER ? "bl" : "left";
    if (r) return y < d.y + CORNER ? "tr" : y > d.y + d.h - CORNER ? "br" : "right";
    if (t) return "max";
    return b ? "" : "";
  }
  function showGhost(z, id) {
    if (!z) { if (ghost) ghost.hidden = true; return; }
    if (!ghost) { ghost = document.createElement("div"); ghost.id = "wmSnap"; ghost.setAttribute("aria-hidden", "true"); document.body.append(ghost); }
    const r = id ? snapFor(id, z) : snapRect(z); ghost.hidden = false;
    Object.assign(ghost.style, { left: r.x + 6 + "px", top: r.y + 6 + "px", width: r.w - 12 + "px", height: r.h - 12 + "px" });
  }
  const NODRAG = "button, a, input, textarea, select, [contenteditable], .tabs, .shpill, .chip, [role=tab], .winctl, [data-pop]";
  // The drag or resize in progress ends itself (endDrag). A pointerup can be lost (the button let go over the native
  // browser view, which takes its own pointer events): the next press anywhere ends that drag first, so the window
  // stops following the pointer and the page is selectable and typeable again.
  let endDrag = null;
  addEventListener("pointerdown", () => { if (endDrag) endDrag(); }, true);
  const moveEnded = () => window.dispatchEvent(new Event("argus-wm-move"));
  function wireDrag(id) {
    const w = wins.get(id);
    w.bar.addEventListener("pointerdown", e => {
      if (e.button !== 0 || (e.target.closest && e.target.closest(NODRAG))) return;
      const s = st(id); if (!s || !s.open) return;
      focus(id);
      const sx = e.clientX, sy = e.clientY;
      // A maximised or snapped window comes off at its floating size, under the pointer (as on every desktop).
      let r = s.state === "max" || s.snap ? null : clamp(s, id), moved = false, zone = "";
      const move = ev => {
        const dx = ev.clientX - sx, dy = ev.clientY - sy;
        if (!moved && Math.abs(dx) + Math.abs(dy) < 5) return;
        if (!moved) {
          moved = true; document.body.classList.add("wm-dragging"); w.el.classList.add("wm-moving");
          if (!r) { // dragging a maximised window: it comes off at its floating size, under the pointer
            const dr = defaultRect(id), from = s.state === "max" ? desk() : snapFor(id, s.snap), fx = Math.min(.9, Math.max(.1, (sx - from.x) / from.w));
            const fw = s.w || dr.w, fh = s.h || dr.h;
            r = { x: sx - Math.round(fw * fx), y: sy - 16, w: fw, h: fh };
          }
          ws()[id] = Object.assign(s, { state: "normal", snap: "" }, r); apply(id);
        }
        const nr = { x: r.x + dx, y: r.y + dy, w: r.w, h: r.h };
        Object.assign(ws()[id], clamp(nr, id)); apply(id);
        zone = zoneAt(ev.clientX, ev.clientY); showGhost(zone, id);
      };
      const up = () => {
        endDrag = null;
        removeEventListener("pointermove", move); removeEventListener("pointerup", up); removeEventListener("pointercancel", up);
        document.body.classList.remove("wm-dragging"); w.el.classList.remove("wm-moving"); showGhost("");
        if (moved) { if (zone) snap(id, zone); else { save(); onChange(); } moveEnded(); }
      };
      endDrag = up;
      addEventListener("pointermove", move); addEventListener("pointerup", up); addEventListener("pointercancel", up);
    });
    w.bar.addEventListener("dblclick", e => { if (!(e.target.closest && e.target.closest(NODRAG))) toggleMax(id); });
    w.el.addEventListener("pointerdown", () => focus(id), true);
    // Tabbing into a window brings it forward too. Only focus that follows a key press: a view that focuses its own
    // input in the background (a chat finishing, a terminal starting) must not jump in front of the window in use.
    w.el.addEventListener("focusin", () => { if (Date.now() - lastKey < 800 && !w.el.classList.contains("wm-hidden")) focus(id); });
  }
  function wireResize(id) {
    const w = wins.get(id);
    ["n", "s", "e", "w", "ne", "nw", "se", "sw"].forEach(d => {
      const h = document.createElement("div"); h.className = "wm-rz wm-rz-" + d; h.dataset.d = d; h.setAttribute("aria-hidden", "true");
      w.el.append(h);
      h.addEventListener("pointerdown", e => {
        if (e.button !== 0) return; e.preventDefault(); e.stopPropagation();
        const s = st(id); if (!s || s.state !== "normal") return;
        const r0 = s.snap ? snapFor(id, s.snap) : clamp(s, id), sx = e.clientX, sy = e.clientY, m = minOf(id);
        document.body.classList.add("wm-dragging"); w.el.classList.add("wm-moving");
        const move = ev => {
          const dx = ev.clientX - sx, dy = ev.clientY - sy, r = { ...r0 };
          if (d.includes("e")) r.w = r0.w + dx;
          if (d.includes("s")) r.h = r0.h + dy;
          // Dragging the left or top edge past the minimum stops the window; it doesn't slide it away.
          if (d.includes("w")) { r.w = Math.max(m.w, r0.w - dx); r.x = r0.x + r0.w - r.w; }
          if (d.includes("n")) { r.h = Math.max(m.h, r0.h - dy); r.y = r0.y + r0.h - r.h; }
          Object.assign(s, { snap: "" }, clamp(r, id)); apply(id);
        };
        // pointercancel too (a touch taken over by the system, the pointer lost to a native view): without it the
        // window kept following the pointer and the page stayed unselectable (wm-dragging) until the next click.
        const up = () => {
          endDrag = null;
          removeEventListener("pointermove", move); removeEventListener("pointerup", up); removeEventListener("pointercancel", up);
          document.body.classList.remove("wm-dragging"); w.el.classList.remove("wm-moving"); save(); onChange(); moveEnded();
        };
        endDrag = up;
        addEventListener("pointermove", move); addEventListener("pointerup", up); addEventListener("pointercancel", up);
      });
    });
  }

  // ---------- keyboard ----------
  // Super+Arrows move the window in front: Left/Right snap it to a half (a quarter moves across), Up maximises (a half
  // goes to its top quarter), Down restores a maximised window, takes a half to its bottom quarter and a quarter to its
  // half, and minimises a floating window. Some desktops keep Super+Arrows for their own windows; there these never arrive.
  let lastKey = 0;
  addEventListener("keydown", () => { lastKey = Date.now(); }, true);
  const KEYMOVE = {
    ArrowLeft: { tr: "tl", br: "bl", "": "left", right: "left", tl: "left", bl: "left", left: "left", max: "left" },
    ArrowRight: { tl: "tr", bl: "br", "": "right", left: "right", tr: "right", br: "right", right: "right", max: "right" },
    ArrowUp: { left: "tl", right: "tr", bl: "left", br: "right", tl: "max", tr: "max", "": "max", max: "max" },
    ArrowDown: { max: "restore", tl: "left", tr: "right", left: "bl", right: "br", bl: "min", br: "min", "": "min" },
  };
  function keyMove(id, k) {
    const s = st(id), m = KEYMOVE[k]; if (!s || !s.open || s.state === "min" || !m) return false;
    const at = s.state === "max" ? "max" : (s.snap || ""), to = m[at];
    if (!to) return false;
    if (to === "restore") set(id, { state: "normal", snap: "" });
    else if (to === "min") minimise(id);
    else snap(id, to);
    if (to !== "min") focus(id);
    return true;
  }
  addEventListener("keydown", e => {
    if (!e.metaKey || e.ctrlKey || e.altKey || e.shiftKey || !KEYMOVE[e.key]) return;
    if (!wins.size || !document.documentElement.classList.contains("os-desktop")) return;
    if (window.ArgusLauncher && ArgusLauncher.isOpen) return;
    if (front && keyMove(front, e.key)) { e.preventDefault(); e.stopPropagation(); }
  }, true);

  // Alt+` (Alt+Shift+` back) brings the next visible window forward: the shell's window switcher (Alt+Tab belongs to
  // the host OS). Ctrl+Shift+1..9, 0 sends the window in front to that workspace.
  addEventListener("keydown", e => {
    if (!wins.size || !document.documentElement.classList.contains("os-desktop")) return;
    if (e.altKey && !e.ctrlKey && !e.metaKey && e.code === "Backquote") {
      const vis = [...wins.keys()].filter(isOpen).sort((a, b) => (+wins.get(b).el.style.zIndex || 0) - (+wins.get(a).el.style.zIndex || 0));
      if (vis.length < 2) return;
      e.preventDefault(); e.stopPropagation();
      if (e.shiftKey) focus(vis[vis.length - 1]); // the one at the back comes forward
      else { const top = vis[0]; focus(vis[1]); wins.get(top).el.style.zIndex = String(Math.min(...vis.map(k => +wins.get(k).el.style.zIndex || 0)) - 1); moved(); }
      return;
    }
    const m = /^Digit(\d)$/.exec(e.code || "");
    if (m && e.ctrlKey && e.shiftKey && !e.altKey && front && isOpen(front)) { e.preventDefault(); e.stopPropagation(); const n = m[1]; moveTo(front, n); }
  }, true);

  // register(id, el, { bar, title, min: { w, h } }): el becomes a window; bar is its drag handle; min its smallest size.
  function register(id, el, opts = {}) {
    if (!el || wins.has(id)) return;
    el.classList.add("wm-win"); el.dataset.win = id;
    wins.set(id, { el, bar: opts.bar || el, title: opts.title || id, min: opts.min || MINS[id] || null });
    if (id === "main") scopeMedia();
    wireDrag(id); wireResize(id);
    apply(id); focus(id);
  }

  // Load this user's layouts. The first time, workspace 1 has the Argus window open, maximised.
  function load(u, n, fresh) {
    user = u || ""; cur = String(n || "1");
    try { L = JSON.parse(localStorage.getItem(key()) || "null") || null; } catch (e) { L = null; }
    if (!L || typeof L !== "object") { L = {}; (fresh || ["1"]).forEach(k => L[k] = { main: { open: true, state: "max", ...defaultRect("main") } }); save(); }
    applyAll();
  }

  // ---------- the desktop centre ----------
  function buildCentre() {
    if (centre) return;
    centre = document.createElement("div"); centre.id = "osCentre";
    centre.innerHTML = `<div class="oc-word">ARGUS</div><div class="oc-time"><b></b><i>·</i><span></span></div>
      <div class="oc-chips"><span class="oc-chip oc-ws"></span><span class="oc-chip oc-jobs" title="Background jobs" hidden><i></i><span>No jobs running</span></span></div>`;
    document.body.append(centre);
    tick(); setInterval(tick, 15000);
    jobs(); setInterval(jobs, 20000);
  }
  function tick() {
    if (!centre) return;
    const d = new Date();
    centre.querySelector(".oc-time b").textContent = d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" });
    centre.querySelector(".oc-time span").textContent = d.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" });
  }
  // The chip counts background jobs (the Jobs list), not agents: agents have their own widget below it
  // (oswidgets.js), so this chip never says "Agents idle" while that widget shows one running.
  async function jobs() {
    if (!centre || centre.classList.contains("covered") || document.hidden) return; // nobody sees it: no Jobs call
    let n = 0;
    try { const api = window.go && go.main && go.main.App; const t = String((api && api.Jobs && await api.Jobs()) || ""); n = (t.match(/\[running/g) || []).length; } catch (e) {}
    const c = centre.querySelector(".oc-jobs");
    c.classList.toggle("live", n > 0);
    c.hidden = n === 0; // Dec 2026: "No jobs running" repeated what the empty desktop already says
    c.querySelector("span").textContent = n ? (n === 1 ? "1 job running" : n + " jobs running") : "No jobs running";
  }
  function paintCentre() {
    if (!centre) return;
    centre.querySelector(".oc-ws").textContent = "Workspace " + cur;
    let covered = false;
    wins.forEach((_, id) => { const s = st(id); if (s && s.open && s.state === "max") covered = true; });
    const was = centre.classList.contains("covered");
    centre.classList.toggle("covered", covered);
    if (was && !covered) jobs(); // uncovered: bring the jobs chip up to date now, not at the next 20s poll
    // A window snapped to one side: the centre moves to the free half, so the wordmark is never cut in two.
    let side = "";
    wins.forEach((_, id) => { const s = st(id); if (s && s.open && s.state === "normal" && s.snap) side = side || ({ left: "r", tl: "r", bl: "r", right: "l", tr: "l", br: "l" })[s.snap] || ""; });
    const d = desk(), half = Math.round(d.w / 2);
    centre.style.left = side === "r" ? (d.x + half) + "px" : "";
    centre.style.right = side === "l" ? (window.innerWidth - d.x - half) + "px" : "";
  }

  return {
    register, load, open, close, minimise, toggleMax, snap, focus, focusTop, moveTo, keyMove, workspace, isOpen, has, ids, anywhere, buildCentre,
    get front() { return front; },
    set onChange(f) { onChange = typeof f === "function" ? f : () => {}; },
    get workspaceId() { return cur; }, state: id => st(id), desk, width, minOf,
  };
})();
window.ArgusWM = ArgusWM;
