// Text & interface size setting (scale.js): live typography scale (75%–120%) + Compact spacing toggle.
// Persists in localStorage ("argus.textScale", "argus.compact") and applies immediately at boot.
// Shortcuts: Ctrl/Cmd - (smaller), Ctrl/Cmd +/= (larger), Ctrl/Cmd 0 (reset to 100%).
const ArgusScale = (() => {
  const KEY = "argus.textScale";
  const COMPACT_KEY = "argus.compact";
  const MIN = 0.75, MAX = 1.20;
  const PRESETS = [
    { id: "xs", label: "XS", value: 0.80 },
    { id: "sm", label: "Small", value: 0.88 },
    { id: "md", label: "Medium", value: 0.94 },
    { id: "default", label: "Default", value: 1.00 },
    { id: "lg", label: "Large", value: 1.10 },
  ];

  const clamp = v => Math.round(Math.min(MAX, Math.max(MIN, Number(v) || 1)) * 100) / 100;
  function get() {
    try {
      const raw = localStorage.getItem(KEY);
      return raw ? clamp(parseFloat(raw)) : 1;
    } catch (e) { return 1; }
  }
  function isCompact() {
    try { return localStorage.getItem(COMPACT_KEY) === "1"; } catch (e) { return false; }
  }
  function apply(val = get(), compact = isCompact()) {
    const v = clamp(val);
    const r = document.documentElement;
    r.style.setProperty("--ts", String(v));
    r.dataset.textScale = String(Math.round(v * 100));
    if (compact) r.dataset.compact = "1"; else delete r.dataset.compact;
    window.dispatchEvent(new CustomEvent("argusscale", { detail: { scale: v, compact } }));
    return v;
  }
  function set(val) {
    const v = clamp(val);
    try { v === 1 ? localStorage.removeItem(KEY) : localStorage.setItem(KEY, String(v)); } catch (e) {}
    apply(v, isCompact());
    return v;
  }
  function setCompact(on) {
    const b = !!on;
    try { b ? localStorage.setItem(COMPACT_KEY, "1") : localStorage.removeItem(COMPACT_KEY); } catch (e) {}
    apply(get(), b);
    return b;
  }

  let toastEl = null, toastT = 0;
  function showToast(msg) {
    if (!document.body) return;
    if (!toastEl || !toastEl.isConnected) {
      toastEl = document.createElement("div");
      toastEl.className = "toast htoast";
      document.body.append(toastEl);
    }
    toastEl.textContent = msg;
    clearTimeout(toastT);
    toastT = setTimeout(() => { if (toastEl) { toastEl.remove(); toastEl = null; } }, 1400);
  }

  function step(delta) {
    const next = set(get() + delta);
    showToast(`Text size · ${Math.round(next * 100)}%`);
  }

  // Ctrl/Cmd +/-/0 zoom shortcuts (skip when inside a number input)
  addEventListener("keydown", e => {
    if (!(e.ctrlKey || e.metaKey) || e.altKey) return;
    if (e.key === "-" || e.key === "_") { e.preventDefault(); step(-0.04); }
    else if (e.key === "=" || e.key === "+") { e.preventDefault(); step(0.04); }
    else if (e.key === "0") { e.preventDefault(); set(1); showToast("Text size · 100% (Default)"); }
  });

  // Settings › Appearance › Size card
  function renderGroup(redraw) {
    const g = group("Size", "Adjust text size across Chat, Home, Settings and Files. Shortcuts: Ctrl − / Ctrl + / Ctrl 0.");
    const bx = h("div", "box pad formgrid scale-box");

    const cur = get();
    const pct = Math.round(cur * 100);

    // 1. Preset segmented bar
    const pRow = h("div", "scale-row");
    const seg = h("div", "seg scale-seg");
    const syncUi = val => {
      const p = Math.round(val * 100);
      badge.textContent = p + "%";
      slider.value = String(p);
      resetB.style.visibility = p === 100 ? "hidden" : "visible";
      $$("button", seg).forEach(b => b.classList.toggle("on", Math.abs(parseFloat(b.dataset.v) - val) < 0.015));
    };
    PRESETS.forEach(pr => {
      const b = h("button", Math.abs(cur - pr.value) < 0.015 ? "on" : "", pr.label);
      b.type = "button"; b.dataset.v = String(pr.value);
      b.onclick = () => { const v = set(pr.value); syncUi(v); };
      seg.append(b);
    });
    const badge = h("span", "pill scale-pct", pct + "%");
    const resetB = h("button", "btn ghost xs scale-reset", "Reset");
    resetB.type = "button";
    resetB.style.visibility = pct === 100 ? "hidden" : "visible";
    resetB.onclick = () => { const v = set(1); syncUi(v); };
    pRow.append(seg, h("span", "grow"), badge, resetB);

    // 2. Smooth fine-grained slider
    const sRow = h("div", "scale-slider-row", `<span class="scale-a small">A</span><input type="range" class="scale-range" min="75" max="120" step="2" value="${pct}" aria-label="Text size percentage"><span class="scale-a big">A</span>`);
    const slider = $("input", sRow);
    slider.oninput = () => { const v = set(parseInt(slider.value, 10) / 100); syncUi(v); };

    // 3. Live preview sample
    const prev = h("div", "scale-preview", `<div class="sp-msg">The quick answer stays crisp and easy to scan, even with <code>inline_code</code> and long threads.</div><div class="sp-sub">Preview · scales Chat, composer, sidebar, Home and Files live</div>`);

    // 4. Compact spacing toggle
    const comp = h("label", "toggle", `<input id="compactSpacingToggle" type="checkbox" ${isCompact() ? "checked" : ""}><span><span class="tt">Compact spacing</span><span class="td">Tighter padding and row heights across Chat, Home, Settings and Files.</span></span>`);
    $("input", comp).onchange = e => { setCompact(e.target.checked); };

    bx.append(pRow, sRow, prev, comp);
    g.append(bx);
    return g;
  }

  // Apply saved settings immediately on load
  apply();
  return { get, set, isCompact, setCompact, apply, step, renderGroup, PRESETS };
})();
window.ArgusScale = ArgusScale;
