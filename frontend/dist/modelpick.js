// 0.39.0 model pill: the composer's model button and its menu (Go: modelpick_app.go).
// The pill says "Auto" or the chat's model. The menu opens at once from the last list it had (ModelMenu never
// touches the network either), then refreshes in place: Auto first, recent picks, then each provider's models
// with a health dot and one plain word. A pick applies to this chat only and is remembered for it.
(function () {
  "use strict";
  let menu = null;      // last ModelMenu answer
  let pending = null;   // in-flight ModelMenu
  const api = () => (window.go && window.go.main && window.go.main.App) || {};
  const has = n => typeof api()[n] === "function";
  const el = (t, c, x) => { const e = document.createElement(t); if (c) e.className = c; if (x != null) e.innerHTML = x; return e; };
  const E = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const ic = (n, c) => (typeof icon === "function" ? icon(n, c || "i sm") : "");
  const cloud = () => !!(window.CloudModels && CloudModels.on && CloudModels.on());

  function load() {
    if (!has("ModelMenu")) return Promise.resolve(menu);
    if (!pending) pending = Promise.resolve(api().ModelMenu()).then(m => { pending = null; if (m) menu = m; return menu; }, () => { pending = null; return menu; });
    return pending;
  }

  function label(cur) {
    if (cloud()) return { text: "Cloud", title: BrandName.NAME + " Cloud answers this chat" };
    if (!cur || cur.auto) return { text: "Auto", title: "Auto picks the fastest working model · click to choose one for this chat" };
    return { text: cur.short || cur.model, title: (cur.label || cur.model) + (cur.own ? " · this chat" : " · your default") + " · click to change" };
  }

  // paint the pill from what we know; never waits.
  function paint(cur) {
    const b = document.getElementById("mpill"); if (!b) return;
    if (cur && menu) menu.current = cur;
    const l = label(cur || (menu && menu.current));
    const t = b.querySelector(".mpt"); if (t) t.textContent = l.text;
    b.title = l.title;
    b.classList.toggle("own", !!(cur || (menu && menu.current) || {}).own);
  }
  let syncT = 0;
  function sync() { // after a chat switch or a settings change
    clearTimeout(syncT);
    syncT = setTimeout(async () => { if (!has("ChatModel")) return; try { paint(await api().ChatModel()); } catch (e) {} load(); }, 60);
  }

  function dot(r) { return `<span class="mpdot ${E(r.health || "na")}" aria-hidden="true"></span>`; }
  function row(r, cur) {
    const sel = !cur.auto && cur.provider === r.provider && cur.model === r.id;
    const name = r.name && r.name !== r.id ? r.name : r.id.split("/").pop();
    const b = el("button", "mprow" + (sel ? " sel" : "") + (r.tools ? "" : " off"));
    b.type = "button";
    b.dataset.q = (r.short + " " + r.id + " " + (r.name || "")).toLowerCase();
    b.dataset.p = r.provider; b.dataset.m = r.id;
    b.innerHTML = `${dot(r)}<span class="mpn"><span class="mpname">${E(name)}</span>${r.free ? '<span class="mpfree">Free</span>' : ""}</span><span class="mpword">${E(r.tools ? r.status || "Ready" : "Chat only")}</span><span class="mpck">${sel ? ic("check") : ""}</span>`;
    b.title = r.tools ? r.id : (r.why || "Can't use tools, so it can't do work or Design");
    if (!r.tools) b.setAttribute("aria-disabled", "true");
    return b;
  }

  // opts.mode: "chat" (this chat's model), "default" (Settings › Models default), "chain" (add to Auto's list).
  let mode = { mode: "chat" };
  function curFor(m) {
    if (mode.mode === "chat") return (m && m.current) || { auto: true };
    return mode.current || { auto: mode.mode === "default" };
  }
  function draw(p, m) {
    const body = p.querySelector(".mpbody"), q = p.querySelector(".mpq");
    const cur = curFor(m);
    body.innerHTML = "";
    // Unreleased: an agent's thread ("bot") offers the same way back to your default.
    if ((mode.mode === "chat" && m && m.current && m.current.own) || (mode.mode === "bot" && cur.own)) {
      const d = el("button", "mprow dflt", `<span class="mpdot plus" aria-hidden="true">${ic("retry", "i xs")}</span><span class="mpn"><span class="mpname">Use my default</span></span><span class="mpword">${E((m && m.def) || "Settings › Models")}</span><span class="mpck"></span>`);
      d.type = "button"; d.dataset.p = ""; d.dataset.def = "1"; d.dataset.q = "default";
      body.append(d);
    }
    const auto = el("button", "mprow auto" + (cur.auto ? " sel" : ""), `<span class="mpdot auto" aria-hidden="true">${ic("sparks", "i xs")}</span><span class="mpn"><span class="mpname">Auto</span></span><span class="mpword">Picks the fastest working model</span><span class="mpck">${cur.auto ? ic("check") : ""}</span>`);
    auto.type = "button"; auto.dataset.p = "auto"; auto.dataset.q = "auto";
    if (mode.mode !== "chain") body.append(auto);
    const recent = (m && m.recent) || [];
    if (recent.length) {
      body.append(el("div", "mphd", "Recent"));
      recent.forEach(r => body.append(row(r, cur)));
    }
    const groups = (m && m.groups) || [];
    groups.forEach(g => {
      if (!g.models || !g.models.length) return;
      body.append(el("div", "mphd", E(g.short)));
      g.models.forEach(r => body.append(row(r, cur)));
    });
    if (m && !groups.length) body.append(el("div", "mpempty", "No models yet. Add one to choose it here."));
    if (!m) body.append(el("div", "mpempty", "Loading…"));
    const add = el("button", "mprow add", `<span class="mpdot plus" aria-hidden="true">${ic("plus", "i xs")}</span><span class="mpn"><span class="mpname">Add a model…</span></span>`);
    add.type = "button"; add.dataset.add = "1"; add.dataset.q = "";
    body.append(add);
    filter(p, q.value);
  }

  function filter(p, v) {
    v = String(v || "").trim().toLowerCase();
    const rows = [...p.querySelectorAll(".mprow")];
    rows.forEach(r => r.hidden = !!v && !r.dataset.add && !(r.dataset.q || "").includes(v));
    // a heading shows while a row under it does
    [...p.querySelectorAll(".mphd")].forEach(hd => {
      let n = hd.nextElementSibling, any = false;
      while (n && !n.classList.contains("mphd")) { if (n.classList.contains("mprow") && !n.hidden && !n.dataset.add) any = true; n = n.nextElementSibling; }
      hd.hidden = !any;
    });
    rows.forEach(r => r.classList.remove("kb"));
    const first = rows.find(r => !r.hidden && !r.classList.contains("off"));
    if (v && first) first.classList.add("kb");
  }

  function note(p, text) {
    let n = p.querySelector(".mpnote");
    if (!n) { n = el("div", "mpnote"); p.querySelector(".mpbody").before(n); }
    n.textContent = text; n.hidden = !text;
  }

  async function choose(p, b) {
    if (b.dataset.add) { close(); openAdd(); return; }
    if (b.classList.contains("off")) { note(p, b.title); return; }
    const prov = b.dataset.p, model = b.dataset.m || "";
    if (mode.mode !== "chat") { // Settings: the caller saves it
      const r = mode.onPick ? await mode.onPick(prov, model, b.querySelector(".mpname").textContent) : null;
      if (r && r.error) { note(p, r.error); return; }
      close(); return;
    }
    let v = null;
    try { v = await api().SetChatModel(prov, model); } catch (e) { v = { error: String(e) }; }
    if (v && v.error) { note(p, v.error); return; }
    paint(v); close(); menu = null; load();
    if (typeof toast === "function") try { toast(prov === "auto" ? "This chat uses Auto" : !prov ? "This chat follows your default" : "This chat uses " + (v.short || model), "ok"); } catch (e) {}
  }

  function close() { const p = document.getElementById("mpmenu"); if (p) p.remove(); const b = document.getElementById("mpill"); if (b) b.setAttribute("aria-expanded", "false"); document.removeEventListener("pointerdown", outside, true); }
  function outside(e) { const p = document.getElementById("mpmenu"); if (p && !p.contains(e.target) && !e.target.closest("#mpill")) close(); }

  function open(anchor, opts) {
    if (document.getElementById("mpmenu")) { close(); return; }
    mode = Object.assign({ mode: "chat" }, opts || {});
    if (mode.mode === "chat" && cloud() && typeof modelPopover === "function") { modelPopover(anchor); return; }
    const p = el("div", "pop mpmenu");
    p.id = "mpmenu"; p.setAttribute("role", "listbox"); p.setAttribute("aria-label", mode.mode === "bot" ? "Model for this agent" : "Model for this chat");
    p.innerHTML = `<div class="mphead"><span class="mpsearch"><svg class="i sm" viewBox="0 0 16 16" aria-hidden="true"><circle cx="7" cy="7" r="4.5" fill="none" stroke="currentColor" stroke-width="1.5"/><path d="m10.5 10.5 3 3" stroke="currentColor" stroke-width="1.5" stroke-linecap="round"/></svg><input class="mpq" type="text" placeholder="Search models" aria-label="Search models" autocomplete="off" spellcheck="false"></span></div><div class="mpbody"></div><div class="mpfoot"><span>${mode.mode === "chat" ? "Applies to this chat" : mode.mode === "bot" ? "Applies to this agent" : mode.mode === "chain" ? "Adds to the end of Auto's list" : "New chats use this"}</span>${mode.mode === "chat" ? '<button type="button" class="mpmanage">Manage</button>' : ""}</div>`;
    document.body.append(p);
    draw(p, menu); // the last list, right away
    place(p, anchor);
    anchor.setAttribute("aria-expanded", "true");
    const q = p.querySelector(".mpq");
    q.oninput = () => filter(p, q.value);
    q.onkeydown = e => {
      const vis = [...p.querySelectorAll(".mprow")].filter(r => !r.hidden && !r.classList.contains("off"));
      let i = vis.findIndex(r => r.classList.contains("kb"));
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault(); vis.forEach(r => r.classList.remove("kb"));
        i = e.key === "ArrowDown" ? Math.min(vis.length - 1, i + 1) : Math.max(0, i - 1);
        if (vis[i]) { vis[i].classList.add("kb"); vis[i].scrollIntoView({ block: "nearest" }); }
      } else if (e.key === "Enter") { e.preventDefault(); const r = vis[i >= 0 ? i : 0]; if (r) choose(p, r); }
      else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); const inp = document.getElementById("input"); if (inp) inp.focus(); }
    };
    p.addEventListener("click", e => {
      if (e.target.closest(".mpmanage")) { close(); if (typeof show === "function") show("settings", "models"); return; }
      const b = e.target.closest(".mprow"); if (b) choose(p, b);
    });
    setTimeout(() => { q.focus(); document.addEventListener("pointerdown", outside, true); }, 0);
    load().then(m => { if (document.getElementById("mpmenu") === p && m) { const v = q.value; draw(p, m); q.value = v; filter(p, v); } });
  }

  function place(p, a) {
    const r = a.getBoundingClientRect(), w = Math.min(340, innerWidth - 16);
    p.style.width = w + "px";
    let left = Math.max(8, Math.min(r.right - w, innerWidth - w - 8));
    p.style.left = left + "px";
    const below = innerHeight - r.bottom, above = r.top;
    const maxH = Math.min(440, Math.max(below, above) - 16);
    p.style.maxHeight = maxH + "px";
    if (above > below) p.style.bottom = (innerHeight - r.top + 6) + "px"; else p.style.top = (r.bottom + 6) + "px";
  }

  // "Add a model…": Settings › Providers & keys with the add flow open.
  function openAdd() {
    window.__openAddProvider = true;
    if (typeof show === "function") show("settings", "providers");
  }

  document.addEventListener("click", e => { const b = e.target.closest && e.target.closest("#mpill"); if (b) { e.stopPropagation(); open(b); } });
  // A model button anywhere else (Settings): the same menu, saving through opts.onPick.
  function pickFor(anchor, opts) { return open(anchor, opts); }
  document.addEventListener("pointerenter", e => { if (e.target && e.target.id === "mpill") load(); }, true);

  // A chat switch or a model change elsewhere repaints the pill.
  function wrap(name) {
    const f = window[name]; if (typeof f !== "function" || f.__mp) return;
    const g = function () { const r = f.apply(this, arguments); Promise.resolve(r).then(sync, sync); return r; };
    g.__mp = true; window[name] = g;
  }
  function boot() {
    ["loadConv", "newChat", "openChat"].forEach(wrap);
    try { if (window.runtime && runtime.EventsOn) runtime.EventsOn("model", () => { menu = null; sync(); }); } catch (e) {}
    sync();
  }
  if (document.readyState === "complete") setTimeout(boot, 0); else addEventListener("load", () => setTimeout(boot, 0));

  window.ModelPill = { open, close, sync, paint, load, openAdd, pickFor, _menu: () => menu };
})();
