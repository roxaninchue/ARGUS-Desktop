// v0.17.1 messaging-style thread (port of Blaze-agent v0.24.0 ui/Bubbles.kt).
// Consecutive messages from one side form a group (a pause of 10 minutes or anything else in
// the thread, such as an agent card, starts a new one). Each message gets g-single / g-first /
// g-mid / g-last, which picks its corners in chat.css; the last one carries the group's meta
// line: one quiet mono timestamp, then Copy · Quote · Retry. Pure helpers (positions, time)
// are unit-tested in ci/design.test.js. Loaded before app.js; uses its helpers at call time.
const Bubbles = (() => {
  const GAP_MS = 10 * 60000;

  // Group positions for sides (strings, null = not a message) and times (0 = unknown, never splits).
  function positions(sides, ats, gap = GAP_MS) {
    const n = sides.length;
    const joins = i => {
      if (i <= 0 || i >= n || !sides[i] || sides[i] !== sides[i - 1]) return false;
      const a = ats[i - 1] || 0, b = ats[i] || 0;
      return a <= 0 || b <= 0 || b - a < gap;
    };
    return sides.map((s, i) => {
      if (!s) return "";
      const p = joins(i), nx = joins(i + 1);
      return !p && !nx ? "single" : !p ? "first" : nx ? "mid" : "last";
    });
  }

  // "14:02" today, "Yesterday 14:02", "Mon 14:02" this week, else "12 Oct 14:02". "" when unknown.
  function time(at, now = Date.now()) {
    if (!at || at <= 0) return "";
    const d = new Date(at), n = new Date(now);
    const hm = String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0");
    const day = x => Math.floor(new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime() / 864e5);
    const days = day(n) - day(d);
    if (days <= 0) return hm;
    if (days === 1) return "Yesterday " + hm;
    if (days < 7) return ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][d.getDay()] + " " + hm;
    return d.getDate() + " " + ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][d.getMonth()] + " " + hm;
  }

  const sideOf = el => !el.classList || !el.classList.contains("msg") ? null : el.classList.contains("user") ? "me" : el.classList.contains("argus") ? "argus" : null;
  const textOf = el => {
    if (el.__turn) return MD.splitFollowups(el.__turn.text || "", true).text;
    const ut = el.querySelector(".bubble .utext");
    if (ut) return ut.innerText || ut.textContent || "";
    return (el.querySelector(".bubble") || el).innerText || (el.querySelector(".bubble") || el).textContent || "";
  };

  function cleanQuote(raw) {
    let s = String(raw || "");
    s = s.replace(/```[\w-]*\n?/g, " ").replace(/```/g, " ");
    s = s.replace(/!\[([^\]]*)\]\([^)]*\)/g, "$1");
    s = s.replace(/\[([^\]]+)\]\([^)]*\)/g, "$1");
    s = s.replace(/`([^`]+)`/g, "$1");
    s = s.replace(/\*\*([^*]+)\*\*/g, "$1").replace(/__([^_]+)__/g, "$1");
    s = s.replace(/(^|[^\w])\*([^*\n]+)\*(?=[^\w]|$)/g, "$1$2");
    s = s.replace(/(^|[^\w])_([^_\n]+)_(?=[^\w]|$)/g, "$1$2");
    s = s.replace(/~~([^~]+)~~/g, "$1");
    s = s.replace(/^\s{0,3}#{1,6}\s+/gm, "");
    s = s.replace(/^\s*>\s?/gm, "");
    s = s.replace(/^\s*[-*•]\s+/gm, "");
    return s.replace(/\s+/g, " ").trim();
  }

  function trimQuote(s, max = 240) {
    if (s.length <= max) return s;
    const cut = s.slice(0, max - 1);
    const sp = cut.lastIndexOf(" ");
    return (sp > max * 0.65 ? cut.slice(0, sp) : cut).trimEnd() + "…";
  }

  function parseQuote(content) {
    const s = String(content || "");
    const m = /^((?:>[ \t]?[^\n]*(?:\n|$))+)/.exec(s);
    if (!m) return null;
    const q = cleanQuote(m[1].replace(/^>[ \t]?/gm, ""));
    if (!q) return null;
    const body = s.slice(m[0].length).replace(/^\n+/, "");
    return { quote: q, body };
  }

  let activeQuote = null;
  function quoteEl() {
    const ib = document.querySelector("#composer .inbox");
    if (!ib) return null;
    let q = ib.querySelector("#quote");
    if (!q) {
      q = document.createElement("div");
      q.id = "quote"; q.className = "quoterow";
      const att = ib.querySelector("#attach") || ib.querySelector(".irow");
      if (att) ib.insertBefore(q, att); else ib.prepend(q);
    }
    return q;
  }

  function drawQuote() {
    const q = quoteEl();
    if (!q) return;
    const ib = q.closest(".inbox");
    if (!activeQuote || !activeQuote.text) {
      q.classList.remove("show");
      q.innerHTML = "";
      if (ib) ib.classList.remove("has-quote");
      return;
    }
    const who = activeQuote.who || (window.BrandName ? BrandName.NAME : "Argus");
    q.innerHTML = `<span class="qbar" aria-hidden="true"></span>`
      + `<button type="button" class="qbody" title="Jump to quoted message">`
      + `<span class="qmeta">${actSvg("quote")}<span class="qwho">Replying to ${who}</span></span>`
      + `<span class="qtext"></span>`
      + `</button>`
      + `<button type="button" class="qx" title="Remove quote (Esc)" aria-label="Remove quote">${actSvg("x")}</button>`;
    q.querySelector(".qtext").textContent = activeQuote.text;
    q.querySelector(".qbody").onclick = () => {
      const target = activeQuote && activeQuote.el;
      if (!target || !target.isConnected) return;
      target.scrollIntoView({ behavior: "smooth", block: "center" });
      target.classList.remove("msg-flash");
      void target.offsetWidth;
      target.classList.add("msg-flash");
      clearTimeout(target._flT);
      target._flT = setTimeout(() => target.classList.remove("msg-flash"), 1250);
    };
    q.querySelector(".qx").onclick = () => {
      clearQuote();
      const i = document.querySelector("#input");
      if (i) i.focus();
    };
    q.classList.add("show");
    if (ib) ib.classList.add("has-quote");
  }

  function quote(text, sourceEl) {
    const cleaned = trimQuote(cleanQuote(text));
    if (!cleaned) return;
    const who = sourceEl && sideOf(sourceEl) === "me" ? "you" : (window.BrandName ? BrandName.NAME : "Argus");
    activeQuote = { text: cleaned, who, el: sourceEl || null };
    drawQuote();
    const i = document.querySelector("#input");
    if (i) {
      i.focus();
      i.setSelectionRange(i.value.length, i.value.length);
      i.dispatchEvent(new Event("input"));
    }
  }

  function clearQuote() { activeQuote = null; drawQuote(); }
  function getQuote() { return activeQuote ? { ...activeQuote } : null; }
  function hasQuote() { return !!(activeQuote && activeQuote.text); }
  function takeQuote() { const q = getQuote(); clearQuote(); return q; }

  const actSvg = name => (window.Lucide && Lucide.svg ? Lucide.svg(name, "i sm") : "");
  const ACT_ICON = { copy: "copy", quote: "quote", retry: "rotate-ccw" };

  function gmActs(side, isLastArgus) {
    const acts = [["copy", "Copy"]];
    if (side === "argus") { acts.push(["quote", "Quote"]); if (isLastArgus) acts.push(["retry", "Retry"]); }
    return acts;
  }
  // 0.39.0: the key alone, so an unchanged meta line is never rebuilt (building one parses three SVG icons).
  const gmKey = (el, side, isLastArgus) => time(+el.dataset.at || 0) + "|" + gmActs(side, isLastArgus).map(a => a[0]).join(",");
  function gmFor(el, side, isLastArgus) {
    const gm = document.createElement("span"); gm.className = "gm";
    const t = time(+el.dataset.at || 0);
    const parts = [];
    if (t) parts.push(`<span class="gt">${t}</span>`);
    const acts = gmActs(side, isLastArgus);
    acts.forEach(([k, l]) => parts.push(`<button type="button" class="ga" data-a="${k}" title="${l}" aria-label="${l}">${actSvg(ACT_ICON[k])}</button>`));
    gm.innerHTML = parts.join("");
    gm.dataset.key = t + "|" + acts.map(a => a[0]).join(",");
    return gm;
  }

  // Walk the thread and set group classes and the closing meta line. Idempotent.
  // perf (Dec 2026): each row remembers the grouping it was last given (__gs). A row whose grouping, newest flag and
  // live state are unchanged, and whose own subtree didn't change (dirty), is skipped. A day-long thread used to
  // re-run class edits, :scope queries and the meta line check on every row, several times a second while streaming.
  function regroup(col, dirty) {
    if (!col) return;
    const kids = [...col.children];
    const sides = kids.map(sideOf);
    const pos = positions(sides, kids.map(k => +((k.dataset && k.dataset.at) || 0)));
    let lastArgus = null; for (let i = kids.length - 1; i >= 0; i--) if (sides[i] === "argus") { lastArgus = kids[i]; break; }
    const today = new Date().toDateString();
    kids.forEach((el, i) => {
      if (!sides[i]) return;
      const gs = pos[i] + "|" + (el === lastArgus) + "|" + !!(el.__turn && !el.__turn.finished) + "|" + today;
      if (el.__gs === gs && !(dirty && dirty.has(el)) && dirty !== null) return;
      el.__gs = gs;
      const want = "g-" + pos[i];
      ["g-single", "g-first", "g-mid", "g-last"].forEach(c => { if (c !== want && el.classList.contains(c)) el.classList.remove(c); });
      if (!el.classList.contains(want)) el.classList.add(want);
      const newest = el === lastArgus;
      if (el.classList.contains("newest") !== newest) el.classList.toggle("newest", newest);
      // 0.33.1: an answer still on its way (an approval waiting, a step running) gets no Copy · Quote · Retry yet: Retry
      // there would start the turn over mid-way, and the actions sat under an unanswered approval card.
      const live = sides[i] === "argus" && el.__turn && !el.__turn.finished;
      const ends = !live && (pos[i] === "single" || pos[i] === "last");
      const metas = [...el.children].filter(c => c.classList.contains("meta"));
      let gm = el.querySelector(":scope > .meta > .gm");
      if (!ends) {
        if (gm) gm.remove();
        metas.filter(m => m.classList.contains("gmeta") && !m.children.length).forEach(m => m.remove());
        return;
      }
      const key = gmKey(el, sides[i], newest);
      // Prefer the last real meta (route, Stopped); otherwise our own line at the end.
      let target = metas.filter(m => !m.classList.contains("gmeta")).pop();
      if (!target) {
        target = metas.find(m => m.classList.contains("gmeta"));
        if (!target) { target = document.createElement("div"); target.className = "meta gmeta"; el.append(target); }
        else if (el.lastElementChild !== target && !el.lastElementChild.classList.contains("fups")) el.append(target);
      }
      if (!gm || gm.dataset.key !== key || gm.parentElement !== target) { if (gm) gm.remove(); target.prepend(gmFor(el, sides[i], newest)); }
      metas.filter(m => m !== target && m.classList.contains("gmeta")).forEach(m => m.remove());
      const fu = el.querySelector(":scope > .fups"); if (fu && fu !== el.lastElementChild) el.append(fu);
    });
  }

  let mo = null, watched = null, regroupQueued = 0, regroupLater = 0;
  const dirtyRows = new Set();
  const rowOf = n => { while (n && n.parentElement !== watched) n = n.parentElement; return n; };
  function regroupNow() {
    regroupQueued = 0;
    if (!watched) return;
    const dirty = new Set(dirtyRows); dirtyRows.clear();
    mo.disconnect(); try { regroup(watched, dirty); } finally { mo.observe(watched, { childList: true, subtree: true }); }
  }
  function watch(col) {
    if (typeof MutationObserver !== "function" || !col) return;
    // 0.39.0: it used to walk the whole thread and rebuild every meta line on each streamed frame (2 s of a 9 s reply
    // in a long chat). Now a change to the rows or a row's own children (its .meta lines) regroups once per frame, and
    // changes deeper down (the streaming answer re-rendered every frame) at most every 300 ms, so a finished answer
    // still gets its Copy · Quote · Retry line.
    if (!mo) mo = new MutationObserver(ms => {
      if (!watched) return;
      ms.forEach(m => { if (m.target !== watched) { const r = rowOf(m.target); if (r) dirtyRows.add(r); } });
      if (regroupQueued) return;
      if (ms.some(m => m.target === watched || m.target.parentElement === watched)) { clearTimeout(regroupLater); regroupLater = 0; regroupQueued = requestAnimationFrame(regroupNow); }
      else if (!regroupLater) regroupLater = setTimeout(() => { regroupLater = 0; if (!regroupQueued) regroupQueued = requestAnimationFrame(regroupNow); }, 300);
    });
    if (watched === col) return;
    mo.disconnect(); watched = col; dirtyRows.clear(); regroup(col, null);
    mo.observe(col, { childList: true, subtree: true });
  }

  // Follow-up pills under an answer (only the newest shows them, and never while busy).
  function followups(turn, list) {
    if (!turn || !turn.el) return;
    let box = turn.el.querySelector(":scope > .fups");
    if (!list || !list.length) { if (box) box.remove(); return; }
    if (!box) { box = document.createElement("div"); box.className = "fups"; turn.el.append(box); }
    const key = list.join("|");
    if (box.dataset.key === key) return;
    box.dataset.key = key; box.innerHTML = "";
    list.forEach(t => {
      const b = document.createElement("button"); b.className = "fup"; b.textContent = t;
      b.onclick = () => { const i = document.querySelector("#input"); if (!i) return; i.value = t; if (typeof submit === "function") submit(); };
      box.append(b);
    });
  }

  // The round jump-to-newest button.
  function attach(p) {
    const log = p.querySelector("#log"); if (!log || p.querySelector(".jump")) return;
    const j = document.createElement("button"); j.className = "jump"; j.title = "Jump to the newest message"; j.setAttribute("aria-label", "Jump to the newest message");
    j.innerHTML = Lucide.svg("arrow-down");
    j.onclick = () => { log.scrollTo ? log.scrollTo({ top: log.scrollHeight, behavior: "smooth" }) : (log.scrollTop = log.scrollHeight); };
    p.append(j);
    // perf (Dec 2026): one check per frame, not per scroll event, and #log.scrolling while the wheel or the bar moves it
    // (perf.css lifts the bottom fade mask then, so WebKit moves the thread instead of repainting it every frame).
    let uq = 0, idle = 0;
    const upd = () => { uq = 0; j.classList.toggle("on", log.scrollHeight - log.scrollTop - log.clientHeight > 320); };
    log.addEventListener("scroll", () => {
      if (!uq) uq = requestAnimationFrame(upd);
      if (!log.classList.contains("scrolling")) log.classList.add("scrolling");
      // 0.33.1: the fade comes back 900 ms after the last scroll, not 180 ms. A slow wheel sends a notch every few
      // hundred ms, so at 180 ms the mask went on and off with every notch, and each switch made WebKitGTK rebuild the
      // log's layer: the text jittered while scrolling slowly. Now a slow scroll is one switch at each end.
      clearTimeout(idle); idle = setTimeout(() => log.classList.remove("scrolling"), 900);
    }, { passive: true });
    const col = log.querySelector(".col"); watch(col);
  }

  // Keep any text selection inside a message intact when clicking its Quote icon.
  document.addEventListener("mousedown", e => {
    const a = e.target.closest && e.target.closest('.gm .ga[data-a="quote"]');
    if (a) e.preventDefault();
  });

  // Thread actions and the picture deck, by delegation.
  document.addEventListener("click", e => {
    const a = e.target.closest && e.target.closest(".gm .ga");
    if (a) {
      const el = a.closest(".msg"), k = a.dataset.a;
      if (k === "copy") {
        try { navigator.clipboard.writeText(textOf(el)); } catch (x) {}
        a.classList.add("copied"); a.title = "Copied"; a.innerHTML = actSvg("check");
        clearTimeout(a._cpT);
        a._cpT = setTimeout(() => { a.classList.remove("copied"); a.title = "Copy"; a.innerHTML = actSvg("copy"); }, 1200);
      }
      if (k === "quote") {
        let picked = "";
        try {
          const sel = window.getSelection && window.getSelection();
          if (sel && !sel.isCollapsed && el.contains(sel.anchorNode)) picked = sel.toString().trim();
        } catch (x) {}
        quote(picked || textOf(el), el);
      }
      if (k === "retry" && typeof retry === "function") retry();
      return;
    }
    const held = e.target.closest && e.target.closest("img.rext[data-src]");
    if (held && window.MD && MD.loadHeld) { e.preventDefault(); MD.loadHeld(held.closest(".msg") || held.closest(".md") || held.parentNode); return; }
    // Dec 2026: a loaded picture in a reply opens full size (zoom, pan, rotate) in the viewer. A picture inside a
    // link keeps the link, and Ctrl/Cmd-click is left alone.
    const pic = e.target.closest && e.target.closest(".md img:not(.rext)");
    if (pic && !pic.closest("a") && !e.ctrlKey && !e.metaKey && window.ArgusViewer && ArgusViewer.openImage && pic.complete && pic.naturalWidth) {
      e.preventDefault(); ArgusViewer.openImage(pic.currentSrc || pic.src, pic.alt || ""); return;
    }
    const nav = e.target.closest && e.target.closest(".deck .dnav");
    if (nav) deckMove(nav.closest(".deck"), nav.classList.contains("next") ? 1 : -1);
    const src = e.target.closest && e.target.closest(".code.diagram .dsrc");
    if (src) {
      const c = src.closest(".code");
      const showSrc = c.classList.toggle("src");
      src.title = showSrc ? "Show diagram" : "Show source";
      src.setAttribute("aria-label", src.title);
      src.innerHTML = actSvg(showSrc ? "image" : "code");
    }
  });

  function deckMove(deck, step) {
    const cards = [...deck.querySelectorAll(".dcard")], n = cards.length;
    const i = ((+deck.dataset.i || 0) + step + n) % n;
    deck.dataset.i = i;
    cards.forEach((c, k) => { c.classList.remove("flip"); c.dataset.o = Math.min((k - i + n) % n, 3); });
    const cnt = deck.querySelector(".dcount"); if (cnt) cnt.textContent = (i + 1) + " / " + n;
  }

  return { positions, time, regroup, watch, attach, followups, deckMove, quote, clearQuote, getQuote, hasQuote, takeQuote, parseQuote, cleanQuote, GAP_MS };
})();
window.Bubbles = Bubbles;
