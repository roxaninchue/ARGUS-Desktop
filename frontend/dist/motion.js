// Motion tokens (Motion.kt): ArgusMotion.enabled is false when the OS asks for reduced motion or the user turned on
// Settings › Reduce motion. ArgusMotion.sync() re-reads both (the Settings toggle calls it) and fires a
// "argusmotion" event on window; every animation (emblems, stream drop + shimmer, edge particles, progress bars)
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
