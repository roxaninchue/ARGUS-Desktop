// v0.19 topic-aware chat: a subtle "Topic · Pizza" chip above the composer. Argus sends
// the model only the active topic; the chip shows which one and lists the others.
// Picking one starts the message with "Back to the <topic>: " so Argus switches back.
// Self-mounting (no app.js edits): it finds #composer, follows the "topic" event, and
// refreshes when a chat loads or a turn ends.
(() => {
  const api = () => (window.go && window.go.main && window.go.main.App) || {};
  const esc = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  let view = { current: "", id: 0, topics: [] };
  let open = false;

  function row() {
    const inbox = document.querySelector("#composer .inbox");
    if (!inbox) return null;
    let r = inbox.querySelector(".topicrow");
    if (!r) {
      r = document.createElement("div");
      r.className = "topicrow";
      r.innerHTML = `<div class="topicpop" role="menu" hidden></div><button class="topicchip" type="button" aria-haspopup="true" title="${BrandName.NAME} answers with this topic's context only"><span class="tk">Topic</span><span class="tt"></span><span class="tn"></span></button>`;
      const before = inbox.querySelector(".mp-toprow") || inbox.querySelector("#quote") || inbox.querySelector("#attach") || inbox.querySelector(".irow");
      inbox.insertBefore(r, before || inbox.firstChild);
      r.querySelector(".topicchip").onclick = e => { e.stopPropagation(); toggle(!open); };
    }
    return r;
  }

  function toggle(on) {
    const r = row(); if (!r) return;
    open = on && view.topics.length > 1;
    const pop = r.querySelector(".topicpop");
    pop.hidden = !open;
    r.querySelector(".topicchip").classList.toggle("on", open);
    if (!open) return;
    pop.innerHTML = `<div class="th">Topics in this chat</div>` + view.topics.map(t =>
      `<button class="topt${t.active ? " cur" : ""}" type="button" data-t="${esc(t.title)}"><span class="d"></span><span class="n">${esc(t.title)}</span><span class="c">${t.turns}</span></button>`).join("");
    pop.querySelectorAll(".topt").forEach(b => b.onclick = e => {
      e.stopPropagation();
      toggle(false);
      if (b.classList.contains("cur")) return;
      const input = document.getElementById("input");
      if (!input) return;
      input.value = `Back to the ${b.dataset.t}: ` + input.value.replace(/^Back to the [^:]*:\s*/, "");
      input.focus();
      input.dispatchEvent(new Event("input"));
    });
  }

  function draw() {
    const r = row(); if (!r) return;
    const show = !!view.current;
    r.classList.toggle("show", show);
    const inbox = r.closest(".inbox");
    if (inbox) inbox.classList.toggle("has-topic", show);
    r.querySelector(".tt").textContent = view.current || "";
    const others = Math.max(0, (view.topics || []).length - 1);
    r.querySelector(".tn").textContent = others ? `+${others}` : "";
    if (!show) toggle(false);
  }

  function take(v) { view = v || view; if (!view.topics) view.topics = []; draw(); }

  async function refresh() {
    try { if (api().ChatTopics) take(await api().ChatTopics()); else draw(); } catch (_) { draw(); /* older backend */ }
  }
  window.ArgusTopics = { refresh, set: take };

  function hook() {
    const rt = window.runtime;
    if (rt && rt.EventsOn) {
      rt.EventsOn("topic", take);
      rt.EventsOn("done", () => setTimeout(refresh, 50));
    }
    // A chat loads: show its topics (wraps the global loadConv; app.js is untouched).
    if (typeof window.loadConv === "function" && !window.loadConv.__topics) {
      const orig = window.loadConv;
      window.loadConv = function (...a) { const r = orig.apply(this, a); setTimeout(refresh, 0); return r; };
      window.loadConv.__topics = true;
    }
    document.addEventListener("click", () => open && toggle(false));
    document.addEventListener("keydown", e => { if (e.key === "Escape" && open) toggle(false); });
    // The chat pane moves between Work and Design (and may be rebuilt): keep the topic strip in it.
    // Observe #view direct children only (not document.body subtree) so streaming tokens never fire it.
    let topRaf = 0;
    const viewRoot = document.getElementById("view") || document.body;
    new MutationObserver(() => {
      if (topRaf) return;
      topRaf = requestAnimationFrame(() => {
        topRaf = 0;
        const w = document.querySelector("#composer .inbox");
        if (w && !w.querySelector(".topicrow")) draw();
      });
    }).observe(viewRoot, { childList: true });
    refresh();
  }
  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", hook); else hook();
})();
