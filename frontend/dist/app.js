// Argus Desktop UI. Talks to Go through window.go.main.App and Wails events.
const API = () => window.go.main.App;
// Startup timing (ARGUS_STARTUP_TRACE, startup_trace.go): a no-op unless the backend records it.
const startupMark = n => { try { const a = window.go && window.go.main && window.go.main.App; if (a && a.StartupMark) a.StartupMark(n); } catch (e) {} };
startupMark("js_start");
// perf (Dec 2026): ask for the first State while the rest of the scripts load; boot() takes this answer.
let statePrefetch = null;
try { if (window.go && window.go.main && window.go.main.App) statePrefetch = window.go.main.App.State().catch(() => null); } catch (e) { statePrefetch = null; }
const on = (ev, fn) => window.runtime.EventsOn(ev, fn);
const $ = (s, el = document) => el.querySelector(s);
const $$ = (s, el = document) => [...el.querySelectorAll(s)];
const h = (tag, cls, html) => { const e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; };
const esc = s => MD.esc(String(s ?? ""));
const pad = n => String(n).padStart(2, "0");
const base = p => (p || "").split(/[\\/]/).filter(Boolean).pop() || p;
const sleep = ms => new Promise(r => setTimeout(r, ms));

// Line icons (16px grid, square caps), used across the app.
const IC = {
  plus: '<path d="M8 3v10M3 8h10"/>', x: '<path d="m4 4 8 8M12 4l-8 8"/>', check: '<path d="m3 8.5 3 3 7-7"/>',
  chev: '<path d="m6 4 4 4-4 4"/>', down: '<path d="m4.5 6.5 3.5 3.5 3.5-3.5"/>', up: '<path d="m4.5 9.5 3.5-3.5 3.5 3.5"/>',
  desktop: '<rect x="1.5" y="2.5" width="13" height="8.5"/><path d="M5.5 13.5h5M8 11v2.5"/>', tablet: '<rect x="3" y="1.5" width="10" height="13"/><path d="M7 12.5h2"/>',
  phone: '<rect x="4.5" y="1.5" width="7" height="13"/><path d="M7.25 12.5h1.5"/>', sun: '<circle cx="8" cy="8" r="2.75"/><path d="M8 1.5v1.5M8 13v1.5M1.5 8H3M13 8h1.5M3.4 3.4l1 1M11.6 11.6l1 1M3.4 12.6l1-1M11.6 4.4l1-1"/>',
  moon: '<path d="M13 9.5A5.5 5.5 0 0 1 6.5 3a5.5 5.5 0 1 0 6.5 6.5z"/>', cursor: '<path d="m3 2.5 9.5 4-4 1.5-1.5 4z"/>',
  open: '<path d="M9 2.5h4.5V7M13.5 2.5 7.5 8.5M11.5 9.5v4h-9v-9h4"/>', file: '<path d="M3.5 1.5h6l3 3v10h-9z"/><path d="M9.5 1.5v3h3"/>',
  globe: '<circle cx="8" cy="8" r="6"/><path d="M2 8h12M8 2c2 2 2 10 0 12M8 2c-2 2-2 10 0 12"/>', clock: '<circle cx="8" cy="8" r="6"/><path d="M8 4.5V8l2.5 1.5"/>',
  sparks: '<path d="M8 1.5v4M8 10.5v4M1.5 8h4M10.5 8h4"/>', retry: '<path d="M13 3.5v3h-3"/><path d="M12.6 6.5A5 5 0 1 0 13 9"/>',
  copy: '<rect x="5" y="5" width="8.5" height="8.5"/><path d="M3 10.5H2.5v-8h8V3"/>', send: '<path d="M8 13V3M3.5 7.5 8 3l4.5 4.5"/>', stop: '<rect x="4" y="4" width="8" height="8" rx="2"/>',
  layers: '<path d="m8 2 6 3.5-6 3.5-6-3.5z"/><path d="m2 9 6 3.5L14 9"/>', key: '<circle cx="5" cy="10.5" r="2.5"/><path d="m7 8.5 6-6M11 4.5l1.5 1.5"/>',
  chart: '<path d="M2.5 13.5h11M4.5 11V8M8 11V4.5M11.5 11V6.5"/>', sliders: '<path d="M2.5 4.5h6M11.5 4.5h2M2.5 11.5h2M7.5 11.5h6"/><rect x="8.5" y="3" width="3" height="3"/><rect x="4.5" y="10" width="3" height="3"/>',
  palette: '<rect x="2.5" y="2.5" width="11" height="11"/><path d="M2.5 8h11M8 2.5v11"/>', brain: '<path d="M4 3.5h8v9H4z"/><path d="M6.5 6h3M6.5 8.5h3M6.5 11h1.5"/>',
  book: '<path d="M3 2.5h8.5v11H3zM5.5 2.5v11"/>', cpu: '<rect x="4" y="4" width="8" height="8"/><path d="M6 1.5v2.5M10 1.5v2.5M6 12v2.5M10 12v2.5M1.5 6H4M1.5 10H4M12 6h2.5M12 10h2.5"/>',
  dl: '<path d="M8 2v8.5M4.5 7 8 10.5 11.5 7M2.5 13.5h11"/>',
  grow: '<path d="M9.5 2.5h4v4M13.5 2.5 9.5 6.5M6.5 13.5h-4v-4M2.5 13.5l4-4"/>', shrink: '<path d="M13.5 6.5h-4v-4M9.5 6.5l4-4M2.5 9.5h4v4M6.5 9.5l-4 4"/>', trash: '<path d="M2.5 4.5h11M6 4.5V2.5h4v2M4 4.5l.7 9h6.6l.7-9"/>', ext: '<path d="M9 2.5h4.5V7M13.5 2.5 7.5 8.5"/>',
};
Lucide.fix(IC); // v0.23: Lucide glyphs, like Argus Mobile (lucide.js)
const icon = (n, cls = "i") => `<svg class="${cls}" viewBox="0 0 16 16">${IC[n] || ""}</svg>`;

let S = null;          // State from Go
let view = "work";     // current main view
let tab = "work";      // last chat tab: work | design
let busy = false;
let current = null;    // the Argus turn being streamed
let convId = "";
let attachments = [];  // @ files for the next message
let pane = null;       // the chat pane (log + composer), moved between Work and Design

// ---------- theme ----------
let sysDark = null;
function readSystemDark() {
  try { const f = window.go && window.go.main && window.go.main.App && window.go.main.App.SystemDark; if (f) f().then(r => { if (r && r.known) { sysDark = !!r.dark; applyTheme(); } }, () => {}); } catch (e) {}
}
function applyTheme() {
  const t = S?.prefs?.theme || "system";
  // On Linux Argus tells pages to load light, which also lightens this window's own media query; sysDark is what
  // the desktop really asked for (App.SystemDark), when Go knows it.
  const sys = sysDark !== null ? sysDark : matchMedia("(prefers-color-scheme: dark)").matches;
  const dark = t === "dark" || (t === "system" && sys);
  document.documentElement.dataset.theme = dark ? "dark" : "light";
}
matchMedia("(prefers-color-scheme: dark)").addEventListener("change", () => { applyTheme(); readSystemDark(); });
setTimeout(readSystemDark, 1500); setTimeout(readSystemDark, 6000); // after hostTune (OnDomReady) has looked

// ---------- boot ----------
async function boot() {
  if (statePrefetch) { S = await statePrefetch; statePrefetch = null; }
  // Go's startup runs alongside page load, so keep asking until the backend answers.
  for (let i = 0; i < 40 && !S; i++) {
    try { S = await API().State(); } catch (e) { await sleep(250); }
  }
  if (!S) { $("#view").innerHTML = ('<div class="page"><div class="col"><div class="label acc">' + BrandName.NAME + '</div><h1>' + BrandName.NAME + ' couldn\'t start.</h1><p class="lead">The app\'s backend didn\'t answer. Quit ' + BrandName.NAME + ' and open it again.</p></div></div>'); if (API().PageReady) API().PageReady(); return; }
  applyTheme();
  $("#ver").textContent = S.version || "";
  pane = buildPane();
  setupFrame();
  setFolder(S.prefs.folder);
  setModel(S.model, S.selection);
  await refreshSide();
  hero();
  if (window.OneChat) await OneChat.boot(); // v0.19: one infinite chat + Home tab (onechat.js)
  else { show("work"); if (oneMind() && API().OpenMain) { const c = await API().OpenMain(); convId = "main"; if (c && c.messages && c.messages.length) { const lt = loadConv(c); if (c.running) resumeLive(lt); } } }
  if (window.Onboard && Onboard.shouldOpen(S)) show("setup"); // first run, or still no model
  setInterval(() => { if (!document.hidden) refreshJobCount(); }, 4000);   // v0.23.1: no IPC while the window is hidden
  if (window.refreshConnCount) refreshConnCount(S.connected);
  startupMark("boot_done");
  if (API().PageReady) API().PageReady(); // the backend starts the work that waited for the first paint (startup_defer.go)
  if (!S.prefs.no_update_check) setTimeout(() => checkUpdate(true), 3000);
  // v0.19.3: Argus can stay open for days, so look again once a day (quietly when offline).
  setInterval(() => { if (!S.prefs.no_update_check) checkUpdate(true); }, 864e5);
}

async function refreshState() { S = await API().State(); setModel(S.model, S.selection); return S; }

// ---------- updates ----------
let UPD = null;          // last CheckUpdate result
let updBusy = false;
const updText = t => $$(".updstatus").forEach(e => e.textContent = t);
// Update errors from update.go may carry technical details after "\n\nDetails: ".
const updSplit = err => { const s = String(err || ""), i = s.indexOf("\n\nDetails: "); return i < 0 ? [s, ""] : [s.slice(0, i), s.slice(i + 11)]; };
const updDetails = d => d ? `<details class="upddetails"><summary class="small sub">Details</summary><div class="small sub mono" style="margin-top:4px;word-break:break-all">${esc(d)}</div></details>` : "";
const updError = err => { const [m, d] = updSplit(err); $$(".updstatus").forEach(e => e.innerHTML = esc(m) + updDetails(d)); };
on("update", p => updText(p.text || ""));

async function checkUpdate(auto) {
  let u = null;
  try { u = await API().CheckUpdate(); } catch (e) { u = { error: String(e) }; }
  if (!u || typeof u !== "object") return null;
  UPD = u;
  $("#updCount").textContent = u.available && !u.skipped ? "NEW" : "";
  updPill(u);
  if (auto && u.available && !u.skipped && S.setup_done) updateCard();
  return u;
}

// "Update available" pill in the top bar (v0.19.3): stays visible on every view until the
// update is installed or skipped. A check that failed (offline) changes nothing.
function updPill(u) {
  if (!u || u.error) return;
  let b = $("#updPill");
  if (!(u.available && !u.skipped)) { if (b) b.remove(); return; }
  if (!b) {
    b = h("button", "chip updpill", `<span class="dot"></span><span>Update available</span>`); b.id = "updPill";
    b.onclick = () => { if (typeof show === "function") show("work"); setTimeout(() => { updateCard(); const c = $("#log .col .updcard", pane); if (c) c.scrollIntoView({ block: "nearest" }); }, 60); };
    const at = $("#routerBtn"); if (at) at.before(b); else $("#top").append(b);
  }
  b.title = `${BrandName.NAME} ${u.latest} is out. You have ${u.current}.`;
}

function updateCard() {
  const u = UPD; if (!u || $("#log .col .updcard", pane)) return;
  const card = h("div", "card confirm updcard", `<div class="title"><span class="label acc">Update ready</span></div>
    <div>${BrandName.NAME} <span class="mono ink">${esc(u.latest)}</span> is out. You have <span class="mono">${esc(u.current)}</span>.</div>
    <div class="sub small" style="margin-top:4px">${esc(u.method || "")}</div><div class="label weak updstatus" style="margin-top:8px"></div>
    <div class="actions"><button class="btn accent sm yes">${u.can_auto ? "Update now" : "Open downloads page"}</button><button class="btn line sm no">Later</button><button class="btn ghost sm skip">Skip this version</button></div>`);
  card.querySelector(".yes").onclick = () => { if (!u.can_auto) return API().OpenURL(u.page); ArgusMotion.dismiss(card); SelfUpdate.run(); };
  card.querySelector(".no").onclick = () => ArgusMotion.dismiss(card);
  card.querySelector(".skip").onclick = async () => { await API().SkipUpdate(u.latest); UPD.skipped = true; $("#updCount").textContent = ""; updPill(UPD); ArgusMotion.dismiss(card); };
  $("#log .col", pane).append(card); ArgusMotion.grow(card); scrollDown(true);
}

async function installUpdate(box) {
  if (updBusy || busy) { updText(busy ? "Finish or stop the current task first." : "Already updating…"); return; }
  updBusy = true;
  box.querySelectorAll("button").forEach(b => b.disabled = true);
  updText("Starting the download…");
  let err = "";
  try { err = await API().InstallUpdate(); } catch (e) { err = String(e); }
  if (err) { updError(err); box.querySelectorAll("button").forEach(b => b.disabled = false); updBusy = false; }
}

// ---------- top bar ----------
// 0.33.1: one way to write the working folder (~/Projects) and one place that paints it. The top bar,
// the composer's folder chip, Home's chip and the Files view all show the same words, and they all
// follow the backend's "folder" event, so a change made anywhere shows everywhere.
function folderShort(path) {
  const home = S && S.info ? S.info.home : "";
  let p = path || "";
  if (home && (p === home || p.startsWith(home + "/") || p.startsWith(home + "\\"))) p = "~" + p.slice(home.length);
  return p || "~";
}
function setFolder(path) {
  if (path && S && S.prefs) S.prefs.folder = path;
  const full = (S && S.prefs && S.prefs.folder) || path || "";
  const el = $("#folderName"); if (el) el.textContent = folderShort(full);
  const btn = $("#folder"); if (btn) btn.title = (full || "~") + " · change the folder " + BrandName.NAME + " works in";
  if (window.ComputerUse && ComputerUse.folderChanged) ComputerUse.folderChanged(full);
  document.dispatchEvent(new CustomEvent("argus:folder", { detail: full }));
}
// The one folder picker: Argus's own file manager (the native dialog stays a button inside it).
async function pickWorkingFolder(title) {
  const d = window.FileManager ? await FileManager.pickFolder({ title: title || "Open a project folder" }) : await API().PickFolder();
  if (d) { setFolder(d); filesCache = null; filesAt = 0; }
  return d || "";
}
on("folder", d => { if (d && S && S.prefs) { const moved = S.prefs.folder !== d; setFolder(d); if (moved) { filesCache = null; filesAt = 0; } } });
// The chip shows the model that answered last, or the default before any answer.
function setModel(label, sel) {
  if (sel) S.selection = sel;
  if (label && window.CloudModels && CloudModels.on()) label = (BrandName.NAME + " Cloud"); // never a provider or model (v0.19.1)
  if (label && window.PRIVACY) label = PRIVACY.route(label); // 0.19.16: nor with your own keys, unless the developer flag is on
  const t = $("#routeText"); if (!t) return;
  t.textContent = label || (S.selection && S.selection.auto ? "Auto · add a model" : "No model");
  $("#routeDot").className = "dot" + (label ? "" : " off");
  $("#route").title = (S.selection && S.selection.auto ? "Auto (free routing)" : "Default: " + (window.PRIVACY ? PRIVACY.route(S.selection?.label || "") : (S.selection?.label || ""))) + " · click to switch";
}

$("#folder").onclick = () => pickWorkingFolder("Open a project folder");
$("#route").onclick = e => { e.stopPropagation(); modelPopover($("#route")); };
[["#newChat", () => newChat()], ["#newProject", () => newProject()]].forEach(([s, f]) => { const b = $(s); if (b) b.onclick = f; }); // v0.19: no sidebar
$$(".nav").forEach(b => b.onclick = () => show(b.dataset.view));
$$("#tabs button").forEach(b => b.onclick = () => show(b.dataset.tab));
addEventListener("keydown", e => {
  if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "n") { e.preventDefault(); newChat(); }
  if ((e.ctrlKey || e.metaKey) && e.key === ",") { e.preventDefault(); show("settings"); }
  if (e.key === "Escape") closePop();
});

// Leaving a chat mid-answer: the answer keeps running in Go (sessions.go) and saves into
// its own chat; the sidebar shows it working, and opening it again picks it back up.
function leaveTurn() {
  if (!busy && !current) return;
  thinking(false); current = null; setBusy(false);
}
let LIVE = new Set(); // chats whose answer is running
function markLive() { $$("#chats .chat[data-id]").forEach(b => b.classList.toggle("live", LIVE.has(b.dataset.id))); }
on("live", ids => { LIVE = new Set(ids || []); markLive(); });

// One mind (v0.16): Chat mode has one continuous conversation. "New chat" there starts a
// fresh context instead; projects keep their own chats.
const oneMind = () => !(S && S.project);
async function clearContext() {
  if (!API().ClearContext) return;
  await API().ClearContext();
  if (view !== "work" && view !== "design") show("work");
  const col = $("#log .col", pane);
  if (col && col.children.length && !$(".hero", col)) {
    col.append(h("div", "ctxsep", `<span class="label">Fresh context</span><span class="d">${BrandName.NAME} looks older things up from memory</span>`));
    scrollDown(true);
  }
  if (window.Bubbles && Bubbles.clearQuote) Bubbles.clearQuote();
  $("#input").focus();
}
async function newChat() {
  if (oneMind()) return window.Chats ? Chats.newChat() : clearContext(); // 0.28.0: a new chat (chats.js)
  leaveTurn();
  if (window.Bubbles && Bubbles.clearQuote) Bubbles.clearQuote();
  await API().NewConversation(); convId = ""; attachments = []; ATT = []; drawAttach();
  hero(); show(tab === "design" ? "design" : "work"); refreshSide();
}

