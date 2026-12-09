// 0.24.5 Side panes (dock.js): Files, Terminal and Browser open in a pane beside the chat instead of taking the
// whole window. The pane has its own switch (Files · Terminal · Browser), a resize edge, "Open full view" (the
// old full-window view, with "Dock beside chat" in its Exit chip to come back) and Close. Its kind and width are
// remembered. In a narrow window there is no room beside the chat, so these open full as before.
const Dock = (() => {
  const vw = () => (window.ArgusWM && ArgusWM.width) ? ArgusWM.width() : window.innerWidth; // window width in desktop mode

  const KINDS = [["files", "Files", "folder"], ["terminal", "Terminal", "square-terminal"], ["browser", "Browser", "globe"]];
  const DOCKABLE = new Set(KINDS.map(k => k[0]));
  const KIND_KEY = "argus-dock-kind", W_KEY = "argus-dock-width", OPEN_KEY = "argus-dock-open";
  const MIN_W = 360, MIN_CHAT = 440, NARROW = 1000;
  const ic = (n, c = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(n, c) : "");
  let kind = null;      // what the pane shows now (null: closed)
  let pane = null, body = null;

  // OS shell step 4: in Desktop mode the side pane folds into the window manager. "Beside the chat" is the app's
  // own window snapped to the right half, the Argus window on the left (appwin.js); there is always room.
  const desk = () => !!(window.ArgusOS && ArgusOS.isOn() && window.AppWin);
  const roomy = () => desk() || vw() >= NARROW;
  const isOpen = () => !!(kind && pane && !pane.hidden);

  function build() {
    if (pane) return;
    const ws = document.getElementById("workspace"), v = document.getElementById("view");
    if (!ws || !v) return;
    pane = document.createElement("aside");
    pane.id = "dockPane"; pane.className = "dock"; pane.hidden = true;
    pane.setAttribute("aria-label", "Side pane");
    pane.innerHTML = `<div class="dk-edge" title="Drag to resize" aria-hidden="true"></div>
      <div class="dk-win">
        <div class="dk-hd">
          <div class="dk-seg" role="tablist">${KINDS.map(([k, n, i]) => `<button type="button" role="tab" data-k="${k}">${ic(i)}<span>${n}</span></button>`).join("")}</div>
          <span class="grow"></span>
          <button type="button" class="dk-ib dk-full" title="Open full view" aria-label="Open full view">${ic("maximize-2")}</button>
          <button type="button" class="dk-ib dk-close" title="Close pane" aria-label="Close pane">${ic("x")}</button>
        </div>
        <div class="dk-body"></div>
      </div>`;
    v.after(pane);
    body = pane.querySelector(".dk-body");
    pane.querySelectorAll(".dk-seg button").forEach(b => b.onclick = () => open(b.dataset.k));
    pane.querySelector(".dk-full").onclick = () => full();
    pane.querySelector(".dk-close").onclick = () => close();
    wireResize(pane.querySelector(".dk-edge"));
    applyWidth(+localStorage.getItem(W_KEY) || 0);
  }

  // Width: remembered; never so wide that the chat gets less than MIN_CHAT.
  function maxW() {
    const ws = document.getElementById("workspace");
    const total = ws ? ws.getBoundingClientRect().width : vw();
    const others = [...(ws ? ws.children : [])].filter(c => c !== pane && !c.contains(pane) && c.id !== "view" && !c.hidden && !c.classList.contains("pg-over") && c.dataset.place !== "float").reduce((s, c) => s + c.getBoundingClientRect().width, 0);
    return Math.max(MIN_W, total - others - MIN_CHAT);
  }
  function applyWidth(w) {
    if (!pane) return;
    if (!w) w = Math.round(vw() * 0.42);
    w = Math.max(MIN_W, Math.min(maxW(), w));
    pane.style.width = w + "px";
    return w;
  }
  function wireResize(edge) {
    edge.addEventListener("pointerdown", e => {
      e.preventDefault();
      edge.setPointerCapture(e.pointerId);
      const x0 = e.clientX, w0 = pane.getBoundingClientRect().width;
      document.body.classList.add("dk-resizing");
      const move = ev => applyWidth(w0 + (x0 - ev.clientX));
      const up = () => {
        edge.removeEventListener("pointermove", move); edge.removeEventListener("pointerup", up); edge.removeEventListener("pointercancel", up);
        document.body.classList.remove("dk-resizing");
        try { localStorage.setItem(W_KEY, Math.round(pane.getBoundingClientRect().width)); } catch (err) {}
      };
      edge.addEventListener("pointermove", move); edge.addEventListener("pointerup", up); edge.addEventListener("pointercancel", up);
    });
    edge.addEventListener("dblclick", () => { try { localStorage.removeItem(W_KEY); } catch (err) {} applyWidth(0); });
  }
  window.addEventListener("resize", () => { if (isOpen()) applyWidth(pane.getBoundingClientRect().width); if (isOpen() && !roomy()) full(); });

  // Open a view in the pane. A narrow window has no room for it, so it opens full instead.
  async function open(k, opts = {}) {
    if (!DOCKABLE.has(k)) return;
    if (desk()) { if (isOpen()) close(); await AppWin.open(k, undefined, { beside: true }); return; }
    if (!roomy() && !opts.force) { await origShow(k); return; }
    build(); if (!pane) { await origShow(k); return; }
    // The same view can't live in two places (Terminal and Browser are one each): leave its full view first.
    if (typeof view !== "undefined" && view === k) await origShow("work");
    if (kind === k && isOpen() && body.firstElementChild) { paintHead(); return; }
    kind = k;
    pane.hidden = false; pane.dataset.kind = k;
    document.body.classList.add("has-dock");
    applyWidth(+localStorage.getItem(W_KEY) || 0);
    body.innerHTML = "";
    try { localStorage.setItem(KIND_KEY, k); localStorage.setItem(OPEN_KEY, "1"); } catch (e) {}
    paintHead();
    const mount = window.VIEWS && window.VIEWS[k];
    if (mount) await mount(body);
    sync();
  }

  function close() {
    if (!pane) return;
    pane.hidden = true; body.innerHTML = ""; kind = null; delete pane.dataset.kind;
    document.body.classList.remove("has-dock");
    try { localStorage.setItem(OPEN_KEY, "0"); } catch (e) {}
    sync();
  }

  // The pane's view, full window (the pane closes; the Exit chip's "Dock beside chat" brings it back).
  async function full() {
    const k = kind;
    close();
    if (k) await origShow(k);
    chip();
  }

  function paintHead() {
    if (!pane) return;
    pane.querySelectorAll(".dk-seg button").forEach(b => { const on = b.dataset.k === kind; b.classList.toggle("on", on); b.setAttribute("aria-selected", on); });
  }

  // Keeps the Overview rows and the Exit chip in step with the pane.
  function sync() {
    if (window.Rails && Rails.sync) { try { Rails.sync(); } catch (e) {} }
    chip();
  }
  function chip() {
    const ex = document.getElementById("exitChip");
    if (!ex || desk()) return;
    let b = document.getElementById("dockBtn");
    const want = typeof view !== "undefined" && DOCKABLE.has(view) && roomy();
    if (!want) { if (b) b.remove(); return; }
    if (!b) {
      b = document.createElement("button");
      b.id = "dockBtn"; b.type = "button"; b.className = "btn ghost xs dk-chipbtn";
      b.title = "Show this beside the chat";
      b.innerHTML = `${ic("panel-right", "i sm")}Dock beside chat`;
      b.onclick = () => open(view);
      ex.querySelector("button") ? ex.querySelector("button").before(b) : ex.append(b);
    }
  }

  // show() of a docked view opens it full: the pane lets go of it first. Every other view keeps the pane.
  let origShow = async v => {};
  function hook() {
    if (typeof window.show !== "function" || window.show.__dock) return;
    origShow = window.show;
    const wrapped = function (v, arg) {
      if (v === kind && isOpen()) { pane.hidden = true; body.innerHTML = ""; kind = null; document.body.classList.remove("has-dock"); try { localStorage.setItem(OPEN_KEY, "0"); } catch (e) {} }
      const r = origShow.call(this, v, arg);
      Promise.resolve(r).then(chip);
      return r;
    };
    wrapped.__dock = true;
    window.show = wrapped;
  }

  function boot() {
    hook();
    build();
    // Bring back the pane that was open last time (only beside the chat, only when there is room).
    // In Desktop mode the saved window layout brings app windows back instead (wm.js, appwin.js).
    if (localStorage.getItem(OPEN_KEY) === "1" && roomy()) {
      const k = localStorage.getItem(KIND_KEY);
      if (DOCKABLE.has(k)) setTimeout(() => { if (!desk()) open(k); }, 400);
    }
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot); else boot();

  const deskKind = () => KINDS.map(x => x[0]).find(k => window.AppWin.shows(k)) || null;
  return { open, close, full, get kind() { return desk() ? deskKind() : isOpen() ? kind : null; }, roomy, DOCKABLE };
})();
window.Dock = Dock;
