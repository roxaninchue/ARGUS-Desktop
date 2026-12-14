// The browser's tools for the user (Finn, 2026-12-14: "The browser grants Argus lots of control but the user cannot
// access some of those features, find such features and a neat way for the user to use them"). Go: browser_user.go.
//  - ⋯ Page tools (toolbar): Read as text, Pictures and videos, Screenshot, Watch this page, Network requests, and
//    open this page in a private tab or another profile.
//  - The + in the tab strip has a menu: New tab, New private tab, a tab in a profile, New profile, Manage profiles.
//  - All tabs (toolbar, with the count): every tab with who opened it, a task still working in it, typed text not
//    sent, sound playing, asleep; filter, switch, close several, or ask Argus to tidy.
//  - Pictures and videos open in a drawer along the page's right edge (the native page steps aside for it).
//  - A watch checks its tab every few seconds until a text appears (or goes) and notifies you; its bar sits above the
//    page of the tab it watches.
// While a menu or a sheet is over the native page, a still picture of the page stays under it instead of a blank.
const ArgusBrowserTools = (() => {
  const api = () => (window.go && window.go.main && window.go.main.App) || {};
  const ic = (name, cls = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "");
  const q = (s, el) => (el || document).querySelector(s);
  const qq = (s, el) => [...(el || document).querySelectorAll(s)];
  const E = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const NAME = () => (typeof BrandName !== "undefined" && BrandName.NAME) || "Argus";
  const say = (t, kind) => { if (typeof toast === "function") toast(t, kind); };
  const isBlank = u => !u || u === "about:blank" || /^chrome:\/\/newtab/.test(u);
  const hostOf = u => { try { return new URL(u).host.replace(/^www\./, ""); } catch (e) { return ""; } };
  const baseName = p => String(p || "").split(/[\\/]/).pop();
  const dirName = p => { const s = String(p || ""); const i = Math.max(s.lastIndexOf("/"), s.lastIndexOf("\\")); return i > 0 ? s.slice(0, i) : s; };
  const short = p => { const s = String(p || ""); const m = s.match(/[\\/](Downloads[\\/].*)$/); return m ? m[1].replace(/\\/g, "/") : s; };
  const isTmp = p => /^tmp-[0-9a-f]{8}$/.test(p || "");
  const color = p => (window.ArgusBrowser && ArgusBrowser.profColor ? ArgusBrowser.profColor(p) : "#888");
  const reveal = p => { if (!p) return; if (window.FileManager && FileManager.reveal) FileManager.reveal(p); else if (api().RevealFile) api().RevealFile(p); };

  let H = null;            // hooks from browser.js
  let watches = [];
  let watchEdit = false;   // the watch bar's form is open for the tab in front
  let lastCur = "";
  const st = () => (H ? H.state() : {});
  const host = () => (H ? H.host() : null);
  const live = () => !!(H && H.live());

  // ---------- a still picture of the native page under menus and sheets ----------
  let stillN = 0, stillEl = null;
  async function hold() {
    stillN++;
    if (stillN > 1 || !st().native || isBlank(st().url)) return;
    const stage = host() && q(".ab-stage", host());
    if (!stage || typeof api().BrowserPeek !== "function") return;
    let url = "";
    try { url = await api().BrowserPeek(); } catch (e) {}
    if (!url || stillN === 0 || !stage.isConnected) return;
    if (stillEl) stillEl.remove();
    stillEl = document.createElement("img");
    stillEl.className = "ab-still abt-still"; stillEl.alt = ""; stillEl.draggable = false; stillEl.src = url;
    stage.append(stillEl);
  }
  function release() {
    stillN = Math.max(0, stillN - 1);
    if (stillN) return;
    const pic = stillEl; stillEl = null;
    if (H) H.bounds(true);
    if (pic) setTimeout(() => pic.remove(), 140); // the live page is back in place before the picture goes
  }

  // ---------- menus ----------
  let menu = null;
  function closeMenu() {
    if (!menu) return;
    menu.remove(); menu = null;
    document.removeEventListener("mousedown", outside, true);
    document.removeEventListener("keydown", menuKey, true);
    release();
  }
  function outside(e) { if (menu && !menu.contains(e.target) && !e.target.closest(".ab-more, .ab-tmenu")) closeMenu(); }
  function menuKey(e) {
    if (!menu) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeMenu(); return; }
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      const items = qq(".abt-it:not(:disabled)", menu); if (!items.length) return;
      e.preventDefault();
      const i = items.indexOf(document.activeElement);
      items[(i + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length].focus();
    }
  }
  function openMenu(anchor, html, align) {
    const again = menu && menu._anchor === anchor;
    closeMenu();
    if (again) return null; // a second click on the same button closes it
    menu = document.createElement("div");
    menu.className = "pop abt-menu"; menu.setAttribute("role", "menu"); menu._anchor = anchor;
    menu.innerHTML = html;
    document.body.append(menu);
    const r = anchor.getBoundingClientRect(), W = window.innerWidth, Hh = window.innerHeight;
    const w = menu.offsetWidth;
    let left = align === "right" ? r.right - w : r.left;
    left = Math.max(8, Math.min(W - w - 8, left));
    const top = r.bottom + 6;
    menu.style.left = left + "px"; menu.style.top = top + "px";
    menu.style.maxHeight = Math.max(160, Hh - top - 12) + "px";
    document.addEventListener("mousedown", outside, true);
    document.addEventListener("keydown", menuKey, true);
    hold();
    return menu;
  }
  const item = (act, icon, label, desc, right, dis, title) =>
    `<button type="button" class="abt-it" role="menuitem" data-a="${act}"${dis ? " disabled" : ""}${title ? ` title="${E(title)}"` : ""}>${icon}<span class="abt-il">${E(label)}${desc ? `<span class="abt-id">${E(desc)}</span>` : ""}</span>${right || ""}</button>`;
  const dot = p => `<span class="abt-dot" style="background:${color(p)}"></span>`;

  // ---------- ⋯ Page tools ----------
  let mediaCache = null; // {url, view}
  async function pageMenu(anchor) {
    const s = st(), blank = isBlank(s.url);
    let prof = { supported: false, profiles: [] };
    try { if (api().BrowserProfiles) prof = await api().BrowserProfiles(); } catch (e) {}
    const curTab = (s.tabs || []).find(t => t.id === s.current) || {};
    const named = (prof.profiles || []).filter(p => p.kind === "named" && p.key !== curTab.profile);
    const w = watchFor(s.current);
    const m = openMenu(anchor, `
      <div class="abt-sec">This page</div>
      ${item("read", ic("book-open"), "Read as text", "A clean reader view to copy or save", "", blank)}
      ${item("media", ic("image"), "Pictures and videos", "Everything the page shows, ready to save", `<span class="abt-n" data-n></span>`, blank)}
      ${item("shot", ic("camera"), "Screenshot", "The visible page, saved to Downloads", "", blank)}
      ${item("watch", ic("eye"), w && w.active ? "Watching this page" : "Watch this page…", w && w.active ? `For “${w.text}”` : "Tell me when it says something", "", blank)}
      ${item("net", ic("network"), "Network requests", "What the page loaded and called", "", blank)}
      <div class="abt-hr"></div><div class="abt-sec">Open this page in</div>
      ${item("private", ic("ghost"), "A private tab", "Separate sign-ins, deleted when it closes", "", blank || !prof.supported, prof.supported ? "" : prof.why)}
      ${named.map(p => item("prof:" + p.key, dot(p.key), "Profile “" + p.name + "”", "", "", blank)).join("")}
      ${curTab.profile ? item("default", dot(""), "Your main profile", "", "", blank) : ""}`, "right");
    if (!m) return;
    m.onclick = async e => {
      const b = e.target.closest(".abt-it"); if (!b || b.disabled) return;
      const a = b.dataset.a;
      closeMenu();
      if (a === "read") readSheet();
      else if (a === "media") openDrawer();
      else if (a === "shot") screenshot();
      else if (a === "watch") { watchEdit = true; paintWatch(true); }
      else if (a === "net") netSheet();
      else if (a === "private") newTab(st().url, "private");
      else if (a === "default") newTab(st().url, "default");
      else if (a.startsWith("prof:")) newTab(st().url, a.slice(5));
    };
    const first = q(".abt-it:not(:disabled)", m); if (first) first.focus();
    // The count of pictures comes in as the menu shows.
    if (!blank && api().BrowserPageMedia) {
      const url = s.url;
      try {
        const v = await api().BrowserPageMedia();
        mediaCache = { url, view: v };
        const n = q("[data-n]", m);
        if (n && menu === m) n.textContent = v && v.items ? String(v.items.length) : "";
      } catch (e) {}
    }
  }

  async function newTab(url, profile) {
    if (!api().BrowserNewTabIn) return;
    let v;
    try { v = await api().BrowserNewTabIn(url || "", profile || ""); } catch (e) { say(String(e && e.message || e), "error"); return; }
    if (v && v.error) { say(v.error, "error"); }
    if (H) { H.take(v); if (url) H.afterNav(); else H.blank(); }
  }

  // ---------- + menu: new tab, private tab, profiles ----------
  async function newTabMenu(anchor) {
    let prof = { supported: false, profiles: [] };
    try { if (api().BrowserProfiles) prof = await api().BrowserProfiles(); } catch (e) {}
    const ps = prof.profiles || [];
    const named = ps.filter(p => p.kind === "named");
    const nope = prof.supported ? "" : (prof.why || "This browser keeps every tab in one profile");
    const m = openMenu(anchor, `
      ${item("new", ic("plus"), "New tab")}
      ${item("private", ic("ghost"), "New private tab", "Own cookies and sign-ins, deleted when it closes", "", !prof.supported, nope)}
      ${named.length || prof.supported ? `<div class="abt-hr"></div><div class="abt-sec">Profiles</div>` : ""}
      ${named.map(p => item("prof:" + p.key, dot(p.key), p.name, p.tabs.length ? `${p.tabs.length} tab${p.tabs.length === 1 ? "" : "s"} open` : (prof.kept ? "Kept across restarts" : "Kept while Argus runs"), "", !prof.supported, nope)).join("")}
      ${prof.supported ? `<form class="abt-newprof" autocomplete="off">${ic("plus")}<input placeholder="New profile, e.g. work" maxlength="32" spellcheck="false" aria-label="New profile name"><button type="submit" class="btn sm">Open</button></form><div class="abt-err" hidden></div>` : ""}
      <div class="abt-hr"></div>
      ${item("manage", ic("users"), "Manage profiles", "What each keeps, delete one")}`, "left");
    if (!m) return;
    m.onclick = e => {
      const b = e.target.closest(".abt-it"); if (!b || b.disabled) return;
      const a = b.dataset.a;
      closeMenu();
      if (a === "new") newTab("", "");
      else if (a === "private") newTab("", "private");
      else if (a === "manage") profilesSheet();
      else if (a.startsWith("prof:")) newTab("", a.slice(5));
    };
    const f = q(".abt-newprof", m);
    if (f) f.onsubmit = async e => {
      e.preventDefault();
      const name = q("input", f).value.trim(); if (!name) return;
      const err = q(".abt-err", m);
      let v;
      try { v = await api().BrowserNewTabIn("", name); } catch (x) { v = { error: String(x && x.message || x) }; }
      if (v && v.error) { err.hidden = false; err.textContent = v.error; return; }
      closeMenu();
      if (H) { H.take(v); H.blank(); }
    };
  }

  // ---------- sheets ----------
  let sheet = null;
  function closeSheet() {
    if (!sheet) return;
    sheet.remove(); sheet = null;
    document.removeEventListener("keydown", sheetKey, true);
    release();
  }
  function sheetKey(e) { if (sheet && e.key === "Escape" && !e.target.closest("input, textarea")) { e.preventDefault(); e.stopPropagation(); closeSheet(); } }
  function openSheet(cls, html) {
    closeSheet(); closeMenu();
    sheet = document.createElement("div");
    sheet.className = "abt-scrim";
    sheet.innerHTML = `<div class="sheet abt-sheet ${cls}" role="dialog" aria-modal="true">${html}</div>`;
    sheet.addEventListener("mousedown", e => { if (e.target === sheet) closeSheet(); });
    document.body.append(sheet);
    document.addEventListener("keydown", sheetKey, true);
    qq(".abt-x", sheet).forEach(b => b.onclick = closeSheet);
    hold();
    return q(".abt-sheet", sheet);
  }
  const head = (title, sub, extra) => `<div class="abt-head"><b class="abt-t">${E(title)}</b>${sub ? `<span class="abt-sub">${E(sub)}</span>` : ""}<span class="abt-grow"></span>${extra || ""}<button type="button" class="ab-ib abt-x" title="Close (Esc)" aria-label="Close">${ic("x")}</button></div>`;

  // ---------- Read as text ----------
  function mdHTML(text) {
    const out = [];
    let code = null, list = null;
    const endList = () => { if (list) { out.push(`</${list}>`); list = null; } };
    for (const line of String(text || "").split("\n")) {
      if (code !== null) {
        if (/^```/.test(line)) { out.push(`<pre><code>${E(code.join("\n"))}</code></pre>`); code = null; } else code.push(line);
        continue;
      }
      if (/^```/.test(line)) { endList(); code = []; continue; }
      let m;
      if ((m = line.match(/^(#{1,3}) (.*)$/))) { endList(); out.push(`<h${m[1].length + 1}>${E(m[2])}</h${m[1].length + 1}>`); continue; }
      if ((m = line.match(/^(?:- |\d+\. )(.*)$/))) {
        const kind = /^\d/.test(line) ? "ol" : "ul";
        if (list !== kind) { endList(); out.push(`<${kind}>`); list = kind; }
        out.push(`<li>${E(m[1])}</li>`); continue;
      }
      if ((m = line.match(/^> ?(.*)$/))) { endList(); out.push(`<blockquote>${E(m[1])}</blockquote>`); continue; }
      if (!line.trim()) { endList(); continue; }
      endList(); out.push(`<p>${E(line)}</p>`);
    }
    if (code !== null) out.push(`<pre><code>${E(code.join("\n"))}</code></pre>`);
    endList();
    return out.join("");
  }
  async function readSheet() {
    const s = st();
    const el = openSheet("abt-read", head("Read as text", hostOf(s.url)) + `<div class="abt-body abt-reader"><div class="abt-load"><span class="ab-spin"></span>Reading the page…</div></div>
      <div class="abt-foot"><span class="abt-meta"></span><span class="abt-grow"></span>
        <button type="button" class="btn sm abt-ask" disabled>${ic("sparkles", "i sm")}Summarize with ${E(NAME())}</button>
        <button type="button" class="btn sm abt-copy" disabled>${ic("copy", "i sm")}Copy</button>
        <button type="button" class="btn accent sm abt-save" disabled>${ic("download", "i sm")}Save as Markdown</button></div>`);
    let p;
    try { p = await api().BrowserReadText(); } catch (e) { p = { error: String(e && e.message || e) }; }
    if (!sheet || !el.isConnected) return;
    const body = q(".abt-reader", el);
    if (!p || p.error || !p.text) { body.innerHTML = `<p class="abt-empty">${E((p && p.error) || "This page has no text to read.")}</p>`; return; }
    const mins = Math.max(1, Math.round(p.words / 230));
    q(".abt-meta", el).textContent = `${p.words.toLocaleString()} words · ${mins} min read`;
    body.innerHTML = `<h1>${E(p.title || hostOf(p.url))}</h1>${p.byline ? `<div class="abt-by">${E(p.byline)}</div>` : ""}${mdHTML(p.text)}`;
    const copy = q(".abt-copy", el), save = q(".abt-save", el), ask = q(".abt-ask", el);
    [copy, save, ask].forEach(b => b.disabled = false);
    copy.onclick = async () => {
      try { await navigator.clipboard.writeText(p.text); copy.innerHTML = `${ic("check", "i sm")}Copied`; } catch (e) { say("Couldn't copy: select the text instead.", "error"); }
      setTimeout(() => { if (copy.isConnected) copy.innerHTML = `${ic("copy", "i sm")}Copy`; }, 1600);
    };
    save.onclick = async () => {
      try {
        const path = await api().BrowserSaveText(p.title, p.url, p.text);
        say(`Saved to ${short(path)}`, "ok");
        save.innerHTML = `${ic("folder-open", "i sm")}Show file`; save.onclick = () => reveal(path);
      } catch (e) { say("Not saved: " + String(e && e.message || e), "error"); }
    };
    ask.onclick = () => { closeSheet(); askArgus(`Summarize this page for me: ${p.url}`); };
  }

  function askArgus(text) {
    if (window.Shell && Shell.go) Shell.go("chat"); else if (typeof show === "function") show("work");
    setTimeout(() => {
      const i = document.getElementById("input"); if (!i) return;
      i.value = text; i.dispatchEvent(new Event("input", { bubbles: true }));
      if (typeof submit === "function") submit();
    }, 80);
  }

  // ---------- Screenshot ----------
  async function screenshot() {
    if (!api().BrowserScreenshot) return;
    try {
      const p = await api().BrowserScreenshot();
      say(`Screenshot saved to ${short(p)}`, "ok");
      lastShot = p;
    } catch (e) { say("No screenshot: " + String(e && e.message || e), "error"); }
  }
  let lastShot = "";

  // ---------- Network requests ----------
  const KIND = { fetch: "API", xmlhttprequest: "API", script: "Script", img: "Image", image: "Image", css: "Style", link: "Style", font: "Font", video: "Media", audio: "Media", iframe: "Frame", navigation: "Page", beacon: "Beacon", other: "Other" };
  const kindOf = k => KIND[k] || "Other";
  const size = n => (!n ? "" : n < 1024 ? n + " B" : n < 1048576 ? (n / 1024).toFixed(n < 10240 ? 1 : 0) + " KB" : (n / 1048576).toFixed(1) + " MB");
  async function netSheet() {
    const s = st();
    const el = openSheet("abt-net", head("Network requests", hostOf(s.url), `<button type="button" class="ab-ib abt-ref" title="Read again" aria-label="Read again">${ic("refresh-cw")}</button>`) +
      `<div class="abt-bar"><div class="abt-chips"></div><label class="abt-search">${ic("search", "i xs")}<input placeholder="Filter by address" spellcheck="false" aria-label="Filter by address"></label></div>
       <div class="abt-body abt-netlist"><div class="abt-load"><span class="ab-spin"></span>Reading…</div></div>
       <div class="abt-foot"><span class="abt-meta"></span><span class="abt-grow"></span><button type="button" class="btn sm abt-copyall">${ic("copy", "i sm")}Copy addresses</button></div>`);
    let items = [], filter = "API", find = "";
    const load = async () => {
      let v;
      try { v = await api().BrowserNetwork(); } catch (e) { v = { error: String(e && e.message || e), items: [] }; }
      if (!sheet || !el.isConnected) return;
      if (v.error) { q(".abt-netlist", el).innerHTML = `<p class="abt-empty">${E(v.error)}</p>`; return; }
      items = (v.items || []).slice().reverse(); // newest first
      if (!items.some(r => kindOf(r.kind) === "API") && filter === "API") filter = "All";
      paint();
    };
    const shown = () => items.filter(r => (filter === "All" || kindOf(r.kind) === filter) && (!find || r.url.toLowerCase().includes(find)));
    const paint = () => {
      const counts = {}; items.forEach(r => { const k = kindOf(r.kind); counts[k] = (counts[k] || 0) + 1; });
      const kinds = ["API", "Script", "Image", "Style", "Font", "Media", "Frame", "Other"].filter(k => counts[k]);
      q(".abt-chips", el).innerHTML = [`<button type="button" class="abt-chip${filter === "All" ? " on" : ""}" data-k="All">All ${items.length}</button>`]
        .concat(kinds.map(k => `<button type="button" class="abt-chip${filter === k ? " on" : ""}" data-k="${k}">${k === "API" ? "API calls" : k} ${counts[k]}</button>`)).join("");
      qq(".abt-chip", el).forEach(b => b.onclick = () => { filter = b.dataset.k; paint(); });
      const rows = shown();
      q(".abt-meta", el).textContent = `${rows.length} of ${items.length} · from the page's own timing list (methods and bodies aren't shown)`;
      q(".abt-netlist", el).innerHTML = rows.length ? rows.slice(0, 300).map((r, i) => {
        let path = r.url, h = "";
        try { const u = new URL(r.url); path = (u.pathname + u.search) || "/"; h = u.host; } catch (e) {}
        return `<div class="abt-nr" data-i="${i}"><span class="abt-kind k-${kindOf(r.kind).toLowerCase()}">${E(kindOf(r.kind))}</span>
          <span class="abt-np"><b title="${E(r.url)}">${E(path)}</b><span>${E(h)}${r.status ? " · " + r.status : ""}</span></span>
          <span class="abt-nm">${r.ms ? r.ms + " ms" : ""}</span><span class="abt-nm">${size(r.size)}</span>
          <button type="button" class="ab-ib abt-ncopy" title="Copy address" aria-label="Copy address">${ic("copy", "i xs")}</button>
          <button type="button" class="ab-ib abt-nopen" title="Open in a new tab" aria-label="Open in a new tab">${ic("external-link", "i xs")}</button></div>`;
      }).join("") : `<p class="abt-empty">Nothing matches.</p>`;
      qq(".abt-nr", el).forEach(row => {
        const r = rows[+row.dataset.i];
        q(".abt-ncopy", row).onclick = () => navigator.clipboard && navigator.clipboard.writeText(r.url).then(() => say("Address copied", "ok"), () => {});
        q(".abt-nopen", row).onclick = () => { closeSheet(); newTab(r.url, ""); };
      });
    };
    q(".abt-search input", el).oninput = e => { find = e.target.value.trim().toLowerCase(); paint(); };
    q(".abt-ref", el).onclick = load;
    q(".abt-copyall", el).onclick = () => navigator.clipboard && navigator.clipboard.writeText(shown().map(r => r.url).join("\n")).then(() => say("Addresses copied", "ok"), () => {});
    load();
  }

  // ---------- All tabs ----------
  async function tabsSheet() {
    const el = openSheet("abt-tabs", head("Tabs", "") + `<div class="abt-bar"><div class="abt-chips"></div></div>
      <div class="abt-body abt-tablist"><div class="abt-load"><span class="ab-spin"></span>Looking at your tabs…</div></div>
      <div class="abt-foot"><span class="abt-meta"></span><span class="abt-grow"></span>
        <button type="button" class="btn sm abt-selargus">Select ${E(NAME())}'s finished</button>
        <button type="button" class="btn sm abt-tidy">${ic("sparkles", "i sm")}Ask ${E(NAME())} to tidy</button>
        <button type="button" class="btn accent sm abt-close" disabled>${ic("x", "i sm")}Close</button></div>`);
    let tabs = [], filter = "all", pick = new Set(), armed = false;
    const groups = {
      all: ["All", () => true],
      you: ["Mine", t => t.owner === "you"],
      argus: [NAME(), t => t.owner !== "you"],
      playing: ["Playing", t => t.playing],
      typed: ["Unsent text", t => t.typed > 0],
      asleep: ["Asleep", t => t.asleep],
    };
    const load = async () => {
      try { tabs = (await api().BrowserTabsInfo()) || []; } catch (e) { tabs = []; }
      if (!sheet || !el.isConnected) return;
      pick = new Set([...pick].filter(id => tabs.some(t => t.id === id)));
      paint();
    };
    const status = t => {
      const out = [];
      if (t.front) out.push(`<span class="abt-st">In front</span>`);
      if (t.task) out.push(`<span class="abt-st live">${ic("bot", "i xs")}Working</span>`);
      if (t.typed) out.push(`<span class="abt-st warn">${ic("pencil", "i xs")}Unsent text</span>`);
      if (t.playing) out.push(`<span class="abt-st">${ic("audio-lines", "i xs")}Playing</span>`);
      if (t.asleep) out.push(`<span class="abt-st">${ic("moon", "i xs")}Asleep</span>`);
      if (t.user_in && !t.front) out.push(`<span class="abt-st">${ic("hand", "i xs")}Yours now</span>`);
      return out.join("");
    };
    const who = t => t.owner === "task" ? `${NAME()} task “${t.task}”` : t.owner === "argus" ? `${NAME()}` : "you";
    const fav = t => /^(https?:\/\/|data:image\/)/i.test(t.favicon || "") ? `<img class="abt-fav" src="${E(t.favicon)}" alt="" referrerpolicy="no-referrer">` : `<span class="abt-fav abt-fav-ic">${ic("globe", "i xs")}</span>`;
    const name = t => (t.title && t.title !== "about:blank" ? t.title : isBlank(t.url) ? "New tab" : hostOf(t.url) || t.url);
    const paint = () => {
      q(".abt-sub", el) || q(".abt-t", el).insertAdjacentHTML("afterend", `<span class="abt-sub"></span>`);
      const nArgus = tabs.filter(t => t.owner !== "you").length;
      q(".abt-sub", el).textContent = `${tabs.length} open${nArgus ? ` · ${nArgus} by ${NAME()}` : ""}`;
      q(".abt-chips", el).innerHTML = Object.entries(groups).map(([k, [label, fn]]) => {
        const n = tabs.filter(fn).length;
        return k !== "all" && !n ? "" : `<button type="button" class="abt-chip${filter === k ? " on" : ""}" data-k="${k}">${E(label)} ${n}</button>`;
      }).join("");
      qq(".abt-chip", el).forEach(b => b.onclick = () => { filter = b.dataset.k; paint(); });
      const rows = tabs.filter(groups[filter][1]);
      q(".abt-tablist", el).innerHTML = rows.length ? rows.map(t => `<div class="abt-tr${pick.has(t.id) ? " sel" : ""}" data-id="${E(t.id)}" role="button" tabindex="0" title="Go to this tab">
          <button type="button" class="abt-cb${pick.has(t.id) ? " on" : ""}" role="checkbox" aria-checked="${pick.has(t.id)}" aria-label="Select">${pick.has(t.id) ? ic("check", "i xs") : ""}</button>
          ${fav(t)}<span class="abt-tt"><b>${E(name(t))}</b><span>${E(hostOf(t.url) || (isBlank(t.url) ? "blank" : t.url))}${t.profile ? ` · <i style="color:${color(t.profile)}">${E(isTmp(t.profile) ? "private" : t.profile)}</i>` : ""} · ${E(who(t))}</span></span>
          <span class="abt-sts">${status(t)}</span>
          <button type="button" class="ab-ib abt-tx" title="Close this tab" aria-label="Close this tab">${ic("x", "i xs")}</button></div>`).join("")
        : `<p class="abt-empty">No tabs here.</p>`;
      qq(".abt-tr", el).forEach(row => {
        const id = row.dataset.id;
        row.onclick = async e => {
          if (e.target.closest(".abt-cb")) { pick.has(id) ? pick.delete(id) : pick.add(id); armed = false; paint(); return; }
          if (e.target.closest(".abt-tx")) { const v = await api().BrowserCloseTabs([id]); if (H) H.take(v); pick.delete(id); load(); return; }
          closeSheet();
          if (id !== st().current) { const v = await api().BrowserSwitchTab(id); if (H) { H.take(v); H.afterNav(); } }
        };
        row.onkeydown = e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); row.click(); } };
      });
      const chosen = tabs.filter(t => pick.has(t.id));
      const risky = chosen.filter(t => t.typed || t.task || t.playing).length;
      q(".abt-meta", el).textContent = chosen.length ? `${chosen.length} selected` : "Click a tab to go to it";
      const btn = q(".abt-close", el);
      btn.disabled = !chosen.length;
      btn.innerHTML = `${ic("x", "i sm")}` + (!chosen.length ? "Close" : armed ? `Close anyway` : `Close ${chosen.length}`) ;
      btn.title = risky ? `${risky} of these ${risky === 1 ? "has" : "have"} unsent text, sound, or a task working in it` : "";
      btn.classList.toggle("danger", armed);
      q(".abt-selargus", el).hidden = !tabs.some(t => t.owner === "argus" && !t.front);
    };
    q(".abt-close", el).onclick = async () => {
      const chosen = tabs.filter(t => pick.has(t.id));
      if (!chosen.length) return;
      if (!armed && chosen.some(t => t.typed || t.task || t.playing)) { armed = true; paint(); return; }
      const v = await api().BrowserCloseTabs(chosen.map(t => t.id));
      if (H) { H.take(v); H.afterNav(); }
      say(`Closed ${chosen.length} tab${chosen.length === 1 ? "" : "s"}`, "ok");
      pick.clear(); armed = false; load();
    };
    q(".abt-selargus", el).onclick = () => { tabs.filter(t => t.owner === "argus" && !t.front).forEach(t => pick.add(t.id)); armed = false; paint(); };
    q(".abt-tidy", el).onclick = () => { closeSheet(); askArgus("Look at my browser tabs and suggest which ones to close. Don't close any until I say which."); };
    load();
  }

  // ---------- Manage profiles ----------
  async function profilesSheet() {
    const el = openSheet("abt-profs", head("Browser profiles", "Each keeps its own sign-ins and cookies") +
      `<div class="abt-body abt-proflist"><div class="abt-load"><span class="ab-spin"></span></div></div>
       <form class="abt-foot abt-profnew" autocomplete="off"><input placeholder="New profile name, e.g. work" maxlength="32" spellcheck="false" aria-label="New profile name"><button type="submit" class="btn accent sm">${ic("plus", "i sm")}Open a tab in it</button><span class="abt-err" hidden></span></form>`);
    const load = async () => {
      let v;
      try { v = await api().BrowserProfiles(); } catch (e) { v = { profiles: [] }; }
      if (!sheet || !el.isConnected) return;
      const list = q(".abt-proflist", el);
      if (!v.supported) {
        list.innerHTML = `<p class="abt-empty">${E(v.why || "This browser keeps every tab in one profile.")}</p>`;
        q(".abt-profnew", el).hidden = true;
        return;
      }
      list.innerHTML = (v.profiles || []).map(p => {
        const desc = p.kind === "default" ? "Your main profile, shared by every tab you open" : p.kind === "ephemeral" ? "Private: deleted when its last tab closes" : (v.kept ? "Kept across restarts" : "Kept while Argus runs");
        const n = p.tabs.length;
        return `<div class="abt-pr" data-k="${E(p.key)}">${dot(p.key)}<span class="abt-tt"><b>${E(p.kind === "default" ? "Main" : p.kind === "ephemeral" ? "Private " + p.name.slice(4) : p.name)}</b><span>${E(desc)} · ${n} tab${n === 1 ? "" : "s"} open</span></span>
          <button type="button" class="btn sm abt-popen">${ic("plus", "i sm")}New tab</button>
          ${p.kind === "named" ? `<button type="button" class="btn sm abt-pdel"${n ? ` disabled title="Close its ${n} tab${n === 1 ? "" : "s"} first"` : ""}>${ic("trash-2", "i sm")}Delete</button>` : ""}</div>`;
      }).join("");
      qq(".abt-pr", el).forEach(row => {
        const key = row.dataset.k;
        q(".abt-popen", row).onclick = () => { closeSheet(); newTab("", key || "default"); };
        const del = q(".abt-pdel", row);
        if (del) del.onclick = async () => {
          const msg = await api().BrowserForgetProfile(key);
          if (msg) say(msg, /^Deleted/.test(msg) ? "ok" : "error");
          load();
        };
      });
    };
    q(".abt-profnew", el).onsubmit = async e => {
      e.preventDefault();
      const name = q(".abt-profnew input", el).value.trim(); if (!name) return;
      let v;
      try { v = await api().BrowserNewTabIn("", name); } catch (x) { v = { error: String(x && x.message || x) }; }
      const err = q(".abt-profnew .abt-err", el);
      if (v && v.error) { err.hidden = false; err.textContent = v.error; return; }
      closeSheet();
      if (H) { H.take(v); H.blank(); }
    };
    load();
  }

  // ---------- Pictures and videos (drawer) ----------
  let drawerOn = false, drawerURL = "", mediaPick = new Set(), mediaKind = "all", mediaItems = [];
  function drawerEl() { return host() && q(".ab-drawer", host()); }
  // The drawer covers the page only, not the bars above it (watch, permissions, site settings).
  function placeDrawer() {
    const d = drawerEl(), stage = host() && q(".ab-stage", host());
    if (!d || d.hidden || !stage) return;
    const top = stage.offsetTop + "px";
    if (d.style.top !== top) { d.style.top = top; if (H) H.bounds(false); }
  }
  async function openDrawer() {
    const d = drawerEl(); if (!d) return;
    drawerOn = true; d.hidden = false;
    d.innerHTML = `<div class="abt-head">${ic("image")}<b class="abt-t">Pictures and videos</b><span class="abt-sub"></span><span class="abt-grow"></span>
        <button type="button" class="ab-ib abt-dref" title="Read again" aria-label="Read again">${ic("refresh-cw")}</button>
        <button type="button" class="ab-ib abt-dx" title="Close" aria-label="Close">${ic("x")}</button></div>
      <div class="abt-seg" role="tablist"></div>
      <div class="abt-grid"><div class="abt-load"><span class="ab-spin"></span>Finding pictures…</div></div>
      <div class="abt-foot"><button type="button" class="btn sm abt-dall">Select all</button><span class="abt-meta"></span><span class="abt-grow"></span>
        <button type="button" class="btn sm abt-dcopy" disabled>Copy links</button>
        <button type="button" class="btn accent sm abt-dsave" disabled>${ic("download", "i sm")}Save</button></div>`;
    q(".abt-dx", d).onclick = closeDrawer;
    q(".abt-dref", d).onclick = () => loadMedia(true);
    q(".abt-dall", d).onclick = () => {
      const shown = mediaItems.filter(m => mediaKind === "all" || m.kind === mediaKind);
      const all = shown.every(m => mediaPick.has(m.url));
      shown.forEach(m => all ? mediaPick.delete(m.url) : mediaPick.add(m.url));
      paintMedia();
    };
    q(".abt-dcopy", d).onclick = () => navigator.clipboard && navigator.clipboard.writeText([...mediaPick].join("\n")).then(() => say("Links copied", "ok"), () => {});
    q(".abt-dsave", d).onclick = saveMedia;
    placeDrawer();
    if (H) H.bounds(true);
    loadMedia(false);
  }
  function closeDrawer() {
    const d = drawerEl();
    drawerOn = false; drawerURL = "";
    if (d) { d.hidden = true; d.innerHTML = ""; }
    if (H) H.bounds(true);
  }
  async function loadMedia(fresh) {
    const s = st(); drawerURL = s.url;
    let v = !fresh && mediaCache && mediaCache.url === s.url ? mediaCache.view : null;
    if (!v) {
      const g = q(".abt-grid", drawerEl()); if (g) g.innerHTML = `<div class="abt-load"><span class="ab-spin"></span>Finding pictures…</div>`;
      try { v = await api().BrowserPageMedia(); } catch (e) { v = { error: String(e && e.message || e), items: [] }; }
      mediaCache = { url: s.url, view: v };
    }
    if (!drawerOn) return;
    mediaItems = (v && v.items) || [];
    mediaPick = new Set([...mediaPick].filter(u => mediaItems.some(m => m.url === u)));
    if (v && v.error) { q(".abt-grid", drawerEl()).innerHTML = `<p class="abt-empty">${E(v.error)}</p>`; return; }
    paintMedia();
  }
  function paintMedia() {
    const d = drawerEl(); if (!d || !drawerOn) return;
    const counts = { image: 0, video: 0, audio: 0 };
    mediaItems.forEach(m => { counts[m.kind] = (counts[m.kind] || 0) + 1; });
    q(".abt-sub", d).textContent = `${mediaItems.length} found`;
    const seg = [["all", "All", mediaItems.length], ["image", "Pictures", counts.image], ["video", "Videos", counts.video], ["audio", "Audio", counts.audio]].filter(x => x[0] === "all" || x[2]);
    if (!seg.some(x => x[0] === mediaKind)) mediaKind = "all";
    q(".abt-seg", d).innerHTML = seg.map(([k, l, n]) => `<button type="button" role="tab" class="${mediaKind === k ? "on" : ""}" data-k="${k}">${l} ${n}</button>`).join("");
    qq(".abt-seg button", d).forEach(b => b.onclick = () => { mediaKind = b.dataset.k; paintMedia(); });
    const shown = mediaItems.filter(m => mediaKind === "all" || m.kind === mediaKind);
    const label = m => { let n = ""; try { n = decodeURIComponent(new URL(m.url).pathname.split("/").pop()); } catch (e) {} return n || m.alt || m.kind; };
    const dims = m => m.kind === "image" ? (m.w && m.h ? `${m.w}×${m.h}` : "") : m.kind === "video" ? "Video" : "Audio";
    q(".abt-grid", d).innerHTML = shown.length ? shown.map((m, i) => {
      const thumb = m.kind === "image" ? m.url : m.poster || "";
      const sel = mediaPick.has(m.url);
      return `<div class="abt-tile${sel ? " sel" : ""}" data-i="${i}" role="checkbox" aria-checked="${sel}" tabindex="0" title="${E(m.alt || label(m))}">
        ${thumb ? `<img src="${E(thumb)}" alt="" loading="lazy" referrerpolicy="no-referrer" draggable="false">` : `<span class="abt-tic">${ic(m.kind === "audio" ? "music" : "film", "i")}</span>`}
        ${m.kind !== "image" ? `<span class="abt-play">${ic(m.kind === "audio" ? "music" : "play", "i sm")}</span>` : ""}
        <span class="abt-ck">${sel ? ic("check", "i xs") : ""}</span>
        <span class="abt-cap"><span>${E(label(m))}</span><span>${E(dims(m))}</span></span></div>`;
    }).join("") : `<p class="abt-empty">${mediaItems.length ? "None of this kind." : "No pictures or videos on this page."}</p>`;
    qq(".abt-tile", d).forEach(t => {
      const m = shown[+t.dataset.i];
      t.onclick = () => { mediaPick.has(m.url) ? mediaPick.delete(m.url) : mediaPick.add(m.url); paintMedia(); };
      t.ondblclick = () => newTab(m.url, "");
      t.onkeydown = e => { if (e.key === " " || e.key === "Enter") { e.preventDefault(); t.click(); } };
      const img = q("img", t); if (img) img.onerror = () => { img.replaceWith(Object.assign(document.createElement("span"), { className: "abt-tic", innerHTML: ic("image", "i") })); };
    });
    const n = mediaPick.size;
    q(".abt-meta", d).textContent = ""; // the Save button carries the count
    q(".abt-dcopy", d).disabled = !n;
    const save = q(".abt-dsave", d); save.disabled = !n;
    save.innerHTML = `${ic("download", "i sm")}${n ? "Save " + n : "Save"}`;
    q(".abt-dall", d).textContent = shown.length && shown.every(m => mediaPick.has(m.url)) ? "Select none" : "Select all";
  }
  async function saveMedia() {
    const d = drawerEl(); if (!d || !mediaPick.size) return;
    const save = q(".abt-dsave", d);
    save.disabled = true; save.innerHTML = `<span class="ab-spin sm"></span>Saving…`;
    let r;
    try { r = await api().BrowserSaveMedia([...mediaPick], st().url); } catch (e) { r = { saved: [], errors: [String(e && e.message || e)] }; }
    if (!drawerOn) return;
    const ok = (r.saved || []).length, bad = (r.errors || []).length;
    if (ok) say(`Saved ${ok} to ${short(r.dir)}${bad ? ` · ${bad} couldn't be saved` : ""}`, bad ? undefined : "ok");
    else say(`Nothing saved: ${(r.errors || [])[0] || "the site refused"}`, "error");
    mediaPick.clear(); paintMedia();
    if (ok) {
      const meta = q(".abt-meta", d);
      meta.innerHTML = `<button type="button" class="btn ghost sm abt-show">${ic("folder-open", "i sm")}Show ${ok} saved</button>`;
      q(".abt-show", meta).onclick = () => reveal(r.saved[0]);
    }
  }

  // ---------- Watch this page ----------
  const watchFor = id => watches.find(w => w.tab === id);
  const ago = ms => { const s = Math.max(0, Math.round((Date.now() - ms) / 1000)); return s < 60 ? "just now" : s < 3600 ? Math.round(s / 60) + " min ago" : Math.round(s / 3600) + " h ago"; };
  const every = s => (s < 60 ? s + " s" : s % 60 ? Math.round(s / 60) + " min" : s / 60 + " min");
  const clock = ms => new Date(ms).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
  let watchTick = 0;
  function paintWatch(focus) {
    const root = host(); if (!root || !live()) return;
    const bar = q(".ab-watch", root); if (!bar) return;
    const s = st(), w = watchFor(s.current);
    if (s.current !== lastCur) { lastCur = s.current; if (!(w && w.active)) watchEdit = false; }
    let html = "";
    if (watchEdit) {
      const v = w || { text: "", every: 30, gone: false };
      html = `<form class="abt-wform" autocomplete="off">${ic("eye", "i sm")}<span>Tell me when this page</span>
        <select class="abt-wmode" aria-label="When"><option value="0"${v.gone ? "" : " selected"}>says</option><option value="1"${v.gone ? " selected" : ""}>no longer says</option></select>
        <input class="abt-wtext" value="${E(v.text)}" placeholder="e.g. In stock" maxlength="200" spellcheck="false" aria-label="Text to watch for" required>
        <span>checking every</span>
        <select class="abt-wevery" aria-label="How often">${[10, 30, 60, 300, 900].map(n => `<option value="${n}"${n === (v.every || 30) ? " selected" : ""}>${every(n)}</option>`).join("")}</select>
        <span class="abt-grow"></span><button type="button" class="btn ghost sm abt-wcancel">Cancel</button><button type="submit" class="btn accent sm">Start watching</button></form>`;
    } else if (w && w.active) {
      html = `<span class="abt-ring"></span><span class="abt-wt">Watching for ${w.gone ? "“" + E(w.text) + "” to go" : "<code>" + E(w.text) + "</code>"}</span>
        <span class="abt-ws" title="You'll get a notification when it happens">${w.wait ? E(w.wait) : w.checks ? `checked ${w.checks}× · last ${ago(w.last)}` : "starting"} · every ${every(w.every)}</span>
        <button type="button" class="btn sm abt-wedit">Edit</button><button type="button" class="btn ghost sm abt-wstop">Stop</button>`;
    } else if (w && w.found) {
      html = `<span class="abt-wok">${ic("check", "i sm")}</span><span class="abt-wt">“${E(w.text)}” ${w.gone ? "is gone" : "appeared"}</span><span class="abt-ws">at ${clock(w.last || Date.now())}</span>
        <span class="abt-grow"></span><button type="button" class="btn sm abt-wagain">Watch again</button><button type="button" class="btn ghost sm abt-wstop">Dismiss</button>`;
    } else if (w && w.err) {
      html = `<span class="abt-wt">Stopped watching for “${E(w.text)}”</span><span class="abt-ws">${E(w.err)}</span>
        <span class="abt-grow"></span><button type="button" class="btn sm abt-wagain">Watch again</button><button type="button" class="btn ghost sm abt-wstop">Dismiss</button>`;
    }
    const hidden = !html;
    bar.className = "ab-watch" + (w && w.found && !watchEdit ? " found" : "");
    if (bar.hidden !== hidden) { bar.hidden = hidden; if (H) H.bounds(false); }
    placeDrawer();
    if (hidden) { bar.innerHTML = ""; bar._html = ""; return; }
    if (bar._html === html && !focus) return;
    bar.innerHTML = html; bar._html = html;
    const f = q(".abt-wform", bar);
    if (f) {
      f.onsubmit = async e => {
        e.preventDefault();
        const text = q(".abt-wtext", f).value.trim(); if (!text) return;
        watchEdit = false;
        try { watches = (await api().BrowserWatchStart(text, +q(".abt-wevery", f).value, q(".abt-wmode", f).value === "1")) || []; } catch (x) { say(String(x && x.message || x), "error"); }
        paintWatch();
      };
      q(".abt-wcancel", f).onclick = () => { watchEdit = false; paintWatch(); };
      if (focus) setTimeout(() => { const i = q(".abt-wtext", f); if (i) { i.focus(); i.select(); } }, 0);
    }
    const stop = q(".abt-wstop", bar);
    if (stop) stop.onclick = async () => { try { watches = (await api().BrowserWatchStop(s.current)) || []; } catch (e) {} paintWatch(); };
    const edit = q(".abt-wedit", bar) || q(".abt-wagain", bar);
    if (edit) edit.onclick = () => { watchEdit = true; paintWatch(true); };
  }
  async function loadWatches() {
    try { if (api().BrowserWatches) watches = (await api().BrowserWatches()) || []; } catch (e) {}
    paintWatch();
  }
  if (typeof on === "function") on("browser_watch", list => { watches = Array.isArray(list) ? list : []; paintWatch(); });

  // ---------- wiring ----------
  function wire(el, hooks) {
    H = hooks;
    closeMenu(); closeSheet();
    drawerOn = false; stillN = 0; stillEl = null; watchEdit = false; lastCur = "";
    const more = q(".ab-more", el), all = q(".ab-alltabs", el);
    if (more) more.onclick = e => { e.stopPropagation(); pageMenu(more); };
    if (all) all.onclick = () => tabsSheet();
    loadWatches();
    clearInterval(watchTick);
    watchTick = setInterval(() => { if (live() && watches.some(w => w.active)) { const b = q(".ab-watch", host()); if (b) b._html = ""; paintWatch(); } }, 20000); // "last checked" stays true
  }
  function state(s) {
    if (!live()) return;
    const root = host();
    const all = q(".ab-alltabs", root), n = (s.tabs || []).length;
    if (all) {
      all.hidden = n < 2;
      const c = q(".ab-alln", all); if (c && c.textContent !== String(n)) c.textContent = String(n);
      all.title = `All tabs (${n})`;
    }
    const more = q(".ab-more", root); if (more) more.disabled = false;
    paintWatch();
    placeDrawer();
    if (drawerOn && s.url !== drawerURL) { mediaPick.clear(); loadMedia(true); }
  }

  return { wire, state, newTabMenu, pageMenu, tabsSheet, profilesSheet, openDrawer, closeDrawer, readSheet, netSheet, screenshot, _md: mdHTML };
})();
window.ArgusBrowserTools = ArgusBrowserTools;
