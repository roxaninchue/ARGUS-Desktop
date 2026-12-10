// Looks (Settings › Appearance › Look): five full styles over Classic. Each keeps the glass panels and an Earth
// behind them and sets its own fonts, colours and corners, in a light and a dark version. Saved in localStorage per user
// ("argus.look.<user>"); "argus.look" keeps the last one chosen on this computer, for the first paint before the user is known.
// Also runs the looks' motion layer: new messages, pages, panels and cards ease in. Reduce motion turns it off.
const ArgusLooks = (() => {
  const KEY = "argus.look";
  const LOOKS = [
    { id: "", name: "Classic", fonts: "Inter · Inter Tight", img: "" },
    { id: "graphite", name: "Night Lights", fonts: "IBM Plex Sans · Plex Mono", img: "looks/img/earth-graphite.jpg", imgLight: "looks/img/earth-day.jpg" }, // light theme: the sunlit side (Day side, Dec 2026)
    { id: "aurora", name: "Aurora", fonts: "Manrope · Space Grotesk", img: "looks/img/earth-aurora.jpg" },
    { id: "dawn", name: "Dawn Editorial", fonts: "Instrument Serif · DM Sans", img: "looks/img/earth-dawn.jpg" },
    { id: "mission", name: "Mission Control", fonts: "Space Grotesk · JetBrains Mono", img: "looks/img/earth-wire.jpg" },
    { id: "daylight", name: "Daylight", fonts: "Geist", img: "looks/img/earth-day.jpg" },
  ];
  const find = id => LOOKS.find(l => l.id === id) || LOOKS[0];
  const DEFAULT = "graphite"; // Dec 2026: Night Lights is the default desktop; Classic is saved as "classic"
  // Every in-app user's Argus runs in the same webview storage, so one key made the look (and the desktop wallpaper)
  // follow whoever chose last. The key is namespaced by the signed-in user once known (UsersState, read below).
  let user = "";
  const ukey = () => user ? KEY + "." + user : KEY;
  function raw() { try { const v = localStorage.getItem(ukey()); return v !== null || !user ? v : localStorage.getItem(KEY); } catch (e) { return null; } }
  function get() { const v = raw(); return v === null ? DEFAULT : v === "classic" ? "" : find(v).id; }
  function current() { return find(get()); }
  // 0.39.0 Lighter glass: "on", "off", or unset (auto: on under Linux's WebKitGTK and when the system asks for less
  // transparency). looks.css drops the blur from the many small surfaces; the big chrome stays frosted.
  const GLASS = "argus.liteGlass";
  const linux = /Linux|X11/.test(navigator.userAgent || "") && !/Android/.test(navigator.userAgent || "");
  const lessGlass = () => { try { return matchMedia("(prefers-reduced-transparency: reduce)").matches; } catch (e) { return false; } };
  function liteGlass() { let v = ""; try { v = localStorage.getItem(GLASS) || ""; } catch (e) {} return v === "on" ? true : v === "off" ? false : true; } // perf (Dec 2026): on by default everywhere, not just Linux; Settings › Look turns it off
  void lessGlass;
  // Dec 2026 Paper window: "on" makes the light theme a solid paper sheet (looks.css .paper-win). Off by default.
  const PAPER = "argus.paperWin";
  function paperWin() { try { return localStorage.getItem(PAPER) === "on"; } catch (e) { return false; } }
  function setPaperWin(on) { try { localStorage.setItem(PAPER, on ? "on" : "off"); } catch (e) {} apply(); }
  function setLiteGlass(on) { try { localStorage.setItem(GLASS, on ? "on" : "off"); } catch (e) {} apply(); }
  function apply() {
    const l = current(), r = document.documentElement;
    if (l.id) r.dataset.look = l.id; else delete r.dataset.look;
    r.classList.toggle("lite-glass", liteGlass());
    r.classList.toggle("paper-win", paperWin());
    paintStrips();
    try { window.dispatchEvent(new Event("arguslook")); } catch (e) {} // the desktop wallpaper follows (os.js)
  }
  try { matchMedia("(prefers-reduced-transparency: reduce)").addEventListener("change", apply); } catch (e) {}
  function set(id) {
    try { localStorage.setItem(ukey(), id || "classic"); localStorage.setItem(KEY, id || "classic"); } catch (e) {}
    const r = document.documentElement; r.classList.add("themefade");
    apply();
    setTimeout(() => r.classList.remove("themefade"), 320);
  }
  function paintStrips() {
    const id = get();
    document.querySelectorAll(".lk-strip button").forEach(b => { const on = b.dataset.look === (id || "classic"); b.classList.toggle("on", on); b.setAttribute("aria-pressed", on ? "true" : "false"); });
  }
  apply();
  // Who is signed in: switching user starts another Argus process, so it is read once. A user without a look of their
  // own keeps the one this computer had (copied to their key), so nobody's look changes on the update.
  (async () => {
    for (let i = 0; i < 100 && !(window.go && go.main && go.main.App && go.main.App.UsersState); i++) await new Promise(r => setTimeout(r, 50));
    try {
      const u = await go.main.App.UsersState(), id = String((u && u.current) || "");
      if (!id || id === user) return;
      user = id;
      if (localStorage.getItem(ukey()) === null && localStorage.getItem(KEY) !== null) localStorage.setItem(ukey(), localStorage.getItem(KEY));
      if (raw() !== localStorage.getItem(KEY)) apply(); // only a different look repaints
    } catch (e) {}
  })();

  // Life tab: the same looks as a row of small swatches beside the greeting.
  // perf (Dec 2026): swatches and tiles use 192x108 thumbnails (looks/img/thumb/); the 1920 px photos are
  // only decoded for the look that is on. Home drew five of them as tiny swatches at every launch.
  const thumb = img => img.replace("looks/img/", "looks/img/thumb/");
  function strip() {
    const s = h("div", "lk-strip"); s.setAttribute("role", "group"); s.setAttribute("aria-label", "Look");
    LOOKS.forEach(l => {
      const b = h("button", "", `<span class="lk-sw"${l.img ? ` style="background-image:url(${thumb(l.img)})"` : ""}></span>`);
      b.type = "button"; b.dataset.look = l.id || "classic"; b.title = l.name; b.setAttribute("aria-label", l.name);
      b.onclick = () => set(l.id);
      s.append(b);
    });
    return s;
  }
  function mountStrip() { document.querySelectorAll(".hhero:not([data-lk])").forEach(hh => { hh.dataset.lk = "1"; hh.append(strip()); }); paintStrips(); }

  function renderGroup(redraw) {
    const g = group("Look");
    const grid = h("div", "lk-grid");
    const cur = get();
    LOOKS.forEach(l => {
      const b = h("button", "lk-tile" + (l.id === cur ? " on" : ""), `<span class="lk-img"${l.img ? ` style="background-image:url(${thumb(l.img)})"` : ""}></span><span class="lk-name">${l.name}</span>`);
      b.type = "button"; b.dataset.look = l.id || "classic"; b.setAttribute("aria-pressed", l.id === cur ? "true" : "false");
      b.onclick = () => { set(l.id); redraw && redraw(); };
      grid.append(b);
    });
    g.append(grid);
    const lg = h("label", "toggle", `<input type="checkbox" ${liteGlass() ? "checked" : ""}><span><span class="tt">Lighter glass</span><span class="td">Frost only the big panels, so scrolling and replies stay smooth. On by default.</span></span>`);
    lg.style.marginTop = "12px";
    lg.querySelector("input").onchange = e => setLiteGlass(e.target.checked);
    g.append(lg);
    const pw = h("label", "toggle", `<input type="checkbox" ${paperWin() ? "checked" : ""}><span><span class="tt">Paper window</span><span class="td">In light theme, a solid paper window instead of glass. Crisper text; the Earth shows around it.</span></span>`);
    pw.style.marginTop = "8px";
    pw.querySelector("input").onchange = e => setPaperWin(e.target.checked);
    g.append(pw);
    return g;
  }

  // Motion: animate what is added, never what is updated in place (streaming text keeps its node).
  const calm = () => !document.documentElement.dataset.look || document.documentElement.classList.contains("reduce-motion") || matchMedia("(prefers-reduced-motion: reduce)").matches;
  const EASE = "cubic-bezier(.22, 1, .36, 1)";
  function enter(el, dy, dur, delay) {
    if (!el || !el.animate || calm()) return;
    el.animate([{ opacity: 0, transform: `translateY(${dy}px)` }, { opacity: 1, transform: "none" }], { duration: dur, delay: delay || 0, easing: EASE, fill: "backwards" });
  }
  const WATCH = [
    ["#log", n => n.classList && (n.classList.contains("msg") || n.classList.contains("card")), 8, 260],
    ["#view", n => n.nodeType === 1, 6, 280],
  ];
  function watch() {
    WATCH.forEach(([sel, pick, dy, dur]) => {
      const root = document.querySelector(sel);
      if (!root || root.dataset.lkw) return; root.dataset.lkw = "1";
      new MutationObserver(ms => {
        let i = 0;
        ms.forEach(m => m.addedNodes.forEach(n => { if (n.nodeType === 1 && pick(n)) enter(n, dy, dur, Math.min(i++, 6) * 35); }));
      }).observe(root, { childList: true });
    });
  }
  // Panels and Home cards stagger in when they appear anywhere.
  // perf (Dec 2026): watch() and mountStrip() (a document-wide querySelectorAll) ran on every mutation batch in the
  // window, including each streamed frame and each terminal repaint. Now once per frame at most, and records from
  // the terminal or the chat log (which has its own watcher above) are skipped before any selector work.
  let mountQ = 0;
  const mountSoon = () => { if (!mountQ) mountQ = requestAnimationFrame(() => { mountQ = 0; watch(); mountStrip(); }); };
  const noisy = n => n.nodeType === 1 && n.closest && n.closest(".xterm, #log, .tm-stage");
  new MutationObserver(ms => {
    ms = ms.filter(m => !noisy(m.target));
    if (!ms.length) return;
    mountSoon();
    let i = 0;
    ms.forEach(m => m.addedNodes.forEach(n => {
      if (n.nodeType !== 1) return;
      const hits = n.matches && n.matches(".rt-inner, .ov-card, .hcard, .suggest button, .menu, .pop") ? [n] : (n.querySelectorAll ? [...n.querySelectorAll(".hcard, .suggest button")] : []);
      hits.forEach(el => enter(el, 6, 300, Math.min(i++, 8) * 40));
    }));
  }).observe(document.documentElement, { childList: true, subtree: true });
  watch(); mountStrip();

  return { LOOKS, get, set, apply, renderGroup, liteGlass, setLiteGlass, paperWin, setPaperWin };
})();
window.ArgusLooks = ArgusLooks;
