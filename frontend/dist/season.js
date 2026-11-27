// Redesign: a living Argus backdrop. The background follows the season and the time of day (sky, glow, particles)
// across every screen, and Home gets a calendar card. Frontend only: no Go, prefs or ~/.argus change.
// Pauses when the window is hidden, and draws one still frame when motion is reduced (ArgusMotion).
// Seasons by month: Dec–Feb winter (snow), Mar–May spring (petals), Jun–Aug summer (sun motes / fireflies),
// Sep–Nov autumn (leaves). Time of day: dawn 5–8, day 8–17, dusk 17–20, night 20–5.
// The calendar's Scene switch stores a preview in localStorage "argus.scene" (auto | winter | spring | summer | autumn).
const Season = (() => {
  const KEY = "argus.scene", TOD_KEY = "argus.scene.tod";
  const SEASONS = ["winter", "spring", "summer", "autumn"];
  const TODS = ["dawn", "day", "dusk", "night"];
  const NAMES = { winter: "Winter", spring: "Spring", summer: "Summer", autumn: "Autumn" };
  const TOD_NAMES = { dawn: "Dawn", day: "Daytime", dusk: "Dusk", night: "Night" };
  const START = { winter: 11, spring: 2, summer: 5, autumn: 8 }; // first month (0-based)
  const ICON = {
    winter: '<path d="M2 12h20M12 2v20"/><path d="m20 16-4-4 4-4"/><path d="m4 8 4 4-4 4"/><path d="m16 4-4 4-4-4"/><path d="m8 20 4-4 4 4"/>',
    spring: '<circle cx="12" cy="12" r="3"/><path d="M12 16.5A4.5 4.5 0 1 1 7.5 12 4.5 4.5 0 1 1 12 7.5a4.5 4.5 0 1 1 4.5 4.5 4.5 4.5 0 1 1-4.5 4.5"/>',
    summer: '<circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/>',
    autumn: '<path d="M11 20A7 7 0 0 1 9.8 6.1C15.5 5 17 4.48 19 2c1 2 2 4.18 2 8 0 5.5-4.78 10-10 10Z"/><path d="M2 21c0-3 1.85-5.36 5.08-6C9.5 14.52 12 13 13 12"/>',
    auto: '<path d="M12 3v3M12 18v3M3 12h3M18 12h3"/><circle cx="12" cy="12" r="4"/>',
    chevL: '<path d="m15 18-6-6 6-6"/>', chevR: '<path d="m9 18 6-6-6-6"/>', cal: '<rect x="3" y="4" width="18" height="18" rx="2"/><path d="M16 2v4M8 2v4M3 10h18"/>',
  };
  const svg = (k, cls = "i sm") => `<svg class="${cls} lc" viewBox="0 0 24 24" aria-hidden="true">${ICON[k]}</svg>`;
  const el = (tag, cls, html) => { const e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; };

  const seasonOf = m => (m === 11 || m <= 1) ? "winter" : m <= 4 ? "spring" : m <= 7 ? "summer" : "autumn";
  const todOf = hr => hr >= 5 && hr < 8 ? "dawn" : hr >= 8 && hr < 17 ? "day" : hr >= 17 && hr < 20 ? "dusk" : "night";
  const pref = () => { try { return localStorage.getItem(KEY) || "auto"; } catch (e) { return "auto"; } };
  const todPref = () => { try { return localStorage.getItem(TOD_KEY) || "auto"; } catch (e) { return "auto"; } };
  function current(d = new Date()) {
    const p = pref(), tp = todPref();
    return {
      season: SEASONS.includes(p) ? p : seasonOf(d.getMonth()),
      tod: TODS.includes(tp) ? tp : todOf(d.getHours()),
      auto: !SEASONS.includes(p),
      todAuto: !TODS.includes(tp),
    };
  }
  // The next season that starts after today, and how many days until it does.
  function nextSeason(d = new Date()) {
    const today = new Date(d.getFullYear(), d.getMonth(), d.getDate());
    let best = null;
    SEASONS.forEach(s => {
      let t = new Date(d.getFullYear(), START[s], 1);
      if (t <= today) t = new Date(d.getFullYear() + 1, START[s], 1);
      const days = Math.round((t - today) / 86400000);
      if (!best || days < best.days) best = { season: s, days, date: t };
    });
    return best;
  }

  // ---------------- the scene ----------------
  let layer = null, cv = null, ctx = null, W = 0, H = 0, dpr = 1, raf = 0, last = 0, cur = null;
  let parts = [], stars = [];
  const dark = () => document.documentElement.dataset.theme === "dark";
  const motionOn = () => !window.ArgusMotion || window.ArgusMotion.enabled !== false;
  const rnd = (a, b) => a + Math.random() * (b - a);
  const LEAVES = ["#D9692B", "#C2410C", "#E0A030", "#A63D2A", "#B8742A", "#CF8A2E"];
  const PETALS = ["#F4A7C0", "#F7C6D6", "#EFA0B8", "#FBE1EA", "#FFFFFF"];

  function mount() {
    if (layer || !document.body) return;
    layer = el("div", "", '<div class="ssky"></div><div class="sglow"></div><canvas></canvas><div class="sdrift"></div>');
    layer.id = "season"; layer.setAttribute("aria-hidden", "true");
    document.body.prepend(layer);
    cv = layer.querySelector("canvas"); ctx = cv.getContext("2d");
    resize(); apply();
    addEventListener("resize", () => { resize(); seed(); if (!raf) still(); });
    new MutationObserver(() => { seed(); if (!raf) still(); }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
    document.addEventListener("visibilitychange", tick);
    addEventListener("argusmotion", tick);
    setInterval(() => { const c = current(); if (!cur || c.season !== cur.season || c.tod !== cur.tod) apply(); }, 60 * 1000);
  }
  function resize() {
    // 1x DPR for ambient background particles: visually identical, 4x lighter GPU fill-rate.
    dpr = 1;
    W = innerWidth; H = innerHeight;
    cv.width = Math.max(1, Math.round(W * dpr)); cv.height = Math.max(1, Math.round(H * dpr));
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }
  function apply() {
    if (!layer) return;
    cur = current();
    layer.dataset.season = cur.season; layer.dataset.tod = cur.tod;
    document.documentElement.dataset.season = cur.season;
    seed(); tick();
    window.dispatchEvent(new CustomEvent("argusseason", { detail: cur }));
  }

  function make(s, anyY) {
    const y = anyY ? rnd(-20, H) : rnd(-60, -10);
    if (s === "winter") { const r = Math.pow(Math.random(), 1.8) * 2.6 + .8; return { x: rnd(0, W), y, r, vy: .35 + r * .32, sway: rnd(.3, 1.2), ph: rnd(0, 6.28), a: rnd(.55, .95) }; }
    if (s === "autumn") return { x: rnd(0, W), y, r: rnd(6, 11), vy: rnd(.55, 1.1), vx: rnd(.1, .5), sway: rnd(.6, 1.6), ph: rnd(0, 6.28), rot: rnd(0, 6.28), vr: rnd(-.03, .03), flip: rnd(0, 6.28), c: LEAVES[(Math.random() * LEAVES.length) | 0] };
    if (s === "spring") return { x: rnd(-40, W), y, r: rnd(3.5, 6.5), vy: rnd(.35, .75), vx: rnd(.35, .9), sway: rnd(.4, 1.1), ph: rnd(0, 6.28), rot: rnd(0, 6.28), vr: rnd(-.025, .025), flip: rnd(0, 6.28), c: PETALS[(Math.random() * PETALS.length) | 0] };
    // summer: golden motes by day (rise slowly), fireflies at dusk and night (wander, pulse)
    const ff = cur && (cur.tod === "night" || cur.tod === "dusk");
    return ff ? { ff: true, x: rnd(0, W), y: rnd(H * .3, H), r: rnd(1.4, 2.6), vx: rnd(-.3, .3), vy: rnd(-.3, .3), ph: rnd(0, 6.28), sp: rnd(.02, .05) }
      : { x: rnd(0, W), y: anyY ? rnd(0, H) : H + 10, r: rnd(1, 2.4), vy: -rnd(.12, .35), sway: rnd(.2, .6), ph: rnd(0, 6.28), sp: rnd(.015, .04) };
  }
  function seed() {
    if (!cur || !W) return;
    const area = W * H, dens = { winter: 13000, autumn: 36000, spring: 30000, summer: 32000 }[cur.season];
    const cap = cur.season === "winter" ? 110 : 48;
    const n = Math.max(10, Math.min(cap, Math.round(area / dens)));
    parts = Array.from({ length: n }, () => make(cur.season, true));
    stars = cur.tod === "night" && dark() ? Array.from({ length: Math.min(90, Math.round(area / 12000)) }, () => ({ x: rnd(0, W), y: Math.pow(Math.random(), 1.6) * H * .7, r: rnd(.4, 1.3), ph: rnd(0, 6.28), sp: rnd(.01, .03) })) : [];
  }

  function leaf(p, petal) {
    ctx.save(); ctx.translate(p.x, p.y); ctx.rotate(p.rot); ctx.scale(1, Math.max(.15, Math.abs(Math.cos(p.flip))));
    const s = p.r; ctx.fillStyle = p.c; ctx.globalAlpha = petal ? .85 : .9;
    ctx.beginPath();
    if (petal) { ctx.moveTo(0, -s); ctx.bezierCurveTo(s * .9, -s * .6, s * .7, s * .8, 0, s); ctx.bezierCurveTo(-s * .7, s * .8, -s * .9, -s * .6, 0, -s); }
    else { ctx.moveTo(0, -s); ctx.quadraticCurveTo(s * .75, -s * .1, 0, s); ctx.quadraticCurveTo(-s * .75, -s * .1, 0, -s); }
    ctx.fill();
    if (!petal) { ctx.strokeStyle = "rgba(80,40,10,.35)"; ctx.lineWidth = .8; ctx.beginPath(); ctx.moveTo(0, -s * .8); ctx.lineTo(0, s * 1.25); ctx.stroke(); }
    ctx.restore();
  }
  function draw(t, k) {
    ctx.clearRect(0, 0, W, H);
    const dk = dark(), s = cur.season;
    for (const st of stars) {
      st.ph += st.sp * k; ctx.globalAlpha = .35 + .45 * (.5 + .5 * Math.sin(st.ph));
      ctx.fillStyle = "#DCE6FF"; ctx.beginPath(); ctx.arc(st.x, st.y, st.r, 0, 6.283); ctx.fill();
    }
    for (let i = 0; i < parts.length; i++) {
      const p = parts[i];
      if (s === "winter") {
        p.ph += .012 * k; p.y += p.vy * k; p.x += Math.sin(p.ph) * p.sway * .35 * k;
        // Avoid ctx.shadowBlur (software-rasterized on Intel GPUs); draw a soft halo ring in light mode instead.
        if (!dk) {
          ctx.globalAlpha = p.a * .26; ctx.fillStyle = "#5A78AA";
          ctx.beginPath(); ctx.arc(p.x, p.y, p.r + 1.2, 0, 6.283); ctx.fill();
        }
        ctx.globalAlpha = p.a; ctx.fillStyle = "#FFFFFF";
        ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, 6.283); ctx.fill();
      } else if (s === "autumn" || s === "spring") {
        p.ph += .02 * k; p.flip += .03 * k; p.rot += p.vr * k;
        p.y += p.vy * k; p.x += (p.vx + Math.sin(p.ph) * p.sway * .5) * k;
        leaf(p, s === "spring");
      } else if (p.ff) {
        p.ph += p.sp * k; p.vx += rnd(-.02, .02) * k; p.vy += rnd(-.02, .02) * k;
        p.vx = Math.max(-.45, Math.min(.45, p.vx)); p.vy = Math.max(-.45, Math.min(.45, p.vy));
        p.x += p.vx * k; p.y += p.vy * k;
        if (p.x < -10) p.x = W + 10; if (p.x > W + 10) p.x = -10; if (p.y < H * .2) p.vy = Math.abs(p.vy); if (p.y > H + 10) p.y = H * .5;
        const a = .25 + .75 * Math.max(0, Math.sin(p.ph));
        ctx.globalAlpha = a * .22; ctx.fillStyle = dk ? "#DCFF78" : "#C8AA00";
        ctx.beginPath(); ctx.arc(p.x, p.y, p.r * 3.2, 0, 6.283); ctx.fill();
        ctx.globalAlpha = a; ctx.fillStyle = dk ? "#E9FF8A" : "#C8B400";
        ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, 6.283); ctx.fill();
      } else {
        p.ph += p.sp * k; p.y += p.vy * k; p.x += Math.sin(p.ph * 1.7) * p.sway * .3 * k;
        ctx.globalAlpha = .25 + .45 * (.5 + .5 * Math.sin(p.ph * 2));
        ctx.fillStyle = dk ? "#FFE7A8" : "#E2A93B";
        ctx.beginPath(); ctx.arc(p.x, p.y, p.r, 0, 6.283); ctx.fill();
      }
      // recycle what left the screen
      if (!p.ff && (p.y > H + 30 || p.y < -80 || p.x > W + 60 || p.x < -80)) parts[i] = make(s, false);
    }
    ctx.globalAlpha = 1;
  }
  const FPS_MS = 1000 / 30;
  function loop(t) {
    raf = requestAnimationFrame(loop);
    const dt = t - last;
    if (last && dt < FPS_MS) return;
    last = t;
    const k = Math.min(3, (dt || 33.3) / 16.67);
    draw(t, k);
  }
  function still() { if (cur && ctx) draw(0, 0); }
  function tick() {
    if (!layer) return;
    const live = !document.hidden && motionOn();
    if (live) { if (!raf) { last = performance.now(); raf = requestAnimationFrame(loop); } }
    else { cancelAnimationFrame(raf); raf = 0; still(); }
  }
  function set(v) {
    try {
      if (v === "auto") { localStorage.removeItem(KEY); localStorage.removeItem(TOD_KEY); }
      else localStorage.setItem(KEY, v);
    } catch (e) {}
    apply();
  }
  function setTod(v) {
    try { v === "auto" ? localStorage.removeItem(TOD_KEY) : localStorage.setItem(TOD_KEY, v); } catch (e) {}
    apply();
  }
  function cycleTod() {
    const curTod = todPref();
    const order = ["auto", ...TODS];
    setTod(order[(order.indexOf(curTod) + 1) % order.length]);
  }

  // ---------------- the calendar card ----------------
  // opts.onDay(date) runs when a day is clicked (Home drafts a question about that day).
  function calendar(opts = {}) {
    const loc = navigator.language || "en-US";
    const now = () => new Date();
    let shown = new Date(now().getFullYear(), now().getMonth(), 1);
    const c = el("div", "card hcal");
    const fmt = (o, d) => new Intl.DateTimeFormat(loc, o).format(d);
    const same = (a, b) => a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate();

    function paint() {
      const t = now(), sc = current(t), nx = nextSeason(t);
      const y = shown.getFullYear(), m = shown.getMonth();
      const lead = (new Date(y, m, 1).getDay() + 6) % 7; // Monday first
      const start = new Date(y, m, 1 - lead);
      const wds = Array.from({ length: 7 }, (_, i) => fmt({ weekday: "narrow" }, new Date(2024, 0, 1 + i))); // 1 Jan 2024 is a Monday
      let cells = "";
      for (let i = 0; i < 42; i++) {
        const d = new Date(start.getFullYear(), start.getMonth(), start.getDate() + i);
        const cls = ["d", d.getMonth() !== m ? "out" : "", same(d, t) ? "today" : "", i % 7 >= 5 ? "we" : "",
          d.getDate() === 1 && SEASONS.some(s => START[s] === d.getMonth()) ? "sstart" : ""].filter(Boolean).join(" ");
        const label = fmt({ weekday: "long", day: "numeric", month: "long", year: "numeric" }, d);
        cells += `<button class="${cls}" data-t="${d.getTime()}" title="${label}" aria-label="${label}">${d.getDate()}</button>`;
      }
      const isNow = y === t.getFullYear() && m === t.getMonth();
      const nextLine = nx.days === 0 ? `${NAMES[nx.season]} starts today` : `${NAMES[nx.season]} in ${nx.days} day${nx.days === 1 ? "" : "s"}`;
      c.innerHTML = `
        <div class="hcaltoday">
          <span class="hcalwd">${fmt({ weekday: "long" }, t)}</span>
          <span class="hcalday">${t.getDate()}</span>
          <span class="hcalmy">${fmt({ month: "long", year: "numeric" }, t)}</span>
          <span class="grow"></span>
          <button type="button" class="hcalscene" data-s="${sc.season}" title="Click to preview time of day (Dawn · Daytime · Dusk · Night · Auto)">${svg(sc.season)}<span>${NAMES[sc.season]} · ${TOD_NAMES[sc.tod]}</span></button>
          <span class="hcalnext">${svg(nx.season)}<span>${nextLine}</span></span>
        </div>
        <div class="hcalmain">
          <div class="hcalhd">
            <span class="htile">${svg("cal")}</span>
            <span class="htitle">${fmt({ month: "long", year: "numeric" }, shown)}</span>
            ${isNow ? "" : `<button class="btn ghost xs hcaltd">Today</button>`}
            <button class="btn ghost icon hcalp" title="Previous month" aria-label="Previous month">${svg("chevL")}</button>
            <button class="btn ghost icon hcaln" title="Next month" aria-label="Next month">${svg("chevR")}</button>
          </div>
          <div class="hcalgrid">${wds.map((w, i) => `<span class="wd${i >= 5 ? " we" : ""}">${w}</span>`).join("")}${cells}</div>
        </div>
        <div class="hcalft">
          <span class="label">Scene</span>
          <div class="seg hcalseg">${["auto", ...SEASONS].map(s => `<button data-s="${s}" class="${(sc.auto ? "auto" : sc.season) === s ? "on" : ""}" title="${s === "auto" ? "Follow the date and time" : "Preview " + NAMES[s]}">${svg(s)}<span>${s === "auto" ? "Auto" : NAMES[s]}</span></button>`).join("")}</div>
        </div>`;
      c.querySelector(".hcalp").onclick = () => { shown = new Date(y, m - 1, 1); paint(); };
      c.querySelector(".hcaln").onclick = () => { shown = new Date(y, m + 1, 1); paint(); };
      const td = c.querySelector(".hcaltd"); if (td) td.onclick = () => { shown = new Date(t.getFullYear(), t.getMonth(), 1); paint(); };
      c.querySelector(".hcalscene").onclick = () => { cycleTod(); paint(); };
      c.querySelectorAll(".hcalgrid .d").forEach(b => b.onclick = () => { if (opts.onDay) opts.onDay(new Date(+b.dataset.t)); });
      c.querySelectorAll(".hcalseg button").forEach(b => b.onclick = () => { set(b.dataset.s); paint(); });
    }
    paint();
    // Keep "today" right across midnight and the scene label right across the hour.
    const iv = setInterval(() => { if (!c.isConnected) return clearInterval(iv); paint(); }, 5 * 60 * 1000);
    return c;
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", mount); else mount();
  return { current, nextSeason, set, calendar, apply, NAMES };
})();
window.Season = Season;
