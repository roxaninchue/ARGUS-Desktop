// Live Git File Changes & Diff Review (changes.js).
// 1. In Chat: adds an integrated "N files changed +X -Y [Review]" strip inside .inbox;
//    clicking Review opens a side-by-side frosted-glass Diff Review pane right beside Chat.
// 2. Shared diff card renderer (Changes.renderDiffList / Changes.renderCard) reused by the
//    inbuilt File Manager's "Changes" view and right-hand Inspector Diff toggle.
const Changes = (() => {
  const api = () => (window.go && window.go.main && window.go.main.App) || {};
  const hasApi = () => typeof api().FMChanges === "function";
  const esc = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  const CHG_IC = {
    "file-diff": '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M9 10h6M12 7v6M9 17h6"/>',
    "refresh-cw": '<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>',
    "chevrons-up-down": '<path d="m7 15 5 5 5-5"/><path d="m7 9 5-5 5 5"/>',
  };
  const ic = (name, cls = "i sm") => {
    if (CHG_IC[name]) return `<svg class="${cls} lc" viewBox="0 0 24 24" aria-hidden="true">${CHG_IC[name]}</svg>`;
    return window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "";
  };

  let latest = { is_repo: false, files: [], total_added: 0, total_removed: 0, branch: "", root: "" };
  let drawerOpen = false;
  let lastDir = "";
  let reqSeq = 0;

  const statusMeta = s => ({
    M: { cls: "st-m", label: "M", title: "Modified" },
    A: { cls: "st-a", label: "A", title: "Added" },
    "?": { cls: "st-u", label: "U", title: "New file" },
    D: { cls: "st-d", label: "D", title: "Deleted" },
    R: { cls: "st-r", label: "R", title: "Renamed" },
  }[s] || { cls: "st-m", label: s || "M", title: "Changed" });

  function splitRel(rel) {
    const p = String(rel || "").replace(/\\/g, "/");
    const i = p.lastIndexOf("/");
    return i < 0 ? { dir: "", name: p } : { dir: p.slice(0, i), name: p.slice(i + 1) };
  }

  // Render a single collapsible file diff card (used in both Chat Review drawer and Files tab).
  function renderCard(f, opts = {}) {
    const sp = splitRel(f.rel || f.path);
    const st = statusMeta(f.status);
    const card = document.createElement("div");
    card.className = "diff-card" + (opts.collapsed ? " collapsed" : "");
    const iconHtml = window.FileIcons ? FileIcons.svg(sp.name, false) : "";
    const statsHtml = (f.added || f.removed)
      ? `<span class="diff-stats">${f.added ? `<span class="da">+${f.added}</span>` : ""}${f.removed ? `<span class="dd">-${f.removed}</span>` : ""}</span>`
      : "";
    card.innerHTML = `
      <button type="button" class="diff-hd" aria-expanded="${!opts.collapsed}">
        ${iconHtml}
        <span class="diff-name" title="${esc(f.rel || f.path)}">${esc(sp.name)}</span>
        ${sp.dir ? `<span class="diff-dir" title="${esc(sp.dir)}">${esc(sp.dir)}</span>` : ""}
        <span class="grow"></span>
        <span class="diff-st ${st.cls}" title="${st.title}">${st.label}</span>
        ${statsHtml}
        <span class="diff-chev" aria-hidden="true">${ic("chevron-down")}</span>
      </button>
      <div class="diff-body"></div>
    `;
    const body = card.querySelector(".diff-body");
    if (f.binary) {
      body.innerHTML = `<div class="diff-note">Binary or large file (${st.title.toLowerCase()})</div>`;
    } else if (!f.lines || !f.lines.length) {
      body.innerHTML = `<div class="diff-note">${f.status === "D" ? "File deleted" : "No text line changes"}</div>`;
    } else {
      const tbl = document.createElement("div");
      tbl.className = "diff-lines";
      let html = "";
      for (const l of f.lines) {
        if (l.kind === "hunk") {
          html += `<div class="dl dl-hunk"><span class="dln"></span><span class="dln"></span><span class="dsg"></span><span class="dtx">${esc(l.text)}</span></div>`;
        } else {
          const sign = l.kind === "add" ? "+" : l.kind === "del" ? "-" : " ";
          html += `<div class="dl dl-${l.kind}"><span class="dln">${l.old_ln || ""}</span><span class="dln">${l.new_ln || ""}</span><span class="dsg">${sign}</span><span class="dtx">${esc(l.text)}</span></div>`;
        }
      }
      if (f.trunc) html += `<div class="diff-note">Diff truncated for speed</div>`;
      tbl.innerHTML = html;
      body.append(tbl);
    }
    const hd = card.querySelector(".diff-hd");
    hd.onclick = () => {
      const col = card.classList.toggle("collapsed");
      hd.setAttribute("aria-expanded", String(!col));
    };
    return card;
  }

  // 0.35.0: a folder that isn't a git repository still has changes: the files this chat wrote (file_write / file_edit).
  const fileCount = d => (d && d.files ? d.files.length : 0);

  function renderDiffList(container, data, opts = {}) {
    container.innerHTML = "";
    if ((!data || !data.is_repo) && !fileCount(data)) {
      container.innerHTML = `<div class="empty"><b>Not a git repository</b><span>Open a git project folder to review file changes.</span></div>`;
      return;
    }
    if (!data.files || !data.files.length) {
      container.innerHTML = `<div class="empty"><b>Working tree clean</b><span>No uncommitted changes on ${esc(data.branch || "this branch")}.</span></div>`;
      return;
    }
    data.files.forEach(f => container.append(renderCard(f, opts)));
  }

  // ---------------- Chat integrated strip + split Review drawer ----------------
  function ensureStrip() {
    const inbox = document.querySelector("#composer .inbox");
    if (!inbox) return null;
    let r = inbox.querySelector(".chgrow");
    if (!r) {
      r = document.createElement("div");
      r.className = "chgrow";
      r.innerHTML = `
        <button type="button" class="chg-summary" title="Review file changes">
          <span class="chg-cnt"></span>
          <span class="chg-stats"></span>
          <span class="chg-chev" aria-hidden="true">›</span>
        </button>
        <span class="grow"></span>
        <button type="button" class="btn line xs chg-revbtn">${ic("file-diff") || ic("sliders") || ""}<span>Review</span></button>
      `;
      const before = inbox.querySelector(".topicrow") || inbox.querySelector("#attach") || inbox.querySelector(".irow");
      inbox.insertBefore(r, before || inbox.firstChild);
      r.querySelector(".chg-summary").onclick = () => toggleDrawer();
      r.querySelector(".chg-revbtn").onclick = () => toggleDrawer();
    }
    return r;
  }

  function paintStrip() {
    const r = ensureStrip();
    const inbox = r && r.closest(".inbox");
    const n = fileCount(latest);
    if (!r) return;
    r.classList.toggle("show", n > 0);
    if (inbox) inbox.classList.toggle("has-changes", n > 0);
    if (n <= 0) {
      if (drawerOpen) setDrawer(false);
      return;
    }
    r.querySelector(".chg-cnt").textContent = `${n} file${n === 1 ? "" : "s"} changed`;
    r.querySelector(".chg-stats").innerHTML =
      `${latest.total_added ? `<span class="da">+${latest.total_added}</span>` : ""}${latest.total_removed ? `<span class="dd">-${latest.total_removed}</span>` : ""}`;
    const btn = r.querySelector(".chg-revbtn");
    btn.classList.toggle("on", drawerOpen);
    btn.querySelector("span").textContent = drawerOpen ? "Hide review" : "Review";
  }

  function ensureDrawer() {
    const viewEl = document.getElementById("view");
    if (!viewEl || !viewEl.querySelector(".chatpane")) return null;
    let d = document.querySelector(".diff-drawer"); // 0.40: it may be docked or floating outside #view (panels.js)
    if (!d) {
      d = document.createElement("aside");
      d.className = "diff-drawer";
      d.innerHTML = `
        <div class="diff-dhd">
          <div class="diff-dtitle">
            <span class="diff-dlabel">Review</span>
            <span class="pill diff-branch"></span>
            <span class="diff-dstats"></span>
          </div>
          <div class="diff-dacts">
            <button type="button" class="btn ghost icon diff-ref" title="Refresh changes" aria-label="Refresh">${ic("refresh-cw") || "↻"}</button>
            <button type="button" class="btn ghost icon diff-fold" title="Collapse or expand all" aria-label="Toggle all">${ic("chevrons-up-down") || "⇅"}</button>
            <button type="button" class="btn ghost icon diff-close" title="Close review" aria-label="Close">${ic("x") || "×"}</button>
          </div>
        </div>
        <div class="diff-dlist"></div>
      `;
      d.querySelector(".diff-ref").onclick = () => refresh(true);
      d.querySelector(".diff-fold").onclick = () => {
        const cards = [...d.querySelectorAll(".diff-card")];
        const anyOpen = cards.some(c => !c.classList.contains("collapsed"));
        cards.forEach(c => {
          c.classList.toggle("collapsed", anyOpen);
          const hd = c.querySelector(".diff-hd");
          if (hd) hd.setAttribute("aria-expanded", String(!anyOpen));
        });
      };
      d.querySelector(".diff-close").onclick = () => setDrawer(false);
      viewEl.append(d);
    }
    return d;
  }

  function paintDrawer() {
    const viewEl = document.getElementById("view");
    if (!viewEl) return;
    if (!drawerOpen || !viewEl.querySelector(".chatpane")) {
      const old = document.querySelector(".diff-drawer");
      if (old) old.remove();
      viewEl.classList.remove("has-diff");
      return;
    }
    const d = ensureDrawer();
    if (!d) return;
    viewEl.classList.add("has-diff");
    const br = d.querySelector(".diff-branch");
    br.textContent = latest.branch || "";
    br.style.display = latest.branch ? "" : "none";
    const n = (latest.files || []).length;
    d.querySelector(".diff-dstats").innerHTML =
      `<span class="sub">${n} file${n === 1 ? "" : "s"}</span>` +
      (latest.total_added ? `<span class="da">+${latest.total_added}</span>` : "") +
      (latest.total_removed ? `<span class="dd">-${latest.total_removed}</span>` : "");
    renderDiffList(d.querySelector(".diff-dlist"), latest);
  }

  function setDrawer(on) {
    drawerOpen = !!on;
    paintStrip();
    paintDrawer();
    if (drawerOpen) refresh(true);
  }
  function toggleDrawer() { setDrawer(!drawerOpen); }

  async function refresh(force = false) {
    if (!hasApi()) return latest;
    const dir = (typeof S !== "undefined" && S && S.prefs && S.prefs.folder) || "";
    if (!force && dir && dir === lastDir && latest && latest.root && !latest.chat_files) {
      paintStrip();
      if (drawerOpen) paintDrawer();
      return latest;
    }
    const seq = ++reqSeq;
    try {
      const res = await api().FMChanges(dir);
      if (seq !== reqSeq) return latest;
      latest = res || { is_repo: false, files: [] };
      lastDir = dir;
    } catch (e) {
      return latest;
    }
    paintStrip();
    if (drawerOpen) paintDrawer();
    window.dispatchEvent(new CustomEvent("arguschanges", { detail: latest }));
    return latest;
  }

  function hook() {
    const rt = window.runtime;
    if (rt && rt.EventsOn) {
      rt.EventsOn("done", () => setTimeout(() => refresh(true), 120));
    }
    // Wrap setFolder so changing working folders immediately refreshes changes.
    if (typeof window.setFolder === "function" && !window.setFolder.__changes) {
      const orig = window.setFolder;
      window.setFolder = function (...a) {
        const r = orig.apply(this, a);
        setTimeout(() => refresh(true), 60);
        return r;
      };
      window.setFolder.__changes = true;
    }
    // 0.35.0: Changes includes the files the chat on screen wrote, so opening or starting a chat refreshes it.
    ["openChat", "newChat"].forEach(fn => {
      const orig = window[fn];
      if (typeof orig !== "function" || orig.__changes) return;
      const wrapped = async function (...a) {
        const r = await orig.apply(this, a);
        setTimeout(() => refresh(true), 60);
        return r;
      };
      wrapped.__changes = true;
      try { window[fn] = wrapped; } catch (e) {}
    });
    if (window.Chats && typeof Chats.newChat === "function" && !Chats.newChat.__changes) {
      const orig = Chats.newChat;
      try {
        Chats.newChat = Object.assign(async function (...a) { const r = await orig.apply(this, a); setTimeout(() => refresh(true), 60); return r; }, { __changes: true });
      } catch (e) {}
    }
    // Re-mount strip only when #view itself changes (avoid running on every streamed token inside #log).
    let obsRaf = 0;
    const syncDom = () => {
      obsRaf = 0;
      const inbox = document.querySelector("#composer .inbox");
      if (inbox && !inbox.querySelector(".chgrow")) paintStrip();
      const v = document.getElementById("view");
      if (v && !v.querySelector(".chatpane") && v.classList.contains("has-diff")) {
        v.classList.remove("has-diff");
      } else if (drawerOpen && v && v.querySelector(".chatpane") && !document.querySelector(".diff-drawer")) {
        paintDrawer();
      }
    };
    const viewRoot = document.getElementById("view") || document.body;
    new MutationObserver(() => { if (!obsRaf) obsRaf = requestAnimationFrame(syncDom); })
      .observe(viewRoot, { childList: true });

    setTimeout(() => refresh(true), 250);
    setInterval(() => {
      if (document.hidden || (typeof busy !== "undefined" && busy)) return;
      if (drawerOpen || document.querySelector("#composer .inbox")) refresh(true);
    }, 15000);
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", hook); else hook();
  return { refresh, renderCard, renderDiffList, setDrawer, toggleDrawer, statusMeta, get state() { return latest; } };
})();
window.Changes = Changes;
