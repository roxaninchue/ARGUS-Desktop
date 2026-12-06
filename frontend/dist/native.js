// Argus is an app, not a web page (0.24.3, native.css). The web view's own browser habits are
// switched off: a double click on empty space highlights nothing, there is no Reload / Print /
// View source / Save page, Ctrl+wheel and pinch don't zoom the whole window, Ctrl+A only selects
// inside a field (or a reply you're reading), pictures and links don't drag out, the browser's
// right-click menu only shows where there's text to copy or paste, and a middle click on a link
// opens nothing. App shortcuts still work: this only cancels the browser's default.
(() => {
  const EDIT = "input, textarea, select, [contenteditable]:not([contenteditable=false])";
  const TEXT = EDIT + ", .md, .md2, .bubble, .utext, .uqtext, .msgtext, .qtext, .sbtext, pre, code, kbd, samp, .cmd, .xterm, .selectable, [data-selectable]";
  const el = t => (t && t.nodeType === 1 ? t : t && t.parentElement) || null;
  const editable = t => { const e = el(t); return !!(e && e.closest && e.closest(EDIT)); };
  const textual = t => { const e = el(t); return !!(e && e.closest && e.closest(TEXT)); };
  const hasSelection = () => { const s = window.getSelection && window.getSelection(); return !!(s && !s.isCollapsed && String(s).trim()); };

  // Browser shortcuts that make no sense in an app. Key = lower-case key, with ctrl/cmd held.
  const BLOCK_MOD = new Set(["r", "p", "u", "s", "o", "g", "j", "h", "n", "=", "+", "-", "_", "0"]);
  function onKey(e) {
    const k = (e.key || "").toLowerCase();
    const mod = e.ctrlKey || e.metaKey;
    if (k === "f5" || k === "browserback" || k === "browserforward" || k === "browserrefresh" || (k === "f7") || (k === "f12" && !e.altKey)) { e.preventDefault(); return; }
    if (e.altKey && (k === "arrowleft" || k === "arrowright") && !editable(e.target)) { e.preventDefault(); return; }
    if (!mod || e.altKey) return;
    if (k === "a" && !e.shiftKey) {
      if (editable(e.target)) return;
      e.preventDefault();
      // Inside a reply you're reading, Ctrl+A selects that reply, not the whole window.
      const s = window.getSelection && window.getSelection();
      const at = s && s.anchorNode && el(s.anchorNode);
      const box = at && at.closest && at.closest(".md, .md2, .bubble, pre, .cmd");
      if (box && s.selectAllChildren) s.selectAllChildren(box);
      return;
    }
    if (k === "r" || (k === "i" && e.shiftKey) || (k === "c" && e.shiftKey && !editable(e.target))) { e.preventDefault(); return; }
    if (BLOCK_MOD.has(k)) e.preventDefault(); // the app's own handler for the same keys still runs
  }

  function onWheel(e) { if (e.ctrlKey || e.metaKey) e.preventDefault(); } // whole-window zoom; a canvas zooms itself
  function onGesture(e) { e.preventDefault(); }

  function onMouseDown(e) {
    // A double (or triple) click on empty space or a control selects nothing.
    if (e.detail > 1 && !textual(e.target)) e.preventDefault();
    // Middle click: no autoscroll circle.
    if (e.button === 1 && !textual(e.target)) e.preventDefault();
  }
  function onAux(e) { if (e.button === 1) { const a = el(e.target); if (a && a.closest && a.closest("a")) e.preventDefault(); } }

  function onDragStart(e) {
    const t = el(e.target);
    if (!t) return;
    if (t.closest && t.closest('[draggable="true"]')) return; // the app's own drag (sorting, chips)
    if (editable(t)) return;
    if (t.matches && t.matches("img, a, svg, video, canvas") || (t.closest && t.closest("a"))) { e.preventDefault(); return; }
    if (!hasSelection()) e.preventDefault();
  }

  function onContext(e) {
    if (e.defaultPrevented) return; // the app showed its own menu
    if (editable(e.target)) return;            // cut, copy, paste
    if (textual(e.target) && hasSelection()) return; // copy what you selected
    e.preventDefault();                        // never Back / Reload / Inspect
  }

  function onSelectStart(e) {
    if (!textual(e.target)) e.preventDefault();
  }

  const opts = { passive: false };
  addEventListener("keydown", onKey, true);
  // perf (Dec 2026): a non-passive wheel listener on the window makes every scroll wait for the page's script before it
  // can move, which is what made the chat stutter whenever the app was busy. The listener that blocks Ctrl/Cmd+wheel
  // zoom is now attached only while Ctrl or Cmd is held, so ordinary scrolling stays on the fast path.
  let zoomGuard = false;
  const guardOn = () => { if (!zoomGuard) { zoomGuard = true; addEventListener("wheel", onWheel, opts); } };
  const guardOff = () => { if (zoomGuard) { zoomGuard = false; removeEventListener("wheel", onWheel, opts); } };
  addEventListener("keydown", e => { if (e.key === "Control" || e.key === "Meta" || e.ctrlKey || e.metaKey) guardOn(); }, true);
  addEventListener("keyup", e => { if (!e.ctrlKey && !e.metaKey) guardOff(); }, true);
  addEventListener("blur", guardOff);
  // A trackpad pinch arrives as a wheel event with ctrlKey set and no key press: the first one is caught here.
  addEventListener("wheel", e => { if (e.ctrlKey || e.metaKey) guardOn(); }, { passive: true });
  addEventListener("gesturestart", onGesture, opts);
  addEventListener("gesturechange", onGesture, opts);
  addEventListener("mousedown", onMouseDown, true);
  addEventListener("auxclick", onAux, true);
  addEventListener("dragstart", onDragStart, true);
  addEventListener("contextmenu", onContext); // bubble phase: the app's own menus run first
  document.addEventListener("selectstart", onSelectStart, true);
  window.ArgusNative = { editable, textual, BLOCK_MOD };
})();
