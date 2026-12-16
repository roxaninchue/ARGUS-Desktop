// The OS window's own buttons and Shut down (2026-12-10; Go: oswin_app.go, internal/oswin).
// In Desktop mode Argus opens full screen with no frame on Windows and macOS (desktopmode.go), so the system
// draws no minimise, close or full screen button and there is nothing to drag the window by. Here:
//  - three buttons in the window bar along the top of the screen (2026-12-15; they were on the rail), in the system's own order (macOS: close, minimise, full screen;
//    Windows: minimise, full screen, close). They act on the real OS window, not the Argus window inside the
//    desktop (that one keeps the top bar's buttons, os.js frame).
//  - once the window leaves full screen, the frosted border at the top and the empty part of the rail drag it,
//    and a double-click there goes back to full screen.
//  - Shut down: the power button on the rail opens Shut down / Log out, and Shut down is in the account menu,
//    the launcher and the command menu (/quit) on every OS and in every mode. It quits Argus past "keep
//    running in the background".
// Linux gets them too (2026-12-14): Desktop mode is frameless full screen there as well, and without them the user
// had no way to minimise, leave full screen or close Argus with the mouse.
const ArgusOSWin = (() => {
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  const svg = n => (window.Lucide && Lucide.svg ? Lucide.svg(n, "i sm") : "");
  const NAME = () => (window.BrandName ? BrandName.NAME : "Argus");
  const LABEL = {
    min: () => "Minimise",
    full: s => (s && s.fullscreen ? "Leave full screen" : "Full screen"),
    close: () => "Close",
  };
  const ICON = { min: () => "minus", full: s => (s && s.fullscreen ? "minimize-2" : "maximize-2"), close: () => "x" };
  let st = null, ctl = null, strip = null, started = false, menu = null;

  async function state() {
    try { const s = API().OSWindowState ? await API().OSWindowState() : null; return s && typeof s === "object" ? s : null; } catch (e) { return null; }
  }

  // apply draws the buttons' look and the drag handle for a window state.
  // The bar's height (--os-top) only exists once os-winctl is on, and the window manager measures the desk from it.
  // OSWindowState answers after the saved windows were already laid out, so on a relaunch snapped and floating
  // windows were placed as if there were no bar and sat under these buttons (2026-12-16: a second set of buttons
  // over the Browser window "when I close and reopen the app"). The last answer is kept, so the first layout has the
  // bar, and a change re-fits every window.
  const HINT = "argus.oswinctl";
  try { if (localStorage.getItem(HINT) === "1") document.documentElement.classList.add("os-winctl"); } catch (e) {}
  function apply(s) {
    st = s;
    const root = document.documentElement;
    const had = root.classList.contains("os-winctl"), has = !!(s && s.controls);
    root.classList.toggle("os-winctl", has);
    try { localStorage.setItem(HINT, has ? "1" : "0"); } catch (e) {}
    if (had !== has) requestAnimationFrame(() => { try { window.dispatchEvent(new Event("resize")); } catch (e) {} }); // wm.js re-fits on resize
    root.classList.toggle("os-drag", !!(s && s.controls && s.draggable));
    root.classList.toggle("os-full", !!(s && s.fullscreen));
    if (!ctl) return;
    const b = ctl.querySelector("[data-os=full]");
    if (b) { b.title = LABEL.full(s); b.setAttribute("aria-label", LABEL.full(s)); b.innerHTML = svg(ICON.full(s)); }
  }

  async function refresh() { const s = await state(); if (s) apply(s); return st; }

  async function act(id) {
    const a = API();
    if (id === "min") {
      // A desktop with no minimised windows (a tiling compositor) drops the request: the window goes to the tray
      // there, or, with no tray, says why nothing happened instead of being a button that does nothing.
      const out = a.OSMinimise ? await a.OSMinimise() : "";
      if (out === "unsupported" && typeof toast === "function") toast("Your desktop doesn't minimise windows. Switch to another workspace to put " + NAME() + " out of the way.", "warn");
      return refresh();
    }
    if (id === "full") {
      const s = a.OSToggleFullscreen ? await a.OSToggleFullscreen() : null;
      if (s && typeof s === "object") apply(s); else await refresh();
      return st;
    }
    if (id === "close") { if (a.OSClose) await a.OSClose(); return st; }
  }

  function buildButtons(s) {
    const order = Array.isArray(s.order) && s.order.length ? s.order : ["min", "full", "close"];
    const el = document.createElement("div");
    el.id = "osWinCtl"; el.className = "oswc " + (s.os === "darwin" ? "oswc-mac" : "oswc-win");
    el.setAttribute("role", "group"); el.setAttribute("aria-label", "Window");
    el.style.setProperty("--wails-draggable", "no-drag");
    order.filter(id => LABEL[id]).forEach(id => {
      const b = document.createElement("button");
      b.type = "button"; b.dataset.os = id; b.className = "oswc-" + id;
      b.title = LABEL[id](s); b.setAttribute("aria-label", LABEL[id](s));
      b.innerHTML = svg(ICON[id](s));
      b.style.setProperty("--wails-draggable", "no-drag");
      b.onclick = e => { e.stopPropagation(); if (e.detail) b.blur(); act(id); }; // a mouse press lets go of focus: the ring stayed lit after minimise as if the button were stuck
      el.append(b);
    });
    return el;
  }

  // The drag strip: the frosted border along the top. It only takes the mouse when the window can move.
  function buildStrip() {
    const el = document.createElement("div");
    el.id = "osDrag"; el.setAttribute("aria-hidden", "true");
    el.style.setProperty("--wails-draggable", "drag");
    el.addEventListener("dblclick", () => act("full"));
    return el;
  }

  // The buttons live in the window bar along the top of the screen (oswin.css), not on the rail.
  function place() { if (ctl && ctl.parentNode !== document.body) document.body.append(ctl); }

  // start runs once from boot (app.js setupFrame).
  async function start() {
    if (started) return;
    started = true;
    addCommands();
    const s = await state();
    if (!s) return;
    apply(s);
    if (!s.controls) return;
    ctl = buildButtons(s); strip = buildStrip();
    document.body.append(strip);
    place();
    apply(s);
    // The rail is drawn by os.js; if it comes later, move the buttons onto it.
    if (!document.getElementById("osRail")) {
      const mo = new MutationObserver(() => { if (document.getElementById("osRail")) { place(); mo.disconnect(); } });
      mo.observe(document.body, { childList: true });
      setTimeout(() => mo.disconnect(), 10000);
    }
    // Leaving or entering full screen (F11, the launcher, the system) resizes the page: read the state again.
    let t = 0;
    window.addEventListener("resize", () => { clearTimeout(t); t = setTimeout(refresh, 150); });
    // A double-click on the empty part of the rail goes back to full screen, like the strip.
    const rail = document.getElementById("osRail");
    if (rail) rail.addEventListener("dblclick", e => { if (st && st.draggable && !e.target.closest("button")) act("full"); });
  }

  // ---------- Shut down ----------
  async function shutdown() {
    closeMenu();
    if (API().QuitApp) await API().QuitApp();
  }

  function closeMenu() {
    if (!menu) return;
    menu.remove(); menu = null;
    document.removeEventListener("mousedown", outside, true);
    document.removeEventListener("keydown", onKey, true);
  }
  const outside = e => { if (menu && !menu.contains(e.target) && !e.target.closest(".or-power")) closeMenu(); };
  const onKey = e => { if (e.key === "Escape") { e.stopPropagation(); closeMenu(); } };

  // powerMenu is the rail's power button: Shut down, or Log out to the user picker.
  function powerMenu(anchor) {
    if (menu) { closeMenu(); return; }
    menu = document.createElement("div");
    menu.id = "osPower"; menu.className = "ospower"; menu.setAttribute("role", "menu");
    menu.style.setProperty("--wails-draggable", "no-drag");
    menu.innerHTML = `<button type="button" role="menuitem" data-p="shutdown">${svg("power")}<span>Shut down ${NAME()}</span></button>` +
      `<button type="button" role="menuitem" data-p="logout">${svg("log-out")}<span>Log out</span></button>`;
    menu.querySelector("[data-p=shutdown]").onclick = e => { e.stopPropagation(); shutdown(); };
    menu.querySelector("[data-p=logout]").onclick = e => { e.stopPropagation(); closeMenu(); if (window.Users && Users.switchUser) Users.switchUser(); };
    document.body.append(menu);
    if (anchor && anchor.getBoundingClientRect) {
      const r = anchor.getBoundingClientRect();
      menu.style.left = Math.round(r.right + 10) + "px";
      menu.style.bottom = Math.max(8, Math.round((window.innerHeight || 0) - r.bottom)) + "px";
    }
    document.addEventListener("mousedown", outside, true);
    document.addEventListener("keydown", onKey, true);
    const first = menu.querySelector("button"); if (first && first.focus) first.focus();
  }

  function addCommands() {
    if (typeof COMMANDS !== "undefined" && Array.isArray(COMMANDS) && !COMMANDS.some(c => c.name === "quit")) {
      COMMANDS.push({ name: "quit", desc: "Shut down " + NAME() + " completely", run: () => shutdown() });
    }
  }

  return { start, refresh, act, shutdown, powerMenu, closeMenu, get state() { return st; } };
})();
window.ArgusOSWin = ArgusOSWin;
