// quiet.js: Argus stops drawing when nobody is looking.
// With software rendering (no GPU, or safe graphics) every running CSS animation repaints the window,
// and each repaint re-blurs every frosted panel behind it, so a single stuck pulse dot kept a core at
// ~60% while the app sat idle. html.argus-quiet pauses every animation and transition when:
//   - the window is hidden or minimised, or
//   - it has been out of focus for 8 s, or
//   - nothing was typed, clicked or moved for 60 s and Argus isn't working on anything.
// Any input or focus wakes it on the same frame. ArgusQuiet.on() lets polling code skip cosmetic work.
(function () {
  "use strict";
  const BLUR_MS = 8000, IDLE_MS = 60000;
  const root = document.documentElement;
  let lastInput = Date.now(), blurredAt = document.hasFocus && !document.hasFocus() ? Date.now() : 0, quiet = false;
  const working = () => {
    try { if (typeof busy !== "undefined" && busy) return true; } catch (e) {}
    return !!document.querySelector(".chat.live, .work.live, .step.run, #screenind:not([hidden])");
  };
  function want() {
    const now = Date.now();
    if (document.hidden) return true;
    if (blurredAt && now - blurredAt >= BLUR_MS) return true;
    if (now - lastInput >= IDLE_MS && !working()) return true;
    return false;
  }
  function set(q) {
    if (q === quiet) return;
    quiet = q;
    root.classList.toggle("argus-quiet", q);
    window.dispatchEvent(new CustomEvent("argus-quiet", { detail: { quiet: q } }));
  }
  const check = () => set(want());
  const wake = () => { lastInput = Date.now(); if (quiet && !document.hidden) set(want()); };
  ["pointerdown", "pointermove", "keydown", "wheel", "touchstart"].forEach(t => window.addEventListener(t, wake, { passive: true, capture: true }));
  window.addEventListener("focus", () => { blurredAt = 0; wake(); });
  window.addEventListener("blur", () => { blurredAt = Date.now(); setTimeout(check, BLUR_MS + 50); });
  document.addEventListener("visibilitychange", () => { if (!document.hidden) lastInput = Date.now(); check(); });
  setInterval(check, 2000); // one cheap check, no IPC, no DOM writes unless the state flips
  window.ArgusQuiet = { on: () => quiet, check, _state: () => ({ quiet, lastInput, blurredAt }) };
})();
