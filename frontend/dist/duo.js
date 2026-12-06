// v0.18.1 the Argus emblem, ported from Argus Mobile (DuoGlow.kt + StreamOrb.kt); 0.20.0: the emblem is the ARGUS
// mark, the brushed-silver A of four slanted bars (ArgusMark.kt, build/icon/argus-mark.svg), with a slow sheen while
// live. The gold halo is gone: drawHaloRing is a thin Electric Blue ring now. drawWaterOrb (the glass drop that rides a
// streaming reply in stream.js) and drawSplash stay as motion, not as the logo.
// Everything draws on a 2D canvas context in CSS pixels; t is the clock in seconds (0 = a still picture).
// <argus-emblem size="22" [live] [dim] [bare]> renders the emblem; it only moves while it is live, on screen, the
// window is shown and motion is on (one shared requestAnimationFrame loop for every live emblem, ~30 fps).
(() => {
  const TAU = Math.PI * 2;
  const COLORS = { black: "#0A0A0A", cobalt: "#0D28FF", electric: "#3466FF", electricText: "#6A8FFF", silver: "#A6ABB3", night: "#06103D", paper: "#F6F7F9" };
  const W = a => `rgba(255,255,255,${a})`;
  const BLUE = a => `rgba(52,102,255,${a})`;
  // ArgusGeom.BARS (mobile): each bar a quadrilateral in -0.5..0.5 units around the mark's centre, y down.
  const BARS = [
    [-0.0696, -0.3066, -0.0316, -0.2461, -0.3861, 0.3896, -0.5000, 0.4121],
    [0.0387, -0.2011, 0.0710, -0.1477, -0.1976, 0.2771, -0.2820, 0.3165],
    [0.0499, -0.0661, 0.1273, -0.0520, 0.3270, 0.2841, 0.2468, 0.2771],
    [-0.0007, -0.4177, 0.5000, 0.4177, 0.4114, 0.3980, 0.0035, -0.2771],
  ];
  const SILVER = ["#F7F9FB", "#B9C1CA", "#EDF0F3", "#8E98A3"];

  // Compose's radialGradient(colors) spreads the stops evenly (0, .5, 1). Transparent stops keep the colour's
  // own RGB so canvas interpolation does not darken towards black.
  function radial(ctx, x, y, r, stops) {
    const g = ctx.createRadialGradient(x, y, 0, x, y, Math.max(r, .01));
    stops.forEach(([o, c]) => g.addColorStop(Math.min(1, Math.max(0, o)), c));
    return g;
  }

  /** The droplet: wobbling outline, frosted body, refraction, rim, caustic, specular. stretch > 1 falls, < 1 squashes. */
  function drawWaterOrb(ctx, cx, cy, r, t = 0, stretch = 1, alpha = 1) {
    if (alpha <= 0 || r <= 0) return;
    ctx.save();
    // glow
    ctx.fillStyle = radial(ctx, cx, cy, r * 2.4, [[0, W(.16 * alpha)], [1, W(0)]]);
    ctx.beginPath(); ctx.arc(cx, cy, r * 2.4, 0, TAU); ctx.fill();
    const n = 28;
    const sx = 1 / Math.sqrt(Math.max(stretch, .2)), sy = stretch;
    const path = new Path2D();
    for (let i = 0; i <= n; i++) {
      const a = (i / n) * TAU;
      const k = 1 + .055 * Math.sin(3 * a + t * 2.2) + .03 * Math.sin(5 * a - t * 3.1) + .02 * Math.sin(2 * a + t * 1.3);
      const heavy = 1 + .06 * ((Math.sin(a) + 1) / 2);   // a drop is a little heavier at the bottom
      const x = cx + Math.cos(a) * r * k * sx;
      const y = cy + Math.sin(a) * r * k * sy * heavy;
      if (i === 0) path.moveTo(x, y); else path.lineTo(x, y);
    }
    path.closePath();
    // body: frosted, brighter at the top-left
    ctx.fillStyle = radial(ctx, cx - r * .35, cy - r * .4, r * 1.6, [[0, W(.62 * alpha)], [.5, W(.20 * alpha)], [1, `rgba(154,154,160,${.18 * alpha})`]]);
    ctx.fill(path);
    // refraction: the ground seen through the drop, darker at the bottom-right
    ctx.fillStyle = radial(ctx, cx - r * .2, cy - r * .25, r * 1.25, [[0, "rgba(0,0,0,0)"], [1, `rgba(0,0,0,${.32 * alpha})`]]);
    ctx.fill(path);
    // rim
    const rim = ctx.createLinearGradient(cx - r, cy - r, cx + r, cy + r);
    rim.addColorStop(0, W(.75 * alpha)); rim.addColorStop(1, W(.10 * alpha));
    ctx.strokeStyle = rim; ctx.lineWidth = Math.max(r * .11, 1);
    ctx.stroke(path);
    // caustic: light focused through the drop onto its lower edge (start 35°, sweep 70°, oval 1.24 r)
    ctx.strokeStyle = W(.38 * alpha); ctx.lineWidth = r * .14;
    ctx.beginPath();
    ctx.ellipse(cx, cy + r * .07 * sy, r * .62 * sx, r * .62 * sy, 0, 35 * Math.PI / 180, 105 * Math.PI / 180);
    ctx.stroke();
    // specular highlight (oval .42 r × .26 r, top-left) and its small dot
    ctx.fillStyle = W(.92 * alpha);
    ctx.beginPath();
    ctx.ellipse(cx - r * .58 * sx + r * .21, cy - r * .62 * sy + r * .13, r * .21, r * .13, 0, 0, TAU);
    ctx.fill();
    ctx.fillStyle = W(.7 * alpha);
    ctx.beginPath(); ctx.arc(cx + r * .30 * sx, cy - r * .42 * sy, r * .07, 0, TAU); ctx.fill();
    ctx.restore();
  }

  /** The ring (0.20.0: a thin Electric Blue ring, no gold), radius ≈ 1.75 r, breathing gently with the clock. */
  function drawHaloRing(ctx, cx, cy, r, t = 0, alpha = 1) {
    if (alpha <= .01 || r <= 0) return;
    ctx.save();
    const ringR = r * 1.75 * (1 + .03 * Math.sin(t * 1.7));
    const w = Math.max(r * .14, 1);
    const outer = ringR + w * 3.2;
    ctx.fillStyle = radial(ctx, cx, cy, outer, [[0, BLUE(0)], [Math.max(0, (ringR - w * 3) / outer), BLUE(0)], [ringR / outer, BLUE(.30 * alpha)], [1, BLUE(0)]]);
    ctx.beginPath(); ctx.arc(cx, cy, outer, 0, TAU); ctx.fill();
    const g = ctx.createLinearGradient(cx - ringR, cy - ringR, cx + ringR, cy + ringR);
    g.addColorStop(0, `rgba(106,143,255,${alpha})`); g.addColorStop(1, `rgba(13,40,255,${.9 * alpha})`);
    ctx.strokeStyle = g; ctx.lineWidth = w;
    ctx.beginPath(); ctx.arc(cx, cy, ringR, 0, TAU); ctx.stroke();
    ctx.restore();
  }

  /** The ARGUS mark: the silver A, w px across (the bars fill `fill` of it). t slides the sheen; 0 = still. */
  function drawArgusMark(ctx, cx, cy, w, t = 0, alpha = 1, fill = .62, ink = null) {
    if (alpha <= 0 || w <= 0) return;
    const k = w * fill, shift = Math.sin(t * .25 * 4) * .18 * k;
    ctx.save();
    ctx.globalAlpha = alpha;
    if (ink) ctx.fillStyle = ink;
    else {
      const g = ctx.createLinearGradient(cx - k / 2 + shift, cy - k / 2 + shift, cx + k / 2 + shift, cy + k / 2 + shift);
      SILVER.forEach((c, i) => g.addColorStop(i / (SILVER.length - 1), c));
      ctx.fillStyle = g;
    }
    for (const b of BARS) {
      ctx.beginPath(); ctx.moveTo(cx + b[0] * k, cy + b[1] * k);
      for (let i = 2; i < b.length; i += 2) ctx.lineTo(cx + b[i] * k, cy + b[i + 1] * k);
      ctx.closePath(); ctx.fill();
    }
    ctx.restore();
  }

  /** A ripple where the drop landed: two thin expanding ellipses and two splash beads (p 0 → 1). */
  function drawSplash(ctx, x, y, r, p) {
    if (p <= 0 || p >= 1) return;
    ctx.save();
    const fade = 1 - p;
    for (let k = 0; k <= 1; k++) {
      const q = Math.min(1, Math.max(0, p - k * .18));
      if (q <= 0) continue;
      const w = r * (1.2 + q * 6), h = w * .28;
      ctx.strokeStyle = W(.45 * fade * (1 - k * .4)); ctx.lineWidth = Math.max(r * .12, 1);
      ctx.beginPath(); ctx.ellipse(x, y + r * .6, w, h, 0, 0, TAU); ctx.stroke();
    }
    const up = Math.sin(p * Math.PI) * r * 2.2;
    ctx.fillStyle = W(.7 * fade);
    for (const s of [-1, 1]) { ctx.beginPath(); ctx.arc(x + s * r * (.8 + p * 2.2), y - up, r * .16, 0, TAU); ctx.fill(); }
    ctx.restore();
  }

  /** The Argus emblem (0.20.0): the silver A, centred in a square of side w. */
  function drawDuoEmblem(ctx, cx, cy, w, t = 0, alpha = 1) {
    drawArgusMark(ctx, cx, cy, w, t, alpha, .78);
  }

  // Desktop only: silver on a light ground is too faint, so on light the A sits on a small cobalt-black tile
  // (the app icon's tile). lens=false (halo-only) draws nothing.
  function drawLightBacking(ctx, cx, cy, r, t = 0, alpha = 1, lens = true) {
    if (!lens) return;
    const s = r / .19, half = s / 2, rad = s * .24;
    ctx.save();
    const g = ctx.createLinearGradient(0, cy - half, 0, cy + half);
    g.addColorStop(0, `rgba(6,16,61,${alpha})`); g.addColorStop(1, `rgba(10,10,10,${alpha})`);
    ctx.fillStyle = g;
    ctx.beginPath();
    if (ctx.roundRect) ctx.roundRect(cx - half, cy - half, s, s, rad); else ctx.rect(cx - half, cy - half, s, s);
    ctx.fill();
    ctx.restore();
  }

  // ---------------- the shared clock ----------------
  const t0 = performance.now();
  const now = () => (performance.now() - t0) / 1000;
  const motion = () => !!(window.ArgusMotion ? window.ArgusMotion.enabled : !matchMedia("(prefers-reduced-motion: reduce)").matches);
  const isLight = () => document.documentElement.dataset.theme !== "dark";

  const live = new Set();       // emblems that want frames
  let raf = 0, last = 0;
  function loop(ts) {
    raf = 0;
    if (!motion() || document.hidden) return;
    let any = false;
    const step = ts - last >= 1000 / 30;
    if (step) last = ts;
    live.forEach(e => {
      if (!e.isConnected) { live.delete(e); return; }
      if (!e._visible) return;
      any = true;
      if (step) e.draw(now());
    });
    if (any) raf = requestAnimationFrame(loop);
  }
  const kick = () => { if (!raf && live.size && motion() && !document.hidden) raf = requestAnimationFrame(loop); };

  const io = typeof IntersectionObserver === "function" ? new IntersectionObserver(es => {
    es.forEach(en => { en.target._visible = en.isIntersecting; });
    kick();
  }) : null;

  class ArgusEmblem extends HTMLElement {
    static get observedAttributes() { return ["live", "animate", "size", "dim", "halo-only"]; }
    constructor() {
      super();
      this.canvas = document.createElement("canvas");
      this.canvas.setAttribute("aria-hidden", "true");
      this.canvas.style.display = "block";
      this.attachShadow({ mode: "open" }).appendChild(this.canvas);
      this._visible = !io;
      this._t = 0;
    }
    get size() { return Number(this.getAttribute("size")) || 22; }
    get live() { return this.hasAttribute("live") || this.hasAttribute("animate"); }
    set live(v) { this.toggleAttribute("live", !!v); }
    // perf (Dec 2026): only a live emblem is watched for visibility. A day-long chat holds thousands of still marks, and
    // an IntersectionObserver re-checks every target it holds on each scrolled frame.
    connectedCallback() {
      this.layout();
      this.sync();
    }
    disconnectedCallback() { live.delete(this); if (io && this._io) { io.unobserve(this); this._io = false; } }
    attributeChangedCallback(name) { if (!this.isConnected) return; if (name === "size") this.layout(); this.sync(); }
    layout() {
      const s = this.size, dpr = window.devicePixelRatio || 1;
      this.canvas.width = Math.round(s * dpr); this.canvas.height = Math.round(s * dpr);
      this.canvas.style.width = this.canvas.style.height = s + "px";
      this.draw(this._t);
    }
    // Live: joins the shared loop. Not live (or motion off): one still frame.
    sync() {
      if (this.live && motion()) { if (io && !this._io) { this._io = true; io.observe(this); } live.add(this); kick(); }
      else { live.delete(this); if (io && this._io) { io.unobserve(this); this._io = false; } this.draw(motion() ? this._t : 0); }
    }
    draw(t = 0) {
      this._t = t;
      const ctx = this.canvas.getContext("2d"); if (!ctx) return;
      const s = this.size, dpr = this.canvas.width / s;
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, s, s);
      const a = this.hasAttribute("dim") ? .45 : 1;
      // halo-only: Argus's drop is out riding a streaming reply (stream.js); the label keeps just the ring.
      const haloOnly = this.hasAttribute("halo-only");
      if (isLight() && !this.hasAttribute("bare")) drawLightBacking(ctx, s / 2, s / 2, s * .19, t, a, !haloOnly);
      if (haloOnly) drawHaloRing(ctx, s / 2, s / 2, s * .19, t, a);
      else drawDuoEmblem(ctx, s / 2, s / 2, s, t, a);
    }
  }
  customElements.define("argus-emblem", ArgusEmblem);

  const redrawAll = () => document.querySelectorAll("argus-emblem").forEach(e => { e.layout(); e.sync(); });
  new MutationObserver(redrawAll).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme"] });
  window.addEventListener("argusmotion", redrawAll);
  matchMedia("(prefers-reduced-motion: reduce)").addEventListener?.("change", () => setTimeout(redrawAll, 0));
  document.addEventListener("visibilitychange", kick);

  window.Duo = { drawWaterOrb, drawHaloRing, drawSplash, drawDuoEmblem, drawArgusMark, drawLightBacking, COLORS, now, motion, isLight, kick };
})();

