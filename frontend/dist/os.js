// Desktop mode (OS shell plan step 1, docs/design/OS-SHELL-PLAN.md). When this launch runs as the desktop shell
// (Go: desktopmode.go, fullscreen and frameless), draw the wallpaper and the frosted border (os.css) and keep the
// wallpaper on the earth of the current Look. F11 leaves fullscreen and comes back.
// Settings › Appearance › Desktop mode saves the setting; the frame changes at the next launch.
const ArgusOS = (() => {
  // Classic has no earth of its own: the desktop gets the night Earth in dark theme and the sunlit one in light theme,
  // so Classic light's dark text never sits on the night photo.
  const FALLBACK = "looks/img/earth-graphite.jpg", FALLBACK_LIGHT = "looks/img/earth-day.jpg";
  let on = false;
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  function wallpaper() {
    const l = window.ArgusLooks && ArgusLooks.LOOKS.find(x => x.id === ArgusLooks.get());
    const light = document.documentElement.dataset.theme === "light";
    return (l && (light && l.imgLight || l.img)) || (light ? FALLBACK_LIGHT : FALLBACK);
  }
  function paint() {
    if (!on) return;
    const img = wallpaper(), r = document.documentElement.style;
    r.setProperty("--os-wall", `url(${img})`);
    r.setProperty("--os-wall-soft", `url(${img.replace("looks/img/", "looks/img/thumb/")})`);
  }
  function layer(id) {
    let el = document.getElementById(id);
    if (!el) { el = document.createElement("div"); el.id = id; el.setAttribute("aria-hidden", "true"); document.body.prepend(el); }
    return el;
  }
  // start runs once from boot (app.js setupFrame) with S.desktop.
  function start(d) {
    on = !!(d && d.desktop_mode_on);
    document.documentElement.classList.toggle("os-desktop", on);
    if (!on) return;
    layer("osTint"); layer("osWall");
    paint();
    rail();
    if (window.ArgusWM) { // step 3: the Argus window (#app) is the first window; the desktop centre sits behind it
      ArgusWM.buildCentre();
      const app = document.getElementById("app"), top = document.getElementById("top");
      if (app) ArgusWM.register("main", app, { bar: top || app, title: "Argus" });
      ArgusWM.onChange = () => { if (window.AppWin) AppWin.restore(); paintRail(); }; // step 4: app windows come back with their workspace
    }
  }
  const WM = () => window.ArgusWM;
  const winApp = v => !!(window.AppWin && AppWin.handles(v));
  const mainOpen = () => !WM() || WM().isOpen("main");
  // Opening an app shows the Argus window first (restored from minimised or reopened after close) and brings it in
  // front: an open Argus window behind Settings or another app window stays hidden otherwise.
  const openMain = () => { if (!WM()) return; if (!WM().isOpen("main")) WM().open("main"); else WM().focus("main"); };

  // The window buttons setupFrame (app.js) draws on the top bar act on the Argus window, not the OS window.
  function frame(ctl) {
    if (!on || !ctl || !WM()) return;
    const b = s => ctl.querySelector(`[data-w=${s}]`);
    if (b("min")) b("min").onclick = e => { e.stopPropagation(); WM().minimise("main"); };
    if (b("max")) b("max").onclick = e => { e.stopPropagation(); WM().toggleMax("main"); };
    if (b("close")) { b("close").onclick = e => { e.stopPropagation(); WM().close("main"); }; b("close").title = "Close window"; }
  }

  // ---------- the rail (OS shell plan step 2): the taskbar down the left border ----------
  // ARGUS mark (search, the launcher until step 5), workspaces 1-9 and 0, pinned apps, the user badge and the
  // power button. Until the window manager (step 3) an app opens as today's full view, and a workspace remembers
  // the view that was open on it: switching shows it again. A dot marks a workspace that has something open.
  // Saved per user in localStorage ("argus.os.ws.<user>"). Ctrl or Super + 1..9, 0 switches.
  const WS = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "0"];
  const APPS = [
    { id: "chat", name: "Chat", icon: "message-circle", views: ["work", "design", "history", "project"], open: () => window.Shell ? Shell.go("chat") : show("work") },
    { id: "terminal", name: "Terminal", icon: "square-terminal", views: ["terminal"], open: () => show("terminal") },
    { id: "files", name: "Files", icon: "folder", views: ["files"], open: () => show("files") },
    { id: "browser", name: "Browser", icon: "globe", views: ["browser"], open: () => show("browser") },
    { id: "store", name: "Extensions", icon: "blocks", views: ["store"], open: () => show("store") }, // Dec 2026: the big optional features and wallpapers (store.js)
  ];
  const RESTORE = new Set(["home", "work", "terminal", "files", "browser", "bots", "projects", "music", "video", "settings", "memory", "jobs", "schedule", "store"]);
  let user = "", ws = { cur: "1", views: {} }, railEl = null, switching = false;
  const wsKey = () => "argus.os.ws." + (user || "default");
  const svg = (n, c) => (window.Lucide && Lucide.svg ? Lucide.svg(n, c || "i") : "");
  const curView = () => (typeof view !== "undefined" ? view : "");
  function loadWS() {
    try { const v = JSON.parse(localStorage.getItem(wsKey()) || "null"); if (v && WS.includes(v.cur)) ws = { cur: v.cur, views: v.views || {} }; } catch (e) {}
  }
  function saveWS() { try { localStorage.setItem(wsKey(), JSON.stringify(ws)); } catch (e) {} }
  const has = n => { const v = ws.views[n]; return !!v && v !== "home"; };

  function rail() {
    if (railEl) return;
    document.documentElement.classList.add("os-rail");
    railEl = document.createElement("nav"); railEl.id = "osRail"; railEl.setAttribute("aria-label", "Desktop");
    railEl.innerHTML = `<button type="button" class="or-mark" title="Search apps, settings and chats (Ctrl+Space)" aria-label="Search"><img src="logo.svg" alt=""></button>
      <div class="or-mid">
      <div class="or-ws" role="tablist" aria-label="Workspaces">${WS.map(n => `<button type="button" role="tab" data-ws="${n}" title="Workspace ${n} (Ctrl+${n})">${n}</button>`).join("")}</div>
      <span class="or-sep"></span>
      <div class="or-apps">${APPS.map(a => `<button type="button" class="or-app or-${a.id}" data-app="${a.id}" title="${a.name}" aria-label="${a.name}">${svg(a.icon)}</button>`).join("")}
        <div class="or-running"></div>
        <button type="button" class="or-app or-more" title="All apps" aria-label="All apps">${svg("plus")}</button></div>
      </div>
      <span class="or-grow"></span>
      <button type="button" class="or-badge" title="Account and settings" aria-label="Account and settings" data-pop="1"></button>
      <button type="button" class="or-power" title="Shut down or log out" aria-label="Shut down or log out" aria-haspopup="menu">${svg("power")}</button>`;
    document.body.append(railEl);
    railEl.querySelector(".or-mark").onclick = e => { e.stopPropagation(); if (window.ArgusLauncher) ArgusLauncher.toggle(); else { openMain(); if (window.Shell && Shell.search) Shell.search(); } }; // step 5: the launcher
    railEl.querySelectorAll("[data-ws]").forEach(b => b.onclick = () => switchWS(b.dataset.ws));
    // Chat lives in the Argus window; every other app opens its own window (step 4, appwin.js).
    railEl.querySelectorAll("[data-app]").forEach(b => b.onclick = () => {
      const a = APPS.find(x => x.id === b.dataset.app); if (!a) return;
      // Like a taskbar: the app already in front minimises; a minimised one comes back.
      const wid = a.id === "chat" ? "main" : a.id;
      if (WM() && (a.id === "chat" || winApp(a.id)) && WM().isOpen(wid) && WM().front === wid && (a.id !== "chat" || a.views.includes(curView()))) { WM().minimise(wid); return; }
      if (a.id === "chat" || !winApp(a.id)) openMain();
      a.open();
    });
    railEl.querySelector(".or-more").onclick = e => { e.stopPropagation(); if (window.ArgusLauncher) ArgusLauncher.open(); else openMain(); }; // every app and page, in the launcher
    const badge = railEl.querySelector(".or-badge");
    badge.onclick = e => { e.stopPropagation(); if (window.Shell && Shell.avatarMenu) Shell.avatarMenu(badge); };
    // Power: Shut down or Log out (oswin.js). Without it, straight to the user picker as before.
    railEl.querySelector(".or-power").onclick = e => { e.stopPropagation(); if (window.ArgusOSWin) ArgusOSWin.powerMenu(e.currentTarget); else if (window.Users && Users.switchUser) Users.switchUser(); };
    // Every view change lands on the current workspace (show is app.js's global view switch). An app that has a
    // window of its own (step 4) opens there and leaves the Argus window as it is.
    if (typeof show === "function" && !show.osWrapped) {
      const orig = show;
      show = function (v, arg) {
        if (winApp(v)) { const r = AppWin.open(v, arg); Promise.resolve(r).then(paintRail); return r; }
        const r = orig.apply(this, arguments); if (!switching) { ws.views[ws.cur] = curView(); saveWS(); } paintRail(); return r;
      };
      show.osWrapped = true;
    }
    (async () => {
      try { const u = API().UsersState ? await API().UsersState() : null; user = (u && u.current) || ""; } catch (e) {}
      loadWS();
      if (WM()) WM().load(user, ws.cur, Object.keys(ws.views).filter(k => ws.views[k] && ws.views[k] !== "home").concat(["1"]));
      paintRail(); badgePaint();
    })();
    setInterval(badgePaint, 5000); // the account loads after boot and the picture can change; cheap, no IPC
  }

  function switchWS(n) {
    if (!WS.includes(n)) return;
    if (n === ws.cur) return paintRail();
    if (mainOpen()) ws.views[ws.cur] = curView();
    ws.cur = n; saveWS();
    if (WM()) WM().workspace(n);
    if (mainOpen()) { // the Argus window is open here: show what this workspace had in it
      const v = ws.views[n];
      switching = true;
      try {
        if (v === "work" || v === "design") { window.Shell ? Shell.go("chat") : show("work"); }
        else if (v && RESTORE.has(v) && !winApp(v)) show(v);
        else if (window.Shell) Shell.go("home"); else show("home");
      } finally { switching = false; }
      ws.views[n] = curView(); saveWS();
    }
    paintRail();
  }

  function paintRail() {
    if (!railEl) return;
    const v = curView(), open = mainOpen();
    const used = n => (WM() ? WM().has(n) : has(n));
    railEl.querySelectorAll("[data-ws]").forEach(b => {
      const n = b.dataset.ws, cur = n === ws.cur;
      b.classList.toggle("on", cur); b.classList.toggle("has", used(n));
      b.setAttribute("aria-selected", cur ? "true" : "false");
    });
    const running = new Set(WS.filter(used).map(n => n === ws.cur ? v : ws.views[n]));
    const front = WM() ? WM().front : "", appsOpen = new Set(window.AppWin ? AppWin.openApps() : []); // once per paint, not per button
    paintRunning(appsOpen, front);
    railEl.querySelectorAll(".or-apps > [data-app]").forEach(b => {
      const a = APPS.find(x => x.id === b.dataset.app);
      if (a.id !== "chat" && winApp(a.id)) { // its own window: on while it is in front here, running while open anywhere
        b.classList.toggle("on", WM().isOpen(a.id) && front === a.id);
        b.classList.toggle("run", appsOpen.has(a.id));
        return;
      }
      b.classList.toggle("on", open && a.views.includes(v) && (!WM() || front === "main" || !front));
      b.classList.toggle("run", a.views.some(x => running.has(x)));
    });
  }

  // Open app windows with no pinned button (Bots, Settings, Memory…) get one under the pinned apps while they are
  // open, like a taskbar: so a window behind a maximised one can always be brought back (Dec 2026).
  function paintRunning(appsOpen, front) {
    const box = railEl.querySelector(".or-running"); if (!box || !window.AppWin) return;
    const pinned = new Set(APPS.map(a => a.id));
    const ids = [...appsOpen].filter(id => !pinned.has(id) && AppWin.APPS[id]);
    const key = ids.join(",");
    if (box.dataset.key !== key) {
      box.dataset.key = key;
      box.innerHTML = ids.map(id => `<button type="button" class="or-app" data-run="${id}" title="${AppWin.APPS[id].name}" aria-label="${AppWin.APPS[id].name}">${svg(AppWin.APPS[id].icon)}</button>`).join("");
      box.querySelectorAll("[data-run]").forEach(b => b.onclick = () => {
        const id = b.dataset.run;
        if (WM().isOpen(id) && WM().front === id) { WM().minimise(id); return; }
        AppWin.open(id);
      });
    }
    box.querySelectorAll("[data-run]").forEach(b => {
      const id = b.dataset.run;
      b.classList.add("run"); b.classList.toggle("on", WM().isOpen(id) && front === id);
    });
  }

  function badgePaint() {
    const b = railEl && railEl.querySelector(".or-badge"); if (!b) return;
    const u = typeof ACCT !== "undefined" && ACCT && ACCT.signed_in && ACCT.user;
    const key = u ? (u.avatar_url || "") + "|" + (u.name || u.email || "") : "-";
    if (b.dataset.key === key) return;
    b.dataset.key = key; b.innerHTML = "";
    if (u && typeof avatar === "function") b.append(avatar(u)); else b.innerHTML = svg("user");
  }

  window.addEventListener("keydown", e => {
    if (!railEl || e.altKey || e.shiftKey || !(e.ctrlKey || e.metaKey) || !WS.includes(e.key)) return;
    if (document.body.classList.contains("orb")) return;
    e.preventDefault(); switchWS(e.key);
  });
  window.addEventListener("arguslook", paint);
  // Night Lights has a day-side photo for the light theme, so the wallpaper follows a theme switch too (attribute only).
  new MutationObserver(paint).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
  window.addEventListener("argus-wm-focus", () => paintRail());
  window.addEventListener("keydown", e => {
    if (on && e.key === "F11" && !e.ctrlKey && !e.altKey && !e.metaKey) { e.preventDefault(); if (API().ToggleFullscreen) API().ToggleFullscreen(); }
  });

  // Settings › Appearance: the Desktop mode switch.
  function renderGroup() {
    const d = (typeof S !== "undefined" && S && S.desktop) || {};
    const lab = document.createElement("label"); lab.className = "toggle";
    lab.innerHTML = `<input id="desktopModeToggle" type="checkbox" ${d.desktop_mode !== false ? "checked" : ""}><span><span class="tt">Desktop mode</span><span class="td">Open full screen with no window frame, over the earth wallpaper, like a desktop. Off: a normal window. Takes effect the next time you open ${window.BrandName ? BrandName.NAME : "Argus"}. F11 leaves full screen.</span></span>`;
    lab.querySelector("input").onchange = async e => {
      if (!API().SetDesktopMode) return;
      const v = await API().SetDesktopMode(e.target.checked);
      if (v && typeof S !== "undefined" && S) S.desktop = { ...(S.desktop || {}), ...v };
    };
    return lab;
  }
  return { start, paint, renderGroup, switchWS, frame, isOn: () => on, get workspace() { return ws.cur; } };
})();
window.ArgusOS = ArgusOS;
