// Light/dark always one click away: a sun/moon button in the top bar (and the orb bar).
// Click flips between light and dark; right-click goes back to following the system.
// Settings › Appearance keeps the full System / Light / Dark choice.
const Theme = (() => {
  const SUN = Lucide.svg("sun", "i sm");
  const MOON = Lucide.svg("moon", "i sm");
  const isDark = () => document.documentElement.dataset.theme === "dark";

  function paint() {
    const dark = isDark(), sys = !S || !S.prefs || (S.prefs.theme || "system") === "system";
    const tip = `${dark ? "Switch to light" : "Switch to dark"}${sys ? " · following your system" : " · right-click to follow your system"}`;
    document.querySelectorAll(".themebtn").forEach(b => {
      b.innerHTML = dark ? MOON : SUN;
      b.title = tip; b.setAttribute("aria-label", tip);
      b.classList.toggle("sys", sys);
    });
  }

  async function set(t) {
    if (S && S.prefs) S.prefs.theme = t;
    document.documentElement.classList.add("themefade");
    applyTheme();
    setTimeout(() => document.documentElement.classList.remove("themefade"), 320);
    try { await API().SetTheme(t); } catch (e) {}
    if (viewShown("settings") && typeof settingsSection !== "undefined" && settingsSection === "appearance") show("settings", "appearance");
  }
  function setMotion(on) {
    localStorage.setItem('argus.reduceMotion', on ? '0' : '1');
    if (window.ArgusMotion && typeof window.ArgusMotion.sync === 'function') window.ArgusMotion.sync();
    else if (window.ArgusMotion) window.ArgusMotion.enabled = !on;
    const onEl = document.querySelector('#reduceMotionToggle');
    if (onEl) onEl.checked = !on;
  }
  function wire(b) {
    b.onclick = e => { e.stopPropagation(); set(isDark() ? "light" : "dark"); };
    b.oncontextmenu = e => { e.preventDefault(); set("system"); };
    b.style.setProperty("--wails-draggable", "no-drag");
  }

  // Every applyTheme (boot, Settings, /theme, the system switching) repaints the icon.
  const base = window.applyTheme;
  window.applyTheme = function () { base(); paint(); };

  document.querySelectorAll(".themebtn").forEach(wire);
  // The orb bar is built on demand; wire its button when it appears.
  // perf (Dec 2026): one lookup per frame, not one per mutation batch (each streamed frame, each terminal repaint).
  let tq = 0;
  new MutationObserver(() => { if (!tq) tq = requestAnimationFrame(() => { tq = 0; document.querySelectorAll(".themebtn:not([data-w])").forEach(b => { b.dataset.w = "1"; wire(b); paint(); }); }); })
    .observe(document.body, { childList: true, subtree: true });
  paint();
  return { set, paint, setMotion };
})();
