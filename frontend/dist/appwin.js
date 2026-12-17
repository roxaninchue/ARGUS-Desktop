// Apps as windows (OS shell plan step 4, docs/design/OS-SHELL-PLAN.md). Desktop mode only (os.js turns it on).
// Every app other than Chat opens in a glass window of its own over the wallpaper, next to the Argus (Chat) window:
// Terminal, Files, Browser, Music, Video, Bots, Settings, Memory, Jobs, Schedule, Accounts, Doctor, Learn, Phone and
// Archive. The existing views are mounted in the window body as they are (window.VIEWS / app.js mountView), not
// rewritten. show("terminal") and the rest open the window instead of replacing the chat, so the chat stays where it
// is. The Dock's side pane folds in: "beside the chat" means the app window snapped to the right half with the Argus
// window on the left. Each workspace keeps which app windows are open on it and where (wm.js); a window open on
// no workspace is unmounted, which lets go of the terminal or browser session it held.
const AppWin = (() => {
  const APPS = {
    terminal: { name: "Terminal", icon: "square-terminal", single: true },
    files: { name: "Files", icon: "folder" },
    browser: { name: "Browser", icon: "globe", single: true, min: { w: 600, h: 420 } },
    music: { name: "Music", icon: "music" },
    video: { name: "Video", icon: "film" },
    bots: { name: "Bots", icon: "bot", min: { w: 600, h: 440 } },
    settings: { name: "Settings", icon: "settings", min: { w: 680, h: 440 } },
    memory: { name: "Memory", icon: "brain" },
    jobs: { name: "Jobs", icon: "list-checks" },
    schedule: { name: "Schedule", icon: "clock" },
    accounts: { name: "Accounts", icon: "key-round" },
    doctor: { name: "Doctor", icon: "stethoscope" },
    learn: { name: "Learn", icon: "graduation-cap" },
    phone: { name: "Phone", icon: "smartphone" },
    archive: { name: "Archive", icon: "archive" },
    store: { name: "Extensions", icon: "blocks", min: { w: 640, h: 440 } },
  };
  // min: the smallest the window may be dragged to, where its layout still shows everything (toolbar, sidebar,
  // settings column). Apps without one get the window manager's 520x360.
  // Views that are one app under another name: the Accounts window shows connector and MCP pages too.
  const ALIAS = { connector: "accounts", connectors: "accounts", mcp: "accounts" };
  const appOf = v => ALIAS[v] || v;
  const wins = new Map();          // app id -> { el, body, view, arg }
  let host = null, cascade = 0;
  const WM = () => window.ArgusWM;
  const on = () => !!(window.ArgusOS && ArgusOS.isOn() && WM());
  const svg = (n, c) => (window.Lucide && Lucide.svg ? Lucide.svg(n, c || "i sm") : "");
  const handles = v => on() && !!APPS[appOf(v)];

  // Views that keep state while on screen (video.js) save it when their window body is emptied.
  const unmounted = () => window.dispatchEvent(new Event("argus-appwin-unmount"));
  function hostEl() {
    if (!host) { host = document.createElement("div"); host.id = "osApps"; document.body.append(host); }
    return host;
  }

  function build(id) {
    let w = wins.get(id);
    if (w) return w;
    const a = APPS[id];
    const el = document.createElement("section");
    el.className = "aw"; el.id = "aw-" + id; el.dataset.app = id;
    el.setAttribute("role", "dialog"); el.setAttribute("aria-label", a.name);
    el.innerHTML = `<header class="aw-bar"><span class="aw-ic aw-ic-${id}">${svg(a.icon)}</span><span class="aw-title">${a.name}</span><span class="grow"></span>
      <div class="winctl"><button type="button" data-w="min" title="Minimise" aria-label="Minimise"><svg class="i sm" viewBox="0 0 16 16"><path d="M3.5 8.5h9"/></svg></button><button type="button" data-w="max" title="Maximise" aria-label="Maximise"><svg class="i sm" viewBox="0 0 16 16"><rect x="3.5" y="3.5" width="9" height="9"/></svg></button><button type="button" data-w="close" class="close" title="Close" aria-label="Close">${svg("x")}</button></div></header>
      <div class="aw-body dk-body"></div>`;
    hostEl().append(el);
    const bar = el.querySelector(".aw-bar"), b = s => el.querySelector(`.winctl [data-w=${s}]`);
    b("min").onclick = e => { e.stopPropagation(); WM().minimise(id); };
    b("max").onclick = e => { e.stopPropagation(); WM().toggleMax(id); };
    b("close").onclick = e => { e.stopPropagation(); close(id); };
    w = { el, body: el.querySelector(".aw-body"), view: "", arg: undefined };
    wins.set(id, w);
    WM().register(id, el, { bar, title: a.name, min: a.min });
    return w;
  }

  // Draw the view in the window body. The views were written for #view: mountView (app.js) runs the same
  // function show() would, into this body instead.
  // One mount at a time per window: a second open() while a view is still drawing waits for it, so two views never
  // draw into the same body.
  function mount(id, v, arg) {
    const w = build(id);
    w.mounting = true;
    // Known at once, not when the queued draw starts: a second open() in the same tick (a button and the view's own
    // openFor) saw the old view and drew the window again, mounting the Terminal twice.
    w.view = v; w.arg = arg;
    return (w.q = (w.q || Promise.resolve()).then(() => draw(w, id, v, arg)));
  }
  async function draw(w, id, v, arg) {
    w.view = v; w.arg = arg; w.mounting = true;
    w.body.innerHTML = ""; unmounted();
    w.el.querySelector(".aw-title").textContent = (window.ArgusViews && ArgusViews.find(v) && ArgusViews.find(v).name) || APPS[id].name;
    try {
      if (typeof mountView === "function") await mountView(v, w.body, arg);
      else if (window.VIEWS && VIEWS[v]) await VIEWS[v](w.body, arg);
    } catch (e) { console.error("app window " + id, e); }
    finally { w.mounting = false; }
  }

  // The rectangle a window gets the first time it opens on a workspace: cascaded from the centre.
  function firstRect(id) {
    const d = WM().desk(), m = WM().minOf(id), w = Math.min(d.w, Math.max(m.w, Math.min(d.w - 60, Math.max(560, Math.round(d.w * .62))))), h = Math.min(d.h, Math.max(m.h, Math.min(d.h - 40, Math.max(380, Math.round(d.h * .72)))));
    const off = (cascade++ % 6) * 44;
    return { state: "normal", snap: "", x: d.x + Math.round((d.w - w) / 2) - 70 + off, y: d.y + Math.round((d.h - h) / 2) - 40 + off, w, h };
  }

  // Open (or bring forward) an app's window on this workspace. A view argument (a Settings section, a
  // connector) redraws it there; without one an already-drawn window is just brought forward.
  async function open(v, arg, opts = {}) {
    if (!handles(v)) return false;
    const id = appOf(v);
    // Terminal and Browser are one each: if the Argus window shows one full, it lets go first.
    if (APPS[id].single && typeof view !== "undefined" && view === id && typeof window.show === "function") {
      await window.show("work");
    }
    const w = build(id);
    const fresh = !w.body.firstElementChild;
    const was = WM().state(id);
    WM().open(id, opts.beside ? { state: "normal", snap: "right" } : firstRect(id));
    if (opts.beside && (!was || !was.open)) besideChat(id);
    if ((fresh && !w.mounting) || arg !== undefined || w.view !== v) await mount(id, v, arg);
    WM().focus(id);
    return true;
  }

  // The Dock's "beside the chat": the app on the right half, the Argus window on the left.
  function besideChat(id) {
    WM().snap(id, "right");
    const m = WM().state("main");
    if (m && m.open && m.state !== "min" && !(m.state === "normal" && m.snap === "left")) WM().snap("main", "left");
  }

  function close(id) {
    WM().close(id);
    const w = wins.get(id);
    if (w && !WM().anywhere(id)) { w.body.innerHTML = ""; w.view = ""; unmounted(); } // nothing holds it now: let the session go
  }

  // A workspace switch or a fresh load can show windows that are open in the saved layout but not drawn yet.
  function restore() {
    if (!on()) return;
    WM().ids().forEach(id => {
      if (!APPS[id]) return;
      const w = wins.get(id);
      if (!w || (!w.body.firstElementChild && !w.mounting)) mount(id, (w && w.view) || id, w && w.arg);
    });
  }

  // Is this view on screen in any window? Replaces view === "x" checks for the views that can be windows.
  function shows(v) {
    if (!on()) return false;
    const id = appOf(v), w = wins.get(id);
    return !!(w && w.body.firstElementChild && WM().isOpen(id) && (w.view === v || (v === id && !ALIAS[w.view])));
  }
  const openApps = () => [...wins.keys()].filter(id => WM().anywhere(id));

  return { open, close, restore, shows, handles, openApps, APPS, appOf, get wins() { return wins; } };
})();
window.AppWin = AppWin;
// view === "x" for the main view, or "x" open in an app window (desktop mode). Views that redraw when their data
// changes ask this instead of reading `view` directly.
function viewShown(v) { return (typeof view !== "undefined" && view === v) || !!(window.AppWin && AppWin.shows(v)); }
window.viewShown = viewShown;
