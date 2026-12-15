// Motion tokens (Motion.kt): ArgusMotion.enabled is false when the OS asks for reduced motion or the user turned on
// Settings › Reduce motion. ArgusMotion.sync() re-reads both (the Settings toggle calls it) and fires a
// "argusmotion" event on window; every animation (emblems, stream drop + shimmer, progress bars)
// listens for it. CSS animations follow the html.reduce-motion class.
(() => {
  const reduceQuery = matchMedia('(prefers-reduced-motion: reduce)');
  const getPref = () => localStorage.getItem('argus.reduceMotion') === '1';
  function syncMotion() {
    const forced = !!getPref();
    const enabled = !(reduceQuery.matches || forced);
    const was = window.ArgusMotion && window.ArgusMotion.enabled;
    window.ArgusMotion = window.ArgusMotion || {};
    window.ArgusMotion.enabled = enabled;
    window.ArgusMotion.sync = syncMotion;
    // A drop-in for matchMedia('(prefers-reduced-motion: reduce)') that also follows the Settings toggle.
    window.ArgusMotion.query = window.ArgusMotion.query || { get matches() { return !window.ArgusMotion.enabled; }, addEventListener(t, f) { window.addEventListener('argusmotion', f); } };
    document.documentElement.classList.toggle('reduce-motion', !enabled);
    document.documentElement.classList.toggle('motion-off', !enabled);
    document.documentElement.style.setProperty('--motion-enabled', enabled ? '1' : '0');
    if (was !== enabled) window.dispatchEvent(new CustomEvent('argusmotion', { detail: { enabled } }));
    return enabled;
  }
  reduceQuery.addEventListener?.('change', syncMotion);
  window.addEventListener('storage', e => { if (e.key === 'argus.reduceMotion') syncMotion(); });
  syncMotion();
})();

// A card that appears in or leaves the chat changes its height over 200 ms instead of in one frame, so the reply
// under it slides rather than jumps (2026-12-15 review, item 14: a Reconnect card pushed the chat down 148 px at once,
// and dismissing it pulled it back). With motion off, or where the page can't animate, both are instant.
(() => {
  const M = window.ArgusMotion;
  const DUR = 200, EASE = "cubic-bezier(.2, 0, 0, 1)";
  const can = el => M.enabled && el && typeof el.animate === "function" && el.isConnected;
  // The box's own vertical space: what it collapses from and grows to.
  const box = el => {
    const s = getComputedStyle(el);
    return { height: el.getBoundingClientRect().height + "px", paddingTop: s.paddingTop, paddingBottom: s.paddingBottom,
      marginTop: s.marginTop, marginBottom: s.marginBottom, borderTopWidth: s.borderTopWidth, borderBottomWidth: s.borderBottomWidth };
  };
  const flat = { height: "0px", paddingTop: "0px", paddingBottom: "0px", marginTop: "0px", marginBottom: "0px", borderTopWidth: "0px", borderBottomWidth: "0px" };
  M.grow = el => {
    if (!can(el)) return null;
    const full = box(el), ov = el.style.overflow;
    el.style.overflow = "hidden";
    const a = el.animate([{ ...flat, opacity: 0 }, { ...full, opacity: 1 }], { duration: DUR, easing: EASE });
    // The chat followed the bottom when the card was 0 px tall; keep following it to the card's full height.
    a.onfinish = a.oncancel = () => { el.style.overflow = ov; if (typeof scrollDown === "function") scrollDown(); };
    return a;
  };
  M.dismiss = (el, then) => {
    if (!el || el.__leaving) return;
    el.__leaving = true;
    const end = () => { el.remove(); if (then) then(); };
    if (!can(el)) { end(); return; }
    const full = box(el);
    el.style.overflow = "hidden"; el.style.pointerEvents = "none";
    const a = el.animate([{ ...full, opacity: 1 }, { ...flat, opacity: 0 }], { duration: DUR, easing: EASE, fill: "forwards" });
    a.onfinish = a.oncancel = end;
  };
})();
