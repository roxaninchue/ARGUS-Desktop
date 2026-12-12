// Add-ons Store (window.VIEWS.store; a window of its own in Desktop mode, appwin.js). Argus updates come in the app;
// add-ons are what the Store sells: skins (looks), features and desktop widgets. Browse by category, open an add-on,
// Get or Buy it, then Apply (skins) or Install (the rest).
//
// Paying works the way the website's checkout does (no card processor): the gateway lists its payment methods
// (mobile money, bank transfer), the user sends the amount shown, then submits the payment reference. The add-on
// shows as Pending until the payment is confirmed, then it is theirs. docs/STORE.md has the whole contract.
//
// Everything the Store knows comes through one backend object, so the view never changes when the backend does:
//   StoreBackend = {
//     sample,                                   // true: the local stand-in; nothing is charged
//     catalog()                -> Promise<Catalog>                      (store-catalog.js has the shape)
//     entitlements()           -> Promise<{ [id]: { owned, installed, pending } }>
//     methods()                -> Promise<[Method]>                     the gateway's /v1/billing/methods list
//     purchase(id, pay)        -> Promise<{ status: "owned"|"pending" } | { error }>
//                                 pay = { method, reference, note } for a paid add-on, null for a free one
//     install(id) / uninstall(id) -> Promise<{ ok: true } | { error }>
//   }
// ArgusStore.use(backend) swaps it. In the app the gateway backend is used when Argus Cloud answers; the sample
// one keeps entitlements in localStorage and confirms a payment a few seconds after the reference is submitted.
const ArgusStore = (() => {
  const ic = (n, c = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(n, c) : "");
  const KEY = "argus.store.ent";

  const readLocal = () => { try { return JSON.parse(localStorage.getItem(KEY) || "{}") || {}; } catch (e) { return {}; } };
  const saveLocal = ent => { try { localStorage.setItem(KEY, JSON.stringify(ent)); } catch (e) {} };
  const SAMPLE_METHODS = [
    { id: "mtn", name: "MTN MoMo", details: [{ label: "Send to", value: "Shown once the Store is connected" }], ref_label: "Transaction ID", hint: "Use the transaction ID from the confirmation SMS." },
    { id: "airtel", name: "Airtel Money", details: [{ label: "Send to", value: "Shown once the Store is connected" }], ref_label: "Transaction ID", hint: "Use the transaction ID from the confirmation SMS." },
    { id: "bank", name: "Bank transfer", details: [{ label: "Account", value: "Shown once the Store is connected" }], ref_label: "Transfer reference" },
  ];
  const sampleBackend = {
    sample: true,
    async catalog() { return window.ArgusStoreCatalog || { categories: [], items: [] }; },
    async entitlements() {
      const ent = readLocal(), now = Date.now(); let changed = false;
      for (const [id, e] of Object.entries(ent)) if (e.pending && e.confirmAt && now >= e.confirmAt) { ent[id] = { owned: true, installed: false }; changed = true; }
      if (changed) saveLocal(ent);
      for (const it of (await this.catalog()).items) if (it.included) ent[it.id] = { owned: true, installed: true };
      return ent;
    },
    async methods() { return SAMPLE_METHODS; },
    async purchase(id, pay) {
      await new Promise(r => setTimeout(r, 500));
      const ent = readLocal();
      if (!pay) { ent[id] = { owned: true, installed: false }; saveLocal(ent); return { status: "owned" }; }
      if (!pay.reference) return { error: "Enter the payment reference." };
      ent[id] = { pending: true, confirmAt: Date.now() + 4000, method: pay.method }; saveLocal(ent);
      return { status: "pending" };
    },
    async install(id) { const ent = readLocal(); if (!(ent[id] || {}).owned) return { error: "Get it first." }; ent[id].installed = true; saveLocal(ent); return { ok: true }; },
    async uninstall(id) { const ent = readLocal(); if (ent[id]) ent[id].installed = false; saveLocal(ent); return { ok: true }; },
  };

  // The gateway backend: every call goes through the app (App.StoreAPI, store_app.go), which adds the signed-in
  // account's token and allows only the Store's own paths. /v1/billing/methods is live today; the /v1/store/*
  // endpoints are the ones docs/STORE.md asks the gateway for. Until they answer, the catalog comes from the sample.
  async function gw(method, path, body) {
    const api = window.go && go.main && go.main.App;
    if (!api || !api.StoreAPI) return { status: 0, error: "offline" };
    const r = await api.StoreAPI(method, path, body ? JSON.stringify(body) : "");
    let data = null; try { data = r.body ? JSON.parse(r.body) : null; } catch (e) {}
    const err = r.error || (r.status >= 400 ? ((data && (data.error && (data.error.message || data.error))) || "Error " + r.status) : "");
    return { status: r.status, data: data || {}, error: typeof err === "string" ? err : "Something went wrong" };
  }
  const gatewayBackend = {
    sample: false,
    async catalog() { const r = await gw("GET", "/v1/store/catalog"); return r.error ? sampleBackend.catalog() : r.data; },
    async entitlements() {
      const r = await gw("GET", "/v1/store/entitlements"), ent = r.error ? {} : (r.data.items || {});
      for (const it of (await this.catalog()).items) if (it.included) ent[it.id] = { owned: true, installed: true };
      return ent;
    },
    async methods() { const r = await gw("GET", "/v1/billing/methods"); if (r.error) throw new Error(r.status === 401 ? "Sign in to your Argus account to buy add-ons." : r.error); return r.data.methods || []; },
    async purchase(id, pay) {
      const r = await gw("POST", "/v1/store/pay", Object.assign({ item: id }, pay || {}));
      return r.error ? { error: r.status === 401 ? "Sign in to your Argus account to buy add-ons." : r.error } : { status: r.data.status || "pending" };
    },
    async install(id) { const r = await gw("POST", "/v1/store/install", { item: id }); return r.error ? { error: r.error } : { ok: true }; },
    async uninstall(id) { const r = await gw("POST", "/v1/store/uninstall", { item: id }); return r.error ? { error: r.error } : { ok: true }; },
  };
  // The gateway is used once its Store catalog answers; until then everything stays on the sample, payments included,
  // so nobody pays for an add-on the gateway can't unlock.
  let backend = sampleBackend, probed = false;
  async function pick() {
    if (probed) return; probed = true;
    const r = await gw("GET", "/v1/store/catalog");
    if (!r.error && r.data && Array.isArray(r.data.items)) backend = gatewayBackend;
  }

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
    await pick();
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
      side.innerHTML = cats.map(c => `<button type="button" role="tab" data-c="${c.id}" class="${state.cat === c.id ? "on" : ""}" aria-selected="${state.cat === c.id}">${ic(c.icon)}<span>${esc(c.name)}</span>${c.id === "owned" ? `<em>${cat.items.filter(i => (ent[i.id] || {}).owned || (ent[i.id] || {}).pending).length}</em>` : ""}</button>`).join("");
      side.querySelectorAll("button").forEach(b => b.onclick = () => { state.cat = b.dataset.c; state.open = ""; paint(); });
    }
    function status(it) {
      const e = ent[it.id] || {};
      if (e.pending) return "Pending";
      if (it.kind === "skin") return lookOn(it) ? "In use" : e.owned ? (it.included ? "Included" : "Owned") : price(it, cat.currency);
      return e.installed ? "Installed" : e.owned ? "Owned" : price(it, cat.currency);
    }
    function list() {
      let items = cat.items;
      if (state.cat === "owned") items = items.filter(i => (ent[i.id] || {}).owned || (ent[i.id] || {}).pending);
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

      if (e.pending) {
        const p = h("p", "st-pend"); p.innerHTML = `${ic("clock")}<span>Payment sent. ${esc(it.name)} unlocks once it's confirmed.</span>`;
        main.querySelector(".st-dhead").after(p);
        btn("Pending", "ghost sm", async () => {}, "clock").disabled = true;
        if (it.kind === "skin" && !(preview && preview.item && preview.item.id === it.id)) btn("Preview", "line sm", async () => { startPreview(it); paint(); }, "eye");
        else if (it.kind === "skin") btn("Stop preview", "line sm", async () => { endPreview(false); paint(); });
        pollPending();
      } else if (it.kind === "skin") {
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
    // A free add-on is claimed at once. A paid one opens checkout: pick a payment method, send the amount, submit
    // the reference. The add-on is Pending until the payment is confirmed.
    async function buy(it, b, after) {
      let pay = null;
      if (it.price) { pay = await checkout(it); if (!pay) return; }
      else b.innerHTML = ic("loader", "i sm spin") + "Getting";
      const r = await backend.purchase(it.id, pay);
      if (r && r.error) { toast(r.error, "error"); paint(); return; }
      ent = await backend.entitlements();
      if (r.status === "pending") { toast("Payment sent. We'll unlock " + it.name + " once it's confirmed."); paint(); return; }
      await after();
    }
    let pollT = 0;
    function pollPending() {
      clearTimeout(pollT);
      pollT = setTimeout(async () => {
        if (!root.isConnected) return;
        const before = Object.keys(ent).filter(k => ent[k].pending);
        ent = await backend.entitlements();
        const done = before.filter(k => !(ent[k] || {}).pending && (ent[k] || {}).owned);
        done.forEach(k => { const i = cat.items.find(x => x.id === k); if (i) toast(i.name + " is yours"); });
        if (done.length) paint(); else if (before.length) pollPending();
      }, backend.sample ? 2500 : 30000);
    }
    function checkout(it) {
      return new Promise(res => {
        const sh = h("div", "st-sheet");
        sh.innerHTML = `<div class="st-dialog st-co" role="dialog" aria-modal="true" aria-label="Buy ${esc(it.name)}">
          <div class="st-cohd"><span class="st-dart" style="${art(it)}"></span><div><h3>Buy ${esc(it.name)}</h3><p>${esc(price(it, cat.currency))}, one time</p></div>
            <button type="button" class="btn ghost icon sm st-x" aria-label="Close">${ic("x")}</button></div>
          <div class="st-cobody"><p class="st-load">${ic("loader", "i sm spin")}Loading payment methods…</p></div></div>`;
        const body = sh.querySelector(".st-cobody");
        const done = v => { sh.remove(); document.removeEventListener("keydown", key, true); res(v); };
        const key = ev => { if (ev.key === "Escape") { ev.stopPropagation(); done(null); } };
        sh.onclick = ev => { if (ev.target === sh) done(null); };
        sh.querySelector(".st-x").onclick = () => done(null);
        document.addEventListener("keydown", key, true);
        root.append(sh);

        const amount = m => (it.amounts && m.currency && it.amounts[m.currency]) || price(it, cat.currency);
        const copy = v => `<button type="button" class="btn ghost xs st-copy" data-v="${esc(v)}" title="Copy">${ic("copy")}Copy</button>`;
        function step1(methods) {
          body.innerHTML = `<p class="st-step">Step 1 of 2 · Choose how to pay</p>
            ${backend.sample ? `<p class="st-cnote">${ic("info")}Sample store: nothing is charged.</p>` : ""}
            <div class="st-tiles">${methods.map(m => `<button type="button" class="st-tile" data-m="${esc(m.id)}"><span class="st-mlogo">${esc((m.name || m.id).replace(/[^A-Za-z]/g, "").slice(0, 2).toUpperCase())}</span><b>${esc(m.name || m.id)}</b><span>${esc(amount(m))}</span></button>`).join("")}</div>`;
          body.querySelectorAll(".st-tile").forEach(t => t.onclick = () => step2(methods.find(m => m.id === t.dataset.m), methods));
          const f = body.querySelector(".st-tile"); if (f) f.focus();
        }
        function step2(m, methods) {
          const refLabel = m.ref_label || "Payment reference";
          body.innerHTML = `<p class="st-step">Step 2 of 2 · Pay with ${esc(m.name || m.id)}</p>
            <div class="st-send"><div><span>Send exactly</span><b>${esc(amount(m))}</b></div>${copy(amount(m))}</div>
            ${(m.details || []).map(d => `<div class="st-det"><div><span>${esc(d.label)}</span><b>${esc(d.value)}</b></div>${copy(d.value)}</div>`).join("")}
            ${m.hint ? `<p class="st-hint">${esc(m.hint)}</p>` : ""}
            <form class="st-form" novalidate>
              <label>${esc(refLabel)}<input class="field" name="ref" autocomplete="off" spellcheck="false" required></label>
              <label>Note (optional)<input class="field" name="note" autocomplete="off"></label>
              <p class="st-err" role="alert" hidden></p>
              <div class="st-dacts"><button type="button" class="btn line sm st-bk">Back</button><button type="submit" class="btn accent sm">I've paid · Submit reference</button></div>
            </form>`;
          body.querySelectorAll(".st-copy").forEach(c => c.onclick = () => { try { navigator.clipboard.writeText(c.dataset.v); toast("Copied"); } catch (e) {} });
          body.querySelector(".st-bk").onclick = () => step1(methods);
          const form = body.querySelector("form"), ref = form.elements.ref, err = form.querySelector(".st-err");
          ref.focus();
          form.onsubmit = ev => {
            ev.preventDefault();
            const r = ref.value.trim();
            if (!r) { err.textContent = "Enter your " + refLabel.toLowerCase() + "."; err.hidden = false; ref.focus(); return; }
            done({ method: m.id, reference: r, note: form.elements.note.value.trim() || undefined });
          };
        }
        backend.methods().then(ms => {
          if (!sh.isConnected) return;
          if (!ms.length) { body.innerHTML = `<p class="st-hint">No payment methods are available right now.</p>`; return; }
          step1(ms);
        }, e => { if (sh.isConnected) body.innerHTML = `<p class="st-err">${esc((e && e.message) || e)}</p>`; });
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
  return { use(b) { backend = b || sampleBackend; probed = true; }, get backend() { return backend; }, endPreview };
})();
window.ArgusStore = ArgusStore;
