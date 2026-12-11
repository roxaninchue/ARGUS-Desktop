// Notifications in the shell (OS shell plan step 6, docs/design/OS-SHELL-PLAN.md). Desktop mode only.
// Every notification Argus sends (notify_app.go emits "notified") also slides in at the top right of the desktop, so
// it is seen even where the system has no notification daemon (Argus as the whole session). A bell on the rail
// counts the ones not seen yet and opens the history panel (NotifyHistory), newest first, with Clear.
// Clicking a toast or a row does what clicking the system notification does: the chat it came from, a bot's thread,
// or a suggestion's prompt in the composer. Event-driven: nothing polls; history is read when the panel opens.
const ArgusNotes = (() => {
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  const on = () => !!(window.ArgusOS && ArgusOS.isOn());
  const svg = (n, c) => (window.Lucide && Lucide.svg ? Lucide.svg(Lucide.has(n) ? n : "bell", c || "i sm") : "");
  const E = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const KIND = { task: "circle-check", job: "clock", suggest: "sparkles", tool: "wrench", test: "bell", approval: "shield-alert", error: "circle-alert", media: "download" };
  const SHOW = 3;            // toasts on screen at once
  const LIFE = 6000;         // ms a toast stays (critical ones stay until closed)
  let user = "default"; // the signed-in user (UsersState), read at boot: each user has their own "seen" mark
  const seenKey = () => "argus.os.notes.seen." + user;

  let host = null, panel = null, list = [], loaded = false, unseen = 0;
  const moved = () => window.dispatchEvent(new Event("argus-wm-move")); // the native browser page hides under these (browser.js)
  const t = e => { const d = new Date(e.at || Date.now()); return isNaN(d) ? Date.now() : d.getTime(); };
  const seen = () => { try { return +localStorage.getItem(seenKey()) || 0; } catch (e) { return 0; } };
  function when(e) {
    const ms = Date.now() - t(e), m = Math.round(ms / 60000);
    if (m < 1) return "now";
    if (m < 60) return m + "m";
    const d = new Date(t(e)), today = new Date();
    if (d.toDateString() === today.toDateString()) return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" });
    return d.toLocaleDateString([], { month: "short", day: "numeric" });
  }

  // What clicking it does: the same as clicking the system notification (notify_app.go notificationClicked).
  function act(e) {
    const W = window.ArgusWM; if (W) { if (!W.isOpen("main")) W.open("main"); else W.focus("main"); }
    const chat = e.chat || "";
    if (e.kind === "suggest" && e.prompt) {
      if (window.Shell && Shell.go) Shell.go("chat"); else show("work");
      setTimeout(() => { const i = document.getElementById("input"); if (i) { i.value = e.prompt; i.focus(); i.dispatchEvent(new Event("input", { bubbles: true })); } }, 0);
    } else if (chat.startsWith("bot:")) show("bots", chat.slice(4));
    else if (chat && typeof openChat === "function") openChat(chat);
    else if (window.Shell && Shell.go) Shell.go("chat");
  }

  // ---------- toasts ----------
  function stack() {
    if (!host) { host = document.createElement("div"); host.id = "osToasts"; host.setAttribute("aria-live", "polite"); document.body.append(host); }
    return host;
  }
  function toast(e) {
    const el = document.createElement("div");
    el.className = "ostoast" + (e.urgency === "critical" || e.kind === "approval" ? " crit" : ""); el.setAttribute("role", "status");
    el.innerHTML = `<span class="ot-ic">${svg(KIND[e.kind] || "bell")}</span><div class="ot-main"><div class="ot-t">${E(e.title || "Argus")}</div>${e.body ? `<div class="ot-b">${E(e.body)}</div>` : ""}</div><button type="button" class="ot-x" title="Dismiss" aria-label="Dismiss">${svg("x")}</button>`;
    const h = stack(); h.prepend(el);
    [...h.children].slice(SHOW).forEach(drop);
    requestAnimationFrame(() => el.classList.add("in"));
    let timer = 0;
    const arm = () => { if (e.urgency !== "critical") timer = setTimeout(() => drop(el), LIFE); };
    el.addEventListener("pointerenter", () => clearTimeout(timer));
    el.addEventListener("pointerleave", arm);
    el.querySelector(".ot-x").onclick = ev => { ev.stopPropagation(); clearTimeout(timer); drop(el); };
    el.onclick = () => { clearTimeout(timer); drop(el); act(e); };
    arm(); moved();
  }
  function drop(el) {
    if (!el || el.dataset.out) return;
    el.dataset.out = "1"; el.classList.remove("in");
    setTimeout(() => { el.remove(); moved(); }, 220);
  }

  // ---------- the bell and the panel ----------
  function bell() { return document.querySelector("#osRail .or-bell"); }
  function paintBell() {
    const b = bell(); if (!b) return;
    b.classList.toggle("has", unseen > 0);
    b.dataset.n = unseen > 9 ? "9+" : String(unseen || "");
    b.title = unseen ? `Notifications: ${unseen} new` : "Notifications";
  }
  function addBell() {
    const rail = document.getElementById("osRail"); if (!rail || bell()) return;
    const b = document.createElement("button");
    b.type = "button"; b.className = "or-bell"; b.setAttribute("aria-label", "Notifications"); b.innerHTML = svg("bell");
    b.onclick = e => { e.stopPropagation(); toggle(); };
    rail.insertBefore(b, rail.querySelector(".or-badge"));
    paintBell();
  }

  function draw() {
    if (!panel) return;
    const body = panel.querySelector(".on-list");
    if (!list.length) { body.innerHTML = `<div class="on-empty">${svg("bell", "i")}<b>No notifications</b><span>Finished tasks, jobs and suggestions show up here.</span></div>`; return; }
    const today = new Date().toDateString();
    let last = "";
    body.innerHTML = list.map((e, i) => {
      const g = new Date(t(e)).toDateString() === today ? "Today" : "Earlier";
      const head = g !== last ? `<div class="on-h">${g}</div>` : ""; last = g;
      return head + `<button type="button" class="on-r${e.error ? " err" : ""}" data-i="${i}"><span class="ot-ic">${svg(KIND[e.kind] || "bell")}</span><span class="ot-main"><span class="ot-t">${E(e.title || "Argus")}</span>${e.body ? `<span class="ot-b">${E(e.body)}</span>` : ""}</span><span class="on-w">${E(when(e))}</span></button>`;
    }).join("");
  }
  function build() {
    if (panel) return;
    panel = document.createElement("aside");
    panel.id = "osNotes"; panel.hidden = true; panel.setAttribute("role", "dialog"); panel.setAttribute("aria-label", "Notifications");
    panel.innerHTML = `<header class="on-bar"><b>Notifications</b><span class="grow"></span><button type="button" class="on-clear">Clear</button><button type="button" class="on-x" title="Close" aria-label="Close">${svg("x")}</button></header><div class="on-list"></div>`;
    document.body.append(panel);
    panel.querySelector(".on-x").onclick = close;
    panel.querySelector(".on-clear").onclick = async () => { list = []; draw(); if (API().ClearNotifyHistory) await API().ClearNotifyHistory(); };
    panel.querySelector(".on-list").addEventListener("click", ev => { const r = ev.target.closest("[data-i]"); if (r) { const e = list[+r.dataset.i]; close(); if (e) act(e); } });
    document.addEventListener("pointerdown", ev => { if (!panel.hidden && !panel.contains(ev.target) && !(bell() && bell().contains(ev.target))) close(); }, true);
    window.addEventListener("keydown", ev => { if (ev.key === "Escape" && !panel.hidden) close(); });
  }
  async function open() {
    if (!on()) { if (typeof show === "function") show("settings", "notifications"); return; }
    build(); panel.hidden = false; requestAnimationFrame(() => panel.classList.add("in"));
    if (host) [...host.children].forEach(drop); // the panel lists them; the toasts would sit on top of it
    unseen = 0; try { localStorage.setItem(seenKey(), String(Date.now())); } catch (e) {}
    paintBell(); moved();
    if (!loaded) {
      draw();
      let h = [];
      try { h = (API().NotifyHistory ? await API().NotifyHistory() : []) || []; } catch (e) {}
      const ids = new Set(list.map(e => e.id));
      list = list.concat(h.filter(e => !ids.has(e.id))).sort((a, b) => t(b) - t(a)).slice(0, 100);
      loaded = true;
    }
    draw();
  }
  function close() { if (!panel || panel.hidden) return; panel.classList.remove("in"); panel.hidden = true; moved(); }
  const toggle = () => (panel && !panel.hidden ? close() : open());

  // ---------- events ----------
  function notified(e) {
    if (!e || !on()) return;
    if (list.some(x => x.id && x.id === e.id)) return;
    list.unshift(e); if (list.length > 100) list.length = 100;
    if (panel && !panel.hidden) { draw(); try { localStorage.setItem(seenKey(), String(Date.now())); } catch (x) {} }
    else { unseen++; paintBell(); }
    toast(e);
  }
  if (window.runtime && runtime.EventsOn) runtime.EventsOn("notified", notified);

  // The rail is drawn by os.js once Desktop mode starts; add the bell then, and count what arrived since last seen.
  async function boot() {
    for (let i = 0; i < 100 && !document.getElementById("osRail"); i++) await new Promise(r => setTimeout(r, 50));
    if (!on()) return;
    try { const u = API().UsersState ? await API().UsersState() : null; user = (u && u.current) || "default"; } catch (e) {}
    addBell();
    try {
      const h = (API().NotifyHistory ? await API().NotifyHistory() : []) || [], s = seen();
      unseen += h.filter(e => t(e) > s && !list.some(x => x.id === e.id)).length; paintBell();
    } catch (e) {}
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot); else boot();

  return { open, close, toggle, notified, get unseen() { return unseen; } };
})();
window.ArgusNotes = ArgusNotes;
