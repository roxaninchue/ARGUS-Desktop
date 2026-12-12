// Desktop shortcuts (Dec 2026). Argus takes these keys before the page or WebKit does, so they act on the app in
// front instead of the whole window:
//   Ctrl + / Ctrl - / Ctrl 0   in the Terminal: its text size (scale.js keeps them for the rest of the app)
//   Ctrl+W                     close the app window in front (Chat, Files, Settings...). Not in the Terminal:
//                              there Ctrl+W deletes a word in the shell, as in every terminal
//   Ctrl+Shift+W               close the terminal tab in front, or the window in front when it is the last tab
//   Ctrl+Shift+T               a new terminal tab (in the Terminal)
//   Alt+F4                     close the window in front
//   Ctrl+Alt+Left / Right      previous / next workspace (also Ctrl+Alt+Up / Down, Ctrl+PageUp / PageDown)
//   Ctrl+Alt+Shift+Left/Right  take the window in front to the previous / next workspace
// Already elsewhere: Ctrl+1..9, 0 switch workspace (os.js), Ctrl+Shift+1..9, 0 send the window there and
// Alt+` cycles windows (wm.js), Super+arrows snap (wm.js), Ctrl+Space the launcher.
const ArgusKeys = (() => {
  const WM = () => window.ArgusWM;
  const desktop = () => document.documentElement.classList.contains("os-desktop");
  const ORDER = ["1", "2", "3", "4", "5", "6", "7", "8", "9", "0"];

  // The terminal has the keyboard: focus is inside an xterm, or the Terminal window is in front.
  function inTerminal() {
    const a = document.activeElement;
    if (a && a.closest && a.closest(".xterm, .tm-shell")) return true;
    return !!(WM() && desktop() && WM().front === "terminal");
  }
  const busy = () => (window.ArgusLauncher && ArgusLauncher.isOpen) || document.body.classList.contains("orb");
  const eat = e => { e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation(); };

  function closeFront() {
    const W = WM(); if (!W || !desktop()) return false;
    const id = W.front; if (!id || !W.isOpen(id)) return false;
    if (window.AppWin && AppWin.handles(id)) AppWin.close(id); else W.close(id);
    return true;
  }
  function curWS() { const b = document.querySelector("#osRail [data-ws].on"); return b ? b.dataset.ws : "1"; }
  function stepWS(d, take) {
    const W = WM(); if (!W || !desktop()) return false;
    const from = curWS(), to = ORDER[(ORDER.indexOf(from) + d + ORDER.length) % ORDER.length];
    const id = W.front;
    if (take && id && W.isOpen(id)) W.moveTo(id, to);
    const b = document.querySelector(`#osRail [data-ws="${to}"]`); if (b) b.click(); // os.js switchWS, rail and all
    if (take && id) setTimeout(() => W.focus(id), 0);
    return true;
  }

  addEventListener("keydown", e => {
    if (e.repeat && e.key !== "=" && e.key !== "+" && e.key !== "-") return;
    const ctrl = e.ctrlKey || e.metaKey, k = e.key;
    // Terminal text size, ahead of scale.js's app-wide one.
    if (ctrl && !e.altKey && inTerminal() && window.ArgusTerminal && ArgusTerminal.zoom) {
      if (k === "=" || k === "+") { eat(e); ArgusTerminal.zoom(1); return; }
      if (k === "-" || k === "_") { eat(e); ArgusTerminal.zoom(-1); return; }
      if (k === "0" && !e.shiftKey) { eat(e); ArgusTerminal.zoom(0); return; }
    }
    if (busy()) return;
    const key = k.length === 1 ? k.toLowerCase() : k;
    if (ctrl && e.shiftKey && !e.altKey && key === "t" && inTerminal() && window.ArgusTerminal) { eat(e); ArgusTerminal.openNewTab("host"); return; }
    if (ctrl && e.shiftKey && !e.altKey && key === "w") {
      eat(e);
      if (inTerminal() && window.ArgusTerminal && ArgusTerminal.closeActiveTab && ArgusTerminal.closeActiveTab()) return;
      closeFront(); return;
    }
    if (ctrl && !e.shiftKey && !e.altKey && key === "w" && !inTerminal()) { if (closeFront()) eat(e); else e.preventDefault(); return; }
    if (e.altKey && !ctrl && k === "F4") { if (closeFront()) eat(e); return; }
    const arrow = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 }[k];
    if (e.ctrlKey && e.altKey && arrow) { if (stepWS(arrow, e.shiftKey)) eat(e); return; }
    if (e.ctrlKey && !e.altKey && !e.shiftKey && (k === "PageUp" || k === "PageDown") && !inTerminal()) { if (stepWS(k === "PageUp" ? -1 : 1, false)) eat(e); }
  }, true);

  return { inTerminal, closeFront, stepWS };
})();
window.ArgusKeys = ArgusKeys;
