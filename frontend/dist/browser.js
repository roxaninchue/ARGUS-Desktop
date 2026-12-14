// The built-in browser (0.24.4): Overview › Browser, /browser. A real Chrome-family browser runs
// headless in its own profile (browser_app.go); this view shows its page live (DevTools
// screencast frames) and sends the user's mouse, wheel and keys back to it. Argus uses the same
// browser with its `browser` tool: while it works, the page is Argus's and the bar says what it is
// doing; Take over gives the page to the user (Argus waits), Hand back returns it.
const ArgusBrowser = (() => {
  const api = () => (window.go && window.go.main && window.go.main.App) || {};
  const ic = (name, cls = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "");
  const q = (s, el) => (el || document).querySelector(s);
  const qq = (s, el) => [...(el || document).querySelectorAll(s)];

  let hostEl = null;     // the mounted view
  // #view is reused by every view, so "on screen" is whether our own shell is still in it.
  const isLive = () => !!(hostEl && hostEl.firstElementChild && hostEl.firstElementChild.classList.contains("ab-shell") && hostEl.isConnected);
  let st = { tabs: [], url: "", title: "", driving: false, taken: false, native: false };
  let frame = { w: 0, h: 0 };
  let viewing = false;
  let resizeObs = null, bodyObs = null, resizeTimer = 0, lastSize = "";
  let boundsRaf = 0, lastBoundsKey = "", winResize = null;
  // boundsSeq orders the native view's moves (Go drops one older than the last applied). still is the picture shown
  // in place of the native page while its window is dragged or resized; peeking while it's being taken.
  let boundsSeq = 0, still = null, peeking = false;
  const setBounds = (x, y, w, h, show, vw, vh) => api().BrowserSetBounds(x, y, w, h, show, vw, vh, ++boundsSeq);
  let pending = [], sending = false, moveRaf = 0, lastMove = null, wheelRaf = 0, wheelAcc = null;
  let frameBusy = false, queuedFrame = null, lastFrameSeq = 0;
  let editingUrl = false;
  let lastAct = 0;
  let lastNotice = 0;
  let winUp = null;
  const OVERLAY_SEL = ".ostoast, .pop, .menu, .modal, .sheet, .biolock, #onboard, .csvk-wrap, .cwpop, [role='dialog'], [role='menu'], .search-pop, .ctxmenu, .ab-over.on";

  const isBlank = u => !u || u === "about:blank" || /^chrome:\/\/newtab/.test(u);
  const hostOf = u => { try { const p = new URL(u); return p.host.replace(/^www\./, ""); } catch (e) { return ""; } };
  const tabName = t => (t.title && t.title !== "about:blank" ? t.title : isBlank(t.url) ? "New tab" : hostOf(t.url) || t.url);
  // 0.24.5: a tab shows the site's real icon (the browser's own faviconUrl), never a made-up letter. A new tab
  // shows the Argus mark; a page with no icon (or one that fails to load) a plain globe.
  // Browser profiles (browser_profiles.go): a tab outside the shared default profile wears a small chip with its
  // profile's name (a throwaway profile's reads "temp") and a colour of its own, so the tabs of one profile match and
  // two sessions of one site side by side can be told apart.
  const PROF_COLORS = ["#3b82f6", "#10b981", "#f59e0b", "#ef4444", "#8b5cf6", "#ec4899", "#14b8a6", "#f97316"];
  const isTmpProf = p => /^tmp-[0-9a-f]{8}$/.test(p || "");
  const profColor = p => { let h = 0; for (const c of String(p || "")) h = (h * 31 + c.codePointAt(0)) >>> 0; return PROF_COLORS[h % PROF_COLORS.length]; };
  const profLabel = p => (isTmpProf(p) ? "temp" : String(p || "").slice(0, 14));
  const profTitle = p => (isTmpProf(p) ? `Profile: throwaway (${p}), deleted when its last tab closes` : `Profile: ${p}, isolated: its own cookies and sign-ins`);
  const profChip = t => (!t || !t.profile ? "" :
    `<span class="ab-prof${isTmpProf(t.profile) ? " tmp" : ""}" style="--pc:${profColor(t.profile)}" title="${esc(profTitle(t.profile))}"><span class="ab-pn">${esc(profLabel(t.profile))}</span></span>`);
  const safeIcon = u => (/^(https?:\/\/|data:image\/)/i.test(u || "") && String(u).length < 4096 ? u : "");
  const globe = () => `<span class="ab-fav ab-fav-ic">${ic("globe", "i xs")}</span>`;
  function favHTML(t, loading) {
    if (loading) return `<span class="ab-fav ab-fav-spin" aria-hidden="true"></span>`;
    if (isBlank(t.url)) return `<span class="ab-fav ab-fav-argus"><argus-emblem size="16" aria-hidden="true"></argus-emblem></span>`;
    const f = safeIcon(t.favicon);
    return f ? `<img class="ab-fav" src="${esc(f)}" alt="" draggable="false" referrerpolicy="no-referrer">` : globe();
  }
  const fallbackIcons = root => qq("img.ab-fav", root).forEach(i => { i.onerror = () => { const t = document.createElement("template"); t.innerHTML = globe(); i.replaceWith(t.content.firstChild); }; });
  // The start page's shortcuts, drawn offline (no request goes out until you open one).
  const QUICK = [
    ["google.com", "Google", `<img src="icons/google.svg" alt="" draggable="false">`],
    ["github.com", "GitHub", `<img src="icons/github.svg" alt="" draggable="false">`],
    ["youtube.com", "YouTube", `<svg viewBox="0 0 24 24" aria-hidden="true"><rect x="1.5" y="5" width="21" height="14" rx="4.2" fill="#FF0033"/><path d="M10 9v6l5.2-3z" fill="#fff"/></svg>`],
    ["wikipedia.org", "Wikipedia", `<span class="ab-wk">W</span>`],
  ];

  // ---------- Native OS WebView bounds ----------
  // Desktop mode (wm.js): the native page sits above the web layer, so it hides while its window is hidden
  // (minimised, on another workspace) or while another window in front of it overlaps the page.
  function windowHidden(stage) { const w = stage.closest(".wm-win"); return !!(w && w.classList.contains("wm-hidden")); }
  function coveredByWindow(stage, r) {
    const mine = stage.closest(".wm-win"); if (!mine) return false;
    const zi = el => parseInt(el.style.zIndex, 10) || 0, mz = zi(mine);
    for (const o of document.querySelectorAll(".wm-win:not(.wm-hidden)")) {
      if (o === mine || zi(o) <= mz) continue;
      const b = o.getBoundingClientRect();
      if (b.right > r.left + 1 && b.left < r.right - 1 && b.bottom > r.top + 1 && b.top < r.bottom - 1) return true;
    }
    return false;
  }
  // stageObscured says whether something drawn over the page (a menu, a dialog, a side panel) leaves no room for the
  // live page. The native page always draws on top of the app, so anything over it must make it step aside. A panel
  // docked along one edge (notifications, a drawer) only trims the page on that side, so the rest stays visible; a
  // popup in the middle still hides it. It returns true to hide, or the rect still free, which may be r itself.
  function stageObscured(r, stage) {
    let x0 = r.left, y0 = r.top, x1 = r.right, y1 = r.bottom;
    const els = document.querySelectorAll(OVERLAY_SEL);
    for (let i = 0; i < els.length; i++) {
      const el = els[i];
      if (!el.isConnected || el.hidden) continue;
      // Desktop mode: app windows are role=dialog too. The stage's own window never covers it, and other windows are
      // judged by their stacking order (coveredByWindow).
      if (stage && (el.contains(stage) || el.classList.contains("wm-win"))) continue;
      const o = el.getBoundingClientRect();
      if (o.width < 2 || o.height < 2) continue;
      if (!(o.right > x0 + 1 && o.left < x1 - 1 && o.bottom > y0 + 1 && o.top < y1 - 1)) continue;
      const tall = o.top <= y0 + 1 && o.bottom >= y1 - 1, wide = o.left <= x0 + 1 && o.right >= x1 - 1;
      if (tall && o.left > x0 + 1) x1 = Math.min(x1, o.left);        // docked on the right
      else if (tall && o.right < x1 - 1) x0 = Math.max(x0, o.right); // docked on the left
      else if (wide && o.top > y0 + 1) y1 = Math.min(y1, o.top);     // along the bottom
      else if (wide && o.bottom < y1 - 1) y0 = Math.max(y0, o.bottom); // along the top
      else return true;
      if (x1 - x0 < 40 || y1 - y0 < 40) return true;
    }
    if (x0 === r.left && y0 === r.top && x1 === r.right && y1 === r.bottom) return false;
    return { left: x0, top: y0, right: x1, bottom: y1, width: x1 - x0, height: y1 - y0 };
  }

  function teardownObservers() {
    if (still) { still.remove(); still = null; }
    if (resizeObs) { resizeObs.disconnect(); resizeObs = null; }
    if (bodyObs) { bodyObs.disconnect(); bodyObs = null; }
    if (winResize) { window.removeEventListener("resize", winResize); winResize = null; }
    if (boundsRaf) { cancelAnimationFrame(boundsRaf); boundsRaf = 0; }
    clearTimeout(resizeTimer);
  }

  function hideNative() {
    if (!st.native || typeof api().BrowserSetBounds !== "function") return;
    if (lastBoundsKey !== "0") {
      lastBoundsKey = "0";
      setBounds(0, 0, 0, 0, false, 0, 0);
    }
  }

  function syncBounds(force) {
    if (!st.native || typeof api().BrowserSetBounds !== "function") return;
    if (!isLive()) {
      teardownObservers();
      lastBoundsKey = "0";
      if (viewing) { viewing = false; if (api().BrowserClose) api().BrowserClose(); }
      else setBounds(0, 0, 0, 0, false, 0, 0);
      return;
    }
    if (document.hidden) { hideNative(); return; }
    const stage = q(".ab-stage", hostEl);
    if (!stage || windowHidden(stage)) { hideNative(); return; }
    // Its window is being dragged or resized (wm.js): the native page can't keep up frame by frame and drifts off
    // the window, so a still picture of it moves with the window instead, and the live page comes back on release.
    if (stage.closest(".wm-moving") && !isBlank(st.url)) {
      if (still) { hideNative(); return; }
      if (!peeking) freeze(stage);
    } else if (still && !peeking) {
      const pic = still; still = null;
      lastBoundsKey = "";
      syncBounds(true);
      setTimeout(() => pic.remove(), 120); // the live page is in place before the picture goes
      return;
    }
    let r = stage.getBoundingClientRect();
    const ob = stageObscured(r, stage);
    if (ob && ob !== true) r = ob; // a side panel trims the page instead of hiding it
    const show = r.width >= 40 && r.height >= 40 && !isBlank(st.url) && ob !== true && !coveredByWindow(stage, r);
    const x = Math.round(r.left), y = Math.round(r.top), w = Math.round(r.width), h = Math.round(r.height);
    const key = show ? `${x},${y},${w},${h},${window.innerWidth},${window.innerHeight},1` : "0";
    if (force || key !== lastBoundsKey) {
      lastBoundsKey = key;
      setBounds(x, y, w, h, show, Math.round(window.innerWidth), Math.round(window.innerHeight));
    }
  }
  // freeze takes the picture; until it comes the native page keeps following as best it can. With no picture (no
  // backend support, an error) the stage is left empty for the move rather than showing a page off the window.
  function freeze(stage) {
    peeking = true;
    const done = url => {
      peeking = false;
      if (!stage.isConnected || !stage.closest(".wm-moving")) { scheduleBounds(true); return; }
      const pic = document.createElement("img");
      pic.className = "ab-still"; pic.alt = ""; pic.draggable = false;
      if (url) pic.src = url;
      stage.append(pic);
      still = pic;
      scheduleBounds(true);
    };
    const p = typeof api().BrowserPeek === "function" ? api().BrowserPeek() : null;
    if (p && p.then) p.then(done, () => done("")); else done("");
  }

  // Desktop mode: a window was dragged, resized or brought forward (wm.js). Moving a window doesn't resize the stage,
  // so the ResizeObserver misses it; without this the native page would stay where the window was.
  window.addEventListener("argus-wm-move", () => scheduleBounds(false));
  function scheduleBounds(force) {
    if (!st.native) return;
    if (force) {
      if (boundsRaf) { cancelAnimationFrame(boundsRaf); boundsRaf = 0; }
      syncBounds(true);
      return;
    }
    if (!boundsRaf) boundsRaf = requestAnimationFrame(() => { boundsRaf = 0; syncBounds(false); });
  }

  // ---------- Mount ----------
  function mount(el) {
    teardownObservers();
    if (moveRaf) { cancelAnimationFrame(moveRaf); moveRaf = 0; }
    if (wheelRaf) { cancelAnimationFrame(wheelRaf); wheelRaf = 0; }
    lastMove = null; wheelAcc = null; pending = [];
    frame = { w: 0, h: 0 }; frameBusy = false; queuedFrame = null; lastFrameSeq = 0;
    lastBoundsKey = "";
    hostEl = el;
    el.innerHTML = `
      <div class="ab-shell">
       <div class="ab-win">
        <div class="ab-top">
          <div class="ab-tabs" role="tablist" aria-label="Browser tabs"></div>
          <div class="ab-bar">
            <div class="ab-navs">
              <button type="button" class="ab-ib" data-nav="back" title="Back" aria-label="Back">${ic("arrow-left")}</button>
              <button type="button" class="ab-ib" data-nav="forward" title="Forward" aria-label="Forward">${ic("arrow-right")}</button>
              <button type="button" class="ab-ib ab-reload" data-nav="reload" title="Reload" aria-label="Reload">${ic("refresh-cw")}</button>
            </div>
            <form class="ab-url" autocomplete="off">
              <button type="button" class="ab-lock" title="Site settings" aria-label="Site settings" aria-expanded="false"></button>
              <input class="ab-addr" spellcheck="false" placeholder="Search or type a web address" aria-label="Address">
            </form>
            <div class="ab-acct"></div>
            <div class="ab-who"></div>
            <button type="button" class="ab-ib ab-ext" title="Open this page in your own browser" aria-label="Open in your own browser">${ic("external-link")}</button>
          </div>
        </div>
        <div class="ab-col">
          <div class="ab-media" role="status" hidden><span class="ab-media-msg"></span><code class="ab-media-cmd"></code><button type="button" class="btn sm ab-media-copy">Copy command</button><button type="button" class="ab-ib ab-media-x" title="Hide" aria-label="Hide">${ic("x")}</button></div>
          <div class="ab-sys" role="status" hidden><span class="ab-sys-msg"></span><button type="button" class="btn accent sm ab-sys-open">${ic("external-link", "i sm")}Open in system browser</button><button type="button" class="ab-ib ab-sys-x" title="Hide" aria-label="Hide">${ic("x")}</button></div>
          <div class="ab-perm" role="alertdialog" aria-live="polite" hidden><span class="ab-perm-ic"></span><span class="ab-perm-msg"></span><button type="button" class="btn sm ab-perm-block">Block</button><button type="button" class="btn accent sm ab-perm-allow">Allow</button></div>
          <div class="ab-site" role="region" aria-label="Site settings" hidden></div>
          <div class="ab-acctp" role="region" aria-label="Saved accounts" hidden></div>
          <div class="ab-stage" aria-label="Web page">
            <canvas class="ab-img" aria-hidden="true" hidden></canvas>
            <textarea class="ab-sink" aria-label="Type into the page" autocapitalize="off" autocomplete="off" spellcheck="false"></textarea>
            <div class="ab-over"></div>
          </div>
          <div class="ab-status" hidden></div>
        </div>
       </div>
      </div>`;
    wire(el);
    paintChrome();
    paintOverlay("starting");
    start();
  }

  async function start() {
    if (typeof api().BrowserOpen !== "function") { paintOverlay("unavailable"); return; }
    const { w, h } = stageSize(), scale = dpr();
    viewing = true;
    let v;
    try { v = await api().BrowserOpen(w, h, scale); } catch (e) { v = { ok: false, error: String(e && e.message || e) }; }
    if (!isLive()) return;
    if (!v || !v.ok) { paintOverlay(v && v.missing ? "missing" : "error", v && v.error); return; }
    lastSize = w + "x" + h + "@" + scale;
    take(v);
    if (isBlank(v.url)) paintOverlay("blank"); else paintOverlay(""); // the start page focuses its own search box
    if (st.native) {
      const cv = q(".ab-img", hostEl);
      if (cv) cv.hidden = true;
      scheduleBounds(true);
    }
  }

  const dpr = () => Math.max(1, Math.min(2, window.devicePixelRatio || 1));
  function stageSize() {
    const s = hostEl && q(".ab-stage", hostEl);
    const r = s ? s.getBoundingClientRect() : { width: 1280, height: 800 };
    return { w: Math.max(320, Math.round(r.width)), h: Math.max(240, Math.round(r.height)) };
  }

  function flushWheel() {
    if (wheelRaf) { cancelAnimationFrame(wheelRaf); wheelRaf = 0; }
    if (wheelAcc) { const w = wheelAcc; wheelAcc = null; push(w); }
  }

  function wire(el) {
    const stage = q(".ab-stage", el), sink = q(".ab-sink", el);
    const form = q(".ab-url", el), addr = q(".ab-addr", el);
    qq("[data-nav]", el).forEach(b => b.onclick = () => {
      const n = b.dataset.nav === "reload" && st.loading ? "stop" : b.dataset.nav;
      if (api().BrowserNav) api().BrowserNav(n);
    });
    q(".ab-ext", el).onclick = () => { if (!isBlank(st.url) && api().OpenURL) api().OpenURL(st.url); };
    form.onsubmit = async ev => {
      ev.preventDefault();
      const v = addr.value.trim();
      if (!v) return;
      editingUrl = false; addr.blur();
      paintOverlay("");
      take(await api().BrowserNavigate(v));
      scheduleBounds(true);
      if (!st.native) sink.focus();
    };
    addr.onfocus = () => { editingUrl = true; setTimeout(() => addr.select(), 0); };
    addr.onblur = () => { editingUrl = false; setTimeout(paintChrome, 0); };
    addr.onkeydown = ev => { if (ev.key === "Escape") { addr.value = isBlank(st.url) ? "" : st.url; addr.blur(); sink.focus(); } };

    // Mouse → page (stage coords mapped cleanly through object-fit: contain so clicks stay exact even mid-resize).
    const pt = ev => {
      const r = stage.getBoundingClientRect();
      if (!r.width || !r.height) return { x: 0, y: 0 };
      const fw = frame.w || r.width, fh = frame.h || r.height;
      const scale = Math.min(r.width / fw, r.height / fh);
      const dw = fw * scale, dh = fh * scale;
      const ox = r.left + (r.width - dw) / 2;
      const oy = r.top + (r.height - dh) / 2;
      return {
        x: Math.max(0, Math.min(fw, (ev.clientX - ox) * fw / dw)),
        y: Math.max(0, Math.min(fh, (ev.clientY - oy) * fh / dh)),
      };
    };
    const BTN = ["left", "middle", "right"];
    stage.addEventListener("mousedown", ev => {
      if (ev.target.closest(".ab-over .ab-card, .ab-pill")) return;
      if (!canUse()) return;
      ev.preventDefault();
      flushWheel();
      sink.focus({ preventScroll: true });
      stage.dataset.down = "1";
      const p = pt(ev);
      push({ kind: "mousedown", x: p.x, y: p.y, button: BTN[ev.button] || "left", buttons: ev.buttons, clicks: ev.detail || 1, modifiers: mods(ev) });
    });
    // A release outside the page still ends the click or drag that started on it.
    if (winUp) window.removeEventListener("mouseup", winUp);
    winUp = ev => {
      if (!isLive() || !stage.dataset.down) return;
      delete stage.dataset.down;
      if (!canUse()) return;
      const p = pt(ev);
      push({ kind: "mouseup", x: p.x, y: p.y, button: BTN[ev.button] || "left", buttons: ev.buttons, clicks: ev.detail || 1, modifiers: mods(ev) });
    };
    window.addEventListener("mouseup", winUp);
    stage.addEventListener("mousemove", ev => {
      if (!canUse()) return;
      const p = pt(ev);
      lastMove = { kind: "mousemove", x: p.x, y: p.y, buttons: ev.buttons, modifiers: mods(ev) };
      if (!moveRaf) moveRaf = requestAnimationFrame(() => { moveRaf = 0; if (lastMove) { push(lastMove); lastMove = null; } });
    });
    stage.addEventListener("wheel", ev => {
      if (!canUse()) return;
      ev.preventDefault();
      const p = pt(ev);
      const k = ev.deltaMode === 1 ? 32 : ev.deltaMode === 2 ? Math.round(stage.clientHeight * 0.85) : 1;
      const cap = Math.max(480, stage.clientHeight * 0.9);
      const dx = Math.max(-cap, Math.min(cap, ev.deltaX * k));
      const dy = Math.max(-cap, Math.min(cap, ev.deltaY * k));
      const m = mods(ev);
      if (wheelAcc && wheelAcc.modifiers === m) {
        wheelAcc.x = p.x; wheelAcc.y = p.y;
        wheelAcc.dx += dx; wheelAcc.dy += dy;
      } else {
        if (wheelAcc) push(wheelAcc);
        wheelAcc = { kind: "wheel", x: p.x, y: p.y, dx, dy, modifiers: m };
      }
      if (!wheelRaf) {
        wheelRaf = requestAnimationFrame(() => {
          wheelRaf = 0;
          if (wheelAcc) { const w = wheelAcc; wheelAcc = null; push(w); }
        });
      }
    }, { passive: false });
    stage.addEventListener("contextmenu", ev => ev.preventDefault());

    // Keys → page, through a hidden text box that holds the focus (so paste works too).
    sink.addEventListener("keydown", async ev => {
      if (!canUse()) return;
      const ctl = ev.ctrlKey || ev.metaKey;
      const k = ev.key.toLowerCase();
      if (ctl && k === "l") { ev.preventDefault(); focusAddr(); return; }
      if (ctl && k === "c" && !ev.shiftKey) {
        ev.preventDefault();
        const t = api().BrowserCopy ? await api().BrowserCopy() : "";
        if (t && navigator.clipboard) navigator.clipboard.writeText(t).catch(() => {});
        return;
      }
      if (ctl && k === "v") return;            // the paste event below sends the text
      if (ctl && (k === "r" || ev.key === "F5")) { ev.preventDefault(); api().BrowserNav && api().BrowserNav("reload"); return; }
      if (ev.altKey && (ev.key === "ArrowLeft" || ev.key === "ArrowRight")) { ev.preventDefault(); api().BrowserNav && api().BrowserNav(ev.key === "ArrowLeft" ? "back" : "forward"); return; }
      if (ev.isComposing) return;
      ev.preventDefault();
      flushWheel();
      const text = ev.key.length === 1 && !ctl ? ev.key : "";
      push({ kind: "keydown", key: ev.key, code: ev.code, key_code: ev.keyCode || 0, text, modifiers: mods(ev) });
    });
    sink.addEventListener("keyup", ev => {
      if (!canUse() || ev.isComposing) return;
      ev.preventDefault();
      push({ kind: "keyup", key: ev.key, code: ev.code, key_code: ev.keyCode || 0, modifiers: mods(ev) });
    });
    sink.addEventListener("compositionend", ev => { if (canUse() && ev.data) push({ kind: "text", text: ev.data }); sink.value = ""; });
    sink.addEventListener("input", () => { if (!sink.matches(":focus") || sink.value.length > 200) sink.value = ""; });
    sink.addEventListener("paste", ev => {
      ev.preventDefault();
      if (!canUse()) return;
      const t = ev.clipboardData && ev.clipboardData.getData("text/plain");
      if (t) push({ kind: "text", text: t.replace(/\r\n?/g, "\n") });
    });

    // The page is laid out at the stage's size.
    resizeObs = new ResizeObserver(() => {
      if (!isLive()) { teardownObservers(); if (viewing) { viewing = false; if (api().BrowserClose) api().BrowserClose(); } return; }
      if (st.native) { scheduleBounds(false); return; }
      clearTimeout(resizeTimer);
      resizeTimer = setTimeout(() => {
        if (!isLive()) return;
        const { w, h } = stageSize(), scale = dpr(), key = w + "x" + h + "@" + scale;
        if (key !== lastSize && api().BrowserResize) { lastSize = key; api().BrowserResize(w, h, scale); }
      }, 90);
    });
    resizeObs.observe(stage);
    if (document.body) resizeObs.observe(document.body);
    winResize = () => scheduleBounds(false);
    window.addEventListener("resize", winResize);
    if (document.body) {
      bodyObs = new MutationObserver(() => {
        if (!isLive()) {
          teardownObservers();
          if (viewing) { viewing = false; lastBoundsKey = "0"; if (api().BrowserClose) api().BrowserClose(); }
          return;
        }
        if (st.native) scheduleBounds(false);
      });
      bodyObs.observe(document.body, { childList: true, subtree: true, attributes: true, attributeFilter: ["class", "hidden", "style"] });
    }
  }

  const mods = ev => (ev.altKey ? 1 : 0) | (ev.ctrlKey ? 2 : 0) | (ev.metaKey ? 4 : 0) | (ev.shiftKey ? 8 : 0);
  // While Argus works, the page is Argus's unless the user took over. In native mode, OS input goes straight to the webview.
  const canUse = () => !st.native && !(st.driving && !st.taken);

  function push(e) {
    const last = pending.length ? pending[pending.length - 1] : null;
    if (last && e.kind === "wheel" && last.kind === "wheel" && last.modifiers === e.modifiers) {
      last.x = e.x; last.y = e.y; last.dx += e.dx; last.dy += e.dy;
    } else if (last && e.kind === "mousemove" && last.kind === "mousemove" && last.buttons === e.buttons && last.modifiers === e.modifiers) {
      pending[pending.length - 1] = e;
    } else {
      pending.push(e);
    }
    if (sending) return;
    sending = true;
    (async () => {
      while (pending.length) {
        const batch = pending; pending = [];
        try { if (api().BrowserSend) await api().BrowserSend(batch); } catch (e) {}
      }
      sending = false;
    })();
  }

  function focusAddr() { const a = hostEl && q(".ab-addr", hostEl); if (a) { a.focus(); a.select(); } }

  // ---------- Painting ----------
  function take(v) {
    if (!v) return;
    if (v.error && !v.ok && !(v.tabs && v.tabs.length)) { if (hostEl) paintOverlay(v.missing ? "missing" : "error", v.error); return; }
    st = Object.assign({}, st, v);
    // perms is replaced, never merged: an answered request must leave st.perms, or the bar comes straight back.
    st.perms = Array.isArray(v.perms) ? v.perms : [];
    // A page crashed the built-in browser and was reloaded (or keeps crashing): say so once per crash.
    if (v.notice && v.notice_id && v.notice_id !== lastNotice) { lastNotice = v.notice_id; if (typeof toast === "function") toast(v.notice, /keeps crashing/.test(v.notice) ? "error" : undefined); }
    paintChrome();
    paintWho();
    paintPill();
    paintMedia();
    paintSystem();
    paintPerm();
    if (siteOpen) paintSite();
    acctPageChanged();
  }

  // ---------- Site accounts (browser_accounts.go) ----------
  // A sign-in the user makes here waits for one click to be kept in Argus's vault, so it outlives this profile. The
  // bar shows a small key: dotted when a sign-in waits, plain when the site has saved accounts to fill in. Clicking it
  // opens a strip above the page; nothing pops up on its own.
  let acct = { host: "", captures: [], accounts: [] }, acctOpen = false, acctMsg = "";
  const acctHost = u => { try { return new URL(u).hostname.toLowerCase().replace(/^www\./, ""); } catch (e) { return ""; } };
  async function acctLoad() {
    try { acct.accounts = (await api().AccountsForPage()) || []; } catch (e) { acct.accounts = []; }
    try { acct.captures = (await api().AccountCaptures(acct.host)) || []; } catch (e) { acct.captures = []; }
    paintAcct();
  }
  function acctPageChanged() {
    const h = acctHost(st.url);
    if (h === acct.host) { paintAcct(); return; }
    acct = { host: h, captures: [], accounts: [] }; acctMsg = "";
    if (acctOpen) { acctOpen = false; const p = hostEl && q(".ab-acctp", hostEl); if (p) { p.hidden = true; p.innerHTML = ""; relayout(); } }
    if (h && typeof api().AccountsForPage === "function") acctLoad(); else paintAcct();
  }
  const capLine = c => c.kind === "oauth"
    ? `You signed in to <b>${esc(c.host)}</b> with ${esc(c.provider)}${c.username ? " as " + esc(c.username) : ""}.`
    : `Keep your <b>${esc(c.host)}</b> sign-in${c.username ? " (" + esc(c.username) + ")" : ""} in Argus?${c.known === "same" ? " Updates the saved password." : ""}`;
  function paintAcct() {
    if (!isLive()) return;
    const box = q(".ab-acct", hostEl);
    const waiting = acct.captures.length, saved = acct.accounts.length;
    if (!waiting && !saved) { box.innerHTML = ""; return; }
    const title = waiting ? "A sign-in can be kept in Argus's vault" : `${saved} saved account${saved > 1 ? "s" : ""} for ${acct.host}`;
    box.innerHTML = `<button type="button" class="ab-ib ab-key${waiting ? " new" : ""}" title="${esc(title)}" aria-label="${esc(title)}" aria-expanded="${acctOpen}">${ic("key-round")}</button>`;
    q(".ab-key", box).onclick = () => { acctOpen = !acctOpen; paintAcctPanel(); paintAcct(); };
    if (acctOpen) paintAcctPanel();
  }
  function paintAcctPanel() {
    const p = q(".ab-acctp", hostEl);
    if (!acctOpen) { if (!p.hidden) { p.hidden = true; p.innerHTML = ""; relayout(); } return; }
    if (p.querySelector(".sform")) return; // a form is open: leave it be
    const caps = acct.captures.map(c => `<div class="ab-acct-row" data-cap="${esc(c.id)}"><span class="ab-acct-t">${capLine(c)}</span>
        <button type="button" class="btn accent sm ab-acct-save">${ic("lock", "i xs")}Save</button>
        <button type="button" class="ab-ib ab-acct-x" title="Not now" aria-label="Not now">${ic("x", "i xs")}</button></div>`).join("");
    const accts = acct.accounts.map(a => `<div class="ab-acct-row" data-acct="${esc(a.id)}"><span class="ab-acct-t">${esc(a.username || a.host)}${a.extras && a.extras.account ? ` <span class="td">${esc(a.extras.account)}</span>` : ""}${a.extras && a.extras.via ? ` <span class="td">via ${esc(a.extras.via)}</span>` : ""}</span>
        ${a.has_password ? `<button type="button" class="btn line sm ab-acct-fill">Fill in</button>` : ""}</div>`).join("");
    p.innerHTML = caps + (accts ? `<div class="ab-acct-h td">Saved for ${esc(acct.host)}</div>` + accts : "") + (acctMsg ? `<div class="ab-acct-msg td">${esc(acctMsg)}</div>` : "");
    p.querySelectorAll("[data-cap]").forEach(row => {
      const id = row.dataset.cap;
      q(".ab-acct-x", row).onclick = () => { api().AccountCaptureDismiss(id); acct.captures = acct.captures.filter(c => c.id !== id); paintAcct(); paintAcctPanel(); };
      q(".ab-acct-save", row).onclick = async () => {
        let r = null;
        try { r = await api().AccountCaptureSave(id); } catch (e) { r = { error: String(e) }; }
        if (r && r.form && window.SecretForm) {
          p.innerHTML = "";
          p.append(SecretForm.card(r.form, { onDone: () => { p.innerHTML = ""; acctMsg = ""; acctLoad().then(paintAcctPanel); } }));
          relayout();
          return;
        }
        acctMsg = r && r.outcome === "updated" ? `Updated the saved password for ${r.account && r.account.username || acct.host}.` : (r && r.error) || "";
        await acctLoad(); paintAcctPanel();
      };
    });
    p.querySelectorAll("[data-acct]").forEach(row => {
      const b = q(".ab-acct-fill", row);
      if (b) b.onclick = async () => { const err = await api().AccountFill(row.dataset.acct); acctMsg = err || ""; if (!err) { acctOpen = false; } paintAcct(); paintAcctPanel(); };
    });
    if (p.hidden) { p.hidden = false; relayout(); }
  }

  // ---------- Site permissions (browser_permissions.go) ----------
  // A site asking for the mic, camera, location or notifications waits on a bar above the page; the answer is kept
  // for the site and changed from the panel behind the padlock. Before Dec 2026 Linux denied all of these silently.
  const PERM_KINDS = ["microphone", "camera", "location", "notifications"];
  const PERM_NAME = { microphone: "Microphone", camera: "Camera", location: "Location", notifications: "Notifications" };
  const PERM_WANTS = { microphone: "use your microphone", camera: "use your camera", location: "know your location", notifications: "show notifications" };
  const PERM_ICON = { microphone: "mic", camera: "camera", location: "navigation", notifications: "bell" };
  const originOf = u => { try { const x = new URL(u); return /^https?:$/.test(x.protocol) ? x.origin : ""; } catch (e) { return ""; } };
  function permPhrase(kinds) {
    const p = (kinds || []).map(k => PERM_WANTS[k] || k);
    return p.length < 2 ? (p[0] || "") : p.slice(0, -1).join(", ") + " and " + p[p.length - 1];
  }
  function relayout() { if (st.native) scheduleBounds(false); }

  function paintPerm() {
    if (!isLive()) return;
    const bar = q(".ab-perm", hostEl);
    if (!bar) return;
    const ask = (st.perms || [])[0];
    const hidden = !ask;
    if (bar.hidden !== hidden) { bar.hidden = hidden; relayout(); }
    if (hidden) { bar.dataset.id = ""; return; }
    if (bar.dataset.id === String(ask.id)) return;
    bar.dataset.id = String(ask.id);
    q(".ab-perm-ic", bar).innerHTML = ic(PERM_ICON[ask.kinds[0]] || "shield", "i sm");
    q(".ab-perm-msg", bar).innerHTML = `<b>${esc(hostOf(ask.origin))}</b> wants to ${esc(permPhrase(ask.kinds))}.`;
    const answer = async allow => {
      bar.hidden = true; bar.dataset.id = ""; relayout();
      try { take(await api().BrowserPermAnswer(ask.id, allow, true)); } catch (e) {}
    };
    q(".ab-perm-allow", bar).onclick = () => answer(true);
    q(".ab-perm-block", bar).onclick = () => answer(false);
  }

  let siteOpen = false, siteList = [], siteFor = "";
  async function toggleSite(open) {
    siteOpen = open == null ? !siteOpen : open;
    const lock = hostEl && q(".ab-lock", hostEl);
    if (lock) lock.setAttribute("aria-expanded", String(siteOpen));
    if (siteOpen && typeof api().BrowserSitePerms === "function") {
      try { siteList = (await api().BrowserSitePerms()) || []; } catch (e) { siteList = []; }
    }
    paintSite();
  }
  function paintSite() {
    if (!isLive()) return;
    const box = q(".ab-site", hostEl);
    if (!box) return;
    const origin = originOf(st.url);
    if (siteOpen && siteFor && origin !== siteFor) siteOpen = false; // moved to another site: the panel was for the last one
    const hidden = !siteOpen;
    if (box.hidden !== hidden) { box.hidden = hidden; relayout(); }
    if (hidden) { siteFor = ""; return; }
    siteFor = origin;
    const saved = (siteList.find(x => x.origin === origin) || {}).perms || {};
    const others = siteList.filter(x => x.origin !== origin);
    const opt = (v, cur, label) => `<option value="${v}"${cur === v ? " selected" : ""}>${label}</option>`;
    box.innerHTML = `<div class="ab-site-head"><span class="ab-site-t">${origin ? `Permissions for <b>${esc(hostOf(origin))}</b>` : "This page can't ask for permissions"}</span>
        ${origin && Object.keys(saved).length ? `<button type="button" class="btn sm ab-site-reset">Reset</button>` : ""}
        <button type="button" class="ab-ib ab-site-x" title="Close" aria-label="Close">${ic("x")}</button></div>
      ${origin ? `<div class="ab-site-rows">${PERM_KINDS.map(k => `<label class="ab-site-row">${ic(PERM_ICON[k], "i sm")}<span>${PERM_NAME[k]}</span>
        <select data-kind="${k}" aria-label="${PERM_NAME[k]}">${opt("ask", saved[k] || "ask", "Ask")}${opt("allow", saved[k], "Allow")}${opt("block", saved[k], "Block")}</select></label>`).join("")}</div>
        <p class="ab-site-note sub">Changes apply the next time the page asks. Reload if it already asked.</p>` : ""}
      ${others.length ? `<div class="ab-site-others"><div class="label weak">Other sites</div>${others.map(x => `<div class="ab-site-o"><span class="ab-site-oh">${esc(hostOf(x.origin))}</span>
        <span class="ab-site-os sub">${esc(Object.keys(x.perms).map(k => PERM_NAME[k] + ": " + (x.perms[k] === "allow" ? "Allowed" : "Blocked")).join(" · "))}</span>
        <button type="button" class="btn sm ab-site-forget" data-origin="${esc(x.origin)}">Forget</button></div>`).join("")}</div>` : ""}`;
    q(".ab-site-x", box).onclick = () => toggleSite(false);
    const set = async (o, kind, state) => { try { siteList = (await api().BrowserSetSitePerm(o, kind, state)) || []; } catch (e) {} paintSite(); };
    qq("select[data-kind]", box).forEach(sel => { sel.onchange = () => set(origin, sel.dataset.kind, sel.value); });
    const reset = q(".ab-site-reset", box);
    if (reset) reset.onclick = () => set(origin, "", "ask");
    qq(".ab-site-forget", box).forEach(b => { b.onclick = () => set(b.dataset.origin, "", "ask"); });
  }

  // DRM video and Google sign-in can't work in the built-in browser yet: offer the user's own browser for this page.
  let sysHidden = "";
  function paintSystem() {
    if (!isLive()) return;
    const bar = q(".ab-sys", hostEl);
    if (!bar) return;
    let host = "";
    try { host = new URL(st.url).host; } catch (e) {}
    const hidden = !st.system || sysHidden === host;
    if (bar.hidden !== hidden) { bar.hidden = hidden; if (st.native) scheduleBounds(false); }
    if (hidden) return;
    q(".ab-sys-msg", bar).textContent = st.system;
    q(".ab-sys-open", bar).onclick = () => { if (!isBlank(st.url) && api().OpenURL) api().OpenURL(st.url); };
    q(".ab-sys-x", bar).onclick = () => { sysHidden = host; bar.hidden = true; if (st.native) scheduleBounds(false); };
  }

  // Missing GStreamer plugins (Linux WebKit): a banner with the install command, kept until hidden for this run.
  function paintMedia() {
    if (!isLive()) return;
    const bar = q(".ab-media", hostEl);
    if (!bar) return;
    const msg = st.media_msg || "", cmd = st.media_cmd || "";
    let hidden = !msg;
    try { hidden = hidden || sessionStorage.getItem("argus.browser.mediaHidden") === msg; } catch (e) {}
    if (bar.hidden !== hidden) { bar.hidden = hidden; if (st.native) scheduleBounds(false); }
    if (hidden) return;
    q(".ab-media-msg", bar).textContent = msg;
    const code = q(".ab-media-cmd", bar), copy = q(".ab-media-copy", bar);
    code.textContent = cmd; code.hidden = !cmd; copy.hidden = !cmd;
    copy.onclick = async () => {
      try { await navigator.clipboard.writeText(cmd); copy.textContent = "Copied"; } catch (e) { copy.textContent = "Select and copy"; }
      setTimeout(() => { copy.textContent = "Copy command"; }, 1600);
    };
    q(".ab-media-x", bar).onclick = () => {
      try { sessionStorage.setItem("argus.browser.mediaHidden", msg); } catch (e) {}
      bar.hidden = true; if (st.native) scheduleBounds(false);
    };
  }

  // watchTabScroll notes when the user scrolls the tab strip (wheel, trackpad, drag, keys), so a repaint never pulls
  // it away from where they are looking. A vertical wheel over the strip scrolls it sideways, as in other browsers.
  function watchTabScroll(el) {
    if (el._watched) return;
    el._watched = true;
    const mark = () => { el._userAt = Date.now(); };
    el.addEventListener("wheel", ev => {
      mark();
      if (Math.abs(ev.deltaY) > Math.abs(ev.deltaX) && el.scrollWidth > el.clientWidth) { el.scrollLeft += ev.deltaY; ev.preventDefault(); }
    }, { passive: false });
    el.addEventListener("pointerdown", mark, { passive: true });
    el.addEventListener("touchstart", mark, { passive: true });
    el.addEventListener("keydown", mark);
    el.addEventListener("scroll", () => { if (Date.now() > (el._oursUntil || 0)) mark(); }, { passive: true }); // the app's own scrolls aren't the user's
  }

  function paintChrome() {
    if (!isLive()) return;
    const tabsEl = q(".ab-tabs", hostEl);
    const tabs = st.tabs || [];
    // The strip is painted on every browser state change, and agents change state many times a second. Repainting it
    // each time (and snapping the open tab back into view) threw away where the user had scrolled: scroll right
    // through many tabs, let go, and the next paint jumped back to the first few (Finn, 2026-12-13). Now the strip is
    // only rebuilt when its tabs changed, keeps its scroll position when it is, and brings the open tab into view only
    // when the open tab changes and the user hasn't scrolled the strip in the last few seconds.
    watchTabScroll(tabsEl);
    const tabsHTML = tabs.map(t => `<div class="ab-tab${t.id === st.current ? " on" : ""}${t.profile ? " has-prof" : ""}" role="tab" aria-selected="${t.id === st.current}" data-id="${esc(t.id)}"${t.profile ? ` data-profile="${esc(t.profile)}" style="--pc:${profColor(t.profile)}"` : ""} title="${esc(tabName(t))}${isBlank(t.url) ? "" : "\n" + esc(t.url || "")}${t.profile ? "\n" + esc(profTitle(t.profile)) : ""}">
        ${favHTML(t, t.id === st.current && st.loading)}<span class="ab-tt">${esc(tabName(t))}</span>${profChip(t)}
        <button type="button" class="ab-tx" title="Close tab" aria-label="Close ${esc(tabName(t))}">${ic("x", "i xs")}</button></div>`).join("")
      + `<button type="button" class="ab-tadd" title="New tab" aria-label="New tab">${ic("plus", "i sm")}</button>`;
    const curChanged = tabsEl._cur !== st.current;
    tabsEl._cur = st.current;
    if (tabsEl._html !== tabsHTML) {
      const keep = tabsEl.scrollLeft;
      tabsEl.innerHTML = tabsHTML;
      tabsEl._html = tabsHTML;
      tabsEl._oursUntil = Date.now() + 150; tabsEl.scrollLeft = keep;
      fallbackIcons(tabsEl);
      qq(".ab-tab", tabsEl).forEach(el => {
        el.onclick = async ev => {
          if (ev.target.closest(".ab-tx")) {
            queuedFrame = null;
            // The only tab closed closes the browser, as in other browsers (Finn, 2026-12-12); it comes back with a blank tab.
            const last = (st.tabs || []).length <= 1;
            take(await api().BrowserCloseTab(el.dataset.id));
            if (last && window.ArgusViews && ArgusViews.close && ArgusViews.close("browser")) return;
            afterNav(); return;
          }
          if (el.dataset.id === st.current) return;
          queuedFrame = null;
          take(await api().BrowserSwitchTab(el.dataset.id)); afterNav();
        };
      });
      // Many tabs (agents each opening their own) scroll rather than squeeze: the profile chips shrink to their dot
      // (the coloured line and the tooltip still say which profile) and the open tab stays in view.
      q(".ab-tadd", tabsEl).onclick = async () => { queuedFrame = null; take(await api().BrowserNewTab("")); paintOverlay("blank"); };
    }
    tabsEl.classList.toggle("ab-crowd", tabs.length * 200 > tabsEl.clientWidth);
    const cur = q(".ab-tab.on", tabsEl);
    if (cur && curChanged && Date.now() - (tabsEl._userAt || 0) > 4000) {
      const l = cur.offsetLeft - tabsEl.offsetLeft, r = l + cur.offsetWidth;
      tabsEl._oursUntil = Date.now() + 150;
      if (l < tabsEl.scrollLeft) tabsEl.scrollLeft = l; else if (r > tabsEl.scrollLeft + tabsEl.clientWidth) tabsEl.scrollLeft = r - tabsEl.clientWidth;
    }
    const addr = q(".ab-addr", hostEl);
    if (!editingUrl) addr.value = isBlank(st.url) ? "" : st.url;
    const secure = /^https:/.test(st.url || "");
    const lock = q(".ab-lock", hostEl);
    lock.innerHTML = isBlank(st.url) ? ic("search", "i xs") : secure ? ic("lock", "i xs") : ic("globe", "i xs");
    lock.classList.toggle("secure", secure);
    lock.disabled = isBlank(st.url);
    if (!lock.onclick) lock.onclick = () => toggleSite();
    const rl = q(".ab-reload", hostEl);
    rl.innerHTML = st.loading ? ic("x") : ic("refresh-cw");
    rl.title = st.loading ? "Stop" : "Reload";
    q(".ab-ext", hostEl).disabled = isBlank(st.url);
    hostEl.querySelector(".ab-shell").classList.toggle("loading", !!st.loading);
  }
  function afterNav() { if (isBlank(st.url)) paintOverlay("blank"); else paintOverlay(""); scheduleBounds(true); }

  function paintWho() {
    if (!isLive()) return;
    const who = q(".ab-who", hostEl);
    if (st.taken) {
      who.innerHTML = `<button type="button" class="ab-chip you" title="Argus waits until you hand it back">${ic("hand", "i xs")}<span>You have it</span></button>`;
    } else if (st.driving) {
      who.innerHTML = `<span class="ab-chip argus"><span class="ab-live"></span><span>Argus</span></span>`;
    } else who.innerHTML = "";
  }

  // The bar at the bottom of the page while Argus works or the user has taken over.
  // In native OS webview mode, place it in .ab-status right below .ab-stage so the native webview
  // never covers the Take over / Hand back button.
  function paintPill() {
    if (!isLive()) return;
    const stage = q(".ab-stage", hostEl);
    const bar = q(".ab-status", hostEl);
    let pill = q(".ab-pill", stage);
    const want = st.driving || st.taken;
    stage.classList.toggle("locked", !!(st.driving && !st.taken));
    if (st.native && bar) {
      if (pill) pill.remove();
      if (!want) {
        if (!bar.hidden) { bar.hidden = true; bar.innerHTML = ""; scheduleBounds(false); }
        return;
      }
      if (st.taken) {
        bar.innerHTML = `<span class="ab-pic">${ic("hand", "i sm")}</span><span class="ab-pt">You have the browser. Argus waits for you.</span>
          <button type="button" class="btn accent sm ab-hand">Hand back to Argus</button>`;
        q(".ab-hand", bar).onclick = async () => take(await api().BrowserTakeOver(false));
      } else {
        bar.innerHTML = `<span class="ab-live"></span><span class="ab-pt">${esc(st.action || "Argus is using the browser")}…</span>
          <button type="button" class="btn line sm ab-take">${ic("hand", "i sm")}Take over</button>`;
        q(".ab-take", bar).onclick = async () => take(await api().BrowserTakeOver(true));
      }
      if (bar.hidden) { bar.hidden = false; scheduleBounds(false); }
      return;
    }
    if (bar && !bar.hidden) { bar.hidden = true; bar.innerHTML = ""; }
    if (!want) { if (pill) { pill.classList.add("out"); setTimeout(() => pill.remove(), 220); } return; }
    if (!pill || pill.classList.contains("out")) { if (pill) pill.remove(); pill = document.createElement("div"); pill.className = "ab-pill"; stage.append(pill); }
    if (st.taken) {
      pill.innerHTML = `<span class="ab-pic">${ic("hand", "i sm")}</span><span class="ab-pt">You have the browser. Argus waits for you.</span>
        <button type="button" class="btn accent sm ab-hand">Hand back to Argus</button>`;
      q(".ab-hand", pill).onclick = async () => take(await api().BrowserTakeOver(false));
    } else {
      pill.innerHTML = `<span class="ab-live"></span><span class="ab-pt">${esc(st.action || "Argus is using the browser")}…</span>
        <button type="button" class="btn line sm ab-take">${ic("hand", "i sm")}Take over</button>`;
      q(".ab-take", pill).onclick = async () => { take(await api().BrowserTakeOver(true)); const s = q(".ab-sink", hostEl); if (s) s.focus(); };
    }
  }

  function paintOverlay(kind, msg) {
    if (!isLive()) return;
    const over = q(".ab-over", hostEl), img = q(".ab-img", hostEl);
    over.className = "ab-over" + (kind ? " on " + kind : "");
    if (!kind) { over.innerHTML = ""; scheduleBounds(false); return; }
    if (kind === "starting") over.innerHTML = `<div class="ab-card"><span class="ab-spin"></span><p class="sub">Starting the browser…</p></div>`;
    else if (kind === "blank") {
      over.innerHTML = `<div class="ab-card ab-home">
        <argus-emblem class="ab-emb" size="44" aria-hidden="true"></argus-emblem>
        <form class="ab-hq"><span class="ab-hqi">${ic("search", "i sm")}</span><input placeholder="Search or type a web address" aria-label="Search or type a web address"><kbd class="ab-kbd">Enter</kbd></form>
        <div class="ab-quick">${QUICK.map(([u, n, art]) => `<button type="button" class="ab-qk" data-u="${u}" title="${u}"><span class="ab-qi">${art}</span><span class="ab-qn">${n}</span></button>`).join("")}</div>
        <p class="ab-note">${ic("sparkles", "i xs")}<span>Ask ${BrandName.NAME} in chat to use a site and you can watch it here. Sign-ins stay in this browser's own profile.</span></p>
      </div>`;
      const go = async v => { if (!v) return; paintOverlay(""); take(await api().BrowserNavigate(v)); scheduleBounds(true); if (!st.native) { const s = q(".ab-sink", hostEl); if (s) s.focus(); } };
      const inp = q(".ab-hq input", over);
      q(".ab-hq", over).onsubmit = ev => { ev.preventDefault(); go(inp.value.trim()); };
      qq(".ab-qk", over).forEach(b => b.onclick = () => go(b.dataset.u));
      setTimeout(() => { if (!editingUrl) inp.focus(); }, 0);
    } else if (kind === "missing") {
      img.hidden = true;
      over.innerHTML = `<div class="ab-card"><div class="ab-mark">${ic("globe", "i")}</div><div class="ab-ct">Argus needs a Chrome-family browser</div>
        <p class="sub">Install Google Chrome, Chromium, Microsoft Edge, Brave or Vivaldi, then open Browser again. Argus runs it in its own profile, separate from yours.</p>
        <button type="button" class="btn accent sm ab-get">${ic("external-link", "i sm")}Get Chromium</button></div>`;
      q(".ab-get", over).onclick = () => api().OpenURL && api().OpenURL("https://www.chromium.org/getting-involved/download-chromium/");
    } else if (kind === "unavailable") {
      over.innerHTML = `<div class="ab-card"><div class="ab-ct">The browser runs in Argus Desktop</div><p class="sub">Open this view in the desktop app.</p></div>`;
    } else {
      over.innerHTML = `<div class="ab-card"><div class="ab-ct">The browser didn't start</div><p class="sub">${esc(msg || "Something went wrong.")}</p>
        <button type="button" class="btn accent sm ab-retry">${ic("refresh-cw", "i sm")}Try again</button></div>`;
      q(".ab-retry", over).onclick = () => { paintOverlay("starting"); start(); };
    }
    scheduleBounds(false);
  }

  // ---------- Events from Go ----------
  function alive() {
    if (isLive()) return true;
    if (viewing) { viewing = false; queuedFrame = null; if (api().BrowserClose) api().BrowserClose(); }
    return false;
  }
  // Single-in-flight frame painting: load the raw binary frame from Wails' asset server (or inline
  // base64 in standalone test harnesses), decode off-screen, and blit straight to the canvas. Any
  // frames arriving while decoding collapse to only the newest one, so the view never falls behind.
  function paintFrame(d) {
    frameBusy = true;
    if (d.seq) lastFrameSeq = d.seq;
    const src = d.img_b64
      ? ("data:" + (d.mime || "image/jpeg") + ";base64," + d.img_b64)
      : ("/argus/browser/frame/" + d.seq);
    const loader = new Image();
    loader.decoding = "async";
    const done = ok => {
      if (ok && isLive() && (!d.target || !st.current || d.target === st.current)) {
        const cv = q(".ab-img", hostEl);
        if (cv) {
          const nw = loader.naturalWidth || 0, nh = loader.naturalHeight || 0;
          if (nw && nh) {
            if (cv.width !== nw || cv.height !== nh) { cv.width = nw; cv.height = nh; }
            const ctx = cv.getContext("2d", { alpha: false });
            if (ctx) { ctx.imageSmoothingEnabled = true; ctx.drawImage(loader, 0, 0); }
          }
          frame = { w: d.w || 0, h: d.h || 0 };
          if (cv.hidden) cv.hidden = false;
          const over = q(".ab-over", hostEl);
          if (over && over.classList.contains("starting")) paintOverlay(isBlank(st.url) ? "blank" : "");
        }
      }
      frameBusy = false;
      if (queuedFrame) {
        const next = queuedFrame;
        queuedFrame = null;
        if (alive() && (!next.target || !st.current || next.target === st.current) && (!next.seq || next.seq > lastFrameSeq)) {
          paintFrame(next);
        }
      }
    };
    loader.onload = () => {
      if (typeof loader.decode === "function") loader.decode().then(() => done(true), () => done(true));
      else done(true);
    };
    loader.onerror = () => done(false);
    loader.src = src;
  }
  if (typeof on === "function") {
    on("browser_frame", d => {
      if (st.native || !d || (!d.img_b64 && !d.seq) || !alive()) return;
      if (d.target && st.current && d.target !== st.current) return;
      if (d.seq && d.seq <= lastFrameSeq) return;
      if (frameBusy) { queuedFrame = d; return; }
      paintFrame(d);
    });
    // A command Argus started printed a sign-in page and waits for it (signin_link.go): it opens here, beside the chat.
    on("account_captures", d => {
      if (!d || !isLive() || (d.host || "") !== acct.host) return;
      acct.captures = d.captures || [];
      paintAcct();
    });
    on("browser_open_link", d => { if (d && /^https?:\/\//i.test(d.url || "")) open(d.url); });
    on("browser_state", v => {
      if (v && (v.driving || v.taken)) lastAct = Date.now();
      paintOverview(v);
      paintPeek(v);
      if (!v || !alive()) return;
      const wasBlank = isBlank(st.url);
      take(v);
      if (wasBlank && !isBlank(v.url)) paintOverlay("");
      else if (!wasBlank && isBlank(v.url) && !q(".ab-over.on", hostEl)) paintOverlay("blank");
      if (st.native) scheduleBounds(false);
    });
  }
  document.addEventListener("visibilitychange", () => {
    if (!isLive()) return;
    if (document.hidden) { viewing = false; queuedFrame = null; lastBoundsKey = "0"; if (api().BrowserClose) api().BrowserClose(); }
    else start();
  });

  // Overview › Browser says when Argus is using it.
  function paintOverview(v) {
    const row = document.querySelector('.ov-row[data-a="browser"] .ov-right');
    if (!row) return;
    row.innerHTML = v && v.taken ? `<span class="ov-tag ab-ovtag">You</span>` : v && v.driving ? `<span class="ov-tag ab-ovtag live"><span class="ab-live"></span>Live</span>` : "";
  }

  // While Argus browses and the Browser view isn't open, a small "Watch" chip in the corner.
  let peekTimer = 0;
  function paintPeek(v) {
    let pk = document.getElementById("brPeek");
    const want = v && v.driving && (!isLive() || (window.AppWin && AppWin.handles("browser") && !AppWin.shows("browser")));
    clearTimeout(peekTimer);
    if (!want) { if (pk) peekTimer = setTimeout(() => { const p = document.getElementById("brPeek"); if (p) p.remove(); }, 2500); return; }
    if (!pk) {
      pk = document.createElement("button"); pk.type = "button"; pk.id = "brPeek"; pk.className = "ab-peek";
      pk.onclick = () => { pk.remove(); if (window.Dock && Dock.roomy()) Dock.open("browser"); else if (typeof window.show === "function") window.show("browser"); };
      document.body.append(pk);
    }
    const where = hostOf(v.url) || "a page";
    pk.innerHTML = `<span class="ab-live"></span><span class="ab-pkt"><b>Argus is browsing</b><span>${esc(v.action || where)}</span></span><span class="ab-pkw">Watch</span>`;
  }

  // Open the browser, optionally at an address: beside the chat in the side pane (full in a narrow window, or
  // where it already is). 0.24.5: links in the chat come here. An empty new tab is reused; otherwise the address
  // gets a tab of its own, so the page you were on stays.
  async function open(url) {
    const hiddenWin = window.AppWin && AppWin.handles("browser") && !AppWin.shows("browser"); // desktop mode: bring the window up
    if (!isLive() || hiddenWin) {
      if (window.Dock && Dock.roomy()) await Dock.open("browser");
      else if (typeof window.show === "function") await window.show("browser");
    }
    if (!url) return;
    for (let i = 0; i < 100 && !(isLive() && st.ok); i++) await new Promise(r => setTimeout(r, 50)); // the browser starting
    if (!isLive()) return;
    const v = isBlank(st.url) ? await api().BrowserNavigate(url) : await api().BrowserNewTab(url);
    take(v); paintOverlay(""); scheduleBounds(true);
  }

  window.VIEWS = window.VIEWS || {};
  window.VIEWS.browser = el => mount(el);
  return { mount, open, get state() { return st; }, profChip, profColor, profLabel };
})();
window.ArgusBrowser = ArgusBrowser;

// Dec 2026: when a turn ends, offer to close the browser tabs Argus opened for it (browser_agenttabs.go). Argus
// works in its own tabs so the user's pages stay as they were; nothing is closed unless the user says so.
(() => {
  if (typeof on !== "function") return;
  const api = () => (window.go && go.main && go.main.App) || {};
  on("done", async () => {
    if (!api().BrowserAgentTabs || typeof chatCard !== "function") return;
    let tabs = [];
    try { tabs = (await api().BrowserAgentTabs()) || []; } catch (e) { return; }
    if (!tabs.length) return;
    const one = tabs.length === 1;
    const names = tabs.map(t => esc(t.title || t.url || "a tab")).join(", ");
    const card = chatCard(`<div class="title"><span class="label acc">${one ? "Close the tab" : "Close the " + tabs.length + " tabs"} ${BrandName.NAME} used?</span></div>
      <div>${names}</div>
      <div class="actions"><button class="btn accent sm go">${one ? "Close tab" : "Close tabs"}</button><button class="btn ghost sm no">Keep</button></div>`);
    card.classList.add("tabclean");
    $(".go", card).onclick = async () => {
      for (const t of tabs) { try { await api().BrowserCloseTab(t.id); } catch (e) {} }
      card.classList.add("done"); $(".actions", card).innerHTML = `<span class="label">${one ? "Tab closed" : "Tabs closed"}</span>`;
    };
    $(".no", card).onclick = () => card.remove();
  });
})();
