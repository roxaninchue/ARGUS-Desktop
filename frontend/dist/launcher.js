// Launcher search (OS shell plan step 5, docs/design/OS-SHELL-PLAN.md). Desktop mode only.
// Super/Ctrl+Space or the ARGUS mark on the rail opens a search pill over the desktop that finds:
//   apps (every view: Terminal, Files, Settings…), features (settings pages and actions such as "change wallpaper" or
//   "add account"), and chats, by title and by what was said in them (SearchHistory).
// Enter opens the top result; arrows move. With no match the only row is "Ask ARGUS", which sends the query as a new
// message in Chat. Cheap by design: the chat list is read once per opening, message search is debounced and drops
// stale answers, and each keystroke draws at most ~20 rows in one innerHTML.
const ArgusLauncher = (() => {
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  const on = () => !!(window.ArgusOS && ArgusOS.isOn());
  // Icon names from ArgusViews are the app's own short names (sliders, chart, book): map them, then fall back.
  const ALIAS = { sliders: "sliders-horizontal", chart: "chart-column", book: "book-open", type: "palette", maximize: "monitor", "message-square": "message-circle", archive: "history", "key-round": "key", circle: "layers" };
  const svg = n => {
    if (!(window.Lucide && Lucide.svg)) return "";
    for (const k of [n, ALIAS[n], "layers"]) if (k && Lucide.has(k)) return Lucide.svg(k, "i sm");
    return "";
  };
  const E = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const NAME = () => (window.BrandName && BrandName.NAME) || "Argus";
  const PER = 5; // rows per section

  // Features: settings pages and actions, with the words people search for them by.
  const FEATURES = [
    { name: "Change wallpaper", icon: "image", kw: "look earth background theme appearance desktop", run: () => show("settings", "appearance") },
    { name: "Browse wallpapers", icon: "image", kw: "wallpapers backgrounds originals extensions store", run: () => show("store", "wallpapers") },
    { name: "Extensions", icon: "blocks", kw: "app store add features install remove plugins apps", run: () => show("store") },
    { name: "Dark or light mode", icon: "moon", kw: "theme appearance night", run: () => show("settings", "appearance") },
    { name: "Text size", icon: "type", kw: "font zoom bigger smaller appearance", run: () => show("settings", "appearance") },
    { name: "Add account", icon: "key-round", kw: "connect login sign in connector oauth", run: () => show("accounts") },
    { name: "Add an MCP server", icon: "plug", kw: "mcp tools server connector", run: () => show("mcp") },
    { name: "Add a provider key", icon: "key", kw: "api key openai anthropic provider", run: () => show("settings", "providers") },
    { name: "Choose a model", icon: "layers", kw: "models llm gpt claude gemma", run: () => show("settings", "models") },
    { name: "Usage and cost", icon: "chart-column", kw: "tokens spend billing", run: () => show("settings", "usage") },
    { name: "Behaviour", icon: "sliders-horizontal", kw: "approvals autonomy settings", run: () => show("settings", "behaviour") },
    { name: "Memory settings", icon: "brain", kw: "remember forget", run: () => show("settings", "memory") },
    { name: "Skills", icon: "book-open", kw: "skill learned bundled", run: () => show("settings", "skills") },
    { name: "This computer", icon: "cpu", kw: "pc system hardware hotkey autostart desktop mode", run: () => show("settings", "computer") },
    { name: "Check for updates", icon: "download", kw: "update version upgrade", run: () => show("settings", "updates") },
    { name: "New chat", icon: "square-pen", kw: "conversation start", run: () => { openMain(); if (typeof newChat === "function") newChat(); else if (window.Shell) Shell.go("chat"); } },
    { name: "Search messages", icon: "history", kw: "history find said", run: () => { openMain(); show("history"); } },
    { name: "Notifications", icon: "bell", kw: "alerts history recent", run: () => window.ArgusNotes && ArgusNotes.open() },
    { name: "Notification settings", icon: "bell", kw: "quiet hours alerts proactive", run: () => show("settings", "notifications") },
    { name: "Fullscreen", icon: "maximize-2", kw: "f11 full screen", run: () => API().ToggleFullscreen && API().ToggleFullscreen() },
    { name: "Shut down", icon: "power", kw: "quit exit close stop power off turn off", run: () => window.ArgusOSWin ? ArgusOSWin.shutdown() : (API().QuitApp && API().QuitApp()) },
    { name: "Switch user", icon: "users", kw: "account profile power sign out", run: () => window.Users && Users.switchUser && Users.switchUser() },
  ];
  const openMain = () => { const W = window.ArgusWM; if (!W) return; if (!W.isOpen("main")) W.open("main"); else W.focus("main"); }; // in front of an app window too
  const goChat = () => { openMain(); if (window.Shell && Shell.go) Shell.go("chat"); else show("work"); };

  function apps() {
    const list = [{ id: "chat", name: "Chat", icon: "message-circle", desc: "Your conversation", run: goChat }];
    (window.ArgusViews ? ArgusViews.LIST : []).forEach(v => list.push({ id: v.id, name: v.name, icon: v.icon, desc: v.desc, run: () => { if (!(window.AppWin && AppWin.handles(v.id))) openMain(); v.open(); } }));
    return list;
  }

  // 3: the name starts with the query; 2: a word in it does; 1: it's in the name or the keywords. All words must hit.
  function score(q, name, extra) {
    const n = name.toLowerCase(), all = n + " " + (extra || "").toLowerCase();
    let s = 0;
    for (const w of q.split(/\s+/)) {
      if (!w) continue;
      if (n.startsWith(w)) s += 3; else if (new RegExp("\\b" + w.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")).test(n)) s += 2; else if (all.includes(w)) s += 1; else return 0;
    }
    return s;
  }
  const rank = (q, list, key) => list.map(x => [score(q, x.name, key(x)), x]).filter(a => a[0] > 0).sort((a, b) => b[0] - a[0]).slice(0, PER).map(a => a[1]);

  let el = null, inp = null, out = null, rows = [], sel = 0, chats = [], hits = [], seq = 0, timer = 0;

  function build() {
    if (el) return;
    el = document.createElement("div"); el.id = "osLaunch"; el.hidden = true;
    el.innerHTML = `<div class="ol-box" role="dialog" aria-label="Search"><div class="ol-pill">${svg("search")}<input type="text" class="ol-in" role="combobox" aria-expanded="true" aria-autocomplete="list" aria-controls="olList" placeholder="Search apps, settings and chats" aria-label="Search apps, settings and chats" autocomplete="off" spellcheck="false"><kbd class="kbd">Esc</kbd></div><div class="ol-out" id="olList" role="listbox" aria-label="Results"></div></div>`;
    document.body.append(el);
    inp = el.querySelector(".ol-in"); out = el.querySelector(".ol-out");
    el.addEventListener("pointerdown", e => { if (e.target === el) close(); });
    inp.addEventListener("input", () => { sel = 0; hits = []; paint(); messages(); });
    inp.addEventListener("keydown", e => {
      if (e.key === "Escape") { e.preventDefault(); close(); }
      else if (e.key === "ArrowDown" || e.key === "ArrowUp") { e.preventDefault(); move(e.key === "ArrowDown" ? 1 : -1); }
      else if (e.key === "Enter") { e.preventDefault(); run(sel); }
    });
    out.addEventListener("click", e => { const r = e.target.closest("[data-i]"); if (r) run(+r.dataset.i); });
    out.addEventListener("pointermove", e => { const r = e.target.closest("[data-i]"); if (r && +r.dataset.i !== sel) { sel = +r.dataset.i; mark(); } });
  }

  // Message search runs after typing pauses; an answer for an older query is dropped.
  function messages() {
    clearTimeout(timer);
    const q = inp.value.trim(), my = ++seq;
    if (q.length < 2 || !API().SearchHistory) return;
    timer = setTimeout(async () => {
      let r = [];
      try { r = (await API().SearchHistory(q)) || []; } catch (e) {}
      if (my !== seq || el.hidden) return;
      // The same line said twice (a repeated answer) shows once.
      const seen = new Set();
      hits = r.filter(x => { const k = x.conv + "\u0000" + x.snippet; return !seen.has(k) && seen.add(k); }).slice(0, PER); paint();
    }, 160);
  }

  function paint() {
    const q = inp.value.trim().toLowerCase();
    rows = [];
    const sec = (title, list) => { if (list.length) rows.push({ head: title }, ...list); };
    if (!q) {
      sec("Apps", apps().slice(0, 8));
    } else {
      sec("Apps", rank(q, apps(), a => a.desc));
      sec("Settings and actions", rank(q, FEATURES, f => f.kw));
      sec("Chats", rank(q, chats, c => "").map(c => ({ ...c, desc: "Chat" + (c.when ? " · " + c.when : "") })));
      sec("In messages", hits.map(x => ({
        // plain text, not markdown
        name: (x.snippet || "").replace(/[`*_#>]+/g, "").replace(/\s+/g, " ").trim(), icon: "message-square",
        desc: (x.role === "user" ? "You" : NAME()) + " · " + (x.conv === "main" ? "Chat" : (x.title || "Earlier chat")),
        run: () => { openMain(); if (x.conv === "main" && window.OneChat && OneChat.jumpTo) OneChat.jumpTo(x.index, x.chat); else show("archive", x.conv); },
      })));
      // Ask ARGUS: the top row when nothing matched, the last one otherwise.
      const ask = { name: "Ask " + NAME().toUpperCase() + ": " + inp.value.trim(), icon: "sparkles", desc: "Start a chat with this", ask: true, run: () => askArgus(inp.value.trim()) };
      if (!rows.length) rows.push(ask); else rows.push({ head: "" }, ask);
    }
    const pick = rows.map((r, i) => r.head === undefined ? i : -1).filter(i => i >= 0);
    if (!pick.includes(sel)) sel = pick[0] ?? 0;
    out.innerHTML = rows.map((r, i) => r.head !== undefined
      ? (r.head ? `<div class="ol-h">${E(r.head)}</div>` : `<div class="ol-sep"></div>`)
      : `<div class="ol-r${r.ask ? " ol-ask" : ""}" role="option" id="olR${i}" data-i="${i}"><span class="ol-ic">${svg(r.icon || "circle")}</span><span class="ol-t">${E(r.name)}</span><span class="ol-d">${E(r.desc || "")}</span></div>`).join("");
    mark();
  }
  function mark() {
    let cur = "";
    out.querySelectorAll(".ol-r").forEach(r => { const on = +r.dataset.i === sel; r.classList.toggle("on", on); r.setAttribute("aria-selected", on ? "true" : "false"); if (on) { cur = r.id; if (r.scrollIntoView) r.scrollIntoView({ block: "nearest" }); } });
    // Focus stays in the input; a screen reader follows the selected row through aria-activedescendant.
    if (cur) inp.setAttribute("aria-activedescendant", cur); else inp.removeAttribute("aria-activedescendant");
  }
  function move(d) {
    const pick = rows.map((r, i) => r.head === undefined ? i : -1).filter(i => i >= 0);
    if (!pick.length) return;
    const at = pick.indexOf(sel);
    sel = pick[(at + d + pick.length) % pick.length]; mark();
  }
  function run(i) {
    const r = rows[i]; if (!r || r.head !== undefined) return;
    close(); try { r.run(); } catch (e) { console.error("launcher", e); }
  }

  // Send the query to the chat as a new message (the composer's own submit, so attachments and commands behave).
  function askArgus(q) {
    if (!q) return;
    goChat();
    setTimeout(() => {
      const i = document.getElementById("input"); if (!i) return;
      i.value = q;
      if (typeof submit === "function") submit(); else i.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
    }, 0);
  }

  async function open(q) {
    if (!on()) { if (window.Shell && Shell.search) Shell.search(); return; }
    build();
    el.hidden = false; document.documentElement.classList.add("ol-open");
    inp.value = q || ""; sel = 0; hits = []; paint(); inp.focus(); inp.select();
    window.dispatchEvent(new Event("argus-wm-move")); // the native browser page hides under the launcher (browser.js)
    try {
      const [list, arch] = await Promise.all([API().Conversations ? API().Conversations("") : [], API().ArchivedConversations ? API().ArchivedConversations() : []]);
      chats = [
        ...(list || []).filter(c => c.id !== "main").map(c => ({ name: c.title || "Untitled", icon: "message-circle", when: c.updated, run: () => { openMain(); if (typeof openChat === "function") openChat(c.id); } })),
        ...(arch || []).map(c => ({ name: c.title || "Untitled", icon: "archive", when: c.updated, run: () => show("archive", c.id) })),
      ];
      // One title can be both a recent chat and an earlier one: keep the first.
      const seen = new Set(); chats = chats.filter(c => !seen.has(c.name) && seen.add(c.name));
      if (!el.hidden && inp.value.trim()) paint();
    } catch (e) { chats = []; }
  }
  function close() {
    if (!el || el.hidden) return;
    el.hidden = true; document.documentElement.classList.remove("ol-open");
    clearTimeout(timer); seq++;
    window.dispatchEvent(new Event("argus-wm-move"));
  }
  const toggle = () => (el && !el.hidden ? close() : open());

  // Super+Space / Ctrl+Space. Capture phase, so the composer and the terminal don't take it first.
  window.addEventListener("keydown", e => {
    if (!on() || e.code !== "Space" && e.key !== " ") return;
    if (!(e.ctrlKey || e.metaKey) || e.altKey || e.shiftKey) return;
    e.preventDefault(); e.stopPropagation(); toggle();
  }, true);

  return { open, close, toggle, get isOpen() { return !!(el && !el.hidden); }, FEATURES };
})();
window.ArgusLauncher = ArgusLauncher;