// Links open in Argus's browser beside the chat (0.24.5) on Ctrl/Cmd+click (12 Dec 2026: "make ctrl + click open
// the link rather than just click or double so I can copy or highlight it"); Ctrl/Cmd+Shift+click opens your own
// browser. A plain click or drag on a link selects its text, like the words around it. Code copy; step toggles.
// screenFull(card): a screen card's screenshot over the whole window, with its title, Watch live and a close button;
// Escape, the close button or a click outside the picture closes it.
function screenFull(card) {
  const img = card && card.querySelector("img.rsimg"); if (!img) return;
  document.querySelector(".rsfs")?.remove();
  const t = card.querySelector(".rstitle")?.textContent || "Screen", live = card.querySelector(".rslive")?.dataset.live || "";
  const esc = s => String(s).replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const ic = (n, f) => window.Lucide && Lucide.svg ? Lucide.svg(n, "i sm") : f;
  const o = document.createElement("div");
  o.className = "rsfs"; o.setAttribute("role", "dialog"); o.setAttribute("aria-modal", "true"); o.setAttribute("aria-label", t);
  o.innerHTML = `<div class="rsfs-bar"><span class="rsfs-t">${ic("monitor", "")}<span>${esc(t)}</span></span>${live ? `<button type="button" class="btn ghost xs rsfs-live">Watch live</button>` : ""}<button type="button" class="rsfs-x" title="Close (Esc)" aria-label="Close">${ic("x", "×")}</button></div><div class="rsfs-stage"><img alt="${esc(t)}" src="${esc(img.getAttribute("src"))}"></div>`;
  const prev = document.activeElement;
  const close = () => { o.remove(); document.removeEventListener("keydown", key, true); if (prev && prev.focus) prev.focus(); };
  const key = ev => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); close(); } };
  o.addEventListener("click", ev => {
    if (ev.target.closest(".rsfs-live")) { if (window.ArgusBrowser && ArgusBrowser.open) ArgusBrowser.open(live); else API().OpenURL(live); close(); return; }
    if (ev.target.closest(".rsfs-x") || !ev.target.closest("img, .rsfs-bar")) close();
  });
  document.addEventListener("keydown", key, true);
  document.body.append(o);
  o.querySelector(".rsfs-x").focus();
}
document.addEventListener("click", e => {
  // Dec 2026: a file card in a reply (md.js) opens the file with this computer's app; Alt/Option-click shows it in its folder.
  // A screen card's screenshot (md.js, show_screen) opens full screen from its expand button or a click on it.
  const sf = e.target.closest && e.target.closest(".rscreen .rsfull, .rscreen img.rsimg");
  if (sf) { e.preventDefault(); screenFull(sf.closest(".rscreen")); return; }
  // A screen card's Watch live (md.js, show_screen) opens the live view in Argus's own browser.
  const sl = e.target.closest && e.target.closest(".rscreen .rslive[data-live]");
  if (sl) {
    e.preventDefault();
    const u = sl.dataset.live;
    if (/^https?:\/\//i.test(u || "")) { if (window.ArgusBrowser && ArgusBrowser.open) ArgusBrowser.open(u); else API().OpenURL(u); }
    return;
  }
  const rf = e.target.closest && e.target.closest("a.rfile[data-file]");
  if (rf) { e.preventDefault(); openReplyFile(rf, e.altKey); return; }
  const a = e.target.closest("a[data-href]");
  if (a && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    const u = a.dataset.href;
    const own = e.shiftKey || !/^https?:\/\//i.test(u || "") || !window.ArgusBrowser || !(window.go && window.go.main && window.go.main.App && window.go.main.App.BrowserOpen);
    if (own) API().OpenURL(u); else ArgusBrowser.open(u);
  }
  const c = e.target.closest(".copy");
  if (c) {
    navigator.clipboard.writeText(c.closest(".code").querySelector("pre").textContent);
    const prev = c.innerHTML, prevTitle = c.title || "Copy code";
    c.classList.add("copied"); c.title = "Copied"; c.innerHTML = Lucide.svg("check", "i sm");
    clearTimeout(c._cpT);
    c._cpT = setTimeout(() => { c.classList.remove("copied"); c.title = prevTitle; c.innerHTML = prev; }, 1200);
  }
  const st = e.target.closest(".step .head");
  if (st) st.setAttribute("aria-expanded", st.parentElement.classList.toggle("open"));
  // 0.40 (the owner: "clicking views doesn't open views"): a menu row's click can redraw the menu before this runs (Views
  // opens its list in a microtask), which detaches the clicked row, so closest() found nothing and the new list closed at
  // once. The event's path is fixed when it is dispatched, so test that instead.
  const path = e.composedPath ? e.composedPath() : [];
  const inside = sel => path.some(n => n && n.matches && n.matches(sel)) || !!(e.target.closest && e.target.closest(sel));
  if (!inside("#menu") && !inside("#plus")) closeMenu();
  if (!inside(".pop") && !inside("#route") && !inside("[data-pop]")) closePop();
});

async function openReplyFile(el, reveal) {
  // Dec 2026: a click opens the file in Argus's own viewer (viewer.js); Alt/Option-click still shows it in its folder,
  // and the viewer has "Open with app".
  if (!reveal && window.ArgusViewer && typeof API().ViewerOpenReply === "function") {
    const f = await ArgusViewer.openReply(el.dataset.file);
    const why = f && f.kind === "error" ? f.error || "" : "";
    el.classList.toggle("gone", !!why);
    if (why) el.title = why;
    return;
  }
  const api = API(), fn = reveal ? api.RevealReplyFile : api.OpenReplyFile;
  if (typeof fn !== "function") return;
  let why = "";
  try { why = await fn(el.dataset.file); } catch (err) { why = String(err && err.message || err); }
  el.classList.toggle("gone", !!why);
  if (why) el.title = why;
}

// Holding Ctrl/Cmd shows links as clickable (html.link-mod); without it they read as text you can select.
const linkMod = on => document.documentElement.classList.toggle("link-mod", !!on);
addEventListener("keydown", e => linkMod(e.ctrlKey || e.metaKey), true);
addEventListener("keyup", e => linkMod(e.ctrlKey || e.metaKey), true);
addEventListener("blur", () => linkMod(false));
document.addEventListener("mouseover", e => { const a = e.target.closest && e.target.closest("a[data-href]"); if (a && !a.title) a.title = (/Mac/.test(navigator.platform) ? "⌘" : "Ctrl") + "+click to open"; });

document.addEventListener("keydown", e => {
  if ((e.key === "Enter" || e.key === " ") && e.target.closest && e.target.closest("a.rfile[data-file]")) { e.preventDefault(); openReplyFile(e.target.closest("a.rfile[data-file]"), e.altKey); return; }
  const st = (e.key === "Enter" || e.key === " ") && e.target.closest && e.target.closest(".step .head");
  if (st) { e.preventDefault(); st.click(); }
});

// ---------- popovers ----------
let popEl = null;
function closePop() { if (popEl) { popEl.remove(); popEl = null; } }
function openPop(anchor, build, opts = {}) {
  closePop();
  const p = h("div", "pop"); popEl = p;
  build(p);
  document.body.append(p);
  const r = anchor.getBoundingClientRect(), w = Math.max(opts.width || 300, p.offsetWidth || 0);
  p.style.width = (opts.width || 300) + "px";
  let left = opts.align === "left" ? r.left : r.right - w;
  left = Math.max(8, Math.min(left, innerWidth - w - 8));
  p.style.left = left + "px"; p.style.top = (r.bottom + 6) + "px";
  if (anchor.closest && anchor.closest("#osRail")) { // the desktop rail (os.js): open to its right, kept on screen
    p.style.left = (r.right + 10) + "px"; p.style.top = "auto"; // bottom-aligned with the button, never off screen
    p.style.bottom = Math.max(8, innerHeight - r.bottom) + "px";
    p.style.maxHeight = (innerHeight - 16) + "px"; p.style.overflowY = "auto";
  } else { // never off screen: a popover from the composer (the + menu's Model, the model pill, This Computer) opens upward
    const below = innerHeight - r.bottom - 14, above = r.top - 14;
    if (p.offsetHeight > below && above > below) {
      p.style.top = "auto"; p.style.bottom = (innerHeight - r.top + 6) + "px"; // grows upward as rows expand
      p.style.maxHeight = above + "px";
    } else p.style.maxHeight = Math.max(below, 120) + "px";
    p.style.overflowY = "auto";
  }
  return p;
}

const capPills = m => {
  const out = [];
  if (m.tools === "yes") out.push('<span class="pill acc" title="Can call tools">Tools</span>');
  else if (m.tools === "no") out.push('<span class="pill" title="Can\'t call tools: chat only">No tools</span>');
  if (m.vision) out.push('<span class="pill" title="Understands images">Vision</span>');
  if (m.context) out.push(`<span class="pill" title="Context window">${m.context >= 1e6 ? (m.context / 1e6).toFixed(m.context % 1e6 ? 1 : 0) + "M" : Math.round(m.context / 1024) + "K"}</span>`);
  if (m.free) out.push('<span class="pill" title="On a free tier">Free</span>');
  return `<span class="caps">${out.join("")}</span>`;
};

// "Add a model": ArgusRouter when it is on, else Settings › Models (v0.19.1).
function addModels() { show("settings", "providers"); } // 0.30: Settings › Providers & keys (Argus first)

// The model switcher: Auto, or any ready provider and any of its models.
async function modelPopover(anchor) {
  if (popEl && popEl.dataset.kind === "model") { closePop(); return; }
  const st = await refreshState();
  const rpicks = window.Router ? await Router.picks() : [];
  openPop(anchor, p => {
    p.dataset.kind = "model";
    p.innerHTML = `<div class="phd"><span class="label">Model</span><span class="grow"></span><button class="btn ghost xs mg">Settings</button></div><div class="pbody"></div>`;
    $(".mg", p).onclick = () => { closePop(); addModels(); };
    const body = $(".pbody", p);
    const sel = st.selection || { auto: true };
    if (window.Router) Router.pickerTop(body, closePop, rpicks); // ArgusRouter presets first (router.js)
    const auto = h("button", "opt" + (sel.auto ? " sel" : ""), `<span class="on-mark">${sel.auto ? icon("check", "i sm") : ""}</span><span class="col2"><span class="ot">Auto</span><span class="od">Picks the fastest working model</span></span>`);
    auto.onclick = async () => { const l = await API().SelectModel("auto", ""); setModel(l); closePop(); };
    body.append(auto);
    const ready = (st.providers || []).filter(x => x.ready && x.id !== "pollinations");
    if (!ready.length) body.append(h("div", "pnote", ("No provider is set up yet. Add a free key to start, or switch to " + BrandName.NAME + " Cloud.")));
    ready.forEach(pv => {
      const isCur = !sel.auto && sel.provider === pv.id;
      const row = h("button", "opt" + (isCur ? " sel" : ""), `<span class="on-mark">${isCur ? icon("check", "i sm") : ""}</span><span class="col2"><span class="ot">${esc(pv.short)}</span><span class="om">${esc(isCur ? sel.model : pv.model || "choose a model")}</span></span><span class="chev">${icon("chev", "i sm")}</span>`);
      const list = h("div", "models"); list.style.display = "none";
      row.onclick = async () => {
        if (list.style.display === "") { list.style.display = "none"; return; }
        $$(".models", body).forEach(x => x.style.display = "none");
        list.style.display = ""; list.innerHTML = `<div class="pnote">Loading ${esc(pv.short)}'s models…</div>`;
        const ml = await API().ModelOptions(pv.id, false);
        drawModelRows(list, pv, ml, isCur ? sel.model : pv.model, async m => { const l = await API().SelectModel(pv.id, m.id); setModel(l); closePop(); });
      };
      body.append(row, list);
    });
    const add = h("button", "opt", `<span class="on-mark">${icon("plus", "i sm")}</span><span class="col2"><span class="ot">Add a provider…</span><span class="od">Use your own key from a provider you choose</span></span>`);
    add.onclick = () => { closePop(); addModels(); };
    body.append(add);
  }, { width: 380 });
}

function drawModelRows(list, pv, ml, current, pick) {
  list.innerHTML = "";
  const ms = (ml && ml.models) || [];
  if (ms.length > 8) {
    const q = h("input", "field psearch"); q.placeholder = `Search ${ms.length} models`;
    q.oninput = () => $$(".mrow", list).forEach(r => r.style.display = r.dataset.id.toLowerCase().includes(q.value.toLowerCase()) ? "" : "none");
    list.append(q); setTimeout(() => q.focus(), 0);
  }
  ms.forEach(m => {
    const no = m.tools === "no";
    const r = h("button", "mrow" + (m.id === current ? " cur" : "") + (no ? " no" : ""), `<span class="mid" title="${esc(m.name || m.id)}${m.note ? " · " + esc(m.note) : ""}">${esc(m.id)}</span>${capPills(m)}`);
    r.dataset.id = m.id;
    if (no) r.title = ("This model can't call tools, so " + BrandName.NAME + " can't act with it.");
    r.onclick = e => { e.stopPropagation(); pick(m); };
    list.append(r);
  });
  if (!ms.length) list.append(h("div", "pnote", "No models listed."));
  if (ml && ml.error) list.append(h("div", "pnote", esc(ml.error)));
}

// ---------- sidebar ----------
async function refreshSide() {
  S.project = API().CurrentProject ? await API().CurrentProject() : (await API().State()).project;
  if (!$("#chats")) { if (window.OneChat) OneChat.sync(); return; } // v0.19: no sidebar to draw
  const pid = S.project ? S.project.id : "";
  const projects = await API().Projects() || [];
  const pn = $("#projects"); pn.innerHTML = "";
  const item = (id, name, sub) => {
    const b = h("button", "chat proj" + (id === pid ? " on" : ""), `<span class="sq"></span><span class="t">${esc(name)}</span>`);
    b.title = sub || "";
    b.onclick = async () => {
      if (id !== pid) {
        leaveTurn(); const p = await API().OpenProject(id); convId = ""; if (p.folder) { S.prefs.folder = p.folder; setFolder(p.folder); } hero(); await refreshSide(); }
      if (id) show("project", id); else show("work");
    };
    pn.append(b);
  };
  item("", "General", "Chats without a project");
  projects.forEach(p => item(p.id, p.name, p.folder));

  $("#chatsLabel").textContent = "Chats";
  $("#chatsCtx").textContent = "· " + (S.project ? S.project.name : "General");
  const nb = $("#newChat"); if (nb) nb.style.display = ""; // 0.30.1: Chat mode has separate chats too
  const list = await API().Conversations(pid) || [];
  if (API().Live) LIVE = new Set(await API().Live() || []);
  const nav = $("#chats"); nav.innerHTML = "";
  if (!list.length) nav.append(h("div", "none", "No chats yet"));
  list.forEach(c => {
    const isOn = c.id === convId || (convId === "main" && window.OneChat && OneChat.state.conv === c.id);
    const b = h("button", "chat" + (isOn && (view === "work" || view === "design") ? " on" : "") + (LIVE.has(c.id) ? " live" : ""), `<span class="t">${esc(c.title)}</span><span class="when">${esc(c.updated || "")}</span><span class="x" title="Delete">${icon("x", "i sm")}</span>`);
    b.dataset.id = c.id;
    b.onclick = async e => {
      if (e.target.closest("input")) return; // renaming
      if (e.target.closest(".x")) { await API().DeleteConversation(c.id); if (isOn) { if (convId === "main" && window.OneChat) await OneChat.openMain(); else { convId = ""; hero(); } } refreshSide(); if (window.Chats) Chats.refresh(); return; }
      if (isOn && b.classList.contains("on")) return;
      openChat(c.id);
    };
    if (window.Polish) Polish.decorate(b, c); // AI titles: animate, double-click to rename (polish.js)
    nav.append(b);
  });
}

async function openChat(id) {
  // 0.30.1: a Chat-mode chat (chat-…) opens as "main", the Chat tab's own view (onechat.js).
  if (id && id.startsWith("chat-") && window.OneChat && OneChat.openConv) { await OneChat.openConv(id); refreshSide(); return; }
  leaveTurn();
  const conv = await API().OpenConversation(id);
  convId = id;
  if (conv.folder) { S.prefs.folder = conv.folder; setFolder(conv.folder); }
  const liveTurn = loadConv(conv);
  if (conv.running) resumeLive(liveTurn);
  show(tab === "design" ? "design" : "work");
  refreshSide();
}

// A chat opened mid-turn: carry on in its running answer (loadConv's live turn) where it is now, or start an empty
// one when the turn hasn't written anything yet. 2026-12-09 (see loadConvInner).
function resumeLive(liveTurn) {
  const col = $("#log .col", pane);
  if (!col) return;
  const hr = $(".hero", col); if (hr) hr.remove();
  if (liveTurn && liveTurn.el.isConnected) current = liveTurn;
  else { current = argusMsg(); col.append(current.el); }
  setBusy(true);
  const inProgress = [...current.el.querySelectorAll(".step.run .ph")].pop();
  thinking(true, inProgress ? inProgress.textContent.trim() : current.order.length ? "Working on it" : "Still working…");
  scrollDown(true);
}

// Polled every 4 s: a failing backend used to raise an unhandled rejection on every tick for the whole session.
async function refreshJobCount() {
  const el = $("#jobCount"); if (!el) return;
  let t;
  try { t = await API().Jobs(); } catch (e) { return; } // keep the last count; the next tick tries again
  const n = (String(t || "").match(/\[running/g) || []).length;
  el.textContent = n ? pad(n) : "";
}

// ---------- views ----------
function show(v, arg) {
  if (v === "chat") v = "work";
  view = v;
  if (v === "work" || v === "design") { tab = v; API().SetTab(v); }
  const navV = v === "connector" || v === "mcp" || v === "connectors" ? "accounts" : v;
  $$(".nav").forEach(b => b.classList.toggle("on", b.dataset.view === navV));
  $$("#tabs button").forEach(b => b.classList.toggle("on", b.dataset.tab === v));
  $("#tabs").classList.toggle("dim", v !== "work" && v !== "design");
  if (v === "design") $("#designDot").className = "";
  const el = $("#view"); pane.remove(); el.innerHTML = ""; closeMenu(); closePop();
  mountView(v, el, arg);
  $$("#chats .chat").forEach(b => b.classList.remove("on"));
  if (window.Router) Router.paint();
  if (window.Shell) Shell.sync();
  reportScreen();
}

// What is on screen, for notifications (notify_route.go): a chat the user is looking at gets no notification for
// its own answer; anything else does. The bot is sent only while its thread is shown.
function reportScreen() {
  try {
    const b = window.Bots && Bots.active;
    const botOn = b && typeof viewShown === "function" ? viewShown("bots") : view === "bots";
    API().SetScreen(view, botOn && b ? String(b) : "");
  } catch (e) {}
}

// Draw view v into el: #view for show(), an app window's body in desktop mode (appwin.js).
// Views from other files (accounts.js, onboard.js…) register in window.VIEWS.
function mountView(v, el, arg) {
  return ((window.VIEWS && window.VIEWS[v]) || ({ work: workView, design: designView, settings: settingsView, doctor: doctorView, jobs: jobsView, schedule: scheduleView, project: projectView, newproject: newProjectView, memory: (e, a) => memoryView(e, a) })[v])(el, arg);
}

function workView(el) {
  pane.classList.remove("narrow");
  el.append(pane);
  scrollDown(true);
  $("#input").focus();
}

// Page scaffold: eyebrow, title, lead, optional actions on the right.
function page(el, eyebrow, title, lead) {
  const pg = h("div", "page"); const col = h("div", "col"); pg.append(col); el.append(pg);
  const head = h("div", "phead", `<div class="ph"><div class="label acc">${esc(eyebrow)}</div><h1>${title}</h1>${lead ? `<p class="lead">${lead}</p>` : ""}</div>`);
  const acts = h("div", "acts"); acts.style.cssText = "display:flex;gap:8px"; head.append(acts);
  col.append(head);
  return { col, acts };
}
function group(title, desc, right) {
  const g = h("div", "group");
  const gh = h("div", "gh", `<span class="label">${esc(title)}</span>`);
  if (right) gh.append(right);
  g.append(gh);
  if (desc) g.append(h("div", "gd", desc));
  return g;
}

// ---------- chat pane ----------
function buildPane() {
  const p = h("div", "chatpane");
  p.innerHTML = `<div id="log"><div class="col"></div></div>
  <div id="composer"><div class="cwrap">
    <div class="inbox">
      <div id="menu" class="menu" style="display:none"></div>
      <div id="quote" class="quoterow"></div>
      <div id="attach" class="attach"></div>
      <div id="visionwarn" class="visionwarn" style="display:none"></div>
      <div class="irow">
        ${composerLead()}
        <div class="ifield"><span class="phint" aria-hidden="true"></span><textarea id="input" rows="1" placeholder="Ask ${BrandName.NAME} to do something…" aria-label="Message ${BrandName.NAME}"></textarea><button type="button" id="iexpand" class="iexpand" title="Expand (Ctrl+Shift+E)" aria-label="Open the message in a bigger editor">${window.Lucide ? Lucide.svg("maximize-2", "i xs") : "⤢"}</button></div>
        ${composerTail()}
        <button id="send" class="sendbtn" title="Send (Enter)" aria-label="Send">${icon("send", "i sm")}<span class="sr">Send</span></button>
      </div>
    </div>
    <div class="hintline"><span class="label weak" id="hint"></span></div>
  </div></div>`;
  const input = $("#input", p);
  // perf (Dec 2026): the height fit (a forced layout) waits for the next frame, so a burst of keys costs one layout,
  // and the key itself paints at once. sendLabel only toggles classes; onType bails early on plain text.
  input.addEventListener("input", () => { growSoon(); onType(); sendLabel(); });
  input.addEventListener("keydown", onKey);
  $("#iexpand", p).onclick = () => { if (window.ComposerExpand) ComposerExpand.open(); };
  // Mid-answer the button stops the answer, unless there's a message to send: that one queues.
  $("#send", p).onclick = () => busy && !input.value.trim() && !ATT.length ? API().Stop() : submit();
  $("#plus", p).onclick = () => menuOpen() ? closeMenu() : openMenu("plus", plusItems(), "Attach");
  // Agents plan, step B3: the send button's menu (right-click) offers Run in background.
  $("#send", p).addEventListener("contextmenu", e => { e.preventDefault(); openMenu("send", sendItems(), "Send"); });
  initComposer(p);
  if (window.Bubbles) Bubbles.attach(p);
  return p;
}
let growQ = 0, growLen = -1, growNL = -1;
function growSoon() { if (!growQ) growQ = requestAnimationFrame(() => { growQ = 0; grow(true); }); }
function grow(lazy) {
  const i = $("#input"); if (!i) return;
  // A one-line box that stays one line (no newline, still short) needs no measuring at all.
  const nl = i.value.indexOf("\n") >= 0 ? 1 : 0;
  if (lazy && nl === growNL && i.value.length < 24 && growLen < 24 && !nl) { growLen = i.value.length; return; }
  growLen = i.value.length; growNL = nl;
  const prev = i.style.height;
  // 2026-12-14 ): the box stops growing at about seven lines (INPUT_MAX); older lines scroll up inside it, the
  // newest stays in view, and the expand button opens the whole message in a floating editor (composer-expand.js).
  i.style.height = "auto"; const sh = i.scrollHeight, want = Math.min(sh, INPUT_MAX) + "px";
  i.style.height = want;
  const over = sh > INPUT_MAX + 2;
  const ib = i.closest(".inbox");
  if (ib) ib.classList.toggle("overflow", over);
  if (over && i.selectionEnd >= i.value.length - 1) i.scrollTop = sh; // typing or pasting at the end: follow it
  if (lazy && prev === want) return;
  // A long or multi-line message keeps the rounded ends (mobile v0.24.1): the pill becomes a large-radius box.
  if (ib) ib.classList.toggle("tall", i.value.includes("\n") || sh > 52);
}
const INPUT_MAX = 176; // px: about seven 22px lines plus the field's padding

function hero() {
  const col = $("#log .col", pane); col.innerHTML = "";
  // v0.19.14 less clutter: the greeting, one line, three tries (the same starters as Home). The OS
  // label, the shortcut hint and the "Try" label are gone; the project name stays inside a project.
  const hr = new Date().getHours();
  const hello = hr >= 5 && hr < 12 ? "Good morning" : hr >= 12 && hr < 17 ? "Good afternoon" : "Good evening";
  const who = (typeof ACCT !== "undefined" && ACCT && ACCT.signed_in && ACCT.user && (ACCT.user.name || "").trim().split(/\s+/)[0]) || "";
  const box = h("div", "hero");
  box.innerHTML = `<img class="hmark" src="logo.svg" alt="">${S.project ? `<div class="label acc">${esc(S.project.name)}</div>` : ""}<div class="big">${esc(hello)}${who ? `, ${esc(who)}` : ""}.</div>
    <p class="lead">What should we get done? Type <span class="kbd">/</span> for commands or <span class="kbd">@</span> to attach a file.</p>`;
  const sug = h("div", "suggest three");
  const tries = window.Home && Home.starters ? Home.starters() : [["Explore", "What's in this folder? Give me a short tour."], ["Fix", "Run the tests here and fix whatever fails."], ["System", "How much disk space is left, and what's using the most?"]];
  tries.forEach(([k, t]) => {
    const b = h("button", "", `<span class="label">${k}</span><span>${esc(t)}</span>`);
    b.onclick = () => { $("#input").value = t; submit(); };
    sug.append(b);
  });
  box.append(sug); col.append(box);
  const noModel = () => { if (S.setup_done && !(S.providers || []).some(p => p.ready && p.id !== "pollinations")) {
    const c = h("div", "callout acc", `${icon("key")}<div><b>No model yet.</b> ${BrandName.NAME} needs one AI model that can use tools. A free key takes a minute. <a data-go="providers" style="color:var(--accent);cursor:pointer">Add one</a></div>`);
    c.style.marginTop = "18px"; $("a", c).onclick = () => addModels();
    box.append(c);
  } };
  if (window.CloudModels) CloudModels.heroCallout(box, noModel); else noModel(); // v0.19: Argus Cloud needs only a sign-in
}

// Messages loaded from a saved chat have no time; live ones are stamped (bubbles.js groups by it).
let LOADING = false;
const stampNow = () => LOADING ? 0 : Date.now();
// Returns the turn still running (conv.running) as a live answer to carry on in, or null.
function loadConv(conv) {
  LOADING = true;
  try { return loadConvInner(conv); } finally { LOADING = false; }
}
function loadConvInner(conv) {
  const col = $("#log .col", pane); col.innerHTML = "";
  if (!conv || !conv.messages || !conv.messages.length) { hero(); return null; }
  let turn = null;
  const turns = [];
  const results = {};
  const anchors = {}; // agent handle -> the turn that dispatched it (its card goes right after)
  conv.messages.forEach(m => { if (m.role === "tool") results[m.tool_call_id] = m.content; });
  // The running turn is what comes after the last user message (only when conv.running).
  let tailFrom = Infinity;
  if (conv.running) { tailFrom = 0; conv.messages.forEach((m, i) => { if (m.role === "user") tailFrom = i + 1; }); }
  conv.messages.forEach((m, mi) => {
    if (m.role === "user" && isAgentResult(m.content)) { col.append(agentNote(m.content)); turn = null; }
    else if (m.role === "user") { col.append(userMsg(m.content, m.attach)); turn = null; }
    else if (m.role === "assistant") {
      if (!turn) { turn = argusMsg(); turns.push(turn); col.append(turn.el); }
      // A message's words come before its tool calls, so inline steps land after the words that announced them.
      if (m.content && m.content !== "…") turnText(turn, (turn.text ? "\n\n" : "") + m.content.replace(/\n\n\(cut off here\)$/, ""));
      (m.tool_calls || []).forEach(tc => {
        if (Agents.isMainTool(tc.function.name)) {
          const hm = /agent "([^"]+)"/.exec(results[tc.id] || "");
          if ((tc.function.name === "dispatch_agent" || tc.function.name === "agent_start") && hm) anchors[hm[1]] = turn.el;
          return;
        }
        if (tc.function.name === "request_secret" && window.SecretForm && tc.id in results) { // 0.40.0: a saved chat shows the pill, never a form
          const p = SecretForm.fromResult(results[tc.id] || ""); if (p) { (turn.inline ? inlineGroup(turn) : turn.el).append(p); return; }
        }
        if (tc.function.name === "ask_user" && window.QuestionCard) { // the main chat's question card (pure_ask.go)
          const at = card => { if (turn.inline) inlineGroup(turn).append(card); else turn.el.insertBefore(card, turn.mdEl); };
          if (tc.id in results) { const c = QuestionCard.fromSaved(tc.function.arguments, results[tc.id], { cls: "card chat-q" }); if (c) { at(c); return; } }
          else if (mi >= tailFrom) {
            (turn.asks = turn.asks || {})[tc.id] = true; // its tool_done finishes no step
            if (conv.asking && conv.asking.call === tc.id) { // the card the running turn waits on: live again
              delete openAsks[conv.asking.id];
              chatAskCard(conv.asking, at); return;
            }
          }
        }
        const s = addStep(turn, tc.id, tc.function.name, tc.function.arguments);
        // A call with no result yet, in a turn still running, is the step in progress: it stays running and its
        // tool_done finishes it. A saved chat has no such step (an unanswered call there is shown done, as before).
        if (mi >= tailFrom && !(tc.id in results)) { s._t0 = Date.now(); return; }
        finishStep(turn, s, results[tc.id] || "");
      });
      // "(cut off here)" marks, for the model, where a reply broke off; the user sees the text joined (above).
    }
  });
  // 2026-12-09: "when I leave the chat and return the current final steps are replaced with "still working" and
  // the time. Can we make it so I return to what I left or how far we've moved while I was away". The running turn
  // (the Argus reply after the last user message) was collapsed behind "Worked · N steps" like a finished one, and a
  // new empty answer said "Still working…". Now it stays open as the live answer: its steps so far, the step in
  // progress, its clock from when the turn started, and whatever comes next lands in it.
  const live = conv.running && turn && turns[turns.length - 1] === turn ? turn : null;
  if (live && conv.running_since) live.started = conv.running_since;
  turns.forEach(t => renderAnswer(t, t !== live));
  // Background agents: each card right after the turn that started it.
  const seen = new Set();
  Object.keys(anchors).forEach(k => { const v = (conv.agents || []).find(a => a.handle === k); if (v) { Agents.load([v], col, { [k]: anchors[k] }); seen.add(k); } });
  Agents.load((conv.agents || []).filter(a => !seen.has(a.handle)), col);
  // Saved chats: steps collapsed behind "Worked · N steps" (no timing is saved).
  turns.forEach(t => { if (t !== live) finishWork(t, null, STEPS.workedLine(t.order.length, null)); });
  scrollDown(true);
  return live;
}

