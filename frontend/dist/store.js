// Add-ons Store (window.VIEWS.store; a window of its own in Desktop mode, appwin.js). Argus updates come in the app;
// add-ons are what the Store sells: skins (looks), features and desktop widgets. Browse by category, open an add-on,
// Get or Buy it, then Apply (skins) or Install (the rest).
//
// Everything the Store knows comes through one backend object, so the real catalog and payments plug in without
// touching the view:
//   StoreBackend = {
//     name,                        // shown in the sample banner when it is the local stand-in
//     sample,                      // true: purchases are simulated
//     catalog()        -> Promise<Catalog>          (store-catalog.js has the shape)
//     entitlements()   -> Promise<{ [id]: { owned: bool, installed: bool } }>
//     purchase(id)     -> Promise<{ ok: true } | { error: string }>   // a real backend opens checkout and resolves on success
//     install(id)      -> Promise<{ ok: true } | { error: string }>
//     uninstall(id)    -> Promise<{ ok: true } | { error: string }>
//   }
// ArgusStore.use(backend) swaps it; the local one keeps entitlements in localStorage per user.
const ArgusStore = (() => {
  const ic = (n, c = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(n, c) : "");
  const KEY = "argus.store.ent";

  const localBackend = {
    name: "Sample catalog",
    sample: true,
    async catalog() { return window.ArgusStoreCatalog || { categories: [], items: [] }; },
    async entitlements() {
      let ent = {}; try { ent = JSON.parse(localStorage.getItem(KEY) || "{}") || {}; } catch (e) { ent = {}; }
      for (const it of (await this.catalog()).items) if (it.included) ent[it.id] = { owned: true, installed: true };
      return ent;
    },
    async save(ent) { try { localStorage.setItem(KEY, JSON.stringify(ent)); } catch (e) {} },
    async purchase(id) {
      await new Promise(r => setTimeout(r, 700)); // stands in for checkout
      const ent = await this.entitlements(); ent[id] = { owned: true, installed: false }; await this.save(ent); return { ok: true };
    },
    async install(id) {
      const ent = await this.entitlements(); if (!ent[id] || !ent[id].owned) return { error: "Get it first." };
      ent[id].installed = true; await this.save(ent); return { ok: true };
    },
    async uninstall(id) {
      const ent = await this.entitlements(); if (ent[id]) ent[id].installed = false; await this.save(ent); return { ok: true };
    },
  };
  let backend = localBackend;

  const price = (it, cur) => !it.price ? "Free" : new Intl.NumberFormat(undefined, { style: "currency", currency: cur || "USD" }).format(it.price / 100);
  const art = it => it.art && it.art.img ? `background-image:url(${it.art.img})` : `background-image:linear-gradient(135deg, ${(it.art || {}).from || "#222"}, ${(it.art || {}).to || "#555"})`;

  // ---------- skins: preview with the existing looks ----------
  let preview = null; // { item, was }
  function startPreview(it) {
    if (!window.ArgusLooks || it.look == null) return;
    if (!preview) preview = { was: ArgusLooks.get() };
    preview.item = it;
    applyLookOnly(it.look);
  }
  // Paint a look without saving it (ArgusLooks.set saves): the same attribute apply() sets.
  function applyLookOnly(id) {
    const r = document.documentElement;
    if (id) r.dataset.look = id; else delete r.dataset.look;
    try { window.dispatchEvent(new Event("arguslook")); } catch (e) {}
  }
  function endPreview(keep) {
    if (!preview) return;
    const it = preview.item, was = preview.was; preview = null;
    if (keep && it) ArgusLooks.set(it.look); else ArgusLooks.set(was);
  }
  const lookOn = it => window.ArgusLooks && it.look != null && ArgusLooks.get() === it.look && !preview;

  // ---------- the view ----------
  let state = { cat: "all", q: "", open: "" };
  async function view(el, arg) {
    if (arg && typeof arg === "string") state.open = arg;
    const root = h("div", "st");
    el.append(root);
    let cat, ent;
    try { [cat, ent] = await Promise.all([backend.catalog(), backend.entitlements()]); }
    catch (e) { root.innerHTML = `<div class="st-empty">${ic("triangle-alert")}<b>The Store didn't load</b><span>${esc((e && e.message) || e)}</span><button type="button" class="btn line sm st-retry">Try again</button></div>`; root.querySelector(".st-retry").onclick = () => { el.innerHTML = ""; view(el); }; return; }
    const cats = [{ id: "all", name: "All", icon: "blocks" }, ...cat.categories, { id: "owned", name: "Library", icon: "check" }];

    root.innerHTML = `<nav class="st-side" aria-label="Store categories">
        <label class="st-search">${ic("search")}<input class="field" type="search" placeholder="Search add-ons" aria-label="Search add-ons"></label>
        <div class="st-cats" role="tablist"></div>
      </nav>
      <section class="st-main"></section>`;
    const side = root.querySelector(".st-cats"), main = root.querySelector(".st-main"), q = root.querySelector(".st-search input");
    q.value = state.q;
    q.oninput = () => { state.q = q.value.trim().toLowerCase(); state.open = ""; paint(); };

    function paintCats() {
      side.innerHTML = cats.map(c => `<button type="button" role="tab" data-c="${c.id}" class="${state.cat === c.id ? "on" : ""}" aria-selected="${state.cat === c.id}">${ic(c.icon)}<span>${esc(c.name)}</span>${c.id === "owned" ? `<em>${cat.items.filter(i => (ent[i.id] || {}).owned).length}</em>` : ""}</button>`).join("");
      side.querySelectorAll("button").forEach(b => b.onclick = () => { state.cat = b.dataset.c; state.open = ""; paint(); });
    }
    function status(it) {
      const e = ent[it.id] || {};
      if (it.kind === "skin") return lookOn(it) ? "In use" : e.owned ? (it.included ? "Included" : "Owned") : price(it, cat.currency);
      return e.installed ? "Installed" : e.owned ? "Owned" : price(it, cat.currency);
    }
    function list() {
      let items = cat.items;
      if (state.cat === "owned") items = items.filter(i => (ent[i.id] || {}).owned);
      else if (state.cat !== "all") items = items.filter(i => i.kind === state.cat);
      if (state.q) items = items.filter(i => (i.name + " " + i.tagline + " " + i.publisher).toLowerCase().includes(state.q));
      return items;
    }
    function paintGrid() {
      const items = list(), c = cats.find(x => x.id === state.cat) || cats[0];
      main.innerHTML = `${backend.sample ? `<div class="st-note">${ic("info")}<span>Preview store: purchases are simulated and nothing is charged.</span></div>` : ""}
        <header class="st-hd"><h2>${esc(state.q ? "Results" : c.id === "all" ? "Add-ons" : c.name)}</h2><span class="st-count">${items.length} ${items.length === 1 ? "add-on" : "add-ons"}</span></header>
        ${items.length ? `<div class="st-grid">${items.map(it => `<button type="button" class="st-card" data-id="${esc(it.id)}">
            <span class="st-art" style="${art(it)}"></span>
            <span class="st-meta"><b>${esc(it.name)}</b><span>${esc(it.tagline)}</span></span>
            <span class="st-foot"><span class="st-kind">${esc((cat.categories.find(x => x.id === it.kind) || {}).name || it.kind)}</span><span class="st-price ${(ent[it.id] || {}).owned ? "own" : ""}">${esc(status(it))}</span></span>
          </button>`).join("")}</div>`
          : `<div class="st-empty">${ic(state.cat === "owned" ? "blocks" : "search")}<b>${state.cat === "owned" ? "Nothing here yet" : "No add-ons match"}</b><span>${state.cat === "owned" ? "Add-ons you get show up here." : "Try another word or category."}</span></div>`}`;
      main.querySelectorAll(".st-card").forEach(b => b.onclick = () => { state.open = b.dataset.id; paint(); });
    }
    function paintDetail(it) {
      const e = ent[it.id] || {}, catName = (cat.categories.find(x => x.id === it.kind) || {}).name || it.kind;
      main.innerHTML = `<button type="button" class="btn ghost sm st-back">${ic("arrow-left")}${esc(catName)}</button>
        <article class="st-detail">
          <div class="st-hero" style="${art(it)}"></div>
          <div class="st-dhead">
            <div class="st-dtitle"><h2>${esc(it.name)}</h2><span>${esc(it.publisher)}${it.rating ? ` · ${ic("star", "i xs")} ${it.rating}` : ""}${it.installs ? ` · ${it.installs.toLocaleString()} installs` : ""}</span></div>
            <div class="st-acts"></div>
          </div>
          <p class="st-desc">${esc(it.description)}</p>
          ${it.highlights && it.highlights.length ? `<ul class="st-hl">${it.highlights.map(x => `<li>${ic("check")}${esc(x)}</li>`).join("")}</ul>` : ""}
          <dl class="st-facts"><div><dt>Type</dt><dd>${esc(catName)}</dd></div><div><dt>Version</dt><dd>${esc(it.version || "")}</dd></div><div><dt>Size</dt><dd>${esc(it.size || "")}</dd></div><div><dt>Price</dt><dd>${esc(price(it, cat.currency))}</dd></div></dl>
        </article>`;
      main.querySelector(".st-back").onclick = () => { state.open = ""; paint(); };
      const acts = main.querySelector(".st-acts");
      const btn = (label, cls, fn, icn) => { const b = h("button", "btn " + cls); b.type = "button"; b.innerHTML = (icn ? ic(icn) : "") + esc(label); b.onclick = async () => { b.disabled = true; try { await fn(b); } finally { b.disabled = false; } }; acts.append(b); return b; };
      const run = async (p, ok) => { const r = await p; if (r && r.error) { toast(r.error, "error"); return; } ent = await backend.entitlements(); if (ok) toast(ok); paint(); };

      if (it.kind === "skin") {
        const previewing = preview && preview.item && preview.item.id === it.id;
        if (previewing) {
          if (e.owned) btn("Keep this look", "accent sm", async () => { endPreview(true); paint(); }, "check");
          btn("Stop preview", "line sm", async () => { endPreview(false); paint(); });
        } else if (!lookOn(it)) btn("Preview", "line sm", async () => { startPreview(it); paint(); }, "eye");
        if (!e.owned) btn(it.price ? "Buy " + price(it, cat.currency) : "Get", "accent sm", b => buy(it, b, () => run(Promise.resolve({ ok: true }), it.name + " is yours")));
        else if (lookOn(it)) btn("In use", "ghost sm", async () => {}, "check").disabled = true;
        else if (!previewing) btn("Apply", "accent sm", async () => { endPreview(false); ArgusLooks.set(it.look); paint(); });
      } else if (!e.owned) {
        btn(it.price ? "Buy " + price(it, cat.currency) : "Get", "accent sm", b => buy(it, b, () => run(backend.install(it.id), it.name + " installed")));
      } else if (e.installed) {
        btn("Remove", "line sm", () => run(backend.uninstall(it.id), it.name + " removed"));
        btn("Installed", "ghost sm", async () => {}, "check").disabled = true;
      } else btn("Install", "accent sm", () => run(backend.install(it.id), it.name + " installed"), "download");
      // A disabled "state" button reads as a label, not a broken button.
      acts.querySelectorAll("button.ghost[disabled]").forEach(b => b.classList.add("st-state"));
    }
    // Free add-ons are claimed at once; a paid one asks first (a real backend opens its checkout here).
    async function buy(it, b, after) {
      if (it.price) {
        const ok = await confirmBuy(it);
        if (!ok) return;
      }
      b.innerHTML = ic("loader", "i sm spin") + (it.price ? "Buying" : "Getting");
      const r = await backend.purchase(it.id);
      if (r && r.error) { toast(r.error, "error"); paint(); return; }
      ent = await backend.entitlements();
      await after();
    }
    function confirmBuy(it) {
      return new Promise(res => {
        const sh = h("div", "st-sheet");
        sh.innerHTML = `<div class="st-dialog" role="dialog" aria-modal="true" aria-label="Buy ${esc(it.name)}">
          <span class="st-dart" style="${art(it)}"></span>
          <h3>Buy ${esc(it.name)}?</h3>
          <p>${esc(price(it, cat.currency))}, one time. ${backend.sample ? "This is the preview store: nothing is charged." : "You'll finish paying in your browser."}</p>
          <div class="st-dacts"><button type="button" class="btn line sm" data-a="no">Cancel</button><button type="button" class="btn accent sm" data-a="yes">Buy ${esc(price(it, cat.currency))}</button></div></div>`;
        const done = v => { sh.remove(); document.removeEventListener("keydown", key, true); res(v); };
        const key = ev => { if (ev.key === "Escape") { ev.stopPropagation(); done(false); } };
        sh.onclick = ev => { if (ev.target === sh) done(false); };
        sh.querySelector('[data-a=no]').onclick = () => done(false);
        sh.querySelector('[data-a=yes]').onclick = () => done(true);
        document.addEventListener("keydown", key, true);
        root.append(sh);
        sh.querySelector('[data-a=yes]').focus();
      });
    }
    function paint() {
      if (!root.isConnected) return;
      paintCats();
      const it = state.open && cat.items.find(x => x.id === state.open);
      if (it) paintDetail(it); else paintGrid();
      main.scrollTop = 0;
    }
    paint();
  }
  // Leaving the Store mid-preview puts the saved look back.
  window.addEventListener("argus-appwin-unmount", () => { if (preview && !document.querySelector(".st")) endPreview(false); });

  window.VIEWS = window.VIEWS || {};
  window.VIEWS.store = view;
  return { use(b) { backend = b || localBackend; }, get backend() { return backend; }, endPreview };
})();
window.ArgusStore = ArgusStore;
