// 0.26 Designs: every design in one list, each with its own chat, and the design Argus is
// working on opens by itself.
//   - A Designs panel beside the canvas lists every design (newest first) with a live
//     thumbnail, where it lives, when it changed and a dot while Argus works on it. Search,
//     rename (double-click) and remove (files stay on disk). The rail's Designs button folds it.
//   - Opening a design opens its page AND its own chat (Go: OpenDesign). Leaving Design goes
//     back to the chat you came from.
//   - After a turn, Go names the design the turn wrote (the "design" event, design_library.go):
//     in Design it switches to that design; elsewhere it follows Settings › Design (ask,
//     always, never) and the card opens the right design, not whatever was on screen before.
//   - With no design open, the canvas shows the designs as a gallery, plus New design,
//     a page from the current folder and a local dev server.
(() => {
  Object.assign(IC, {
    m_designs: '<rect x="1.8" y="1.8" width="5.2" height="5.2" rx="1"/><rect x="9" y="1.8" width="5.2" height="5.2" rx="1"/><rect x="1.8" y="9" width="5.2" height="5.2" rx="1"/><rect x="9" y="9" width="5.2" height="5.2" rx="1"/>',
    m_search: '<circle cx="7" cy="7" r="4.6"/><path d="m10.4 10.4 3.6 3.6"/>',
    m_folder: '<path d="M1.8 4.2c0-.7.5-1.2 1.2-1.2h3l1.5 1.6H13c.7 0 1.2.5 1.2 1.2v6.2c0 .7-.5 1.2-1.2 1.2H3c-.7 0-1.2-.5-1.2-1.2z"/>',
    m_trash: '<path d="M2.8 4.2h10.4M6.2 4.2V2.8h3.6v1.4M4.2 4.2l.7 9h6.2l.7-9"/>',
    m_pen: '<path d="m10.6 2.6 2.8 2.8-7.6 7.6H3v-2.8z"/>',
  });
  const call = (fn, ...a) => (API()[fn] ? API()[fn](...a) : Promise.resolve(null));
  const note = (t, kind) => (typeof toast === "function" ? toast(t, kind) : (typeof toastLine === "function" ? toastLine(t) : null));
  const isDesignConv = id => typeof id === "string" && id.startsWith("design-");
  const DL = {
    items: [],
    panel: localStorage.getItem("argus.dlib") !== "0", // the Designs panel is unfolded (0.26.2: was DL.open, which overwrote the open() function)
    query: "",
    prev: null,     // the chat to go back to when leaving Design
    busy: false,
  };
  window.DESIGNS = DL;
  const curId = () => (D && D.current ? D.current.id : "");

  // ---------- opening a design (its page and its chat) ----------
  async function open(id, opts) {
    opts = opts || {};
    if (!id) return false;
    if (typeof leaveTurn === "function") leaveTurn();
    const r = await call("OpenDesign", id);
    if (!r) return false;
    if (r.error) { note(r.error, "error"); refreshList(); return false; }
    const conv = r.conv || {};
    convId = conv.id;
    if (conv.folder && S && S.prefs) { S.prefs.folder = conv.folder; if (typeof setFolder === "function") setFolder(conv.folder); }
    loadConv(conv);
    if (!conv.messages || !conv.messages.length) designHello(r.design && r.design.current);
    if (conv.running) {
      const col = $("#log .col", pane);
      if (col) { const hr = $(".hero", col); if (hr) hr.remove(); current = argusMsg(); col.append(current.el); setBusy(true); thinking(true, "Still working…"); }
    }
    D = r.design; viewing = 0; compare = []; selection = null;
    if (view === "design") { drawDesign(); }
    refreshList();
    if (typeof refreshSide === "function") refreshSide();
    if (opts.toast && D.current) note(`Opened ${D.current.name}`, "ok");
    return true;
  }
  DL.open = open;

  // A design's empty chat says what it is about instead of the general greeting.
  function designHello(cur) {
    const col = $("#log .col", pane); if (!col || !cur) return;
    col.innerHTML = "";
    const el = h("div", "dhello", `<div class="label acc">Design</div><div class="dh-t">${esc(cur.name)}</div><p>This chat is only about this design. Describe what to change and ${BrandName.NAME} edits <span class="mono">${esc(cur.path || cur.url || "it")}</span> in place, saving a version each time.</p>`);
    col.append(el);
  }

  async function openAndShow(id) {
    if (!(await open(id))) return;
    if (view !== "design") show("design");
  }
  DL.openAndShow = openAndShow;

  // Leaving Design from a design's chat goes back to the chat you came from.
  async function backToChat() {
    tab = "work";
    const p = DL.prev; DL.prev = null;
    if (p && p !== "main" && !isDesignConv(p)) { await openChat(p); return; }
    if (!p && S && S.project) {
      if (typeof leaveTurn === "function") leaveTurn();
      await API().NewConversation(); convId = ""; hero(); _show("work"); if (typeof refreshSide === "function") refreshSide();
      return;
    }
    await openChat("main");
  }

  const _show = window.show;
  let leaving = false;
  window.show = function (v, ...rest) {
    if (v === "chat") v = "work";
    if (v === "work" && isDesignConv(convId) && !leaving) {
      leaving = true;
      backToChat().finally(() => { leaving = false; });
      return;
    }
    if (v === "design" && view !== "design" && !isDesignConv(convId)) DL.prev = convId || (S && S.project ? "" : "main");
    return _show(v, ...rest);
  };

  // A design's chat (from a notification, search or Home) opens in Design.
  const _openChat = window.openChat;
  window.openChat = function (id, ...rest) {
    if (isDesignConv(id)) return openAndShow(id.slice("design-".length));
    return _openChat(id, ...rest);
  };

  // ---------- the "design" event: open the design Argus just worked on ----------
  DL.onEvent = function (d) {
    refreshList();
    if (!d || !d.id) return false; // an older event shape: app.js handles it
    if (view === "design") {
      if (d.id !== curId()) open(d.id, { toast: true });
      else drawDesign();
      return true;
    }
    const mode = (S && S.prefs && S.prefs.design_mode) || "ask";
    if (mode === "always" || (d.three && mode !== "never")) { openAndShow(d.id); return true; }
    $("#designDot").className = "dotnew";
    if (mode === "never") return true;
    const what = d.name || (d.target && (d.target.kind === "url" ? d.target.url : d.target.path)) || "the design";
    const card = h("div", "card confirm", `<div class="title"><span class="label acc">${d.created ? "New design" : "Design updated"}</span></div><div><b>${esc(what)}</b> is ready to preview live, with its own chat, versions and point-to-edit.</div>
      <div class="actions"><button class="btn accent sm yes">Open Design</button><button class="btn line sm no">Not now</button><button class="btn ghost sm al">Always open</button></div>`);
    card.querySelector(".yes").onclick = () => { card.remove(); openAndShow(d.id); };
    card.querySelector(".no").onclick = () => card.remove();
    card.querySelector(".al").onclick = async () => { await API().SetDesignMode("always"); S.prefs.design_mode = "always"; card.remove(); openAndShow(d.id); };
    const col = $("#log .col", pane); if (col) { col.append(card); scrollDown(true); }
    return true;
  };
  if (window.runtime && window.runtime.EventsOn) window.runtime.EventsOn("designs", () => refreshList());

  // 0.26.2: open_view design names the design to put on screen (Go: design_open.go). It opens
  // that design with its own chat, never just the Design tab with whatever was there before.
  if (window.runtime && window.runtime.EventsOn) window.runtime.EventsOn("design:open", d => {
    if (!d || !d.id) { if (view !== "design") show("design"); return; }
    if (view === "design" && d.id === curId() && isDesignConv(convId)) { drawDesign(); return; }
    openAndShow(d.id);
  });

  // The preview says what it drew (reveal.js). Only the design on the canvas counts, never a
  // thumbnail in the list.
  addEventListener("message", e => {
    const m = e.data || {};
    if (m.argus !== "rendered" || !D || !D.current) return;
    if (!$$("#dstage iframe").some(f => f.contentWindow === e.source)) return;
    call("DesignRendered", D.current.id, { page: String(m.page || ""), visible: +m.visible || 0, words: +m.words || 0, images: +m.images || 0, revealed: +m.revealed || 0, title: String(m.title || "") });
  });

  // ---------- the Designs panel ----------
  const _designView = designView;
  designView = function (el) {
    _designView(el);
    const wrap = $(".design", el); if (!wrap) return;
    const rail = $(".drail", wrap);
    const lib = h("aside", "dlib", `<div class="dlhead"><span class="label">Designs</span><span class="dlcount"></span><span class="grow"></span><button class="btn ghost xs icon dlnew" title="New design">${icon("plus", "i sm")}</button><button class="btn ghost xs icon dlx" title="Hide designs">${icon("x", "i sm")}</button></div>
      <label class="dlsearch">${icon("m_search", "i sm")}<input class="field" placeholder="Search designs" aria-label="Search designs"></label>
      <div class="dllist" role="listbox" aria-label="Designs"></div>`);
    if (rail) rail.after(lib); else wrap.prepend(lib);
    const q = $(".dlsearch input", lib);
    q.value = DL.query;
    q.oninput = () => { DL.query = q.value; drawList(); };
    q.onkeydown = e => { e.stopPropagation(); if (e.key === "Enter") { const first = $(".dlrow", lib); if (first) first.click(); } if (e.key === "Escape") { q.value = ""; DL.query = ""; drawList(); } };
    $(".dlnew", lib).onclick = e => { e.stopPropagation(); newDesign($(".dlnew", lib)); };
    $(".dlx", lib).onclick = () => setOpen(false);
    if (rail) {
      const b = h("button", "rm", `${icon("m_designs", "i")}<span>Designs</span>`);
      b.id = "drdesigns"; b.title = "All designs";
      b.onclick = () => setOpen(!DL.panel);
      rail.prepend(b, h("span", "rsep"));
    }
    setOpen(DL.panel, true);
    refreshList();
    enter();
  };

  function setOpen(on, quiet) {
    DL.panel = !!on;
    localStorage.setItem("argus.dlib", DL.panel ? "1" : "0");
    const wrap = $(".design.studio"); if (wrap) wrap.classList.toggle("withlib", DL.panel);
    const b = $("#drdesigns"); if (b) b.classList.toggle("on", DL.panel);
    if (!quiet && DSTUDIO && DSTUDIO.layout) setTimeout(DSTUDIO.layout, 40);
    if (DL.panel && !quiet) { const q = $(".dlsearch input"); if (q) q.focus(); }
  }

  function newDesign(anchor) {
    const nb = $("#dnew");
    if (nb) { nb.click(); return; }
    note("Describe the design in the chat and it opens here.");
  }

  // Entering Design: show the design on screen with its own chat, or the gallery.
  async function enter() {
    const d = await call("Design");
    if (!d || view !== "design") return;
    if (d.current && convId !== "design-" + d.current.id) { await open(d.current.id); return; }
  }

  async function refreshList() {
    const items = await call("Designs");
    DL.items = Array.isArray(items) ? items : [];
    drawList();
    drawGalleryIfEmpty(); // the gallery may have drawn before the list arrived
  }
  DL.refresh = refreshList;

  function matches(it) {
    const q = DL.query.trim().toLowerCase(); if (!q) return true;
    return [it.name, it.path, it.url, it.where, it.brief, it.format].some(x => (x || "").toLowerCase().includes(q));
  }

  function thumbEl(it, big) {
    const t = h("div", "dlthumb" + (big ? " big" : ""));
    if (it.missing) { t.append(h("div", "dlico", icon("m_folder", "i"))); return t; }
    if (it.url && !it.path) { t.append(h("div", "dlico", icon("globe", "i"))); return t; }
    if (it.three) { t.append(h("div", "dlico", icon("m_3d", "i"))); return t; }
    if (it.thumb) {
      const f = h("iframe");
      f.src = it.thumb; f.loading = "lazy"; f.tabIndex = -1; f.title = it.name;
      f.setAttribute("sandbox", "allow-scripts");
      f.setAttribute("aria-hidden", "true");
      t.append(f);
      if (big) requestAnimationFrame(() => { if (t.clientWidth) t.style.setProperty("--ts", (t.clientWidth / 1280).toFixed(4)); });
    } else t.append(h("div", "dlico", icon("file", "i")));
    return t;
  }

  function drawList() {
    const box = $(".dllist"); if (!box) return;
    const cnt = $(".dlcount"); if (cnt) cnt.textContent = DL.items.length ? pad(DL.items.length) : "";
    box.innerHTML = "";
    const list = DL.items.filter(matches);
    if (!DL.items.length) { box.append(h("div", "dlempty", `No designs yet. Ask for something visual in the chat (a poster, a landing page, a logo) and it lands here with its own chat.`)); return; }
    if (!list.length) { box.append(h("div", "dlempty", "No design matches that.")); return; }
    const cur = curId();
    list.forEach((it, i) => {
      const row = h("div", "dlrow" + (it.id === cur ? " on" : "") + (it.missing ? " missing" : ""));
      row.setAttribute("role", "option"); row.setAttribute("aria-selected", it.id === cur ? "true" : "false"); row.tabIndex = 0;
      row.dataset.id = it.id;
      const th = i < 30 ? thumbEl(it) : (() => { const t = h("div", "dlthumb"); t.append(h("div", "dlico", icon("file", "i"))); return t; })();
      const meta = h("div", "dlmeta", `<div class="dlname">${esc(it.name)}${it.live ? '<span class="dllive" title="' + esc(BrandName.NAME) + ' is working on it"></span>' : ""}</div>
        <div class="dlsub">${esc(it.format ? it.format + " · " : "")}${esc(it.missing ? "Folder missing" : it.where)}</div>
        <div class="dlsub weak">${esc(it.path || it.url || "")}${it.updated ? " · " + esc(it.updated) : ""}</div>`);
      const acts = h("div", "dlacts");
      const rn = h("button", "btn ghost xs icon", icon("m_pen", "i sm")); rn.title = "Rename";
      const rm = h("button", "btn ghost xs icon", icon("m_trash", "i sm")); rm.title = "Remove from Designs (files stay on disk)";
      acts.append(rn, rm);
      row.append(th, meta, acts);
      row.onclick = e => { if (e.target.closest(".dlacts") || e.target.closest("input")) return; if (it.id !== cur) open(it.id); };
      row.onkeydown = e => {
        if (e.key === "Enter") { e.preventDefault(); row.click(); }
        if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); const n = e.key === "ArrowDown" ? row.nextElementSibling : row.previousElementSibling; if (n && n.classList.contains("dlrow")) n.focus(); }
      };
      const rename = () => {
        const nm = $(".dlname", meta);
        const inp = h("input", "field dlrename"); inp.value = it.name;
        nm.replaceWith(inp); inp.focus(); inp.select();
        const done = async ok => { if (ok && inp.value.trim() && inp.value.trim() !== it.name) { DL.items = (await call("RenameDesign", it.id, inp.value.trim())) || DL.items; if (it.id === curId()) D = await call("Design"); } drawList(); };
        inp.onkeydown = e => { e.stopPropagation(); if (e.key === "Enter") done(true); if (e.key === "Escape") done(false); };
        inp.onblur = () => done(true);
      };
      rn.onclick = e => { e.stopPropagation(); rename(); };
      $(".dlname", meta).ondblclick = e => { e.stopPropagation(); rename(); };
      rm.onclick = async e => {
        e.stopPropagation();
        if (it.live) { note(`${BrandName.NAME} is still working on it. Try again when it's done.`); return; }
        if (!rm.dataset.sure) { rm.dataset.sure = "1"; rm.classList.add("sure"); rm.title = "Click again to remove. Files stay on disk."; setTimeout(() => { delete rm.dataset.sure; rm.classList.remove("sure"); }, 2600); return; }
        const wasCur = it.id === curId();
        DL.items = (await call("RemoveDesign", it.id)) || [];
        if (wasCur) { convId = ""; D = await call("Design"); const p = DL.prev; DL.prev = null; if (p && !isDesignConv(p)) await _openChat(p); else await _openChat("main"); }
        drawList();
      };
      box.append(row);
    });
  }

  // ---------- the canvas with no design open: a gallery ----------
  const _drawStage = drawStage;
  drawStage = function () {
    if (view === "design" && D && !D.current) { drawGallery(); return; }
    _drawStage();
  };
  function drawGalleryIfEmpty() { if (view === "design" && D && !D.current) drawGallery(); }

  function drawGallery() {
    const st = $("#dstage"); if (!st) return;
    st.innerHTML = "";
    const zl = $("#dzoom"); if (zl) zl.style.display = "none";
    const g = h("div", "dgallery");
    g.append(h("div", "dghead", `<div class="label acc">Designs</div><div class="big2">${DL.items.length ? "Pick a design, or start a new one." : "Nothing designed yet."}</div><p class="lead">Each design has its own chat and versions. When ${BrandName.NAME} makes or changes one, it opens here by itself.</p>`));
    const grid = h("div", "dggrid");
    const nw = h("button", "dgcard new", `<div class="dlthumb big"><div class="dlico">${icon("plus", "i")}</div></div><div class="dgname">New design</div><div class="dlsub">Post, slide, poster, screen…</div>`);
    nw.onclick = e => { e.stopPropagation(); newDesign(nw); };
    grid.append(nw);
    DL.items.slice(0, 24).forEach(it => {
      const c = h("button", "dgcard" + (it.missing ? " missing" : ""));
      c.append(thumbEl(it, true), h("div", "dgname", `${esc(it.name)}${it.live ? '<span class="dllive"></span>' : ""}`), h("div", "dlsub", esc((it.format ? it.format + " · " : "") + (it.missing ? "Folder missing" : it.where) + (it.updated ? " · " + it.updated : ""))));
      c.onclick = () => open(it.id);
      grid.append(c);
    });
    g.append(grid);
    const more = h("div", "dgmore");
    const fp = h("button", "btn line sm", `${icon("m_folder", "i sm")}Preview a page in ${esc(((S && S.prefs && S.prefs.folder) || "this folder").split(/[\\/]/).filter(Boolean).pop() || "this folder")}`);
    fp.onclick = async () => { const r = await call("OpenFolderDesign", ""); if (r && !r.error) { DL.prev = DL.prev || convId; await adopt(r); } else if (r) note(r.error, "error"); };
    const srv = h("button", "btn line sm", `${icon("globe", "i sm")}Local server…`);
    srv.onclick = () => {
      const f = h("div", "urlform", `<input class="field mono" placeholder="localhost:5173"><button class="btn accent sm">Preview</button>`);
      srv.replaceWith(f);
      const inp = $("input", f); inp.focus();
      const go = async () => { const v = inp.value.trim(); if (!v) return; const r = await call("OpenFolderDesign", v); if (r && !r.error) await adopt(r); else if (r) note(r.error, "error"); };
      $("button", f).onclick = go; inp.onkeydown = e => { e.stopPropagation(); if (e.key === "Enter") go(); };
    };
    more.append(fp, srv);
    g.append(more);
    st.append(g);
  }

  // Go already opened a design (OpenFolderDesign, NewDesign): show its page and chat.
  async function adopt(r) {
    if (r && r.design && r.design.current) await open(r.design.current.id);
  }
  DL.adopt = adopt;

  // The Preview picker names the design it picks pages for.
  const _drawDesign = drawDesign;
  drawDesign = async function () {
    await _drawDesign();
    const pk = $("#dtarget .pk");
    if (pk) { pk.textContent = D && D.current ? D.current.name : "Preview"; pk.title = D && D.current ? D.current.folder : ""; }
    const tg = $("#dtarget"); if (tg) tg.style.display = D && !D.current ? "none" : "";
    $$(".dlrow").forEach(r => { const on = D && D.current && r.dataset.id === D.current.id; r.classList.toggle("on", !!on); r.setAttribute("aria-selected", on ? "true" : "false"); });
  };

  // Ctrl/Cmd+Shift+D jumps to the designs search from anywhere in Design.
  addEventListener("keydown", e => {
    if (view !== "design") return;
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && (e.key === "d" || e.key === "D")) {
      e.preventDefault(); if (!DL.panel) setOpen(true); const q = $(".dlsearch input"); if (q) q.focus();
    }
  });
})();
