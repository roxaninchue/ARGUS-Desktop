// 0.40 Movable, dockable panels (panels.js). The owner: "a little disturbing to have the windows squashing everything, so
// make them movable and dockable. When together they make a superheader that's clickable so I can switch."
//
// The side panels (Team / Chats on the left, Review, the Files · Terminal · Browser pane and Overview) each live in a
// group. A group is docked left, docked right, or floats over the chat as its own window. Panels docked on the same
// side share one column, and the column shows one of them at a time under a tab strip (the superheader), so docking
// more panels never squeezes the chat further. Drag a panel by its own header (or by its tab) to move it: drop it on
// the left or right edge to dock it, on another group to join it, anywhere else to float it. Right-click a header or a
// tab for Dock left / Dock right / Float / Reset layout. Each column has a resize edge (double-click resets) and a
// floating window has a resize corner. The layout is remembered. When the window is too narrow for a docked column
// and a usable chat, the column floats over the chat's edge instead of squashing it.
//
// Nothing here owns whether a panel is open: the Team / Overview buttons, the pane's Close and Review's Hide still do.
// A closed panel just drops out of its group (and its tab).
const Panels = (() => {
  const KEY = "argus-panels-v1";
  const MIN_CHAT = 440, MIN_COL = 220, DRAG_PX = 6;
  const ic = (n, c = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(n, c) : "");
  const $id = id => document.getElementById(id);
  const SIDE = { files: ["Files", "folder"], terminal: ["Terminal", "square-terminal"], browser: ["Browser", "globe"] };
  const P = {
    team: { name: () => "Team", icon: () => "users", el: () => $id("teamRail"), handle: ".rt-hd, .rt-compact", vis: el => !el.hidden },
    review: { name: () => "Review", icon: () => "git-branch", el: () => document.querySelector(".diff-drawer"), handle: ".diff-dhd",
      vis: () => !!document.querySelector("#view .chatpane") },
    side: { name: () => (SIDE[sideKind()] || ["Side pane"])[0], icon: () => (SIDE[sideKind()] || [0, "panel-right"])[1],
      el: () => $id("dockPane"), handle: ".dk-hd", vis: el => !el.hidden },
    overview: { name: () => "Overview", icon: () => "layout-grid", el: () => $id("overviewRail"), handle: ".ov-hd", vis: el => !el.hidden },
  };
  const IDS = Object.keys(P);
  const sideKind = () => { const p = $id("dockPane"); return p && p.dataset.kind; };

  // ---------- state ----------
  const defaults = () => ({ groups: [
    { id: "L", place: "left", members: ["team"], active: "team" },
    { id: "R", place: "right", members: ["review", "side", "overview"], active: "review" },
  ] });
  function valid(s) {
    if (!s || !Array.isArray(s.groups)) return null;
    const seen = new Set();
    s.groups = s.groups.filter(g => g && ["left", "right", "float"].includes(g.place) && Array.isArray(g.members)).map(g => {
      g.members = g.members.filter(m => P[m] && !seen.has(m) && seen.add(m));
      return g;
    }).filter(g => g.members.length);
    // One docked group per side (an old or hand-edited layout with two is merged).
    ["left", "right"].forEach(pl => {
      const gs = s.groups.filter(g => g.place === pl);
      gs.slice(1).forEach(g => { gs[0].members.push(...g.members); s.groups.splice(s.groups.indexOf(g), 1); });
    });
    IDS.filter(m => !seen.has(m)).forEach(m => sideGroup(s, m === "team" ? "left" : "right").members.push(m));
    s.groups.forEach((g, i) => { if (!g.id) g.id = "G" + i; if (!g.members.includes(g.active)) g.active = g.members[0]; });
    return s;
  }
  function sideGroup(s, place) {
    let g = s.groups.find(x => x.place === place);
    if (!g) { g = { id: place === "left" ? "L" : "R", place, members: [], active: null }; s.groups.push(g); }
    return g;
  }
  function load() { try { return valid(JSON.parse(localStorage.getItem(KEY) || "null")); } catch (e) { return null; } }
  let st = load() || valid(defaults());
  function save() { try { localStorage.setItem(KEY, JSON.stringify(st)); } catch (e) {} try { dispatchEvent(new CustomEvent("panels:layout")); } catch (e) {} }
  const groupOf = id => st.groups.find(g => g.members.includes(id));

  // ---------- DOM ----------
  const cols = {};   // group id -> column element
  let ws = null, rendering = false, prevVis = new Set();
  function col(g) {
    let c = cols[g.id];
    if (!c) {
      c = document.createElement("div");
      c.className = "pg-col"; c.dataset.g = g.id;
      c.innerHTML = `<div class="pg-super" role="tablist" aria-label="Panels"></div><div class="pg-stack"></div><div class="pg-edge" title="Drag to resize · double-click to reset" aria-hidden="true"></div>`;
      wireSuper(c.querySelector(".pg-super"), g.id);
      wireEdge(c.querySelector(".pg-edge"), g.id);
      cols[g.id] = c;
      watchStack(c);
    }
    c.dataset.place = g.place;
    return c;
  }

  function render() {
    ws = ws || $id("workspace");
    const view = $id("view");
    if (!ws || !view || rendering) return;
    rendering = true;
    try {
      const nowVis = new Set();
      st.groups.forEach(g => {
        const c = col(g), stack = c.querySelector(".pg-stack");
        if (g.place === "left") { if (!leftOf(c, view)) ws.insertBefore(c, view); }
        else if (g.place === "right") { if (!rightOf(c, view)) ws.append(c); }
        else if (c.parentNode !== ws) ws.append(c);
        g.members.forEach(m => { const el = P[m].el(); if (el && el.parentNode !== stack) stack.append(el); if (el) el.dataset.panel = m; });
        const vis = g.members.filter(m => { const el = P[m].el(); return el && P[m].vis(el); });
        vis.forEach(m => nowVis.add(m));
        // A panel that just opened comes to the front of its group.
        const opened = vis.filter(m => !prevVis.has(m));
        if (opened.length && prevVis.size) g.active = opened[opened.length - 1];
        if (!vis.includes(g.active)) g.active = vis[0] || g.members[0];
        g.members.forEach(m => { const el = P[m].el(); if (el) el.classList.toggle("pg-off", m !== g.active || !vis.includes(m)); });
        c.hidden = !vis.length;
        const sup = c.querySelector(".pg-super");
        const showSup = vis.length > 1 || g.place === "float";
        sup.hidden = !showSup; sup.dataset.n = vis.length;
        const html = !showSup ? "" : vis.map(m => `<button type="button" role="tab" class="pg-tab${m === g.active ? " on" : ""}" data-p="${m}" aria-selected="${m === g.active}" title="${P[m].name()} · drag to move, right-click for options">${ic(P[m].icon())}<span>${P[m].name()}</span></button>`).join("")
          + (g.place === "float" ? `<span class="pg-grow"></span><button type="button" class="pg-ib pg-dockbtn" title="Dock right" aria-label="Dock right">${ic("panel-right")}</button>` : "");
        if (sup.__html !== html) { sup.innerHTML = html; sup.__html = html; }
        const act = P[g.active] && P[g.active].el();
        const compact = g.active === "team" && act && act.dataset.state === "compact";
        if (g.place === "float") {
          const r = clampRect(g.rect || defRect());
          g.rect = r;
          Object.assign(c.style, { left: r.x + "px", top: r.y + "px", width: r.w + "px", height: r.h + "px" });
          c.classList.remove("pg-sized");
        } else {
          c.style.left = c.style.top = c.style.height = "";
          c.style.width = g.w && !compact ? g.w + "px" : "";
          c.classList.toggle("pg-sized", !!g.w && !compact);
        }
        c.dataset.active = g.active || "";
      });
      // Columns that no longer have a group go, after their panels moved into their new columns above (removing one
      // first would take the panel out of the page with it).
      Object.keys(cols).forEach(id => {
        if (st.groups.find(g => g.id === id)) return;
        cols[id].querySelectorAll(".pg-stack > [data-panel]").forEach(el => cols[id].before(el)); // never lose a panel
        cols[id].remove(); delete cols[id];
      });
      prevVis = nowVis;
      fit();
    } finally {
      rendering = false;
      if (mo) mo.takeRecords();
    }
  }
  const leftOf = (a, b) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING) && a.parentNode === b.parentNode;
  const rightOf = (a, b) => !!(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_PRECEDING) && a.parentNode === b.parentNode && a.dataset.place === "right";

  // Too narrow for the docked columns and a usable chat: the right column floats over the chat's edge, then the left.
  function fit() {
    if (!ws) return;
    const W = ws.getBoundingClientRect().width;
    const dock = st.groups.filter(g => g.place !== "float").map(g => cols[g.id]).filter(c => c && !c.hidden);
    dock.forEach(c => c.classList.remove("pg-over"));
    const w = c => c.getBoundingClientRect().width;
    let used = dock.reduce((s, c) => s + w(c), 0);
    ["right", "left"].forEach(pl => {
      if (W - used >= MIN_CHAT) return;
      const c = dock.find(x => x.dataset.place === pl);
      if (c) { used -= w(c); c.classList.add("pg-over"); }
    });
  }

  // ---------- floating windows ----------
  function bounds() { const r = (ws || $id("workspace")).getBoundingClientRect(); return { W: r.width, H: r.height, L: r.left, T: r.top }; }
  function defRect(x, y) {
    const b = bounds(), w = Math.min(420, b.W - 40), h = Math.min(560, b.H - 40);
    return { x: x != null ? x - 60 : (b.W - w) / 2, y: y != null ? y - 16 : 24, w, h };
  }
  function clampRect(r) {
    const b = bounds();
    const w = Math.max(260, Math.min(r.w || 420, b.W - 16)), h = Math.max(200, Math.min(r.h || 520, b.H - 16));
    return { x: Math.round(Math.max(8, Math.min(r.x, b.W - w - 8))), y: Math.round(Math.max(4, Math.min(r.y, b.H - h - 8))), w: Math.round(w), h: Math.round(h) };
  }

  // ---------- moving ----------
  function move(id, to) {
    const from = groupOf(id); if (!P[id]) return;
    if (from) {
      if (to.join === from.id || (to.place && to.place === from.place && to.place !== "float")) { from.active = id; save(); render(); return; }
      from.members = from.members.filter(m => m !== id);
      if (!from.members.length) st.groups = st.groups.filter(g => g !== from);
      else if (from.active === id) from.active = from.members[0];
    }
    let g;
    if (to.join) g = st.groups.find(x => x.id === to.join);
    if (!g && (to.place === "left" || to.place === "right")) g = sideGroup(st, to.place);
    if (!g) { g = { id: "F" + Date.now().toString(36) + Math.random().toString(36).slice(2, 5), place: "float", members: [], rect: clampRect(to.rect || defRect(to.x, to.y)) }; st.groups.push(g); }
    g.members.push(id); g.active = id;
    // The compact Team rail is a 56px strip of orbs: in a floating window or beside other tabs it opens wide.
    const te = P.team.el();
    if (id === "team" && (g.place === "float" || g.members.length > 1) && te && te.dataset.state === "compact" && window.Rails && Rails.setTeamState) Rails.setTeamState("expanded");
    save(); render();
  }
  function moveGroup(gid, to) { // a floating window dragged whole onto an edge or another group
    const g = st.groups.find(x => x.id === gid); if (!g) return;
    const ms = g.members.slice(), act = g.active;
    ms.forEach(m => move(m, to.place === "float" ? { join: gid } : to));
    const t = groupOf(act); if (t) { t.active = act; save(); render(); }
  }
  function reset() { try { localStorage.removeItem(KEY); } catch (e) {} st = valid(defaults()); Object.values(cols).forEach(c => { c.style.cssText = ""; }); save(); render(); }

  // Where a drop at (x, y) lands: another group's column, a docking edge, or a new floating window.
  function target(x, y, self) {
    const b = bounds(), lx = x - b.L;
    for (const g of st.groups) {
      const c = cols[g.id];
      if (!c || c.hidden || g.id === self) continue;
      const r = c.getBoundingClientRect();
      if (x >= r.left && x <= r.right && y >= r.top && y <= r.bottom) return { join: g.id, rect: r };
    }
    const edge = Math.max(90, Math.min(200, b.W * 0.14));
    if (lx < edge) return { place: "left", rect: { left: b.L, top: b.T, width: edge * 1.6, height: b.H } };
    if (lx > b.W - edge) return { place: "right", rect: { left: b.L + b.W - edge * 1.6, top: b.T, width: edge * 1.6, height: b.H } };
    return { place: "float" };
  }

  let drag = null, hint = null, ghost = null;
  function startDrag(e, id, gid) {
    if (e.button !== 0) return;
    const x0 = e.clientX, y0 = e.clientY, g = st.groups.find(x => x.id === gid);
    const whole = g && g.place === "float" && g.members.length === 1 || (g && g.place === "float" && e.target.closest(".pg-super") && !e.target.closest(".pg-tab"));
    let live = false;
    const c = cols[gid], r0 = c && c.getBoundingClientRect(), b0 = bounds();
    // perf (Dec 2026): pointer events can arrive several times per frame; the move and the drop-target hit test
    // (which measures every column) run once per frame on the newest position.
    let lastMv = null, mvFrame = 0;
    const mv = ev => {
      if (live) ev.preventDefault();
      lastMv = ev; if (!mvFrame) mvFrame = requestAnimationFrame(() => { mvFrame = 0; if (lastMv) mvNow(lastMv); });
    };
    const mvNow = ev => {
      if (!live) {
        if (Math.hypot(ev.clientX - x0, ev.clientY - y0) < DRAG_PX) return;
        live = true; drag = { id, gid, whole };
        document.body.classList.add("pg-dragging");
        hint = document.createElement("div"); hint.className = "pg-hint"; document.body.append(hint);
        if (!whole) { ghost = document.createElement("div"); ghost.className = "pg-ghost"; ghost.innerHTML = `${ic(P[id].icon())}<span>${P[id].name()}</span>`; document.body.append(ghost); }
      }
      ev.preventDefault();
      if (whole && c) { // the window follows the pointer
        const r = clampRect({ x: r0.left - b0.L + ev.clientX - x0, y: r0.top - b0.T + ev.clientY - y0, w: r0.width, h: r0.height });
        Object.assign(c.style, { left: r.x + "px", top: r.y + "px" }); g.rect = r;
      }
      if (ghost) Object.assign(ghost.style, { left: ev.clientX + 12 + "px", top: ev.clientY + 10 + "px" });
      const t = target(ev.clientX, ev.clientY, whole ? gid : (g && g.members.length === 1 ? gid : null));
      drag.t = t;
      if (t.rect) { hint.hidden = false; Object.assign(hint.style, { left: t.rect.left + "px", top: t.rect.top + "px", width: t.rect.width + "px", height: t.rect.height + "px" }); }
      else if (!whole) { const r = defRect(ev.clientX - b0.L, ev.clientY - b0.T), rr = clampRect(r); hint.hidden = false; Object.assign(hint.style, { left: rr.x + b0.L + "px", top: rr.y + b0.T + "px", width: rr.w + "px", height: rr.h + "px" }); drag.rect = rr; }
      else hint.hidden = true;
    };
    const end = (ok, ev) => {
      if (mvFrame) { cancelAnimationFrame(mvFrame); mvFrame = 0; if (lastMv) mvNow(lastMv); }
      removeEventListener("pointermove", mv, true); removeEventListener("pointerup", up, true); removeEventListener("keydown", key, true); removeEventListener("pointercancel", cancel, true);
      if (!live) return;
      // A drag that moved something swallows the click that follows it.
      addEventListener("click", stop, { capture: true, once: true }); setTimeout(() => removeEventListener("click", stop, true), 0);
      document.body.classList.remove("pg-dragging");
      if (hint) hint.remove(); if (ghost) ghost.remove(); hint = ghost = null;
      const d = drag; drag = null;
      if (!ok || !d || !d.t) { render(); return; }
      if (d.whole) { if (d.t.place === "float") { save(); render(); } else moveGroup(gid, d.t); }
      else move(id, d.t.place === "float" ? { place: "float", rect: d.rect } : d.t);
    };
    const stop = ev => { ev.stopPropagation(); ev.preventDefault(); };
    const up = ev => end(true, ev), cancel = () => end(false);
    const key = ev => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); if (whole && c && r0) g.rect = { x: r0.left - b0.L, y: r0.top - b0.T, w: r0.width, h: r0.height }; end(false); } };
    addEventListener("pointermove", mv, true); addEventListener("pointerup", up, true); addEventListener("pointercancel", cancel, true); addEventListener("keydown", key, true);
  }

  // ---------- wiring ----------
  const NOT_HANDLE = "button, a, input, select, textarea, label, [contenteditable], [role=button], [role=tab], .rt-list, .rt-clist, .ov-row";
  function wireSuper(sup, gid) {
    sup.addEventListener("click", e => {
      const db = e.target.closest(".pg-dockbtn");
      if (db) { moveGroup(gid, { place: "right" }); return; }
      const t = e.target.closest(".pg-tab"); if (!t) return;
      const g = st.groups.find(x => x.id === gid); if (!g) return;
      g.active = t.dataset.p; save(); render();
      const nt = cols[gid] && cols[gid].querySelector(`.pg-tab[data-p="${g.active}"]`); if (nt) nt.focus();
    });
    sup.addEventListener("keydown", e => {
      if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
      const tabs = [...sup.querySelectorAll(".pg-tab")], i = tabs.indexOf(document.activeElement); if (i < 0) return;
      e.preventDefault(); tabs[(i + (e.key === "ArrowRight" ? 1 : tabs.length - 1)) % tabs.length].click();
    });
    sup.addEventListener("pointerdown", e => {
      if (e.target.closest(".pg-dockbtn")) return;
      const t = e.target.closest(".pg-tab"), g = st.groups.find(x => x.id === gid); if (!g) return;
      startDrag(e, t ? t.dataset.p : g.active, gid);
    });
    sup.addEventListener("contextmenu", e => { const t = e.target.closest(".pg-tab"); const g = st.groups.find(x => x.id === gid); if (!g) return; e.preventDefault(); menu(e.clientX, e.clientY, t ? t.dataset.p : g.active); });
  }
  // A panel's own header drags it too (when its column has no tab strip, that is the only handle).
  function wireHandles() {
    document.addEventListener("pointerdown", e => {
      const el = e.target.closest && e.target.closest("[data-panel]");
      if (!el || !el.closest(".pg-stack")) return;
      const id = el.dataset.panel, h = P[id] && e.target.closest(P[id].handle);
      if (!h || !el.contains(h) || e.target.closest(NOT_HANDLE)) return;
      const g = groupOf(id); if (g) startDrag(e, id, g.id);
    });
    document.addEventListener("contextmenu", e => {
      const el = e.target.closest && e.target.closest("[data-panel]");
      if (!el || !el.closest(".pg-stack")) return;
      const id = el.dataset.panel; if (!P[id] || !e.target.closest(P[id].handle) || e.target.closest("input, textarea")) return;
      e.preventDefault(); menu(e.clientX, e.clientY, id);
    });
  }
  function wireEdge(edge, gid) {
    edge.addEventListener("pointerdown", e => {
      const g = st.groups.find(x => x.id === gid), c = cols[gid]; if (!g || !c || e.button !== 0) return;
      e.preventDefault(); e.stopPropagation(); edge.setPointerCapture(e.pointerId);
      const x0 = e.clientX, y0 = e.clientY, r0 = c.getBoundingClientRect();
      document.body.classList.add(g.place === "float" ? "pg-sizing2" : "pg-sizing");
      // perf (Dec 2026): the other columns and the workspace don't change size during this drag, so they're measured
      // once here, not on every pointer event (each measure right after a width write forced a full layout), and the
      // width is written at most once per frame.
      const b = bounds();
      const other = st.groups.filter(x => x.place !== "float" && x !== g).map(x => cols[x.id]).filter(x => x && !x.hidden && !x.classList.contains("pg-over")).reduce((s, x) => s + x.getBoundingClientRect().width, 0);
      const max = Math.max(MIN_COL, b.W - other - MIN_CHAT);
      let lastEv = null, frame = 0;
      const apply = () => {
        frame = 0; const ev = lastEv; if (!ev) return;
        if (g.place === "float") {
          g.rect = clampRect({ x: g.rect.x, y: g.rect.y, w: r0.width + ev.clientX - x0, h: r0.height + ev.clientY - y0 });
          Object.assign(c.style, { width: g.rect.w + "px", height: g.rect.h + "px" });
          return;
        }
        const w = Math.max(MIN_COL, Math.min(max, g.place === "left" ? r0.width + ev.clientX - x0 : r0.width - (ev.clientX - x0)));
        const nw = Math.round(w); if (nw === g.w && c.classList.contains("pg-sized")) return;
        g.w = nw; c.style.width = g.w + "px"; c.classList.add("pg-sized");
      };
      const mv = ev => { lastEv = ev; if (!frame) frame = requestAnimationFrame(apply); };
      const up = () => {
        if (frame) { cancelAnimationFrame(frame); apply(); }
        edge.removeEventListener("pointermove", mv); edge.removeEventListener("pointerup", up); edge.removeEventListener("pointercancel", up);
        document.body.classList.remove("pg-sizing", "pg-sizing2"); save(); render();
      };
      edge.addEventListener("pointermove", mv); edge.addEventListener("pointerup", up); edge.addEventListener("pointercancel", up);
    });
    edge.addEventListener("dblclick", () => { const g = st.groups.find(x => x.id === gid); if (!g) return; if (g.place === "float") g.rect = clampRect({ ...g.rect, w: 420, h: 560 }); else delete g.w; save(); render(); });
  }

  // Right-click menu: where this panel goes.
  let menuEl = null;
  function closeMenu() { if (menuEl) { menuEl.remove(); menuEl = null; } }
  function menu(x, y, id) {
    closeMenu();
    const g = groupOf(id); if (!g) return;
    const opts = [["left", "Dock left", "panel-left"], ["right", "Dock right", "panel-right"], ["float", "Float", "maximize-2"]].filter(o => o[0] !== g.place || (o[0] === "float" && g.members.length > 1));
    menuEl = document.createElement("div"); menuEl.className = "pg-menu"; menuEl.setAttribute("role", "menu");
    menuEl.innerHTML = `<div class="pg-mhd">${P[id].name()}</div>` + opts.map(o => `<button type="button" role="menuitem" data-to="${o[0]}">${ic(o[2])}<span>${o[1]}</span></button>`).join("")
      + `<div class="pg-msep"></div><button type="button" role="menuitem" data-to="reset">${ic("rotate-ccw")}<span>Reset layout</span></button>`;
    document.body.append(menuEl);
    const r = menuEl.getBoundingClientRect();
    Object.assign(menuEl.style, { left: Math.min(x, innerWidth - r.width - 8) + "px", top: Math.min(y, innerHeight - r.height - 8) + "px" });
    menuEl.addEventListener("click", e => {
      const b = e.target.closest("button"); if (!b) return;
      const to = b.dataset.to; closeMenu();
      if (to === "reset") reset();
      else if (to === "float") { const el = P[id].el(), r2 = el && el.getBoundingClientRect(), bb = bounds(); move(id, { place: "float", rect: r2 && r2.width ? { x: r2.left - bb.L - 24, y: r2.top - bb.T + 24, w: Math.max(320, Math.min(r2.width, 520)), h: Math.min(r2.height, 600) } : null }); }
      else move(id, { place: to });
    });
    const b0 = menuEl.querySelector("button"); if (b0) b0.focus();
  }
  document.addEventListener("pointerdown", e => { if (menuEl && !menuEl.contains(e.target)) closeMenu(); }, true);
  document.addEventListener("keydown", e => { if (e.key === "Escape" && menuEl) { e.stopPropagation(); closeMenu(); } }, true);

  // ---------- watching ----------
  let mo = null, queued = false;
  // 12 Dec 2026 (the owner's screenshot: an empty, see-through column on the right). Review's drawer is removed from
  // inside its column when it closes; that change is inside .pg-stack, which the observer below didn't watch, so the
  // column kept its width with nothing in it. Each stack's own children are watched now (not the subtree: a streaming
  // reply must not wake this).
  const watchStack = c => { if (mo && c && !c.__watched) { mo.observe(c.querySelector(".pg-stack"), { childList: true }); c.__watched = true; } };
  const schedule = () => { if (rendering || queued) return; queued = true; Promise.resolve().then(() => { queued = false; render(); }); };
  function boot() {
    ws = $id("workspace"); if (!ws) return;
    render();
    mo = new MutationObserver(schedule);
    mo.observe(ws, { childList: true });
    const v = $id("view"); if (v) mo.observe(v, { childList: true });
    mo.observe(ws, { subtree: true, attributes: true, attributeFilter: ["hidden", "data-state", "data-kind"] });
    Object.values(cols).forEach(watchStack);
    addEventListener("resize", () => { st.groups.forEach(g => { if (g.place === "float" && g.rect) g.rect = clampRect(g.rect); }); render(); });
    wireHandles();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", () => setTimeout(boot, 0)); else setTimeout(boot, 0);

  return { render, move, reset, get layout() { return JSON.parse(JSON.stringify(st)); }, groupOf: id => { const g = groupOf(id); return g && { id: g.id, place: g.place, active: g.active, members: g.members.slice() }; } };
})();
window.Panels = Panels;
