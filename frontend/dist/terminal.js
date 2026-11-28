// Real PTY Desktop Terminal (terminal.js)
// - Full-bleed xterm.js + Nerd Fonts + unpadded container (no clipped cursor, no missing-glyph rectangles)
// - Built-in Host PTY ("This PC") with workspace checkpoints & rollback (zero approval prompts)
// - Isolated Linux Distro Instances (Alpine, Ubuntu, Debian, Fedora, Arch w/ Python, Go, Git, Node)
// - Per-instance unique visual Desktop (Xvfb + Openbox + tint2) with Terminal | Desktop | Split modes
// - 3-tier resource lifecycle: Running | Idle (paused) | Frozen (0 MB RAM)

const ArgusTerminal = (() => {
  const tapi = () => (window.go && window.go.main && window.go.main.App) || {};
  const ic = (name, cls = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "");

  const DARK_THEME = {
    background: "#090A0D",
    foreground: "#E8EBF2",
    cursor: "#FFFFFF",
    cursorAccent: "#090A0D",
    selectionBackground: "rgba(255,255,255,0.22)",
    black: "#181A20",
    red: "#F87171",
    green: "#3ECF8E",
    yellow: "#FACC15",
    blue: "#60A5FA",
    magenta: "#C084FC",
    cyan: "#22D3EE",
    white: "#E5E7EB",
    brightBlack: "#6B7280",
    brightRed: "#FCA5A5",
    brightGreen: "#86EFAC",
    brightYellow: "#FDE047",
    brightBlue: "#93C5FD",
    brightMagenta: "#D8B4FE",
    brightCyan: "#67E8F9",
    brightWhite: "#FFFFFF",
  };

  const LIGHT_THEME = {
    background: "#F7F8FA",
    foreground: "#111114",
    cursor: "#111114",
    cursorAccent: "#F7F8FA",
    selectionBackground: "rgba(17,17,20,0.16)",
    black: "#111114",
    red: "#C0272D",
    green: "#0D744A",
    yellow: "#A16207",
    blue: "#0D28FF",
    magenta: "#7C3AED",
    cyan: "#0E7490",
    white: "#E5E7EB",
    brightBlack: "#64646C",
    brightRed: "#DC2626",
    brightGreen: "#16A34A",
    brightYellow: "#CA8A04",
    brightBlue: "#2563EB",
    brightMagenta: "#9333EA",
    brightCyan: "#0891B2",
    brightWhite: "#FFFFFF",
  };

  const isDark = () => document.documentElement.getAttribute("data-theme") === "dark";
  const currentTheme = () => (isDark() ? DARK_THEME : LIGHT_THEME);

  function b64ToBytes(b64) {
    if (!b64) return new Uint8Array(0);
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }

  let info = null;
  let instances = [];     // TermInstance[]
  let tabs = [];          // TermTab[]
  let activeId = null;
  let checkpoints = [];
  let cpOpen = false;
  let envModal = null;
  let autoCp = localStorage.getItem("argus.term.autocp") !== "0";
  let fontSize = Math.max(11, Math.min(20, parseInt(localStorage.getItem("argus.term.fs") || "13", 10) || 13));
  let dlProgress = {};
  let hostEl = null;

  // Per-tab view mode for Linux distro instances ("terminal" | "desktop" | "split")
  let viewModes = {};
  let deskTimer = 0;
  let deskBusy = false;
  let streamInstId = null;
  let lastStreamAt = 0;

  // Live xterm instance
  let xterm = null;
  let fitAddon = null;
  let resizeObs = null;
  let attachedTabId = null;

  const shortPath = p => {
    if (!p) return "~";
    const h = (info && info.user) ? `/home/${info.user}` : "";
    if (h && p.startsWith(h)) return "~" + p.slice(h.length);
    return p;
  };
  const fmtBytes = b => b < 1024 ? b + " B" : b < 1048576 ? (b / 1024).toFixed(1) + " KB" : (b / 1048576).toFixed(1) + " MB";
  const fmtMB = kb => kb <= 0 ? "0 MB" : (kb < 1024 ? Math.max(1, Math.round(kb)) + " KB" : Math.round(kb / 1024) + " MB");
  const fmtTime = ms => {
    if (!ms) return "";
    const d = new Date(ms);
    return String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0") + ":" + String(d.getSeconds()).padStart(2, "0");
  };

  function activeTab() { return tabs.find(t => t.id === activeId) || tabs[0] || null; }
  function activeInstance() {
    const t = activeTab();
    if (!t || !t.instance_id) return null;
    return instances.find(x => x.id === t.instance_id) || null;
  }
  function tabMode(tab) {
    if (!tab || !tab.instance_id) return "terminal";
    return viewModes[tab.id] || "terminal";
  }

  new MutationObserver(() => {
    if (xterm) xterm.options.theme = currentTheme();
  }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  async function refreshInfo() {
    if (typeof tapi().TermInfo === "function") {
      try { info = await tapi().TermInfo(); } catch (e) {}
    }
    if (!info) {
      info = { user: "user", host: "pc", shell: "/bin/bash", default_cwd: "~", distros: [{ id: "host", name: "This PC (Host Shell)", version: "bash", built_in: true, installed: true, available: true }], instances: [], tabs: [], checkpoints: [] };
    }
    instances = info.instances || [];
    if (!tabs.length) {
      if (info.tabs && info.tabs.length) {
        tabs = info.tabs.map(t => ({ ...t }));
        activeId = tabs[0].id;
      } else {
        await openNewTab("host");
      }
    } else if (info.tabs && info.tabs.length) {
      const liveMap = new Map(info.tabs.map(t => [t.id, t]));
      tabs.forEach(t => {
        const latest = liveMap.get(t.id);
        if (latest) { t.alive = latest.alive; t.cwd = latest.cwd; }
      });
    }
    await refreshCheckpoints();
  }

  async function refreshCheckpoints() {
    const t = activeTab();
    if (!t) return;
    if (typeof tapi().TermTabCwd === "function") {
      try { t.cwd = await tapi().TermTabCwd(t.id); } catch (e) {}
    }
    if (typeof tapi().TermCheckpointList === "function") {
      try { checkpoints = await tapi().TermCheckpointList(t.id) || []; } catch (e) {}
    }
    paintCheckpoints();
    updateCpBadge();
  }

  function estimateColsRows() {
    const host = hostEl && hostEl.querySelector(".tm-xterm-host");
    if (!host) return { cols: 100, rows: 28 };
    const r = host.getBoundingClientRect();
    const cols = Math.max(40, Math.floor((r.width - 8) / (fontSize * 0.62)));
    const rows = Math.max(12, Math.floor((r.height - 6) / (fontSize * 1.3)));
    return { cols, rows };
  }

  async function openNewTab(envOrInstID = "host", desiredMode = "terminal") {
    const { cols, rows } = estimateColsRows();
    const cwd = envOrInstID === "host"
      ? ((window.S && S.prefs && S.prefs.folder) || (info && info.default_cwd) || "")
      : "";
    let t;
    if (typeof tapi().TermOpen === "function") {
      t = await tapi().TermOpen(envOrInstID, cwd, cols, rows);
    } else {
      t = { id: "local-" + Date.now(), env_id: envOrInstID, env_name: envOrInstID === "host" ? "This PC" : envOrInstID, shell: "bash", cwd: cwd || "~", alive: true };
    }
    const existing = tabs.find(x => x.id === t.id);
    if (!existing) {
      tabs.push({ ...t });
    } else {
      Object.assign(existing, t);
    }
    activeId = t.id;
    if (t.instance_id && desiredMode) viewModes[t.id] = desiredMode;
    await refreshInfo();
    renderChrome();
    await applyTabLayout();
    refreshCheckpoints();
  }

  async function openInstanceDesktop(instanceID) {
    if (typeof show === "function" && (!hostEl || !hostEl.isConnected)) {
      show("terminal");
      await new Promise(r => setTimeout(r, 120));
    }
    await openNewTab(instanceID, "desktop");
  }

  async function closeTab(id) {
    if (typeof tapi().TermClose === "function") await tapi().TermClose(id);
    tabs = tabs.filter(t => t.id !== id);
    if (activeId === id) activeId = tabs[0] ? tabs[0].id : null;
    if (!tabs.length) {
      await openNewTab("host");
    } else {
      renderChrome();
      await applyTabLayout();
      refreshCheckpoints();
    }
  }

  async function restartActiveTab() {
    const t = activeTab();
    if (!t) return;
    const target = t.instance_id || t.env_id;
    const mode = tabMode(t);
    await closeTab(t.id);
    await openNewTab(target, mode);
  }

  function disposeXterm() {
    if (resizeObs) { resizeObs.disconnect(); resizeObs = null; }
    if (xterm) { xterm.dispose(); xterm = null; }
    fitAddon = null;
    attachedTabId = null;
  }

  function fitAndResize() {
    if (!xterm || !fitAddon || !attachedTabId) return;
    try {
      fitAddon.fit();
      xterm.scrollToBottom();
      if (typeof tapi().TermResize === "function" && xterm.cols > 10 && xterm.rows > 3) {
        tapi().TermResize(attachedTabId, xterm.cols, xterm.rows);
      }
    } catch (e) {}
  }

  async function attachXterm(tabId) {
    if (!hostEl) return;
    const stage = hostEl.querySelector(".tm-stage");
    const host = hostEl.querySelector(".tm-xterm-host");
    if (!stage || !host) return;

    disposeXterm();
    host.innerHTML = "";
    attachedTabId = tabId;

    const TermCtor = window.Terminal;
    const FitCtor = window.FitAddon && window.FitAddon.FitAddon;
    if (!TermCtor) {
      host.innerHTML = `<div class="tm-loading sub">Terminal engine failed to load.</div>`;
      return;
    }

    if (document.fonts && document.fonts.load) {
      try { await document.fonts.load(`${fontSize}px ArgusNerdMono`); } catch (e) {}
    }

    xterm = new TermCtor({
      fontFamily: "'ArgusNerdMono', 'JetBrainsMono Nerd Font', 'Symbols Nerd Font Mono', 'Noto Sans Mono', monospace",
      fontSize,
      lineHeight: 1.24,
      letterSpacing: 0,
      cursorBlink: true,
      cursorStyle: "bar",
      scrollback: 6000,
      allowProposedApi: true,
      theme: currentTheme(),
    });

    if (FitCtor) {
      fitAddon = new FitCtor();
      xterm.loadAddon(fitAddon);
    }

    xterm.open(host);

    xterm.attachCustomKeyEventHandler(ev => {
      if (ev.type === "keydown" && ev.ctrlKey && ev.shiftKey && (ev.key === "C" || ev.key === "c")) {
        const sel = xterm.getSelection();
        if (sel && navigator.clipboard) navigator.clipboard.writeText(sel).catch(() => {});
        return false;
      }
      if (ev.type === "keydown" && ev.ctrlKey && ev.shiftKey && (ev.key === "V" || ev.key === "v")) {
        if (navigator.clipboard) {
          navigator.clipboard.readText().then(txt => {
            if (txt && attachedTabId && typeof tapi().TermInput === "function") {
              tapi().TermInput(attachedTabId, txt, autoCp);
            }
          }).catch(() => {});
        }
        return false;
      }
      return true;
    });

    xterm.onData(data => {
      if (attachedTabId !== tabId) return;
      const cur = tabs.find(x => x.id === tabId);
      if (cur && !cur.alive && (data === "\r" || data === "\n")) {
        restartActiveTab();
        return;
      }
      if (typeof tapi().TermInput === "function") {
        tapi().TermInput(tabId, data, autoCp);
      }
    });

    if (typeof tapi().TermSnapshot === "function") {
      try {
        const snap = await tapi().TermSnapshot(tabId);
        if (attachedTabId !== tabId || !xterm) return;
        const cur = tabs.find(x => x.id === tabId);
        if (cur && snap) {
          cur.alive = snap.alive;
          if (snap.cwd) cur.cwd = snap.cwd;
        }
        if (snap && snap.data_b64) {
          xterm.write(b64ToBytes(snap.data_b64));
        }
      } catch (e) {}
    }

    let raf = 0;
    resizeObs = new ResizeObserver(() => {
      if (raf) cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => fitAndResize());
    });
    resizeObs.observe(host);

    if (document.fonts && document.fonts.ready) {
      document.fonts.ready.then(() => fitAndResize());
    }
    requestAnimationFrame(() => {
      fitAndResize();
      if (xterm) xterm.focus();
    });

    stage.onclick = () => { if (xterm) xterm.focus(); };
    updateExitBanner();
  }

  // ---------- Isolated Distro Visual Desktop Pane ----------
  function startDeskStream(instId) {
    if (!instId || streamInstId === instId) return;
    stopDeskStream();
    streamInstId = instId;
    if (typeof tapi().TermDesktopStream === "function") {
      tapi().TermDesktopStream(instId, "term-pane", true).catch(() => {});
    }
  }

  function stopDeskStream() {
    if (streamInstId && typeof tapi().TermDesktopStream === "function") {
      tapi().TermDesktopStream(streamInstId, "term-pane", false).catch(() => {});
    }
    streamInstId = null;
  }

  function stopDeskPoll() {
    if (deskTimer) { clearInterval(deskTimer); deskTimer = 0; }
    stopDeskStream();
  }

  async function paintDesktopFrame(startIfNeeded = false) {
    if (!hostEl || deskBusy) return;
    const t = activeTab();
    const deskStage = hostEl.querySelector(".tm-dstage");
    if (!t || !t.instance_id || !deskStage) return;
    const mode = tabMode(t);
    if (mode === "terminal") return;

    deskBusy = true;
    try {
      let fr = typeof tapi().TermDesktopFrame === "function"
        ? await tapi().TermDesktopFrame(t.instance_id)
        : null;
      if ((!fr || !fr.ok) && startIfNeeded && typeof tapi().TermDesktopStart === "function") {
        deskStage.innerHTML = `<div class="tm-dload sub">${ic("loader", "i spin")}<span>Booting isolated Openbox desktop for ${esc(t.env_name)}…</span></div>`;
        fr = await tapi().TermDesktopStart(t.instance_id);
      }
      if (!hostEl || !hostEl.isConnected || activeId !== t.id) return;
      if (fr && fr.ok) startDeskStream(t.instance_id);
      renderDesktopFrameResult(deskStage, t, fr);
    } finally {
      deskBusy = false;
    }
  }

  function renderDesktopFrameResult(deskStage, tab, fr) {
    if (!fr || !fr.ok || !fr.img_b64) {
      const msg = (fr && fr.error) || "Desktop not started yet.";
      deskStage.innerHTML = `<div class="tm-dload">
        <p class="sub">${esc(msg)}</p>
        <button type="button" class="btn accent sm tm-dboot">${ic("play", "i xs")}<span>${fr && fr.state === "frozen" ? "Resume & Start Desktop" : "Start Visual Desktop"}</span></button>
      </div>`;
      const btn = $(".tm-dboot", deskStage);
      if (btn) btn.onclick = () => paintDesktopFrame(true);
      return;
    }

    const stEl = hostEl && hostEl.querySelector(".tm-dst");
    if (stEl) stEl.textContent = `1280×720 · ${fr.state || "running"} · ${fmtMB(fr.ram_kb)}`;

    let img = deskStage.querySelector("img.tm-dimg");
    if (!img) {
      deskStage.innerHTML = `<img class="tm-dimg" src="data:image/jpeg;base64,${fr.img_b64}" alt="${esc(tab.env_name)} visual desktop" draggable="false">`;
      if (window.ComputerUse && ComputerUse.bindDesktopEvents) {
        ComputerUse.bindDesktopEvents(deskStage, () => {
          const cur = activeTab();
          return (cur && cur.instance_id) || "";
        }, nextFr => {
          if (nextFr && nextFr.ok && nextFr.img_b64) {
            const im = deskStage.querySelector("img.tm-dimg");
            if (im) im.src = "data:image/jpeg;base64," + nextFr.img_b64;
          }
        }, { streaming: () => !!streamInstId });
      }
    } else {
      img.src = "data:image/jpeg;base64," + fr.img_b64;
    }
  }

  async function applyTabLayout() {
    if (!hostEl) return;
    stopDeskPoll();
    const t = activeTab();
    const stage = hostEl.querySelector(".tm-stage");
    const desk = hostEl.querySelector(".tm-desk");
    if (!t || !stage || !desk) return;

    const mode = tabMode(t);
    const col = hostEl.querySelector(".tm-col");
    if (col) col.dataset.mode = mode;

    stage.hidden = mode === "desktop";
    desk.hidden = mode === "terminal";

    if (mode !== "desktop") {
      await attachXterm(t.id);
    } else {
      disposeXterm();
    }

    if (mode !== "terminal" && t.instance_id) {
      lastStreamAt = 0;
      await paintDesktopFrame(true);
      deskTimer = setInterval(() => {
        const cur = activeTab();
        if (!hostEl || !hostEl.isConnected || tabMode(cur) === "terminal") {
          stopDeskPoll();
          return;
        }
        // Only fallback-poll if push stream hasn't emitted recently.
        if (Date.now() - lastStreamAt > 2500) {
          paintDesktopFrame(false);
        }
      }, 2500);
    }
    setTimeout(() => fitAndResize(), 30);
  }

  function updateExitBanner() {
    if (!hostEl) return;
    const bar = hostEl.querySelector(".tm-exitbar");
    const t = activeTab();
    if (!bar) return;
    bar.hidden = !t || t.alive || tabMode(t) === "desktop";
  }

  // ---------- Checkpoints & Rollback ----------
  async function createManualCheckpoint() {
    const t = activeTab();
    if (!t || typeof tapi().TermCheckpointCreate !== "function") return;
    const cp = await tapi().TermCheckpointCreate(t.id, "Manual checkpoint");
    if (cp && cp.id) {
      if (typeof toast === "function") toast(`Checkpoint saved (${cp.file_count} files)`, "ok");
      await refreshCheckpoints();
      if (!cpOpen) { cpOpen = true; paintCheckpoints(); toggleCpBtn(); }
    }
  }

  async function rollbackTo(id, label) {
    if (typeof tapi().TermCheckpointRollback !== "function") return;
    const res = await tapi().TermCheckpointRollback(id);
    if (res && res.ok) {
      if (xterm) {
        xterm.write(`\r\n\x1b[32m[Argus] Rolled back to "${label || id}" — restored ${res.restored_files} file(s), removed ${res.removed_files} newer item(s).\x1b[0m\r\n`);
      }
      if (typeof toast === "function") toast("Workspace rolled back cleanly", "ok");
      await refreshCheckpoints();
      if (window.Changes && Changes.refresh) Changes.refresh(true);
    } else if (typeof toast === "function") {
      toast((res && res.error) || "Rollback failed", "bad");
    }
  }

  async function deleteCheckpoint(id) {
    if (typeof tapi().TermCheckpointDelete === "function") {
      await tapi().TermCheckpointDelete(id);
      await refreshCheckpoints();
    }
  }

  function toggleCpBtn() {
    const b = hostEl && hostEl.querySelector(".tm-cpbtn");
    if (b) b.classList.toggle("on", cpOpen);
    setTimeout(() => fitAndResize(), 30);
  }

  function updateCpBadge() {
    if (!hostEl) return;
    const el = hostEl.querySelector(".tm-cpcnt");
    if (el) el.textContent = String(checkpoints.length);
  }

  function paintCheckpoints() {
    if (!hostEl) return;
    const panel = hostEl.querySelector(".tm-cppane");
    if (!panel) return;
    panel.hidden = !cpOpen;
    if (!cpOpen) return;
    const t = activeTab();
    const dirLabel = t && t.instance_id ? `${t.env_name}: /root` : shortPath(t ? t.cwd : "");
    panel.innerHTML = `
      <div class="tm-cphd">
        <div>
          <div class="tm-cptitle">Checkpoints &amp; Rollback</div>
          <div class="tm-cpsub mono">${esc(dirLabel)}</div>
        </div>
        <button type="button" class="rt-ib tm-cpx" title="Close">${ic("x", "i sm")}</button>
      </div>
      <div class="tm-cpacts">
        <button type="button" class="btn accent sm tm-cpnew">${ic("plus", "i sm")}<span>Save checkpoint</span></button>
      </div>
      <div class="tm-cplist">
        ${checkpoints.length ? checkpoints.map(cp => `
          <div class="tm-cpcard">
            <div class="tm-cptop">
              <span class="tm-cpkind ${esc(cp.kind)}">${cp.kind === "auto" ? "Auto" : cp.kind === "pre-rollback" ? "Safety" : "Manual"}</span>
              <span class="tm-cptime mono">${fmtTime(cp.created_at)}</span>
              <button type="button" class="rt-ib tm-cpdel" data-id="${esc(cp.id)}" title="Delete">${ic("trash-2", "i xs")}</button>
            </div>
            <div class="tm-cplbl" title="${esc(cp.label)}">${esc(cp.label)}</div>
            <div class="tm-cpmeta mono">${cp.file_count} files · ${fmtBytes(cp.size_bytes)}${cp.git_head ? " · " + esc(cp.git_head) : ""}</div>
            <button type="button" class="btn line sm tm-cprb" data-id="${esc(cp.id)}" data-lbl="${esc(cp.label)}">${ic("rotate-ccw", "i xs")}<span>Rollback to here</span></button>
          </div>
        `).join("") : `<div class="tm-cpempty">No checkpoints yet for this folder.<br/>Run any modifying command with <b>Auto-checkpoint</b> on, or click <b>Save checkpoint</b>.</div>`}
      </div>
    `;
    $(".tm-cpx", panel).onclick = () => { cpOpen = false; paintCheckpoints(); toggleCpBtn(); };
    $(".tm-cpnew", panel).onclick = createManualCheckpoint;
    $$(".tm-cprb", panel).forEach(b => b.onclick = () => rollbackTo(b.dataset.id, b.dataset.lbl));
    $$(".tm-cpdel", panel).forEach(b => b.onclick = () => deleteCheckpoint(b.dataset.id));
  }

  // ---------- Environments & Instances Modal ----------
  function closeEnvModal() { if (envModal) { envModal.remove(); envModal = null; } }

  function openEnvModal() {
    closeEnvModal();
    envModal = h("div", "tm-mbg");
    envModal.onclick = e => { if (e.target === envModal) closeEnvModal(); };
    document.body.append(envModal);
    paintEnvModal();
    refreshInfo().then(paintEnvModal);
  }

  function paintEnvModal() {
    if (!envModal) return;
    const distros = (info && info.distros) || [];
    envModal.innerHTML = `
      <div class="tm-dialog" role="dialog" aria-label="Terminal environments and instances">
        <div class="tm-mhd">
          <div>
            <h3>Environments &amp; Linux Instances</h3>
            <p class="sub small">Run directly on This Computer, or spin up isolated Linux instances (with Python, Go, Git &amp; visual desktops).</p>
          </div>
          <button type="button" class="btn ghost icon tm-mx" aria-label="Close">${ic("x", "i sm")}</button>
        </div>
        <div class="tm-mlist">
          ${instances.length ? `<div class="tm-msect">Your Isolated Linux Instances (${instances.length})</div>` : ""}
          ${instances.map(inItem => {
            const stateLbl = inItem.state === "frozen" ? "Frozen · 0 MB" : `${inItem.state} · ${fmtMB(inItem.ram_kb)}`;
            return `<div class="tm-drow on">
              <div class="tm-dic"><span class="ws-dot ${esc(inItem.state)}" style="--acc:${esc(inItem.accent || "#3ECF8E")}"></span></div>
              <div class="tm-dmeta">
                <div class="tm-dtop">
                  <b>${esc(inItem.name)}</b>
                  <span class="tm-dver">${esc(inItem.distro_name)}</span>
                  <span class="tm-dsize mono">${esc(stateLbl)}</span>
                </div>
                <div class="tm-ddesc">Isolated /root · ${inItem.dev_ready ? "Dev tools ready" : "Base ready"}${inItem.desktop_running ? " · Desktop live" : ""}</div>
              </div>
              <div class="tm-dacts">
                <button type="button" class="btn accent sm" data-inst-open="${esc(inItem.id)}">Terminal</button>
                <button type="button" class="btn line sm" data-inst-desk="${esc(inItem.id)}">Desktop</button>
                ${inItem.state === "frozen" || inItem.state === "idle"
                  ? `<button type="button" class="btn ghost icon" data-inst-st="${esc(inItem.id)}" data-to="running" title="Resume">${ic("play", "i xs")}</button>`
                  : `<button type="button" class="btn ghost icon" data-inst-st="${esc(inItem.id)}" data-to="idle" title="Idle (pause CPU)">${ic("pause", "i xs")}</button>
                     <button type="button" class="btn ghost icon" data-inst-st="${esc(inItem.id)}" data-to="frozen" title="Freeze (0 MB RAM)">${ic("snowflake", "i xs")}</button>`}
                <button type="button" class="btn ghost icon" data-inst-del="${esc(inItem.id)}" title="Delete instance">${ic("trash-2", "i sm")}</button>
              </div>
            </div>`;
          }).join("")}

          <div class="tm-msect">Distro Templates &amp; Host</div>
          ${distros.map(d => {
            const prog = dlProgress[d.id];
            const busy = prog && !prog.done;
            const sizeTxt = d.built_in ? "Built-in · Direct PC access" : `~${d.size_mb} MB · Isolated rootfs`;
            return `<div class="tm-drow${d.installed ? " on" : ""}">
              <div class="tm-dic">${ic(d.built_in ? "monitor" : "square-terminal", "i sm")}</div>
              <div class="tm-dmeta">
                <div class="tm-dtop">
                  <b>${esc(d.name)}</b>
                  ${d.version ? `<span class="tm-dver">${esc(d.version)}</span>` : ""}
                  <span class="tm-dsize">${esc(sizeTxt)}</span>
                </div>
                <div class="tm-ddesc">${esc(d.desc)}</div>
                ${d.hint && d.hint.length ? `<div class="tm-dhint mono">${esc(d.hint.join("  ·  "))}</div>` : ""}
                ${busy ? `<div class="tm-dprog"><div class="tm-dpbar"><span style="width:${prog.percent || 8}%"></span></div><span class="tm-dptxt">${esc(prog.status)}</span></div>` : ""}
                ${prog && prog.error ? `<div class="tm-derr">${esc(prog.error)}</div>` : ""}
              </div>
              <div class="tm-dacts">
                ${d.built_in
                  ? `<button type="button" class="btn accent sm" data-open="host">Open tab</button>`
                  : d.installed
                    ? `<button type="button" class="btn accent sm" data-newinst="${esc(d.id)}">+ New instance</button>
                       <button type="button" class="btn ghost icon" data-rm="${esc(d.id)}" title="Remove ${esc(d.name)} base">${ic("trash-2", "i sm")}</button>`
                    : d.available
                      ? `<button type="button" class="btn line sm" data-dl="${esc(d.id)}" ${busy ? "disabled" : ""}>${ic("download", "i sm")}<span>${busy ? "Installing…" : "Download"}</span></button>`
                      : `<span class="small weak">Linux only</span>`}
              </div>
            </div>`;
          }).join("")}
        </div>
      </div>
    `;

    $(".tm-mx", envModal).onclick = closeEnvModal;
    $$("[data-inst-open]", envModal).forEach(b => b.onclick = async () => { closeEnvModal(); await openNewTab(b.dataset.instOpen, "terminal"); });
    $$("[data-inst-desk]", envModal).forEach(b => b.onclick = async () => { closeEnvModal(); await openNewTab(b.dataset.instDesk, "desktop"); });
    $$("[data-inst-st]", envModal).forEach(b => b.onclick = async () => {
      if (typeof tapi().TermInstanceSetState === "function") {
        await tapi().TermInstanceSetState(b.dataset.instSt, b.dataset.to);
        await refreshInfo();
        paintEnvModal();
        renderChrome();
      }
    });
    $$("[data-inst-del]", envModal).forEach(b => b.onclick = async () => {
      if (typeof tapi().TermInstanceDelete === "function") {
        await tapi().TermInstanceDelete(b.dataset.instDel);
        await refreshInfo();
        paintEnvModal();
        renderChrome();
      }
    });
    $$("[data-open]", envModal).forEach(b => b.onclick = async () => { closeEnvModal(); await openNewTab(b.dataset.open, "terminal"); });
    $$("[data-newinst]", envModal).forEach(b => b.onclick = async () => {
      const id = b.dataset.newinst;
      b.disabled = true; b.textContent = "Creating…";
      if (typeof tapi().TermInstanceCreate === "function") {
        const res = await tapi().TermInstanceCreate(id, "");
        await refreshInfo();
        paintEnvModal();
        if (res && res.ok && res.instance) {
          closeEnvModal();
          await openNewTab(res.instance.id, "terminal");
        }
      }
    });
    $$("[data-dl]", envModal).forEach(b => b.onclick = async () => {
      const id = b.dataset.dl;
      dlProgress[id] = { status: "Downloading…", percent: 4, done: false };
      paintEnvModal();
      if (typeof tapi().TermDistroInstall === "function") {
        const res = await tapi().TermDistroInstall(id);
        dlProgress[id] = { status: res.msg || "", percent: 100, done: true, error: res.ok ? "" : res.error };
        await refreshInfo();
        paintEnvModal();
        if (res.ok && typeof toast === "function") toast(res.msg || "Installed", "ok");
      }
    });
    $$("[data-rm]", envModal).forEach(b => b.onclick = async () => {
      if (typeof tapi().TermDistroUninstall === "function") {
        await tapi().TermDistroUninstall(b.dataset.rm);
        delete dlProgress[b.dataset.rm];
        await refreshInfo();
        paintEnvModal();
      }
    });
  }

  // ---------- Render Chrome ----------
  function renderChrome() {
    if (!hostEl) return;
    const t = activeTab();
    const inst = activeInstance();
    const tabsEl = hostEl.querySelector(".tm-tabs");
    const toolsEl = hostEl.querySelector(".tm-tools");
    if (!tabsEl || !toolsEl) return;

    tabsEl.innerHTML = `
      ${tabs.map(tb => {
        const ti = tb.instance_id ? instances.find(x => x.id === tb.instance_id) : null;
        const dotCls = ti ? `ws-dot ${ti.state}` : `tm-tdot${tb.alive ? "" : " dead"}`;
        const dotStyle = ti ? `style="--acc:${esc(ti.accent || "#3ECF8E")}"` : "";
        return `<div class="tm-tab${tb.id === (t && t.id) ? " on" : ""}" data-tid="${esc(tb.id)}">
          <button type="button" class="tm-tbtn" data-sel="${esc(tb.id)}">
            <span class="${dotCls}" ${dotStyle}></span>
            <span>${esc(tb.env_name)}</span>
            <span class="tm-tsh mono">${esc(ti ? fmtMB(ti.ram_kb) : tb.shell)}</span>
          </button>
          ${tabs.length > 1 ? `<button type="button" class="tm-tx" data-close="${esc(tb.id)}" title="Close tab">${ic("x", "i xs")}</button>` : ""}
        </div>`;
      }).join("")}
      <button type="button" class="tm-tadd" title="New This PC terminal tab" aria-label="New tab">${ic("plus", "i sm")}</button>
    `;

    $$("[data-sel]", tabsEl).forEach(b => b.onclick = async () => {
      activeId = b.dataset.sel;
      renderChrome();
      await applyTabLayout();
      refreshCheckpoints();
    });
    $$("[data-close]", tabsEl).forEach(b => b.onclick = e => {
      e.stopPropagation();
      closeTab(b.dataset.close);
    });
    $(".tm-tadd", tabsEl).onclick = () => openNewTab("host");

    const mode = tabMode(t);
    const showModes = !!(t && t.instance_id);
    const isFrozenOrIdle = inst && (inst.state === "frozen" || inst.state === "idle");

    toolsEl.innerHTML = `
      ${showModes ? `<div class="tm-mseg" role="group" aria-label="Instance view mode">
        <button type="button" data-tm="terminal" class="${mode === "terminal" ? "on" : ""}">Terminal</button>
        <button type="button" data-tm="desktop" class="${mode === "desktop" ? "on" : ""}">Desktop</button>
        <button type="button" data-tm="split" class="${mode === "split" ? "on" : ""}">Split</button>
      </div>` : ""}
      ${inst ? `<div class="tm-pwr">
        <span class="tm-pwrst mono">${esc(inst.state)} · ${fmtMB(inst.ram_kb)}</span>
        ${isFrozenOrIdle
          ? `<button type="button" class="tm-tool tm-pwract" data-st="running" title="Resume ${esc(inst.name)}">${ic("play", "i xs")}<span>Resume</span></button>`
          : `<button type="button" class="tm-tool tm-pwract" data-st="idle" title="Pause to low-resource idle">${ic("pause", "i xs")}<span>Idle</span></button>
             <button type="button" class="tm-tool tm-pwract" data-st="frozen" title="Freeze cleanly (0 MB RAM)">${ic("snowflake", "i xs")}<span>Freeze</span></button>`}
      </div>` : ""}
      <button type="button" class="tm-tool tm-envbtn" title="Choose or create Linux instances">${ic("download", "i xs")}<span>Environments</span></button>
      <button type="button" class="tm-tool tm-acbtn${autoCp ? " on" : ""}" title="Auto-save workspace checkpoint before mutating commands (no approvals)">
        <span class="tm-acdot"></span><span>Auto-save</span>
      </button>
      <button type="button" class="tm-tool tm-cpbtn${cpOpen ? " on" : ""}" title="Checkpoints &amp; Rollback">
        ${ic("history", "i xs")}<span class="tm-cpcnt">${checkpoints.length}</span>
      </button>
      <button type="button" class="tm-fbtn mono" data-fs="-1" title="Decrease font size">A-</button>
      <button type="button" class="tm-fbtn mono" data-fs="1" title="Increase font size">A+</button>
    `;

    $$("[data-tm]", toolsEl).forEach(b => b.onclick = async () => {
      if (!t) return;
      viewModes[t.id] = b.dataset.tm;
      renderChrome();
      await applyTabLayout();
    });
    $$(".tm-pwract", toolsEl).forEach(b => b.onclick = async () => {
      if (!inst || typeof tapi().TermInstanceSetState !== "function") return;
      const to = b.dataset.st;
      await tapi().TermInstanceSetState(inst.id, to);
      if (to === "running") {
        await openNewTab(inst.id, tabMode(t));
      } else {
        await refreshInfo();
        renderChrome();
        await applyTabLayout();
      }
    });
    $(".tm-envbtn", toolsEl).onclick = openEnvModal;
    $(".tm-acbtn", toolsEl).onclick = () => {
      autoCp = !autoCp;
      try { localStorage.setItem("argus.term.autocp", autoCp ? "1" : "0"); } catch (e) {}
      renderChrome();
      if (xterm) xterm.focus();
    };
    $(".tm-cpbtn", toolsEl).onclick = () => {
      cpOpen = !cpOpen;
      paintCheckpoints();
      toggleCpBtn();
      if (cpOpen) refreshCheckpoints();
    };
    $$(".tm-fbtn", toolsEl).forEach(b => b.onclick = () => {
      const delta = parseInt(b.dataset.fs, 10) || 0;
      fontSize = Math.max(11, Math.min(20, fontSize + delta));
      try { localStorage.setItem("argus.term.fs", String(fontSize)); } catch (e) {}
      if (xterm) {
        xterm.options.fontSize = fontSize;
        fitAndResize();
        xterm.focus();
      }
    });
    updateExitBanner();
  }

  function buildScaffold() {
    if (!hostEl) return;
    hostEl.innerHTML = `
      <div class="tm-shell">
        <div class="tm-top">
          <div class="tm-tabs" role="tablist"></div>
          <div class="tm-tools"></div>
        </div>
        <div class="tm-main">
          <div class="tm-col" data-mode="terminal">
            <div class="tm-stage" aria-label="Interactive terminal"><div class="tm-xterm-host"></div></div>
            <div class="tm-desk" hidden>
              <div class="tm-dbar">
                <div class="tm-dapps">
                  <button type="button" class="tm-dapp" data-app="lxterminal" title="Launch Terminal">${ic("square-terminal", "i xs")}<span>Terminal</span></button>
                  <button type="button" class="tm-dapp" data-app="pcmanfm /root" title="Launch File Manager">${ic("folder", "i xs")}<span>Files</span></button>
                  <button type="button" class="tm-dapp" data-app="mousepad" title="Launch Text Editor">${ic("pencil", "i xs")}<span>Editor</span></button>
                </div>
                <div class="tm-dright">
                  <span class="tm-dst mono">1280×720</span>
                  <button type="button" class="tm-dapp tm-dref" title="Refresh screen">${ic("refresh-cw", "i xs")}<span>Refresh</span></button>
                  <button type="button" class="tm-dapp tm-dfloat" title="Expand into floating screen">${ic("maximize-2", "i xs")}<span>Float</span></button>
                </div>
              </div>
              <div class="tm-dstage" tabindex="0" aria-label="Isolated Linux desktop"></div>
            </div>
            <div class="tm-exitbar" hidden>
              <span>Shell session ended or frozen.</span>
              <button type="button" class="btn accent sm tm-restart">Resume shell</button>
            </div>
          </div>
          <aside class="tm-cppane" ${cpOpen ? "" : "hidden"}></aside>
        </div>
      </div>
    `;
    $(".tm-restart", hostEl).onclick = restartActiveTab;
    $$(".tm-dapp[data-app]", hostEl).forEach(b => b.onclick = async () => {
      const t = activeTab();
      if (!t || !t.instance_id || typeof tapi().TermDesktopInput !== "function") return;
      await tapi().TermDesktopInput(t.instance_id, { action: "open_app", app: b.dataset.app, no_frame: true });
      const dstage = hostEl.querySelector(".tm-dstage");
      if (dstage) dstage.focus();
    });
    const refBtn = $(".tm-dref", hostEl);
    if (refBtn) refBtn.onclick = () => paintDesktopFrame(true);
    const fltBtn = $(".tm-dfloat", hostEl);
    if (fltBtn) fltBtn.onclick = () => {
      const t = activeTab();
      if (t && t.instance_id && window.ComputerUse && ComputerUse.openFloatingPreview) {
        ComputerUse.openFloatingPreview(t.instance_id);
      }
    };
  }

  // Subscribe to live Wails PTY & instance events
  if (typeof on === "function") {
    on("term_pty", d => {
      if (!d || !d.tab_id || !d.data_b64) return;
      if (xterm && attachedTabId === d.tab_id) {
        xterm.write(b64ToBytes(d.data_b64));
      }
    });
    on("term_exit", d => {
      if (!d || !d.tab_id) return;
      const t = tabs.find(x => x.id === d.tab_id);
      if (t) t.alive = false;
      renderChrome();
    });
    on("term_dl", d => {
      if (!d || !d.id) return;
      dlProgress[d.id] = { status: d.status || "", percent: d.percent || 0, done: !!d.done, error: d.error || "" };
      if (envModal) paintEnvModal();
    });
    on("term_instances", list => {
      if (Array.isArray(list)) {
        instances = list;
        if (hostEl && hostEl.isConnected) renderChrome();
        if (envModal) paintEnvModal();
      }
    });
    on("term_checkpoints", () => {
      if (hostEl && hostEl.isConnected) refreshCheckpoints();
    });
    on("desktop_frame", fr => {
      if (!fr || !fr.ok || !fr.img_b64 || !hostEl || !hostEl.isConnected) return;
      const t = activeTab();
      if (!t || t.instance_id !== fr.instance_id || tabMode(t) === "terminal") return;
      const deskStage = hostEl.querySelector(".tm-dstage");
      if (!deskStage) return;
      lastStreamAt = Date.now();
      renderDesktopFrameResult(deskStage, t, fr);
    });
  }

  async function mount(el) {
    stopDeskPoll();
    disposeXterm();
    hostEl = el;
    buildScaffold();
    await refreshInfo();
    if (hostEl !== el || !el.isConnected) return;
    renderChrome();
    if (activeId) await applyTabLayout();
    paintCheckpoints();
  }

  window.VIEWS = window.VIEWS || {};
  window.VIEWS.terminal = el => mount(el);

  return { mount, openNewTab, openInstanceDesktop, openEnvModal, refreshCheckpoints, refreshInfo };
})();
window.ArgusTerminal = ArgusTerminal;
