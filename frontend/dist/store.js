// Extensions (store.js + store.css, Dec 2026): the Store. The optional features (Bots, Music, Video, Learn, Post Kit,
// Phone Link, Archive, CSV report) are apps the user adds here; none is added on a fresh install (Unreleased). An app
// that isn't added leaves every list (ArgusViews.LIST, the launcher, Ctrl+K, the composer picker), and opening it by
// any path (open_view, a shortcut, an old workspace) lands on its page here with an Add button. Removing only hides
// it: its data stays on disk and adding it back is instant. Doctor and Design stay built in: Doctor is how a setup or
// a model gets fixed, and Design is where the agent shows anything visual it makes.
// Wallpapers live here too: set one and it replaces the Look's Earth on the desktop and behind the window, per user
// ("argus.wall.<user>"); "Follow my Look" puts the Look's own picture back.
// The apps added are saved per user on the Go side (StoreApps / SetStoreApps, storeapps_app.go), which keeps
// background work and agent tools off for an app that isn't added. On the first start after an update the apps
// with data on this computer stay added, less any removed from the earlier Extensions page ("argus.ext.<user>").
// An app's own scripts and stylesheets load only once it is added: index.html holds a placeholder for each file
// (<meta name="argus-app-css|js" data-app="<ids>">, in cascade and dependency order) and use(id) swaps them for
// the real <link> and <script> tags. Added apps load just after the window has drawn; opening one loads it first.
const ArgusStore = (() => {
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  const E = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const svg = (n, c = "i") => (window.Lucide && Lucide.svg && Lucide.has(n) ? Lucide.svg(n, c) : (window.Lucide && Lucide.svg ? Lucide.svg("layers", c) : ""));
  const NAME = () => (window.BrandName && BrandName.NAME) || "Argus";
  const go = (v, a) => { if (typeof show === "function") show(v, a); };

  // ---------------------------------------------------------------- the catalogue
  // tint: the icon tile's two colours. view: the page the app opens (run: what Open does for an app with no page of
// its own). points: what it does, in three lines.
  const EXT = [
    { id: "bots", view: "bots", name: "Bots", by: "Argus", cat: "work", icon: "bot", tint: ["#5B7CFF", "#9A6BFF"],
      tag: "Your own AI team", desc: "Build a team of bots with their own souls, skills and chats. Give them jobs, let them report to each other, and talk to any of them directly.",
      points: ["Custom personalities and skills", "Teams with leads and reports", "A dedicated chat for every bot"] },
    { id: "music", view: "music", name: "Music", by: "Argus", cat: "media", icon: "music", tint: ["#FF4D6D", "#C9184A"],
      tag: "Your library, mixes and lyrics", desc: "Your music folders and downloads in one player: queues, playlists, daily mixes, karaoke lyrics, an equaliser and an Argus DJ that keeps it going.",
      points: ["Playlists, smart lists and daily mixes", "Synced lyrics and karaoke", "Equaliser, fades and a sleep timer"] },
    { id: "video", view: "video", name: "Video", by: "Argus", cat: "media", icon: "film", tint: ["#FF9F1C", "#F3722C"],
      tag: "Films, series and subtitles", desc: "Watch your videos and series with subtitles, pick up where you stopped, and let Argus find and fetch what you ask for.",
      points: ["Series grouped by season", "Subtitles and resume", "Find and download by asking"] },
    { id: "learn", view: "learn", name: "Learn", by: "Argus", cat: "learn", icon: "graduation-cap", tint: ["#2EC4B6", "#0F9D8A"],
      tag: "Flashcards that stick", desc: "Spaced-repetition flashcards with Argus as your tutor: it writes the cards, explains the ones you miss and gives you memory hooks.",
      points: ["Decks, study sessions and stats", "Cards written from your notes", "Explanations when you miss"] },
    { id: "postkit", view: "postkit", name: "Post Kit", by: "Argus", cat: "create", icon: "send", tint: ["#7B61FF", "#3A86FF"],
      tag: "Captions, hashtags and crops", desc: "Give it a photo or an idea and get a full kit for every platform: one hook, hashtags, alt text, a caption per platform and every crop.",
      points: ["A caption per platform, within its limit", "Crops for 1:1, 4:5, 9:16 and 16:9", "Copy-out only, nothing is posted"] },
    { id: "phone", view: "phone", name: "Phone Link", by: "Argus", cat: "connect", icon: "smartphone", tint: ["#3A86FF", "#00B4D8"],
      tag: "Argus on your Android", desc: "Pair Argus for Android with this computer by QR code. Your phone and your desktop share one Argus.",
      points: ["Pair in seconds by QR code", "See which phones are online", "Unpair any time"] },
    { id: "archive", view: "archive", name: "Archive", by: "Argus", cat: "tools", icon: "archive", tint: ["#8D99AE", "#5C677D"],
      tag: "Your chats from before one mind", desc: "Read-only access to your older chats. Their words stay searchable, so Argus can still find what was said.",
      points: ["Read-only and searchable", "Nothing is lost", "Out of the way until you need it"] },
    { id: "csv", run: () => use("csv").then(() => window.CSVKit && CSVKit.pick()), name: "CSV Report", by: "Argus", cat: "work", icon: "chart-column", tint: ["#22C55E", "#0E9F6E"],
      tag: "A spreadsheet becomes a report", desc: "Open or drop a CSV and get a cleaned table, a group summary, a chart and a Markdown or PDF report, all worked out on this computer.",
      points: ["Cleans headers, blanks and number formats", "Group summary and a chart", "Export to Markdown or PDF"] },
  ];
  const CATS = [
    { id: "discover", name: "Discover", icon: "sparkles" },
    { id: "installed", name: "Installed", icon: "check" },
    { id: "create", name: "Create", icon: "pen-tool" },
    { id: "media", name: "Music & Video", icon: "play" },
    { id: "learn", name: "Learn", icon: "book-open" },
    { id: "work", name: "Work", icon: "briefcase" },
    { id: "connect", name: "Connect", icon: "link" },
    { id: "tools", name: "Tools", icon: "wrench" },
    { id: "wallpapers", name: "Wallpapers", icon: "image" },
  ];
  // light: a bright picture, which the desktop veils for dark text in light theme and darkens in dark theme.
  const WALLS = [
    { id: "obsidian", name: "Obsidian Dunes", by: "Argus Originals", img: "wallpapers/obsidian.jpg" },
    { id: "glass", name: "Glass Ribbons", by: "Argus Originals", img: "wallpapers/glass.jpg" },
    { id: "nebula", name: "Deep Field", by: "Argus Originals", img: "wallpapers/nebula.jpg" },
    { id: "ridge", name: "Aurora Ridge", by: "Argus Originals", img: "wallpapers/ridge.jpg" },
    { id: "coast", name: "Night Coast", by: "Argus Originals", img: "wallpapers/coast.jpg" },
    { id: "dune-dawn", name: "Horizon", by: "Argus Originals", img: "wallpapers/dune-dawn.jpg", light: true },
  ];
  const card = img => img.replace("wallpapers/", "wallpapers/card/");
  const thumb = img => img.replace("wallpapers/", "wallpapers/thumb/");
  const findExt = id => EXT.find(x => x.id === id || (x.view && x.view === id));

  // ---------------------------------------------------------------- per-user state
  let user = "";
  const key = k => "argus." + k + (user ? "." + user : "");
  const read = k => { try { return JSON.parse(localStorage.getItem(key(k)) || "null"); } catch (e) { return null; } };
  const write = (k, v) => { try { localStorage.setItem(key(k), JSON.stringify(v)); } catch (e) {} };
  let on = new Set(), wall = "", ready = false, readyFns = [];
  const installed = id => on.has((findExt(id) || {}).id);
  const whenReady = () => ready ? Promise.resolve() : new Promise(r => readyFns.push(r));
  // The apps added come from the Go side; with no Go side (a page opened on its own) nothing is added.
  async function load() {
    wall = read("wall") || "";
    const A = API();
    if (!A.StoreApps) { on = new Set(); return; }
    let s = null;
    try { s = await A.StoreApps(); } catch (e) {}
    if (!s) return;
    let ids = Array.isArray(s.on) ? s.on : [];
    if (!s.known) { // first start with the Store: keep what is in use, less what the earlier page removed
      const old = read("ext");
      if (old && typeof old === "object") ids = ids.filter(id => old[id] !== false);
      try { ids = (await A.SetStoreApps(ids)) || ids; } catch (e) {}
      try { localStorage.removeItem(key("ext")); } catch (e) {}
    }
    on = new Set(ids.filter(id => findExt(id)));
  }
  function save() { const A = API(); if (A.SetStoreApps) try { A.SetStoreApps(EXT.filter(x => on.has(x.id)).map(x => x.id)); } catch (e) {} }

  // ---------------------------------------------------------------- loading an app's files
  // The placeholders left for an app are the files it still needs; none left means it is loaded (a test page can
  // put the files in itself).
  const pending = id => [...document.querySelectorAll('meta[name^="argus-app-"]')].filter(m => (m.dataset.app || "").split(" ").includes(id));
  const loading = new Map(), done = new Set(); // app id -> Promise while its files load; ids whose files have run
  const loaded = id => done.has(id) || (!loading.has(id) && !pending(id).length);
  function inject(m) {
    return new Promise((res, rej) => {
      let el;
      if (m.name === "argus-app-css") { el = document.createElement("link"); el.rel = "stylesheet"; el.href = m.dataset.href; }
      else { el = document.createElement("script"); el.src = m.dataset.src; el.async = false; }
      el.onload = () => res(); el.onerror = () => rej(new Error((m.dataset.href || m.dataset.src) + " didn't load"));
      m.replaceWith(el); // in the placeholder's place, so the cascade is the one index.html describes
    });
  }
  // use(id) loads an app's stylesheets, then its scripts one after another. It resolves once they have run.
  function use(id) {
    const x = findExt(id); if (!x) return Promise.resolve(false);
    if (loaded(x.id)) return Promise.resolve(true);
    if (loading.has(x.id)) return loading.get(x.id);
    const p = (async () => {
      const metas = pending(x.id);
      // Stylesheets first, so the app never draws unstyled (a sheet that never answers holds it 3 s at most).
      await Promise.race([Promise.all(metas.filter(m => m.name === "argus-app-css").map(inject)), new Promise(r => setTimeout(r, 3000))]);
      for (const m of metas.filter(m => m.name === "argus-app-js")) {
        if (!m.isConnected) { await (scripts.get(m.dataset.src) || Promise.resolve()); continue; } // shared, another app loads it
        const done = inject(m); scripts.set(m.dataset.src, done); await done;
      }
      done.add(x.id); loading.delete(x.id);
      syncLists();
      return true;
    })();
    loading.set(x.id, p);
    p.catch(() => loading.delete(x.id));
    return p;
  }
  const scripts = new Map(); // script file -> Promise, for files two apps share (Music and Video)
  // The apps added load once the window has drawn, one at a time, so start-up never waits on them.
  function warm() {
    const run = async () => { for (const x of EXT) if (installed(x.id) && !loaded(x.id)) try { await use(x.id); } catch (e) {} };
    const later = () => setTimeout(() => (window.requestIdleCallback ? requestIdleCallback(run, { timeout: 2000 }) : run()), 300);
    if (document.readyState === "complete") later(); else window.addEventListener("load", later, { once: true });
  }

  // ---------------------------------------------------------------- lists: a removed extension leaves them
  // ArgusViews.LIST is the one list every surface reads (launcher, rail +, Ctrl+K, composer picker). Removed rows are
  // parked here and put back, in their old place, when the extension is added again.
  const parked = new Map(); // view id -> { row, at }
  function syncLists() {
    const L = window.ArgusViews && ArgusViews.LIST; if (!L) return;
    // An app's script adds its own row when it loads: that row takes the place of the one held for it below.
    for (let i = 0, at = new Map(); i < L.length; i++) {
      if (!at.has(L[i].id)) { at.set(L[i].id, i); continue; }
      L[at.get(L[i].id)] = L[i]; L.splice(i--, 1);
    }
    EXT.filter(x => x.view).forEach(x => {
      const i = L.findIndex(v => v.id === x.view);
      if (!installed(x.id) && i >= 0) { parked.set(x.view, { row: L[i], at: i }); L.splice(i, 1); }
      else if (installed(x.id) && i < 0 && parked.has(x.view)) { const p = parked.get(x.view); L.splice(Math.min(p.at, L.length), 0, p.row); parked.delete(x.view); }
      else if (installed(x.id) && i < 0) L.push({ id: x.view, name: x.name, icon: x.icon, desc: x.tag, open: () => show(x.view) }); // added, not loaded yet
    });
    const r = document.documentElement;
    EXT.forEach(x => r.classList.toggle("ext-off-" + x.id, !installed(x.id)));
    window.dispatchEvent(new CustomEvent("argus-ext"));
  }
  function setInstalled(id, yes) {
    const x = findExt(id); if (!x) return;
    if (yes) on.add(x.id); else on.delete(x.id);
    save();
    if (yes) use(x.id).catch(() => {});
    if (!yes && x.view) { // its window goes too, and it leaves the Argus window if it was on screen there
      if (window.ArgusViews && ArgusViews.close) try { ArgusViews.close(x.view); } catch (e) {}
    }
    syncLists();
  }

  // Opening a removed extension by any path shows its page here instead (both #view and app windows draw through
  // mountView, app.js; appwin.js calls it by name).
  function guard() {
    if (typeof mountView !== "function" || mountView.extWrapped) return;
    const orig = mountView;
    const wrapped = function (v, el, arg) {
      const x = EXT.find(e => e.view === v);
      if (!x) return orig.apply(this, arguments);
      const self = this, args = arguments;
      const waiting = () => el.isConnected && el.querySelector(":scope > .xs-wait");
      const draw = () => {
        if (!installed(x.id)) return render(el, { detail: x.id });
        if (loaded(x.id)) return orig.apply(self, args);
        // Added but its files aren't in yet: a quiet wait while they load, then the app.
        el.innerHTML = `<div class="xs-wait" role="status" aria-label="Opening ${E(x.name)}"><span class="xs-spin"></span></div>`;
        return use(x.id).then(() => { if (waiting()) { el.innerHTML = ""; return orig.apply(self, args); } },
          () => { if (waiting()) el.innerHTML = `<div class="xs-wait" role="alert">${E(x.name)} couldn't load. Close it and open it again.</div>`; });
      };
      if (ready) return draw();
      // Before the apps added are known (the first moments after start): a quiet wait, then the app or its page.
      el.innerHTML = `<div class="xs-wait" role="status" aria-label="Loading"><span class="xs-spin"></span></div>`;
      return whenReady().then(() => { if (waiting()) { el.innerHTML = ""; return draw(); } });
    };
    wrapped.extWrapped = true;
    window.mountView = wrapped;
  }

  // ---------------------------------------------------------------- wallpaper
  function paintWall() {
    const r = document.documentElement.style, w = WALLS.find(x => x.id === wall);
    const root = document.documentElement;
    root.classList.toggle("wall-custom", !!w);
    root.classList.toggle("wall-light", !!(w && w.light));
    if (!w) { r.removeProperty("--earth"); r.removeProperty("--wall-img"); if (window.ArgusOS) ArgusOS.paint(); return; }
    r.setProperty("--earth", `url(${w.img})`);
    r.setProperty("--wall-img", `url(${w.img})`);
    r.setProperty("--os-wall", `url(${w.img})`);
    r.setProperty("--os-wall-soft", `url(${thumb(w.img)})`);
  }
  function setWall(id) {
    wall = WALLS.some(x => x.id === id) ? id : "";
    write("wall", wall);
    const root = document.documentElement; root.classList.add("themefade");
    paintWall();
    setTimeout(() => root.classList.remove("themefade"), 320);
  }
  // os.js repaints the Look's picture on a Look or theme change; the chosen wallpaper goes back on after it.
  window.addEventListener("arguslook", () => setTimeout(paintWall, 0));
  new MutationObserver(() => setTimeout(paintWall, 0)).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  // ---------------------------------------------------------------- the view
  let state = { cat: "discover", q: "", detail: "" };
  let host = null;
  function render(el, arg) {
    if (arg && typeof arg === "object") state = { ...state, ...arg };
    else if (typeof arg === "string" && arg) {
      if (CATS.some(c => c.id === arg)) state = { ...state, cat: arg, detail: "" };
      else if (findExt(arg)) state = { ...state, detail: findExt(arg).id };
    }
    host = el;
    el.innerHTML = "";
    const root = h("div", "xs");
    root.innerHTML = `
      <aside class="xs-side">
        <div class="xs-brand"><span class="xs-logo">${svg("blocks", "i")}</span><div><b>Extensions</b><small>Make ${E(NAME())} yours</small></div></div>
        <label class="xs-search">${svg("search", "i sm")}<input type="search" placeholder="Search extensions" aria-label="Search extensions" value="${E(state.q)}"></label>
        <nav class="xs-nav" aria-label="Categories">${CATS.map(c => `<button type="button" data-cat="${c.id}" class="${!state.q && state.cat === c.id && !state.detail ? "on" : ""}">${svg(c.icon, "i sm")}<span>${c.name}</span>${c.id === "installed" ? `<em>${EXT.filter(x => installed(x.id)).length}</em>` : ""}</button>`).join("")}</nav>
        <div class="xs-foot">${svg("shield-check", "i sm")}<span>Removing an app only hides it. Its data stays, and adding it back is instant.</span></div>
      </aside>
      <main class="xs-main" tabindex="-1"></main>`;
    el.append(root);
    const main = root.querySelector(".xs-main"), q = root.querySelector(".xs-search input");
    root.querySelectorAll("[data-cat]").forEach(b => b.onclick = () => { state = { ...state, cat: b.dataset.cat, q: "", detail: "" }; render(el); });
    let t = 0;
    q.oninput = () => { clearTimeout(t); t = setTimeout(() => { state.q = q.value.trim(); state.detail = ""; paintMain(main); root.querySelectorAll("[data-cat]").forEach(b => b.classList.toggle("on", !state.q && b.dataset.cat === state.cat)); }, 90); };
    paintMain(main);
    return root;
  }

  function paintMain(main) {
    main.innerHTML = "";
    main.scrollTop = 0;
    if (state.detail) { main.append(detail(findExt(state.detail))); return; }
    if (state.q) {
      const s = state.q.toLowerCase();
      const hits = EXT.filter(x => (x.name + " " + x.tag + " " + x.desc).toLowerCase().includes(s));
      const walls = WALLS.filter(w => (w.name + " wallpaper background").toLowerCase().includes(s));
      main.append(head(`Results for “${E(state.q)}”`, hits.length + walls.length ? "" : "Nothing matches. Try another word."));
      if (hits.length) main.append(grid(hits));
      if (walls.length) main.append(head("Wallpapers"), wallGrid(walls));
      return;
    }
    const c = state.cat;
    if (c === "discover") {
      main.append(hero());
      main.append(head("Essentials", "The big features, one tap away."), grid(EXT.filter(x => ["bots", "music", "video", "learn"].includes(x.id)), "big"));
      main.append(head("Wallpapers", "Originals made for the desktop.", "wallpapers"), wallGrid(WALLS.slice(0, 4)));
      main.append(head("Everything else"), grid(EXT.filter(x => !["bots", "music", "video", "learn"].includes(x.id))));
      return;
    }
    if (c === "wallpapers") {
      main.append(head("Wallpapers", "Set one and it becomes your desktop and the picture behind every window."), wallGrid(WALLS, true));
      return;
    }
    const list = c === "installed" ? EXT.filter(x => installed(x.id)) : EXT.filter(x => x.cat === c);
    const name = (CATS.find(x => x.id === c) || {}).name || "";
    main.append(head(name, c === "installed" ? (list.length ? "Everything you've added. Remove any you don't use." : "Nothing added yet.") : ""));
    if (list.length) main.append(grid(list));
  }

  function head(title, sub, more) {
    const d = h("div", "xs-head", `<div><h2>${title}</h2>${sub ? `<p>${sub}</p>` : ""}</div>${more ? `<button type="button" class="xs-link">See all${svg("chevron-right", "i sm")}</button>` : ""}`);
    if (more) d.querySelector(".xs-link").onclick = () => { state = { ...state, cat: more, detail: "" }; render(host); };
    return d;
  }

  function hero() {
    const w = WALLS.find(x => x.id === "glass");
    const d = h("section", "xs-hero");
    d.style.setProperty("--hero", `url(${w.img})`);
    d.innerHTML = `<div class="xs-hero-in">
        <span class="xs-kicker">${svg("sparkles", "i sm")}New in ${E(NAME())}</span>
        <h1>Everything extra,<br>in one place.</h1>
        <p>Bots, Music, Video, Learn and more live here. Add only what you use, so the rest never loads, and give your desktop a new look.</p>
        <div class="xs-hero-cta"><button type="button" class="xs-btn pri" data-go="wallpapers">${svg("image", "i sm")}Browse wallpapers</button><button type="button" class="xs-btn glass" data-go="installed">Manage installed</button></div>
      </div>`;
    d.querySelectorAll("[data-go]").forEach(b => b.onclick = () => { state = { ...state, cat: b.dataset.go, detail: "" }; render(host); });
    return d;
  }

  const tile = (x, cls = "") => `<span class="xs-tile ${cls}" style="--t1:${x.tint[0]};--t2:${x.tint[1]}">${svg(x.icon, "i")}</span>`;

  function actionBtn(x, big) {
    const b = h("button", "xs-btn " + (installed(x.id) && !big ? "soft" : "pri") + (big ? " lg" : ""));
    b.type = "button";
    b.innerHTML = installed(x.id) ? `Open` : `${svg("plus", "i sm")}Add`;
    b.onclick = e => {
      e.stopPropagation();
      if (installed(x.id)) { if (x.view) go(x.view); else if (x.run) x.run(); return; }
      b.classList.add("busy"); b.innerHTML = `<span class="xs-spin"></span>`;
      setTimeout(() => { setInstalled(x.id, true); toastIt(x.name + " added"); render(host); }, 420);
    };
    return b;
  }

  function grid(list, size = "") {
    const g = h("div", "xs-grid " + size);
    list.forEach((x, i) => {
      const c = h("article", "xs-card");
      c.style.setProperty("--i", i);
      c.tabIndex = 0;
      c.innerHTML = `${tile(x)}<div class="xs-meta"><b>${E(x.name)}</b><span>${E(x.tag)}</span><small>${E((CATS.find(k => k.id === x.cat) || {}).name || "")}${installed(x.id) ? `<i class="xs-ok">${svg("check", "i xs")}Installed</i>` : ""}</small></div>`;
      c.append(actionBtn(x));
      c.onclick = () => { state = { ...state, detail: x.id }; paintMain(host.querySelector(".xs-main")); };
      c.onkeydown = e => { if (e.key === "Enter") c.onclick(); };
      g.append(c);
    });
    return g;
  }

  function detail(x) {
    const d = h("section", "xs-detail");
    d.style.setProperty("--t1", x.tint[0]); d.style.setProperty("--t2", x.tint[1]);
    d.innerHTML = `
      <button type="button" class="xs-back">${svg("chevron-left", "i sm")}Back</button>
      <div class="xs-dhero">
        ${tile(x, "xl")}
        <div class="xs-dtitle"><h1>${E(x.name)}</h1><p>${E(x.tag)}</p><small>${E(x.by)} · ${E((CATS.find(k => k.id === x.cat) || {}).name || "")} · Free</small></div>
        <div class="xs-dact"></div>
      </div>
      <div class="xs-dbody">
        <p class="xs-lead">${E(x.desc)}</p>
        <ul class="xs-points">${x.points.map(p => `<li><span class="xs-pt">${svg("check", "i xs")}</span><span>${E(p)}</span></li>`).join("")}</ul>
        <dl class="xs-facts"><div><dt>Made by</dt><dd>${E(x.by)}</dd></div><div><dt>Runs</dt><dd>On this computer</dd></div><div><dt>Price</dt><dd>Free</dd></div><div><dt>Status</dt><dd>${installed(x.id) ? "Installed" : "Not added"}</dd></div></dl>
      </div>`;
    d.querySelector(".xs-back").onclick = () => { state = { ...state, detail: "" }; paintMain(host.querySelector(".xs-main")); };
    const act = d.querySelector(".xs-dact");
    act.append(actionBtn(x, true));
    if (installed(x.id)) {
      const rm = h("button", "xs-btn ghost lg"); rm.type = "button"; rm.textContent = "Remove";
      rm.onclick = () => { setInstalled(x.id, false); toastIt(x.name + " removed. Add it back any time."); render(host); };
      act.append(rm);
    }
    const more = EXT.filter(e => e.id !== x.id && e.cat === x.cat).concat(EXT.filter(e => e.id !== x.id && e.cat !== x.cat)).slice(0, 3);
    d.append(head("More extensions"), grid(more));
    return d;
  }

  function wallGrid(list, withDefault) {
    const g = h("div", "xs-walls");
    if (withDefault) {
      const l = window.ArgusLooks && ArgusLooks.current ? ArgusLooks.current() : null;
      const img = (l && l.img ? l.img : "looks/img/earth-graphite.jpg").replace("looks/img/", "looks/img/thumb/");
      const c = h("button", "xs-wall" + (!wall ? " on" : ""));
      c.type = "button";
      c.innerHTML = `<span class="xs-wimg follow" style="background-image:url(${img})"><span class="xs-wbadge">${svg("layers", "i sm")}</span></span><span class="xs-wname"><b>Follow my Look</b><small>${E(l && l.name || "Classic")}</small></span>${!wall ? `<span class="xs-won">${svg("check", "i xs")}</span>` : ""}`;
      c.onclick = () => { setWall(""); render(host); };
      g.append(c);
    }
    list.forEach((w, i) => {
      const c = h("button", "xs-wall" + (wall === w.id ? " on" : ""));
      c.type = "button"; c.style.setProperty("--i", i);
      c.innerHTML = `<span class="xs-wimg"><img src="${card(w.img)}" alt="" loading="lazy" decoding="async"></span><span class="xs-wname"><b>${E(w.name)}</b><small>${E(w.by)}</small></span>${wall === w.id ? `<span class="xs-won">${svg("check", "i xs")}</span>` : `<span class="xs-wset">Set</span>`}`;
      c.onclick = () => { setWall(w.id); toastIt(w.name + " is your wallpaper"); render(host); };
      g.append(c);
    });
    return g;
  }

  function toastIt(t) { if (typeof toast === "function") try { toast(t); return; } catch (e) {} }

  // ---------------------------------------------------------------- hooks
  window.VIEWS = window.VIEWS || {};
  window.VIEWS.store = (el, arg) => render(el, arg);
  window.VIEWS.extensions = window.VIEWS.store;
  if (window.ArgusViews) {
    ArgusViews.LIST.unshift({ id: "store", name: "Extensions", icon: "blocks", desc: "Add or remove apps: Bots, Music, Video, Learn and more", open: () => show("store") });
  }
  if (typeof COMMANDS !== "undefined" && Array.isArray(COMMANDS)) {
    COMMANDS.splice(1, 0, { name: "extensions", desc: "Open Extensions: add features and wallpapers", run: () => show("store") },
      { name: "wallpapers", desc: "Choose a desktop wallpaper", run: () => show("store", "wallpapers") });
  }

  wall = read("wall") || ""; guard(); syncLists(); paintWall();
  (async () => {
    for (let i = 0; i < 100 && !(API().UsersState); i++) await new Promise(r => setTimeout(r, 50));
    try {
      const u = API().UsersState ? await API().UsersState() : null;
      user = String((u && u.current) || "");
    } catch (e) {}
    await load();
    ready = true; readyFns.splice(0).forEach(f => f());
    syncLists(); paintWall(); warm();
  })();

  return { EXT, WALLS, installed, setInstalled, whenReady, use, loaded, get ready() { return ready; }, setWall, open: (arg) => show("store", arg), get wallpaper() { return wall; } };
})();
window.ArgusStore = ArgusStore;
