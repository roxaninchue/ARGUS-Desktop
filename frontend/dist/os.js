// Desktop mode (OS shell plan step 1, docs/design/OS-SHELL-PLAN.md). When this launch runs as the desktop shell
// (Go: desktopmode.go, fullscreen and frameless), draw the wallpaper and the frosted border (os.css) and keep the
// wallpaper on the earth of the current Look. F11 leaves fullscreen and comes back.
// Settings › Appearance › Desktop mode saves the setting; the frame changes at the next launch.
const ArgusOS = (() => {
  const FALLBACK = "looks/img/earth-graphite.jpg"; // Classic has no earth: the desktop still gets Night Lights
  let on = false;
  const API = () => (window.go && window.go.main && window.go.main.App) || {};
  function wallpaper() {
    const l = window.ArgusLooks && ArgusLooks.LOOKS.find(x => x.id === ArgusLooks.get());
    return (l && l.img) || FALLBACK;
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
  }
  window.addEventListener("arguslook", paint);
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
  return { start, paint, renderGroup, isOn: () => on };
})();
window.ArgusOS = ArgusOS;
