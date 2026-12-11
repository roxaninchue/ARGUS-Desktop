// Desktop widgets (OS shell plan step 6, docs/design/OS-SHELL-PLAN.md section 7). Desktop mode only.
// Three glass cards under the clock in the desktop centre (wm.js #osCentre): Agents (background agents that are
// running, queued or waiting on you, else the last ones that finished), Due today (scheduled jobs that run today and
// flashcards due) and Now playing (Argus Music, with play/pause and skip).
// Cheap by design: agents and music follow events ("agent", "agent_removed", "argusmedia:player"); schedules and decks
// are read when the desktop shows and at most every 5 minutes after; nothing is drawn while a window covers the centre.
const ArgusWidgets = (() => {
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  const svg = (n, c) => (window.Lucide && Lucide.svg ? (Lucide.has(n) ? Lucide.svg(n, c || "i sm") : "") : "");
  const E = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const ACTIVE = { running: 1, queued: 2, waiting: 0 }; // waiting on you first
  const STALE = 5 * 60 * 1000;

  let root = null, centre = null, agents = new Map(), sched = [], decks = [], readAt = 0, reading = null, dirty = { a: 1, d: 1, m: 1 };
  const visible = () => !!(centre && !centre.classList.contains("covered") && !document.hidden && window.ArgusOS && ArgusOS.isOn());

  // ---------- due today ----------
  const DAYS = ["sun", "mon", "tue", "wed", "thu", "fri", "sat"];
  const hm = s => { const m = /^(\d{1,2})(?::(\d{2}))?$/.exec(s || ""); return m && +m[1] < 24 && +(m[2] || 0) < 60 ? [+m[1], +(m[2] || 0)] : null; };
  // When a job runs today, as minutes after midnight, or -1. Reads the forms sched.go accepts: daily HH:MM,
  // weekly DAY HH:MM, once YYYY-MM-DD HH:MM. Hourly, every N, boot and raw cron lines are not "due" things.
  function today(when, now) {
    const f = String(when || "").toLowerCase().trim().split(/\s+/);
    let t = null;
    if (f.length === 2 && f[0] === "daily") t = hm(f[1]);
    else if (f.length === 3 && f[0] === "weekly" && DAYS.indexOf(f[1].slice(0, 3)) === now.getDay()) t = hm(f[2]);
    else if (f.length === 3 && f[0] === "once") {
      const d = now.getFullYear() + "-" + String(now.getMonth() + 1).padStart(2, "0") + "-" + String(now.getDate()).padStart(2, "0");
      if (f[1] === d) t = hm(f[2]);
    }
    return t ? t[0] * 60 + t[1] : -1;
  }
  function dueRows(now) {
    const mins = now.getHours() * 60 + now.getMinutes();
    const rows = sched.map(j => ({ j, at: today(j.when, now) })).filter(r => r.at >= 0).sort((a, b) => a.at - b.at)
      .map(r => ({ name: r.j.name, at: r.at, past: r.at < mins, what: r.j.prompt ? "Argus task" : "Job" }));
    const cards = decks.reduce((n, d) => n + (d.due || 0), 0);
    return { rows, cards, deck: (decks.find(d => d.due) || {}).name || "" };
  }
  const clock = m => new Date(2000, 0, 1, Math.floor(m / 60), m % 60).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });

  async function read(force) {
    if (reading) return reading;
    if (!force && Date.now() - readAt < STALE) return Promise.resolve();
    reading = (async () => {
      const A = API();
      const [s, d] = await Promise.all([A.Schedules ? A.Schedules().catch(() => []) : [], A.FlashDecks ? A.FlashDecks().catch(() => []) : []]);
      sched = s || []; decks = d || []; readAt = Date.now(); dirty.d = 1;
    })().finally(() => { reading = null; });
    return reading;
  }

  // ---------- drawing ----------
  function card(cls, icon, title) {
    const c = document.createElement("section");
    c.className = "ow " + cls;
    c.innerHTML = `<header class="ow-h">${svg(icon)}<b>${title}</b></header><div class="ow-b"></div>`;
    return c;
  }
  function build() {
    centre = document.getElementById("osCentre");
    if (!centre || root) return !!root;
    root = document.createElement("div"); root.className = "oc-widgets";
    root.append(card("ow-agents", "bot", "Agents"), card("ow-due", "calendar", "Due today"), card("ow-music", "music", "Now playing"));
    centre.append(root);
    root.addEventListener("click", click);
    // The centre is covered by a maximised window, or not: draw what changed while it was covered.
    new MutationObserver(() => { if (visible()) refresh(); }).observe(centre, { attributes: true, attributeFilter: ["class"] });
    return true;
  }
  function drawAgents() {
    const b = root.querySelector(".ow-agents .ow-b"), all = [...agents.values()];
    const live = all.filter(a => a.status in ACTIVE).sort((x, y) => ACTIVE[x.status] - ACTIVE[y.status] || (x.started || 0) - (y.started || 0));
    const list = live.length ? live : all.filter(a => a.ended && Date.now() - a.ended < 86400000).sort((x, y) => y.ended - x.ended).slice(0, 2);
    root.querySelector(".ow-agents").classList.toggle("live", live.length > 0);
    if (!list.length) { b.innerHTML = `<div class="ow-empty">No agents running</div>`; return; }
    const word = { running: "Running", queued: "Queued", waiting: "Needs you", done: "Done", failed: "Failed" };
    b.innerHTML = list.slice(0, 3).map(a => `<button type="button" class="ow-r ow-st-${E(a.status)}" data-chat="${E(a.conv)}"><i></i><span class="ow-t">${E(a.task || a.handle)}</span><span class="ow-m">${E(word[a.status] || a.status)}</span></button>`).join("")
      + (list.length > 3 ? `<div class="ow-more">+${list.length - 3} more</div>` : "");
  }
  function drawDue() {
    const b = root.querySelector(".ow-due .ow-b"), { rows, cards, deck } = dueRows(new Date());
    let html = rows.slice(0, 4).map(r => `<button type="button" class="ow-r${r.past ? " past" : ""}" data-go="schedule"><span class="ow-k">${E(clock(r.at))}</span><span class="ow-t">${E(r.name)}</span><span class="ow-m">${r.past ? "Done" : E(r.what)}</span></button>`).join("");
    if (rows.length > 4) html += `<div class="ow-more">+${rows.length - 4} more</div>`;
    if (cards) html += `<button type="button" class="ow-r" data-go="learn" data-arg="${E(deck)}"><span class="ow-k">${svg("layers")}</span><span class="ow-t">${cards} flashcard${cards === 1 ? "" : "s"} due</span><span class="ow-m">Study</span></button>`;
    b.innerHTML = html || `<div class="ow-empty">Nothing due today</div>`;
  }
  function drawMusic() {
    const b = root.querySelector(".ow-music .ow-b"), M = window.ArgusMusic, t = M && M.cur && M.cur();
    root.querySelector(".ow-music").classList.toggle("live", !!(t && M.playing()));
    if (!t) { b.innerHTML = `<div class="ow-empty">Nothing playing</div><button type="button" class="ow-btn" data-go="music">Open Music</button>`; return; }
    const s = M.state ? M.state() : {}, pct = s.dur_ms ? Math.min(100, s.pos_ms / s.dur_ms * 100) : 0;
    b.innerHTML = `<button type="button" class="ow-np" data-go="music">${M.cover ? M.cover(t, "sm") : ""}<span class="ow-npm"><span class="ow-t">${E(t.t)}</span><span class="ow-m">${E(t.a || "")}</span></span></button>
      <div class="ow-bar"><i style="width:${pct.toFixed(1)}%"></i></div>
      <div class="ow-ctl"><button type="button" data-m="prev" aria-label="Previous">${M.mi("prev")}</button><button type="button" data-m="toggle" class="ow-play" aria-label="${M.playing() ? "Pause" : "Play"}">${M.mi(M.playing() ? "pause" : "play")}</button><button type="button" data-m="next" aria-label="Next">${M.mi("next")}</button></div>`;
  }
  function refresh() {
    if (!visible() || !build()) return;
    if (dirty.a) { dirty.a = 0; drawAgents(); }
    if (dirty.m) { dirty.m = 0; drawMusic(); }
    read().then(() => { if (dirty.d && visible()) { dirty.d = 0; drawDue(); } }); // stale schedules first, then draw
  }
  // Something changed: draw it now if the desktop shows, else when it next does.
  const mark = k => { dirty[k] = 1; if (visible()) refresh(); };

  function click(e) {
    const m = e.target.closest("[data-m]"), M = window.ArgusMusic;
    if (m && M) { M[m.dataset.m] && M[m.dataset.m](); setTimeout(() => mark("m"), 60); return; }
    const r = e.target.closest("[data-chat],[data-go]"); if (!r) return;
    if (r.dataset.chat && typeof openChat === "function") { if (window.ArgusWM) { if (!ArgusWM.isOpen("main")) ArgusWM.open("main"); else ArgusWM.focus("main"); } openChat(r.dataset.chat); }
    else if (r.dataset.go && typeof show === "function") show(r.dataset.go, r.dataset.arg || undefined);
  }

  // ---------- feeds ----------
  const onEv = (ev, fn) => window.runtime && runtime.EventsOn && runtime.EventsOn(ev, fn);
  onEv("agent", v => { if (v && v.handle) { agents.set(v.handle, v); mark("a"); } });
  onEv("agent_removed", h => { const k = h && h.handle ? h.handle : h; if (agents.delete(k)) mark("a"); });
  window.addEventListener("argusmedia:player", () => mark("m"));
  document.addEventListener("visibilitychange", () => { if (visible()) refresh(); });
  // The clock ticks a minute: what's "past" today moves, and stale schedules get read again.
  setInterval(() => { if (visible()) { dirty.d = 1; refresh(); } }, 60000);
  // The progress bar moves while a song plays (once a second, only while it shows).
  setInterval(() => { const M = window.ArgusMusic; if (M && M.playing && M.playing() && visible() && root) { const s = M.state(), i = root.querySelector(".ow-bar i"); if (i && s.dur_ms) i.style.width = Math.min(100, s.pos_ms / s.dur_ms * 100).toFixed(1) + "%"; } }, 1000);

  async function boot() {
    for (let i = 0; i < 100 && !document.getElementById("osCentre"); i++) await new Promise(r => setTimeout(r, 50));
    if (!window.ArgusOS || !ArgusOS.isOn() || !build()) return;
    try { ((API().Agents ? await API().Agents("") : []) || []).forEach(v => agents.set(v.handle, v)); } catch (e) {}
    dirty = { a: 1, d: 1, m: 1 };
    // Read schedules and decks only if the desktop shows; covered (the chat maximised, the usual start), the first
    // refresh() after it is uncovered reads them, so a 5-minute-old copy from boot is never what it draws.
    if (visible()) await read(true);
    refresh();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot); else boot();

  return { refresh: () => { dirty = { a: 1, d: 1, m: 1 }; return read(true).then(refresh); }, today, dueRows: () => dueRows(new Date()) };
})();
window.ArgusWidgets = ArgusWidgets;
