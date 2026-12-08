// v0.18.1 StreamOrb + duoShimmer, ported from Argus Mobile (StreamOrb.kt OrbLayer, DuoGlow.kt duoShimmer).
// While a reply streams, Argus's glass drop leaves its halo (the halo stays on the reply's Argus label) and rides
// the end of the newest text line. When a code block, table, card or image appears it falls onto that block's top
// edge (gravity ease, stretched while falling, squash + splash on landing), then follows the text below. When the
// reply ends it glides home and the pair rests, dimmed, beside the newest reply only.
// The newest words get a soft Argus-blue halo behind them with a running glint (0.33.1: behind the text, never over it).
// Draw-only overlays: one drop canvas moved by transform, one shimmer canvas blended over the text. No layout
// change, text stays selectable (pointer-events: none). Reduced motion: the drop just sits at the end and fades;
// no fall, glow or sweep.
(() => {
  const D = () => window.Duo;
  const motion = () => !!(window.ArgusMotion ? window.ArgusMotion.enabled : true);
  const R = 5.5;                    // drop radius in CSS px (desktop text is 14 px)
  const BOX = Math.ceil(R * 10);    // drop canvas side: room for glow, stretch and splash
  const GAP = 9;                    // between the last character and the drop's centre
    const RICH = "pre, .code, table, .acard, img, svg.mermaid, .mermaid, .card";
  const FALL_PX = 28;
  const fallMs = dy => Math.min(560, Math.max(220, Math.sqrt(Math.max(0, dy)) * 38));
  const easeStd = t => { // cubic-bezier(.4,0,.2,1), solved numerically
    let lo = 0, hi = 1, x = 0;
    for (let i = 0; i < 18; i++) { x = (lo + hi) / 2; const bx = 3 * (1 - x) * (1 - x) * x * .4 + 3 * (1 - x) * x * x * .2 + x * x * x; if (bx < t) lo = x; else hi = x; }
    return 3 * (1 - x) * (1 - x) * x * 0 + 3 * (1 - x) * x * x * 1 + x * x * x;
  };
  const dpr = () => window.devicePixelRatio || 1;
  const blueFor = () => D().isLight() ? { main: "13,40,255", light: "52,102,255", blend: "lighten" } : { main: "52,102,255", light: "106,143,255", blend: "darken" };

  let S = null;        // the live (or homing) stream state
  let frozen = false;  // shots: hold the current frame
  let raf = 0;

  // ---------- measuring (reads only; nothing here writes layout) ----------
  function lastTextNode(root) {
    const w = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
      acceptNode: n => (!n.nodeValue.trim() || n.parentElement.closest(RICH + ", .afade, .amore, .ahead")) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
    });
    let last = null, n;
    while ((n = w.nextNode())) last = n;
    return last;
  }
  function lastRich(root) {
    const all = root.querySelectorAll(RICH);
    for (let i = all.length - 1; i >= 0; i--) { const e = all[i]; if (!e.parentElement.closest(RICH) && e.getBoundingClientRect().height > 4) return e; }
    return null;
  }
  // Where the drop should be, in the reply element's own coordinates, and whether it is the top of a block.
  function aim(s) {
    const host = s.turn.el.getBoundingClientRect();
    const md = s.turn.mdEl;
    const tn = lastTextNode(md), rich = lastRich(md);
    const richAfter = rich && (!tn || (tn.compareDocumentPosition(rich) & Node.DOCUMENT_POSITION_FOLLOWING));
    if (richAfter) {
      const r = rich.getBoundingClientRect();
      return { x: r.left - host.left + 22, y: r.top - host.top - R * .95, card: true, line: null };
    }
    if (!tn) return null;
    const rg = document.createRange();
    rg.selectNodeContents(tn);
    const rects = (typeof rg.getClientRects === "function" ? [...rg.getClientRects()] : []).filter(r => r.width > 0 || r.height > 0);
    const r = rects[rects.length - 1];
    if (!r) return null;
    return { x: r.right - host.left + GAP, y: r.top - host.top + r.height / 2, card: false,
      line: { right: r.right - host.left, top: r.top - host.top, bottom: r.bottom - host.top } };
  }
  // The label mark the drop rests in. 0.24.5: null when it isn't on screen (the reply's Argus label is hidden in the
  // current look): gliding "home" then flew the drop to a made-up spot in the corner, or left it over the text.
  function homeOf(s) {
    const mk = s.turn.el.querySelector(".who .mk");
    if (!mk || !mk.getClientRects().length) return null;
    const host = s.turn.el.getBoundingClientRect(), r = mk.getBoundingClientRect();
    if (!r.width || !r.height) return null;
    return { x: r.left - host.left + r.width / 2, y: r.top - host.top + r.height / 2 };
  }
  // 0.24.5: the drop never waits where the text used to be. When the words it rode are frozen above a step, an
  // approval card or a new part of the reply (inline steps), its old spot is now over other content: it fades out
  // there and comes back at the end of the next words.
  function park(s) {
    if (!s) return;
    s.pos = null; s.target = null; s.line = null; s.fall = null; s.squash = null;
    s.vel = { x: 0, y: 0 }; s.stretch = 1; s.splash = 1;
    kick();
  }
  const whoEmblem = el => el && el.querySelector(".who .mk argus-emblem");

  // ---------- overlays ----------
  function makeOverlay(turn) {
    turn.el.classList.add("streaming-host");
    const drop = document.createElement("canvas");
    drop.className = "sdrop"; drop.setAttribute("aria-hidden", "true");
    drop.width = drop.height = Math.round(BOX * dpr());
    drop.style.width = drop.style.height = BOX + "px";
    const shim = document.createElement("canvas");
    shim.className = "sshim"; shim.setAttribute("aria-hidden", "true");
    // 0.33.1: both canvases sit in a layer clipped to the reply (polish.css .sovl). Unclipped, a drop or glow left
    // where the last words were (the end of a long table, before the final render folds it into a card) still counted
    // as scrollable overflow, so #log kept its old height: the view sat on blank space below the reply until the
    // glow faded and the canvases were removed.
    const ovl = document.createElement("div");
    ovl.className = "sovl"; ovl.setAttribute("aria-hidden", "true");
    ovl.append(shim, drop);
    turn.el.append(ovl);
    return { drop, shim, ovl };
  }

  function start(turn) {
    if (S && S.turn === turn) return S;
    if (S) finishNow(S);
    const o = makeOverlay(turn);
    S = { turn, ...o, pos: null, vel: { x: 0, y: 0 }, target: null, card: false, stretch: 1, splash: 1,
      fall: null, squash: null, glow: 0, sweep: -1, homing: null, live: true, line: null, t: 0, alpha: 1 };
    // the drop leaves the halo: the label keeps only the ring while the drop travels
    restNewest(turn.el, true);
    kick();
    return S;
  }

  function finishNow(s) {
    (s.ovl || s.drop).remove(); s.shim.remove(); s.drop.remove(); s.turn.el.classList.remove("streaming-host");
    if (S === s) S = null;
  }

  // ---------- the frame ----------
  function frame(ts) {
    raf = 0;
    const s = S; if (!s) return;
    if (!s.turn.el.isConnected) { finishNow(s); return; }
    const now = performance.now();
    const dt = Math.min(.05, s.last ? (now - s.last) / 1000 : 1 / 60); s.last = now;
    const mo = motion();
    if (!frozen) s.t = D().now();

    // where to go
    if (s.live) {
      const em = whoEmblem(s.turn.el);   // the label mark can attach after the first delta
      if (em && (!em.hasAttribute("halo-only") || em.hasAttribute("dim"))) restNewest(s.turn.el, true);
      const a = aim(s);
      if (!a && (s.pos || s.target)) { s.pos = null; s.target = null; s.line = null; s.fall = null; }
      if (a) {
        if (!s.pos) {
          const h = s.fresh ? null : homeOf(s);
          s.pos = mo && h ? { x: h.x, y: h.y } : { x: a.x, y: a.y };
          s.fresh = false;
        }
        const prev = s.target;
        s.target = a; s.line = a.line;
        if (mo && prev && a.y - s.pos.y > FALL_PX && !s.fall) {
          s.fall = { from: { ...s.pos }, to: { x: a.x, y: a.y }, t0: now, ms: fallMs(a.y - s.pos.y), card: a.card };
        } else if (s.fall) { s.fall.to = { x: a.x, y: a.y }; }
      }
    }
    // move
    if (s.pos && s.target) {
      if (!mo) { s.pos = { x: s.target.x, y: s.target.y }; s.vel = { x: 0, y: 0 }; s.stretch = 1; }
      else if (s.fall) {
        const p = Math.min(1, (now - s.fall.t0) / s.fall.ms), e = p * p;   // gravity: quadratic ease-in
        s.pos = { x: s.fall.from.x + (s.fall.to.x - s.fall.from.x) * e, y: s.fall.from.y + (s.fall.to.y - s.fall.from.y) * e };
        s.stretch = 1 + .22 * Math.min(1, p * 2);
        if (p >= 1) {
          s.squash = { t0: now }; s.vel = { x: 0, y: 0 };
          if (s.fall.card) s.splash = 0;
          s.fall = null;
        }
      } else {
        // spring (damping ≈ .8, medium-low stiffness), moved by transform only
        const k = 120, c = 2 * Math.sqrt(k) * .8;
        for (const ax of ["x", "y"]) {
          const f = (s.target[ax] - s.pos[ax]) * k - s.vel[ax] * c;
          s.vel[ax] += f * dt; s.pos[ax] += s.vel[ax] * dt;
        }
      }
      if (s.squash) {
        // landing: squash to .72 then a bouncy spring back to 1
        const q = (now - s.squash.t0) / 1000;
        s.stretch = 1 - .28 * Math.exp(-q * 9) * Math.cos(q * 26);
        if (q > .7) { s.stretch = 1; s.squash = null; }
      }
      if (s.splash < 1) s.splash = Math.min(1, s.splash + dt / .56);
    }
    // homing: glide to the halo, then hand over to the resting pair
    if (s.homing && !s.homing.to) {
      // no label on screen to go home to: fade where it is
      s.alpha = Math.max(0, 1 - (now - s.homing.t0) / 260);
      if (s.alpha <= 0) { s.pos = null; restNewest(s.turn.el, false); }
    } else if (s.homing) {
      const p = mo ? Math.min(1, (now - s.homing.t0) / s.homing.ms) : 1;
      const e = easeStd(p);
      if (s.pos && mo) s.pos = { x: s.homing.from.x + (s.homing.to.x - s.homing.from.x) * e, y: s.homing.from.y + (s.homing.to.y - s.homing.from.y) * e };
      s.alpha = mo ? 1 : Math.max(0, 1 - (now - s.homing.t0) / 220);
      if ((mo && p >= 1) || (!mo && s.alpha <= 0)) {
        s.pos = null; // the drop is home
        restNewest(s.turn.el, false);
      }
    }
    // shimmer: glow while live, one sweep after
    if (mo) {
      if (s.live) s.glow = Math.min(1, s.glow + dt / .24);
      else s.glow = Math.max(0, s.glow - dt / .7);
      if (s.sweep >= 0) { s.sweep += dt * 1000 / 1200; if (s.sweep > 1) s.sweep = -2; }
    } else { s.glow = 0; s.sweep = -2; }

    drawDrop(s);
    drawShimmer(s);

    const busy = s.live || s.pos || s.glow > .01 || (s.sweep >= 0 && s.sweep <= 1);
    if (!busy) { finishNow(s); return; }
    // reduced motion: a still drop needs no frames until the next delta, scroll or resize
    if (!frozen && !document.hidden && (mo || !s.live)) raf = requestAnimationFrame(frame);
  }
  const kick = () => { if (!raf && S && !frozen) raf = requestAnimationFrame(frame); };

  function drawDrop(s) {
    const cv = s.drop, ctx = cv.getContext("2d"), k = dpr();
    if (!ctx) return;
    if (!s.pos) { cv.style.opacity = "0"; return; }
    cv.style.opacity = "1";
    const half = BOX / 2;
    cv.style.transform = `translate3d(${(s.pos.x - half).toFixed(2)}px, ${(s.pos.y - half).toFixed(2)}px, 0)`;
    ctx.setTransform(k, 0, 0, k, 0, 0);
    ctx.clearRect(0, 0, BOX, BOX);
    const mo = motion();
    if (D().isLight()) {
      // the same small dark lens the emblem uses on light grounds, so the white glass reads
      const g = ctx.createRadialGradient(half, half, 0, half, half, R * 1.55);
      g.addColorStop(0, `rgba(44,44,50,${.9 * s.alpha})`); g.addColorStop(.7, `rgba(20,20,24,${.85 * s.alpha})`); g.addColorStop(1, "rgba(20,20,24,0)");
      ctx.save(); ctx.translate(half, half); ctx.scale(1 / Math.sqrt(s.stretch), s.stretch); ctx.translate(-half, -half);
      ctx.fillStyle = g; ctx.beginPath(); ctx.arc(half, half, R * 1.55, 0, Math.PI * 2); ctx.fill(); ctx.restore();
    }
    D().drawSplash(ctx, half, half, R, s.splash);
    D().drawWaterOrb(ctx, half, half, R, mo ? s.t : 0, s.stretch, s.alpha);
  }

  // 0.33.1 (the owner, 2026-12-04 "just make blue shimmer around new words rather than that overpowering word masking
  // colour over my text"): the shimmer no longer blends a blue cloud over the reply. It is drawn BEHIND the text
  // (normal blending, the canvas sits under the words), only around the newest words: a soft blue halo hugging
  // their line boxes with a glint running along them. The text keeps its own colour; nothing paints over it.
  const NEW_CHARS = 36;
  function newestRects(md) {
    const w = document.createTreeWalker(md, NodeFilter.SHOW_TEXT, {
      acceptNode: n => (!n.nodeValue.trim() || n.parentElement.closest(RICH + ", .afade, .amore, .ahead")) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
    });
    const nodes = []; let n;
    while ((n = w.nextNode())) nodes.push(n);
    if (!nodes.length) return [];
    const last = nodes[nodes.length - 1];
    let need = NEW_CHARS, i = nodes.length - 1, startNode = last, startOff = 0;
    for (; i >= 0; i--) {
      const len = nodes[i].nodeValue.length;
      startNode = nodes[i];
      if (len >= need) { startOff = len - need; break; }
      need -= len; startOff = 0;
    }
    // start on a word boundary so a half word is never lit
    const v = startNode.nodeValue;
    while (startOff > 0 && startOff < v.length && !/\s/.test(v[startOff - 1])) startOff++;
    const rg = document.createRange();
    try { rg.setStart(startNode, Math.min(startOff, v.length)); rg.setEnd(last, last.nodeValue.length); } catch (_) { return []; }
    return (typeof rg.getClientRects === "function" ? [...rg.getClientRects()] : []).filter(r => r.width > 1 && r.height > 1);
  }
  function roundRect(ctx, x, y, w, h, r) {
    r = Math.min(r, h / 2, w / 2);
    ctx.beginPath(); ctx.moveTo(x + r, y); ctx.arcTo(x + w, y, x + w, y + h, r); ctx.arcTo(x + w, y + h, x, y + h, r);
    ctx.arcTo(x, y + h, x, y, r); ctx.arcTo(x, y, x + w, y, r); ctx.closePath();
  }

  function drawShimmer(s) {
    const cv = s.shim, md = s.turn.mdEl;
    const g = s.glow;
    const on = g > .01;
    if (!on) { if (cv.width) { cv.width = 0; cv.height = 0; } cv.style.display = "none"; return; }
    const host = s.turn.el.getBoundingClientRect();
    const rects = newestRects(md).map(r => ({ x: r.left - host.left, y: r.top - host.top, w: r.width, h: r.height }));
    if (!rects.length) { cv.style.display = "none"; return; }
    cv.style.display = "";
    const PAD = 14;
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const r of rects) { x0 = Math.min(x0, r.x); y0 = Math.min(y0, r.y); x1 = Math.max(x1, r.x + r.w); y1 = Math.max(y1, r.y + r.h); }
    x0 -= PAD; y0 -= PAD; x1 += PAD; y1 += PAD;
    const k = dpr(), w = Math.ceil(x1 - x0), hgt = Math.ceil(y1 - y0);
    if (cv.width !== Math.round(w * k) || cv.height !== Math.round(hgt * k)) { cv.width = Math.round(w * k); cv.height = Math.round(hgt * k); }
    cv.style.width = w + "px"; cv.style.height = hgt + "px";
    cv.style.transform = `translate3d(${x0.toFixed(1)}px, ${y0.toFixed(1)}px, 0)`;
    cv.style.mixBlendMode = "normal";
    const ctx = cv.getContext("2d");
    if (!ctx) return;
    ctx.setTransform(k, 0, 0, k, -x0 * k, -y0 * k);
    ctx.clearRect(x0, y0, w, hgt);
    const b = blueFor(), light = D().isLight();
    const base = (light ? .16 : .22) * g;
    // the halo: soft blue around each line box of the newest words, strongest at the very newest end
    const total = rects.reduce((t, r) => t + r.w, 0) || 1;
    let run = 0;
    for (const r of rects) {
      const a0 = .35 + .65 * (run / total), a1 = .35 + .65 * ((run + r.w) / total);
      run += r.w;
      const lg = ctx.createLinearGradient(r.x, 0, r.x + r.w, 0);
      lg.addColorStop(0, `rgba(${b.main},${base * a0})`); lg.addColorStop(1, `rgba(${b.main},${base * a1})`);
      ctx.save();
      ctx.shadowColor = `rgba(${b.main},${Math.min(1, base * 2.2)})`; ctx.shadowBlur = 10;
      ctx.fillStyle = lg; roundRect(ctx, r.x - 3, r.y + 1, r.w + 6, r.h - 2, 6); ctx.fill();
      ctx.restore();
    }
    // the shimmer: a light glint running along the newest words, again and again
    const p = (s.t * .7) % 1, pos = p * total;
    run = 0;
    for (const r of rects) {
      if (pos >= run - 24 && pos <= run + r.w + 24) {
        const gx = r.x + (pos - run);
        const lg = ctx.createLinearGradient(gx - 22, 0, gx + 22, 0);
        lg.addColorStop(0, `rgba(${b.light},0)`); lg.addColorStop(.5, `rgba(${b.light},${(light ? .28 : .34) * g})`); lg.addColorStop(1, `rgba(${b.light},0)`);
        ctx.save(); roundRect(ctx, r.x - 3, r.y + 1, r.w + 6, r.h - 2, 6); ctx.clip();
        ctx.fillStyle = lg; ctx.fillRect(gx - 22, r.y, 44, r.h);
        ctx.restore();
      }
      run += r.w;
    }
  }

  // ---------- the resting pair: beside the newest reply only ----------
  // traveling = the newest reply's drop is out riding the text, so its label shows only the halo.
  function restNewest(newest, traveling) {
    const all = [...document.querySelectorAll("#log .msg.argus")];
    const last = newest || all[all.length - 1];
    all.forEach(el => {
      const em = whoEmblem(el); if (!em) return;
      // awake (a turn is running, e.g. tools before any text): the pair stays bright; idle: it rests dimmed
      const awake = typeof busy !== "undefined" && busy;
      if (el === last) { em.toggleAttribute("halo-only", !!traveling); em.toggleAttribute("dim", !traveling && !awake); }
      else { em.setAttribute("halo-only", ""); em.removeAttribute("dim"); }
    });
  }
  let restQueued = 0;
  if (typeof setBusy === "function") { const ob = setBusy; setBusy = function () { ob.apply(this, arguments); queueRest(); }; }
  const queueRest = () => { if (restQueued || (S && S.live)) return; restQueued = requestAnimationFrame(() => { restQueued = 0; if (!(S && S.live)) restNewest(null, false); }); };
  new MutationObserver(ms => { if (ms.some(m => m.target.nodeType === 1 && (m.target.id === "log" || m.target.classList.contains("col") || m.target.classList.contains("mk")))) queueRest(); })
    .observe(document.body, { childList: true, subtree: true });

  // ---------- events (registered after app.js, so the text is already rendered) ----------
  on("delta", () => {
    if (typeof current === "undefined" || !current || !current.el) return;
    const s = start(current);
    if (s.homing || !s.live) s.fresh = true;
    s.live = true; s.homing = null; s.alpha = 1;
    kick();
  });
  // A step, an approval or a frozen part of the reply: the words the drop rode move, so it parks and comes back
  // at the end of the next words (instead of hanging over a step or the middle of a line).
  const parkLive = () => { if (S && S.live) { park(S); S.fresh = true; } };
  on("tool", parkLive); on("confirm", parkLive); on("tool_done", parkLive);
  function end() {
    const s = S; if (!s || !s.live) return;
    s.live = false;
    s.sweep = -2; // 0.33.1: no closing sweep over the reply
    const to = homeOf(s);
    s.fall = null; s.squash = null;
    s.homing = { from: s.pos ? { ...s.pos } : to, to, t0: performance.now(), ms: 700 };
    if (!s.pos) s.homing = null;
    if (!s.pos) restNewest(s.turn.el, false);
    kick();
  }
  on("done", end); on("error", end); on("stopped", end);
  // Unreleased: a code check (gate or review) runs after the words are written: the drop fades where it is and the
  // glow over the last words goes out, instead of sitting still on the last word as if the app had frozen. The
  // live "Reviewing the code" line under the reply carries the progress; new words bring the drop back.
  const settle = () => {
    const s = S; if (!s || !s.live) return;
    s.live = false; s.sweep = -2; s.fall = null; s.squash = null; s.fresh = true;
    s.homing = s.pos ? { from: { ...s.pos }, to: null, t0: performance.now(), ms: 260 } : null;
    kick();
  };
  on("critic", c => { if (c && c.state === "running") settle(); });
  on("gate", g => { if (g && (g.files || []).some(f => !f.green)) settle(); });
  window.addEventListener("resize", kick);
  window.addEventListener("argusmotion", kick);
  document.addEventListener("visibilitychange", kick);
  document.addEventListener("scroll", kick, true);

  window.StreamOrb = {
    // shots: run the loop for ms then hold that frame
    freeze(ms = 0) { frozen = false; kick(); return new Promise(r => setTimeout(() => { frozen = true; if (raf) cancelAnimationFrame(raf); raf = 0; r(S ? { pos: S.pos, glow: S.glow, card: S.target && S.target.card } : null); }, ms)); },
    thaw() { frozen = false; kick(); },
    state: () => S && { live: S.live, pos: S.pos, target: S.target, glow: S.glow, sweep: S.sweep },
    restNewest,
  };
})();
