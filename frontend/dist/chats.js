// 0.28.0 multiple chats in Chat mode, ported from Argus Mobile (ui/team/ChatDrawer.kt, ChatDrawerModel.kt, after
// A-team talks.js). The list lives in the left rail's Chats tab (on its side, mobile's rail holds the chat history in
// Chat too): search, Today / Yesterday / Previous 7 days / Older, your chats with Argus, your project chats (marked
// with the project) and the chats from before one mind. Each row's ⋯ (or a right-click): Rename, Copy, Delete with a
// 5 s Undo. ✎ New chat starts a fresh one and stays put while the newest is still empty. An older chat opens
// read-only and what you send goes to the newest. A dot marks a chat with a reply you haven't seen. The chats are
// windows of the one conversation (mainchats.go), so nothing in Argus's memory is split.
const Chats = (() => {
  const A = () => (window.go && window.go.main && window.go.main.App) || {};
  const ic = (n, c = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(n, c) : "");
  let st = { sections: [], empty: "", cur: 0, live: 0, read_only: false, unseen: false, deleted: -1 };
  let query = "";
  let renaming = null; // the key of the row being renamed
  let menuKey = null;
  let undoT = 0;
  let seq = 0;
  const mounts = new Set(); // list elements on screen (the rail's Chats tab)

  const keyOf = e => e.kind === "main" ? "m" + e.g : e.kind[0] + ":" + e.conv;

  async function refresh() {
    if (typeof A().MainChats !== "function") return st;
    const my = ++seq;
    const v = await A().MainChats(query);
    if (my !== seq || !v) return st;
    st = v;
    paintAll();
    return st;
  }

  function apply(v) {
    if (!v) return;
    st = v; paintAll();
  }

  function paintAll() {
    mounts.forEach(el => { if (!el.isConnected) mounts.delete(el); else paint(el); });
    banner();
    if (window.Rails && Rails.chatsDot) Rails.chatsDot(!!st.unseen);
  }

  // The rail's Chats tab: search on top, the sections, New chat at the bottom.
  function mount(el) {
    el.innerHTML = `<div class="mc-search"><span class="mc-sic">${ic("search", "i xs")}</span><input class="mc-q" type="search" placeholder="Search chats" aria-label="Search chats" spellcheck="false"></div>
      <div class="mc-list" role="list"></div>`;
    const q = el.querySelector(".mc-q");
    q.value = query;
    let t = 0;
    q.addEventListener("input", () => { clearTimeout(t); t = setTimeout(() => { query = q.value; refresh(); }, 140); });
    q.addEventListener("keydown", e => { if (e.key === "Escape" && q.value) { q.value = ""; query = ""; refresh(); e.stopPropagation(); } });
    mounts.add(el);
    paint(el);
    refresh();
  }

  function rowSub(e) {
    if (e.snippet) return e.snippet;
    if (e.kind === "project") return e.project;
    if (e.kind === "archived") return "Before one mind";
    return "";
  }

  function paint(el) {
    const list = el.querySelector(".mc-list");
    if (!list) return;
    if (st.empty || !(st.sections || []).length) {
      list.innerHTML = `<div class="mc-empty">${esc(st.empty || "No chats yet. Say something to start one.")}</div>`;
      return;
    }
    list.innerHTML = st.sections.map(s => `<div class="mc-sec" role="heading" aria-level="3">${esc(s.name)}</div>` + s.entries.map(e => {
      const k = keyOf(e), sub = rowSub(e);
      const dot = e.live ? `<span class="mc-dot live" title="Replying"></span>` : e.unseen ? `<span class="mc-dot" title="New reply"></span>` : "";
      if (renaming === k) {
        return `<div class="mc-row on edit" data-k="${esc(k)}"><input class="mc-ren" maxlength="80" value="${esc(e.title)}" aria-label="Chat name"></div>`;
      }
      const spoken = [e.title, e.project ? "in " + e.project : "", e.snippet || "", e.live ? "replying" : e.unseen ? "new reply" : "", e.current ? "open" : ""].filter(Boolean).join(", ");
      return `<div class="mc-row${e.current ? " on" : ""}${menuKey === k ? " mcm" : ""}" role="listitem" data-k="${esc(k)}">
        <button type="button" class="mc-open" aria-label="${esc(spoken)}" title="${esc(e.title)}">
          <span class="mc-t">${esc(e.title)}</span>${sub ? `<span class="mc-s">${e.kind === "project" && !e.snippet ? ic("folder", "i xs") : ""}${esc(sub)}</span>` : ""}
        </button>${dot}
        <button type="button" class="mc-more" title="More" aria-label="More for ${esc(e.title)}" aria-haspopup="menu">${ic("ellipsis", "i sm")}</button>
      </div>`;
    }).join("")).join("");
    const byKey = {};
    st.sections.forEach(s => s.entries.forEach(e => { byKey[keyOf(e)] = e; }));
    list.querySelectorAll(".mc-row").forEach(r => {
      const e = byKey[r.dataset.k];
      if (!e) return;
      const ren = r.querySelector(".mc-ren");
      if (ren) {
        setTimeout(() => { ren.focus(); ren.select(); }, 0);
        let done = false;
        const save = async ok => {
          if (done) return; done = true;
          renaming = null;
          if (ok) await rename(e, ren.value); else paintAll();
        };
        ren.addEventListener("keydown", ev => { if (ev.key === "Enter") save(true); if (ev.key === "Escape") { ev.stopPropagation(); save(false); } });
        ren.addEventListener("blur", () => save(true));
        return;
      }
      r.querySelector(".mc-open").onclick = () => open(e);
      r.querySelector(".mc-more").onclick = ev => { ev.stopPropagation(); openMenu(e, r); };
      r.addEventListener("contextmenu", ev => { ev.preventDefault(); openMenu(e, r); });
    });
  }

  // ---------- actions ----------
  async function open(e) {
    closeMenu();
    if (e.kind === "main") {
      if (window.OneChat) await OneChat.openChatG(e.g);
    } else if (e.kind === "project") {
      if (typeof leaveTurn === "function") leaveTurn();
      const pr = await A().OpenProject(e.project_id);
      if (pr && pr.folder) { S.prefs.folder = pr.folder; setFolder(pr.folder); }
      S.project = pr && pr.id ? pr : { id: e.project_id, name: e.project };
      await openChat(e.conv);
    } else {
      show("archive", e.conv);
    }
    refresh();
  }

  async function newChat() {
    if (window.S && S.project && window.OneChat) await OneChat.toMain();
    const v = await A().NewMainChat();
    if (v && v.busy) { note(v.note || "Argus is still answering."); apply(v); return; }
    apply(v);
    if (window.OneChat) await OneChat.openMain();
    if (window.Bubbles && Bubbles.clearQuote) Bubbles.clearQuote();
    const i = document.getElementById("input"); if (i) i.focus();
  }

  async function rename(e, title) {
    if (e.kind === "main") apply(await A().RenameMainChat(e.g, title));
    else { await A().RenameConversation(e.conv, title); refresh(); }
  }

  async function copy(e) {
    let t = "";
    if (e.kind === "main") t = await A().CopyMainChat(e.g);
    else {
      const c = await A().ReadArchived(e.conv) || {};
      t = (c.messages || []).filter(m => (m.role === "user" || m.role === "assistant") && (m.content || "").trim())
        .map(m => (m.role === "user" ? "You" : BrandName.NAME) + ": " + m.content.trim()).join("\n\n");
    }
    try { await navigator.clipboard.writeText(t); note("Chat copied"); } catch (er) { note("Couldn’t copy this chat"); }
  }

  async function del(e) {
    if (e.kind === "main") {
      const wasOpen = e.current;
      const v = await A().DeleteMainChat(e.g);
      if (v && v.busy) { note(v.note); apply(v); return; }
      apply(v);
      if (wasOpen || v.cur !== st.cur || (window.OneChat && OneChat.state && OneChat.state.chat === e.g)) if (window.OneChat && view === "work" && !(S && S.project)) await OneChat.openMain();
      undo(e);
    } else {
      if (!confirm(`Delete “${e.title}”? Its messages go; ${BrandName.NAME} still remembers what it learned.`)) return;
      await A().DeleteConversation(e.conv);
      if (typeof convId !== "undefined" && convId === e.conv) { convId = ""; if (window.OneChat) await OneChat.toMain(); }
      note("Chat deleted");
      refresh();
    }
  }

  // The Undo toast (5 s, talks.js UNDO_MS).
  function undo(e) {
    let t = document.querySelector(".mc-undo");
    if (!t) { t = h("div", "mc-undo"); document.body.append(t); }
    t.innerHTML = `<span>Chat deleted</span><button type="button" class="mc-ubtn">Undo</button>`;
    t.classList.add("show");
    clearTimeout(undoT);
    undoT = setTimeout(() => t.classList.remove("show"), 5000);
    t.querySelector(".mc-ubtn").onclick = async () => {
      clearTimeout(undoT); t.classList.remove("show");
      const v = await A().RestoreMainChat();
      apply(v);
      if (window.OneChat && view === "work" && !(S && S.project)) await OneChat.openMain();
      note((v && v.note) || "Chat restored");
    };
  }

  function note(t) {
    if (typeof toastLine === "function" && typeof view !== "undefined" && view === "work") { toastLine(t); return; }
    let el = document.querySelector(".mc-undo");
    if (!el) { el = h("div", "mc-undo"); document.body.append(el); }
    el.innerHTML = `<span>${esc(t)}</span>`;
    el.classList.add("show");
    clearTimeout(undoT); undoT = setTimeout(() => el.classList.remove("show"), 3000);
  }

  // ---------- the row menu ----------
  function closeMenu() {
    document.querySelectorAll(".mc-menu").forEach(m => m.remove());
    if (menuKey !== null) { menuKey = null; mounts.forEach(el => el.querySelectorAll(".mc-row.mcm").forEach(r => r.classList.remove("mcm"))); }
  }
  function openMenu(e, row) {
    closeMenu();
    menuKey = keyOf(e); row.classList.add("mcm");
    const items = [];
    if (e.kind !== "archived") items.push(["pencil", "Rename", () => { renaming = keyOf(e); paintAll(); }]);
    items.push(["copy", "Copy", () => copy(e)]);
    items.push(["trash-2", "Delete", () => del(e), "danger"]);
    const m = h("div", "mc-menu");
    m.setAttribute("role", "menu");
    m.innerHTML = items.map(([i, t, , c], n) => `<button type="button" role="menuitem" class="mc-mi${c ? " " + c : ""}" data-n="${n}">${ic(i, "i sm")}<span>${t}</span></button>`).join("");
    document.body.append(m);
    const r = row.getBoundingClientRect();
    const mh = m.offsetHeight || (items.length * 34 + 10);
    const mw = m.offsetWidth || 168;
    m.style.left = Math.max(8, Math.min(r.right - 8, window.innerWidth - mw - 8)) + "px";
    const top = r.bottom + mh > window.innerHeight - 8 ? r.top - mh : r.bottom - 6;
    m.style.top = Math.max(8, Math.min(top, window.innerHeight - mh - 8)) + "px";
    m.querySelectorAll(".mc-mi").forEach(b => b.onclick = ev => { ev.stopPropagation(); const it = items[+b.dataset.n]; closeMenu(); it[2](); });
    setTimeout(() => m.querySelector(".mc-mi") && m.querySelector(".mc-mi").focus(), 0);
  }
  document.addEventListener("click", ev => { if (!ev.target.closest(".mc-menu")) closeMenu(); });
  document.addEventListener("keydown", ev => { if (ev.key === "Escape" && document.querySelector(".mc-menu")) closeMenu(); });

  // ---------- the read-only line over the composer ----------
  function banner() {
    const pn = typeof pane !== "undefined" ? pane : null;
    if (!pn) return;
    let b = pn.querySelector(".mc-ro");
    const on0 = typeof view !== "undefined" && view === "work" && !(window.S && S.project) && typeof convId !== "undefined" && convId === "main" && window.OneChat && OneChat.state && OneChat.state.readOnly;
    const on = !!on0;
    pn.classList.toggle("mc-readonly", on);
    if (!on) { if (b) b.remove(); return; }
    if (!b) {
      b = h("div", "mc-ro", `${ic("history", "i xs")}<span>An earlier chat. What you send goes to your newest chat.</span><button type="button" class="mc-robtn">Go to newest</button>`);
      const comp = pn.querySelector("#composer .cwrap") || pn.querySelector("#composer");
      if (comp) comp.prepend(b);
      b.querySelector(".mc-robtn").onclick = () => OneChat.openChatG(st.live);
    }
  }

  // An older chat is read-only: a message from it goes to the newest chat, which opens first.
  const needsMove = () => !!(window.OneChat && OneChat.state && OneChat.state.readOnly) && typeof convId !== "undefined" && convId === "main" && !(window.S && S.project);
  async function beforeSend() {
    if (!needsMove()) return;
    await OneChat.openChatG(st.live);
    note("Sent in your newest chat");
  }

  function listen() {
    if (!(window.runtime && runtime.EventsOn)) return;
    runtime.EventsOn("mainchats", () => { if (mounts.size || document.querySelector(".mc-ro")) refresh(); else A().MainChats && A().MainChats("").then(v => { if (v) { st = v; if (window.Rails && Rails.chatsDot) Rails.chatsDot(!!v.unseen); } }); });
    runtime.EventsOn("title", () => { if (mounts.size) refresh(); });
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", listen); else listen();

  return { mount, refresh, newChat, beforeSend, needsMove, banner, open, get state() { return st; } };
})();
window.Chats = Chats;
