// Argus Workspace Selector & Live Computer-Use Watch Card / Floating Screen (computeruse.js)
// - Composer Workspace Bar: switch between "This Computer" and any isolated Linux distro instance.
// - Live Computer-Use Watch Card in Chat: watch Argus control isolated Linux desktops (watch-only by
//   default; buttons for Expand to Floating Screen, Take over / Hand back, Stop, < > instance switcher).
// - Draggable, resizable Floating Screen window (.cu-float) with in-place zero-flicker X11 stream updates.

const ComputerUse = (() => {
  const capi = () => (window.go && window.go.main && window.go.main.App) || {};
  const ic = (name, cls = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "");

  // v0.23.1 target picker. One chip says where Argus works ("This Computer" or an instance, with its status);
  // its menu switches target, starts/stops instances and makes a new one in one click (pick a distro). Next to
  // it one button opens the Terminal for that target, and for an instance a second one opens its Desktop.
  // The same menu is reused by the Terminal's "+" (ComputerUse.openTargetMenu).
  let wsState = { workspace: "host", name: "This Computer", instance: null, instances: [], distros: [], can_isolate: false };
  let wsMenu = null;
  let creating = null;   // { distro, name, status, percent } while a new instance is being set up

  const STATE_WORD = { running: "Running", idle: "Idle", frozen: "Paused", stopped: "Stopped" };
  const stateWord = st => STATE_WORD[st] || "Stopped";
  const shortDistro = n => String(n || "").split(" ")[0];

  // Active computer-use watch / floating preview state
  let cuCard = null;
  let cuFloat = null;
  let cuFloating = false;
  let cuFloatGeom = { width: 780, left: null, top: null, sizeIdx: 1 };
  const FLOAT_PRESETS = [
    { label: "S", width: 560 },
    { label: "M", width: 780 },
    { label: "L", width: 1060 },
  ];

  let cuData = {
    instance_id: "",
    instance_name: "",
    distro_id: "",
    accent: "#3ECF8E",
    action: "",
    detail: "",
    x: 0,
    y: 0,
    img_b64: "",
    width: 1280,
    height: 720,
    state: "running",
    ram_kb: 0,
    active: false,
    taken_over: false,
  };
  let cuInstances = [];
  let cuPollTimer = 0;
  let cuStreamId = null;
  let cuLastStreamAt = 0;
  let cuCardOnScreen = true;
  let cuCardIO = null;
  let cuInlineKey = "";
  let cuFloatKey = "";

  // 0.33.1: the composer shows the same folder, in the same words, as the top bar (app.js folderShort);
  // the app's own folder (S.prefs.folder, kept current by the backend's "folder" event) wins over the
  // copy this file last fetched, which went stale and showed the home folder.
  const curFolder = () => (typeof S !== "undefined" && S && S.prefs && S.prefs.folder) || wsState.folder || "";
  const showFolder = p => (typeof folderShort === "function" ? folderShort(p) : baseFolder(p));
  const pickFolder = async () => {
    if (typeof pickWorkingFolder === "function") await pickWorkingFolder("Open a project folder");
    else if (window.FileManager) { const d = await FileManager.pickFolder({ title: "Open a project folder" }); if (d && typeof setFolder === "function") setFolder(d); }
  };
  function folderChanged(p) {
    if (p) wsState.folder = p;
    paintWorkspaceBar();
    if (wsMenu) paintWsMenu();
  }
  const fmtMB = kb => kb <= 0 ? "0 MB" : (kb < 1024 ? Math.max(1, Math.round(kb)) + " KB" : Math.round(kb / 1024) + " MB");
  const baseFolder = p => {
    const s = String(p || "").replace(/[\\/]+$/, "");
    if (!s) return "~";
    const parts = s.split(/[\\/]/).filter(Boolean);
    return parts.length ? parts[parts.length - 1] : s;
  };

  async function refreshWorkspace() {
    if (typeof capi().TermGetWorkspace === "function") {
      try {
        const res = await capi().TermGetWorkspace();
        if (res && typeof res === "object") {
          wsState = res;
          cuInstances = res.instances || [];
        }
      } catch (e) {}
    }
    paintWorkspaceBar();
    if (cuCard || cuFloat) paintPreview(false);
  }

  async function selectWorkspace(id) {
    closeWsMenu();
    if (typeof capi().TermSetWorkspace === "function") {
      try {
        const res = await capi().TermSetWorkspace(id || "host");
        if (res && typeof res === "object") {
          wsState = res;
          cuInstances = res.instances || [];
        }
      } catch (e) {}
    }
    paintWorkspaceBar();
  }

  function closeWsMenu() {
    if (wsMenu) { wsMenu.remove(); wsMenu = null; }
  }

  // "New instance": one click on a distro creates it (downloading the base once), then makes it the target.
  async function createInstance(distroID, then) {
    if (creating || typeof capi().TermInstanceCreate !== "function") return;
    const d = (wsState.distros || []).find(x => x.id === distroID) || { id: distroID, name: distroID };
    creating = { distro: distroID, name: shortDistro(d.name), status: d.installed ? "Creating…" : "Downloading…", percent: d.installed ? 60 : 3 };
    paintWorkspaceBar(); if (wsMenu) paintWsMenu();
    let res = null;
    try { res = await capi().TermInstanceCreate(distroID, ""); } catch (e) { res = { ok: false, error: String(e) }; }
    creating = null;
    if (res && res.ok && res.instance) {
      await selectWorkspace(res.instance.id);
      if (typeof toast === "function") toast(`${res.instance.name} is ready`, "ok");
      if (typeof then === "function") then(res.instance.id);
    } else {
      paintWorkspaceBar();
      if (typeof toast === "function") toast((res && res.error) || "Couldn't create the instance", "bad");
    }
    if (wsMenu) paintWsMenu();
  }

  async function setInstanceState(id, to) {
    if (typeof capi().TermInstanceSetState !== "function") return;
    await capi().TermInstanceSetState(id, to);
    await refreshWorkspace();
    if (wsMenu) paintWsMenu();
  }

  let wsMenuOpts = {};
  function openTargetMenu(anchor, opts = {}) {
    if (wsMenu) { closeWsMenu(); return; }
    wsMenuOpts = opts;
    wsMenu = h("div", "ws-menu");
    wsMenu.addEventListener("click", e => e.stopPropagation());
    document.body.append(wsMenu);
    wsMenu.__anchor = anchor;
    paintWsMenu();
    refreshWorkspace().then(() => { if (wsMenu) paintWsMenu(); });
  }
  const openWsMenu = anchor => openTargetMenu(anchor, {});

  function paintWsMenu() {
    const menu = wsMenu;
    if (!menu) return;
    const insts = wsState.instances || [];
    const curWs = wsState.workspace || "host";
    const forTab = !!wsMenuOpts.forTab;
    const folder = curFolder();
    const distros = (wsState.distros || []).filter(d => !d.built_in);
    const canIso = !!wsState.can_isolate && distros.some(d => d.available);

    menu.innerHTML = `
      <div class="ws-mhd">${forTab ? "Open a terminal on" : "Where Argus works"}</div>
      <div class="ws-mrow">
        <button type="button" class="ws-mopt${curWs === "host" && !forTab ? " on" : ""}" data-ws="host">
          <span class="ws-mico">${ic("monitor", "i sm")}</span>
          <span class="ws-mtxt"><b>This Computer</b><span>${folder ? "Your files · " + esc(showFolder(folder)) : "Your own files and apps"}</span></span>
          <span class="ws-mck">${curWs === "host" && !forTab ? ic("check", "i xs") : ""}</span>
        </button>
        ${!forTab ? `<button type="button" class="ws-mpwr" data-folder title="Change folder">${ic("folder", "i xs")}</button>` : ""}
      </div>
      ${(() => {
        // 0.25.0: a bot's own computer is listed apart, with its orb: it's where that bot works.
        const row = it => {
        const on = curWs === it.id && !forTab;
        const live = it.state === "running" || it.state === "idle";
        const sub = `${esc(shortDistro(it.distro_name))} · ${stateWord(it.state)}${live && it.ram_kb > 0 ? " · " + fmtMB(it.ram_kb) : ""}`;
        return `<div class="ws-mrow${on ? " on" : ""}">
          <button type="button" class="ws-mopt${on ? " on" : ""}" data-ws="${esc(it.id)}">
            ${it.owner && window.Bots ? `<span class="ws-borb">${Bots.orbSvg({ id: it.owner, name: it.owner_name, color: it.owner_color }, 22)}</span>` : `<span class="ws-dot ${esc(it.state)}" style="--acc:${esc(it.accent || "#3ECF8E")}"></span>`}
            <span class="ws-mtxt"><b>${esc(it.name)}</b><span>${it.owner ? esc(it.owner_name || "A bot") + " works here · " : ""}${sub}</span></span>
            <span class="ws-mck">${on ? ic("check", "i xs") : ""}</span>
          </button>
          ${!forTab ? (live
            ? `<button type="button" class="ws-mpwr" data-stop="${esc(it.id)}" title="Stop ${esc(it.name)} (closes its terminals and desktop; files stay)">${ic("square-stop", "i xs")}</button>`
            : it.state === "frozen"
              ? `<button type="button" class="ws-mpwr" data-resume="${esc(it.id)}" title="Resume ${esc(it.name)}">${ic("play", "i xs")}</button>`
              : "") : ""}
        </div>`;
      };
        const mine = insts.filter(it => !it.owner), bots = insts.filter(it => it.owner);
        return (mine.length ? `<div class="ws-msep"></div><div class="ws-mhd">Linux instances</div>${mine.map(row).join("")}` : "")
          + (bots.length ? `<div class="ws-msep"></div><div class="ws-mhd">Your bots' computers</div>${bots.map(row).join("")}` : "");
      })()}
      <div class="ws-msep"></div>
      <div class="ws-mhd">New instance</div>
      ${creating
        ? `<div class="ws-mnew busy">${ic("loader", "i xs spin")}<span>${esc(creating.name)}: ${esc(creating.status)}</span>${creating.percent ? `<i class="ws-mbar"><b style="width:${Math.max(3, creating.percent)}%"></b></i>` : ""}</div>`
        : canIso
          ? `<div class="ws-mdistros">${distros.filter(d => d.available).map(d => `
              <button type="button" class="ws-mdistro" data-new="${esc(d.id)}" title="${esc(d.name + " " + d.version)}${d.installed ? "" : " · first download ~" + d.size_mb + " MB"}">
                <b>${esc(shortDistro(d.name))}</b><span>${d.installed ? "ready" : "~" + d.size_mb + " MB"}</span>
              </button>`).join("")}</div>`
          : `<div class="ws-mnote">Linux instances need Linux with bubblewrap (<span class="mono">bwrap</span>) installed.</div>`}
      ${!forTab ? `<div class="ws-msep"></div>
      <div class="ws-mfoot">
        <button type="button" class="ws-mact" data-act="manage">${ic("settings", "i xs")}<span>Manage instances…</span></button>
      </div>` : ""}
    `;

    // Position above the anchor (composer) or below it (Terminal header), kept on screen.
    const anchor = menu.__anchor;
    if (anchor && anchor.isConnected) {
      const rect = anchor.getBoundingClientRect();
      const mw = menu.offsetWidth || 320, mh = menu.offsetHeight || 260;
      const left = Math.max(12, Math.min(window.innerWidth - mw - 12, rect.left));
      const below = rect.top < mh + 20;
      menu.style.left = left + "px";
      menu.style.top = (below ? Math.min(window.innerHeight - mh - 12, rect.bottom + 8) : Math.max(12, rect.top - mh - 8)) + "px";
    }

    $$("[data-ws]", menu).forEach(b => b.onclick = async () => {
      const id = b.dataset.ws;
      closeWsMenu();
      if (forTab) { if (wsMenuOpts.onPick) wsMenuOpts.onPick(id); return; }
      await selectWorkspace(id);
    });
    const fb = $("[data-folder]", menu);
    if (fb) fb.onclick = async () => {
      closeWsMenu();
      // 0.33.1: Argus's own file manager, like the top bar (was the system's folder dialog).
      await pickFolder();
      await selectWorkspace("host");
    };
    $$("[data-stop]", menu).forEach(b => b.onclick = () => setInstanceState(b.dataset.stop, "stopped"));
    $$("[data-resume]", menu).forEach(b => b.onclick = () => setInstanceState(b.dataset.resume, "running"));
    $$("[data-new]", menu).forEach(b => b.onclick = () => createInstance(b.dataset.new, forTab ? wsMenuOpts.onPick : null));
    const mg = $('[data-act="manage"]', menu);
    if (mg) mg.onclick = () => {
      closeWsMenu();
      openTerminalFor(wsState.workspace || "host", "terminal").then(() => {
        if (window.ArgusTerminal && ArgusTerminal.openEnvModal) ArgusTerminal.openEnvModal();
      });
    };
  }

  // Opens the Terminal view on the target's tab (creating one if needed) in "terminal" or "desktop" mode.
  async function openTerminalFor(id, mode) {
    if (window.ArgusTerminal && ArgusTerminal.openFor) return ArgusTerminal.openFor(id || "host", mode || "terminal");
    if (typeof show === "function") return show("terminal");
  }

  function paintWorkspaceBar() {
    const cwrap = document.querySelector("#composer .cwrap");
    if (!cwrap) return;
    let bar = cwrap.querySelector(".ws-bar");
    if (!bar) {
      bar = h("div", "ws-bar");
      cwrap.prepend(bar);
    }

    const inst = wsState.instance;
    const isHost = !wsState.workspace || wsState.workspace === "host" || !inst;
    const folderPath = curFolder();
    const where = isHost ? showFolder(folderPath) : stateWord(inst.state);
    const inTerminal = typeof view !== "undefined" && view === "terminal";
    const key = [isHost ? "host" : inst.id, isHost ? "" : inst.state, where, creating ? creating.status + creating.percent : "", inTerminal].join("|");
    if (bar.__key === key) return;   // v0.23.1: repaint only when something shown changed
    bar.__key = key;

    bar.innerHTML = `
      <button type="button" class="ws-btn ws-env${isHost ? "" : " iso"}" aria-haspopup="menu" title="Choose where Argus works: This Computer or a Linux instance">
        ${isHost ? ic("monitor", "i xs") : `<span class="ws-dot ${esc(inst.state)}" style="--acc:${esc(inst.accent || "#3ECF8E")}"></span>`}
        <span class="ws-lbl">${esc(isHost ? "This Computer" : inst.name)}</span>
        ${!isHost && where ? `<span class="ws-sub">${esc(where)}</span>` : ""}
        ${ic("chevron-down", "i xs")}
      </button>
      ${isHost ? `<button type="button" class="ws-btn ws-folder" title="${esc(folderPath || "~")} · change the folder ${esc(typeof BrandName !== "undefined" ? BrandName.NAME : "Argus")} works in">
        ${ic("folder", "i xs")}<span class="ws-sub mono">${esc(where)}</span>
      </button>` : ""}
      ${creating ? `<span class="ws-busy">${ic("loader", "i xs spin")}<span>Setting up ${esc(creating.name)}…</span></span>` : ""}
      <span class="ws-grow"></span>
      <button type="button" class="ws-btn ws-open" data-mode="terminal" title="Open the terminal on ${esc(isHost ? "This Computer" : inst.name)}">
        ${ic("square-terminal", "i xs")}<span>Terminal</span>
      </button>
      ${isHost ? "" : `<button type="button" class="ws-btn ws-open" data-mode="desktop" title="Open the desktop of ${esc(inst.name)}">
        ${ic("layout-grid", "i xs")}<span>Desktop</span>
      </button>`}
    `;

    $(".ws-env", bar).onclick = e => { e.stopPropagation(); openWsMenu(e.currentTarget); };
    const wf = $(".ws-folder", bar); if (wf) wf.onclick = e => { e.stopPropagation(); pickFolder(); };
    $$(".ws-open", bar).forEach(b => b.onclick = () => openTerminalFor(isHost ? "host" : inst.id, b.dataset.mode));
  }

  // ---------- Live Stream & Fallback Poll Management ----------
  function syncChatStream() {
    const visible = !document.hidden && ((cuCard && cuCard.isConnected && cuCardOnScreen) || (cuFloat && cuFloat.isConnected));
    const wantId = visible && cuData.instance_id && (cuData.active || cuData.taken_over || cuFloating)
      ? cuData.instance_id
      : "";
    if (cuStreamId && cuStreamId !== wantId) {
      if (typeof capi().TermDesktopStream === "function") {
        capi().TermDesktopStream(cuStreamId, "chat-watch", false).catch(() => {});
      }
      cuStreamId = null;
    }
    if (wantId && cuStreamId !== wantId) {
      cuStreamId = wantId;
      if (typeof capi().TermDesktopStream === "function") {
        capi().TermDesktopStream(wantId, "chat-watch", true).catch(() => {});
      }
    }
  }

  function startTakeoverPoll() {
    stopTakeoverPoll();
    cuPollTimer = setInterval(async () => {
      const visible = (cuCard && cuCard.isConnected) || (cuFloat && cuFloat.isConnected);
      if (!visible || !cuData.taken_over || !cuData.instance_id) {
        stopTakeoverPoll();
        return;
      }
      // v0.23.1: the push stream sends a frame whenever the picture changes; poll only when it isn't running
      // (was a full re-encoded frame every 1.8 s of a still screen).
      if (cuStreamId === cuData.instance_id || document.hidden) return;
      if (typeof capi().TermDesktopFrame === "function") {
        try {
          const fr = await capi().TermDesktopFrame(cuData.instance_id);
          if (fr && fr.ok && fr.img_b64) {
            cuData.img_b64 = fr.img_b64;
            cuData.ram_kb = fr.ram_kb;
            cuData.state = fr.state;
            updateWatchInPlace();
          }
        } catch (e) {}
      }
    }, 1800);
  }

  function stopTakeoverPoll() {
    if (cuPollTimer) { clearInterval(cuPollTimer); cuPollTimer = 0; }
  }

  // ---------- Inline Card & Floating Screen Helpers ----------
  function ensureWatchCard() {
    if (cuCard && cuCard.isConnected) return cuCard;
    const targetCol = (typeof current !== "undefined" && current && current.el)
      || document.querySelector("#log .col");
    if (!targetCol) return null;
    const card = h("div", "cu-card");
    targetCol.append(card);
    cuCard = card;
    // v0.23.1: a watch card scrolled out of the chat stops its stream until it is back on screen.
    cuCardOnScreen = true;
    if (typeof IntersectionObserver === "function") {
      if (cuCardIO) cuCardIO.disconnect();
      cuCardIO = new IntersectionObserver(es => {
        const on = es.some(e => e.isIntersecting);
        if (on !== cuCardOnScreen) { cuCardOnScreen = on; syncChatStream(); }
      });
      cuCardIO.observe(card);
    }
    cuInlineKey = "";
    if (typeof scrollDown === "function") scrollDown();
    return card;
  }

  function clampFloatGeom() {
    const vw = window.innerWidth || 1280;
    const vh = window.innerHeight || 720;
    const w = Math.max(400, Math.min(vw - 24, cuFloatGeom.width || 780));
    cuFloatGeom.width = w;
    const estH = Math.round(w * 9 / 16) + 120;
    if (cuFloatGeom.left === null || cuFloatGeom.top === null) {
      cuFloatGeom.left = Math.max(12, Math.round((vw - w) / 2));
      cuFloatGeom.top = Math.max(52, Math.round((vh - Math.min(vh - 40, estH)) / 2));
    } else {
      cuFloatGeom.left = Math.max(12, Math.min(vw - w - 12, cuFloatGeom.left));
      cuFloatGeom.top = Math.max(12, Math.min(vh - 72, cuFloatGeom.top));
    }
    if (cuFloat) {
      cuFloat.style.width = cuFloatGeom.width + "px";
      cuFloat.style.left = cuFloatGeom.left + "px";
      cuFloat.style.top = cuFloatGeom.top + "px";
    }
  }

  function statusBadgeHTML() {
    if (cuData.taken_over) return `<span class="cu-badge you">You have control</span>`;
    if (cuData.active) return `<span class="cu-badge live"><i class="cu-dot"></i>Argus controlling</span>`;
    return `<span class="cu-badge idle">${esc(cuData.state || "ready")} · ${fmtMB(cuData.ram_kb)}</span>`;
  }

  function navHTML(isFloat) {
    const total = cuInstances.length || 1;
    const idx = Math.max(0, cuInstances.findIndex(x => x.id === cuData.instance_id));
    const preset = FLOAT_PRESETS[cuFloatGeom.sizeIdx % FLOAT_PRESETS.length];
    return `
      <div class="cu-nav">
        <button type="button" class="rt-ib cu-prev" title="Previous instance" ${total <= 1 ? "disabled" : ""}>${ic("chevron-left", "i xs")}</button>
        <span class="cu-pos mono">${idx + 1}/${total}</span>
        <button type="button" class="rt-ib cu-next" title="Next instance" ${total <= 1 ? "disabled" : ""}>${ic("chevron-right", "i xs")}</button>
        ${isFloat
          ? `<button type="button" class="rt-ib cu-fsize mono" title="Cycle window size (${preset.label}: ${preset.width}px)">${preset.label}</button>
             <button type="button" class="rt-ib cu-collapse" title="Dock preview back into chat" aria-label="Collapse floating screen">${ic("minimize-2", "i xs")}</button>`
          : `<button type="button" class="rt-ib cu-expand" title="Expand to floating screen" aria-label="Expand to floating screen">${ic("maximize-2", "i xs")}</button>`}
      </div>
    `;
  }

  // 0.25.2: whose turn it is on this computer: the bot that owns it ("Hand back to Vega"), else Argus.
  function cuWho() {
    if (cuData.bot_name) return cuData.bot_name;
    const ins = cuInstances.find(x => x.id === cuData.instance_id);
    if (ins && ins.owner) return ins.owner_name || "the bot";
    return (window.BrandName && BrandName.NAME) || "Argus";
  }

  function buildSurfaceHTML(isFloat) {
    const active = !!cuData.active;
    const taken = !!cuData.taken_over;
    const locked = active && !taken;
    const stageInteractive = taken || (!active && isFloat);
    const total = cuInstances.length || 1;
    const idx = Math.max(0, cuInstances.findIndex(x => x.id === cuData.instance_id));

    return `
      <div class="${isFloat ? "cu-fhd" : "cu-hd"}">
        <div class="cu-title">
          <span class="ws-dot ${esc(cuData.state || "running")}" style="--acc:${esc(cuData.accent || "#3ECF8E")}"></span>
          <b>${esc(cuData.instance_name || cuData.instance_id || "Linux Desktop")}</b>
          ${statusBadgeHTML()}
        </div>
        ${navHTML(isFloat)}
      </div>

      ${isFloat && taken ? `<div class="cu-qapps">
        <button type="button" class="cu-qapp" data-qapp="lxterminal" title="Launch Terminal">${ic("square-terminal", "i xs")}<span>Terminal</span></button>
        <button type="button" class="cu-qapp" data-qapp="pcmanfm /root" title="Launch File Manager">${ic("folder", "i xs")}<span>Files</span></button>
        <button type="button" class="cu-qapp" data-qapp="mousepad" title="Launch Text Editor">${ic("pencil", "i xs")}<span>Editor</span></button>
        <button type="button" class="cu-qapp cu-qref" title="Refresh frame">${ic("refresh-cw", "i xs")}<span>Refresh</span></button>
      </div>` : ""}

      <div class="cu-stage${locked ? " locked" : stageInteractive ? " interactive" : ""}" tabindex="${stageInteractive ? "0" : "-1"}" data-pos="${idx + 1}/${total}">
        ${cuData.img_b64
          ? `<img class="cu-img" src="data:image/jpeg;base64,${cuData.img_b64}" alt="${esc(cuData.instance_name)} desktop" draggable="false">`
          : `<div class="cu-empty sub">${esc(cuData.detail || "Starting isolated virtual desktop…")}</div>`}
        ${locked ? `<div class="cu-lock" title="Watch-only while ${esc(cuWho())} is working — click Take over to interact">${ic("lock", "i xs")}<span>Watch-only · Click Take over</span></div>` : ""}
        <span class="cu-cursor" style="left:${(cuData.x / 12.8).toFixed(2)}%;top:${(cuData.y / 7.2).toFixed(2)}%;display:${(cuData.x > 0 || cuData.y > 0) && active && !taken ? "block" : "none"}"></span>
      </div>

      <div class="cu-ft">
        <span class="cu-detail">${esc(cuData.detail || "Isolated X11 desktop (1280×720)")}</span>
        <div class="cu-acts">
          <button type="button" class="btn sm ${taken ? "accent" : "line"} cu-take">
            ${ic(taken ? "play" : "hand", "i xs")}
            <span>${taken ? "Hand back to " + esc(cuWho()) : "Take over"}</span>
          </button>
          <button type="button" class="btn sm ${active ? "danger" : "ghost"} cu-stop">
            ${ic("square-stop", "i xs")}
            <span>${isFloat && !active ? "Close" : "Stop"}</span>
          </button>
          <button type="button" class="btn sm ghost cu-open">
            ${ic("external-link", "i xs")}
            <span>Open in Terminal</span>
          </button>
        </div>
      </div>
      ${isFloat ? `<div class="cu-resize" title="Drag to resize floating screen" aria-hidden="true"></div>` : ""}
    `;
  }

  function wireSurfaceControls(root, isFloat) {
    const active = !!cuData.active;
    const taken = !!cuData.taken_over;
    const stageInteractive = taken || (!active && isFloat);

    const prev = $(".cu-prev", root);
    const next = $(".cu-next", root);
    if (prev) prev.onclick = () => switchWatchInstance(-1);
    if (next) next.onclick = () => switchWatchInstance(1);

    const expandBtn = $(".cu-expand", root);
    if (expandBtn) expandBtn.onclick = () => setFloating(true);

    const collapseBtn = $(".cu-collapse", root);
    if (collapseBtn) collapseBtn.onclick = () => setFloating(false);

    const sizeBtn = $(".cu-fsize", root);
    if (sizeBtn) {
      sizeBtn.onclick = () => {
        cuFloatGeom.sizeIdx = (cuFloatGeom.sizeIdx + 1) % FLOAT_PRESETS.length;
        const p = FLOAT_PRESETS[cuFloatGeom.sizeIdx];
        cuFloatGeom.width = Math.min((window.innerWidth || 1280) - 24, p.width);
        cuFloatGeom.left = null;
        cuFloatGeom.top = null;
        clampFloatGeom();
        sizeBtn.textContent = p.label;
        sizeBtn.title = `Cycle window size (${p.label}: ${p.width}px)`;
      };
    }

    const takeBtn = $(".cu-take", root);
    if (takeBtn) {
      takeBtn.onclick = async () => {
        if (!cuData.instance_id) return;
        const nextTaken = !cuData.taken_over;
        cuData.taken_over = nextTaken;
        if (nextTaken) startTakeoverPoll(); else stopTakeoverPoll();
        paintPreview(true);
        if (nextTaken) {
          const st = $(".cu-stage", root);
          if (st) st.focus();
        }
        if (typeof capi().TermComputerUseTakeOver === "function") {
          await capi().TermComputerUseTakeOver(cuData.instance_id, nextTaken);
        }
      };
    }

    const stopBtn = $(".cu-stop", root);
    if (stopBtn) {
      stopBtn.onclick = async () => {
        const wasActive = !!cuData.active;
        stopTakeoverPoll();
        cuData.active = false;
        cuData.taken_over = false;
        if (wasActive && typeof capi().TermComputerUseStop === "function" && cuData.instance_id) {
          await capi().TermComputerUseStop(cuData.instance_id);
        }
        if (isFloat && !wasActive) {
          setFloating(false);
        } else {
          paintPreview(true);
        }
      };
    }

    const openBtn = $(".cu-open", root);
    if (openBtn) {
      openBtn.onclick = () => {
        if (window.ArgusTerminal && ArgusTerminal.openInstanceDesktop) {
          ArgusTerminal.openInstanceDesktop(cuData.instance_id);
        } else if (typeof show === "function") {
          show("terminal");
        }
      };
    }

    $$(".cu-qapp[data-qapp]", root).forEach(b => {
      b.onclick = async () => {
        if (!cuData.instance_id || typeof capi().TermDesktopInput !== "function") return;
        await capi().TermDesktopInput(cuData.instance_id, { action: "open_app", app: b.dataset.qapp, no_frame: true });
        const st = $(".cu-stage", root);
        if (st) st.focus();
      };
    });
    const qref = $(".cu-qref", root);
    if (qref) {
      qref.onclick = async () => {
        if (!cuData.instance_id || typeof capi().TermDesktopFrame !== "function") return;
        const fr = await capi().TermDesktopFrame(cuData.instance_id);
        if (fr && fr.ok && fr.img_b64) {
          cuData.img_b64 = fr.img_b64;
          updateWatchInPlace();
        }
      };
    }

    if (stageInteractive) {
      const stage = $(".cu-stage", root);
      if (stage) {
        bindDesktopEvents(stage, () => cuData.instance_id, nextFr => {
          if (nextFr && nextFr.ok && nextFr.img_b64) {
            cuData.img_b64 = nextFr.img_b64;
            updateWatchInPlace();
          }
        }, { streaming: () => cuStreamId === cuData.instance_id });
      }
    }

    if (isFloat) {
      wireFloatDragAndResize(root);
    }
  }

  function wireFloatDragAndResize(el) {
    const hd = $(".cu-fhd", el);
    if (hd) {
      hd.onpointerdown = ev => {
        if (ev.button !== 0 || ev.target.closest("button")) return;
        ev.preventDefault();
        hd.setPointerCapture(ev.pointerId);
        hd.classList.add("dragging");
        const startX = ev.clientX;
        const startY = ev.clientY;
        const origL = cuFloatGeom.left || 0;
        const origT = cuFloatGeom.top || 0;

        const onMove = mv => {
          const dx = mv.clientX - startX;
          const dy = mv.clientY - startY;
          cuFloatGeom.left = origL + dx;
          cuFloatGeom.top = origT + dy;
          clampFloatGeom();
        };
        const onUp = () => {
          hd.classList.remove("dragging");
          hd.removeEventListener("pointermove", onMove);
          hd.removeEventListener("pointerup", onUp);
          hd.removeEventListener("pointercancel", onUp);
        };
        hd.addEventListener("pointermove", onMove);
        hd.addEventListener("pointerup", onUp);
        hd.addEventListener("pointercancel", onUp);
      };
    }

    const resizer = $(".cu-resize", el);
    if (resizer) {
      resizer.onpointerdown = ev => {
        if (ev.button !== 0) return;
        ev.preventDefault();
        resizer.setPointerCapture(ev.pointerId);
        const startX = ev.clientX;
        const origW = cuFloatGeom.width || 780;

        const onMove = mv => {
          const vw = window.innerWidth || 1280;
          cuFloatGeom.width = Math.max(420, Math.min(vw - 24, origW + (mv.clientX - startX)));
          clampFloatGeom();
        };
        const onUp = () => {
          resizer.removeEventListener("pointermove", onMove);
          resizer.removeEventListener("pointerup", onUp);
          resizer.removeEventListener("pointercancel", onUp);
        };
        resizer.addEventListener("pointermove", onMove);
        resizer.addEventListener("pointerup", onUp);
        resizer.addEventListener("pointercancel", onUp);
      };
    }
  }

  function updateContainerInPlace(root) {
    if (!root) return false;
    if (cuData.img_b64) {
      const im = root.querySelector(".cu-img");
      if (!im) return false;
      im.src = "data:image/jpeg;base64," + cuData.img_b64;
    }
    const det = root.querySelector(".cu-detail");
    if (det) det.textContent = cuData.detail || "Isolated X11 desktop (1280×720)";

    const badge = root.querySelector(".cu-badge");
    if (badge) {
      const tmp = document.createElement("div");
      tmp.innerHTML = statusBadgeHTML();
      const nb = tmp.firstElementChild;
      if (nb) badge.replaceWith(nb);
    }
    const cur = root.querySelector(".cu-cursor");
    if (cur) {
      const showCur = (cuData.x > 0 || cuData.y > 0) && !!cuData.active && !cuData.taken_over;
      cur.style.display = showCur ? "block" : "none";
      if (showCur) {
        cur.style.left = (cuData.x / 12.8).toFixed(2) + "%";
        cur.style.top = (cuData.y / 7.2).toFixed(2) + "%";
      }
    }
    const posEl = root.querySelector(".cu-pos");
    if (posEl) {
      const total = cuInstances.length || 1;
      const idx = Math.max(0, cuInstances.findIndex(x => x.id === cuData.instance_id));
      posEl.textContent = `${idx + 1}/${total}`;
    }
    return true;
  }

  function updateWatchInPlace() {
    if (cuFloating && cuFloat && cuFloat.isConnected) {
      if (!updateContainerInPlace(cuFloat)) paintPreview(true);
    }
    if (cuCard && cuCard.isConnected) {
      if (cuFloating) {
        const badge = cuCard.querySelector(".cu-badge");
        if (badge) {
          const tmp = document.createElement("div");
          tmp.innerHTML = statusBadgeHTML();
          if (tmp.firstElementChild) badge.replaceWith(tmp.firstElementChild);
        }
      } else if (!updateContainerInPlace(cuCard)) {
        paintPreview(true);
      }
    }
  }

  async function switchWatchInstance(dir) {
    await refreshWorkspace();
    if (!cuInstances.length) return;
    let idx = cuInstances.findIndex(x => x.id === cuData.instance_id);
    if (idx < 0) idx = 0;
    const nextIdx = (idx + dir + cuInstances.length) % cuInstances.length;
    const nextInst = cuInstances[nextIdx];
    cuData.instance_id = nextInst.id;
    cuData.instance_name = nextInst.name;
    cuData.distro_id = nextInst.distro_id;
    cuData.accent = nextInst.accent;
    cuData.state = nextInst.state;
    cuData.ram_kb = nextInst.ram_kb;
    cuData.taken_over = cuFloating && !cuData.active;
    cuData.img_b64 = "";

    if (typeof capi().TermDesktopFrame === "function") {
      let fr = await capi().TermDesktopFrame(nextInst.id);
      if ((!fr || !fr.ok) && nextInst.state !== "frozen" && typeof capi().TermDesktopStart === "function") {
        fr = await capi().TermDesktopStart(nextInst.id);
      }
      if (fr && fr.img_b64) cuData.img_b64 = fr.img_b64;
      cuData.detail = fr && fr.ok ? "Viewing " + nextInst.name : (fr && fr.error) || "Desktop idle";
    }
    syncChatStream();
    paintPreview(true);
  }

  function setFloating(onOff) {
    cuFloating = !!onOff;
    if (!cuFloating && cuFloat) {
      cuFloat.remove();
      cuFloat = null;
      cuFloatKey = "";
    }
    paintPreview(true);
    syncChatStream();
  }

  async function openFloatingPreview(instanceID) {
    await refreshWorkspace();
    const target = cuInstances.find(x => x.id === instanceID) || cuInstances[0];
    if (!target) {
      if (typeof toast === "function") toast("Create a Linux instance in Terminal first.", "bad");
      return;
    }
    cuData.instance_id = target.id;
    cuData.instance_name = target.name;
    cuData.distro_id = target.distro_id;
    cuData.accent = target.accent;
    cuData.state = target.state;
    cuData.ram_kb = target.ram_kb;
    if (!cuData.active) cuData.taken_over = true;
    if (typeof capi().TermDesktopFrame === "function") {
      let fr = await capi().TermDesktopFrame(target.id);
      if ((!fr || !fr.ok) && target.state !== "frozen" && typeof capi().TermDesktopStart === "function") {
        fr = await capi().TermDesktopStart(target.id);
      }
      if (fr && fr.img_b64) {
        cuData.img_b64 = fr.img_b64;
        cuData.detail = "Connected to " + target.name;
      }
    }
    cuFloating = true;
    if (cuData.taken_over) startTakeoverPoll();
    paintPreview(true);
    syncChatStream();
  }

  function paintPreview(forceRender = false) {
    const active = !!cuData.active;
    const taken = !!cuData.taken_over;
    const hasImg = cuData.img_b64 ? "1" : "0";
    const structKey = `${cuFloating ? "F" : "C"}:${cuData.instance_id}:${active ? 1 : 0}:${taken ? 1 : 0}:${hasImg}`;

    // Paint or dock inline card if present or if invoked via chat computer-use
    if (cuCard && cuCard.isConnected) {
      if (cuFloating) {
        const poppedKey = `P:${cuData.instance_id}:${active ? 1 : 0}:${taken ? 1 : 0}`;
        if (forceRender || cuInlineKey !== poppedKey) {
          cuInlineKey = poppedKey;
          cuCard.className = "cu-card popped";
          cuCard.innerHTML = `
            <div class="cu-hd cu-popbar">
              <div class="cu-title">
                <span class="ws-dot ${esc(cuData.state || "running")}" style="--acc:${esc(cuData.accent || "#3ECF8E")}"></span>
                <b>${esc(cuData.instance_name || cuData.instance_id || "Linux Desktop")}</b>
                ${statusBadgeHTML()}
                <span class="sub small">Expanded to floating screen</span>
              </div>
              <button type="button" class="btn sm line cu-dock-inline">${ic("minimize-2", "i xs")}<span>Dock back</span></button>
            </div>
          `;
          $(".cu-dock-inline", cuCard).onclick = () => setFloating(false);
        }
      } else {
        cuCard.className = "cu-card";
        if (!forceRender && cuInlineKey === structKey && updateContainerInPlace(cuCard)) {
          // Updated cleanly in-place
        } else {
          cuInlineKey = structKey;
          cuCard.innerHTML = buildSurfaceHTML(false);
          wireSurfaceControls(cuCard, false);
          if (typeof scrollDown === "function") {
            requestAnimationFrame(() => {
              scrollDown(true);
              const im = cuCard.querySelector(".cu-img");
              if (im && !im.complete) im.onload = () => scrollDown(true);
            });
          }
        }
      }
    }

    // Paint floating screen overlay when expanded
    if (cuFloating) {
      if (!cuFloat || !cuFloat.isConnected) {
        cuFloat = h("div", "cu-float");
        cuFloat.setAttribute("role", "dialog");
        cuFloat.setAttribute("aria-label", "Floating isolated virtual desktop");
        document.body.append(cuFloat);
        cuFloatKey = "";
      }
      clampFloatGeom();
      if (!forceRender && cuFloatKey === structKey && updateContainerInPlace(cuFloat)) {
        // Updated cleanly in-place
      } else {
        cuFloatKey = structKey;
        cuFloat.innerHTML = buildSurfaceHTML(true);
        wireSurfaceControls(cuFloat, true);
      }
    } else if (cuFloat) {
      cuFloat.remove();
      cuFloat = null;
      cuFloatKey = "";
    }
    syncChatStream();
  }

  // ---------- Shared Zero-Lag Interactive Event Binding ----------
  // Used by BOTH the Chat watch card / floating screen (on Take over) AND Terminal Desktop tab.
  function bindDesktopEvents(stage, getInstID, onFrame, opts = {}) {
    // v0.24.1: map to the drawn picture, not the <img> box. With object-fit: contain the box includes the
    // letterbox bars, so clicks landed off by the bar's size (small targets like a window's X were missed).
    const mapXY = ev => {
      const img = stage.querySelector("img") || stage;
      let r = img.getBoundingClientRect();
      let left = r.left, top = r.top, w = r.width, h = r.height;
      if (img.tagName === "IMG" && getComputedStyle(img).objectFit === "contain") {
        const scale = Math.min(w / 1280, h / 720);
        const dw = 1280 * scale, dh = 720 * scale;
        left += (w - dw) / 2; top += (h - dh) / 2; w = dw; h = dh;
      }
      const x = Math.max(0, Math.min(1279, Math.round(((ev.clientX - left) / Math.max(1, w)) * 1280)));
      const y = Math.max(0, Math.min(719, Math.round(((ev.clientY - top) / Math.max(1, h)) * 720)));
      return { x, y };
    };
    const useNoFrame = () => typeof opts.streaming === "function" ? !!opts.streaming() : !!opts.streaming;

    let dragging = false;
    let dragPtrId = null;
    let lastMoveAt = 0;
    let lastWheelAt = 0;
    let sendChain = Promise.resolve();
    let typeBuf = "";
    let typeTimer = 0;

    const enqueueSend = req => {
      if (typeof opts.locked === "function" && opts.locked()) return Promise.resolve(); // 0.25.1: a bot is driving; Take over first
      const id = getInstID();
      if (!id || typeof capi().TermDesktopInput !== "function") return Promise.resolve();
      const payload = useNoFrame() ? Object.assign({}, req, { no_frame: true }) : req;
      sendChain = sendChain.then(async () => {
        try {
          const fr = await capi().TermDesktopInput(id, payload);
          if (!payload.no_frame && onFrame) onFrame(fr);
        } catch (e) {}
      });
      return sendChain;
    };

    const flushType = () => {
      if (typeTimer) { clearTimeout(typeTimer); typeTimer = 0; }
      if (!typeBuf) return;
      const chunk = typeBuf;
      typeBuf = "";
      enqueueSend({ action: "type", text: chunk });
    };

    const sendQueued = req => {
      flushType();
      return enqueueSend(req);
    };

    // v0.24.1: a double click must reach the desktop, never select the picture (the blue wash over everything).
    stage.onselectstart = ev => ev.preventDefault();
    stage.ondragstart = ev => ev.preventDefault();
    stage.onpointerdown = ev => {
      if (ev.button !== 0) return;
      ev.preventDefault();
      stage.focus();
      try { stage.setPointerCapture(ev.pointerId); dragPtrId = ev.pointerId; } catch (e) {}
      dragging = true;
      const p = mapXY(ev);
      sendQueued({ action: "mousedown", x: p.x, y: p.y });
    };
    stage.onpointermove = ev => {
      if (!dragging) return;
      const now = Date.now();
      if (now - lastMoveAt < 45) return;
      lastMoveAt = now;
      const p = mapXY(ev);
      enqueueSend({ action: "move", x: p.x, y: p.y });
    };
    const endDrag = ev => {
      if (!dragging) return;
      dragging = false;
      if (dragPtrId !== null) {
        try { stage.releasePointerCapture(dragPtrId); } catch (e) {}
        dragPtrId = null;
      }
      const p = mapXY(ev);
      enqueueSend({ action: "mouseup", x: p.x, y: p.y });
    };
    stage.onpointerup = endDrag;
    stage.onpointercancel = endDrag;
    stage.onclick = null;
    stage.ondblclick = ev => { ev.preventDefault(); try { const sel = window.getSelection && window.getSelection(); if (sel && sel.removeAllRanges) sel.removeAllRanges(); } catch (e) {} };

    stage.oncontextmenu = ev => {
      ev.preventDefault();
      stage.focus();
      const p = mapXY(ev);
      sendQueued({ action: "right_click", x: p.x, y: p.y });
    };

    stage.onwheel = ev => {
      ev.preventDefault();
      const now = Date.now();
      if (now - lastWheelAt < 55) return;
      lastWheelAt = now;
      const p = mapXY(ev);
      sendQueued({ action: "scroll", x: p.x, y: p.y, delta: ev.deltaY > 0 ? 3 : -3 });
    };

    stage.onpaste = ev => {
      const txt = ev.clipboardData && ev.clipboardData.getData("text");
      if (txt) {
        ev.preventDefault();
        sendQueued({ action: "type", text: txt });
      }
    };

    stage.onkeydown = ev => {
      if (ev.key === "Shift" || ev.key === "Control" || ev.key === "Alt" || ev.key === "Meta") return;
      ev.preventDefault();
      if (ev.ctrlKey && ev.shiftKey && (ev.key === "V" || ev.key === "v")) {
        flushType();
        if (navigator.clipboard && navigator.clipboard.readText) {
          navigator.clipboard.readText().then(txt => { if (txt) enqueueSend({ action: "type", text: txt }); }).catch(() => {});
        }
        return;
      }
      if (ev.key.length === 1 && !ev.ctrlKey && !ev.altKey && !ev.metaKey) {
        typeBuf += ev.key;
        if (typeBuf.length >= 24) {
          flushType();
        } else if (!typeTimer) {
          typeTimer = setTimeout(flushType, 22);
        }
      } else {
        const keyMap = {
          Enter: "Return",
          ArrowUp: "Up",
          ArrowDown: "Down",
          ArrowLeft: "Left",
          ArrowRight: "Right",
          Escape: "Escape",
          Backspace: "BackSpace",
          Tab: "Tab",
          Delete: "Delete",
          Home: "Home",
          End: "End",
          PageUp: "Page_Up",
          PageDown: "Page_Down",
          " ": "space",
        };
        let k = keyMap[ev.key] || ev.key;
        const mods = [];
        if (ev.ctrlKey) mods.push("ctrl");
        if (ev.altKey) mods.push("alt");
        if (mods.length) k = mods.join("+") + "+" + (k.length === 1 ? k.toLowerCase() : k);
        sendQueued({ action: "key", key: k });
      }
    };
  }

  function showWatchPreview(d) {
    cuData = Object.assign({}, cuData, d || {});
    ensureWatchCard();
    if (cuData.taken_over) startTakeoverPoll(); else stopTakeoverPoll();
    paintPreview(false);
  }

  function install() {
    const v = document.getElementById("view");
    let raf = 0;
    const schedule = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; paintWorkspaceBar(); syncChatStream(); }); };
    if (v && typeof MutationObserver === "function") {
      new MutationObserver(schedule).observe(v, { childList: true });
    }
    document.addEventListener("click", e => {
      if (wsMenu && !e.target.closest(".ws-menu") && !e.target.closest(".ws-btn, .tm-tadd")) closeWsMenu();
    });
    window.addEventListener("resize", () => { if (cuFloating) clampFloatGeom(); });
    document.addEventListener("visibilitychange", () => syncChatStream()); // v0.23.1: no frames while hidden
    if (typeof on === "function") {
      on("workspace_changed", r => { if (r) { wsState = r; cuInstances = r.instances || []; paintWorkspaceBar(); } });
      on("term_instances", list => {
        if (Array.isArray(list)) {
          wsState.instances = list;
          cuInstances = list;
          if (wsState.workspace && wsState.workspace !== "host") {
            wsState.instance = list.find(x => x.id === wsState.workspace) || null;
          }
          paintWorkspaceBar();
        }
      });
      on("term_dl", d => {
        if (!d || !creating || d.id !== creating.distro) return;
        if (d.status) creating.status = d.status;
        if (d.percent) creating.percent = d.percent;
        paintWorkspaceBar();
        if (wsMenu) paintWsMenu();
      });
      on("computer_use", d => {
        if (!d) return;
        if (d.bot) { // 0.25.0: a bot's own desktop shows on its thread (0.25.1: and the Terminal's owner line updates)
          if (window.Bots && Bots.desktop) Bots.desktop(d);
          if (window.ArgusTerminal && ArgusTerminal.ownerChanged) ArgusTerminal.ownerChanged(d.instance_id);
          return;
        }
        showWatchPreview(d);
      });
      on("desktop_frame", fr => {
        if (!fr || !fr.ok || !fr.img_b64 || fr.instance_id !== cuData.instance_id) return;
        const visible = (cuCard && cuCard.isConnected) || (cuFloat && cuFloat.isConnected);
        if (!visible) return;
        cuLastStreamAt = Date.now();
        cuData.img_b64 = fr.img_b64;
        cuData.ram_kb = fr.ram_kb;
        cuData.state = fr.state;
        updateWatchInPlace();
      });
    }
    setTimeout(() => { refreshWorkspace(); }, 450);
  }

  install();
  return {
    refreshWorkspace,
    selectWorkspace,
    openTargetMenu,
    openTerminalFor,
    createInstance,
    get target() { return wsState.workspace || "host"; },
    paintWorkspaceBar,
    folderChanged,
    showWatchPreview,
    openFloatingPreview,
    setFloating,
    bindDesktopEvents,
  };
})();
window.ComputerUse = ComputerUse;
