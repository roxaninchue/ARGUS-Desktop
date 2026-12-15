// Resize edges only where the window really has an edge (Dec 2026, the owner: "in full screen I just can't click the
// chat box, nothing happens").
//
// A frameless Wails window resizes itself from the page: on every mousemove the Wails runtime marks a resize edge
// when the pointer is within flags.borderThickness px of window.outerWidth / outerHeight, and its mousedown then
// starts the resize and calls preventDefault, so the press never focuses anything. Two things go wrong in Desktop
// mode, which launches fullscreen (WindowStartState) rather than through WindowFullscreen():
//   1. enableResize stays on (only WindowFullscreen turns it off), though a fullscreen window has nothing to resize.
//   2. WebKitGTK can report outerWidth / outerHeight from the window's size before it went fullscreen (1180x780),
//      so everything right of x≈1174 or below y≈774 counted as an edge: on a 1080p screen the chat box, at the
//      bottom, took the press as a resize and never got the caret. Buttons still worked (preventDefault on
//      mousedown doesn't stop a click), which is why only typing seemed broken.
// This runs before the Wails handlers (capture on mousedown) and after them (mousemove): a resize edge is kept only
// when the pointer is near the edge of the page as it is now (innerWidth / innerHeight) and the window isn't
// fullscreen. Anything else is cleared, with the cursor put back.
(() => {
  const flags = () => (window.wails && window.wails.flags) || null;
  const fullscreen = () => {
    if (document.fullscreenElement || document.webkitFullscreenElement) return true;
    const s = window.screen || {};
    return !!(s.width && s.height && window.innerWidth >= s.width - 1 && window.innerHeight >= s.height - 1);
  };
  // realEdge: is (x, y) within the border of the page as it is now?
  function realEdge(x, y, t) {
    if (fullscreen()) return false;
    const W = window.innerWidth, H = window.innerHeight;
    return x < t || y < t || W - x < t || H - y < t;
  }
  function check(e) {
    const f = flags();
    if (!f || !f.resizeEdge) return;
    if (realEdge(e.clientX, e.clientY, f.borderThickness || 6)) return;
    f.resizeEdge = undefined;
    document.documentElement.style.cursor = f.defaultCursor || "";
  }
  // Capture: runs before the Wails mousedown handler (bubble, on window), so the press reaches the page.
  window.addEventListener("mousedown", check, true);
  // Bubble, added after the Wails runtime's own: undoes a resize cursor it set in the wrong place.
  window.addEventListener("mousemove", check);
  window.ArgusEdgeGuard = { realEdge, fullscreen };
})();
