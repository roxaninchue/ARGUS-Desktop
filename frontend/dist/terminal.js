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
  // 0.24.4: the user's terminal theme (TermThemes, palette button in the bar); Argus's own by default.
  const currentTheme = () => (window.TermThemes ? TermThemes.xterm() : (isDark() ? DARK_THEME : LIGHT_THEME));
  function paintThemeBg() {
    const t = window.TermThemes ? TermThemes.current() : null;
    const col = hostEl && hostEl.querySelector(".tm-col");
    if (!col) return;
    if (t) { col.style.setProperty("--tm-bg", t.background); col.style.setProperty("--tm-fg", t.foreground); col.classList.toggle("tm-lightbg", !t.dark); }
  }

  function b64ToBytes(b64) {
    if (!b64) return new Uint8Array(0);
    const bin = atob(b64);
    const out = new Uint8Array(bin.length);
    for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
    return out;
  }
  // Dec 2026: the output plumbing shared by the Terminal's xterm and a computer shown in a chat (embed below).
  // seqBytes drops what a viewer already wrote (term_pty carries seq = bytes produced so far); joinChunks makes one
  // write out of a frame's worth of events.
  function seqBytes(d, seen) {
    let bytes = b64ToBytes(d.data_b64);
    const seq = typeof d.seq === "number" ? d.seq : 0;
    if (seq) {
      const start = seq - bytes.length;
      if (seq <= seen) return { bytes: null, seen };                      // fully inside what we have
      if (start < seen) bytes = bytes.subarray(seen - start);             // overlaps the snapshot's tail
      seen = seq;
    }
    return { bytes: bytes.length ? bytes : null, seen };
  }
  function joinChunks(parts) {
    if (parts.length === 1) return parts[0];
    let n = 0; for (const p of parts) n += p.length;
    const all = new Uint8Array(n);
    let o = 0; for (const p of parts) { all.set(p, o); o += p.length; }
    return all;
  }
  const reduceMotion = () => document.documentElement.classList.contains("reduce-motion")
    || !!(window.matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches);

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
  let devProgress = {};   // background dev tools installs, keyed by instance id or distro id
  let hostEl = null;
  const embeds = new Set();  // Dec 2026: computers shown in a chat (embed), fed by the same events as the Terminal
  let appSplit = null;       // the Terminal's Both splitter

  // Per-tab view mode for Linux distro instances ("terminal" | "desktop" | "split")
  let viewModes = {};
  let deskTimer = 0;
  let owners = {};          // 0.25.1: instance id -> TermOwnerState (a bot's own computer: whose, who has control)
  let deskBusy = null;      // v0.24.1: the paint in flight (a Promise), shared by callers instead of dropping them
  let deskAgain = false;    // a paint was asked for while one ran: paint once more when it ends
  let deskBoot = {};        // instance id -> { step, pct, msg, at } from desktop_boot events (the loading screen)
  let frameQ = null;        // newest streamed frame not drawn yet; drawn once per animation frame
  let frameRaf = 0;
  let streamInstId = null;
  let lastStreamAt = 0;

  // Live xterm instance
  let xterm = null;
  let fitAddon = null;
  let resizeObs = null;
  let attachedTabId = null;

  // v0.23.1: output plumbing. Go sends one term_pty event per ~12 ms batch tagged with seq (bytes produced so far).
  // We queue decoded chunks and write them to xterm once per animation frame; while a snapshot is loading we hold
  // events and afterwards drop the bytes the snapshot already contains (no doubled or missing lines on reattach).
  let outQ = [];          // Uint8Array chunks waiting for the next frame
  let outRaf = 0;
  let seenSeq = 0;        // bytes of the attached tab already written
  let attaching = false;  // snapshot in flight: hold events in holdQ
  let holdQ = [];
  let lastSize = "";      // "cols x rows" last sent to Go
  let resizeTimer = 0;
  let deskStreamOK = false;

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

  if (window.TermThemes) TermThemes.onChange(() => { if (xterm) xterm.options.theme = currentTheme(); paintThemeBg(); embeds.forEach(e => e.theme()); });
  else new MutationObserver(() => {
    if (xterm) xterm.options.theme = currentTheme();
  }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });

  // ---------- Input: in order, and pastes made safe ----------
  // 0.24.4: every Wails call runs on its own goroutine, so two quick TermInput calls could reach the
  // shell out of order (a paste waiting on its auto-checkpoint, then the Enter typed after it, arrived
  // Enter first: the shell ran half a paste and echoed the rest, "^[[201~" and all). One call is in
  // flight at a time; what's typed meanwhile goes in the next call, in order.
  const inQ = {};   // tab id -> { busy, buf, cp }
  function sendInput(tabId, data) {
    if (!data || typeof tapi().TermInput !== "function") return;
    const q = inQ[tabId] || (inQ[tabId] = { busy: false, buf: "" });
    q.buf += data;
    if (q.busy) return;
    const pump = async () => {
      q.busy = true;
      while (q.buf) {
        const chunk = q.buf; q.buf = "";
        try { await tapi().TermInput(tabId, chunk, autoCp); } catch (e) {}
      }
      q.busy = false;
    };
    pump();
  }
  // Clipboard text as the terminal should get it: one kind of line break, no control characters
  // (a copied ESC[201~ would end the paste early and run the rest), no trailing newline (so a
  // multi-line paste waits for your Enter in shells that support bracketed paste).
  function cleanPaste(txt) {
    return String(txt || "")
      .replace(/\r\n?/g, "\n")
      .replace(/\x1b\[[0-9;?]*[ -\/]*[@-~]/g, "")   // CSI sequences, e.g. ESC[201~
      .replace(/\x1b[\]P^_][\s\S]*?(\x07|\x1b\\)/g, "") // OSC/DCS strings
      .replace(/[\x00-\x08\x0b-\x1f\x7f]/g, "")
      .replace(/\n+$/, "");
  }
  function pasteInto(txt) {
    const clean = cleanPaste(txt);
    if (!clean || !xterm) return;
    // xterm wraps it in ESC[200~ … ESC[201~ when the shell asked for bracketed paste, turns line
    // breaks into Enter, and hands it to onData as one piece.
    xterm.paste(clean);
  }
  async function pasteFromClipboard() {
    let txt = "";
    try { if (navigator.clipboard && navigator.clipboard.readText) txt = await navigator.clipboard.readText(); } catch (e) {}
    if (!txt && window.runtime && typeof window.runtime.ClipboardGetText === "function") { try { txt = await window.runtime.ClipboardGetText(); } catch (e) {} }
    pasteInto(txt);
  }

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

  async function openNewTab(envOrInstID = "host", desiredMode = "terminal", fresh = false) {
    const { cols, rows } = estimateColsRows();
    const cwd = envOrInstID === "host"
      ? ((typeof S !== "undefined" && S && S.prefs && S.prefs.folder) || (info && info.default_cwd) || "")
      : "";
    let t;
    if (fresh && typeof tapi().TermOpenTab === "function") {
      t = await tapi().TermOpenTab(envOrInstID, cwd, cols, rows, true);   // v0.23.1: another shell on the same target
    } else if (typeof tapi().TermOpen === "function") {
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
    syncTargetTo(t);
    await refreshInfo();
    renderChrome();
    await applyTabLayout();
    refreshCheckpoints();
  }

  async function openInstanceDesktop(instanceID) {
    return openFor(instanceID, "desktop");
  }

  // v0.23.1: the one entry point the composer uses. Shows the Terminal view and focuses the target's tab (opening
  // one if it has none) in the asked mode. "host" = This Computer.
  async function openFor(target = "host", mode = "terminal") {
    // 0.24.5: a terminal already on screen (full, or in the side pane) is used where it is; otherwise it opens in
    // the side pane beside the chat (full in a narrow window).
    const onScreen = hostEl && hostEl.isConnected && ((typeof view !== "undefined" && view === "terminal") || (window.Dock && Dock.kind === "terminal"));
    if (typeof show === "function" && !onScreen) {
      if (window.Dock && Dock.roomy()) await Dock.open("terminal"); else await show("terminal");
      for (let i = 0; i < 20 && !(hostEl && hostEl.isConnected && tabs.length); i++) await new Promise(r => setTimeout(r, 30));
    }
    const isHost = !target || target === "host";
    const tab = tabs.find(t => isHost ? !t.instance_id : t.instance_id === target);
    if (tab) {
      activeId = tab.id;
      if (tab.instance_id) viewModes[tab.id] = mode === "split" ? "split" : mode === "desktop" ? (tabMode(tab) === "split" ? "split" : "desktop") : (tabMode(tab) === "desktop" ? "terminal" : tabMode(tab));
      if (!tab.alive && tabMode(tab) !== "desktop") {
        // v0.24.1: replace the ended tab instead of piling up "Alpine #1" tabs every time it is reopened.
        const dead = tab.id;
        await openNewTab(tab.instance_id || "host", tabMode(tab));
        if (activeId !== dead && tabs.some(t => t.id === dead)) {
          tabs = tabs.filter(t => t.id !== dead);
          if (typeof tapi().TermClose === "function") tapi().TermClose(dead).catch(() => {});
          renderChrome();
        }
        return;
      }
      renderChrome();
      await applyTabLayout();
      refreshCheckpoints();
      return;
    }
    await openNewTab(isHost ? "host" : target, isHost ? "terminal" : mode);
  }

  // Selecting a tab makes it Argus's target too, so the agent works where you are looking.
  function syncTargetTo(tab) {
    if (!tab || !window.ComputerUse || !ComputerUse.selectWorkspace) return;
    // 0.25.1: watching a bot's computer doesn't make it Argus's target: it's the bot's.
    if (tab.owner || (tab.instance_id && instOwner(tab.instance_id))) return;
    const want = tab.instance_id || "host";
    if (ComputerUse.target !== want) ComputerUse.selectWorkspace(want);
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
    if (outRaf) { cancelAnimationFrame(outRaf); outRaf = 0; }
    if (resizeTimer) { clearTimeout(resizeTimer); resizeTimer = 0; }
    outQ = []; holdQ = []; attaching = false; seenSeq = 0; lastSize = "";
    // Disposed a tick later: xterm's viewport syncs its scroll area on a timer set when it opened, and a terminal
    // disposed before that ran threw "reading 'dimensions'" (opening a tab in Desktop mode attached, then dropped it).
    if (xterm) { const old = xterm; xterm = null; setTimeout(() => { try { old.dispose(); } catch (e) {} }, 0); }
    fitAddon = null;
    attachedTabId = null;
  }

  // v0.23.1: fit locally at once (cheap), tell the PTY only when cols/rows really changed and the drag has
  // settled for 120 ms (was one TermResize IPC per animation frame while resizing the window).
  function fitAndResize() {
    if (!xterm || !fitAddon || !attachedTabId) return;
    try {
      const wasBottom = xterm.buffer.active.viewportY >= xterm.buffer.active.baseY;
      fitAddon.fit();
      if (wasBottom) xterm.scrollToBottom();
    } catch (e) { return; }
    const size = xterm.cols + "x" + xterm.rows;
    if (size === lastSize || xterm.cols <= 10 || xterm.rows <= 3) return;
    if (resizeTimer) clearTimeout(resizeTimer);
    const tabId = attachedTabId;
    resizeTimer = setTimeout(() => {
      resizeTimer = 0;
      if (!xterm || attachedTabId !== tabId) return;
      lastSize = xterm.cols + "x" + xterm.rows;
      if (typeof tapi().TermResize === "function") tapi().TermResize(tabId, xterm.cols, xterm.rows);
    }, lastSize ? 120 : 0);
  }

  // Queue one term_pty event, trimming what was already written (seq), and paint on the next frame.
  function takeOutput(d) {
    const r = seqBytes(d, seenSeq);
    seenSeq = r.seen;
    if (!r.bytes) return;
    outQ.push(r.bytes);
    if (!outRaf) outRaf = requestAnimationFrame(flushOutput);
  }

  function flushOutput() {
    outRaf = 0;
    if (!xterm || !outQ.length) { outQ = []; return; }
    const parts = outQ; outQ = [];
    xterm.write(joinChunks(parts));   // one parse + one render per frame, however many events arrived
  }

  // perf (Dec 2026): xterm.js and its addons (about 385 KB) load when a terminal is first shown, not with
  // the page; they used to be parsed at every launch. Fetched quietly a few seconds after start-up too.
  let xtermLoading = null;
  function loadXterm() {
    if (window.Terminal) return Promise.resolve();
    if (xtermLoading) return xtermLoading;
    const one = src => new Promise(res => {
      const sc = document.createElement("script");
      sc.src = src; sc.async = false; // keep the order: the addons after xterm
      sc.onload = sc.onerror = () => res();
      document.head.append(sc);
    });
    const files = ["vendor/xterm/xterm.js", "vendor/xterm/addon-fit.js"];
    if (!("WebglAddon" in window)) files.push("vendor/xterm/addon-webgl.js"); // something set it already (tests turn it off)
    xtermLoading = Promise.all(files.map(one));
    return xtermLoading;
  }
  window.addEventListener("load", () => setTimeout(() => {
    const go = () => loadXterm();
    if (window.requestIdleCallback) requestIdleCallback(go, { timeout: 5000 }); else go();
  }, 4000));

  // One xterm as Argus draws it (font, theme, the GPU renderer), opened in host. Used by the Terminal and by a
  // computer shown in a chat, so both look and perform the same.
  function newXterm(host, size, extra) {
    const xt = new window.Terminal(Object.assign({
      fontFamily: "'ArgusNerdMono', 'JetBrainsMono Nerd Font', 'Symbols Nerd Font Mono', 'Noto Sans Mono', monospace",
      fontSize: size,
      lineHeight: 1.24,
      letterSpacing: 0,
      cursorBlink: true,
      cursorStyle: "bar",
      scrollback: 4000,           // v0.23.1: ~4k lines is plenty on screen; Go keeps the last 128 KB for reattach
      smoothScrollDuration: 0,
      allowProposedApi: true,
      theme: currentTheme(),
    }, extra || {}));
    const FitCtor = window.FitAddon && window.FitAddon.FitAddon;
    let fit = null;
    if (FitCtor) { fit = new FitCtor(); xt.loadAddon(fit); }
    xt.open(host);
    // v0.24.1: draw on the GPU (xterm's WebGL renderer) instead of thousands of DOM spans: far less CPU and
    // smoother scrolling during big outputs. Falls back to the DOM renderer if WebGL is missing or its context is lost.
    if (window.WebglAddon && window.WebglAddon.WebglAddon && !(typeof S !== "undefined" && S && S.prefs && S.prefs.low_data)) {
      try {
        const gl = new window.WebglAddon.WebglAddon();
        gl.onContextLoss(() => { try { gl.dispose(); } catch (e) {} });
        xt.loadAddon(gl);
      } catch (e) {}
    }
    return { xt, fit };
  }

  let attachGen = 0;
  async function attachXterm(tabId) {
    if (!hostEl) return;
    const stage = hostEl.querySelector(".tm-stage");
    const host = hostEl.querySelector(".tm-xterm-host");
    if (!stage || !host) return;
    // Dec 2026 ("Still slow"): one open built the terminal four times (the first tab, the mount, a second mount, the
    // composer's openFor), each with a new WebGL context, a font wait and a snapshot: about 11 s and a black/grey
    // flicker on a machine drawing in software. A terminal already showing this tab in this window is kept.
    if (xterm && attachedTabId === tabId && xterm.element && host.contains(xterm.element)) {
      fitAndResize();
      return;
    }

    disposeXterm();
    host.innerHTML = "";
    attachedTabId = tabId;

    await loadXterm();
    if (!hostEl) return;
    const TermCtor = window.Terminal;
    const FitCtor = window.FitAddon && window.FitAddon.FitAddon;
    if (!TermCtor) {
      host.innerHTML = `<div class="tm-loading sub">Terminal engine failed to load.</div>`;
      return;
    }

    // 0.24.4: two attaches can overlap (the font load is awaited); only the newest one builds its
    // terminal, so an empty second xterm never sits on top of the live one.
    const gen = ++attachGen;
    if (document.fonts && document.fonts.load) {
      try { await document.fonts.load(`${fontSize}px ArgusNerdMono`); } catch (e) {}
    }
    if (gen !== attachGen) return;
    disposeXterm();
    host.innerHTML = "";
    attachedTabId = tabId;

    ({ xt: xterm, fit: fitAddon } = newXterm(host, fontSize));
    paintThemeBg();

    xterm.attachCustomKeyEventHandler(ev => {
      if (ev.type === "keydown" && ev.ctrlKey && ev.shiftKey && (ev.key === "C" || ev.key === "c")) {
        const sel = xterm.getSelection();
        if (sel && navigator.clipboard) navigator.clipboard.writeText(sel).catch(() => {});
        return false;
      }
      if (ev.type === "keydown" && ((ev.ctrlKey && ev.shiftKey && (ev.key === "V" || ev.key === "v")) || (ev.shiftKey && ev.key === "Insert"))) {
        ev.preventDefault();
        pasteFromClipboard();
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
      sendInput(tabId, data);
    });
    // A paste from the menu or Ctrl+V: cleaned first, then the same path as Ctrl+Shift+V.
    host.addEventListener("paste", ev => {
      const txt = ev.clipboardData && ev.clipboardData.getData("text/plain");
      ev.preventDefault(); ev.stopImmediatePropagation();
      pasteInto(txt);
    }, true);

    if (typeof tapi().TermSnapshot === "function") {
      attaching = true; holdQ = []; seenSeq = 0;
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
        seenSeq = (snap && snap.seq) || 0;
      } catch (e) {}
      attaching = false;
      const held = holdQ; holdQ = [];
      held.forEach(takeOutput);   // events that raced the snapshot: only their new bytes are written
    }

    let raf = 0, settle = 0, lastFit = 0;
    // perf (Dec 2026): while a splitter is being dragged, the terminal refits once the drag pauses (or ends) instead
    // of every frame. Each fit re-measures the font grid and repaints every row, and that was most of the stutter
    // when the terminal sits beside the chat.
    const sizing = () => document.body.classList.contains("pg-sizing") || document.body.classList.contains("pg-sizing2");
    resizeObs = new ResizeObserver(() => {
      if (sizing()) { clearTimeout(settle); settle = setTimeout(() => { settle = 0; fitAndResize(); }, 90); return; }
      // The Both splitter (tm-sizing): refit on animation frames, at most ~12 a second, so the text follows the
      // handle without repainting every row on every frame; once more when the drag settles.
      if (document.body.classList.contains("tm-sizing")) {
        clearTimeout(settle); settle = setTimeout(() => { settle = 0; fitAndResize(); }, 90);
        if (raf || performance.now() - lastFit < 80) return;
        raf = requestAnimationFrame(() => { raf = 0; lastFit = performance.now(); fitAndResize(); });
        return;
      }
      if (raf) return;
      raf = requestAnimationFrame(() => { raf = 0; fitAndResize(); });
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
  // v0.23.1: the pane streams only while it is on screen (view mounted, window visible, mode not "terminal").
  // Go pushes a frame only when the picture changed and slows to 1 s checks when it is still, so there is no
  // fallback polling while the stream runs (it used to re-fetch a full frame every 2.5 s of a still screen).
  function startDeskStream(instId) {
    if (!instId || streamInstId === instId) return;
    stopDeskStream();
    streamInstId = instId;
    deskStreamOK = false;
    if (typeof tapi().TermDesktopStream === "function") {
      Promise.resolve(tapi().TermDesktopStream(instId, "term-pane", true))
        .then(r => { deskStreamOK = !!(r && r.ok); })
        .catch(() => { deskStreamOK = false; });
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

  // v0.24.1: the loading screen. A desktop-shaped skeleton with a moving progress bar, the step Go reports
  // (desktop_boot events) and a clock, so a first start that installs packages never looks frozen.
  const BOOT_STEPS = [["packages", "Installing the desktop"], ["display", "Starting the display"], ["desktop", "Opening the desktop"]];
  function deskLoading(deskStage, tab) {
    if (!deskStage) return;
    let box = deskStage.querySelector(".tm-boot");
    if (!box) {
      deskStage.innerHTML = `<div class="tm-boot" role="status" aria-live="polite">
        <div class="tm-bscreen" aria-hidden="true"><i class="tm-bwin a"></i><i class="tm-bwin b"></i><i class="tm-bbar"></i><i class="tm-bsweep"></i></div>
        <div class="tm-bline"><span class="tm-bdot"></span><span class="tm-bmsg"></span><span class="tm-bclock mono"></span></div>
        <div class="tm-bprog"><b></b></div>
        <ol class="tm-bsteps">${BOOT_STEPS.map(([k, l]) => `<li data-k="${k}">${esc(l)}</li>`).join("")}</ol>
      </div>`;
      box = deskStage.querySelector(".tm-boot");
      box.dataset.t0 = String(Date.now());
    }
    const b = deskBoot[tab.instance_id] || { step: "display", pct: 20, msg: "" };
    const at = BOOT_STEPS.findIndex(x => x[0] === b.step);
    $(".tm-bmsg", box).textContent = b.msg || `Starting the desktop of ${tab.env_name}`;
    $(".tm-bprog b", box).style.width = Math.max(6, Math.min(100, b.pct || 0)) + "%";
    $$(".tm-bsteps li", box).forEach((li, i) => { li.classList.toggle("done", at > i); li.classList.toggle("on", at === i); });
    const clk = $(".tm-bclock", box);
    const tick = () => {
      if (!box.isConnected) return;
      const sec = Math.floor((Date.now() - (+box.dataset.t0 || Date.now())) / 1000);
      clk.textContent = sec >= 2 ? `${sec}s` : "";
      setTimeout(tick, 1000);
    };
    if (!box.dataset.ticking) { box.dataset.ticking = "1"; tick(); }
  }

  // v0.24.1: one paint at a time, but a call made while one runs is never lost: it waits for the running one and
  // then paints again. The result always goes to the stage that is on screen when it lands (a re-mount replaces it).
  function paintDesktopFrame(startIfNeeded = false) {
    if (deskBusy) { deskAgain = true; return deskBusy; }
    deskBusy = (async () => {
      try { await paintOnce(startIfNeeded); }
      finally { deskBusy = null; }
      if (deskAgain) { deskAgain = false; await paintDesktopFrame(false); }
    })();
    return deskBusy;
  }

  async function paintOnce(startIfNeeded) {
    if (!hostEl) return;
    const t = activeTab();
    const stageNow = () => hostEl && hostEl.isConnected ? hostEl.querySelector(".tm-dstage") : null;
    if (!t || !t.instance_id || !stageNow()) return;
    if (tabMode(t) === "terminal") return;

    let fr = typeof tapi().TermDesktopFrame === "function" ? await tapi().TermDesktopFrame(t.instance_id) : null;
    if ((!fr || !fr.ok) && startIfNeeded && typeof tapi().TermDesktopStart === "function") {
      deskLoading(stageNow(), t);
      fr = await tapi().TermDesktopStart(t.instance_id);
    }
    const cur = activeTab();
    const st = stageNow();
    // The user moved to another tab or to the terminal while it started: nothing to draw here.
    if (!st || !cur || cur.instance_id !== t.instance_id || tabMode(cur) === "terminal") return;
    if (fr && fr.ok) startDeskStream(t.instance_id);
    renderDesktopFrameResult(st, cur, fr);
  }

  // 0.25.2: the bar over the desktop follows its state. Off or paused: no app buttons, Refresh or Float
  // (nothing to show), the state in words and one Start/Resume. On: the apps and a Turn off.
  function setDeskPower(state) {
    const desk = hostEl && hostEl.querySelector(".tm-desk");
    if (!desk) return;
    desk.dataset.power = state;
    const st = desk.querySelector(".tm-dst");
    if (st && state !== "on") st.textContent = state === "frozen" ? "Paused" : "Off";
    const pw = desk.querySelector(".tm-dpower");
    if (pw) {
      const on = state === "on";
      pw.innerHTML = on ? `${ic("power", "i xs")}<span>Turn off</span>` : `${ic("play", "i xs")}<span>${state === "frozen" ? "Resume" : "Start"}</span>`;
      pw.classList.toggle("go", !on);
      pw.title = on ? "Turn this desktop off (its files stay)" : "Start this desktop";
    }
  }

  function renderDesktopFrameResult(deskStage, tab, fr) {
    if (!fr || !fr.ok || !fr.img_b64) {
      // A start is still running (another view or the agent began it): keep the loading screen.
      const b = deskBoot[tab.instance_id];
      if (b && b.step !== "ready" && b.step !== "failed" && Date.now() - b.at < 300000) { deskLoading(deskStage, tab); return; }
      // 0.25.2: an off desktop looks off: a black screen that says so, with Start (or Resume) on it and in the bar.
      const frozen = fr && fr.state === "frozen";
      const err = fr && fr.error && !/not (started|running)|no desktop|frozen/i.test(fr.error) ? fr.error : "";
      const own = instOwner(tab.instance_id);
      const head = frozen ? "Paused" : "Off";
      const line = frozen ? "Its memory is saved to disk. Resume to pick up where it was."
        : own ? `${own.name} turns it on when it needs it, or you can now.` : "Start it to use apps and a browser in this computer.";
      deskStage.innerHTML = `<div class="tm-doff" data-state="${frozen ? "frozen" : "off"}">
        <div class="tm-doffscr">${ic("power", "i")}<b>${head}</b><span>${esc(line)}</span>${err ? `<em>${esc(err)}</em>` : ""}
          <button type="button" class="btn accent sm tm-dboot">${ic("play", "i xs")}<span>${frozen ? "Resume desktop" : "Start desktop"}</span></button>
        </div>
      </div>`;
      const btn = $(".tm-dboot", deskStage);
      if (btn) btn.onclick = () => paintDesktopFrame(true);
      setDeskPower(frozen ? "frozen" : "off");
      return;
    }
    setDeskPower(fr.state === "frozen" ? "frozen" : "on");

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
        }, { streaming: () => !!streamInstId, locked: () => { const cur = activeTab(); return !!(cur && deskLocked(cur.instance_id)); } });
      }
    } else {
      img.src = "data:image/jpeg;base64," + fr.img_b64;
    }
  }

  // ---------- 0.25.1: a bot's own computer ----------
  // Its tab wears the bot's orb and colour; above its desktop one line says whose it is and who has control:
  // "Vega is working here · Take over" (your input is held so it can't fight the bot's), "You have control ·
  // Hand back to Vega", or "Vega isn't using it now". Stop stops that bot only.
  function instOwner(id) {
    const ti = instances.find(x => x.id === id);
    if (ti && ti.owner) return { id: ti.owner, name: ti.owner_name || "A bot", color: ti.owner_color };
    const o = owners[id];
    return o && o.owner ? { id: o.owner, name: o.owner_name || "A bot", color: o.owner_color } : null;
  }
  function ownerOfTab(tb, ti) {
    if (tb && tb.owner) return { id: tb.owner, name: tb.owner_name || "A bot", color: tb.owner_color };
    if (ti && ti.owner) return { id: ti.owner, name: ti.owner_name || "A bot", color: ti.owner_color };
    return tb && tb.instance_id ? instOwner(tb.instance_id) : null;
  }
  function deskLocked(id) {
    const o = owners[id];
    return !!(o && o.owner && o.busy && !o.taken_over);
  }
  async function refreshOwner(id) {
    if (!id || typeof tapi().TermOwnerState !== "function") return;
    try { owners[id] = await tapi().TermOwnerState(id); } catch (e) { return; }
    paintOwnerBar();
    embeds.forEach(e => e.inst === id && e.paint());
  }
  // Whose turn it is on a bot's computer, in words, and the buttons that go with it. The Terminal's line above a
  // desktop and a computer shown in a chat (embed) say the same thing.
  function ownerLine(o) {
    const name = esc(o.owner_name || "This bot");
    const take = `<button type="button" class="btn line xs" data-o="take" title="Use it yourself; ${name} waits">${ic("hand", "i xs")}<span>Take over</span></button>`;
    const stop = `<button type="button" class="btn danger xs" data-o="stop" title="Stop ${name}">${ic("square", "i xs")}<span>Stop</span></button>`;
    if (o.taken_over) return { kind: "you", short: "You have control", msg: `<b>You have control.</b> ${name} waits until you hand it back.`,
      acts: `<button type="button" class="btn accent xs" data-o="back" title="Let ${name} carry on">${ic("play", "i xs")}<span>Hand back to ${name}</span></button>` };
    if (o.busy && o.driving) return { kind: "busy", short: "Working · watch-only", msg: `<b>${name} is working here.</b> Watch-only, so your clicks don't get in its way.`, acts: take + stop };
    // 0.25.2: working, but in its terminal or files, not on this screen
    if (o.busy) return { kind: "busy", short: "Working in its terminal", msg: `<b>${name} is working</b>, not on its desktop right now. Take over to use it without ${name} getting in the way.`, acts: take + stop };
    if (o.stopped) return { kind: "stopped", short: "Stopped", msg: `<b>Stopped.</b> ${name} won't touch it until you message it again.`, acts: "" };
    return { kind: "idle", short: "Idle · yours to use", msg: `${name}'s own computer. ${name} isn't working right now, so it's yours to use.`, acts: "" };
  }
  function paintOwnerBar() {
    if (!hostEl) return;
    const bar = hostEl.querySelector(".tm-downer");
    const stage = hostEl.querySelector(".tm-dstage");
    const t = activeTab();
    if (!bar) return;
    const o = t && t.instance_id ? owners[t.instance_id] : null;
    if (!o || !o.owner) { bar.hidden = true; bar.innerHTML = ""; if (stage) stage.classList.remove("bot-locked"); return; }
    const name = o.owner_name || "This bot";
    const locked = deskLocked(t.instance_id);
    let { msg, acts } = ownerLine(o);
    acts += `<button type="button" class="btn ghost xs" data-o="thread" title="Open ${esc(name)}'s thread">${ic("message-circle", "i xs")}<span>Thread</span></button>`;
    const key = [o.owner, o.owner_name, o.owner_color, o.busy, o.driving, o.taken_over, o.stopped].join("|");
    bar.hidden = false;
    bar.style.setProperty("--own", o.owner_color || "#3466FF");
    if (stage) stage.classList.toggle("bot-locked", locked);
    if (bar.dataset.key === key) return;
    bar.dataset.key = key;
    bar.innerHTML = `<span class="tm-dorb">${window.Bots && Bots.orbSvg ? Bots.orbSvg({ id: o.owner, name: o.owner_name, color: o.owner_color }, 22, { working: o.busy && !o.taken_over }) : ""}</span><span class="tm-dotext">${msg}</span><span class="tm-doacts">${acts}</span>`;
    const id = t.instance_id;
    const act = (sel, fn) => { const b = bar.querySelector(`[data-o="${sel}"]`); if (b) b.onclick = fn; };
    act("take", async () => { if (typeof tapi().TermComputerUseTakeOver === "function") await tapi().TermComputerUseTakeOver(id, true); await refreshOwner(id); const st = hostEl.querySelector(".tm-dstage"); if (st) st.focus(); });
    act("back", async () => { if (typeof tapi().TermComputerUseTakeOver === "function") await tapi().TermComputerUseTakeOver(id, false); await refreshOwner(id); });
    act("stop", async () => { if (typeof tapi().TermComputerUseStop === "function") await tapi().TermComputerUseStop(id); await refreshOwner(id); });
    act("thread", () => { if (typeof show === "function") show("bots", o.owner); });
  }
  function ownerChanged(id) {
    const t = activeTab();
    if ((t && t.instance_id === id) || [...embeds].some(e => e.inst === id)) refreshOwner(id);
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
    if (appSplit) appSplit.refresh(mode === "split");

    if (mode !== "desktop") {
      await attachXterm(t.id);
    } else {
      disposeXterm();
    }

    if (mode !== "terminal" && t.instance_id) {
      lastStreamAt = 0;
      refreshOwner(t.instance_id);
      await paintDesktopFrame(true);
      // A slow watchdog: stop streaming once the view is gone; poll only if the push stream could not start.
      deskTimer = setInterval(() => {
        const cur = activeTab();
        if (!hostEl || !hostEl.isConnected || tabMode(cur) === "terminal") {
          stopDeskPoll();
          return;
        }
        if (document.hidden) return;
        if (cur && cur.instance_id && (cur.owner || instOwner(cur.instance_id))) refreshOwner(cur.instance_id);
        // No picture on screen (a lost first frame) or no push stream: fetch one. Cheap: Go re-encodes only on change.
        const st = hostEl.querySelector(".tm-dstage");
        const noPic = st && !st.querySelector("img.tm-dimg") && !st.querySelector(".tm-dboot");
        if (noPic || (!deskStreamOK && Date.now() - lastStreamAt > 4000)) paintDesktopFrame(false);
      }, 2500);
    }
    setTimeout(() => fitAndResize(), 30);
    syncEmbeds();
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
        xterm.write(`\r\n\x1b[32m[Argus] Rolled back to "${label || id}" — restored ${res.restored_files} file(s), removed ${res.removed_files} newer item(s)${res.kept_files ? `, left ${res.kept_files} newer file(s) in place (too big to back up first)` : ""}.\x1b[0m\r\n`);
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
    // Install progress repaints this dialog several times a second; keep the list where the user scrolled it,
    // or it jumps back to the top while they read (Dec 2026).
    const prevList = envModal.querySelector(".tm-mlist"), keepTop = prevList ? prevList.scrollTop : 0;
    paintEnvModalInner();
    const list = envModal.querySelector(".tm-mlist"); if (list && keepTop) list.scrollTop = keepTop;
  }
  function paintEnvModalInner() {
    const distros = (info && info.distros) || [];
    envModal.innerHTML = `
      <div class="tm-dialog" role="dialog" aria-label="Terminal environments and instances">
        <div class="tm-mhd">
          <div>
            <h3>Linux instances</h3>
            <p class="sub small">Separate Linux computers inside Argus, each with its own files, Python, Go, Git and a desktop. Nothing in them touches This Computer.</p>
          </div>
          <button type="button" class="btn ghost icon tm-mx" aria-label="Close">${ic("x", "i sm")}</button>
        </div>
        <div class="tm-mlist">
          ${instances.length ? `<div class="tm-msect">Your instances (${instances.length})</div>` : ""}
          ${instances.map(inItem => {
            const stateLbl = ({ running: "Running", idle: "Idle", frozen: "Paused", stopped: "Stopped" }[inItem.state] || "Stopped") + (inItem.state === "running" || inItem.state === "idle" ? " · " + fmtMB(inItem.ram_kb) : "");
            return `<div class="tm-drow on">
              <div class="tm-dic"><span class="ws-dot ${esc(inItem.state)}" style="--acc:${esc(inItem.accent || "#3ECF8E")}"></span></div>
              <div class="tm-dmeta">
                <div class="tm-dtop">
                  <b>${esc(inItem.name)}</b>
                  <span class="tm-dver">${esc(inItem.distro_name)}</span>
                  <span class="tm-dsize mono">${esc(stateLbl)}</span>
                </div>
                <div class="tm-ddesc">${inItem.dev_ready ? "Python, Go, Git, Node ready" : (devProgress[inItem.id] && !devProgress[inItem.id].done ? "Terminal ready · installing Python, Go, Git, Node…" : "Basic tools")}${inItem.desktop_running ? " · desktop open" : ""}</div>
              </div>
              <div class="tm-dacts">
                <button type="button" class="btn accent sm" data-inst-open="${esc(inItem.id)}">Terminal</button>
                <button type="button" class="btn line sm" data-inst-desk="${esc(inItem.id)}">Desktop</button>
                ${inItem.state === "frozen"
                  ? `<button type="button" class="btn ghost icon" data-inst-st="${esc(inItem.id)}" data-to="running" title="Resume">${ic("play", "i xs")}</button>`
                  : inItem.state === "running" || inItem.state === "idle"
                    ? `<button type="button" class="btn ghost icon" data-inst-st="${esc(inItem.id)}" data-to="frozen" title="Pause (frees its memory, keeps the screen)">${ic("pause", "i xs")}</button>
                       <button type="button" class="btn ghost icon" data-inst-st="${esc(inItem.id)}" data-to="stopped" title="Stop (closes its terminals and desktop)">${ic("square-stop", "i xs")}</button>`
                    : ""}
                <button type="button" class="btn ghost icon" data-inst-del="${esc(inItem.id)}" title="Delete instance and its files">${ic("trash-2", "i sm")}</button>
              </div>
            </div>`;
          }).join("")}

          <div class="tm-msect">Make a new one</div>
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
                ${!busy && d.installed && devProgress[d.id] ? (devProgress[d.id].error ? `<div class="tm-derr">${esc(devProgress[d.id].error)}</div>` : `<div class="tm-dptxt">${esc(devProgress[d.id].status)}</div>`) : ""}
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
      const it = instances.find(x => x.id === b.dataset.instDel);
      if (!confirm(`Delete ${it ? it.name : "this instance"} and all its files?`)) return;   // v0.23.1: was one click, no undo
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
        const own = ownerOfTab(tb, ti);
        return `<div class="tm-tab${tb.id === (t && t.id) ? " on" : ""}${own ? " bot" : ""}" data-tid="${esc(tb.id)}"${own ? ` style="--own:${esc(own.color || "#3466FF")}" title="${esc(own.name)}'s own computer"` : ""}>
          <button type="button" class="tm-tbtn" data-sel="${esc(tb.id)}">
            ${own && window.Bots && Bots.orbSvg ? `<span class="tm-torb">${Bots.orbSvg({ id: own.id, name: own.name, color: own.color }, 16)}</span>` : `<span class="${dotCls}" ${dotStyle}></span>`}
            <span>${esc(tb.env_name)}</span>
            <span class="tm-tsh mono">${esc(ti ? fmtMB(ti.ram_kb) : tb.shell)}</span>
          </button>
          ${tabs.length > 1 ? `<button type="button" class="tm-tx" data-close="${esc(tb.id)}" title="Close tab">${ic("x", "i xs")}</button>` : ""}
        </div>`;
      }).join("")}
      <button type="button" class="tm-tadd" title="New terminal tab: This Computer or a Linux instance" aria-label="New tab">${ic("plus", "i sm")}</button>
    `;

    $$("[data-sel]", tabsEl).forEach(b => b.onclick = async () => {
      activeId = b.dataset.sel;
      syncTargetTo(activeTab());
      renderChrome();
      await applyTabLayout();
      refreshCheckpoints();
    });
    $$("[data-close]", tabsEl).forEach(b => b.onclick = e => {
      e.stopPropagation();
      closeTab(b.dataset.close);
    });
    $(".tm-tadd", tabsEl).onclick = e => {
      e.stopPropagation();
      if (window.ComputerUse && ComputerUse.openTargetMenu) {
        ComputerUse.openTargetMenu(e.currentTarget, { forTab: true, onPick: id => openNewTab(id, "terminal", true) });
      } else {
        openNewTab("host", "terminal", true);
      }
    };

    const mode = tabMode(t);
    const showModes = !!(t && t.instance_id);
    const live = inst && (inst.state === "running" || inst.state === "idle");
    const isHostTab = !!(t && !t.instance_id);
    const stWord = inst ? ({ running: "Running", idle: "Idle", frozen: "Paused", stopped: "Stopped" }[inst.state] || "Stopped") : "";

    // v0.23.1: plain words, fewer buttons. Instance: Terminal | Desktop | Both, its status, Pause/Resume and Stop.
    // This Computer: Auto-save + Checkpoints (they snapshot your folder; instances keep their own files).
    toolsEl.innerHTML = `
      ${showModes ? `<div class="tm-mseg" role="group" aria-label="Show">
        <button type="button" data-tm="terminal" class="${mode === "terminal" ? "on" : ""}">Terminal</button>
        <button type="button" data-tm="desktop" class="${mode === "desktop" ? "on" : ""}">Desktop</button>
        <button type="button" data-tm="split" class="${mode === "split" ? "on" : ""}" title="Terminal and desktop side by side">Both</button>
      </div>` : ""}
      ${inst ? `<div class="tm-pwr">
        <span class="tm-pwrst"><span class="ws-dot ${esc(inst.state)}" style="--acc:${esc(inst.accent || "#3ECF8E")}"></span>${esc(stWord)}${live && inst.ram_kb > 0 ? `<span class="mono"> · ${fmtMB(inst.ram_kb)}</span>` : ""}</span>
        ${live
          ? `<button type="button" class="tm-tool tm-pwract" data-st="frozen" title="Pause: saves the screen and scrollback and frees its memory">${ic("pause", "i xs")}<span>Pause</span></button>
             <button type="button" class="tm-tool tm-pwract" data-st="stopped" title="Stop: closes its terminals and desktop (files stay)">${ic("square-stop", "i xs")}<span>Stop</span></button>`
          : `<button type="button" class="tm-tool tm-pwract" data-st="running" title="${inst.state === "frozen" ? "Resume" : "Start"} ${esc(inst.name)}">${ic("play", "i xs")}<span>${inst.state === "frozen" ? "Resume" : "Start"}</span></button>`}
      </div>` : ""}
      <button type="button" class="tm-tool tm-envbtn" title="Create, start, stop or delete Linux instances">${ic("layers", "i xs")}<span>Instances</span></button>
      ${isHostTab ? `<button type="button" class="tm-tool tm-acbtn${autoCp ? " on" : ""}" title="Save a checkpoint of your folder before commands that change files">
        <span class="tm-acdot"></span><span>Auto-save</span>
      </button>
      <button type="button" class="tm-tool tm-cpbtn${cpOpen ? " on" : ""}" title="Checkpoints: roll your folder back">
        ${ic("history", "i xs")}<span class="tm-cpcnt">${checkpoints.length}</span>
      </button>` : ""}
      <button type="button" class="tm-tool tm-thbtn" title="Terminal colours" aria-haspopup="dialog">${ic("palette", "i xs")}<span>Theme</span></button>
      <button type="button" class="tm-fbtn mono" data-fs="-1" title="Smaller text">A-</button>
      <button type="button" class="tm-fbtn mono" data-fs="1" title="Bigger text">A+</button>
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
      if (to !== "running") await tapi().TermInstanceSetState(inst.id, to);
      if (to === "running") {
        await tapi().TermInstanceSetState(inst.id, to);
        await openNewTab(inst.id, tabMode(t));
      } else {
        await refreshInfo();
        renderChrome();
        await applyTabLayout();
      }
    });
    $(".tm-envbtn", toolsEl).onclick = openEnvModal;
    const acBtn = $(".tm-acbtn", toolsEl);
    if (acBtn) acBtn.onclick = () => {
      autoCp = !autoCp;
      try { localStorage.setItem("argus.term.autocp", autoCp ? "1" : "0"); } catch (e) {}
      renderChrome();
      if (xterm) xterm.focus();
    };
    const cpBtn = $(".tm-cpbtn", toolsEl);
    if (cpBtn) cpBtn.onclick = () => {
      cpOpen = !cpOpen;
      paintCheckpoints();
      toggleCpBtn();
      if (cpOpen) refreshCheckpoints();
    };
    const thBtn = $(".tm-thbtn", toolsEl);
    if (thBtn) thBtn.onclick = ev => { ev.stopPropagation(); openThemePop(thBtn); };
    $$(".tm-fbtn", toolsEl).forEach(b => b.onclick = () => zoom(parseInt(b.dataset.fs, 10) || 0));
    updateExitBanner();
  }

  // Text size: A-/A+ and the keyboard (keys.js: Ctrl +, Ctrl -, Ctrl 0 while the terminal has focus). 0 resets to 13.
  function zoom(delta) {
    fontSize = delta === 0 ? 13 : Math.max(11, Math.min(20, fontSize + delta));
    try { localStorage.setItem("argus.term.fs", String(fontSize)); } catch (e) {}
    if (xterm) { xterm.options.fontSize = fontSize; fitAndResize(); xterm.focus(); }
    return fontSize;
  }
  // Ctrl+Shift+W (keys.js): closes the tab in front. Returns false on the last tab, so the caller closes the window.
  function closeActiveTab() {
    const t = activeTab(); if (!t || tabs.length < 2) return false;
    closeTab(t.id); return true;
  }

  // ---------- Theme picker (0.24.4) ----------
  let themePop = null;
  function closeThemePop() {
    if (!themePop) return;
    themePop.remove(); themePop = null;
    document.removeEventListener("pointerdown", themeOutside, true);
    document.removeEventListener("keydown", themeEsc, true);
    if (xterm) xterm.focus();
  }
  function themeOutside(ev) { if (themePop && !themePop.contains(ev.target) && !ev.target.closest(".tm-thbtn")) closeThemePop(); }
  function themeEsc(ev) { if (ev.key === "Escape") { ev.stopPropagation(); closeThemePop(); } }
  const swatch = t => `<span class="tm-sw" style="background:${esc(t.background)};color:${esc(t.foreground)}"><span class="tm-swaa">Aa</span>${["red", "green", "yellow", "blue", "magenta", "cyan"].map(k => `<i style="background:${esc(t[k])}"></i>`).join("")}</span>`;
  function openThemePop(anchor) {
    if (themePop) { closeThemePop(); return; }
    if (!window.TermThemes) return;
    themePop = document.createElement("div");
    themePop.className = "tm-thpop";
    themePop.setAttribute("role", "dialog"); themePop.setAttribute("aria-label", "Terminal colours");
    document.body.append(themePop);
    paintThemePop(false);
    const r = anchor.getBoundingClientRect();
    const w = themePop.offsetWidth;
    themePop.style.top = Math.round(r.bottom + 8) + "px";
    themePop.style.left = Math.round(Math.max(8, Math.min(window.innerWidth - w - 8, r.left))) + "px";
    document.addEventListener("pointerdown", themeOutside, true);
    document.addEventListener("keydown", themeEsc, true);
  }
  function paintThemePop(editing) {
    if (!themePop) return;
    const TT = TermThemes, cur = TT.id;
    if (!editing) {
      themePop.classList.remove("editing");
      themePop.innerHTML = `<div class="tm-thhead"><span class="label">Terminal colours</span></div>
        <div class="tm-thlist" role="listbox">${TT.list().map(x => `<button type="button" role="option" class="tm-throw${x.id === cur ? " on" : ""}" data-th="${esc(x.id)}" aria-selected="${x.id === cur}">
          ${swatch(x.t)}<span class="tm-thname">${esc(x.name)}${x.note ? `<span class="sub">${esc(x.note)}</span>` : ""}</span>
          <span class="tm-thck">${x.id === cur ? ic("check", "i xs") : ""}</span></button>`).join("")}</div>
        <button type="button" class="btn line sm tm-thedit">${ic("palette", "i sm")}Customize colours…</button>`;
      $$(".tm-throw", themePop).forEach(b => b.onclick = () => { TT.set(b.dataset.th); paintThemePop(false); });
      $(".tm-thedit", themePop).onclick = () => {
        if (TT.id !== "custom") { const base = TT.id === "argus" ? (isDark() ? "argus-dark" : "argus-light") : TT.id; TT.resetCustom(base); TT.set("custom"); }
        paintThemePop(true);
      };
      return;
    }
    themePop.classList.add("editing");
    const t = TT.customTheme();
    const keys = ["background", "foreground", "cursor", "selectionBackground"].concat(TT.ANSI);
    const base = (TT.custom && TT.custom.base) || "";
    themePop.innerHTML = `<div class="tm-thhead"><button type="button" class="tm-thback" title="Back" aria-label="Back to themes">${ic("chevron-left", "i xs")}</button><span class="label">Custom colours</span></div>
      <label class="tm-thbase"><span class="sub">Start from</span><select class="field sm">${Object.keys(TT.presets).map(k => `<option value="${k}" ${k === base ? "selected" : ""}>${esc(TT.presets[k].name)}</option>`).join("")}</select></label>
      <div class="tm-thprev" style="background:${esc(t.background)};color:${esc(t.foreground)}"><span style="color:${esc(t.green)}">sam@pc</span> <span style="color:${esc(t.blue)}">~/Projects</span> <span style="color:${esc(t.magenta)}">❯</span> ls<br><span style="color:${esc(t.cyan)}">src</span>  <span style="color:${esc(t.yellow)}">notes.md</span>  <span style="color:${esc(t.red)}">build.log</span><span class="tm-thcur" style="background:${esc(t.cursor)}"></span></div>
      <div class="tm-thgrid">${keys.map(k => `<label class="tm-thc" title="${esc(TT.LABELS[k] || k)}"><input type="color" data-k="${k}" value="${esc(TT.toHex(t[k]))}"><span>${esc(TT.LABELS[k] || k)}</span></label>`).join("")}</div>
      <div class="tm-thfoot"><button type="button" class="btn ghost sm tm-threset">Reset</button><button type="button" class="btn accent sm tm-thdone">Done</button></div>`;
    $(".tm-thback", themePop).onclick = () => paintThemePop(false);
    $(".tm-thdone", themePop).onclick = closeThemePop;
    $(".tm-threset", themePop).onclick = () => { TT.resetCustom(base); TT.set("custom"); paintThemePop(true); };
    $(".tm-thbase select", themePop).onchange = e => { TT.resetCustom(e.target.value); TT.set("custom"); paintThemePop(true); };
    $$(".tm-thc input", themePop).forEach(inp => inp.oninput = () => {
      const k = inp.dataset.k;
      let v = inp.value;
      if (k === "selectionBackground") v = v + "66"; // a see-through selection, like the presets
      TT.setCustom({ [k]: v });
      const nt = TT.customTheme(), pv = $(".tm-thprev", themePop);
      if (pv) { pv.style.background = nt.background; pv.style.color = nt.foreground; }
    });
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
          <div class="tm-col tm-splitbox" data-mode="terminal">
            <div class="tm-stage tm-pa" aria-label="Interactive terminal"><div class="tm-xterm-host"></div></div>
            ${splitHandleHTML()}
            <div class="tm-desk tm-pb" hidden>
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
                  <button type="button" class="tm-dapp tm-dpower" title="Turn this desktop off">${ic("power", "i xs")}<span>Turn off</span></button>
                </div>
              </div>
              <div class="tm-downer" hidden></div>
              <div class="tm-dstage" tabindex="0" aria-label="Isolated Linux desktop"></div>
            </div>
            <div class="tm-exitbar" hidden>
              <span>This terminal has ended.</span>
              <button type="button" class="btn accent sm tm-restart">Start again</button>
            </div>
          </div>
          <aside class="tm-cppane" ${cpOpen ? "" : "hidden"}></aside>
        </div>
      </div>
    `;
    $(".tm-restart", hostEl).onclick = restartActiveTab;
    if (appSplit) appSplit.destroy();
    appSplit = makeSplit($(".tm-col", hostEl), $(".tm-split", hostEl), "app", { min: { row: [240, 280], col: [96, 150] } });
    $$(".tm-dapp[data-app]", hostEl).forEach(b => b.onclick = async () => {
      const t = activeTab();
      if (!t || !t.instance_id || typeof tapi().TermDesktopInput !== "function") return;
      await tapi().TermDesktopInput(t.instance_id, { action: "open_app", app: b.dataset.app, no_frame: true });
      const dstage = hostEl.querySelector(".tm-dstage");
      if (dstage) dstage.focus();
    });
    const refBtn = $(".tm-dref", hostEl);
    if (refBtn) refBtn.onclick = () => paintDesktopFrame(true);
    const pwBtn = $(".tm-dpower", hostEl);
    if (pwBtn) pwBtn.onclick = async () => {
      const t = activeTab(), desk = hostEl.querySelector(".tm-desk");
      if (!t || !t.instance_id) return;
      if (desk && desk.dataset.power === "on") {
        if (typeof tapi().TermDesktopStop !== "function") return;
        stopDeskStream();
        await tapi().TermDesktopStop(t.instance_id);
        const st = hostEl.querySelector(".tm-dstage");
        if (st) renderDesktopFrameResult(st, t, { ok: false, state: "stopped" });
        return;
      }
      paintDesktopFrame(true);
    };
    const fltBtn = $(".tm-dfloat", hostEl);
    if (fltBtn) fltBtn.onclick = () => {
      const t = activeTab();
      if (t && t.instance_id && window.ComputerUse && ComputerUse.openFloatingPreview) {
        ComputerUse.openFloatingPreview(t.instance_id);
      }
    };
  }

  // ---------- Dec 2026: the Both splitter ----------
  // The owner: "Allow me to resize the desktop and terminal in Both view." One thin line between the panes that thickens
  // into an accent grip on hover or drag. Pointer drag (captured, so nothing gets selected), arrow keys on the focused
  // handle (Shift for big steps, Home/End for the ends, Enter for half), double-click back to half. It snaps to half
  // near the middle, pushes back softly past a pane's minimum and springs to it on release. The ratio is kept per view
  // and per orientation (side by side or stacked; the Terminal stacks when its window is narrow).
  function splitHandleHTML() {
    return `<div class="tm-split" role="separator" tabindex="0" hidden aria-label="Resize the terminal and the desktop" title="Drag to resize · double-click for half and half" aria-valuemin="0" aria-valuemax="100" aria-valuenow="50"><span class="tm-sgrip" aria-hidden="true"></span></div>`;
  }
  function makeSplit(box, handle, key, opts = {}) {
    if (!box || !handle) return { refresh() {}, destroy() {}, get ratio() { return .5; } };
    const MIN = opts.min || { row: [200, 220], col: [80, 110] };   // px: [terminal, desktop]
    const SNAP = 10;                                                // px from the middle that snap to half
    let ratio = .5, orient = "", on = false, anim = 0;
    const orientNow = () => (getComputedStyle(box).flexDirection || "row").startsWith("column") ? "col" : "row";
    const store = () => `argus.term.split.${key}.${orient}`;
    const load = () => { const v = parseFloat(localStorage.getItem(store()) || ""); ratio = v > 0.02 && v < 0.98 ? v : .5; };
    const save = () => { try { localStorage.setItem(store(), ratio.toFixed(4)); } catch (e) {} };
    const span = () => { const r = box.getBoundingClientRect(); return Math.max(1, (orient === "row" ? r.width : r.height) - handle.offsetWidth * (orient === "row" ? 1 : 0) - handle.offsetHeight * (orient === "col" ? 1 : 0)); };
    // The px range the terminal pane may take. Too small for both minimums: they share what there is.
    const range = s => {
      let [a, b] = MIN[orient] || MIN.row;
      if (a + b > s) { const k = s / (a + b); a *= k; b *= k; }
      return [a, s - b];
    };
    const clampR = r => { const s = span(), [lo, hi] = range(s); return Math.min(hi, Math.max(lo, r * s)) / s; };
    function apply(r) {
      box.style.setProperty("--tm-split", String(r));
      const pct = Math.round(r * 100);
      handle.setAttribute("aria-valuenow", String(pct));
      handle.setAttribute("aria-valuetext", `Terminal ${pct}%, desktop ${100 - pct}%`);
    }
    function animateTo(r) {
      ratio = r;
      if (reduceMotion()) { apply(r); return; }
      box.classList.add("tm-split-anim");
      apply(r);
      clearTimeout(anim);
      anim = setTimeout(() => box.classList.remove("tm-split-anim"), 240);
    }
    function settle() { if (typeof opts.onSettle === "function") opts.onSettle(); }
    function syncOrient() {
      const o = orientNow();
      if (o !== orient) {
        orient = o;
        handle.setAttribute("aria-orientation", o === "row" ? "vertical" : "horizontal");
        box.dataset.orient = o;
        load();
      }
      if (on) apply(clampR(ratio));   // a smaller window squeezes, the kept ratio comes back when it grows
    }
    const rubber = d => 22 * (1 - Math.exp(-d / 70));   // soft push-back past a minimum, at most ~22 px

    handle.addEventListener("pointerdown", ev => {
      if (ev.button !== 0 || !on) return;
      ev.preventDefault();
      try { handle.focus({ preventScroll: true }); } catch (e) {}
      try { handle.setPointerCapture(ev.pointerId); } catch (e) {}
      const r = box.getBoundingClientRect(), s = span();
      const start = orient === "row" ? r.left : r.top;
      const at = v => (orient === "row" ? v.clientX : v.clientY);
      const grab = at(ev) - (start + ratio * s);   // keep the handle under the pointer where it was taken
      const [lo, hi] = range(s);
      let want = ratio, raf = 0;
      document.body.classList.add("tm-sizing", orient === "row" ? "tm-sizing-x" : "tm-sizing-y");
      box.classList.add("tm-dragging");
      const move = e => {
        let p = at(e) - start - grab;
        if (p < lo) p = lo - rubber(lo - p);
        else if (p > hi) p = hi + rubber(p - hi);
        const snap = Math.abs(p - s / 2) <= SNAP && s / 2 >= lo && s / 2 <= hi;
        if (snap) p = s / 2;
        box.classList.toggle("tm-snapped", snap);
        want = p / s;
        if (!raf) raf = requestAnimationFrame(() => { raf = 0; apply(want); });
      };
      const up = () => {
        handle.removeEventListener("pointermove", move);
        handle.removeEventListener("pointerup", up);
        handle.removeEventListener("pointercancel", up);
        if (raf) { cancelAnimationFrame(raf); raf = 0; }
        document.body.classList.remove("tm-sizing", "tm-sizing-x", "tm-sizing-y");
        box.classList.remove("tm-dragging", "tm-snapped");
        const fin = Math.min(hi, Math.max(lo, want * s)) / s;
        if (Math.abs(fin - want) > 0.0005) animateTo(fin); else { ratio = fin; apply(fin); }
        save();
        settle();
      };
      handle.addEventListener("pointermove", move);
      handle.addEventListener("pointerup", up);
      handle.addEventListener("pointercancel", up);
    });
    handle.addEventListener("dblclick", ev => { ev.preventDefault(); animateTo(clampR(.5)); save(); settle(); });
    handle.addEventListener("keydown", ev => {
      if (!on) return;
      const dec = orient === "row" ? "ArrowLeft" : "ArrowUp", inc = orient === "row" ? "ArrowRight" : "ArrowDown";
      const step = ev.shiftKey ? .10 : .02;
      const s = span(), [lo, hi] = range(s);
      let r;
      if (ev.key === dec) r = ratio - step;
      else if (ev.key === inc) r = ratio + step;
      else if (ev.key === "Home") r = lo / s;
      else if (ev.key === "End") r = hi / s;
      else if (ev.key === "Enter") r = .5;
      else return;
      ev.preventDefault(); ev.stopPropagation();
      animateTo(clampR(r)); save(); settle();
    });
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(() => syncOrient()) : null;
    if (ro) ro.observe(box);
    return {
      refresh(show) {
        on = !!show;
        handle.hidden = !on;
        if (!on) return;
        orient = "";
        syncOrient();
      },
      destroy() { if (ro) ro.disconnect(); clearTimeout(anim); },
      get ratio() { return ratio; },
    };
  }

  // ---------- Dec 2026: a computer shown in a chat ----------
  // The owner: "the computer should start embedded in the chat instead of the dedicated app, and from the chat I can
  // expand, or manually watch from the Terminal app myself." A bot's thread (bots.js) shows its computer as a live
  // card: the same xterm and desktop stream the Terminal uses (same events, same plumbing), the same words for whose
  // turn it is (ownerLine) and its Take over / Stop. Expand grows it over the thread (Esc or the button brings it
  // back); Open in Terminal hands the live view to the Terminal app. One live view at a time: while the Terminal
  // shows this computer the card says "Watching in Terminal" and offers Bring back. When the bot finishes, the card
  // keeps the last picture.
  function termShowing(instId) {
    if (!hostEl || !hostEl.isConnected || document.hidden || !hostEl.getClientRects().length) return false;
    const t = activeTab();
    return !!(t && t.instance_id === instId);
  }
  function syncEmbeds() { embeds.forEach(e => e.sync()); }
  const fmtClock = ms => {
    const s = Math.max(0, Math.floor(ms / 1000)), h = Math.floor(s / 3600), m = Math.floor((s % 3600) / 60), x = s % 60;
    return h ? `${h}:${String(m).padStart(2, "0")}:${String(x).padStart(2, "0")}` : `${m}:${String(x).padStart(2, "0")}`;
  };
  const EMBED_FS = 11;   // compact card text size; expanded uses the Terminal's own (A-/A+)
  let embedSeq = 0;

  function embed(o = {}) {
    const E = {
      inst: o.instanceId, owner: o.owner || null, uid: "chat-" + (++embedSeq),
      // Both is a layout you choose, so it sticks; otherwise the card follows what the bot uses (desktop or terminal).
      mode: localStorage.getItem("argus.term.embed.mode") === "split" ? "split" : (o.mode || "terminal"),
      userMode: localStorage.getItem("argus.term.embed.mode") === "split",
      phase: "connecting", working: o.working !== false, t0: Date.now(), t1: 0,
      away: false, pinned: false, expanded: false, onScreen: true,
      xt: null, fit: null, tabId: "", seen: 0, outQ: [], outRaf: 0, attaching: false, holdQ: [], lastSize: "", rsT: 0, ro: null, gen: 0,
      termDead: false, termErr: "", desk: "", deskErr: "", deskSub: false, lastImg: "", lastFrameAt: 0, deskBound: false, deskTry: 0,
      tick: 0, hint: 0, split: null, ph: null, scrim: null, frozen: false,
    };
    if (!/^(terminal|desktop|split)$/.test(E.mode)) E.mode = "terminal";
    const nm = () => (E.owner && E.owner.name) || "This bot";
    const el = h("div", "tme");
    el.dataset.inst = E.inst || "";
    el.setAttribute("role", "group");
    el.setAttribute("aria-label", `${nm()}'s computer`);
    if (E.owner && E.owner.color) el.style.setProperty("--own", E.owner.color);
    el.innerHTML = `
      <div class="tme-hd">
        <span class="tme-orb" aria-hidden="true"></span>
        <div class="tme-who">
          <div class="tme-name"><b>${esc(nm())}'s computer</b><span class="tme-clock mono" title="How long ${esc(nm())} has been on it"></span></div>
          <div class="tme-status"><span class="tme-dot" aria-hidden="true"></span><span class="tme-stext" aria-live="polite"></span></div>
        </div>
        <div class="tme-acts"></div>
        <button type="button" class="tme-ib tme-close" hidden title="Collapse (Esc)" aria-label="Collapse">${ic("minimize-2", "i sm")}</button>
      </div>
      <div class="tme-frame">
        <div class="tme-body tm-splitbox" data-mode="terminal">
          <div class="tme-term tm-pa"><div class="tme-xhost"></div></div>
          ${splitHandleHTML()}
          <div class="tme-desk tm-pb"><div class="tme-dstage" tabindex="-1" aria-label="${esc(nm())}'s desktop"></div></div>
        </div>
        <div class="tme-veil" hidden></div>
        <div class="tme-ov">
          <div class="tme-seg" role="group" aria-label="Show">
            <button type="button" data-m="terminal" title="Its terminal">${ic("square-terminal", "i xs")}<span>Terminal</span></button>
            <button type="button" data-m="desktop" title="Its desktop">${ic("monitor", "i xs")}<span>Desktop</span></button>
            <button type="button" data-m="split" title="Terminal and desktop together">${ic("panel-right", "i xs")}<span>Both</span></button>
          </div>
          <span class="tme-grow"></span>
          <button type="button" class="tme-ob tme-expand" title="Expand over the chat" aria-label="Expand">${ic("maximize-2", "i xs")}<span>Expand</span></button>
          <button type="button" class="tme-ob tme-open" title="Watch it in the Terminal app instead" aria-label="Open in Terminal">${ic("external-link", "i xs")}<span>Open in Terminal</span></button>
        </div>
        <div class="tme-end" hidden></div>
        <div class="tme-hint" hidden></div>
      </div>`;
    const q = s => el.querySelector(s);
    const body = q(".tme-body"), xhost = q(".tme-xhost"), dstage = q(".tme-dstage"), veil = q(".tme-veil");
    E.split = makeSplit(body, q(".tm-split"), "chat", { min: { row: [160, 180], col: [64, 80] } });

    // ----- state words -----
    function ownerState() { return owners[E.inst] || (E.owner ? { owner: E.owner.id, owner_name: E.owner.name, owner_color: E.owner.color, busy: E.working, driving: E.desk === "on" } : null); }
    function statusFor() {
      if (E.phase === "error") return { dot: "bad", text: E.termErr || E.deskErr ? "Couldn't connect" : "Something went wrong" };
      if (E.phase === "lost") return { dot: "bad", text: "Disconnected" };
      if (E.phase === "ended") return { dot: "off", text: "Finished" };
      if (E.away) return { dot: "away", text: "Watching in Terminal" };
      if (E.phase === "connecting" || E.desk === "booting") {
        const b = deskBoot[E.inst];
        const step = b && b.step !== "ready" && b.step !== "failed" ? (BOOT_STEPS.find(x => x[0] === b.step) || [])[1] : "";
        return { dot: "wait", text: E.desk === "booting" && step ? (step === "Installing the desktop" ? "Installing the desktop (first time only)" : step) : "Connecting…" };
      }
      const os = ownerState();
      if (!os || !os.owner) return { dot: "idle", text: "Live" };
      const l = ownerLine(os);
      return { dot: l.kind === "busy" ? "busy" : l.kind === "you" ? "you" : l.kind === "stopped" ? "off" : "idle", text: l.short };
    }

    // ----- paint: header, overlay, veils -----
    function paint() {
      const st = statusFor();
      el.dataset.phase = E.phase;
      el.dataset.dot = st.dot;
      el.classList.toggle("away", E.away);
      const stx = q(".tme-stext");
      if (stx.textContent !== st.text) stx.textContent = st.text;
      const os = ownerState();
      const orb = q(".tme-orb");
      const orbKey = [os && os.busy, os && os.taken_over].join("|");
      if (orb.dataset.k !== orbKey && window.Bots && Bots.orbSvg && E.owner) {
        orb.dataset.k = orbKey;
        orb.innerHTML = Bots.orbSvg({ id: E.owner.id, name: E.owner.name, color: E.owner.color }, 26, { working: !!(os && os.busy && !os.taken_over) && E.phase !== "ended" });
      }
      // Take over / Hand back / Stop, while there is someone to take it from.
      const acts = q(".tme-acts");
      const showActs = os && os.owner && E.phase !== "ended" && (os.busy || os.taken_over);
      const ak = showActs ? [os.busy, os.driving, os.taken_over].join("|") : "";
      if (acts.dataset.k !== ak) {
        acts.dataset.k = ak;
        acts.innerHTML = showActs ? ownerLine(os).acts : "";
        const act = (sel, fn) => { const b = acts.querySelector(`[data-o="${sel}"]`); if (b) b.onclick = fn; };
        act("take", async () => { if (typeof tapi().TermComputerUseTakeOver === "function") await tapi().TermComputerUseTakeOver(E.inst, true); await refreshOwner(E.inst); if (E.mode !== "terminal") dstage.focus(); else if (E.xt) E.xt.focus(); });
        act("back", async () => { if (typeof tapi().TermComputerUseTakeOver === "function") await tapi().TermComputerUseTakeOver(E.inst, false); await refreshOwner(E.inst); });
        act("stop", async () => { if (typeof tapi().TermComputerUseStop === "function") await tapi().TermComputerUseStop(E.inst); await refreshOwner(E.inst); });
      }
      dstage.classList.toggle("locked", deskLocked(E.inst));
      // mode
      body.dataset.mode = E.mode;
      q(".tme-term").hidden = E.mode === "desktop";
      q(".tme-desk").hidden = E.mode === "terminal";
      E.split.refresh(E.mode === "split");
      el.querySelectorAll(".tme-seg [data-m]").forEach(b => { const on = b.dataset.m === E.mode; b.classList.toggle("on", on); b.setAttribute("aria-pressed", String(on)); });
      paintVeil();
      paintEnd();
      tickClock();
    }
    function veilHTML(icon, title, line, btns) {
      return `<div class="tme-vcard"><span class="tme-vic">${ic(icon, "i sm")}</span><b>${title}</b>${line ? `<span>${line}</span>` : ""}<div class="tme-vbtns">${btns}</div></div>`;
    }
    function paintVeil() {
      let kind = "", html = "";
      if (E.away) {
        kind = "away";
        html = veilHTML("square-terminal", "Watching in Terminal", "The live view moved to the Terminal app, so it isn't streamed twice.",
          `<button type="button" class="btn accent xs" data-v="back" title="Show it live here again">${ic("arrow-down-to-line", "i xs")}<span>Bring back</span></button><button type="button" class="btn line xs" data-v="show" title="Bring the Terminal app to the front">${ic("external-link", "i xs")}<span>Show Terminal</span></button>`);
      } else if (E.phase === "error") {
        kind = "error";
        html = veilHTML("triangle-alert", `Couldn't open ${esc(nm())}'s computer`, esc(E.termErr || E.deskErr || "It didn't answer."),
          `<button type="button" class="btn accent xs" data-v="retry">${ic("rotate-ccw", "i xs")}<span>Try again</span></button>`);
      } else if (E.phase === "lost") {
        kind = "lost";
        html = veilHTML("plug", "Lost the live view", E.termDead ? "Its terminal closed. Its files and work are still there." : `The connection dropped. ${esc(nm())}'s work carries on.`,
          `<button type="button" class="btn accent xs" data-v="retry">${ic("rotate-ccw", "i xs")}<span>Reconnect</span></button>`);
      } else if (E.phase === "connecting" && ((E.mode === "terminal" && !E.xt) || (E.mode === "desktop" && !E.desk))) {
        kind = "skel";
        html = E.mode === "terminal"
          ? `<div class="tme-skel" aria-hidden="true"><i style="width:62%"></i><i style="width:84%"></i><i style="width:46%"></i><i style="width:73%"></i><i style="width:30%"></i></div>`
          : `<div class="tme-skel desk" aria-hidden="true"><b></b><b></b><b></b></div>`;
      }
      const vk = [kind, E.mode, E.termErr || E.deskErr, E.termDead].join("|");
      if (veil.dataset.k === vk) { veil.hidden = !kind; return; }
      veil.dataset.k = vk;
      veil.dataset.kind = kind;
      veil.hidden = !kind;
      veil.innerHTML = html;
      const b = (v, fn) => { const x = veil.querySelector(`[data-v="${v}"]`); if (x) x.onclick = fn; };
      b("back", () => { E.pinned = true; E.away = false; resume(); paint(); });
      b("show", () => openInTerminal());
      b("retry", () => retry());
    }
    function paintEnd() {
      const end = q(".tme-end");
      const show = E.phase === "ended";
      end.hidden = !show;
      if (!show) { end.dataset.k = ""; return; }
      const k = String(E.t1);
      if (end.dataset.k === k) return;
      end.dataset.k = k;
      end.innerHTML = `<span class="tme-endt">${ic("circle-check", "i xs")}<span>Last picture</span></span><button type="button" class="tme-ob" data-v="live" title="Show it live again">${ic("play", "i xs")}<span>Watch live</span></button>${typeof o.onDismiss === "function" ? `<button type="button" class="tme-ob icon" data-v="drop" title="Remove this card from the thread" aria-label="Remove">${ic("x", "i xs")}</button>` : ""}`;
      end.querySelector('[data-v="live"]').onclick = () => { E.phase = "connecting"; E.t1 = 0; resume(); paint(); };
      const drop = end.querySelector('[data-v="drop"]');
      if (drop) drop.onclick = () => { api.dispose(); o.onDismiss(); };
    }
    function tickClock() {
      const c = q(".tme-clock");
      const txt = fmtClock((E.t1 || Date.now()) - E.t0);
      if (c.textContent !== txt) c.textContent = txt;
    }
    function hint(txt) {
      const x = q(".tme-hint");
      x.textContent = txt; x.hidden = false;
      clearTimeout(E.hint);
      E.hint = setTimeout(() => { x.hidden = true; }, 2200);
    }

    // The screen wears the terminal theme's background, so the margins around the text match it.
    function paintBg() {
      const t = window.TermThemes && TermThemes.current ? TermThemes.current() : null;
      q(".tme-frame").style.setProperty("--tme-bg", (t && t.background) || currentTheme().background || "#090A0D");
    }
    paintBg();

    // ----- terminal: a second xterm on the same tab, fed by the same term_pty events -----
    const termLocked = () => { const os = owners[E.inst]; return !!(os && os.owner && os.busy && !os.taken_over); };
    function disposeTerm(keepPicture) {
      E.gen++;
      if (E.ro) { E.ro.disconnect(); E.ro = null; }
      if (E.outRaf) { cancelAnimationFrame(E.outRaf); E.outRaf = 0; }
      clearTimeout(E.rsT);
      E.outQ = []; E.holdQ = []; E.attaching = false;
      if (keepPicture) { E.frozen = true; return; }   // the last screen stays as the card's final picture
      E.frozen = false;
      if (E.xt) { const old = E.xt; E.xt = null; setTimeout(() => { try { old.dispose(); } catch (e) {} }, 0); }
      E.fit = null; E.seen = 0; E.lastSize = "";
      xhost.innerHTML = "";
    }
    function fitTerm() {
      if (!E.xt || !E.fit || E.frozen) return;
      try {
        const b = E.xt.buffer.active, atEnd = b.viewportY >= b.baseY;
        E.fit.fit();
        if (atEnd) E.xt.scrollToBottom();
      } catch (e) { return; }
      const size = E.xt.cols + "x" + E.xt.rows;
      if (size === E.lastSize || E.xt.cols <= 10 || E.xt.rows <= 3) return;
      // The Terminal sizes the shell while it shows it; otherwise the card does (the bot's output wraps to fit here).
      if (termShowing(E.inst)) return;
      clearTimeout(E.rsT);
      const tab = E.tabId;
      E.rsT = setTimeout(() => {
        if (!E.xt || E.tabId !== tab) return;
        E.lastSize = E.xt.cols + "x" + E.xt.rows;
        if (typeof tapi().TermResize === "function") tapi().TermResize(tab, E.xt.cols, E.xt.rows);
      }, E.lastSize ? 150 : 0);
    }
    async function ensureTerm() {
      if ((E.xt && !E.frozen) || E.away || E.phase === "ended") return;
      if (E.frozen) disposeTerm(false);
      const gen = ++E.gen;
      try {
        await loadXterm();
        if (gen !== E.gen) return;
        if (!window.Terminal) throw new Error("The terminal engine didn't load.");
        if (!E.tabId || E.termDead) {
          if (typeof tapi().TermOpen !== "function") throw new Error("No terminal here.");
          const r = xhost.getBoundingClientRect();
          const cols = Math.max(40, Math.floor((r.width || 520) / (EMBED_FS * 0.62))), rows = Math.max(10, Math.floor((r.height || 260) / (EMBED_FS * 1.3)));
          const t = await tapi().TermOpen(E.inst, "", cols, rows);   // its tab, or a new one: the one the bot's commands show in
          if (gen !== E.gen) return;
          if (!t || !t.id) throw new Error("Its terminal didn't open.");
          E.tabId = t.id; E.termDead = false;
        }
        xhost.innerHTML = "";
        ({ xt: E.xt, fit: E.fit } = newXterm(xhost, E.expanded ? fontSize : EMBED_FS, { cursorBlink: false, scrollback: 2000 }));
        E.frozen = false; E.termErr = "";
        const xt = E.xt, tab = E.tabId;
        xt.onData(d => {
          if (E.frozen || E.away) return;
          if (termLocked()) { hint(`${nm()} is typing here. Take over to use it.`); return; }
          sendInput(tab, d);
        });
        if (typeof tapi().TermSnapshot === "function") {
          E.attaching = true; E.holdQ = []; E.seen = 0;
          try {
            const snap = await tapi().TermSnapshot(tab);
            if (gen !== E.gen || E.xt !== xt) return;
            if (snap && snap.data_b64) xt.write(b64ToBytes(snap.data_b64));
            E.seen = (snap && snap.seq) || 0;
            if (snap && snap.alive === false) E.termDead = true;
          } catch (e) {}
          E.attaching = false;
          const held = E.holdQ; E.holdQ = [];
          held.forEach(take);
        }
        let raf = 0, last = 0, settle = 0;
        E.ro = new ResizeObserver(() => {
          clearTimeout(settle); settle = setTimeout(fitTerm, 90);
          if (raf || performance.now() - last < 60) return;
          raf = requestAnimationFrame(() => { raf = 0; last = performance.now(); fitTerm(); });
        });
        E.ro.observe(xhost);
        requestAnimationFrame(fitTerm);
        if (E.phase === "connecting" || E.phase === "lost" || E.phase === "error") E.phase = E.termDead ? "lost" : "live";
      } catch (e) {
        if (gen !== E.gen) return;
        E.termErr = String((e && e.message) || e || "Its terminal didn't open.");
        E.phase = "error";
      }
      paint();
    }
    function take(d) {
      const r = seqBytes(d, E.seen);
      E.seen = r.seen;
      if (!r.bytes) return;
      E.outQ.push(r.bytes);
      if (!E.outRaf) E.outRaf = requestAnimationFrame(() => {
        E.outRaf = 0;
        if (!E.xt || E.frozen || !E.outQ.length) { E.outQ = []; return; }
        const parts = E.outQ; E.outQ = [];
        E.xt.write(joinChunks(parts));
      });
    }

    // ----- desktop: its own subscriber on the same stream, the Terminal's input binding -----
    function deskStream(want) {
      if (typeof tapi().TermDesktopStream !== "function") return;
      if (want === E.deskSub) return;
      E.deskSub = want;
      Promise.resolve(tapi().TermDesktopStream(E.inst, E.uid, want)).catch(() => {});
    }
    function deskLive() { return E.mode !== "terminal" && !E.away && E.phase !== "ended" && el.isConnected && E.onScreen && !document.hidden; }
    function drawFrame(fr) {
      E.lastImg = fr.img_b64; E.lastFrameAt = Date.now();
      let img = dstage.querySelector("img.tme-dimg");
      if (!img) {
        dstage.innerHTML = `<img class="tme-dimg" alt="${esc(nm())}'s desktop" draggable="false">`;
        img = dstage.querySelector("img.tme-dimg");
        if (!E.deskBound && window.ComputerUse && ComputerUse.bindDesktopEvents) {
          E.deskBound = true;
          ComputerUse.bindDesktopEvents(dstage, () => E.inst, nf => { if (nf && nf.ok && nf.img_b64) drawFrame(nf); },
            { streaming: () => E.deskSub, locked: () => deskLocked(E.inst) || E.phase === "ended" || E.away });
        }
      }
      img.src = "data:image/jpeg;base64," + fr.img_b64;
      if (E.desk !== "on") { E.desk = "on"; E.deskErr = ""; }
      if (E.phase === "connecting" || E.phase === "lost") E.phase = "live";
    }
    function deskOff(state, err) {
      E.desk = state; E.deskErr = err || "";
      const frozen = state === "frozen", failed = state === "failed";
      const own = nm();
      dstage.innerHTML = `<div class="tme-doff" data-state="${state}"><span class="tme-vic">${ic(failed ? "triangle-alert" : "power", "i sm")}</span>
        <b>${failed ? "The desktop didn't start" : frozen ? "Desktop paused" : "Desktop off"}</b>
        <span>${failed ? esc(err || "Try starting it again.") : frozen ? "Its memory is saved. Resume to pick up where it was." : `${esc(own)} turns it on when it needs it, or you can now.`}</span>
        <button type="button" class="btn line xs">${ic(failed ? "rotate-ccw" : "play", "i xs")}<span>${failed ? "Try again" : frozen ? "Resume" : "Start desktop"}</span></button></div>`;
      dstage.querySelector("button").onclick = () => ensureDesk(true);
      if (E.phase === "connecting") E.phase = "live";
    }
    async function ensureDesk(start) {
      if (E.mode === "terminal" || E.away || E.phase === "ended") return;
      const gen = E.gen;
      let fr = null;
      try { fr = typeof tapi().TermDesktopFrame === "function" ? await tapi().TermDesktopFrame(E.inst) : null; } catch (e) { fr = null; }
      if ((!fr || !fr.ok) && start && typeof tapi().TermDesktopStart === "function") {
        E.desk = "booting"; deskLoading(dstage, { instance_id: E.inst, env_name: nm() + "'s computer" }); paint();
        try { fr = await tapi().TermDesktopStart(E.inst); } catch (e) { fr = { ok: false, error: String((e && e.message) || e) }; }
      }
      if (E.mode === "terminal" || E.away || E.phase === "ended") return;
      if (fr && fr.ok && fr.img_b64) { drawFrame(fr); if (deskLive()) deskStream(true); paint(); return; }
      const b = deskBoot[E.inst];
      if (b && b.step !== "ready" && b.step !== "failed" && Date.now() - b.at < 300000) {
        E.desk = "booting"; deskLoading(dstage, { instance_id: E.inst, env_name: nm() + "'s computer" });
        if (E.phase === "connecting") E.phase = "live";
      } else if (b && b.step === "failed") deskOff("failed", b.msg);
      else if (fr && fr.error && !/not (started|running)|no desktop|frozen|not started yet/i.test(fr.error)) deskOff("failed", fr.error);
      else if (E.lastImg && E.desk === "on" && !fr) { E.phase = "lost"; }
      else deskOff(fr && fr.state === "frozen" ? "frozen" : "off");
      void gen;
      paint();
    }

    // ----- lifecycle -----
    function suspend(keepPicture) {
      deskStream(false);
      disposeTerm(keepPicture);
    }
    function resume() {
      if (E.away || E.phase === "ended" || !el.isConnected) return;
      if (E.mode !== "desktop") ensureTerm();
      if (E.mode !== "terminal") { if (E.desk === "on" && E.lastImg) deskStream(deskLive()); ensureDesk(false); }
      else deskStream(false);
    }
    function retry() {
      E.termErr = ""; E.deskErr = "";
      E.phase = "connecting";
      if (E.termDead) E.tabId = "";
      disposeTerm(false);
      paint();
      resume();
    }
    function setMode(m, byUser) {
      if (!/^(terminal|desktop|split)$/.test(m)) return;
      if (byUser) { E.userMode = true; try { localStorage.setItem("argus.term.embed.mode", m); } catch (e) {} }
      if (E.mode === m) return;
      E.mode = m;
      paint();
      if (E.phase === "ended") {
        // A finished card keeps what it had; a pane it never showed gets the computer's current picture once.
        if (m !== "desktop" && !E.xt) { E.phase = "live"; ensureTerm().then(() => { E.phase = "ended"; disposeTerm(true); paint(); }); }
        else if (m !== "terminal" && !E.lastImg) ensureDesk(false);
        return;
      }
      resume();
    }
    function sync() {
      const showing = termShowing(E.inst);
      if (!showing) E.pinned = false;           // the Terminal let go: the next time it shows it, it takes over again
      const away = showing && !E.pinned;
      if (away !== E.away) {
        E.away = away;
        if (away) suspend(true); else resume();
        paint();
      }
      if (E.mode !== "terminal" && E.desk === "on") deskStream(deskLive());
    }
    function openInTerminal() {
      if (E.expanded) collapse(true);
      E.pinned = false;
      if (window.ArgusTerminal && ArgusTerminal.openFor) ArgusTerminal.openFor(E.inst, E.mode).then(() => syncEmbeds());
    }

    // ----- expand: the card grows over the thread (FLIP), Esc or the button brings it back -----
    const paneOf = () => el.closest(o.pane || ".bot-thread") || el.parentElement;
    function flip(first, done) {
      if (reduceMotion() || !first || !first.width) { if (done) done(); return; }
      const last = el.getBoundingClientRect();
      if (!last.width || !last.height) { if (done) done(); return; }
      el.style.transition = "none";
      el.style.transformOrigin = "0 0";
      el.style.transform = `translate(${first.left - last.left}px, ${first.top - last.top}px) scale(${first.width / last.width}, ${first.height / last.height})`;
      void el.offsetWidth;
      el.classList.add("tme-flying");
      el.style.transition = "transform .32s cubic-bezier(.2, .8, .2, 1)";
      el.style.transform = "";
      let fin = false;
      const end = () => {
        if (fin) return; fin = true;
        el.removeEventListener("transitionend", end);
        el.style.transition = ""; el.style.transformOrigin = "";
        el.classList.remove("tme-flying");
        if (done) done();
      };
      el.addEventListener("transitionend", end);
      setTimeout(end, 420);
    }
    function addScrim() {
      const pane = paneOf();
      if (!pane || (E.scrim && E.scrim.parentElement === pane)) return;
      if (E.scrim) E.scrim.remove();
      E.scrim = h("div", "tme-scrim");
      E.scrim.onclick = () => collapse();
      pane.append(E.scrim);
    }
    function onKey(ev) {
      if (ev.key !== "Escape" || !E.expanded) return;
      // Esc belongs to the shell while you're typing in it (vim, less); otherwise it brings the card back.
      if (E.xt && !termLocked() && xhost.contains(document.activeElement)) return;
      ev.preventDefault(); ev.stopPropagation();
      collapse();
    }
    function expand() {
      if (E.expanded || !el.isConnected) return;
      const first = el.getBoundingClientRect();
      E.ph = h("div", "tme-ph");
      E.ph.style.height = first.height + "px";
      el.before(E.ph);
      addScrim();
      E.expanded = true;
      el.classList.add("tme-x");
      q(".tme-close").hidden = false;
      q(".tme-expand").hidden = true;
      if (E.xt) { E.xt.options.fontSize = fontSize; }
      flip(first, () => { fitTerm(); });
      window.addEventListener("keydown", onKey, true);
      try { q(".tme-close").focus({ preventScroll: true }); } catch (e) {}
    }
    function collapse(quick) {
      if (!E.expanded) return;
      const first = el.getBoundingClientRect();
      E.expanded = false;
      window.removeEventListener("keydown", onKey, true);
      el.classList.remove("tme-x");
      q(".tme-close").hidden = true;
      q(".tme-expand").hidden = false;
      if (E.ph) { E.ph.remove(); E.ph = null; }
      if (E.scrim) { const s = E.scrim; E.scrim = null; s.classList.add("out"); setTimeout(() => s.remove(), reduceMotion() ? 0 : 220); }
      if (E.xt) E.xt.options.fontSize = EMBED_FS;
      if (quick) { fitTerm(); return; }
      flip(first, () => fitTerm());
      try { q(".tme-expand").focus({ preventScroll: true }); } catch (e) {}
    }

    // ----- wiring -----
    el.querySelectorAll(".tme-seg [data-m]").forEach(b => b.onclick = () => setMode(b.dataset.m, true));
    q(".tme-expand").onclick = () => expand();
    q(".tme-close").onclick = () => collapse();
    q(".tme-open").onclick = () => openInTerminal();
    q(".tme-frame").addEventListener("dblclick", ev => { if (ev.target.closest(".tme-ov, .tme-veil, .tme-end, .tm-split, .tme-dstage, .tme-xhost")) return; E.expanded ? collapse() : expand(); });
    // Expanded over a tall, narrow thread, Both stacks the panes (the card's own width rule covers the compact card).
    if (typeof ResizeObserver === "function") {
      const fr = q(".tme-frame");
      new ResizeObserver(() => {
        const stack = E.expanded && fr.offsetHeight > fr.offsetWidth * 0.9;   // layout size: a FLIP transform doesn't count
        if (stack !== (body.dataset.stack === "1")) {
          if (stack) body.dataset.stack = "1"; else delete body.dataset.stack;
          if (E.mode === "split") E.split.refresh(true);
        }
      }).observe(fr);
    }
    if (typeof IntersectionObserver === "function") {
      new IntersectionObserver(es => {
        const on = es.some(e => e.isIntersecting);
        if (on !== E.onScreen) { E.onScreen = on; if (E.mode !== "terminal" && E.desk === "on") deskStream(deskLive()); }
      }).observe(el);
    }
    E.tick = setInterval(() => {
      if (!el.isConnected) { deskStream(false); return; }
      if (E.phase !== "ended") tickClock();
      sync();
      // A desktop that went quiet: Go only pushes changed frames, so ask for one now and then to notice a stop.
      if (deskLive() && E.desk === "on" && Date.now() - E.lastFrameAt > 6000 && Date.now() - E.deskTry > 4000) {
        E.deskTry = Date.now();
        Promise.resolve(typeof tapi().TermDesktopFrame === "function" ? tapi().TermDesktopFrame(E.inst) : null).then(fr => {
          if (fr && fr.ok && fr.img_b64) { drawFrame(fr); return; }
          if (fr && !fr.ok) { deskStream(false); E.deskSub = false; ensureDesk(false); }
        }).catch(() => { E.phase = "lost"; paint(); });
      }
      if (E.owner && E.phase !== "ended" && !document.hidden && (Date.now() / 1000 | 0) % 3 === 0) refreshOwner(E.inst);
    }, 1000);

    const api = {
      el, get inst() { return E.inst; }, get expanded() { return E.expanded; }, get mode() { return E.mode; }, get phase() { return E.phase; },
      paint, sync,
      // A thread re-render moved the card into a new pane: keep it expanded there, and pick the live view back up.
      placed() {
        if (E.expanded) addScrim();
        if (E.phase !== "ended" && !E.away) {
          if (E.mode !== "desktop" && (!E.xt || E.frozen)) ensureTerm();
          if (E.mode !== "terminal") { if (E.desk === "on") deskStream(deskLive()); else if (!E.desk) ensureDesk(false); }
        }
        sync();
      },
      want(m) { if (!E.userMode) setMode(m, false); },
      setMode: m => setMode(m, true),
      setWorking(w) {
        E.working = !!w;
        if (w && E.phase === "ended") { E.phase = "connecting"; E.t0 = Date.now(); E.t1 = 0; resume(); }
        else if (!w && E.phase !== "ended") {
          E.phase = "ended"; E.t1 = Date.now();
          if (E.expanded) collapse(true);
          suspend(true);
        }
        paint();
      },
      expand, collapse, openInTerminal, retry,
      pty(d) {
        if (d.tab_id !== E.tabId || !E.xt || E.frozen || E.away) return;
        if (E.attaching) { E.holdQ.push(d); return; }
        take(d);
      },
      exit(tabId) {
        if (tabId !== E.tabId) return;
        E.termDead = true;
        if (E.phase !== "ended" && E.mode !== "desktop") { E.phase = "lost"; paint(); }
      },
      frame(fr) {
        if (fr.instance_id !== E.inst || !deskLive()) return;
        drawFrame(fr);
        if (el.dataset.phase !== E.phase) paint();
      },
      boot(b) {
        if (b.instance_id !== E.inst || E.mode === "terminal" || E.away || E.phase === "ended") return;
        if (b.step === "ready") { ensureDesk(false); return; }
        if (b.step === "failed") { deskOff("failed", b.msg); paint(); return; }
        if (E.desk !== "on") { E.desk = "booting"; deskLoading(dstage, { instance_id: E.inst, env_name: nm() + "'s computer" }); if (E.phase === "connecting") E.phase = "live"; paint(); }
      },
      theme() { if (E.xt) E.xt.options.theme = currentTheme(); paintBg(); },
      dispose() {
        clearInterval(E.tick);
        if (E.expanded) collapse(true);
        suspend(false);
        if (E.split) E.split.destroy();
        embeds.delete(api);
        el.remove();
      },
    };
    embeds.add(api);
    paint();
    refreshOwner(E.inst);
    requestAnimationFrame(() => api.placed());
    return api;
  }

  document.addEventListener("visibilitychange", () => {
    syncEmbeds();
    if (document.hidden) { if (streamInstId) stopDeskStream(); return; }
    const t = activeTab();
    if (hostEl && hostEl.isConnected && t && t.instance_id && tabMode(t) !== "terminal") startDeskStream(t.instance_id);
  });

  // Subscribe to live Wails PTY & instance events
  if (typeof on === "function") {
    on("term_pty", d => {
      if (!d || !d.tab_id || !d.data_b64) return;
      if (embeds.size) embeds.forEach(e => e.pty(d));
      if (!xterm || attachedTabId !== d.tab_id) return;
      if (attaching) { holdQ.push(d); return; }
      takeOutput(d);
    });
    on("term_exit", d => {
      if (!d || !d.tab_id) return;
      embeds.forEach(e => e.exit(d.tab_id));
      const t = tabs.find(x => x.id === d.tab_id);
      if (t) t.alive = false;
      renderChrome();
    });
    // Progress from several installs at once repainted the whole dialog dozens of times a second and froze the
    // app (Dec 2026): progress events repaint at most once a frame.
    let envPaintRaf = 0;
    const paintEnvSoon = () => {
      if (!envModal || envPaintRaf) return;
      envPaintRaf = requestAnimationFrame(() => { envPaintRaf = 0; if (envModal) paintEnvModal(); });
    };
    on("term_dl", d => {
      if (!d || !d.id) return;
      dlProgress[d.id] = { status: d.status || "", percent: d.percent || 0, done: !!d.done, error: d.error || "" };
      paintEnvSoon();
    });
    on("term_dev", d => {
      if (!d || !d.id) return;
      const key = d.instance_id || d.id;
      devProgress[key] = { status: d.status || "", done: !!d.done, error: d.error || "" };
      if (d.done && !d.error) setTimeout(() => { if (devProgress[key] && devProgress[key].done) { delete devProgress[key]; paintEnvSoon(); } }, 4000);
      paintEnvSoon();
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
      if (!fr || !fr.ok || !fr.img_b64) return;
      if (embeds.size) embeds.forEach(e => e.frame(fr));
      if (!hostEl || !hostEl.isConnected) { if (streamInstId) stopDeskPoll(); return; }
      const t = activeTab();
      if (!t || t.instance_id !== fr.instance_id || tabMode(t) === "terminal") return;
      lastStreamAt = Date.now();
      // v0.24.1: frames that arrive faster than the screen draws are dropped; only the newest is decoded.
      frameQ = fr;
      if (frameRaf) return;
      frameRaf = requestAnimationFrame(() => {
        frameRaf = 0;
        const f = frameQ; frameQ = null;
        const cur = activeTab();
        const deskStage = hostEl && hostEl.querySelector(".tm-dstage");
        if (!f || !deskStage || !cur || cur.instance_id !== f.instance_id) return;
        renderDesktopFrameResult(deskStage, cur, f);
      });
    });
    on("desktop_boot", b => {
      if (!b || !b.instance_id) return;
      deskBoot[b.instance_id] = { step: b.step, pct: b.pct, msg: b.step === "failed" ? "" : (b.msg || ""), at: Date.now() };
      embeds.forEach(e => e.boot(b));
      const t = activeTab();
      if (!hostEl || !hostEl.isConnected || !t || t.instance_id !== b.instance_id || tabMode(t) === "terminal") return;
      const st = hostEl.querySelector(".tm-dstage");
      if (st && st.querySelector(".tm-boot") && b.step !== "ready" && b.step !== "failed") deskLoading(st, t);
      if (b.step === "ready") paintDesktopFrame(false);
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

  return { mount, openFor, openNewTab, openInstanceDesktop, openEnvModal, refreshCheckpoints, refreshInfo, ownerChanged, zoom, closeActiveTab, embed, showing: termShowing };
})();
window.ArgusTerminal = ArgusTerminal;