// Where a background agent's result came back into the chat (a platform message, not the user).
const isAgentResult = c => /^\[(Background agent result|Background job result|Team result)/.test(String(c || ""));
function agentNote(content) {
  const tm = /^\[Team result · ([^·\]]+) · (\w+)/.exec(content);
  if (tm) {
    const w = { done: "reported back", failed: "couldn't finish", stopped: "stopped" }[tm[2]] || "reported back";
    const n = h("div", "agnote team", `<span class="label">Bot · <b>${esc(tm[1].trim())}</b> ${esc(w)}</span>`);
    n.style.cursor = "pointer"; n.title = "Open " + tm[1].trim() + "'s thread";
    n.onclick = () => { const b = window.Bots && (Bots.find ? Bots.find(tm[1].trim()) : null); if (b) show("bots", b.id); else show("bots"); };
    return n;
  }
  const jm = /^\[Background job result · job (\d+) · (\w+) · exit (-?\d+)/.exec(content); // a finished job (job_result.go)
  if (jm) return h("div", "agnote job", `<span class="label">Job <b>${esc(jm[1])}</b> ${jm[2] === "done" ? "finished" : "failed (exit " + esc(jm[3]) + ")"}</span>`);
  const m = /^\[Background agent result · ([^·\]]+) · (\w+)/.exec(content) || [];
  const word = { done: "finished", failed: "couldn't finish" }[(m[2] || "").trim()] || "reported back";
  const who = typeof Specs !== "undefined" && Specs.has((m[1] || "").trim()) ? "Specialist" : "Agent";
  return h("div", "agnote", `<span class="label">${who} · <b>${esc((m[1] || "").trim())}</b> ${esc(word)}</span>`);
}

// User bubbles hide attached file bodies and long design-edit context.
function userMsg(content, att) {
  const files = [];
  let text = content.replace(/\n*<attached path="([^"]*)"([^>]*)>[\s\S]*?<\/attached>/g, (_, p, rest) => { if (!/kind=/.test(rest)) files.push(p); return ""; });
  if (text.startsWith("[Autopilot] ")) return apNote();
  const m = h("div", "msg user"); m.dataset.at = stampNow();
  if (text.startsWith(CONTINUE_TAG)) {
    // The resume a finished connection sends reads "✓ Gmail connected", not a bare Continue.
    const cn = (text.match(/^\[Continue\] (.{1,40}) is connected now\./) || [])[1];
    m.classList.add("cont"); m.append(h("div", "bubble", cn ? `${Lucide.svg("check", "i sm")} ${esc(cn)} connected` : `${icon("retry", "i sm")} Continue`)); return m;
  }
  if (text.startsWith("[Design edit]")) {
    const act = (text.match(/^\[Design edit\] (.*)/) || [])[1] || "Edit";
    const req = (text.match(/\nRequest: ([\s\S]*)$/) || [])[1] || "";
    const tags = [...text.matchAll(/\nElement: (.*)/g)].map(x => x[1]);
    m.append(h("div", "bubble", `<span class="label acc">${esc(act)}</span> ${esc(req)}`));
    if (tags.length) m.append(h("div", "chips", tags.map(t => `<span class="fchip">${esc(t.length > 40 ? "…" + t.slice(-40) : t)}</span>`).join("")));
  } else {
    const pq = window.Bubbles && Bubbles.parseQuote ? Bubbles.parseQuote(text) : null;
    if (pq) {
      const qSvg = window.Lucide && Lucide.svg ? Lucide.svg("quote", "i xs") : "";
      const b = h("div", "bubble has-quote", `<div class="uquote"><span class="uqbar" aria-hidden="true"></span><div class="uqbody"><span class="uqmeta">${qSvg}<span>${esc(BrandName.NAME)}</span></span><span class="uqtext">${esc(pq.quote)}</span></div></div>${pq.body ? `<div class="utext">${esc(pq.body)}</div>` : ""}`);
      m.append(b);
    } else {
      m.append(h("div", "bubble", esc(text)));
    }
    if (files.length) m.append(h("div", "chips", files.map(f => `<span class="fchip">@ ${esc(f)}</span>`).join("")));
    const ar = attachRow(att); if (ar) m.append(ar);
  }
  return m;
}

function argusMsg() {
  // A new answer starts while the previous one is still live (autopilot's autoreply, retry):
  // close the previous one's working line so it never shimmers forever.
  if (current && current.workEl && !current.finished) finishWork(current);
  const el = h("div", "msg argus"); el.dataset.at = stampNow();
  el.append(h("div", "who", `<span class="mk"></span><span class="label">${BrandName.NAME}</span>`));
  // One quiet status line per turn (Settings › Behaviour › Show every step turns the raw list back on).
  const workEl = h("button", "work", `<span class="sq"></span><span class="wt"></span><svg class="i sm chev" viewBox="0 0 16 16">${IC.down}</svg>`);
  workEl.style.display = "none";
  const stepsEl = h("div", "steps"); stepsEl.style.display = "none";
  const mdEl = h("div", "md");
  el.append(workEl, stepsEl, mdEl);
  const turn = { el, workEl, stepsEl, mdEl, text: "", seg: "", inline: inlineSteps(), steps: {}, order: [], started: Date.now(), open: false };
  el.__turn = turn;
  if (turn.inline) { turn.open = true; workEl.classList.add("open"); }
  workEl.onclick = () => {
    turn.open = !turn.open;
    if (turn.inline) { el.classList.toggle("hidesteps", !turn.open); workEl.classList.toggle("open", turn.open); workEl.setAttribute("aria-expanded", turn.open); return; }
    workEl.classList.toggle("open", turn.open);
    stepsEl.style.display = turn.open && turn.order.length ? "" : "none";
    workEl.setAttribute("aria-expanded", turn.open);
  };
  return turn;
}

const showSteps = () => !!(S && S.prefs && S.prefs.show_steps);
// 0.24.3: steps sit between the words, in the order they happened ("Opening the browser:" then the
// step, then what came next), instead of all in one list above the reply. Off: inline_steps=false.
const inlineSteps = () => !(S && S.prefs && S.prefs.inline_steps === false);
// Words for the reply: the whole text (copy, cards) and, inline, the part after the last step.
function turnText(turn, t) {
  turn.text += t;
  if (turn.inline) turn.seg += t;
}
// The step group a new step goes in: the words so far are frozen above it, and the next words
// start below it. Steps in a row share one group.
function inlineGroup(turn) {
  freezeSeg(turn);
  if (!turn.group) { turn.group = h("div", "steps inline"); turn.mdEl.before(turn.group); }
  return turn.group;
}
// freezeSeg fixes the words written so far in place above the live answer, so whatever comes next
// (a step, an approval card) lands below them.
function freezeSeg(turn) {
  if (turn.seg.trim()) {
    if (turn._drawWait) { clearTimeout(turn._drawWait); turn._drawWait = 0; }
    if (turn._draw) { cancelAnimationFrame(turn._draw); turn._draw = 0; }
    // 0.24.4: "mdseg", not "seg": .seg is the pill switch, and its inline-flex laid the words,
    // tables and code side by side. A frozen part gets cards like the live answer does.
    const seg = h("div", "md mdseg");
    turn.mdEl.before(seg);
    paintAnswer(seg, turn.segStore || (turn.segStore = []), MD.splitFollowups(turn.seg, true).text, true);
    turn.mdEl.innerHTML = ""; turn.mdEl.classList.remove("hascards");
    turn.group = null;
  }
  turn.seg = "";
}

// ---------- v0.4.1 answer cards ----------
// Long detail folds into a card above the short answer (Settings › Behaviour › Fold long answers).
const foldCards = () => !(S && S.prefs && S.prefs.fold_cards === false);
const CARD_MAX = () => 260;
// perf (Dec 2026): resizes are batched per frame, all heights read first and classes written after, so dragging a
// splitter no longer forces one layout per answer card in the chat.
let cardQ = 0; const cardSet = new Set();
const cardRO = typeof ResizeObserver === "function" ? new ResizeObserver(es => {
  es.forEach(e => { const c = e.target.closest(".acard"); if (c) cardSet.add(c); });
  if (!cardQ) cardQ = requestAnimationFrame(() => {
    cardQ = 0; const list = [...cardSet]; cardSet.clear();
    const hs = list.map(el => { const b = el.isConnected && $(".abody", el); return b ? b.scrollHeight : 0; });
    list.forEach((el, k) => { const h = hs[k]; if (!h) return; const fits = h <= CARD_MAX() + 24; el.classList.toggle("fits", fits); el.classList.toggle("tall", !fits); });
  });
}) : null;

function renderAnswer(turn, final) {
  if (turn._drawWait) { clearTimeout(turn._drawWait); turn._drawWait = 0; }
  if (turn._draw) { cancelAnimationFrame(turn._draw); turn._draw = 0; }   // v0.23.1: this render supersedes a queued one
  // Follow-ups ("<<follow-ups: a | b | c>>") become pills under the newest answer (v0.17.1).
  const fu = MD.splitFollowups(dropNoteEcho(turn.inline ? turn.seg : turn.text, turn._note, final), final);
  if (window.Bubbles) Bubbles.followups(turn, final ? fu.followups : []);
  paintAnswer(turn.mdEl, turn, fu.text, final);
  foldEchoes(turn);
}

// A reply that opens with the turn's task note (Goal:, Plan:, Done when: … with the note's own goal) shows from
// after it. While the lines are still streaming in and could be the note, nothing of them shows yet.
const NOTE_HEAD = /^\s*(?:[#>*_\s]*)(goal|kind|plan|done when|checks|status)\s*[*_]*\s*:/i;
function dropNoteEcho(text, note, final) {
  if (!note || !text) return text;
  const norm = x => String(x || "").replace(/[*_`#>]/g, "").replace(/\s+/g, " ").trim().toLowerCase();
  const goal = norm((String(note).match(/Goal:\s*(.*)/i) || [])[1]);
  const lines = String(text).split("\n");
  let i = 0, inNote = false, sawGoal = false;
  while (i < lines.length && !lines[i].trim()) i++;
  for (; i < lines.length; i++) {
    const l = lines[i], m = NOTE_HEAD.exec(l);
    if (m) {
      inNote = true;
      if (m[1].toLowerCase() === "goal") { const g = norm(l.replace(NOTE_HEAD, "")); sawGoal = !!goal && (g === goal || (g.length > 8 && (goal.startsWith(g) || g.startsWith(goal)))); }
      continue;
    }
    if (inNote && (/^\s+\S/.test(l) || /^\s*(\d+[.)]|[-•*])\s/.test(l))) continue; // a numbered or indented line of a section
    break;
  }
  if (!inNote) return text;
  if (i >= lines.length && !final) return ""; // still could be the note: wait for the line after it
  return sawGoal ? lines.slice(i).join("\n").replace(/^\s+/, "") : text;
}

// paintAnswer draws one reply (or one inline part of it) into el. st keeps its cards and which are
// open (the turn itself for the live answer; a small object per frozen part). 0.24.4: the words and
// the cards keep the order the reply wrote them in, so "Here's your list:" sits above the list.
function paintAnswer(el, st, text, final) {
  if (Array.isArray(st)) { const o = {}; st.push(o); st = o; }
  const a = MD.answer(text, { fold: foldCards(), final });
  $$(".acard .abody", el).forEach(b => cardRO && cardRO.unobserve(b));
  st.cards = a.cards;
  if (!a.cards.length) { el.classList.remove("hascards"); el.innerHTML = MD.render(a.rest); return; }
  const open = st.cardOpen || (st.cardOpen = {});
  el.classList.add("hascards");
  const card = (c, i) => `<div class="acard${open[i] ? " open" : ""}${c.live ? " live" : ""}" data-i="${i}">
    <div class="ahead"><button class="atitle" aria-expanded="${!!open[i]}"><span class="amk"></span><span class="att">${MD.esc(c.title)}</span></button>
      <button class="aico acopy" title="Copy" aria-label="Copy this card">${icon("copy", "i sm")}</button>
      <button class="aico atog" title="${open[i] ? "Collapse" : "Expand"}" aria-label="${open[i] ? "Collapse" : "Expand"} ${MD.esc(c.title)}" aria-expanded="${!!open[i]}">${icon(open[i] ? "shrink" : "grow", "i sm")}</button></div>
    <div class="awrap"><div class="abody md">${MD.render(c.body)}</div><div class="afade"></div></div>
    <button class="amore" aria-label="${open[i] ? "Collapse" : "Show all of"} ${MD.esc(c.title)}" aria-expanded="${!!open[i]}">${icon("down", "i sm")}</button></div>`;
  const parts = a.parts || a.cards.map((_, i) => ({ card: i })).concat(a.rest ? [{ text: a.rest }] : []);
  el.innerHTML = parts.map(p => p.text != null ? `<div class="short md">${MD.render(p.text)}</div>` : card(a.cards[p.card], p.card)).join("");
  $$(".acard", el).forEach(cel => {
    const i = +cel.dataset.i;
    cel.style.setProperty("--amax", CARD_MAX() + "px");
    fitCard(cel);
    if (cardRO) cardRO.observe($(".abody", cel));
    const tog = () => toggleCard(cel, st, i);
    $(".atitle", cel).onclick = tog; $(".atog", cel).onclick = tog; $(".amore", cel).onclick = tog;
    $(".acopy", cel).onclick = () => {
      navigator.clipboard.writeText((st.cards[i] || {}).body || "");
      const b = $(".acopy", cel); b.innerHTML = icon("check", "i sm"); setTimeout(() => b.innerHTML = icon("copy", "i sm"), 1200);
    };
  });
}

// A card that fits under the max height shows in full: no fade, no expand buttons.
function fitCard(el) {
  if (!el) return;
  const h = $(".abody", el).scrollHeight;
  if (!h) return;
  const fits = h <= CARD_MAX() + 24;
  el.classList.toggle("fits", fits); el.classList.toggle("tall", !fits);
}

function toggleCard(el, turn, i) {
  if (!el.classList.contains("tall")) return;
  const wrap = $(".awrap", el), body = $(".abody", el);
  const open = !el.classList.contains("open");
  (turn.cardOpen || (turn.cardOpen = {}))[i] = open;
  const from = open ? CARD_MAX() : body.scrollHeight, to = open ? body.scrollHeight : CARD_MAX();
  wrap.style.maxHeight = from + "px";
  el.classList.toggle("open", open);
  void wrap.offsetHeight;
  wrap.style.maxHeight = to + "px";
  const end = e => { if (e && e.target !== wrap) return; wrap.style.maxHeight = ""; wrap.removeEventListener("transitionend", end); };
  wrap.addEventListener("transitionend", end); setTimeout(end, 450);
  const label = (open ? "Collapse " : "Expand ") + $(".att", el).textContent;
  $$(".atitle, .atog, .amore", el).forEach(b => b.setAttribute("aria-expanded", open));
  const t = $(".atog", el); t.title = open ? "Collapse" : "Expand"; t.setAttribute("aria-label", label); t.innerHTML = icon(open ? "shrink" : "grow", "i sm");
  $(".amore", el).setAttribute("aria-label", open ? label : "Show all of " + $(".att", el).textContent);
  if (!open) { const r = el.getBoundingClientRect(), log = $("#log", pane); if (log && r.top < log.getBoundingClientRect().top) el.scrollIntoView({ block: "start", behavior: "smooth" }); }
}
const clip = (t, n = 60) => { t = String(t || "").replace(/\s+/g, " ").trim(); return t.length > n ? t.slice(0, n - 1) + "…" : t; };

// The live status line: a plain-English phrase with a shimmer, crossfading when it changes.
function setStatus(turn, text) {
  if (!turn || !text) return;
  const w = turn.workEl, wt = $(".wt", w);
  w.style.display = ""; w.classList.add("live"); w.classList.remove("done");
  liveMeta(turn);
  const t = clip(text);
  if (turn.statusText === t) return;
  turn.statusText = t;
  const old = $$(".phrase", wt);
  const span = h("span", "phrase shim in", esc(t));
  wt.append(span);
  requestAnimationFrame(() => span.classList.remove("in"));
  old.forEach(o => { o.classList.add("out"); setTimeout(() => o.remove(), 260); });
  scrollDown();
}

// The live card's counter: "Working · 4 steps · 1m 12s", ticking once a second.
function liveMeta(turn) {
  const w = turn.workEl;
  let m = $(".wmeta", w);
  if (!m) { m = h("span", "wmeta"); $(".wt", w).after(m); }
  const draw = () => {
    if (turn.finished) { clearInterval(turn.tick); turn.tick = 0; m.remove(); return; }
    // perf (Dec 2026): a turn whose card left the page (chat switched, reloaded, stopped mid-call) stops its clock
    // too; before, each such turn kept a 1 s timer alive for the rest of the session.
    if (!w.isConnected) { clearInterval(turn.tick); turn.tick = 0; return; }
    const n = turn.order.length, secs = (Date.now() - turn.started) / 1000;
    const tk = turn.tokens, k = v => v >= 1000 ? (v / 1000).toFixed(1) + "k" : String(v);
    // 0.21.0 Antigravity style: the phrase, then just the clock ("1m 34s"); tokens and data stay quiet after it.
    // Token counts are for people reading the steps (Settings › Show steps), never the plain chat: the clock is
    // enough there. They stay in the card's tooltip either way.
    const tok = tk ? `in ${k(tk.in)} · out ${k(tk.out)}` : "";
    m.textContent = [STEPS.clock(secs), showSteps() ? tok : "", mbText(turn)].filter(Boolean).join(" · ");
    w.title = `Working · ${n} step${n === 1 ? "" : "s"}` + (tok ? ` · ${tok} tokens` : "");
  };
  draw();
  if (!turn.tick) turn.tick = setInterval(draw, 1000);
}

// Low-data mode (v0.15): data used by this task's model calls, "0.4 MB".
const lowData = () => !!(S && S.prefs && S.prefs.low_data);
function mbText(turn) {
  if (!lowData() || !turn || !turn.bytes) return "";
  const mb = turn.bytes / 1048576;
  return (mb < 0.1 ? mb.toFixed(2) : mb.toFixed(1)) + " MB";
}

// When the turn ends the working line collapses to "Worked · 6 steps · 14s" (or nothing if
// no tools ran). Safe to call twice: the first call wins.
function finishWork(turn, seconds, label) {
  if (!turn || turn.finished) return;
  turn.finished = true;
  const w = turn.workEl;
  if (turn.tick) { clearInterval(turn.tick); turn.tick = 0; }
  const wm = $(".wmeta", w); if (wm) wm.remove();
  turn.statusText = "";
  if (!turn.order.length) { w.style.display = "none"; w.classList.remove("live"); $(".wt", w).innerHTML = ""; return; }
  const secs = seconds != null ? seconds : (Date.now() - turn.started) / 1000;
  const n = turn.order.length;
  const txt = (label || STEPS.workedFor(secs)) + (mbText(turn) ? " · " + mbText(turn) : "");
  w.classList.remove("live"); w.classList.add("done");
  $(".wt", w).innerHTML = `<span class="phrase">${esc(txt)}</span>`;
  w.title = `${n} step${n === 1 ? "" : "s"} · click to ${turn.open ? "hide" : "see"} each one`;
  w.setAttribute("aria-expanded", turn.open);
  w.style.display = showSteps() ? "none" : "";
}

// Plain words for a tool call: steps.js (no commands, paths or JSON while working).
const friendly = (name, args) => STEPS.describe(name, args);

function scrollDown(force) {
  const log = $("#log", pane); if (!log) return;
  if (force || log.scrollHeight - log.scrollTop - log.clientHeight < 160) log.scrollTop = log.scrollHeight;
}

function setBusy(b) {
  busy = b;
  document.body.classList.toggle("busy", !!b);
  if (window.Shell) Shell.sync();
  sendLabel();
  hintText();
}
function sendLabel() {
  const send = $("#send", pane), i = $("#input", pane); if (!send) return;
  const stop = busy && !(i && i.value.trim()) && !ATT.length;
  // The pill composer (v0.17.1): the mic shows while it's empty, a round send arrow once there's
  // text, a stop square while Argus works.
  const ib = send.closest(".inbox");
  if (ib) { ib.classList.toggle("has-text", !!(i && i.value.trim()) || ATT.length > 0 || attachments.length > 0); ib.classList.toggle("busy", !!busy); ib.classList.toggle("hasatt", ATT.length > 0 || attachments.length > 0); }
  if (send.dataset.stop === String(stop)) return;
  send.dataset.stop = String(stop);
  send.title = stop ? "Stop (Esc)" : "Send (Enter)"; send.setAttribute("aria-label", stop ? "Stop" : "Send");
  send.innerHTML = stop ? `${icon("stop", "i sm")}<span class="sr">Stop</span>` : `${icon("send", "i sm")}<span class="sr">Send</span>`;
  send.classList.toggle("accent", !stop); send.classList.toggle("line", stop);
}

let thinkingEl = null;
// Unreleased: the code check after the words are written. The reply was finished and the drop sat still on its last
// word while the review ran, so the app looked frozen. Now the drop lets go, and a live line sits right under the
// reply ("Reviewing the code · 0:14"), in view, ticking each second, until the review lands or new words arrive.
let reviewEl = null;
function clearReview() {
  if (!reviewEl) return;
  clearInterval(reviewEl.__tick); reviewEl.remove(); reviewEl = null;
}
function reviewing(text, sub) {
  if (!current) return;
  thinking(false);
  if (!reviewEl || reviewEl.parentElement !== current.el) {
    clearReview();
    reviewEl = h("div", "reviewing", `<span class="sq has-orb"><argus-emblem class="morb" size="22" live aria-hidden="true"></argus-emblem></span><span class="rvc"><span class="rvl"><span class="rvx phrase shim"></span><span class="rvt mono"></span></span><span class="rvs"></span></span>`);
    const t0 = Date.now();
    const tick = () => { const s = Math.floor((Date.now() - t0) / 1000); $(".rvt", reviewEl).textContent = `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`; };
    reviewEl.__tick = setInterval(() => reviewEl && tick(), 1000); tick();
    current.el.append(reviewEl);
  }
  $(".rvx", reviewEl).textContent = text;
  $(".rvs", reviewEl).textContent = sub || "";
  scrollDown(true);
}
function thinking(onOff, text) {
  if (!onOff) clearReview();
  if (!showSteps()) {
    // Hidden steps: everything feeds the one status line; it stays until the turn ends.
    if (onOff && current) setStatus(current, text || (current.order.length ? current.statusText || "Working on it" : "Thinking"));
    // The answer is streaming and no tools ran yet: the text is the progress, drop the line.
    if (!onOff && current && !current.order.length) { current.workEl.style.display = "none"; current.statusText = ""; $(".wt", current.workEl).innerHTML = ""; }
    return;
  }
  if (thinkingEl) { thinkingEl.remove(); thinkingEl = null; }
  if (onOff && current) {
    thinkingEl = h("div", "thinking", `<span class="sq has-orb"><argus-emblem class="morb" size="22" live aria-hidden="true"></argus-emblem></span><span>${esc(text || "Thinking")}</span>`);
    current.el.append(thinkingEl); scrollDown();
  }
}

function submit(now) {
  const input = $("#input", pane);
  let text = input.value.trim();
  if (!text && !ATT.length) return;
  if (!text) text = ATT.some(a => a.kind === "image") ? "Look at this." : "Take a look at this.";
  if (/^\/\S+$/.test(text)) { const c = matchCommands(text.slice(1))[0]; if (c) { input.value = ""; runCommand(c); return; } }
  // A one-word slash that is no command (a typo: /nwe) stays in the box with the nearest commands offered, rather
  // than going to the model as a message (Dec 2026). A path (/home/x) has a second slash and still sends.
  if (/^\/[a-z][a-z-]{0,23}$/i.test(text)) {
    const near = nearCommands(text.slice(1).toLowerCase());
    if (typeof toastLine === "function") toastLine(`No /${text.slice(1)} command` + (near.length ? `. Did you mean /${near[0].name}?` : "."));
    if (near.length) openMenu("cmd", near.map(c => ({ ...c, slash: true })));
    return;
  }
  const q = window.Bubbles && Bubbles.takeQuote ? Bubbles.takeQuote() : null;
  const payload = q && q.text ? `> ${q.text}\n\n${text}` : text;
  input.value = ""; grow();
  sendText(payload, attachments.slice(), takeAttach(), !!now);
  attachments = []; drawAttach();
}

// The send button's menu: send now, or hand the message to a background agent.
function sendItems() {
  return [
    { name: "Send", icon: "send", desc: busy ? "joins what " + BrandName.NAME + " is doing, read at its next step · Enter" : "Enter", run: () => submit() },
    // Unreleased (steer.go): a message sent mid-answer joins it; this one stops the answer first.
    ...(busy ? [{ name: "Send and interrupt", icon: "stop", desc: "stops the current answer and answers this · Ctrl+Enter", run: () => submit(true) }] : []),
    { name: "Run in background", icon: "agent", desc: "a background agent works on it while the chat goes on · Alt+Enter", run: () => submitBackground() },
  ];
}

// Run in background (agents plan, step B3): the message and its @ files become a background agent's brief. Images and
// files added with + stay in the box, since an agent's brief is text.
async function submitBackground() {
  const input = $("#input", pane);
  const text = input.value.trim();
  if (!text) { toastLine("Type what the background agent should do."); return; }
  input.value = ""; grow();
  const files = attachments.slice(); attachments = []; drawAttach();
  let r = "";
  try { r = await API().SendBackground(text, files); } catch (e) { r = "Not started: " + (e && e.message || e); }
  if (/^Not started/.test(r || "")) { input.value = text; grow(); attachments = files; drawAttach(); }
  toastLine(/^(Started|Queued)/.test(r || "") ? (r.startsWith("Queued") ? "Queued as a background agent" : "Running in the background") : (r || "Not started."));
  sendLabel();
}

async function runCommand(c) {
  if (c.sub) { openMenu("sub", await c.sub(), c.name); return; }
  await c.run();
}

async function sendText(text, files, att, now) {
  if (window.Chats && Chats.needsMove()) await Chats.beforeSend(); // 0.28.0: from an older chat, it goes to the newest (only then async)
  const col = $("#log .col", pane);
  const heroEl = $(".hero", col); if (heroEl) heroEl.remove();
  // A new message moves on: an older reply's Continue would resume the wrong thing.
  $$(".cutrow", col).forEach(r => r.remove()); $$(".contbtn", col).forEach(b => b.remove());
  const bubble = userMsg(text + (files || []).map(f => `\n<attached path="${f}"></attached>`).join(""), att);
  col.append(bubble);
  if (busy) {
    // Unreleased (the owner, 9 Dec 2026: "new messages not to interrupt current runs unless the message says so";
    // steer.go): a message sent mid-answer joins that answer. It waits, marked, until Argus reads it at its next step
    // ("steer_read"), and nothing running is stopped. A message that says to stop ("stop", "wait!", "cancel that"),
    // or Send and interrupt (Ctrl/Cmd+Enter), stops the answer as before: Go sends "interrupting" first, and the
    // "turn" event opens the new answer.
    bubble.classList.add("steer");
    scrollDown(true);
    const send = now && API().SendNow ? API().SendNow : API().SendWith;
    const r = await send(text, files || [], att || []);
    if (r !== "steered") bubble.classList.remove("steer");
    return;
  }
  current = argusMsg(); current.pendingUser = true; col.append(current.el);
  setBusy(true); thinking(true);
  scrollDown(true);
  const r = await API().SendWith(text, files || [], att || []);
  if (r === "queued" && current && current.pendingUser) { current.el.remove(); current = null; bubble.classList.add("queued"); }
}

// Unreleased (steer.go): the answer in progress is being stopped for a new message (it asked to stop, or Send and
// interrupt). It reads as handed off, not as stopped by the user (0.33.2), and messages it never read go along with
// the new one.
on("interrupting", () => {
  if (current) current._handoff = true;
  $$(".msg.user.steer", pane).forEach(b => b.classList.remove("steer"));
});
// Argus read n waiting messages at the top of a step. They lose their mark, and the answer goes on below them: the
// words so far close as their own reply and a new one starts after the newest message read, so an answer never sits
// above the question it answers.
on("steer_read", d => {
  const col = $("#log .col", pane); if (!col) return;
  const waiting = $$(".msg.user.steer, .msg.user.queued", col).slice(0, Math.max(1, (d && d.n) || 1));
  waiting.forEach(b => b.classList.remove("steer", "queued"));
  const lastRead = waiting[waiting.length - 1];
  if (!current || !lastRead) return;
  if (!(current.el.compareDocumentPosition(lastRead) & Node.DOCUMENT_POSITION_FOLLOWING)) return; // already below it
  thinking(false);
  if (current.text.trim() || current.order.length) {
    renderAnswer(current, true); finishWork(current); dropFileStreams(current);
    current = argusMsg(); lastRead.after(current.el);
  } else {
    lastRead.after(current.el); // nothing said yet: the answer just moves below the message
  }
  setBusy(true); thinking(true); scrollDown();
});
// A main turn starts in Go: a user message (maybe queued) or a background agent's result.
on("turn", t => {
  // 0.28.0: an older chat is read-only; a turn lands in the newest, which opens (its answer picks up there).
  if (t && (t.conv === "main" || !t.conv) && convId === "main" && window.OneChat && OneChat.state.readOnly && window.Chats) { OneChat.openChatG(Chats.state.live); return; }
  if (t && t.conv) convId = t.conv;
  const col = $("#log .col", pane); if (!col) return;
  if (t.kind === "agent" || t.kind === "job") {
    if (current && current.pendingUser) { current.el.remove(); current = null; const q = $$(".msg.user", col).pop(); if (q) q.classList.add("queued"); }
    if (current) return;
    col.append(t.kind === "job" ? agentNote(`[Background job result · job ${String(t.handle || "").replace(/^job:/, "")} · done · exit 0`)
      : String(t.handle || "").startsWith("bot:")
      ? agentNote(`[Team result · ${t.handle.slice(4)} · done`)
      : agentNote(`[Background agent result · ${t.handle} · ${(Agents.recs[t.handle] || { v: {} }).v.status || "done"}`));
  } else if (current && current.pendingUser) { current.pendingUser = false; return; }
  else if (current) return;
  else { const q = $(".msg.user.queued", col); if (q) q.classList.remove("queued"); }
  current = argusMsg(); col.append(current.el);
  setBusy(true); thinking(true); scrollDown();
});

// One row per tool step: plain words on the row; the exact command or tool call and its
// output only inside the expanded row (mono).
const MAX_STEPS_SHOWN = 6;
function addStep(turn, id, name, args) {
  const box = turn.inline ? inlineGroup(turn) : turn.stepsEl;
  if (!turn.inline && (showSteps() || turn.open)) turn.stepsEl.style.display = "";
  // Gemini-style account rows: the service's own logo and name head the row, the plain line sits under it on the
  // rail. The row still opens to the exact call and its output.
  const app = STEPS.appInfo(name, args);
  const head = app
    ? `<div class="head" role="button" tabindex="0" aria-expanded="false"><span class="st"></span>${appMark(app)}<span class="apn">${esc(app.name)}</span><span class="sum"></span><span class="dur"></span><svg class="i sm chev" viewBox="0 0 16 16">${IC.down}</svg></div><div class="apline"><span class="ph">${esc(friendly(name, args))}</span></div>`
    : `<div class="head" role="button" tabindex="0" aria-expanded="false"><span class="st"></span><span class="skind">${Lucide.svg(STEPS.kindIcon(name, args), "i sm")}</span><span class="ph">${esc(friendly(name, args))}</span><span class="sum"></span><span class="dur"></span><svg class="i sm chev" viewBox="0 0 16 16">${IC.down}</svg></div>`;
  const s = h("div", "step run" + (app ? " app" : ""), `${head}
    <div class="body"><div class="blk"><span class="label">${esc(STEPS.detailLabel(name))}</span><pre class="cmd"></pre></div><div class="blk out"><span class="label">Output</span><pre class="res"></pre></div></div>`);
  fillDetail($(".cmd", s), name, args);
  s.dataset.tool = name; s._args = args;
  if (/^(file_write|write_file|create_file|file_edit|edit_file|str_replace)$/.test(name || "")) s.classList.add("writes"); // code, not a "$ command"
  box.append(s); turn.steps[id] = s; turn.order.push(s);
  if (!turn.inline) foldSteps(turn);
  foldEchoes(turn);
  return s;
}

// The logo beside an app row's name: the brand's own mark from icons/, or a quiet plug for an app with none.
function appMark(app) {
  const l = STEPS.appLogo(app.id);
  if (l) return `<span class="aplogo${l.mono ? " mono" : ""}"><img src="icons/${l.file}.svg" alt="" draggable="false"></span>`;
  return `<span class="aplogo plug">${Lucide.svg("plug", "i sm")}</span>`;
}

// Unreleased (the owner, 9 Dec 2026: "a lighter background and green and red for lines added and removed"): an edit's
// opened row is a diff, one line per row, removed lines red and added lines green with a +/− gutter; a written file is
// its numbered lines. The path sits on top with the counts. Anything else stays plain text.
function fillDetail(pre, name, args) {
  const text = STEPS.detail(name, args);
  const edit = /^(file_edit|edit_file|str_replace)$/.test(name || ""), write = /^(file_write|write_file|create_file)$/.test(name || "");
  if (!edit && !write) { pre.textContent = text; return; }
  let lines = String(text).split("\n"), path = "";
  const isBody = l => /^[+-] /.test(l) || /^\s*\d+  /.test(l);
  if (lines.length > 2 && lines[1] === "" && !isBody(lines[0])) { path = lines[0]; lines = lines.slice(2); }
  if (edit && !lines.some(l => /^[+-] /.test(l))) { pre.textContent = text; return; } // not the +/- shape (raw JSON)
  pre.textContent = ""; pre.classList.add("diff");
  let add = 0, del = 0;
  const rows = lines.map(l => {
    let cls = "d-ctx", g = "", code = l, m;
    if (edit && l.startsWith("+ ")) { cls = "d-add"; g = "+"; code = l.slice(2); add++; }
    else if (edit && l.startsWith("- ")) { cls = "d-del"; g = "\u2212"; code = l.slice(2); del++; }
    else if (write && (m = /^(\s*\d+)  ([\s\S]*)$/.exec(l))) { g = m[1].trim(); code = m[2]; add++; }
    const r = h("span", "dl " + cls); const gs = h("span", "g"); gs.textContent = g; const cs = h("span", "c"); cs.textContent = code || " ";
    r.append(gs, cs); return r;
  });
  if (path) {
    const head = h("span", "dpath"); const p = h("span", "dp"); p.textContent = path;
    const n = h("span", "dn"); n.innerHTML = (add ? `<b class="na">+${add}</b>` : "") + (del ? `<b class="nd">\u2212${del}</b>` : "");
    head.append(p, n); pre.append(head);
  }
  pre.append(...rows);
}

// Benchmark 2026-12-15 #17: a code block in the reply that repeats a step's call (tool JSON, the script it ran) folds
// behind that step's row: a quiet chip takes its place and opens the row, which already shows the exact call.
function foldEchoes(turn) {
  if (!turn || !turn.el || !turn.order || !turn.order.length) return;
  const steps = turn.order.map(s => ({ name: s.dataset.tool, args: s._args }));
  $$(".md .code:not(.diagram)", turn.el).forEach(blk => {
    if (blk.closest(".step")) return;
    const pre = $("pre", blk); if (!pre) return;
    const i = STEPS.echoOf(pre.textContent, steps); if (i < 0) return;
    const step = turn.order[i];
    const json = /^\s*[{[]/.test(pre.textContent);
    const chip = h("button", "echo", `${Lucide.svg("code", "i sm")}<span>${json ? "Tool call" : "Script"} · in its step</span>`);
    chip.type = "button"; chip.title = "Open the step that ran it";
    chip.onclick = () => {
      if (!turn.open && (turn.inline ? turn.el.classList.contains("hidesteps") : turn.stepsEl.style.display === "none")) turn.workEl.click();
      if (step.classList.contains("hide")) { turn.expanded = true; foldSteps(turn); }
      const head = $(".head", step);
      if (head && head.getAttribute("aria-expanded") !== "true") head.click();
      step.scrollIntoView({ block: "nearest" });
    };
    blk.replaceWith(chip);
  });
}

// Older steps fold behind one "N earlier steps" line.
function foldSteps(turn) {
  const vis = turn.order.filter(s => !s.dataset.dup);
  let more = $(".more", turn.stepsEl);
  if (vis.length <= MAX_STEPS_SHOWN || turn.expanded) { if (more) more.remove(); vis.forEach(s => s.classList.remove("hide")); return; }
  const hidden = vis.slice(0, vis.length - MAX_STEPS_SHOWN);
  vis.forEach(s => s.classList.toggle("hide", hidden.includes(s)));
  if (!more) { more = h("button", "more"); more.onclick = () => { turn.expanded = true; foldSteps(turn); }; turn.stepsEl.prepend(more); }
  more.textContent = `${hidden.length} earlier step${hidden.length > 1 ? "s" : ""} · show`;
}

const isBad = r => /^Error|^exit [1-9]|did NOT approve|^Refused|^Argus couldn't|^Tool error/.test(r || "");
function summary(result) {
  const lines = String(result || "").split("\n").map(x => x.trim()).filter(Boolean);
  let first = lines[0] || "";
  first = first.replace(/^Error in [\w_]+:\s*/, "").replace(/^Error:\s*/, "");
  return first.length > 90 ? first.slice(0, 90) + "…" : first;
}

function finishStep(turn, s, result) {
  if (!s) return;
  s.classList.remove("wait");
  // 0.33.1: a call Go didn't run (declined, stopped, held after a no, Plan mode, blocked) is neither done nor failed:
  // its row says what didn't happen and why, in a quiet tone ("Didn't write hello.txt · Declined").
  if (STEPS.notRun(result)) {
    s.classList.remove("run", "live", "ok", "bad"); s.classList.add("skip");
    s.dataset.err = "";
    s.querySelector(".sum").textContent = STEPS.notRunWhy(result);
    s.querySelector(".dur").textContent = "";
    s.querySelector(".res").textContent = String(result || "").trim();
    const n = STEPS.notDone(s.dataset.tool, s._args);
    s.querySelector(".ph").innerHTML = `<span class="pv">${esc(n.verb)}</span> <span class="po">${esc(n.obj)}</span>`;
    return;
  }
  // An expired or missing sign-in is a one-tap fix, not a failure: a calm "Needs reconnect", never red.
  if (STEPS.needsSignIn(result)) {
    s.classList.remove("run", "live", "ok", "bad"); s.classList.add("skip", "needs");
    s.dataset.err = "";
    s.querySelector(".sum").textContent = "Needs reconnect";
    s.querySelector(".dur").textContent = "";
    s.querySelector(".res").textContent = String(result || "").trim();
    return;
  }
  const bad = isBad(result);
  const declined = /did NOT approve|declined/i.test(result || "");
  s.classList.remove("run", "live"); s.classList.add(bad ? "bad" : "ok"); s._live = "";
  { const l = s.querySelector(".blk.out .label"); if (l && l.textContent === "Output · live") l.textContent = "Output"; }
  const sum = summary(result);
  s.dataset.err = bad ? sum : "";
  // A failed step says so in plain words; what went wrong is inside the expanded row.
  s.querySelector(".sum").textContent = bad ? (declined ? "Declined" : "Failed") : "";
  // Only steps that took a noticeable time show it.
  if (s._t0) { const d = (Date.now() - s._t0) / 1000; s.querySelector(".dur").textContent = d < 1 ? "" : d < 60 ? d.toFixed(d < 10 ? 1 : 0) + "s" : Math.floor(d / 60) + "m " + Math.round(d % 60) + "s"; }
  s.querySelector(".res").textContent = String(result || "").trim() || "(no output)";
  // 0.21.0 Antigravity rows: "Ran the tests ⛉ ›", "Analyzed ▢ vite.config.ts #L1-40 ›".
  const r = STEPS.row(s.dataset.tool, s._args, result);
  const fileIc = r.file ? `<svg class="i sm fic" viewBox="0 0 16 16">${IC.file}</svg>` : "";
  const shield = r.shell ? `${Lucide.svg("shield", "i sm shield")}` : "";
  s.querySelector(".ph").innerHTML = `${r.verb ? `<span class="pv">${esc(r.verb)}</span> ` : ""}${fileIc}<span class="po">${esc(r.obj)}</span>${r.range ? ` <span class="pr">${esc(r.range)}</span>` : ""}${shield}`;
  // The same step again collapses into the previous row with a ×N count: the same error, or the same finished
  // step with the same words ("Checked your memory" twice). The count opens the folded rows, so each one's call and
  // output stay one tap away.
  // Benchmark 2026-12-15 #18: a run of "Ran a Python script" rows, some red, read as broken. The same kind of step
  // folds whether it worked or failed, and a failed step that a later one of its kind got past reads "Retried" in a
  // calm tone instead of a red "Failed".
  s.dataset.own = bad ? "bad" : "ok";
  if (turn) {
    const i = turn.order.indexOf(s), prev = turn.order.slice(0, i).reverse().find(x => !x.dataset.dup);
    const samePhrase = prev && !prev.classList.contains("app") && !s.classList.contains("app") && $(".ph", prev).textContent === $(".ph", s).textContent;
    const same = prev && prev.dataset.tool === s.dataset.tool && !prev.classList.contains("run") && prev.dataset.own && (bad
      ? (prev.classList.contains("bad") && prev.dataset.err === sum) || samePhrase
      : samePhrase);
    if (!bad) turn.order.slice(0, i).forEach(x => { if (x.dataset.tool === s.dataset.tool && x.dataset.own === "bad") calmRetried(x); });
    if (same) {
      s.dataset.dup = "1"; s.classList.add("hide");
      (prev._dups = prev._dups || []).push(s);
      const n = (+prev.dataset.n || 1) + 1; prev.dataset.n = n;
      let rep = $(".rep", prev);
      if (!rep) {
        rep = h("span", "rep"); rep.setAttribute("role", "button"); rep.tabIndex = 0;
        rep.onclick = e => { e.stopPropagation(); const show = !prev.classList.contains("dupsopen"); prev.classList.toggle("dupsopen", show); prev._dups.forEach(x => x.classList.toggle("hide", !show)); rep.setAttribute("aria-expanded", show); };
        prev.querySelector(".sum").after(rep);
      }
      rep.textContent = "×" + n; rep.title = `Done ${n} times · show each`;
      if (prev.classList.contains("dupsopen")) s.classList.remove("hide");
      groupTone(prev);
      foldSteps(turn);
    }
  }
}
// A failed step that a later step of its kind got past: calm, "Retried", never red. Its output still says what failed.
function calmRetried(x) {
  if (x.dataset.own !== "bad" || /Declined/.test($(".sum", x).textContent)) return;
  x.classList.remove("bad"); x.classList.add("ok", "retried"); x.dataset.err = "";
  if (!x._dups || !x._dups.length) $(".sum", x).textContent = "Retried";
  else groupTone(x);
}
// A folded group's head shows how the group ended: worked (after retries, calm), or still failing (red).
function groupTone(head) {
  const all = [head, ...(head._dups || [])], last = all[all.length - 1];
  const failed = all.some(x => x.dataset.own === "bad"), ok = last.dataset.own === "ok";
  head.classList.toggle("bad", !ok); head.classList.toggle("ok", ok); head.classList.toggle("retried", ok && failed);
  $(".sum", head).textContent = ok ? (failed ? "Retried" : "") : "Failed";
  if (ok) all.forEach(x => { if (x !== head && x.dataset.own === "bad") { x.classList.remove("bad"); x.classList.add("ok", "retried"); $(".sum", x).textContent = "Retried"; } });
}

function routeMeta(turn, d) {
  if (!turn || $(".meta", turn.el)) return;
  const m = h("div", "meta");
  const secs = d && d.seconds ? ` · ${d.seconds.toFixed(1)}s` : "";
  // Argus Cloud: just "Argus Cloud", no provider, model or "X didn't answer, so Y did" (v0.19.1, as on mobile).
  if (d && window.CloudModels && CloudModels.on()) d = Object.assign({}, d, { route: (BrandName.NAME + " Cloud"), note: "" });
  if (d && window.PRIVACY) d = Object.assign({}, d, { route: PRIVACY.route(d.route), note: PRIVACY.note(d.note) });
  // A route dot with no route name beside it said nothing (2026-12-15 review, item 15): no name, no dot.
  const route = (d && d.route) || "";
  m.innerHTML = `${route || secs ? `<span class="route">${route ? `<span class="dot${d && d.keyless ? " off" : ""}"></span>` : ""}${esc(route)}${secs}</span>` : ""}${d && d.note ? `<span class="note">${esc(d.note)}</span>` : ""}<span class="grow"></span><span class="acts"><button class="btn ghost xs cp" title="Copy answer">${icon("copy", "i sm")}</button><button class="btn ghost xs rt" title="Ask again">${icon("retry", "i sm")}</button></span>`;
  const text = turn.text;
  $(".cp", m).onclick = () => navigator.clipboard.writeText(text);
  $(".rt", m).onclick = () => retry();
  turn.el.append(m);
}

// ---------- Continue: pick up a reply that was cut off ----------
// Shown when a reply hit the model's output limit, the stream broke, the user pressed
// Stop, an error ended it part-way, or it ran out of steps. The model sees what it
// already wrote (Go keeps the partial text) and carries on from there.
const CONTINUE_TAG = "[Continue]";
const CONTINUE_TEXT = CONTINUE_TAG + " Pick up exactly where you stopped.";
function continueReply() {
  $$(".contbtn").forEach(b => b.closest(".cutrow") ? b.closest(".cutrow").remove() : b.remove());
  sendText(CONTINUE_TEXT, [], []);
}
function continueBtn(cls = "accent") {
  const b = h("button", `btn sm ${cls} contbtn`, `${icon("retry", "i sm")}Continue`);
  b.title = "Carry on from where the reply stopped";
  b.onclick = e => { e.stopPropagation(); continueReply(); };
  return b;
}
// 0.31.0: a reply that says it ran or changed something on a turn where no command ran gets this tag. It states a
// fact (nothing ran this turn); it doesn't say the reply is wrong.
function noRunTag(target) {
  if (!target || $(".noruntag", target)) return;
  target.append(h("div", "noruntag", `<span class="label">No command ran this turn</span>`));
}

// Unreleased (plan step 4): proof of work. The receipt is every tool call the turn made, built from the calls
// (never the reply's words); "Not backed by a tool" lists each claim in the reply no call backs.
// In the chat it belongs with the steps: shown when Settings › Show steps is on, never as a "2 tool calls · 1.0s"
// chip under every plain reply. A background agent's report (always) keeps it: nobody watched that work happen.
// A claim no call backs still shows its tag either way (unprovenTag).
function receiptRow(target, d, always) {
  if (!target || !d || !d.receipt || !d.receipt.length || $(".receipt", target) || (!always && !showSteps())) return;
  const rows = d.receipt.map(it => `<li class="${it.ok ? "ok" : "bad"}"><span class="tool">${esc(it.tool)}</span>` +
    (it.on ? ` <span class="on">${esc(it.on)}</span>` : "") +
    ` <span class="out">${esc(it.outcome)}</span> <span class="sec">${(it.seconds || 0).toFixed(1)}s</span></li>`).join("");
  const el = h("details", "receipt", `<summary>${esc(d.receipt_line || "")}</summary><ul>${rows}</ul>`);
  target.append(el);
}
function unprovenTag(target, list) {
  if (!target || !list || !list.length || $(".unproven", target)) return;
  target.append(h("div", "unproven", `<span class="label">Not backed by a tool this turn</span><ul>${list.map(x => `<li>${esc(x)}</li>`).join("")}</ul>`));
}

function cutRow(target, why) {
  if (!target || $(".cutrow", target)) return;
  const row = h("div", "cutrow", `<span class="label">${esc(why)}</span><span class="grow"></span>`);
  row.append(continueBtn());
  target.append(row);
}

// The attempts behind an error card's Details: the same model saying the same thing folds into one row with its count.
function errorAttempts(list) {
  const out = [], seen = new Map();
  for (const f of list || []) {
    const k = (f.name || "") + "\n" + (f.message || "");
    if (seen.has(k)) { seen.get(k).n++; continue; }
    const row = { name: f.name || "", message: f.message || "", n: 1 }; seen.set(k, row); out.push(row);
  }
  return out;
}
// The error card: one plain sentence and actions; the attempts and raw text behind Details.
function errorCard(target, e) {
  if (typeof e === "string") e = { message: e, detail: "" };
  if (window.PRIVACY) { // 0.19.16: what failed is said plainly, never which provider or model
    const P = PRIVACY;
    e = Object.assign({}, e, { message: P.scrub(e.message), detail: P.scrub(e.detail), failures: (e.failures || []).map(f => ({ name: P.route(f.name), message: P.scrub(f.message) })) });
  }
  // Benchmark 2026-12-15 #16: eight failed attempts drew eight identical rows ("Argus can't reach Argus") over the
  // card. The card is one plain line and one Retry; the attempts (same ones folded, with a ×N count) sit behind Details.
  const fails = errorAttempts(e.failures);
  const tries = fails.reduce((t, f) => t + f.n, 0);
  const card = h("div", "card err");
  const setup = e.kind === "setup";
  card.innerHTML = `<div class="title"><span class="label ink">${setup ? "Set up a model" : "Couldn't finish"}</span></div>
    <div class="msgtext">${esc(e.message || "Something went wrong.")}</div>
    <div class="actions"></div>
    <div class="errmore">${tries > 1 ? `<div class="fails">${fails.map(f => `<div><span class="n">${esc(f.name)}</span><span>${esc(f.message)}${f.n > 1 ? ` <span class="label weak">×${f.n}</span>` : ""}</span></div>`).join("")}</div>` : ""}<pre></pre></div>`;
  const acts = $(".actions", card);
  const btn = (cls, html, fn) => { const b = h("button", "btn sm " + cls, html); b.onclick = fn; acts.append(b); return b; };
  if (setup) btn("accent", `${icon("key", "i sm")}Add a model`, () => addModels());
  else if (e.kind !== "steps") btn("accent", `${icon("retry", "i sm")}Retry`, () => retry());
  if (e.kind !== "steps") { const sw = btn("line", `${icon("layers", "i sm")}Switch model`, ev => { ev.stopPropagation(); modelPopover(sw); }); sw.dataset.pop = "1"; }
  if (e.kind === "steps" || e.partial) acts.prepend(continueBtn(e.kind === "steps" ? "accent" : "line"));
  if ((e.detail && e.detail !== e.message) || tries > 1) {
    const db = btn("ghost", "Details", () => card.classList.toggle("open"));
    if (tries > 1) db.title = tries + " attempts";
  }
  $("pre", card).textContent = e.detail && e.detail !== e.message ? e.detail : "";
  target.append(card);
}

// ---------- events from Go ----------
on("thinking", () => { if (current) thinking(true); });
// Backend progress lines can carry raw commands ("Running: cat …"): only plain words reach the line.
on("status", t => { const p = STEPS.plainStatus(window.PRIVACY ? PRIVACY.scrub(t) : t); if (current && p) thinking(true, p); });
// v0.23.1: tokens arrive faster than the screen refreshes. Each one used to re-run MD.render over the whole reply,
// replace its innerHTML and read #log's scroll metrics (a forced layout) — per token. Now text is appended at once
// and the reply is rendered and scrolled at most once per animation frame; a final render cancels a pending one.
on("delta", d => {
  if (!current) return;
  thinking(false);
  turnText(current, d);
  const turn = current;
  if (turn._draw || turn._drawWait) return;
  // perf (Dec 2026): a long reply costs more to re-render each frame (MD.render runs over the whole answer). When a
  // frame's render took longer than a few ms, the next one waits about three times that long, so the main thread
  // keeps most of each second for typing, scrolling and dragging. Short replies still render every frame.
  const go = () => { turn._drawWait = 0; turn._draw = requestAnimationFrame(() => {
    turn._draw = 0; if (!(turn.el && turn.el.isConnected)) return;
    const t0 = performance.now(); renderAnswer(turn, false); scrollDown(); turn._cost = performance.now() - t0;
  }); };
  const wait = turn._cost > 6 ? Math.min(250, turn._cost * 3) : 0;
  if (wait) turn._drawWait = setTimeout(go, wait); else go();
});
// 0.24.5: Go took back the words the model just streamed (it gave up on a name it didn't know and is searching
// instead): they leave the live answer and the turn's text.
on("retract", d => {
  if (!current || !d) return;
  const t = String(d.text || "");
  const cut = (x) => { const i = x.lastIndexOf(t); return t && i >= 0 && x.slice(i).trim() === t.trim() ? x.slice(0, i).replace(/\s+$/, "") : x; };
  if (current._drawWait) { clearTimeout(current._drawWait); current._drawWait = 0; }
  if (current._draw) { cancelAnimationFrame(current._draw); current._draw = 0; }
  current.text = cut(current.text);
  if (current.inline) current.seg = cut(current.seg);
  renderAnswer(current, false);
});
on("tool", t => {
  if (!current) return;
  dropFileStreams(current); // Unreleased: the live preview gives way to the real step and its approval card
  if (Agents.isMainTool(t.name)) { thinking(true, t.name === "dispatch_agent" || t.name === "agent_start" ? "Handing this to a background agent" : t.name === "dispatch_specialist" ? "Briefing a specialist" : t.name === "apply_specialist" ? "Applying a specialist's changes" : /specialist/.test(t.name) ? "Checking on the specialists" : "Checking on your agents"); return; }
  if (t.name === "request_secret") { thinking(false); return; } // 0.40.0: its form card is the step (secret_form)
  if (t.name === "ask_user") { thinking(false); (current.asks = current.asks || {})[t.id] = true; return; } // its card is the step (chat_question)
  thinking(false);
  if (current.text) current.text += "\n\n";
  addStep(current, t.id, t.name, t.args)._t0 = Date.now();
  thinking(true, friendly(t.name, t.args));
  scrollDown();
});
// Unreleased (the owner, 6 Dec 2026): a file the model is writing shows as it is typed. Go sends file_stream with each
// new piece of the file's text (pure_stream.go); nothing is on disk until the whole call has arrived and was approved.
function fileStreamBox(turn) {
  if (turn.inline) return inlineGroup(turn);
  if (showSteps() || turn.open) turn.stepsEl.style.display = "";
  return turn.stepsEl;
}
function dropFileStreams(turn) {
  if (!turn || !turn.fileStreams) return;
  Object.values(turn.fileStreams).forEach(c => c.el.remove());
  turn.fileStreams = {};
}
on("file_stream", d => {
  if (!current || !d) return;
  thinking(false);
  const turn = current;
  turn.fileStreams = turn.fileStreams || {};
  let c = turn.fileStreams[d.slot];
  if (d.drop) { if (c) { c.el.remove(); delete turn.fileStreams[d.slot]; } return; } // held text was prose, not a file
  if (!c) {
    const el = h("div", "step run filestream", `<div class="head"><span class="st"></span><span class="ph"></span><span class="sum"></span></div><pre class="fs-code"></pre>`);
    fileStreamBox(turn).append(el);
    c = turn.fileStreams[d.slot] = { el, code: $(".fs-code", el), lines: 0 };
  }
  const verb = d.tool === "file_edit" ? "Editing" : "Writing";
  if (d.path) $(".ph", c.el).textContent = `${verb} ${d.path}`;
  else if (!$(".ph", c.el).textContent) $(".ph", c.el).textContent = `${verb} a file`;
  if (d.append) {
    c.code.append(document.createTextNode(d.append));
    c.lines += (d.append.match(/\n/g) || []).length;
    $(".sum", c.el).textContent = `${c.lines + 1} lines`;
    c.code.scrollTop = c.code.scrollHeight;
  }
  if (d.done) {
    c.el.classList.remove("run");
    $(".sum", c.el).textContent = `${d.lines || c.lines} lines · not saved yet`;
  }
  scrollDown();
});
// Unreleased: the verify gate held a reply back (a changed file has no passing check) and the turn goes on.
function verifyNote(turn, cls, html) {
  if (!turn) return;
  const box = fileStreamBox(turn);
  let n = $(".verifynote." + cls, box);
  if (!n) { n = h("div", "verifynote " + cls); box.append(n); }
  n.innerHTML = html;
  scrollDown();
}
on("gate", g => {
  if (!current || !g) return;
  const red = (g.files || []).filter(f => !f.green);
  if (!red.length) return;
  verifyNote(current, "gate", `<span class="label">Not done yet</span> ${red.map(f => `<span class="mono">${esc(f.path)}</span> · ${esc(f.why || "")}`).join("<br>")}`);
  reviewing("Checking the code before answering", `${red.length} file${red.length > 1 ? "s" : ""} still need a passing check. ${BrandName.NAME} is fixing ${red.length > 1 ? "them" : "it"}; the app is free to use meanwhile.`);
});
// Unreleased: a new message stopped a turn whose code had no passing check yet; a background verifier took the files.
on("handoff", h => {
  if (!h) return;
  const n = (h.files || []).filter(f => !f.green).length || 1;
  toast(`Checking ${n} unverified file${n > 1 ? "s" : ""} in the background (${h.handle}). You'll hear back here when ${n > 1 ? "they're" : "it's"} green.`, "ok");
});
on("critic", c => {
  if (!current || !c) return;
  if (c.state === "running") { reviewing("Reviewing the code", `The answer is written. ${BrandName.NAME} is reading the changes for mistakes before calling it done; the app is free to use meanwhile.`); return; }
  clearReview();
  if (c.state === "pass") verifyNote(current, "critic", `<span class="label">Review</span> no problems found`);
  else if (c.state === "fail") verifyNote(current, "critic", `<span class="label">Review found ${c.issues.length} problem${c.issues.length > 1 ? "s" : ""}</span><ul>${c.issues.map(i => `<li><span class="mono">${esc(i.file || "")}${i.line ? ":" + i.line : ""}</span> ${esc(i.problem)}</li>`).join("")}</ul>`);
});
// Unreleased (the owner, 11 Dec 2026): a deep request's task note (pure_notes.go) and the review of the answer
// against it. The note folds away; the review says what it found in the reply's own words.
// Benchmark 2026-12-15 #12: the plan is internal. Its row shows only with Settings › Show steps on, and a reply that
// starts by repeating the note (its Goal line and the sections after it) has that part left out.
on("task_note", d => {
  if (!current || !d || !d.note) return;
  current._note = String(d.note);
  if (!showSteps()) return;
  verifyNote(current, "tasknote", `<details><summary><span class="label">Task note</span> ${esc((String(d.note).match(/Goal:\s*(.*)/i) || [, "the plan"])[1])}</summary><pre class="mono">${esc(d.note)}</pre></details>`);
});
on("review", r => {
  if (!current || !r) return;
  if (r.state === "running") { reviewing("Reviewing the answer", `${BrandName.NAME} is checking the answer against its task note before you see it; the app is free to use meanwhile.`); return; }
  clearReview();
  const is = r.issues || [];
  if (r.state === "pass") verifyNote(current, "areview", `<span class="label">Answer reviewed</span> no problems found`);
  else if (r.state === "fix") verifyNote(current, "areview", `<span class="label">Review sent the answer back: ${is.length} problem${is.length === 1 ? "" : "s"}</span><ul>${is.map(i => `<li>${i.where ? `<b>${esc(i.where)}</b> ` : ""}${esc(i.problem)}</li>`).join("")}</ul>`);
});
function verifyRow(target, d) {
  if (!target || !d) return;
  const u = d.unverified || [];
  const v = d.verify || [];
  if (!v.length) return;
  if (u.length) target.append(h("div", "unproven verify-bad", `<span class="label">Not verified</span><ul>${u.map(x => `<li><span class="mono">${esc(x.path)}</span> · ${esc(x.why)}</li>`).join("")}</ul>`));
  else target.append(h("div", "verify-ok", `<span class="label">Checked</span> ${v.map(x => `<span class="mono">${esc(x.path)}</span>`).join(", ")} passed ${v.length > 1 ? "their checks" : "its checks"}`));
}
on("tool_done", t => {
  if (!current) return;
  const s = current.steps[t.id];
  if (!s && /^(Saved|Replaced|Not saved)/.test(String(t.result || ""))) { thinking(true); return; } // request_secret's card already folded
  if (!s && current.asks && current.asks[t.id]) { // ask_user: its card is the step; a call that showed no card (refused, Full access) gets a row
    if (!askShown[t.id]) finishStep(current, addStep(current, t.id, "ask_user", ""), t.result);
    thinking(true); return;
  }
  finishStep(current, s, t.result);
  if (view === "design" && s && /^file_(write|edit)$/.test(s.dataset.tool)) reloadPreview();
});
// Live output (the owner, 15 Dec 2026): a running command's lines show in its expanded step as they land, so an
// install or a build is watched rather than waited on. The finished result replaces them (finishStep).
const LIVE_MAX = 64000;
// A carriage return rewrites its line, as in a terminal (progress bars); a ESC colour code shows as nothing.
function liveShow(raw) {
  return raw.replace(/\r\n/g, "\n").replace(/\x1b\[[0-9;?]*[A-Za-z]/g, "").split("\n").map(l => {
    if (!l.includes("\r")) return l;
    const parts = l.split("\r"); let k = parts.length - 1;
    while (k > 0 && parts[k] === "") k--;
    return parts[k];
  }).join("\n");
}
on("tool_out", t => {
  if (!current || !t || !t.text) return;
  const s = current.steps[t.id];
  if (!s || !s.classList.contains("run")) return; // finished: its result is already there
  const res = s.querySelector(".res");
  if (!res) return;
  s._live = ((s._live || "") + t.text).slice(-LIVE_MAX);
  const atEnd = res.scrollHeight - res.scrollTop - res.clientHeight < 24;
  res.textContent = liveShow(s._live);
  if (!s.classList.contains("live")) { s.classList.add("live"); const l = s.querySelector(".blk.out .label"); if (l) l.textContent = "Output · live"; }
  if (atEnd) res.scrollTop = res.scrollHeight; // follow the newest line unless they scrolled up to read
});
on("repair", r => {
  if (!current) return;
  // 0.36.0: only dropped calls make a note. The pure chat's repairs (a name or argument shape mapped to ours, a call
  // recovered from text) dropped nothing, and read "Skipped 0 malformed tool call…".
  const n = (r && r.dropped || []).length;
  if (!n) return;
  if (showSteps() || current.open) current.stepsEl.style.display = "";
  let fx = $(".fixnote", current.stepsEl);
  if (!fx) { fx = h("div", "fixnote"); current.stepsEl.append(fx); }
  fx.dataset.n = (+fx.dataset.n || 0) + n;
  fx.textContent = `Skipped ${fx.dataset.n} malformed tool call${fx.dataset.n > 1 ? "s" : ""} from the model and asked it again.`;
  fx.title = (r.dropped || []).join("\n");
});
on("route", r => { if (r && r.route) answeredBy(r.route, r.note); });
// Benchmark 2026-12-15 #19: the chip went from Auto to a small model mid-session with no word, and that model then
// hit its context limit. When the model that answers is not the one that answered before (or, on a fixed pick, not
// the one picked), the answer says so in one quiet line, with the reason when there is one, and the chip says what
// it changed from.
let lastRoute = "";
function answeredBy(route, why) {
  const before = lastRoute || (S.selection && !S.selection.auto ? chipLabel(S.selection.label) : "");
  setModel(route);
  const now = chipLabel(route);
  lastRoute = now;
  const chip = $("#route");
  if (chip && chip._changed && now === before) chip.title = chip._changed; // the same answer's second word on it
  if (!now || !before || now === before) return;
  if (chip) { chip.title = chip._changed = `Changed from ${before} to ${now} · click to switch`; chip.classList.add("changed"); clearTimeout(chip._chT); chip._chT = setTimeout(() => { chip.classList.remove("changed"); chip._changed = ""; }, 6000); }
  if (!current || !current.el || $(".modelnote", current.el)) return;
  const reason = why ? (window.PRIVACY ? PRIVACY.note(why) : why) : "";
  const n = h("div", "modelnote", `${icon("layers", "i sm")}<span>Answered by ${esc(now)}, not ${esc(before)}${reason ? " · " + esc(reason) : ""}</span>`);
  current.el.append(n);
}
// The chip's words for a route label (what setModel would show).
function chipLabel(label) {
  if (!label) return "";
  if (window.CloudModels && CloudModels.on()) return BrandName.NAME + " Cloud";
  return window.PRIVACY ? PRIVACY.route(label) : label;
}
// Token meter (long-chat engine): the live card shows in/out. 0.24.2: no "start a fresh chat" offer any more.
// Keeping a long chat within the model's limit is the app's job (longchat_app.go compacts it quietly).
on("tokens", t => {
  if (!t) return;
  if (current) { current.tokens = t; current.bytes = (current.bytes || 0) + (t.bytes || 0); if (current.workEl && !current.finished && current.workEl.classList.contains("live")) liveMeta(current); }
});
on("model", m => { if (m) { lastRoute = ""; const c = $("#route"); if (c) c._changed = ""; setModel(m.label, m.selection); } }); // a new pick: the next answer is from it
on("confirm", c => {
  if (c.agent && Agents.confirm(c)) return; // a background agent's approval shows on its card
  if (c.bot && window.Bots && Bots.confirm(c)) return; // 0.25.0: a bot's approval shows on its thread
  thinking(false);
  // 0.33.1: the step that asked waits visibly ("Needs your OK"). The status line keeps its words (the owner, 2026-12-02).
  const step = current ? [...current.order].reverse().find(x => x.classList.contains("run")) : null;
  if (step) {
    step.classList.add("wait");
    step.querySelector(".sum").textContent = "Needs your OK";
  }
  const btns = c.always
    ? `<button class="btn accent sm yes">Allow once</button><button class="btn line sm al">${c.always_rule ? `Always allow <span class="mono">${esc(c.always_rule)}</span>` : "Always allow"}</button><button class="btn ghost sm no">Don't allow</button>`
    : `<button class="btn accent sm yes">Yes, do it</button><button class="btn line sm no">No</button>`;
  // 0.34.0: a file card shows its change as a unified diff under the path.
  // 0.35.0: an input card (job_input) names the job it goes to under the text: "Job 2 · npm run dev".
  // 0.36.0: a code card (run_code) names its language, an install card (install_tool) its packages and manager, and a
  // card's "why" (a git push, a change that discards work, admin rights) sits under them.
  const jobLine = (c.kind === "input" && c.job ? `<div class="cf-job"><span class="cf-jn">Job ${esc(String(c.job))}</span>${c.job_cmd ? ` · <span class="mono">${esc(c.job_cmd)}</span>` : ""}</div>` : "")
    + (c.kind === "code" && c.lang ? `<div class="cf-job"><span class="cf-jn">${esc(c.lang)}</span> · runs from a temporary file in the working folder</div>` : "")
    + (c.kind === "install" && c.pkgs ? `<div class="cf-job"><span class="cf-jn">${esc(c.pkgs)}</span>${c.manager ? ` · with ${esc(c.manager)}` : ""}</div>` : "")
    + (c.why && /^(git|code|install|fetch|memory)$/.test(c.kind || "") ? `<div class="cf-job cf-why">${esc(c.why)}</div>` : "");
  const card = h("div", "card confirm" + (c.diff ? " filecard" : "") + (c.kind === "input" ? " inputcard" : "") + (c.kind === "code" ? " codecard" : "") + (c.kind === "install" ? " installcard" : "") + (c.kind === "memory" ? " memcard" : ""), `<div class="title"><span class="label acc">${esc(c.title)}</span></div><div class="detail">${esc(c.detail)}</div>${jobLine}
    ${c.diff ? `<pre class="cf-diff">${diffHTML(c.diff)}</pre>` : ""}<div class="actions">${btns}</div>`);
  const done = choice => {
    delete openConfirms[c.id];
    API().AnswerChoice(c.id, choice);
    card.classList.add("done");
    card.querySelector(".actions").innerHTML = `<span class="label">${choice === "always" ? (c.always_rule ? "Always allowed · " + esc(c.always_rule) : "Always allowed") : choice === "once" ? "Approved" : "Declined"}</span>`;
    foldConfirm(card, c, choice);
    if (step) {
      step.classList.remove("wait");
      step.querySelector(".sum").textContent = "";
    }
    thinking(true);
  };
  card.querySelector(".yes").onclick = () => done("once");
  card.querySelector(".no").onclick = () => done("no");
  if (c.always) card.querySelector(".al").onclick = () => done("always");
  openConfirms[c.id] = { card, c, step };
  // v0.24.1: the card sits in the turn above its reply (never under it), so the answer is always the last thing.
  // 0.24.5: and it stays where it appeared, right after the step that asked. The words so far are frozen above
  // it and the step group is closed, so later steps and words start below the card instead of piling up above
  // it (which pushed every approval to the bottom of the turn).
  if (current && current.mdEl && current.mdEl.parentNode === current.el) {
    if (current.inline) { freezeSeg(current); current.group = null; }
    current.el.insertBefore(card, current.mdEl);
    card.classList.add("placed");
  }
  else (current ? current.el : $("#log .col", pane)).append(card);
  ArgusMotion.grow(card);
  scrollDown(true);
});
// 0.34.0: a unified diff as lines coloured by kind (+ added, - removed, @@ hunk, ---/+++ file names).
function diffHTML(d) {
  return String(d || "").split("\n").map(l => {
    const k = /^(\+\+\+|---)( |$)/.test(l) ? "head" : l[0] === "+" ? "add" : l[0] === "-" ? "del" : /^@@/.test(l) ? "hunk" : /^… \d+ more lines$/.test(l) ? "rest" : "ctx";
    return `<span class="dl d-${k}">${esc(l) || " "}</span>`;
  }).join("");
}
// 0.34.0: the loop guard (Go, loopguard.go) counted near-identical calls this turn. One quiet row per tool, under
// the latest such step: "Loop guard · near-identical calls ×5 (file_read)" / "Argument similarity ~89%. Not run."
on("loopguard", d => {
  if (!current || !d) return;
  const t = STEPS.loopGuard(d);
  current.loopRows = current.loopRows || {};
  let row = current.loopRows[d.name];
  if (!row) {
    row = h("div", "loopg", `<div class="lg-t">${Lucide.svg("repeat", "i sm lg-ic")}<span></span></div><div class="lg-s"></div>`);
    row.setAttribute("role", "note");
    current.loopRows[d.name] = row;
  }
  row.classList.toggle("held", !d.ran);
  $(".lg-t span", row).textContent = t.title;
  $(".lg-s", row).textContent = t.sub;
  const s = current.steps[d.id];
  if (s && s.parentNode) s.after(row);
  else (current.inline ? inlineGroup(current) : current.stepsEl).append(row);
});
// 0.32.0: Stop ended a waiting approval (the turn is over, nothing ran): the card folds to "✕ Stopped" and its buttons
// go, so it can't be answered after the turn. Before, it stayed on screen waiting.
const openConfirms = {};
on("confirm_gone", d => {
  const o = d && openConfirms[d.id];
  if (!o) return;
  delete openConfirms[d.id];
  if (o.card.classList.contains("done")) return;
  o.card.classList.add("done", "gone");
  const acts = o.card.querySelector(".actions");
  if (acts) acts.innerHTML = `<span class="label">Stopped</span>`;
  foldConfirm(o.card, o.c, "no");
});
// Argus_Loop.md Invariant 7: a Full access floor card nobody answered in time counted as a no (askWithin in
// connectors.go). It folds to "✕ No answer · counted as No" and its buttons go, so a late tap can't approve it.
on("confirm_expired", d => {
  const o = d && openConfirms[d.id];
  if (!o) return;
  delete openConfirms[d.id];
  if (o.card.classList.contains("done")) return;
  o.card.classList.add("done", "gone");
  const acts = o.card.querySelector(".actions");
  if (acts) acts.innerHTML = `<span class="label">No answer · counted as No</span>`;
  foldConfirm(o.card, o.c, "no");
  if (o.step) { o.step.classList.remove("wait"); o.step.querySelector(".sum").textContent = ""; }
  thinking(true);
});
// 0.40.0 Secure forms (secretform.js): the card sits in the turn like an approval card, right after the step that
// asked; the values go straight to Go and never through an event. Saved, it folds to a pill.
on("secret_form", f => {
  if (!f || !window.SecretForm) return;
  thinking(false);
  SecretForm.show(f, card => {
    if (current && current.mdEl && current.mdEl.parentNode === current.el) {
      if (current.inline) { freezeSeg(current); current.group = null; }
      current.el.insertBefore(card, current.mdEl);
    } else (current ? current.el : $("#log .col", pane)).append(card);
    scrollDown(true);
  });
});
// Interactive questions in the main chat (pure_ask.go): ask_user's card (questions.js) sits in the turn like an
// approval card, right after the words that asked. Submit sends the answers through AnswerAgent and the card locks
// with the picks; Stop or a message sent instead folds it (chat_question_gone). The turn waits on it meanwhile.
const openAsks = {}; // question id -> { card, call }
const askShown = {}; // call ids whose card was shown
function chatAskCard(q, place) {
  const card = QuestionCard.build(q, t => {
    API().AnswerAgent(q.id, t);
    delete openAsks[q.id];
    QuestionCard.lock(card, "Answered");
    thinking(true);
  }, { cls: "card chat-q" });
  openAsks[q.id] = { card, call: q.call };
  if (q.call) askShown[q.call] = true;
  place(card);
  QuestionCard.focus(card);
  return card;
}
function placeInTurn(card) {
  if (current && current.mdEl && current.mdEl.parentNode === current.el) {
    if (current.inline) { freezeSeg(current); current.group = null; }
    current.el.insertBefore(card, current.mdEl);
  } else (current ? current.el : $("#log .col", pane)).append(card);
  scrollDown(true);
}
on("chat_question", q => {
  if (!q || !window.QuestionCard || openAsks[q.id]) return;
  thinking(false);
  chatAskCard(q, placeInTurn);
});
on("chat_question_gone", d => {
  const o = d && openAsks[d.id];
  if (!o) return;
  delete openAsks[d.id];
  QuestionCard.lock(o.card, d.why === "message" ? "Answered in chat" : d.why === "away" ? "No answer, decided" : "Stopped");
  o.card.classList.add("gone");
});
on("secret_form_done", d => { if (window.SecretForm) SecretForm.done(d); thinking(true); });
on("secret_form_gone", d => { if (window.SecretForm) SecretForm.gone(d); });
// v0.24.1: an answered approval folds to one line ("✓ Approved · Run a risky command · rm -rf …") that opens on a
// click, so a run with many approvals doesn't push its reply off screen.
function foldConfirm(card, c, choice) {
  const ok = choice !== "no";
  const first = String(c.detail || "").split("\n")[0];
  const sum = h("button", "cf-sum", `<span class="cf-ic ${ok ? "ok" : "no"}">${ok ? "✓" : "✕"}</span><span class="cf-st"></span><span class="cf-t">${esc(c.title || "")}</span><span class="cf-d mono">${esc(first)}</span><svg class="i sm chev" viewBox="0 0 16 16">${IC.down}</svg>`);
  sum.type = "button";
  const syncLabel = () => { const l = card.querySelector(".actions .label"); $(".cf-st", sum).textContent = (l && l.textContent) || (ok ? "Approved" : "Declined"); };
  syncLabel(); setTimeout(syncLabel, 0);
  sum.setAttribute("aria-expanded", "false");
  sum.onclick = () => { const open = card.classList.toggle("folded") === false; sum.setAttribute("aria-expanded", String(open)); };
  card.prepend(sum);
  card.classList.add("folded");
}
on("done", d => {
  thinking(false);
  $$(".msg.user.steer", pane).forEach(b => { b.classList.remove("steer"); b.classList.add("queued"); }); // Unreleased: read by the next turn (steer.go)
  const log0 = $("#log", pane);
  const following = log0 && log0.scrollHeight - log0.scrollTop - log0.clientHeight < 160;
  const turnEl = current && current.el;
  // v0.19.14: an ack ("Got it, … I'll confirm when it's set.") is a plain Argus bubble: no meta row.
  if (current && d && d.ack) { renderAnswer(current, true); finishWork(current); current.el.classList.add("ack"); }
  else if (current) { renderAnswer(current, true); finishWork(current, d && d.seconds); routeMeta(current, d); if (d && d.cut) cutRow(current.el, "The reply was cut off"); if (d && d.unproven && d.unproven.length) unprovenTag(current.el, d.unproven); else if (d && d.unbacked) noRunTag(current.el); receiptRow(current.el, d); verifyRow(current.el, d); dropFileStreams(current); }
  if (d && d.route) answeredBy(d.route, d.note);
  window.__lastReply = current && current.el; current = null; setBusy(false); scrollDown(); refreshSide();
  // v0.24.1: keep the reply's start in view. A long reply scrolls to its first line rather than its last.
  if (following && turnEl && log0 && turnEl.querySelector(".card.confirm")) {
    const md = turnEl.querySelector(".md") || turnEl;
    const top = md.getBoundingClientRect().top - log0.getBoundingClientRect().top + log0.scrollTop - 72;
    if (log0.scrollHeight - top > log0.clientHeight) log0.scrollTop = Math.max(0, top);
    else log0.scrollTop = log0.scrollHeight;
  }
});
// v0.19.14: a background run's final (Done ✓ … / Couldn't finish …) lands as its own plain Argus
// message in its chat, even while another answer is on its way.
function bgFinalBubble(text, kind) {
  const el = h("div", "msg argus bgfinal" + (kind ? " " + kind : "")); el.dataset.at = stampNow();
  el.append(h("div", "who", `<span class="mk"></span><span class="label">${BrandName.NAME}</span>`));
  const workEl = h("button", "work"); workEl.style.display = "none";
  const stepsEl = h("div", "steps"); stepsEl.style.display = "none";
  const mdEl = h("div", "md");
  el.append(workEl, stepsEl, mdEl);
  const t = { el, workEl, stepsEl, mdEl, text: String(text || ""), steps: {}, order: [], started: Date.now(), open: false, finished: true };
  el.__turn = t;
  renderAnswer(t, true);
  return el;
}
on("argus_msg", m => {
  if (!m || !m.text) return;
  if (m.conv && convId && m.conv !== convId) { refreshSide(); return; } // saved in its own chat
  const col = $("#log .col", pane); if (!col) return;
  const el = bgFinalBubble(m.text, m.kind);
  if (current && current.el && current.el.parentNode === col) col.insertBefore(el, current.el); else col.append(el);
  scrollDown(); refreshSide();
});
// Focus (and what is on screen) decides whether a final, an approval or a job notifies, and how (notify_route.go):
// nothing for the chat in front of a focused window, an in-app toast elsewhere in Argus, the system otherwise.
(() => {
  const tell = () => { try { API().SetFocused(document.hasFocus() && !document.hidden); } catch (e) {} reportScreen(); };
  window.addEventListener("focus", tell); window.addEventListener("blur", tell);
  document.addEventListener("visibilitychange", tell);
  try { const tz = Intl.DateTimeFormat().resolvedOptions().timeZone; if (tz) API().SetTimeZone(tz); } catch (e) {}
  setTimeout(tell, 500);
})();
on("error", e => {
  thinking(false);
  $$(".msg.user.steer", pane).forEach(b => { b.classList.remove("steer"); b.classList.add("queued"); }); // Unreleased: read by the next turn (steer.go)
  if (current) { if (current.text) renderAnswer(current, true); finishWork(current); }
  errorCard(current ? current.el : $("#log .col", pane), e);
  if (current) changedNote(current.el, e);
  window.__lastReply = current && current.el; current = null; setBusy(false); scrollDown(true); refreshSide();
});
// Argus_Loop.md, Stopping partway (stoppartway.go): a turn that ended early after changing things lists what it
// changed, so nobody has to guess what is half done. Nothing was undone; Continue checks what is in place first.
function changedNote(el, d) {
  const list = d && Array.isArray(d.changed) ? d.changed : [];
  if (!list.length || !el) return;
  const total = +d.changed_total || list.length;
  const n = h("details", "stopchanges", `<summary>Done before it stopped · ${total} change${total === 1 ? "" : "s"}, nothing undone</summary><ul></ul>`);
  const ul = n.querySelector("ul");
  list.forEach(line => { const li = document.createElement("li"); li.textContent = String(line); ul.append(li); });
  el.append(n);
}
on("stopped", d => {
  thinking(false);
  $$(".msg.user.steer", pane).forEach(b => { b.classList.remove("steer"); b.classList.add("queued"); }); // Unreleased: read by the next turn (steer.go)
  if (current) { if (current.text) renderAnswer(current, true); finishWork(current); }
  if (current) {
    // 0.33.2 (the owner, 8 Dec 2026): a message sent while Argus works isn't a Stop. That answer folds into the new
    // one (Go keeps its text and steps for it), so it says so, with no Continue button.
    const handoff = !!current._handoff;
    const m = h("div", "meta" + (handoff ? " handoff" : ""), `<span class="route">${handoff ? "Picked up your new message" : "Stopped"}</span><span class="grow"></span>`);
    if (!handoff && ((d && d.resumable) || current.text)) m.append(continueBtn("ghost xs"));
    current.el.append(m);
    if (!handoff) changedNote(current.el, d);
    receiptRow(current.el, d);
  }
  window.__lastReply = current && current.el; current = null; setBusy(false); refreshSide();
});
on("design", d => {
  // 0.26: the event names the design the turn worked on; designs.js opens that design and its chat.
  if (window.DESIGNS && window.DESIGNS.onEvent(d)) return;
  if (view === "design") { drawDesign(); return; }
  const mode = S.prefs.design_mode || "ask";
  // A 3D mockup is made to be picked and edited, so it opens Design unless the user chose Never.
  if (mode === "always" || (d && d.three && mode !== "never")) { show("design"); return; }
  $("#designDot").className = "dotnew";
  if (mode === "never") return;
  if (!d || !d.target) return;
  const what = d.target.kind === "url" ? d.target.url : d.target.path;
  const card = h("div", "card confirm", `<div class="title"><span class="label acc">Design ready</span></div><div>Preview <span class="mono">${esc(what || "the design")}</span> live, with versions and point-to-edit.</div>
    <div class="actions"><button class="btn accent sm yes">Open Design</button><button class="btn line sm no">Not now</button><button class="btn ghost sm al">Always open</button></div>`);
  card.querySelector(".yes").onclick = () => { ArgusMotion.dismiss(card); show("design"); };
  card.querySelector(".no").onclick = () => ArgusMotion.dismiss(card);
  card.querySelector(".al").onclick = async () => { await API().SetDesignMode("always"); S.prefs.design_mode = "always"; ArgusMotion.dismiss(card); show("design"); };
  $("#log .col", pane).append(card); ArgusMotion.grow(card); scrollDown(true);
});


// A sphere of square particle dots, slowly turning. Stops when its canvas leaves the page.
// v0.23.1: it ran at full refresh rate with a getComputedStyle() (a style recalc) every frame, also off screen and
// in a hidden window. Now ~30 fps, colours re-read only when the theme changes, and no frames while the canvas is
// scrolled away (IntersectionObserver) or the window is hidden.
let orbColors = null;
new MutationObserver(() => { orbColors = null; }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "style", "class"] });
// 0.26.1 (the owner, 2026-11-30): on Linux the WebKitGTK webview can composite a 2D canvas as an
// unscaled dark square (the orb showed as a ~130 px black block over setup and the Home
// greeting). There the orb is drawn as SVG instead: same dots, same motion, no canvas.
// 0.26.3 retest: the square was back, because WebKitGTK's default user agent says
// "Macintosh; Intel Mac OS X", so the user-agent test never matched on Linux. The OS now comes
// from Go (S.desktop.os / S.info.os); the user agent and navigator.platform are only a fallback.
function orbAsSVG() {
  const ua = navigator.userAgent || "";
  if (/jsdom/.test(ua)) return false;
  const os = typeof S !== "undefined" && S && ((S.desktop && S.desktop.os) || (S.info && S.info.os));
  if (os) return os === "linux";
  return (/Linux|X11/.test(ua) || /Linux/.test(navigator.platform || "")) && /AppleWebKit/.test(ua) && !/Chrome|Chromium|Android/.test(ua);
}
function particleOrb(cv, size) {
  if (orbAsSVG() && cv && cv.tagName === "CANVAS") { orbToSVG(cv, size); return; }
  const ctx = cv.getContext("2d"), dpr = cv.width / size, N = size > 60 ? 260 : 60;
  if (!ctx) return;
  const pts = Array.from({ length: N }, (_, i) => { const y = 1 - (i + .5) * 2 / N, r = Math.sqrt(1 - y * y), t = i * 2.39996; return [Math.cos(t) * r, y, Math.sin(t) * r]; });
  const t0 = performance.now();
  let raf = 0, last = 0, onScreen = true, dead = false;
  const colors = () => {
    if (!orbColors) {
      const css = getComputedStyle(document.documentElement);
      orbColors = { acc: css.getPropertyValue("--accent").trim() || "#E6E6EA", ink: css.getPropertyValue("--ink").trim() || "#111110" };
    }
    return orbColors;
  };
  const draw = now => {
    const { acc, ink } = colors();
    const still = window.ArgusMotion && !window.ArgusMotion.enabled, el = still ? 0 : now - t0;   // reduced motion: one still frame
    const a = el / 4000, R = size * .38 * dpr, c = size / 2 * dpr, breathe = 1 + Math.sin(el / 900) * .03;
    const ca = Math.cos(a), sa = Math.sin(a), c4 = Math.cos(.4), s4 = Math.sin(.4);
    ctx.clearRect(0, 0, cv.width, cv.height);
    for (let i = 0; i < N; i++) {
      const [x, y, z] = pts[i];
      const xr = x * ca - z * sa, zr = x * sa + z * ca;
      const yr = y * c4 - zr * s4, zz = y * s4 + zr * c4;
      const d = (zz + 1) / 2, s = Math.max(1, (size > 60 ? 2.6 : 1.6) * dpr * (.45 + d * .75));
      ctx.globalAlpha = .18 + d * .82;
      ctx.fillStyle = i % 7 === 0 ? ink : acc;
      ctx.fillRect(c + xr * R * breathe - s / 2, c + yr * R * breathe - s / 2, s, s);
    }
    ctx.globalAlpha = 1;
    return still;
  };
  // perf (Dec 2026): still while you type, stopped while Argus is quiet (same as the SVG orb below).
  let typedAt = 0;
  const frame = now => {
    raf = 0;
    if (!cv.isConnected && now - t0 > 1000) { stop(); return; }
    if (window.ArgusQuiet && window.ArgusQuiet.on()) return;
    if (now - typedAt < 1500) { kick(); return; }
    if (now - last >= 33) { last = now; if (draw(now)) return; }   // still: drawn once, wait for a motion/theme change
    kick();
  };
  const onKey = () => { typedAt = performance.now(); };
  const onQuiet = e => { if (!(e.detail && e.detail.quiet)) kick(); };
  window.addEventListener("keydown", onKey, { capture: true, passive: true });
  window.addEventListener("argus-quiet", onQuiet);
  const kick = () => { if (!raf && !dead && onScreen && !document.hidden) raf = requestAnimationFrame(frame); };
  const io = typeof IntersectionObserver === "function" ? new IntersectionObserver(es => {
    onScreen = es.some(e => e.isIntersecting);
    if (!cv.isConnected) setTimeout(() => { if (!cv.isConnected) stop(); }, 1500);   // removed from the page: let go
    kick();
  }) : null;
  const onVis = () => kick();
  const onMotion = () => { last = 0; kick(); };
  function stop() { dead = true; if (raf) cancelAnimationFrame(raf); raf = 0; if (io) io.disconnect(); document.removeEventListener("visibilitychange", onVis); window.removeEventListener("argusmotion", onMotion); window.removeEventListener("keydown", onKey, true); window.removeEventListener("argus-quiet", onQuiet); }
  if (io) io.observe(cv);
  document.addEventListener("visibilitychange", onVis);
  window.addEventListener("argusmotion", onMotion);
  draw(t0);
  kick();
}

// Swap a not-yet-drawn orb canvas for an SVG once it is on the page, and animate that.
function orbToSVG(cv, size) {
  const NS = "http://www.w3.org/2000/svg";
  const svg = document.createElementNS(NS, "svg");
  svg.setAttribute("class", cv.getAttribute("class") || "");
  svg.setAttribute("viewBox", `0 0 ${size} ${size}`);
  svg.setAttribute("aria-hidden", "true");
  svg.style.cssText = cv.style.cssText;
  if (!cv.style.width) { svg.setAttribute("width", size); svg.setAttribute("height", size); }
  svg.style.overflow = "visible";
  let tries = 0;
  const swap = () => {
    if (cv.isConnected) { cv.replaceWith(svg); particleOrbSVG(svg, size); return; }
    if (++tries < 240) requestAnimationFrame(swap);
  };
  swap();
}
function particleOrbSVG(svg, size) {
  const NS = "http://www.w3.org/2000/svg", N = size > 60 ? 260 : 60;
  const pts = Array.from({ length: N }, (_, i) => { const y = 1 - (i + .5) * 2 / N, r = Math.sqrt(1 - y * y), t = i * 2.39996; return [Math.cos(t) * r, y, Math.sin(t) * r]; });
  const dots = pts.map(() => { const r = document.createElementNS(NS, "rect"); svg.append(r); return r; });
  // perf (Dec 2026): the orb redrew 30 times a second for as long as it was in the DOM, hidden view or not (most of
  // Argus's idle CPU: 6 attributes per dot per frame, each a style recalc and layout). Now it draws only while it is
  // on screen, its layout stays inside the svg, and each dot's colour is set once.
  svg.style.contain = "layout paint style";
  let onScreen = true, io = null;
  const t0 = performance.now();
  let raf = 0, last = 0, dead = false, fills = "";
  const draw = now => {
    if (!orbColors) { const css = getComputedStyle(document.documentElement); orbColors = { acc: css.getPropertyValue("--accent").trim() || "#E6E6EA", ink: css.getPropertyValue("--ink").trim() || "#111110" }; }
    const { acc, ink } = orbColors;
    const fk = acc + "|" + ink;
    if (fills !== fk) { fills = fk; for (let i = 0; i < N; i++) dots[i].setAttribute("fill", i % 7 === 0 ? ink : acc); }
    const still = window.ArgusMotion && !window.ArgusMotion.enabled, el = still ? 0 : now - t0;
    const a = el / 4000, R = size * .38, c = size / 2, breathe = 1 + Math.sin(el / 900) * .03;
    const ca = Math.cos(a), sa = Math.sin(a), c4 = Math.cos(.4), s4 = Math.sin(.4);
    for (let i = 0; i < N; i++) {
      const [x, y, z] = pts[i];
      const xr = x * ca - z * sa, zr = x * sa + z * ca;
      const yr = y * c4 - zr * s4, zz = y * s4 + zr * c4;
      const d = (zz + 1) / 2, s = Math.max(.5, (size > 60 ? 2.6 : 1.6) * (.45 + d * .75));
      const r = dots[i];
      r.setAttribute("x", (c + xr * R * breathe - s / 2).toFixed(2)); r.setAttribute("y", (c + yr * R * breathe - s / 2).toFixed(2));
      r.setAttribute("width", s.toFixed(2)); r.setAttribute("height", s.toFixed(2));
      r.setAttribute("opacity", (.18 + d * .82).toFixed(3));
    }
    return still;
  };
  // The two global listeners go when the orb leaves the page; before, every orb drawn (each Home visit, each greeting)
  // left them behind for good, holding the orb's 260 rects.
  const gone = () => { if (svg.isConnected || performance.now() - t0 <= 1000) return false; dead = true; document.removeEventListener("visibilitychange", onVis); window.removeEventListener("argusmotion", onMotion); window.removeEventListener("keydown", onKey, true); window.removeEventListener("argus-quiet", onQuiet); if (io) io.disconnect(); return true; };
  // perf (Dec 2026, "typing took forever"): each orb frame repaints the window, and with software rendering every
  // repaint re-blurs the frosted panels, so keys waited behind the orb. It holds still while you type (1.5 s after
  // the last key) and stops while Argus is quiet (quiet.js), picking up where it was.
  let typedAt = 0;
  const quietNow = () => !!(window.ArgusQuiet && window.ArgusQuiet.on());
  const frame = now => {
    raf = 0;
    if (dead || gone() || quietNow()) return;
    if (now - typedAt < 1500) { raf = requestAnimationFrame(frame); return; }
    if (now - last >= 50) { last = now; if (draw(now)) return; } // 20 fps: the turn is slow (a radian per 4 s)
    if (!document.hidden && onScreen) raf = requestAnimationFrame(frame);
  };
  const onKey = () => { typedAt = performance.now(); };
  const onQuiet = e => { if (!(e.detail && e.detail.quiet)) onVis(); };
  window.addEventListener("keydown", onKey, { capture: true, passive: true });
  window.addEventListener("argus-quiet", onQuiet);
  const onVis = () => { if (!raf && !dead && !gone() && !document.hidden && onScreen) raf = requestAnimationFrame(frame); };
  if (typeof IntersectionObserver !== "undefined") {
    io = new IntersectionObserver(es => { onScreen = es[es.length - 1].isIntersecting; if (onScreen) onVis(); });
    io.observe(svg);
  }
  const onMotion = () => { last = 0; if (!raf && !dead && !gone()) raf = requestAnimationFrame(frame); };
  document.addEventListener("visibilitychange", onVis);
  window.addEventListener("argusmotion", onMotion);
  draw(t0);
  raf = requestAnimationFrame(frame);
}

// Windows runs frameless: our own minimise / maximise / close in the top bar.
function setupFrame() {
  const os = (S.desktop && S.desktop.os) || S.info.os;
  document.body.classList.add("os-" + os);
  if (window.ArgusOS) ArgusOS.start(S.desktop); // Desktop mode: wallpaper and frosted border (os.js)
  if (window.ArgusOSWin) ArgusOSWin.start(); // the OS window's own buttons and drag handle on Windows and macOS in Desktop mode, and Shut down (oswin.js)
  if (!(S.desktop && S.desktop.frameless)) return;
  const top = $("#top");
  const ctl = h("div", "winctl", `<button data-w="min" title="Minimise"><svg class="i sm" viewBox="0 0 16 16"><path d="M3.5 8.5h9"/></svg></button><button data-w="max" title="Maximise"><svg class="i sm" viewBox="0 0 16 16"><rect x="3.5" y="3.5" width="9" height="9"/></svg></button><button data-w="close" class="close" title="Close">${icon("x", "i sm")}</button>`);
  ctl.style.setProperty("--wails-draggable", "no-drag");
  $("[data-w=min]", ctl).onclick = () => API().Minimise();
  $("[data-w=max]", ctl).onclick = () => API().ToggleMaximise();
  $("[data-w=close]", ctl).onclick = () => API().CloseWindow();
  top.append(ctl);
  if (window.ArgusOS && ArgusOS.isOn()) { ArgusOS.frame(ctl); return; } // Desktop mode: they act on the Argus window (wm.js)
  // A normal frameless window (Windows): full screen beside maximise, so all three the system offers are here.
  const full = h("button", "", `<svg class="i sm" viewBox="0 0 16 16"><path d="M3 6V3h3M13 6V3h-3M3 10v3h3M13 10v3h-3"/></svg>`);
  full.dataset.w = "full"; full.title = "Full screen (F11)";
  full.onclick = () => API().ToggleFullscreen();
  $("[data-w=max]", ctl).before(full);
  addEventListener("keydown", e => { if (e.key === "F11" && !e.ctrlKey && !e.altKey && !e.metaKey) { e.preventDefault(); API().ToggleFullscreen(); } });
  top.addEventListener("dblclick", e => { if (!e.target.closest("button")) API().ToggleMaximise(); });
}

// ---------- command menu ----------
// /model is two levels: Auto or a provider, then that provider's models.
async function modelMenuItems() {
  const items = (await API().Models() || []).map(m => m.provider === "argus-cloud"
    ? { name: m.name, desc: (m.current ? "in use · " : "") + m.model, run: async () => setModel(await API().SelectModel("argus-cloud", "")) }
    : m.provider === "argusrouter" && window.Router
    ? { name: "ArgusRouter", desc: (m.current ? "in use · " : "") + m.model, sub: () => Router.menuItems() }
    : m.provider === "auto"
    ? { name: "Auto (free routing)", desc: (m.current ? "in use · " : "") + "fastest healthy model in your chain", run: async () => setModel(await API().SelectModel("auto", "")) }
    : { name: m.name, desc: (m.current ? "in use · " : "") + m.model, sub: async () => {
        const ml = await API().ModelOptions(m.provider, false);
        return (ml.models || []).filter(x => x.tools !== "no").map(x => ({ name: x.id, desc: [x.tools === "yes" ? "tools" : x.tools === "no" ? "no tools" : "", x.vision ? "vision" : "", x.id === m.model ? "current" : ""].filter(Boolean).join(" · "), run: async () => setModel(await API().SelectModel(m.provider, x.id)) }));
      } });
  return items.concat([{ name: "Manage models…", desc: "Settings › Models", run: () => addModels() }]);
}

const COMMANDS = [
  { name: "new", desc: "New chat (in a project: a new chat in that project)", run: () => newChat() },
  { name: "model", desc: "Switch provider and model, or Auto", sub: modelMenuItems },
  { name: "project", desc: "Switch project or make a new one", sub: async () => [{ name: "General", desc: "No project", run: () => switchProject("") }].concat((await API().Projects() || []).map(p => ({ name: p.name, desc: p.folder, run: () => switchProject(p.id) }))).concat([{ name: "New project…", desc: "Pick a folder", run: () => newProject() }]) },
  { name: "folder", desc: "Change the working folder", run: () => $("#folder").click() },
  { name: "design", desc: "Open the Design tab", run: () => show("design") },
  { name: "work", desc: "Back to the Work tab", run: () => show("work") },
  { name: "attach", desc: "Attach a project file (or type @)", run: () => { const i = $("#input"); i.value += (i.value && !i.value.endsWith(" ") ? " " : "") + "@"; i.focus(); onType(); } },
  { name: "retry", desc: "Ask the last message again", run: () => retry() },
  { name: "stop", desc: "Stop the current task", run: () => API().Stop() },
  { name: "clear", desc: "Fresh context window (the conversation and memory stay)", run: () => clearContext() },
  { name: "skills", desc: "Use one of your skills", sub: skillMenuItems },
  { name: "plan", desc: "Plan mode: read and scout only, then a plan (Ctrl+Tab)", run: () => setWorkMode("plan") },
  { name: "build", desc: "Build mode: every tool (Ctrl+Tab)", run: () => setWorkMode("build") },
  { name: "ask", desc: "Every command asks first (Shift+Tab)", run: () => setApproval("ask") },
  { name: "auto", desc: "Read-only commands run; the rest ask (Shift+Tab)", run: () => setApproval("auto") },
  { name: "full", desc: "Full access: every command runs without asking", run: () => setApproval("autopilot") },
  { name: "image", desc: "Attach images", run: () => pick("image") },
  { name: "voice", desc: "Speak instead of typing (local Whisper)", run: () => micClick() },
  { name: "theme", desc: "System, light or dark", sub: async () => ["system", "light", "dark"].map(t => ({ name: t, desc: t === S.prefs.theme ? "current" : "", run: async () => { await API().SetTheme(t); S.prefs.theme = t; applyTheme(); } })) },
  { name: "jobs", desc: "Background jobs and their logs", run: () => show("jobs") },
  { name: "schedule", desc: "Scheduled jobs", run: () => show("schedule") },
  { name: "doctor", desc: "Check models, shell and tools", run: () => show("doctor") },
  { name: "usage", desc: "Tokens and cost per model", run: () => show("settings", "usage") },
  { name: "memory", desc: "Your memory graph: what Argus remembers", run: () => show("memory") },
  { name: "settings", desc: "Models, behaviour, appearance", run: () => show("settings") },
  { name: "update", desc: "Check for a new version of Argus", run: () => show("settings", "updates") },
];

// /skills: the skills Argus can use, with their tags (Settings › Skills) for the filter.
async function skillMenuItems() {
  const s = (await API().State()).skills || [];
  if (!s.length) return [{ name: "No skills yet", desc: "Ask Argus to save one after a task", run: () => {} }];
  let tags = {};
  try { (await API().SkillList() || []).forEach(v => { tags[v.name] = v.tags || []; }); } catch (e) { tags = {}; }
  return s.map(x => { const n = x.split(":")[0]; return { name: n, desc: x.split(":").slice(1).join(":").trim(), tags: tags[n] || [], run: () => { const i = $("#input"); i.value = `Use the ${n} skill: `; i.focus(); } }; });
}

// Every menu narrows as you type with the same ranker (filter.js): the "/" menu, the pickers
// it opens (skills, model, project, theme…) and @files. A picker filters on the text typed
// after it opened (menu.base); "/skills sli" opens the skills picker already narrowed.
let menu = { items: [], idx: 0, kind: "" };
const menuOpen = () => $("#menu") && $("#menu").style.display !== "none";
const matchCommands = q => PickFilter.rank(COMMANDS, q);
// Commands within two edits of a typed word, closest first (/nwe → /new).
function editDist(a, b) {
  const d = Array.from({ length: a.length + 1 }, (_, i) => [i]);
  for (let j = 1; j <= b.length; j++) d[0][j] = j;
  for (let i = 1; i <= a.length; i++) for (let j = 1; j <= b.length; j++) {
    d[i][j] = Math.min(d[i - 1][j] + 1, d[i][j - 1] + 1, d[i - 1][j - 1] + (a[i - 1] === b[j - 1] ? 0 : 1));
    if (i > 1 && j > 1 && a[i - 1] === b[j - 2] && a[i - 2] === b[j - 1]) d[i][j] = Math.min(d[i][j], d[i - 2][j - 2] + 1);
  }
  return d[a.length][b.length];
}
function nearCommands(w) {
  return COMMANDS.map(c => ({ c, d: editDist(w, c.name) })).filter(x => x.d <= 2).sort((a, b) => a.d - b.d).slice(0, 5).map(x => x.c);
}
const NOUN = { skills: "skill", model: "model", project: "project", theme: "theme", commands: "command", attach: "item" };
function closeMenu() { const m = $("#menu"); if (m) { m.style.display = "none"; const ib = m.closest(".inbox"); if (ib) ib.classList.remove("has-menu"); } menu.kind = ""; menu.all = null; menu.cmd = ""; const pl = $("#plus"); if (pl) pl.classList.remove("open"); }

async function openMenu(kind, items, title, opts = {}) {
  if (kind === "root") items = COMMANDS.map(c => ({ ...c, slash: true }));
  if (kind === "model") { items = await modelMenuItems(); title = "Model"; }
  const pickers = kind === "sub" || kind === "model" || kind === "root";
  const input = $("#input");
  menu = { items: items || [], all: pickers ? (items || []) : null, idx: 0, kind, title, q: "",
    base: opts.base != null ? opts.base : (input ? input.value : ""), cmd: opts.cmd || "" };
  if (pickers && opts.q) filterMenu(opts.q); else drawMenu({ reveal: true });
  const pl = $("#plus"); if (pl) pl.classList.toggle("open", kind === "plus");
}

// Narrow an open picker to q; the first match is selected.
function filterMenu(q) {
  if (!menu.all) return;
  menu.q = q || "";
  menu.items = menu.q.trim() ? PickFilter.rank(menu.all, menu.q) : menu.all.map(it => ({ ...it, _pos: null, _dpos: null }));
  menu.idx = 0;
  drawMenu({ reveal: true });
}

// 0.35.0 (the owner: "model selection highlighting forces me down when I try to scroll"): the list scrolls to the
// selected row only when it opens, when the filter changes, and on ↑/↓, never on hover or a plain redraw. Hover
// highlights a row only when the pointer itself moves (a wheel scroll slides rows under a still pointer, and WebKit
// fires mouseenter for each), and a redraw keeps the list where the user scrolled it.
const menuWheel = { at: 0, x: -1, y: -1 };
function menuUserScrolled() { return Date.now() - menuWheel.at < 600; }
function menuHover(m, b) {
  menu.idx = +b.dataset.i;
  m.querySelectorAll(".mi").forEach(x => x.classList.toggle("on", x === b));
}
function wireMenuScroll(m) {
  if (m.__wheelWired) return; m.__wheelWired = true;
  const mark = () => { menuWheel.at = Date.now(); };
  m.addEventListener("wheel", mark, { passive: true });
  m.addEventListener("touchmove", mark, { passive: true });
  m.addEventListener("mousemove", e => {
    if (e.clientX === menuWheel.x && e.clientY === menuWheel.y) return; // rows moved under a still pointer
    menuWheel.x = e.clientX; menuWheel.y = e.clientY;
    const b = e.target && e.target.closest && e.target.closest(".mi");
    if (b && m.contains(b) && !b.classList.contains("on")) menuHover(m, b);
  });
}

function drawMenu(opts = {}) {
  const m = $("#menu"); if (!m) return;
  wireMenuScroll(m);
  const keepTop = m.scrollTop;
  if (!menu.items.length && !(menu.all && menu.q.trim())) { closeMenu(); return; }
  const filtering = menu.all && menu.q.trim();
  const isFile = menu.kind === "file";
  const head = menu.title ? `<div class="mhead label"><span>${esc(menu.title)}</span>${filtering ? `<span class="mcount">${menu.items.length} of ${menu.all.length}</span>` : (isFile && menu.items.length ? `<span class="mcount">${menu.items.length}</span>` : "")}</div>` : "";
  const noun = NOUN[String(menu.title || menu.cmd).toLowerCase()] || "item";
  const rowHtml = (it, i) => {
    if (isFile) {
      const ic = it.glyph ? FileIcons.svg(it.glyph, "glyph") : FileIcons.svg(it.name, !!it.dir);
      const lbl = it.isUp || it.action ? esc(it.label || it.name) : PickFilter.hl(it.label || it.name, it._pos);
      const dirSuffix = it.dir && !it.isUp && !it.action && !it.isRoot && !String(it.label || "").endsWith("/") ? "/" : "";
      const sub = it.parent ? `<span class="fpar">${esc(it.parent)}</span>` : "";
      const att = it.dir && !it.isUp && !it.action && it.fullPath ? `<span class="fattach" role="button" tabindex="-1" data-att="${i}" title="Attach this folder">Attach</span>` : "";
      const chev = it.dir && !it.action ? `<span class="fchev" aria-hidden="true">›</span>` : "";
      const meta = it.meta ? `<span class="fmeta">${esc(it.meta)}</span>` : "";
      return `<button class="mi fitem${it.dir ? " is-dir" : ""}${it.action ? " is-act" : ""} ${i === menu.idx ? "on" : ""}" data-i="${i}">${ic}<span class="fbody"><span class="mn">${lbl}${dirSuffix}</span>${sub}</span>${meta}${att}${chev}</button>`;
    }
    return `<button class="mi ${i === menu.idx ? "on" : ""}" data-i="${i}"><span class="mn">${it.icon ? cmIcon(it.icon) : ""}${it.slash ? "/" : ""}${PickFilter.hl(it.name, it._pos)}${it.sub ? " ›" : ""}</span><span class="md2">${PickFilter.hl(it.desc || "", it._dpos)}</span></button>`;
  };
  const foot = isFile ? "↑↓ move · Enter open folder / attach file · Esc close" : "↑↓ move · Enter pick · Esc close";
  m.innerHTML = head + (menu.items.length
    ? menu.items.slice(0, 60).map(rowHtml).join("") + `<div class="mfoot label weak">${foot}</div>`
    : `<div class="mempty">No ${esc(noun)} matches '${esc(menu.q.trim())}'</div><div class="mfoot label weak">Backspace to widen · Esc close</div>`);
  m.style.display = "";
  const ib = m.closest(".inbox"); if (ib) ib.classList.add("has-menu");
  m.querySelectorAll(".mi").forEach(b => {
    b.onclick = e => {
      const att = e.target.closest(".fattach");
      if (att) { e.stopPropagation(); attachFolderItem(menu.items[+att.dataset.att]); return; }
      pickMenu(+b.dataset.i);
    };
  });
  if (opts.key || (opts.reveal && !menuUserScrolled())) {
    const sel = m.querySelector(".mi.on"); if (sel && sel.scrollIntoView) sel.scrollIntoView({ block: "nearest" });
  } else if (m.scrollTop !== keepTop) m.scrollTop = keepTop;
}

async function attachFolderItem(it) {
  if (!it || !it.fullPath) return;
  const input = $("#input");
  if (input) input.value = input.value.replace(/(^|\s)@[^\s]*$/, "$1");
  closeMenu();
  if (API().AttachPaths) {
    const res = await API().AttachPaths([it.fullPath]);
    if (res && res.length && typeof addAttach === "function") addAttach(res);
    else if (typeof toastLine === "function") toastLine(`Couldn't find "${it.fullPath}" on disk.`);
  }
  if (input) { grow(); sendLabel(); input.focus(); }
}

async function pickMenu(i) {
  const it = menu.items[i]; if (!it) return;
  const input = $("#input");
  if (menu.kind === "file") {
    if (it.action) { await it.action(); return; }
    if (it.dir) {
      const before = input.value.slice(0, input.selectionStart), after = input.value.slice(input.selectionStart);
      const next = before.replace(/(^|\s)@[^\s]*$/, `$1@${it.drill || ""}`);
      input.value = next + after;
      input.selectionStart = input.selectionEnd = next.length;
      input.focus();
      onType();
      return;
    }
    input.value = input.value.replace(/(^|\s)@[^\s]*$/, "$1");
    if (!attachments.includes(it.name)) attachments.push(it.name);
    drawAttach(); closeMenu(); input.focus(); return;
  }
  if (menu.kind === "cmd" || menu.kind === "root") input.value = "";
  else if (menu.all) input.value = menu.cmd ? "" : menu.base; // drop the filter text
  if (menu.kind === "plus" && !it.sub) { closeMenu(); await it.run(); return; }
  if (it.sub) { openMenu("sub", await it.sub(), it.name, { base: input.value }); return; }
  closeMenu(); grow();
  await it.run();
  if ((view === "work" || view === "design") && $("#input")) $("#input").focus();
}

let filesCache = null, filesAt = 0, typeSeq = 0;
async function onType() {
  const seq = ++typeSeq;
  const input = $("#input"), v = input.value.slice(0, input.selectionStart);
  if (/^\/\S*$/.test(v) && input.value === v) { openMenu("cmd", matchCommands(v.slice(1)).map(c => ({ ...c, slash: true }))); return; }
  // "/skills sli", "/model gpt", "/theme d": open that command's picker, narrowed.
  const pre = input.value === v && v.match(/^\/(\S+) (.*)$/s);
  const pc = pre && COMMANDS.find(c => c.name === pre[1].toLowerCase() && c.sub);
  if (pc) {
    if (menu.all && menu.cmd === pc.name) { filterMenu(pre[2]); return; }
    const items = await pc.sub();
    if (seq !== typeSeq) return;
    const now = input.value.match(/^\/(\S+) (.*)$/s);
    if (!now || now[1].toLowerCase() !== pc.name) { onType(); return; }
    openMenu("sub", items, pc.name, { base: `/${now[1]} `, cmd: pc.name, q: now[2] });
    return;
  }
  // An open picker (skills, model…) narrows to what was typed after it opened.
  if (menu.all && menu.kind && input.value.startsWith(menu.base) && !menu.cmd) { filterMenu(input.value.slice(menu.base.length)); return; }
  const at = v.match(/(?:^|\s)@([^\s]*)$/);
  if (at) {
    if (!filesCache || Date.now() - filesAt > 15000) { filesCache = await API().Files() || []; filesAt = Date.now(); }
    if (seq !== typeSeq) return;
    const curVal = input.value.slice(0, input.selectionStart);
    const curAt = curVal.match(/(?:^|\s)@([^\s]*)$/);
    if (!curAt) return;
    const q = curAt[1];
    const root = (S && S.prefs && S.prefs.folder) || (S && S.info && S.info.home) || "";
    const home = (S && S.info && S.info.home) || "";
    const disc = window.FileIcons
      ? FileIcons.discover(filesCache, q, { root, home, rank: PickFilter.rank, matchName: PickFilter.matchName, projects: (S && S.projects) || [] })
      : { items: PickFilter.rank(filesCache.map(f => ({ name: f, base: base(f) })), q, { desc: () => "" }).slice(0, 30).map(f => ({ name: f.name, label: f.base, parent: "", dir: false, _pos: f._pos })), externalPath: "", dirContext: "" };
    const items = disc.items.slice();
    // External path or no local hits: offer direct path attach + native folder discovery!
    if (disc.externalPath || !items.length) {
      if (disc.externalPath) {
        const target = disc.externalPath;
        items.push({
          name: target, label: `Attach “${target}”`, parent: "File or folder on this PC", dir: true, glyph: "folder",
          fullPath: target, meta: "Direct path", action: () => attachFolderItem({ fullPath: target }),
        });
      }
      items.push({
        name: "__browse_folder__", label: "Browse for a folder…", parent: "Pick any folder on this PC to attach", dir: true, glyph: "browse",
        meta: "Folder", action: async () => {
          input.value = input.value.replace(/(^|\s)@[^\s]*$/, "$1");
          closeMenu();
          const res = window.FileManager ? await FileManager.pickAttach("folder") : (API().AttachPick ? await API().AttachPick("folder") : []);
          if (res && res.length && typeof addAttach === "function") addAttach(res);
          grow(); sendLabel(); input.focus();
        },
      });
      items.push({
        name: "__change_folder__", label: "Switch working folder…", parent: root ? `Currently ${disc.rootLabel || root}` : "Choose a folder to browse with @", dir: true, glyph: "browse",
        meta: "Workspace", action: async () => {
          input.value = input.value.replace(/(^|\s)@[^\s]*$/, "$1");
          closeMenu();
          await pickWorkingFolder("Switch working folder");
          input.focus();
        },
      });
    }
    const title = disc.dirContext ? `Attach · ${disc.dirContext}` : "Attach a file or folder";
    openMenu("file", items, title);
    return;
  }
  if (menu.kind === "cmd" || menu.kind === "file" || menu.all) closeMenu();
}

function onKey(e) {
  if ((e.ctrlKey || e.metaKey) && e.shiftKey && (e.key === "E" || e.key === "e")) { e.preventDefault(); if (window.ComposerExpand) ComposerExpand.open(); return; }
  if (menuOpen() && menu.items.length) {
    const n = Math.min(menu.items.length, 60);
    if (e.key === "ArrowDown") { e.preventDefault(); menu.idx = (menu.idx + 1) % n; drawMenu({ key: true }); return; }
    if (e.key === "ArrowUp") { e.preventDefault(); menu.idx = (menu.idx - 1 + n) % n; drawMenu({ key: true }); return; }
    if (e.key === "Enter" || (e.key === "Tab" && !e.shiftKey && !e.ctrlKey)) { e.preventDefault(); pickMenu(menu.idx); return; }
  }
  // A picker filtered down to nothing: Enter/Tab don't send the filter text as a message
  // (except a typed "/model is slow…" line, which closes the picker and sends as usual).
  if (menuOpen() && menu.all && !menu.items.length && (e.key === "Enter" || e.key === "Tab")) {
    if (menu.cmd && e.key === "Enter" && !e.shiftKey) closeMenu(); else { e.preventDefault(); return; }
  }
  // 2026-12-19 (the owner: "when the user is in the normal prompt box shift enter makes them open the prompt editor"):
  // Shift+Enter opens the floating editor with a new line at the caret, so a message that grows past one line moves to
  // the editor where lists, code and tidy are. Enter still sends; inside the editor Enter is a new line.
  if (e.key === "Enter" && e.shiftKey && !e.ctrlKey && !e.metaKey && !e.altKey && !e.isComposing && window.ComposerExpand && e.target && e.target.id === "input") {
    e.preventDefault(); ComposerExpand.open({ newline: true }); return;
  }
  if (e.key === "Escape") {
    if (menuOpen()) closeMenu();
    else if (window.Bubbles && Bubbles.hasQuote && Bubbles.hasQuote()) Bubbles.clearQuote();
    return;
  }
  if (e.key === "Backspace" && !e.target.value) {
    if (popAttach()) return;
    if (window.Bubbles && Bubbles.hasQuote && Bubbles.hasQuote()) { Bubbles.clearQuote(); return; }
  }
  if (e.key === "Enter" && e.altKey && !e.shiftKey) { e.preventDefault(); submitBackground(); return; }
  if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !e.shiftKey) { e.preventDefault(); submit(busy); return; } // Unreleased: Send and interrupt
  if (e.key === "Enter" && !e.shiftKey) { e.preventDefault(); submit(); }
}

// drawAttach lives in composer.js (the @ files and the + / drop / paste attachments).

async function retry() {
  if (busy) return;
  const col = $("#log .col", pane);
  const msgs = col.querySelectorAll(".msg");
  const last = msgs[msgs.length - 1];
  if (last && last.classList.contains("argus")) last.remove();
  col.querySelectorAll(":scope > .card.err").forEach(c => c.remove());
  current = argusMsg(); col.append(current.el);
  setBusy(true); thinking(true);
  const r = await API().Retry();
  if (r !== "ok") { current.el.remove(); current = null; setBusy(r === "busy"); }
}

async function switchProject(id) {
  if (busy) return;
  const p = await API().OpenProject(id); convId = "";
  if (p.folder) { S.prefs.folder = p.folder; setFolder(p.folder); }
  await refreshSide(); hero();
  if (id) show("project", id); else show("work");
}

// ---------- projects ----------
async function newProject() {
  const folder = window.FileManager ? await FileManager.pickFolder({ title: "Choose project folder", setWorking: false }) : await API().ChooseFolder();
  if (folder) show("newproject", folder);
}

function newProjectView(el, folder) {
  const { col } = page(el, "New project", "Set up the project", ("A project keeps its own chats and instructions, and " + BrandName.NAME + " always works in its folder."));
  const g = h("div", "box pad formgrid");
  g.innerHTML = `<div><div class="label" style="margin-bottom:6px">Folder</div><div class="mono" style="color:var(--ink)">${esc(folder)}</div></div>
    <div><div class="label" style="margin-bottom:6px">Name</div><input class="field nm" value="${esc(base(folder))}"></div>
    <div><div class="label" style="margin-bottom:6px">Instructions <span class="weak">optional</span></div><textarea class="field ins" placeholder="Anything ${BrandName.NAME} should always follow here, e.g. 'TypeScript, pnpm, Tailwind. Run pnpm test before saying done.'"></textarea></div>`;
  const row = h("div", "keyrow"); row.style.marginTop = "16px";
  const ok = h("button", "btn accent", "Create project"), cancel = h("button", "btn line", "Cancel");
  ok.onclick = async () => {
    try {
      const p = await API().CreateProject(folder, $(".nm", g).value);
      await API().UpdateProject(p.id, $(".nm", g).value, $(".ins", g).value);
      S.prefs.folder = p.folder; setFolder(p.folder); convId = ""; hero(); await refreshSide(); show("project", p.id);
    } catch (e) { ok.textContent = String(e); }
  };
  cancel.onclick = () => show(tab);
  row.append(ok, cancel); col.append(g, row);
}

async function projectView(el, id) {
  const d = await API().ProjectDetails(id);
  const p = d.project;
  const { col, acts } = page(el, "Project", esc(p.name), `<span class="mono small">${esc(p.folder)}</span>`);
  const nc = h("button", "btn accent", `${icon("plus", "i sm")}New chat`); nc.onclick = () => newChat();
  const ds = h("button", "btn line", "Open Design"); ds.onclick = () => show("design");
  acts.append(ds, nc);

  const g1 = group("Chats");
  const rows = h("div", "rows");
  (d.chats || []).forEach((c, i) => { const r = h("div", "r click", `<span class="n">${pad(i + 1)}</span><div class="main"><div class="t">${esc(c.title)}</div></div><span class="label weak">${esc(c.updated)}</span>`); r.onclick = () => openChat(c.id); rows.append(r); });
  if (!(d.chats || []).length) rows.append(h("div", "empty", "<b>No chats yet</b>Start one with New chat."));
  g1.append(rows);

  const g2 = group("Instructions", (BrandName.NAME + " always follows these in this project."));
  const box = h("div", "box pad formgrid");
  const nm = h("input", "field"); nm.value = p.name;
  const ins = h("textarea", "field"); ins.value = p.instructions || ""; ins.placeholder = "e.g. Python 3.12 with uv. Keep functions small. Never push to main.";
  const sv = h("button", "btn line sm", "Save"); sv.style.justifySelf = "start";
  sv.onclick = async () => { await API().UpdateProject(p.id, nm.value, ins.value); sv.textContent = "Saved"; setTimeout(() => sv.textContent = "Save", 1200); refreshSide(); };
  box.append(nm, ins, sv); g2.append(box);

  // The pinned brief Argus sends with every turn and keeps up to date (update_brief).
  const gb = group("Brief", ("Pinned for " + BrandName.NAME + " every turn: purpose, rules, key files, in progress. " + BrandName.NAME + " updates it too."));
  const bbox = h("div", "box pad formgrid");
  const bt = h("textarea", "field brief"); bt.placeholder = "Purpose: …\nRules: …\nKey files: …\nIn progress: …"; bt.maxLength = 2400;
  const bcount = h("span", "label weak");
  const bsv = h("button", "btn line sm", "Save brief"); bsv.style.justifySelf = "start";
  const bdraw = () => bcount.textContent = `${bt.value.length} / 2400`;
  bt.oninput = bdraw;
  if (API().ProjectBrief) API().ProjectBrief(p.id).then(b => { bt.value = b || ""; bdraw(); });
  bsv.onclick = async () => { const err = await API().SetProjectBrief(p.id, bt.value); bsv.textContent = err ? "Couldn't save" : "Saved"; setTimeout(() => bsv.textContent = "Save brief", 1200); };
  const brow = h("div", "brow"); brow.append(bsv, bcount);
  bbox.append(bt, brow); gb.append(bbox);

  const g3 = group("Git");
  g3.append(d.branch ? h("div", "", `<div style="margin-bottom:8px">Branch <span class="mono acc2">${esc(d.branch)}</span></div><div class="logbox">${esc(d.status || "Clean")}</div>`) : h("div", "rows", `<div class="empty">Not a git repository.</div>`));

  const g4 = group("Recently changed files", "Click a file to attach it to a new message.");
  const fr = h("div", "rows");
  (d.recent || []).forEach((f, i) => {
    const ic = window.FileIcons ? FileIcons.svg(f.path, false) : `<span class="n">${pad(i + 1)}</span>`;
    const r = h("div", "r click", `${ic}<div class="main"><div class="t mono small">${esc(f.path)}</div></div><span class="label weak">${esc(f.when)}</span>`);
    r.onclick = () => { attachments = [f.path]; drawAttach(); show("work"); };
    fr.append(r);
  });
  if (!(d.recent || []).length) fr.append(h("div", "empty", "No files yet."));
  g4.append(fr);

  const g5 = h("div", "group");
  const del = h("button", "btn ghost sm danger", `${icon("trash", "i sm")}Remove project`);
  del.onclick = async () => { if (del.dataset.sure) { await API().DeleteProject(p.id); await refreshSide(); hero(); show("work"); } else { del.dataset.sure = 1; del.textContent = "Remove it and its chats? Files stay on disk. Click again"; } };
  g5.append(del);
  col.append(g1, g2, gb, g3, g4, g5);
}

// ---------- design ----------
let D = null;            // DesignView from Go
let viewing = 0;         // version being viewed (0 = live)
let compare = [];        // versions picked to compare
let device = "desktop", selectOn = false, selection = null, frameTheme = "light";
let stripOpen = localStorage.getItem("argus.strip") !== "0";

function designView(el) {
  const wrap = h("div", "design");
  const w = +localStorage.getItem("argus.dside") || 400;
  wrap.style.setProperty("--dside", Math.max(300, Math.min(w, 760)) + "px");
  wrap.innerHTML = `<div class="dmain">
      <div class="dbar">
        <button id="dtarget" class="picker" title="What to preview"><span class="pk">Preview</span>${icon("file", "i sm")}<span class="pv" id="dtargetName">Choose…</span>${icon("down", "i sm caret")}</button>
        <span class="vsep"></span>
        <div class="seg icons" id="ddev"><button data-d="desktop" title="Desktop width">${icon("desktop")}</button><button data-d="tablet" title="Tablet width">${icon("tablet")}</button><button data-d="phone" title="Phone width">${icon("phone")}</button></div>
        <div class="seg icons" id="dtheme"><button data-t="light" title="Light">${icon("sun")}</button><button data-t="dark" title="Dark">${icon("moon")}</button></div>
        <span class="grow"></span>
        <button id="dselect" class="btn line sm" title="Point at an element to edit it">${icon("cursor", "i sm")}<span class="btxt">Select</span></button>
        <button id="ddirs" class="btn ghost sm" title="Ask for 3 different directions">${icon("sparks", "i sm")}<span class="btxt">Directions</span></button>
        <button id="dvtoggle" class="btn ghost sm" title="Show or hide versions">${icon("clock", "i sm")}<span class="btxt">Versions</span><span class="vcount" id="dvcount"></span></button>
        <button id="dopen" class="btn ghost sm icon" title="Open in browser">${icon("open", "i sm")}</button>
      </div>
      <div class="dstage" id="dstage"></div>
      <div class="dstrip${stripOpen ? "" : " closed"}" id="dstrip"><div class="dstriphead"><span class="label">Versions</span><span class="vcount" id="dvn"></span><span class="grow"></span><label class="toggle"><input type="checkbox" id="dcmp"><span class="label">Compare</span></label><button class="btn ghost xs" id="dstripx" title="Hide versions">${icon("down", "i sm")}</button></div><div id="dversions" class="dversions"></div></div>
    </div>
    <div class="dsplit" title="Drag to resize"></div>
    <div class="dside"></div>`;
  el.append(wrap);
  pane.classList.add("narrow");
  $(".dside", wrap).append(pane);
  $("#ddev").querySelectorAll("button").forEach(b => b.onclick = () => { device = b.dataset.d; drawStage(); });
  $("#dtheme").querySelectorAll("button").forEach(b => b.onclick = () => { frameTheme = b.dataset.t; drawStage(); });
  $("#dselect").onclick = () => { selectOn = !selectOn; drawStage(); };
  $("#ddirs").onclick = () => directions();
  $("#dopen").onclick = () => API().OpenPreview(viewing);
  const strip = () => { $("#dstrip").classList.toggle("closed", !stripOpen); localStorage.setItem("argus.strip", stripOpen ? "1" : "0"); $("#dvtoggle").classList.toggle("on", stripOpen); };
  $("#dvtoggle").onclick = () => { stripOpen = !stripOpen; strip(); };
  $("#dstripx").onclick = () => { stripOpen = false; strip(); };
  strip();
  $("#dcmp").onchange = () => { compare = []; drawVersions(); drawStage(); };
  $("#dtarget").dataset.pop = "1";
  $("#dtarget").onclick = e => { e.stopPropagation(); targetPopover(); };
  // Resizable split between preview and chat.
  const split = $(".dsplit", wrap);
  split.onmousedown = e => {
    e.preventDefault(); split.classList.add("drag");
    const right = wrap.getBoundingClientRect().right;
    $$("iframe", wrap).forEach(f => f.style.pointerEvents = "none");
    const move = ev => { const nw = Math.max(300, Math.min(right - ev.clientX, wrap.clientWidth - 360)); wrap.style.setProperty("--dside", nw + "px"); };
    const up = () => { split.classList.remove("drag"); removeEventListener("mousemove", move); removeEventListener("mouseup", up); $$("iframe", wrap).forEach(f => f.style.pointerEvents = ""); localStorage.setItem("argus.dside", parseInt(getComputedStyle(wrap).getPropertyValue("--dside"))); };
    addEventListener("mousemove", move); addEventListener("mouseup", up);
  };
  drawDesign();
}

function targetLabel() {
  const t = (D && D.target) || {};
  if (t.kind === "url") return t.url;
  if (t.kind === "file") return t.path;
  return (D && D.files && D.files.length) ? "Choose a page…" : "Nothing to preview yet";
}

// The Preview picker shows the pages this task works on first. Tabs: Current (files the
// chat changed, plus what's being previewed), Other (the rest of the folder), All.
let pvTab = "current";
function previewGroups() {
  const files = (D && D.files) || [], t = (D && D.target) || {};
  const tracked = new Set((D && D.tracked) || []);
  if (t.kind === "file" && t.path) tracked.add(t.path);
  let current = files.filter(f => tracked.has(f));
  // Nothing tracked yet: the previewed page's own folder counts as current.
  if (!current.length && t.kind === "file" && t.path) {
    const dir = t.path.includes("/") ? t.path.slice(0, t.path.lastIndexOf("/") + 1) : "";
    current = files.filter(f => dir ? f.startsWith(dir) && !f.slice(dir.length).includes("/") : !f.includes("/"));
  }
  const cur = new Set(current);
  return { all: files, current, other: files.filter(f => !cur.has(f)) };
}

function targetPopover() {
  openPop($("#dtarget"), p => {
    p.innerHTML = `<div class="phd"><span class="label">Preview</span></div><div class="ptabs"></div><div class="pbody"></div>`;
    const body = $(".pbody", p), tabs = $(".ptabs", p), t = (D && D.target) || {};
    const g = previewGroups();
    if (!g.current.length && pvTab === "current") pvTab = g.all.length ? "all" : "current";
    const seg = h("div", "seg ptabseg");
    [["all", "All"], ["current", "Current"], ["other", "Other"]].forEach(([k, l]) => {
      const b = h("button", pvTab === k ? "on" : "", `${l} <span class="pcount">${g[k].length}</span>`);
      b.onclick = e => { e.stopPropagation(); pvTab = k; draw(); };
      seg.append(b);
    });
    tabs.append(seg);
    const q = h("input", "field psearch");
    q.oninput = () => $$(".opt.f", body).forEach(r => r.style.display = r.dataset.f.toLowerCase().includes(q.value.toLowerCase()) ? "" : "none");
    function draw() {
      $$("button", seg).forEach((b, i) => b.classList.toggle("on", ["all", "current", "other"][i] === pvTab));
      body.innerHTML = "";
      const files = g[pvTab];
      if (files.length > 10) { q.placeholder = `Search ${files.length} files`; body.append(q); }
      files.forEach(f => {
        const cur = t.kind === "file" && t.path === f;
        const o = h("button", "opt f" + (cur ? " sel" : ""), `<span class="on-mark">${cur ? icon("check", "i sm") : icon("file", "i sm")}</span><span class="col2"><span class="om" style="color:var(--ink)">${esc(f)}</span></span>`);
        o.dataset.f = f;
        o.onclick = async () => { closePop(); D = await API().SetDesignTarget("file", f); viewing = 0; drawDesign(); };
        body.append(o);
      });
      if (q.value) q.oninput();
      if (!files.length) body.append(h("div", "pnote", !g.all.length ? "No HTML or SVG files in this folder yet." : pvTab === "current" ? "This task hasn't touched a page yet. Check Other or All." : "Nothing else here: every page belongs to this task."));
    }
    draw();
    const form = h("div", "urlform", `<input class="field mono" placeholder="localhost:5173" value="${esc(t.kind === "url" ? t.url : "")}"><button class="btn accent sm">Preview</button>`);
    const go = async () => { const v = $("input", form).value.trim(); if (!v) return; closePop(); D = await API().SetDesignTarget("url", v); viewing = 0; drawDesign(); };
    $("button", form).onclick = go; $("input", form).onkeydown = e => { if (e.key === "Enter") go(); };
    const ft = h("div", "pft"); ft.style.display = "block"; ft.append(h("div", "label weak", "Local server URL"), form); form.style.padding = "6px 0 0";
    p.append(ft);
  }, { width: 340, align: "left" });
}

async function drawDesign() {
  if (view !== "design") return;
  D = await API().Design();
  if (!$("#dtarget")) return;
  const t = D.target || {};
  $("#dtargetName").textContent = targetLabel();
  $("#dtarget").querySelector("svg").outerHTML = icon(t.kind === "url" ? "globe" : "file", "i sm");
  const n = (D.versions || []).length;
  $("#dvcount").textContent = n ? pad(n) : "";
  $("#dvn").textContent = n ? `${n} saved` : "";
  drawVersions(); drawStage();
}

// kept for /design url flows: focus the URL field in the target popover
function urlPrompt() { targetPopover(); setTimeout(() => { const i = popEl && $(".urlform input", popEl); if (i) i.focus(); }, 0); }

function frameURL(n) {
  const t = D.target || {};
  // A library design is served under /__d/<id>/ so the frame always reads that design's own
  // folder, whatever the chat's folder is (0.26.3 retest: "not found" in Design).
  const pre = t.kind === "file" && D.current && D.current.id ? "/__d/" + encodeURIComponent(D.current.id) : "";
  let u = D.base + pre + "/" + (t.kind === "file" ? t.path.split("/").map(encodeURIComponent).join("/") : "");
  const q = [];
  if (n) q.push("__v=" + n);
  if (t.kind === "file" && /\.svg$/i.test(t.path)) q.push("wrap=1");
  q.push("t=" + Date.now());
  return u + "?" + q.join("&");
}

function drawStage() {
  const st = $("#dstage"); if (!st) return;
  $$("#ddev button").forEach(b => b.classList.toggle("on", b.dataset.d === device));
  $$("#dtheme button").forEach(b => b.classList.toggle("on", b.dataset.t === frameTheme));
  const sb = $("#dselect");
  sb.classList.toggle("accent", selectOn); sb.classList.toggle("line", !selectOn);
  sb.innerHTML = `${icon("cursor", "i sm")}<span class="btxt">${selectOn ? "Selecting · Esc" : "Select"}</span>`;
  st.innerHTML = "";
  if (!D || !D.target || !D.target.kind) {
    st.innerHTML = `<div class="dempty"><div class="label acc">Design</div><div class="big2">Nothing to preview yet.</div><p class="lead">Ask for something visual in the chat and it appears here live, version by version. Or choose a page or a local dev server with the Preview picker above.</p><div class="keyrow"></div></div>`;
    const b = h("button", "btn accent sm", `${icon("sparks", "i sm")}Suggest 3 directions`); b.onclick = () => directions();
    const u = h("button", "btn line sm", `${icon("globe", "i sm")}Local server…`); u.onclick = e => { e.stopPropagation(); urlPrompt(); };
    $(".keyrow", st).append(b, u);
    return;
  }
  const isUrl = D.target.kind === "url";
  if (viewing && !isUrl) {
    const v = (D.versions || []).find(x => x.n === viewing);
    const bar = h("div", "viewing", `<span class="label acc">Version ${pad(viewing)}</span><span class="sub">${esc(v ? v.summary : "")}</span><span class="grow"></span>`);
    const rs = h("button", "btn accent xs", "Restore this"); rs.onclick = async () => { const r = await API().RestoreVersion(viewing); if (r !== "ok") rs.textContent = r; else { viewing = 0; drawDesign(); } };
    const lv = h("button", "btn line xs", "Back to live"); lv.onclick = () => { viewing = 0; drawStage(); drawVersions(); };
    bar.append(rs, lv); st.append(bar);
  }
  const frames = h("div", "frames");
  const list = compare.length === 2 ? compare : [viewing];
  list.forEach(n => {
    const box = h("div", "fbox " + device);
    if (compare.length === 2) box.prepend(h("div", "label fcap", n ? "Version " + pad(n) : "Live"));
    const f = h("iframe", "pframe"); f.src = frameURL(n);
    f.onload = () => { try { f.contentWindow.postMessage({ argus: "mode", on: selectOn && compare.length !== 2 }, "*"); f.contentWindow.postMessage({ argus: "theme", value: frameTheme }, "*"); } catch (e) {} };
    box.append(f); frames.append(box);
  });
  st.append(frames);
  if (selection && selectOn) drawSelBar();
}

function reloadPreview() {
  clearTimeout(reloadPreview.t);
  reloadPreview.t = setTimeout(() => { if (view === "design" && !viewing) { selection = null; drawStage(); } }, 400);
}

function drawVersions() {
  const box = $("#dversions"); if (!box || !D) return;
  box.innerHTML = "";
  const vs = (D.versions || []).slice().reverse();
  if (!vs.length) { box.append(h("div", "vempty", ("Each change " + BrandName.NAME + " makes is saved here as a version you can view, compare and restore."))); return; }
  const cmp = $("#dcmp").checked;
  vs.forEach((v, i) => {
    const t = h("button", "vtile" + ((viewing === v.n && !cmp) || compare.includes(v.n) ? " on" : ""));
    const thumb = h("div", "vthumb");
    if (i < 6 && D.target.kind === "file") { const f = h("iframe"); f.src = frameURL(v.n); f.tabIndex = -1; f.loading = "lazy"; thumb.append(f); }
    else thumb.append(h("div", "vn", pad(v.n)));
    t.append(thumb, h("div", "vcap", `<b>${pad(v.n)}</b><span>${esc(v.summary || "Change")}</span>`));
    t.title = (v.summary || "") + (v.when ? " · " + v.when : "");
    t.onclick = () => {
      if (cmp) { compare = compare.includes(v.n) ? compare.filter(x => x !== v.n) : compare.concat(v.n).slice(-2); }
      else { viewing = D.target.kind === "url" ? 0 : v.n; if (D.target.kind === "url") { API().RestoreVersion(v.n).then(drawDesign); return; } }
      drawVersions(); drawStage();
    };
    box.append(t);
  });
}

function directions() {
  const t = D && D.target && D.target.kind ? (D.target.path || D.target.url) : "";
  show("design");
  $("#input").value = t
    ? `Suggest 3 clearly different design directions for ${t}, as separate files design/option-a.html, option-b.html and option-c.html. One line on each.`
    : "Suggest 3 clearly different design directions for a page for this project, as self-contained files design/option-a.html, option-b.html and option-c.html. One line on each.";
  $("#input").focus(); grow();
}

// Messages from the preview (selection).
addEventListener("message", e => {
  const m = e.data || {};
  if (m.argus === "selected") { selection = m.items.length ? m : null; drawSelBar(); }
  if (m.argus === "down") { closePop(); closeMenu(); }
});
// Clicking into the preview (or any iframe) moves focus out of the app's document:
// treat it as a click outside and collapse open popovers. Covers pages the picker
// script couldn't be injected into (e.g. a dev server that blocks it).
addEventListener("blur", () => setTimeout(() => {
  const a = document.activeElement;
  if (a && a.tagName === "IFRAME") { closePop(); closeMenu(); }
}, 0));
addEventListener("keydown", e => { if (e.key === "Escape" && view === "design" && selectOn) { selectOn = false; selection = null; drawStage(); } });

function drawSelBar() {
  const st = $("#dstage"); if (!st) return;
  const old = $(".selbar", st); if (old) old.remove();
  if (!selection) return;
  const items = selection.items, one = items[items.length - 1];
  const bar = h("div", "selbar");
  const what = items.length > 1 ? pad(items.length) + (items.every(it => it.part) ? " parts" : " elements") : one.part ? "3D part" : "&lt;" + esc(one.tag) + "&gt;";
  bar.innerHTML = `<div class="sbhead"><span class="label acc">${what}</span><span class="sbtext">${esc((one.text || "").slice(0, 60))}</span><button class="x" title="Clear">${icon("x", "i sm")}</button></div>
    <div class="sbacts"><button data-a="Change">Change</button><button data-a="Remove">Remove</button><button data-a="Restyle">Restyle</button><button data-a="Replace text">Replace text</button><button data-a="Ask">Ask…</button></div>
    <div class="sbform" style="display:none"><input class="field" placeholder=""><button class="btn accent sm go">Do it</button></div>
    <div class="sbtweak" style="display:none">
      <label><span class="label">Text</span><input type="color" data-p="color"></label>
      <label><span class="label">Fill</span><input type="color" data-p="background-color"></label>
      <label><span class="label">Size</span><input type="range" min="8" max="96" data-p="font-size" data-u="px"></label>
      <label><span class="label">Padding</span><input type="range" min="0" max="80" data-p="padding" data-u="px"></label>
      <label><span class="label">Radius</span><input type="range" min="0" max="48" data-p="border-radius" data-u="px"></label>
      <button class="btn accent sm apply">Apply</button>
    </div>`;
  const frame = $(".pframe", st);
  const post = msg => { try { frame && frame.contentWindow.postMessage(msg, "*"); } catch (e) {} };
  $(".x", bar).onclick = () => { selection = null; post({ argus: "clear" }); bar.remove(); };
  const form = $(".sbform", bar), input = $("input", form), tweak = $(".sbtweak", bar);
  let action = "";
  const tweaks = {};
  bar.querySelectorAll(".sbacts button").forEach(b => b.onclick = () => {
    action = b.dataset.a;
    bar.querySelectorAll(".sbacts button").forEach(x => x.classList.toggle("on", x === b));
    if (action === "Remove") { designEdit("Remove", "Remove this element from the design completely."); return; }
    tweak.style.display = action === "Restyle" ? "" : "none";
    form.style.display = "";
    input.placeholder = { Change: "What should change? e.g. make it a 3-column grid", Restyle: "Describe the style, or use the controls", "Replace text": "New text", Ask: "Ask anything about this part" }[action];
    if (action === "Replace text") input.value = one.text;
    input.focus();
  });
  tweak.querySelectorAll("input").forEach(inp => {
    const s = one.styles || {};
    if (inp.dataset.p === "color") inp.value = rgbHex(s.color);
    if (inp.dataset.p === "background-color") inp.value = rgbHex(s.background);
    if (inp.dataset.p === "font-size") inp.value = parseInt(s.fontSize) || 16;
    if (inp.dataset.p === "padding") inp.value = parseInt(s.padding) || 0;
    if (inp.dataset.p === "border-radius") inp.value = parseInt(s.borderRadius) || 0;
    inp.oninput = () => { const v = inp.value + (inp.dataset.u || ""); tweaks[inp.dataset.p] = v; post({ argus: "style", prop: inp.dataset.p, value: v }); };
  });
  $(".apply", tweak).onclick = () => designEdit("Restyle", (input.value ? input.value + "\n" : "") + "Set these CSS values in the source: " + Object.entries(tweaks).map(([k, v]) => `${k}: ${v}`).join("; "));
  const go = () => { if (!input.value.trim() && action !== "Restyle") return; designEdit(action, action === "Replace text" ? `Replace its text with: ${input.value}` : input.value); };
  $(".go", form).onclick = go;
  input.onkeydown = e => { if (e.key === "Enter") { e.preventDefault(); go(); } };
  st.append(bar);
}

function designEdit(action, request) {
  if (!selection || busy) return;
  const t = D.target.kind === "url" ? `dev server ${D.target.url} (find the source file)` : D.target.path;
  let text = `[Design edit] ${action}\nFile: ${t}`;
  selection.items.forEach(it => {
    // A 3D part is an entry in the page's argus-parts JSON, not a tag in the markup.
    text += it.part ? `\nPart: ${it.part.id} (${it.part.label || it.part.id})\n\`\`\`json\n${it.html}\n\`\`\`` : `\nElement: ${it.selector}\n\`\`\`html\n${it.html}\n\`\`\``;
  });
  text += `\nRequest: ${request}`;
  selection = null; selectOn = false;
  drawStage();
  sendText(text, []);
}

function rgbHex(c) {
  const m = (c || "").match(/\d+/g); if (!m || m.length < 3) return "#000000";
  return "#" + m.slice(0, 3).map(x => (+x).toString(16).padStart(2, "0")).join("");
}

// ---------- setup ----------
// The first-run flow is onboard.js (window.VIEWS.setup).

function pcTable(info) {
  const kv = h("div", "kv");
  const add = (k, v) => kv.append(h("span", "label", k), h("span", "v", esc(v)));
  add("System", `${info.os_name} · ${info.arch}`);
  add("Processor", `${info.cpu || "Unknown"} · ${info.cores} threads`);
  add("Memory", `${Math.round(info.ram_gb)} GB RAM · ${Math.round(info.disk_free_gb)} GB free disk`);
  add("Graphics", (info.gpu || []).join(", ") || "None detected");
  add("Shell", `${info.shell} · ${info.shell_path}`);
  add("Packages", (info.pkg_managers || []).join(", ") || "None found");
  add("Tools", Object.keys(info.tools || {}).sort().join("  ") || "None");
  return kv;
}

// Provider list with keys: add/test/remove keys, get-a-key page, per-provider model, quota.
// opts.setup shows only the free providers first, with the rest behind "More providers".
function providerRows(redraw, opts = {}) {
  const wrap = h("div");
  const rows = h("div", "rows prov");
  const free = ["argus", "gemini", "anthropic", "groq", "cerebras", "openrouter", "nvidia", "mistral"];
  let list = opts.only || (S.providers || []).filter(p => p.id !== "pollinations");
  let rest = [];
  if (opts.setup) { rest = list.filter(p => !free.includes(p.id) && !p.ready); list = list.filter(p => free.includes(p.id) || p.ready); }
  const draw = (target, items) => items.forEach(p => target.append(...providerRow(p, redraw)));
  draw(rows, list);
  wrap.append(rows);
  if (rest.length) {
    const more = h("button", "btn ghost sm", `${icon("down", "i sm")}More providers (${rest.length})`); more.style.marginTop = "8px";
    more.onclick = () => { more.remove(); const r2 = h("div", "rows prov"); r2.style.marginTop = "8px"; draw(r2, rest); wrap.append(r2); };
    wrap.append(more);
  }
  return wrap;
}

function providerRow(p, redraw) {
  const r = h("div", "r");
  const status = p.ready ? `<span class="pill acc">${p.keys > 1 ? p.keys + " keys" : p.keyless ? "Local" : "Ready"}</span>` : "";
  r.innerHTML = `<span class="dot ${p.ready ? "" : "off"}"></span><div class="main"><div class="t">${esc(p.short)} ${p.free && !p.keyless ? '<span class="pill">Free tier</span>' : ""} ${status}</div><div class="s">${p.ready ? `<span class="mono">${esc(p.model || "no model chosen")}</span>` : p.keyless ? "Runs on this computer, no key" : p.id === "custom" ? "Any OpenAI-compatible service" : "Key starts " + esc(p.key_hint)}</div></div>`;
  const acts = h("div", "acts");
  const tgl = h("button", p.ready ? "btn ghost sm" : "btn line sm", p.ready ? `Manage${icon("down", "i sm")}` : `${icon("plus", "i sm")}Add`);
  acts.append(tgl); r.append(acts);
  const x = h("div", "xpand"); x.style.display = "none";
  tgl.onclick = () => { x.style.display = x.style.display ? "" : "none"; if (!x.dataset.built) { x.dataset.built = 1; buildProviderPanel(x, p, redraw); } };
  return [r, x];
}

async function buildProviderPanel(x, p, redraw) {
  x.innerHTML = "";
  const msg = h("div", "s small"); msg.style.marginTop = "8px";
  const done = async res => {
    if (res.ok) { msg.innerHTML = `<span class="ok">Saved (${esc(res.where)}).</span> ${esc(res.note || "")} Using <span class="mono">${esc(res.model)}</span>.`; await refreshState(); setTimeout(redraw, 900); }
    else msg.innerHTML = `<span class="bad">${esc(res.error)}</span>`;
  };
  if (p.id === "custom") {
    const f = h("div", "keyrow", `<input class="field mono cb" placeholder="https://my-service.example.com/v1" value="${esc(p.base || "")}"><input class="field cn" placeholder="Name (optional)" style="max-width:180px">`);
    f.style.marginBottom = "8px";
    $(".cb", f).onchange = () => API().SetCustomProvider($(".cb", f).value, $(".cn", f).value);
    $(".cn", f).onchange = () => API().SetCustomProvider($(".cb", f).value, $(".cn", f).value);
    x.append(f);
  }
  if (p.ready && !p.keyless) {
    x.append(h("div", "label sub2", "Keys"));
    const kl = h("div", "keylist");
    (await API().Keys(p.id) || []).forEach((k, i) => {
      const d = h("div", "", `<span>${esc(k.masked)}</span>${k.main ? '<span class="pill">Main</span>' : `<span class="pill">Key ${i + 1}</span>`}<span class="weak small">${esc(k.source)}</span><span class="grow"></span>`);
      const rm = h("button", "btn ghost xs", "Remove"); rm.onclick = async () => { const r = await API().RemoveKey(p.id, i); if (r && r !== "ok") { d.append(h("div", "weak small", esc(r))); return; } await refreshState(); redraw(); };
      d.append(rm); kl.append(d);
    });
    x.append(kl);
  }
  if (!p.keyless) {
    x.append(h("div", "label sub2", p.ready ? "Add another key" : "Key"));
    const kr = h("div", "keyrow", `<input class="field mono" type="password" placeholder="${esc(p.key_hint && p.key_hint !== "…" ? p.key_hint : "Paste your key")}">`);
    if (p.key_page) { const g = h("button", "btn line sm", `Get a key${icon("ext", "i sm")}`); g.onclick = () => API().OpenURL(p.key_page); kr.append(g); }
    const sv = h("button", "btn accent sm", "Test & save");
    sv.onclick = async () => { sv.disabled = true; sv.textContent = "Testing…"; msg.textContent = ""; const res = await API().AddProvider(p.id, $("input", kr).value.trim()); sv.disabled = false; sv.textContent = "Test & save"; done(res); };
    $("input", kr).onkeydown = e => { if (e.key === "Enter") sv.click(); };
    kr.append(sv); x.append(kr);
    if (p.id === "openrouter") {
      const oc = h("button", "btn line sm", "Sign in with OpenRouter instead"); oc.style.marginTop = "8px";
      oc.onclick = async () => { oc.disabled = true; oc.textContent = "Waiting for you in the browser…"; done(await API().ConnectOpenRouter()); oc.disabled = false; oc.textContent = "Sign in with OpenRouter instead"; };
      x.append(oc);
    }
  } else if (!p.ready) {
    const b = h("button", "btn accent sm", "Check and add"); b.onclick = async () => { b.disabled = true; b.textContent = "Checking…"; done(await API().AddProvider(p.id, "")); b.disabled = false; b.textContent = "Check and add"; };
    x.append(b);
  }
  x.append(msg);
  if (p.ready) {
    x.append(h("div", "label sub2", "Model for " + p.short));
    const mb = h("div", "modelbox");
    const bar = h("div", "mbar", `<span class="mono small grow cur">${esc(p.model || "none")}</span>`);
    const rf = h("button", "btn ghost xs", `${icon("retry", "i sm")}Refresh list`);
    const dt = h("button", "btn ghost xs", "Check my plan");
    dt.title = "Sends each model a one-word test to see which ones your key's plan allows (uses a little quota)";
    bar.append(rf, dt);
    const ml = h("div", "mlist"); const mf = h("div", "mfoot2");
    mb.append(bar, ml, mf); x.append(mb);
    const load = async (how) => {
      ml.innerHTML = `<div class="pnote">${how === "detect" ? "Checking which models your plan allows…" : "Loading models…"}</div>`;
      const l = how === "detect" ? await API().DetectModels(p.id) : await API().ModelOptions(p.id, how === "refresh");
      drawModelRows(ml, p, l, p.model, async m => {
        if (m.tools === "no") { mf.innerHTML = `<span class="bad">${esc(m.id)} can't call tools, so ${BrandName.NAME} can't act with it. Pick one marked Tools.</span>`; return; }
        await API().SetProviderModel(p.id, m.id); p.model = m.id; $(".cur", bar).textContent = m.id; $$(".mrow", ml).forEach(r => r.classList.toggle("cur", r.dataset.id === m.id)); await refreshState();
      });
      mf.innerHTML = `${l.plan ? `<span class="pill acc">${esc(l.plan)}</span>` : ""}<span>${(l.models || []).length} models${l.fetched ? " · live list " + esc(l.fetched) : " · built-in list"}</span>`;
    };
    rf.onclick = () => load("refresh"); dt.onclick = () => load("detect");
    load("");
    const qa = h("div", "keyrow"); qa.style.marginTop = "12px";
    const qb = h("button", "btn line sm", `${icon("chart", "i sm")}Plan & quota`);
    const tb = h("button", "btn line sm", "Test");
    const mk = h("button", "btn line sm", "Make default");
    const rm = h("button", "btn ghost sm danger", `${icon("trash", "i sm")}Remove ${esc(p.short)}`);
    const qout = h("div"); qout.style.marginTop = "8px";
    qb.onclick = async () => { qb.disabled = true; qout.innerHTML = `<div class="sub small">Checking…</div>`; const q = await API().Quota(p.id); qb.disabled = false;
      qout.innerHTML = `<div class="qrows">${(q.rows || []).map(r => `<span>${esc(r.label)}</span><span class="mono">${esc(r.value)}</span>`).join("")}</div>${q.note ? `<div class="sub small" style="margin-top:6px">${esc(q.note)}</div>` : ""}`;
      if (q.page) { const o = h("button", "btn ghost xs", `Open ${esc(p.short)}'s usage page${icon("ext", "i sm")}`); o.style.marginTop = "6px"; o.onclick = () => API().OpenURL(q.page); qout.append(o); } };
    tb.onclick = async () => { tb.disabled = true; tb.textContent = "Testing…"; const c = await API().TestModel(p.id, ""); tb.disabled = false; tb.textContent = "Test"; qout.innerHTML = `<div class="small ${c.ok ? "ok" : "bad"}">${esc(c.detail)}</div>`; };
    mk.onclick = async () => { const l = await API().SelectModel(p.id, ""); setModel(l); await refreshState(); qout.innerHTML = `<div class="small ok">${esc(p.short)} is now the default.</div>`; };
    rm.onclick = async () => { if (!rm.dataset.sure) { rm.dataset.sure = 1; rm.textContent = "Remove its keys too? Click again"; return; } const r = await API().RemoveProvider(p.id); if (r && r !== "ok") { rm.textContent = r; delete rm.dataset.sure; await refreshState(); return; } await refreshState(); redraw(); };
    qa.append(tb, qb, mk, h("span", "grow"), rm); x.append(qa, qout);
  }
}

// ---------- settings ----------
const SECTIONS = [
  ["models", "Models", "layers"], ["providers", "Providers & keys", "key"], ["secrets", "Secrets", "lock"], ["usage", "Usage", "chart"],
  ["behaviour", "Behaviour", "sliders"], ["appearance", "Appearance", "palette"], ["memory", "Memory", "brain"],
  ["skills", "Skills", "book"], ["computer", "This computer", "cpu"], ["updates", "Updates", "dl"],
];
let settingsSection = "models";
// v0.23 Settings as Argus Mobile's You page (ArgusSettings.GROUPS / kit SettingsGroup): the account on top, then
// grouped glass cards of rows (icon · title · value · chevron) under small caps section labels. Every SECTIONS entry
// shows: one no group names lands in System, so a section added by a module is never dropped.
const SETTINGS_GROUPS = [
  ["", ["usage", "memory"]],
  [BrandName.NAME, ["models", "providers", "secrets", "behaviour"]],
  ["Apps & skills", ["accounts", "mcp", "skills"]],
  ["You & this computer", ["notifications", "appearance", "computer"]],
  ["System", ["updates", "about"]],
];
function settingsValue(id) {
  if (id === "models") {
    const sel = S.selection || { auto: true }; return sel.auto ? "Auto" : (sel.label || "");
  }
  if (id === "providers") return String((S.providers || []).filter(p => p.has_key).length || "");
  if (id === "appearance") return ({ light: "Light", dark: "Dark" })[S.prefs && S.prefs.theme] || "Match system";
  if (id === "updates") return S.version || "";
  if (id === "secrets" && window.SecretForm) { const n = (SecretForm.cached || []).length; return n ? String(n) : ""; }
  return "";
}
function settingsNav(nav, onPick) {
  const acct = typeof ACCT !== "undefined" && ACCT && ACCT.signed_in && ACCT.user;
  const placed = new Set(SETTINGS_GROUPS.flatMap(g => g[1]).concat(["account"]));
  const groups = SETTINGS_GROUPS.map(([t, ids]) => [t, ids.slice()]);
  SECTIONS.forEach(([id]) => { if (!placed.has(id)) groups[groups.length - 1][1].splice(-1, 0, id); });
  const row = (id, name, ic, extraCls = "") => {
    const b = h("button", "srow" + extraCls + (id === settingsSection ? " on" : ""));
    b.dataset.s = id;
    const v = settingsValue(id);
    b.innerHTML = `${Lucide.svg(Lucide.MAP[ic] || ic, "i sic")}<span class="stl">${esc(name)}</span>${v ? `<span class="sval">${esc(v)}</span>` : ""}${Lucide.svg("chevron-right", "i sm schev")}`;
    if (id === "updates") b.insertBefore(h("span", "count", UPD && UPD.available && !UPD.skipped ? "NEW" : ""), b.querySelector(".schev"));
    b.onclick = () => onPick(id, b);
    return b;
  };
  const sec = id => SECTIONS.find(x => x[0] === id);
  if (sec("account")) {
    const me = h("button", "sme" + (settingsSection === "account" ? " on" : ""));
    me.dataset.s = "account";
    const nm = acct ? (acct.name || acct.email || "Your account") : "Not signed in";
    const sub = acct ? (acct.name && acct.email ? acct.email : "Account") : "Sign in (optional)";
    const av = acct && typeof avColor === "function" ? `<span class="smeav" style="background:${avColor(acct)}">${esc(avLetter(acct))}</span>` : `<span class="smeav off">${Lucide.svg("user")}</span>`;
    me.innerHTML = `${av}<span class="smet"><span class="smen">${esc(nm)}</span><span class="smes">${esc(sub)}</span></span>${Lucide.svg("chevron-right", "i sm schev")}`;
    // The account's picture, as the rail badge and the Account card show it (the letter until it loads, or without one).
    if (acct && /^https:\/\//.test(acct.avatar_url || "")) {
      const sp = me.querySelector(".smeav"), img = new Image(); img.alt = ""; img.referrerPolicy = "no-referrer";
      img.onload = () => { sp.textContent = ""; sp.append(img); };
      img.src = acct.avatar_url;
    }
    me.onclick = () => onPick("account", me);
    nav.append(me);
  }
  groups.forEach(([title, ids]) => {
    const items = ids.map(sec).filter(Boolean);
    if (!items.length) return;
    const g = h("div", "sgroup");
    if (title) g.append(h("div", "sgt label", esc(title)));
    const card = h("div", "scard");
    items.forEach(([id, name, ic]) => card.append(row(id, name, ic)));
    g.append(card); nav.append(g);
  });
}

function settingsView(el, focus) {
  if (focus) settingsSection = focus;
  if (!SECTIONS.some(x => x[0] === settingsSection)) settingsSection = "models";
  const wrap = h("div", "settings");
  const nav = h("nav", "snav", `<span class="label">Settings</span>`);
  const pageEl = h("div", "spage"); let col = h("div", "col"); pageEl.append(col);
  settingsNav(nav, (id, b) => { settingsSection = id; $$(".srow, .sme", nav).forEach(x => x.classList.toggle("on", x === b)); drawSection(); });
  nav.append(h("div", "sver", `${BrandName.NAME} ${esc(S.version)} · shared with ${BrandName.NAME} CLI in ~/.argus`));
  wrap.append(nav, pageEl); el.append(wrap);
  // Two quick clicks (or a redraw while a section loads) used to interleave: both draws awaited, then both appended
  // into the same column (the page showed twice). Each draw now renders into its own column and only the newest lands.
  let gen = 0;
  const drawSection = async () => {
    const my = ++gen;
    await refreshState();
    if (my !== gen) return;
    const sec = settingsSection;
    const fresh = h("div", "col"); pageEl.scrollTop = 0;
    const [, name] = SECTIONS.find(s => s[0] === sec) || SECTIONS[0];
    const head = h("div", "phead", `<div class="ph"><div class="label acc">Settings</div><h1>${esc(name)}</h1></div>`);
    fresh.append(head);
    col.replaceWith(fresh); col = fresh;
    await ((window.SETTINGS_FNS && window.SETTINGS_FNS[sec]) || ({ models: setModels, providers: setProviders, usage: setUsage, behaviour: setBehaviour, appearance: setAppearance, memory: setMemory, skills: setSkills, computer: setComputer, updates: setUpdates })[sec])(fresh, drawSection);
  };
  drawSection();
}

async function setModels(col, redraw) {
  // 0.39.x: one picker button per job (the same menu as the chat's model pill); the rest tucked under More.
  const sel = S.selection || { auto: true };
  col.classList.add("mset");
  const ready = (S.providers || []).filter(p => p.ready && p.id !== "pollinations");
  const shortOf = id => ((S.providers || []).find(p => p.id === id) || { short: id }).short;
  const mbtn = (text, title) => { const b = h("button", "mbtn", `<span class="mbt">${esc(text)}</span>${icon("down", "i xs")}`); b.type = "button"; b.title = title || ""; b.setAttribute("aria-haspopup", "listbox"); return b; };
  const pick = (b, opts) => { b.onclick = e => { e.stopPropagation(); if (window.ModelPill) ModelPill.pickFor(b, opts); }; };

  // 01 default
  const g1 = group("Default model", "New chats answer with this. Any chat can pick its own from the button by the message box.");
  const curText = sel.auto ? "Auto" : (sel.model || sel.label || "Choose");
  const line = h("div", "mdl", `<div class="mdlt"><b>${sel.auto ? "Auto" : esc(shortOf(sel.provider))}</b><span>${sel.auto ? "Picks the fastest working model from Auto's list." : `<span class="mono">${esc(sel.model || sel.label || "")}</span>`}</span></div>`);
  const db = mbtn(ready.length ? curText : "Add a model", "Change the default model");
  if (ready.length) pick(db, { mode: "default", current: sel.auto ? { auto: true } : { provider: sel.provider, model: sel.model },
    onPick: async (prov, model) => { setModel(await API().SelectModel(prov, model)); await refreshState(); redraw(); if (window.ModelPill) ModelPill.sync(); } });
  else db.onclick = () => addModels();
  line.append(db); g1.append(line);
  const rt = S.routing || {};
  if (!sel.auto) {
    const fb = h("label", "toggle", `<input type="checkbox" ${rt.fallback ? "checked" : ""}><span><span class="tt">If it doesn't answer, use Auto</span></span>`);
    fb.style.marginTop = "10px";
    $("input", fb).onchange = e => { rt.fallback = e.target.checked; API().SetRouting(rt); };
    g1.append(fb);
  }

  // 02 Auto's list
  const fs = h("button", "btn ghost xs", "Use the free ones"); fs.title = "Every free provider you have a key for, in the recommended order";
  const g2 = group("Auto's list", "Tried from the top. A resting model comes back by itself.", fs);
  const rows = h("div", "rows");
  const status = await API().RouterStatus() || [];
  const stat = {}; status.forEach(s => stat[s.provider + "|" + s.model] = s);
  const chain = (S.chain || []).slice();
  const save = async c => { await API().SetChain(c); await refreshState(); redraw(); };
  fs.onclick = async () => { await API().UseFreeStack(); await refreshState(); redraw(); };
  chain.forEach((e, i) => {
    const pv = (S.providers || []).find(p => p.id === e.provider) || { short: e.provider };
    const st = stat[e.provider + "|" + e.model];
    const noTools = st && !st.can_tools;
    const health = !pv.ready ? "No key" : noTools ? "Chat only" : st ? (st.cooling ? "Resting" : st.ok && st.fails > st.ok ? "Shaky" : st.ok ? "Working" : st.fails ? "Not answering" : "Ready") : "Ready";
    const why = st ? (st.cooling ? `Back in about ${st.cooling} s${st.resting ? " · " + st.resting : ""}` : st.ok ? `About ${st.avg_ms} ms` : "") + (st.last_error ? (st.ok || st.cooling ? " · " : "") + "Last error: " + st.last_error : "") : "";
    const r = h("div", "r chainrow", `<span class="n">${pad(i + 1)}</span><div class="main"><div class="t">${esc(e.model || pv.model || "its usual model")} <span class="dot ${!pv.ready || noTools || (st && !st.ok && st.fails) ? "off" : st && st.cooling ? "warn" : ""}"></span></div><div class="s">${esc(pv.short)} · <span title="${esc(why)}">${esc(health)}</span></div></div>`);
    const ac = h("div", "acts");
    const up = h("button", "btn ghost xs icon", icon("up", "i sm")); up.disabled = i === 0; up.title = "Move up";
    const dn = h("button", "btn ghost xs icon", icon("down", "i sm")); dn.disabled = i === chain.length - 1; dn.title = "Move down";
    const rm = h("button", "btn ghost xs icon", icon("x", "i sm")); rm.title = "Take off the list";
    up.onclick = () => { const c = chain.slice(); [c[i - 1], c[i]] = [c[i], c[i - 1]]; save(c); };
    dn.onclick = () => { const c = chain.slice(); [c[i + 1], c[i]] = [c[i], c[i + 1]]; save(c); };
    rm.onclick = () => save(chain.filter((_, j) => j !== i));
    ac.append(up, dn, rm); r.append(ac); rows.append(r);
  });
  if (!chain.length) rows.append(h("div", "empty", "<b>Nothing here yet</b>Add a provider and it joins this list."));
  g2.append(rows);
  const addRow = h("div", "chainhd");
  if (ready.length) {
    const ab = h("button", "btn line sm", `${icon("plus", "i sm")}Add a model`); ab.type = "button";
    pick(ab, { mode: "chain", onPick: async (prov, model) => {
      if (chain.some(e => e.provider === prov && e.model === model)) return { error: "It's already on the list." };
      await save(chain.concat([{ provider: prov, model }]));
    } });
    addRow.append(ab);
  }
  const ap = h("button", "btn ghost sm", `${icon("key", "i sm")}Add a provider`); ap.type = "button"; ap.onclick = () => addModels(); addRow.append(ap);
  g2.append(addRow);

  // 03 the rest, folded
  const more = h("details", "mfold", `<summary>${icon("down", "i xs")}More options</summary>`);
  const bx = h("div", "box pad formgrid");
  const tg = (on, title, desc, fn) => { const l = h("label", "toggle", `<input type="checkbox" ${on ? "checked" : ""}><span><span class="tt">${title}</span><span class="td">${desc}</span></span>`); $("input", l).onchange = e => fn(e.target.checked); return l; };
  bx.append(
    tg(rt.fastest_first, "Fastest healthy model first", "Auto tries whichever has been answering fastest.", v => { rt.fastest_first = v; API().SetRouting(rt); }),
    tg(rt.keyless, "Keyless fallback for plain chat", "With no model set up, Pollinations may answer questions, without tools.", v => { rt.keyless = v; API().SetRouting(rt); }),
  );
  const cap = h("div", "keyrow", `<span class="tt" style="color:var(--ink);flex:1">Daily spend cap (USD) <span class="td sub small" style="display:block">Past it, paid models hand over to free ones until tomorrow. Today: $${(rt.today_cost || 0).toFixed(4)}.</span></span><input class="field mono" style="max-width:110px" placeholder="none" value="${rt.daily_cap || ""}">`);
  $("input", cap).onchange = e => { rt.daily_cap = parseFloat(e.target.value) || 0; API().SetRouting(rt); };
  bx.append(cap); more.append(bx);
  col.append(g1, g2, more);
}

async function setProviders(col, redraw) {
  // 0.39.0: adding a provider is one short flow (addprov.js); below it, only the ones you have.
  col.append(h("p", "lead", "Add the AI services you use. Keys stay in your system keychain. Add a second key to the same service and " + BrandName.NAME + " switches to it when the first runs out."));
  col.lastChild.style.marginBottom = "20px";
  const flow = h("div");
  const addBtn = h("button", "btn accent", `${icon("plus", "i sm")}Add a provider`);
  addBtn.type = "button";
  const openFlow = () => {
    addBtn.style.display = "none";
    window.AddProv.mount(flow, { done: async () => { await refreshState(); redraw(); }, cancel: () => { flow.innerHTML = ""; addBtn.style.display = ""; } });
    flow.scrollIntoView && flow.scrollIntoView({ block: "nearest" });
  };
  addBtn.onclick = openFlow;
  const top = h("div"); top.style.marginBottom = "22px"; top.append(addBtn, flow);
  col.append(top);
  const mine = (S.providers || []).filter(p => p.ready && p.id !== "pollinations");
  const g = group("Your providers");
  if (mine.length) g.append(providerRows(redraw, { only: mine }));
  else g.append(h("div", "empty", "<b>Nothing added yet</b>Add a provider above. Gemini, Groq and Cerebras have free keys."));
  col.append(g);
  if (window.__openAddProvider || !mine.length) { window.__openAddProvider = false; if (window.AddProv) openFlow(); }
}

async function setUsage(col, redraw) {
  const u = await API().Usage() || {};
  const fmtN = n => n >= 1e6 ? (n / 1e6).toFixed(1) + "M" : n >= 1e3 ? (n / 1e3).toFixed(1) + "K" : String(n || 0);
  const money = t => t && t.priced ? "$" + (t.cost || 0).toFixed(t.cost < 1 ? 4 : 2) : (t && t.cost ? "≈$" + t.cost.toFixed(4) : "$0");
  col.append(h("p", "lead", "Tokens per day and model, with a cost estimate where the price is known. Free tiers count as $0. Counted on this computer."));
  col.lastChild.style.marginBottom = "20px";
  const t = u.today || {}, m = u.month || {};
  const stats = h("div", "stats", `<div><div class="label">Today</div><div class="v">${fmtN((t.in || 0) + (t.out || 0))}</div><div class="sub small">tokens · ${t.calls || 0} calls</div></div>
    <div><div class="label">Today's cost</div><div class="v">${money(t)}</div><div class="sub small">estimated</div></div>
    <div><div class="label">This month</div><div class="v">${fmtN((m.in || 0) + (m.out || 0))}</div><div class="sub small">tokens · ${m.calls || 0} calls</div></div>
    <div><div class="label">Month's cost</div><div class="v">${money(m)}</div><div class="sub small">estimated</div></div>`);
  const days = u.days || [];
  const max = Math.max(1, ...days.map(d => d.tokens));
  const chart = h("div", "chart", days.map(d => `<div class="${d.tokens ? "" : "z"}" style="height:${Math.max(2, Math.round(d.tokens / max * 100))}%" title="${esc(d.day)}: ${fmtN(d.tokens)} tokens · ${d.calls} calls"></div>`).join(""));
  const cx = h("div", "chartx", `<span class="label weak">${esc((days[0] || {}).day || "")}</span><span class="label weak">Last 14 days</span><span class="label weak">Today</span>`);
  const g1 = group("Overview"); g1.append(stats, chart, cx);
  const rs = h("button", "btn ghost xs", "Reset");
  rs.onclick = async () => { if (!rs.dataset.sure) { rs.dataset.sure = 1; rs.textContent = "Clear all usage? Click again"; return; } await API().ResetUsage(); redraw(); };
  const g2 = group("By model · this month", "", rs);
  const rows = h("div", "rows");
  (u.models || []).forEach((x, i) => rows.append(h("div", "r", `<span class="n">${pad(i + 1)}</span><div class="main"><div class="t">${esc((S.providers.find(p => p.id === x.provider) || {}).short || x.provider)} <span class="mono small sub">${esc(x.model)}</span></div><div class="s">${fmtN(x.in)} in · ${fmtN(x.out)} out · ${x.calls} calls</div></div><span class="mono small">${money(x)}</span>`)));
  if (!(u.models || []).length) rows.append(h("div", "empty", "<b>No usage yet</b>It shows up here after your first message."));
  g2.append(rows);
  col.append(g1, g2);
}

async function setBehaviour(col, redraw) {
  const g1 = group("Modes");
  const bx = h("div", "box pad formgrid");
  bx.append(modeSetting("Work mode", "Ctrl+Tab", [["plan", "Plan", "Reads and plans. Changes nothing."], ["build", "Build", "Can edit files and run commands."]], MODES.work_mode, async k => { await setWorkMode(k); redraw(); }));
  bx.append(modeSetting("Approval", "Shift+Tab", [["ask", "Ask", "Asks before every command."], ["auto", "Auto", "Read-only commands run. Others ask."], ["autopilot", "Full access", "Nothing asks. Dangerous commands stay blocked."]], MODES.approval, async k => { await setApproval(k); redraw(); }));
  bx.append(cycleKeySetting(redraw));
  g1.append(bx);
  const gR = allowGroup();
  const gA = group("Chat");
  const bxA = h("div", "box pad formgrid"); gA.append(bxA);
  const g2 = group("Design tab", ("When " + BrandName.NAME + " makes something visual, open it in Design:"));
  const seg2 = h("div", "seg");
  [["ask", "Ask first"], ["always", "Always"], ["never", "Never"]].forEach(([k, t]) => { const b = h("button", (S.prefs.design_mode || "ask") === k ? "on" : "", t); b.onclick = async () => { await API().SetDesignMode(k); S.prefs.design_mode = k; redraw(); }; seg2.append(b); });
  g2.append(seg2);
  const g3 = group("Style", ("How " + BrandName.NAME + " should talk to you (optional)."));
  const pers = h("textarea", "field"); pers.placeholder = "e.g. Short answers. Explain like I'm new to coding."; pers.value = S.persona || "";
  const ps = h("button", "btn line sm", "Save style"); ps.style.marginTop = "8px";
  ps.onclick = async () => { await API().SetPersona(pers.value); ps.textContent = "Saved"; setTimeout(() => ps.textContent = "Save style", 1200); };
  g3.append(pers, ps);
  const t2 = h("label", "toggle", `<input type="checkbox" ${S.prefs.show_steps ? "checked" : ""}><span><span class="tt">Show every step (power users)</span><span class="td">Off: one plain-English status line per answer; click “Worked · N steps” to see each step and its exact command.</span></span>`);
  $("input", t2).onchange = e => { API().SetShowSteps(e.target.checked); S.prefs.show_steps = e.target.checked; };
  bxA.append(t2);
  const t3 = h("label", "toggle", `<input type="checkbox" ${foldCards() ? "checked" : ""}><span><span class="tt">Fold long answers into cards</span><span class="td">The short answer stays in view; tables, long lists and reports go in a card you can expand.</span></span>`);
  $("input", t3).onchange = e => { API().SetFoldCards(e.target.checked); S.prefs.fold_cards = e.target.checked; };
  bxA.append(t3);
  const t4 = h("label", "toggle", `<input type="checkbox" ${S.prefs.auto_titles !== false ? "checked" : ""}><span><span class="tt">Name chats by their topic</span><span class="td">A tiny call on your cheapest model titles each chat by what it's mostly about, and updates it as the chat moves on. Double-click a chat to rename it yourself.</span></span>`);
  $("input", t4).onchange = e => { API().SetAutoTitles(e.target.checked); S.prefs.auto_titles = e.target.checked; };
  bxA.append(t4);
  col.append(g1, gR, gA, voiceGroup(redraw), backgroundGroup(redraw), agentsGroup(redraw), g2, Polish.personalityGroup(redraw), g3);
}

// 0.33.0: Settings › Behaviour › Always allowed commands. Each rule (a program and its subcommand, like npm test)
// runs without a card in Ask and Auto. The list is the user's: remove a rule and its commands ask again, or add one.
function allowGroup() {
  const g = group("Always allowed", "These commands run without asking, with any extra arguments.");
  const bx = h("div", "box pad"); g.append(bx);
  const list = h("div", "rows allowrules");
  const err = h("div", "td"); err.style.display = "none";
  const draw = async () => {
    let rules = []; try { rules = await API().AllowedCommands() || []; } catch (e) {}
    list.innerHTML = "";
    if (!rules.length) list.append(h("div", "empty", "None yet."));
    rules.forEach(r => {
      const row = h("div", "r", `<div class="main"><div class="t mono">${esc(r)}</div></div>`);
      const rm = h("button", "btn ghost xs", "Remove");
      rm.onclick = async () => { await API().RemoveAllowedCommand(r); draw(); };
      row.append(rm); list.append(row);
    });
  };
  const add = h("div", "keyrow"); add.style.marginTop = "10px";
  const inp = h("input", "field mono"); inp.placeholder = "npm test";
  const btn = h("button", "btn line sm", "Add");
  const go = async () => {
    const why = await API().AddAllowedCommand(inp.value);
    if (why) { err.textContent = why; err.style.display = ""; return; }
    err.style.display = "none"; inp.value = ""; draw();
  };
  btn.onclick = go;
  inp.onkeydown = e => { if (e.key === "Enter") go(); };
  add.append(inp, btn);
  bx.append(list, add, err);
  draw();
  return g;
}

// 2026-12-19: an optional shortcut that steps Approval through Ask, Auto and Full access (composer.js isCycleKey). Off by
// default, since Shift+Tab never reaches Full access on purpose; turning it on is the deliberate choice.
function cycleKeySetting(redraw) {
  const cur = MODES.key_cycle || "";
  const r = h("div", "modeset", `<div class="mst"><span class="tt">Cycle Approval shortcut</span></div>`);
  const seg = h("div", "mseg big");
  [["", "Off"], ["ctrl+shift+a", cycleLabel("ctrl+shift+a")], ["alt+a", cycleLabel("alt+a")]].forEach(([k, t]) => {
    const b = h("button", k === cur ? "on" : "", esc(t));
    b.onclick = async () => { if (API().SetApprovalCycleKey) applyModes(await API().SetApprovalCycleKey(k)); redraw(); };
    seg.append(b);
  });
  r.append(seg, h("div", "td", cur ? `${esc(cycleLabel(cur))} steps Ask → Auto → Full access → Ask from the chat. The mode chip's icon shows which is on.` : "Off. Pick a shortcut to step Ask → Auto → Full access with one key, Full access included."));
  return r;
}

function modeSetting(title, key, opts, cur, pick) {
  const r = h("div", "modeset", `<div class="mst"><span class="tt">${esc(title)}</span><span class="kbd">${esc(key)}</span></div>`);
  const seg = h("div", "mseg big");
  opts.forEach(([k, t]) => { const b = h("button", k === cur ? "on" : "", esc(t)); b.onclick = () => pick(k); seg.append(b); });
  const d = h("div", "td", esc((opts.find(o => o[0] === cur) || opts[0])[2]));
  r.append(seg, d);
  if (title === "Approval") seg.classList.toggle("pilot", cur === "autopilot");
  return r;
}

// Settings › Behaviour › Voice input (local Whisper).
function voiceGroup(redraw) {
  const g = group("Voice input", "Speech to text with Whisper, on this PC. Free and offline after a one-time download.");
  const bx = h("div", "box pad formgrid"); g.append(bx);
  (async () => {
    let st = null; try { st = await API().STTStatus(); } catch (e) {}
    if (!st || typeof st !== "object") { bx.append(h("div", "td", "Not available in this build.")); return; }
    const state = st.ready ? `Ready · ${esc(st.model)} model` : st.engine_how === "manual" && !st.engine ? esc(st.note) : "Not set up yet. Click the mic in the composer to set it up.";
    bx.append(h("div", "modeset", `<div class="mst"><span class="tt">Status</span></div><div class="td">${state}</div>`));
    const seg = h("div", "mseg big");
    (st.models || []).forEach(m => { const b = h("button", m.name === st.model ? "on" : "", `${esc(m.name)} · ${m.mb} MB`); b.title = m.note; b.onclick = async () => { await API().SetSTT(m.name, ""); redraw(); }; seg.append(b); });
    const r = h("div", "modeset", `<div class="mst"><span class="tt">Model</span></div>`); r.append(seg, h("div", "td", "Bigger is more accurate and slower. A new model downloads the next time you use the mic."));
    bx.append(r);
    const lang = h("input", "field mono"); lang.value = st.lang || "auto"; lang.placeholder = "auto";
    lang.onchange = () => API().SetSTT("", lang.value || "auto");
    const lr = h("div", "modeset", `<div class="mst"><span class="tt">Language</span></div>`); lr.append(lang, h("div", "td", "auto, or a language code like en, fr, sw."));
    bx.append(lr);
  })();
  return g;
}

// Settings › Behaviour › Background agents: how many run at once.
function agentsGroup(redraw) {
  const g = group("Background agents & specialists", (BrandName.NAME + " does your tasks itself. It starts a background agent or splits work across specialists only when you ask (and for Design's Directions). More at once finishes sooner but works your computer harder."));
  const row = h("div", "hkrow", `<span class="tt">Run at most</span>`);
  const seg = h("div", "seg");
  const cur = S.prefs.max_agents || (S.info && S.info.cores && S.info.cores <= 2 ? 1 : 3);
  [1, 2, 3, 4, 6].forEach(n => { const b = h("button", cur === n ? "on" : "", `${n} at once`); b.onclick = async () => { S.prefs.max_agents = await API().SetMaxAgents(n); redraw(); }; seg.append(b); });
  row.append(seg);
  const bx = h("div", "box pad formgrid"); bx.append(row, h("div", "hknote", ("Extra agents and specialists wait in a queue and start when one finishes. Specialists that change code each work in their own git worktree (or a copy of the folder) until " + BrandName.NAME + " reviews and applies their changes.")));
  g.append(bx);
  return g;
}

// Settings › Behaviour › Background & shortcut.
function backgroundGroup(redraw) {
  const d = S.desktop || {};
  const mac = d.os === "darwin";
  const where = mac ? "menu bar" : "system tray";
  const g = group("Background & shortcut", `${BrandName.NAME} can stay in the ${where} and come back with one shortcut from anywhere.`);
  const bx = h("div", "box pad formgrid");
  const tb = h("label", "toggle", `<input type="checkbox" ${d.background ? "checked" : ""}><span><span class="tt">Keep running in the background</span><span class="td">Closing the window hides ${BrandName.NAME} in the ${where}. Quit from the ${where} menu.${d.tray ? "" : " The " + where + " isn't available here, so closing still quits."}</span></span>`);
  $("input", tb).onchange = async e => { await API().SetBackground(e.target.checked); d.background = e.target.checked; };
  const ta = h("label", "toggle", `<input type="checkbox" ${d.autostart ? "checked" : ""}><span><span class="tt">Start ${BrandName.NAME} when you sign in</span><span class="td">It starts hidden, ready for the shortcut.</span></span>`);
  $("input", ta).onchange = async e => { const err = await API().SetAutostart(e.target.checked); if (err) { e.target.checked = !e.target.checked; note.textContent = err; } else redraw(); };
  const row = h("div", "hkrow", `<span class="tt">Show or hide shortcut</span>`);
  const seg = h("div", "seg");
  const opts = (d.presets || []).concat([{ id: "off", label: "Off" }]);
  opts.forEach(p => { const b = h("button", d.hotkey === p.id ? "on" : "", esc(p.label)); b.onclick = async () => { S.desktop = { ...d, ...(await API().SetHotkey(p.id)) }; redraw(); }; seg.append(b); });
  row.append(seg);
  const note = h("div", "hknote");
  const st = h("div", "hkstatus");
  if (d.wayland) st.innerHTML = `<span class="dot ink"></span><span>Wayland doesn't let apps grab a global shortcut. Bind one in your desktop's keyboard settings to run <span class="mono">argus-desktop</span>.</span>`;
  else if (d.hotkey === "off") st.innerHTML = `<span class="dot off"></span><span>Shortcut off. The ${where} icon still opens ${BrandName.NAME}.</span>`;
  else st.innerHTML = `<span class="dot ${d.hotkey_ok ? "" : "ink"}"></span><span>${esc(d.hotkey_note || "")}</span>`;
  if (d.needs_access) {
    const acts = h("div", "keyrow"); acts.style.marginTop = "8px";
    const ga = h("button", "btn accent sm", "Grant access"); ga.onclick = () => API().GrantAccess();
    const tr = h("button", "btn line sm", "Try again"); tr.onclick = async () => { S.desktop = { ...d, ...(await API().RetryHotkey()) }; redraw(); };
    acts.append(ga, tr); st.append(acts);
  }
  bx.append(tb, ta, row, st, note);
  g.append(bx);
  return g;
}

async function setAppearance(col, redraw) {
  // Kept short: Look, Mode, Text size, then two switches. Nothing to read, everything one click.
  const mode = group("Mode");
  const seg = h("div", "seg");
  [["system", "System"], ["light", "Light"], ["dark", "Dark"]].forEach(([t, n]) => { const b = h("button", S.prefs.theme === t ? "on" : "", n); b.onclick = async () => { await API().SetTheme(t); S.prefs.theme = t; applyTheme(); redraw(); }; seg.append(b); });
  mode.append(seg);
  const size = group("Text size");
  const sseg = h("div", "seg");
  const sc = window.ArgusScale;
  if (sc) sc.PRESETS.forEach(pr => { const b = h("button", Math.abs(sc.get() - pr.value) < 0.015 ? "on" : "", pr.label); b.type = "button"; b.onclick = () => { sc.set(pr.value); redraw(); }; sseg.append(b); });
  size.append(sseg);
  const more = group("Options"); const bx = h("div", "box pad formgrid");
  const compact = h("label", "toggle", `<input id="compactSpacingToggle" type="checkbox" ${sc && sc.isCompact() ? "checked" : ""}><span><span class="tt">Compact spacing</span></span>`);
  $("input", compact).onchange = e => { sc && sc.setCompact(e.target.checked); };
  const motion = h("label", "toggle", `<input id="reduceMotionToggle" type="checkbox" ${localStorage.getItem('argus.reduceMotion') === '1' ? 'checked' : ''}><span><span class="tt">Reduce motion</span></span>`);
  $("input", motion).onchange = e => {
    localStorage.setItem('argus.reduceMotion', e.target.checked ? '1' : '0');
    if (window.ArgusMotion && typeof window.ArgusMotion.sync === 'function') window.ArgusMotion.sync();
    else if (window.ArgusMotion) window.ArgusMotion.enabled = !e.target.checked;
    document.documentElement.classList.toggle('reduce-motion', e.target.checked);
  };
  bx.append(...(window.ArgusOS ? [ArgusOS.renderGroup()] : []), compact, motion); more.append(bx);
  col.append(...(window.ArgusLooks ? [ArgusLooks.renderGroup(redraw)] : []), mode, ...(sc ? [size] : []), more);
}

async function setMemory(col) {
  const g = group(("What " + BrandName.NAME + " remembers"), ("Lasting facts " + BrandName.NAME + " saves as you work. Edit freely, one fact per line. Saved in " + BrandName.NAME + "'s local database (~/.argus/argus.db); each chat only gets the facts that matter to it."));
  g.id = "memory";
  const mem = h("textarea", "field"); mem.style.minHeight = "260px"; mem.value = S.memory || ""; mem.placeholder = ("Nothing yet. " + BrandName.NAME + " saves lasting facts here as you work, or type your own.");
  const ms = h("button", "btn line sm", "Save"); ms.style.marginTop = "8px"; ms.onclick = async () => { await API().SetMemory(mem.value); ms.textContent = "Saved"; setTimeout(() => ms.textContent = "Save", 1200); };
  const mg = h("button", "btn ghost sm", "Open the memory graph"); mg.style.cssText = "margin:8px 0 0 6px"; mg.onclick = () => show("memory");
  g.append(mem, ms, mg); col.append(g);
}

async function setSkills(col) {
  const g = group("Skills", ("Reusable instructions " + BrandName.NAME + " loads when a task matches. Ask " + BrandName.NAME + " to save one after a task; same SKILL.md format as the phone app."));
  const sk = h("div", "rows");
  (S.skills || []).forEach((s, i) => { const [n, ...d] = s.split(":"); sk.append(h("div", "r", `<span class="n">${pad(i + 1)}</span><div class="main"><div class="t mono small">${esc(n)}</div><div class="s">${esc(d.join(":").trim())}</div></div><span></span>`)); });
  if (!(S.skills || []).length) sk.append(h("div", "empty", "<b>No skills yet</b>After a task, say “save this as a skill”."));
  g.append(sk); col.append(g);
}

async function setComputer(col, redraw) {
  const rf = h("button", "btn ghost xs", `${icon("retry", "i sm")}Detect again`);
  rf.onclick = async () => { rf.textContent = "Detecting…"; await API().RefreshPC(); redraw(); };
  const g = group("Detected", (BrandName.NAME + " reads this itself so it never has to ask what you're running."), rf);
  g.append(pcTable(S.info)); col.append(g);
}

async function setUpdates(col) {
  const g = group("Updates"); g.id = "updates";
  const bx = h("div", "box pad");
  const ur = h("div", ""); const us = h("div", "label weak updstatus"); us.style.marginTop = "8px";
  const ub = h("div", "keyrow"); ub.style.marginTop = "12px";
  const chk = h("button", "btn line sm", "Check for updates"); const ins = h("button", "btn accent sm", "Update now"); ins.style.display = "none";
  const drawU = u => {
    if (!u) { ur.textContent = `You have ${S.version}.`; return; }
    if (u.error) ur.textContent = `You have ${u.current || S.version}. ${u.error}`;
    else if (u.available) ur.textContent = `${BrandName.NAME} ${u.latest} is out. You have ${u.current}. ${u.method || ""}`;
    else ur.textContent = `You're on the latest version, ${u.current}.`;
    ins.style.display = u.available ? "" : "none";
    ins.textContent = u.can_auto ? "Update now" : "Open downloads page";
  };
  chk.onclick = async () => { chk.disabled = true; chk.textContent = "Checking…"; drawU(await checkUpdate(false)); chk.disabled = false; chk.textContent = "Check again"; };
  ins.onclick = () => UPD && (UPD.can_auto ? installUpdate(bx) : API().OpenURL(UPD.page));
  const t3 = h("label", "toggle", `<input type="checkbox" ${S.prefs.no_update_check ? "" : "checked"}><span class="tt">Check for updates when ${BrandName.NAME} opens</span>`);
  $("input", t3).onchange = e => { API().SetUpdateCheck(e.target.checked); S.prefs.no_update_check = !e.target.checked; };
  t3.style.marginTop = "14px"; t3.style.display = "flex";
  ub.append(chk, ins); bx.append(ur, us, ub, t3); drawU(UPD); g.append(bx); col.append(g);
}

// ---------- doctor ----------
function doctorView(el) {
  const { col, acts } = page(el, "Doctor", "Check everything", "Pings each model in your route and checks the shell, tools, disk and scheduler.");
  const rows = h("div", "rows"); const run = h("button", "btn accent", "Run checks");
  acts.append(run); col.append(rows);
  run.onclick = async () => {
    run.disabled = true; run.textContent = "Checking…"; rows.innerHTML = `<div class="empty">Running checks…</div>`;
    // QA-polish QP-15: a failed call left the button stuck on "Checking…"; the result count was crammed
    // into the primary button ("9 of 11 passed · run again"). Status goes above the list, the button acts.
    let res = [];
    try { res = await API().Doctor() || []; }
    catch (e) { rows.innerHTML = `<div class="empty">The checks couldn't run: ${esc(String(e))}</div>`; run.disabled = false; run.textContent = "Try again"; return; }
    rows.innerHTML = "";
    const ok = res.filter(r => r.ok).length;
    run.disabled = false; run.textContent = "Run again";
    const prev = rows.previousElementSibling; if (prev && prev.classList.contains("docsum")) prev.remove();
    const sum = h("div", "label weak docsum", ok === res.length ? `All ${res.length} checks passed` : `${ok} of ${res.length} checks passed`);
    sum.style.margin = "0 0 8px 2px"; rows.before(sum);
    res.forEach((r, i) => {
      const row = h("div", "r", `<span class="dot ${r.ok ? "" : "ink"}"></span><div class="main"><div class="t">${esc(r.name)}</div><div class="s">${esc(r.detail)}</div></div>`);
      // A check that can be fixed in one click (a macOS privacy pane) gets a button; the rest a status label.
      if (!r.ok && r.fix) { const b = h("button", "btn line sm fixbtn", `Fix${icon("ext", "i sm")}`); b.onclick = () => API().OpenURL(r.fix); row.append(b); }
      else row.append(h("span", `pill ${r.ok ? "acc" : "ink"}`, r.ok ? "OK" : "Fix"));
      rows.append(row);
    });
  };
  run.click();
  if (window.ArgusStorage) ArgusStorage.mount(col); // Dec 2026: what Argus keeps on disk (storage.js)
}

// ---------- jobs ----------
// Unreleased: a row's × removes the job (a running one is stopped first, jobs_dismiss_app.go); Clear removes every
// finished one. Shares the removal rules with the Overview's Background Tasks (jobs-logic.js).
const jobsPageGone = window.ArgusJobsLogic ? ArgusJobsLogic.Removals() : null;
function jobsView(el) {
  const { col, acts } = page(el, "Jobs", "Background jobs", ("Servers, watchers and long builds " + BrandName.NAME + " started. They stop when you quit " + BrandName.NAME + "."));
  const JL = window.ArgusJobsLogic;
  const clr = h("button", "btn ghost sm jobs-clear", "Clear"); clr.title = "Remove finished jobs"; clr.style.display = "none";
  const rf = h("button", "btn line sm", `${icon("retry", "i sm")}Refresh`); acts.append(clr, rf);
  const rows = h("div", "rows"); const box = h("div", "logbox"); box.style.marginTop = "14px"; box.style.display = "none";
  col.append(rows, box);
  let lines = [];
  const paint = () => {
    rows.innerHTML = "";
    const shown = jobsPageGone ? jobsPageGone.visible(lines) : lines;
    clr.style.display = JL && shown.some(JL.isFinished) ? "" : "none";
    shown.forEach(l => {
      const m = /^Job (\d+) \[([^\]]+)\] (.*)$/.exec(l); if (!m) return;
      const id = +m[1], running = /^running/.test(m[2]);
      const r = h("div", "r jobrow", `<span class="dot ${running ? "" : "off"}"></span><div class="main"><div class="t mono small">${esc(m[3])}</div><div class="s">Job ${id} · ${esc(m[2])}</div></div>`);
      const a = h("div", "acts");
      const lg = h("button", "btn ghost xs", "Log"); lg.onclick = async () => { box.style.display = ""; box.textContent = await API().JobLog(id); };
      a.append(lg);
      if (running) { const st = h("button", "btn line xs", "Stop"); st.onclick = async () => { box.style.display = ""; box.textContent = await API().JobStop(id); refreshJobCount(); draw(); }; a.append(st); }
      if (JL) {
        const x = h("button", "jobx", icon("x", "i sm")); x.type = "button"; x.title = running ? "Stop and remove" : "Remove"; x.setAttribute("aria-label", "Remove task");
        x.onclick = async ev => {
          ev.stopPropagation();
          const res = await JL.removeJob(API(), jobsPageGone, id, paint);
          if (res && !res.removed && res.error && !/^No job \d+/.test(res.error)) { box.style.display = ""; box.textContent = res.error; }
          refreshJobCount(); draw();
        };
        a.append(x);
      }
      r.append(a); rows.append(r);
    });
    if (!shown.length) { rows.append(h("div", "empty", ("<b>No background jobs</b>When " + BrandName.NAME + " starts a server or watcher, it shows up here."))); }
  };
  const draw = async () => {
    const t = String(await API().Jobs() || "");
    lines = t.split("\n").map(x => x.trim()).filter(x => /^Job \d+ \[/.test(x));
    paint();
    if (!lines.length && t.trim() && !/no (background )?jobs/i.test(t)) { box.style.display = ""; box.textContent = t; }
  };
  clr.onclick = async () => { if (!JL) return; await JL.clearFinished(API(), jobsPageGone, lines, paint); refreshJobCount(); draw(); };
  rf.onclick = draw; draw();
}

// ---------- schedule ----------
function scheduleView(el) {
  const { col } = page(el, "Schedule", "Scheduled jobs", `They run even when ${BrandName.NAME} is closed, through ${S.info.os === "windows" ? "Task Scheduler" : "cron"}. To add one, ask in chat, e.g. “every day at 7 back up my notes folder”.`);
  const body = h("div"); col.append(body);
  const draw = async () => {
    body.innerHTML = "";
    const list = await API().Schedules() || [];
    const rows = h("div", "rows"); const box = h("div", "logbox"); box.style.display = "none"; box.style.marginTop = "14px";
    list.forEach((j, i) => {
      const r = h("div", "r", `<span class="n">${pad(i + 1)}</span><div class="main"><div class="t">${esc(j.name)} <span class="pill">${esc(j.when)}</span></div><div class="s mono">${esc(j.command || "argus: " + j.prompt)}</div></div>`);
      const b = h("div", "acts");
      const lg = h("button", "btn ghost xs", "Log"); lg.onclick = async () => { box.style.display = ""; box.textContent = await API().ScheduleLog(j.name); };
      const rm = h("button", "btn ghost xs", "Remove"); rm.onclick = async () => { await API().RemoveSchedule(j.name); draw(); };
      b.append(lg, rm); r.append(b); rows.append(r);
    });
    if (!list.length) rows.append(h("div", "empty", "<b>Nothing scheduled yet</b>Ask in chat to schedule a job."));
    body.append(rows, box);
  };
  draw();
}

// perf (Dec 2026): boot as soon as the document is parsed (every script has run by then) instead of
// on "load", which also waits for every image and font and came about 120 ms later.
// A promise nobody caught (a backend call with no catch) used to vanish: the button stayed stuck and nothing said
// why. Each one is logged, and the user sees it once (the same message again within 30 s is only logged).
let lastRejection = { msg: "", at: 0 };
addEventListener("unhandledrejection", ev => {
  const r = ev.reason, msg = String((r && r.message) || r || "unknown error").replace(/\s+/g, " ").slice(0, 160);
  console.error("Unhandled rejection:", r);
  const now = Date.now();
  if (msg === lastRejection.msg && now - lastRejection.at < 30000) return;
  lastRejection = { msg, at: now };
  if (typeof toastLine === "function") toastLine("Something went wrong: " + msg);
});

// boot() failing after State() left a half-built window with no word of what happened.
function bootFailed(e) {
  console.error("Startup failed:", e);
  const bar = document.createElement("div");
  bar.setAttribute("role", "alert");
  bar.style.cssText = "position:fixed;left:16px;right:16px;bottom:16px;z-index:99999;padding:12px 16px;border-radius:10px;background:#3a1212;color:#fff;font:14px/1.4 system-ui,sans-serif";
  bar.textContent = BrandName.NAME + " couldn't finish starting: " + String((e && e.message) || e || "unknown error").slice(0, 200) + ". Restart it to try again.";
  document.body.append(bar);
}

function startBoot() {
  startupMark("boot_start");
  if (window.go && window.runtime) boot().catch(bootFailed);
  else document.body.innerHTML = ('<p style="padding:40px;font-family:monospace">' + BrandName.NAME + ' UI needs the desktop app.</p>');
}
if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", startBoot, { once: true }); else startBoot();
window.addEventListener("load", () => startupMark("load_event"));
