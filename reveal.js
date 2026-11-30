// Injected into every design preview and Designs thumbnail by Argus (0.26.2).
//
// Pages often hide content until it scrolls into view ("reveal on scroll": opacity 0 until an
// IntersectionObserver adds a class). Inside Design the page sits in a scaled, cross-origin
// frame, and in WebKit the observer may never fire there, so the preview and the thumbnail
// stayed a white rectangle while the page looked fine in a browser (bake sale test, 2026-11-30).
//
// This shows what is still hidden a moment after load (the page's own animation gets its
// chance first), then tells Design what actually drew: how many visible elements and words,
// so Argus can say "it's on screen" only when it is.
(function () {
  function argusPage() { return location.pathname.replace(/^\/__d\/[^/]+/, "") || "/"; } // 0.26.3: a design is served under /__d/<id>
  if (window.__argusReveal) return;
  window.__argusReveal = true;
  const hint = /(^|[-_\s])(reveal|fade|animate|anim|appear|aos|observe|scroll|inview|in-view|hidden-until|js-)/i;
  const post = m => { try { if (parent !== window) parent.postMessage(m, "*"); } catch (e) {} };

  function shown(el) {
    const cs = getComputedStyle(el);
    return cs.display !== "none" && cs.visibility !== "hidden" && parseFloat(cs.opacity || "1") > 0.05;
  }

  // An element hidden by a reveal effect: transparent, laid out, and either named like one or
  // waiting on a transition.
  function stuck(el) {
    if (el.closest("[data-argus-ui]") || el.hasAttribute("hidden") || el.getAttribute("aria-hidden") === "true") return false;
    const cs = getComputedStyle(el);
    if (cs.display === "none" || parseFloat(cs.opacity || "1") > 0.05) return false;
    const r = el.getBoundingClientRect();
    if (r.width < 2 || r.height < 2) return false;
    const cls = typeof el.className === "string" ? el.className : "";
    const attrs = [...el.attributes].map(a => a.name).join(" ");
    return hint.test(cls) || /data-(aos|reveal|animate|scroll)/i.test(attrs) ||
      // Unnamed reveals: a transition waiting in normal flow (menus and popovers are positioned, so they stay hidden).
      (cs.transitionDuration && cs.transitionDuration !== "0s" && (cs.position === "static" || cs.position === "relative") && cs.transform !== "none");
  }

  function unstick() {
    let n = 0;
    document.querySelectorAll("body *").forEach(el => {
      if (!stuck(el)) return;
      ["in", "visible", "is-visible", "revealed", "show", "aos-animate"].forEach(c => el.classList.add(c));
      if (getComputedStyle(el).opacity < 0.05) {
        el.style.setProperty("opacity", "1", "important");
        el.style.setProperty("transform", "none", "important");
        el.style.setProperty("visibility", "visible", "important");
      }
      n++;
    });
    return n;
  }

  function report(revealed) {
    let visible = 0, words = 0;
    const walker = document.createTreeWalker(document.body || document.documentElement, NodeFilter.SHOW_TEXT);
    const seen = new Set();
    while (walker.nextNode()) {
      const t = walker.currentNode, el = t.parentElement;
      if (!el || !t.nodeValue.trim() || el.closest("script,style,noscript,[data-argus-ui]")) continue;
      let ok = true;
      for (let x = el; x && x !== document.documentElement; x = x.parentElement) { if (!shown(x)) { ok = false; break; } }
      if (!ok) continue;
      const r = el.getBoundingClientRect();
      if (r.width < 1 || r.height < 1) continue;
      words += t.nodeValue.trim().split(/\s+/).length;
      if (!seen.has(el)) { seen.add(el); visible++; }
    }
    const imgs = [...document.images].filter(i => i.complete && i.naturalWidth > 0 && shown(i)).length;
    post({ argus: "rendered", page: argusPage(), visible, words, images: imgs, revealed, title: document.title || "" });
  }

  function run() {
    setTimeout(() => {
      const n = unstick();
      // A second pass for pages that add their reveal classes late.
      setTimeout(() => { const m = unstick(); report(n + m); }, 600);
    }, 700);
  }
  if (document.readyState === "complete") run(); else addEventListener("load", run, { once: true });
})();
