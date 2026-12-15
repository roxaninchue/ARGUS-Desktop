// Learn app (v0.34): flashcards as a full app. Four tabs (Today, Decks, Browse, Stats) with animated,
// direction-aware transitions; a deck page; a focused study session with a 3D flip card; a card editor;
// and Argus built in where it saves a step: write the answer, explain a card you missed, a memory hook,
// a hint, a clearer card, a deck from pasted notes, a quiz in chat, a study plan.
// Backend: student_app.go (Flash*) and learn_assist.go (LearnAssist, LearnGenerate). show("learn", deck) studies deck.
(() => {
  const L = (n, c = "i") => (window.Lucide ? Lucide.svg(n, c) : "");
  const A = () => API();
  const has = fn => !!(A() && A()[fn]);
  const NAME = () => (window.BrandName ? BrandName.NAME : "Argus");
  const FLAME = `<svg class="i lx-flame" viewBox="0 0 24 24" aria-hidden="true"><path d="M12 2c1 3.5-1.5 5-1.5 8 0 1.4 1 2.5 2.3 2.5 1.6 0 2.4-1.3 2.2-3 2.3 1.6 4 4.3 4 7.2A7 7 0 0 1 12 23a7 7 0 0 1-7-6.3C4.6 12 9 9.5 12 2Z" fill="currentColor"/></svg>`;
  const TABS = [
    { id: "today", name: "Today", icon: "sun", key: "1" },
    { id: "decks", name: "Decks", icon: "layers", key: "2" },
    { id: "browse", name: "Browse", icon: "search", key: "3" },
    { id: "stats", name: "Stats", icon: "chart-column", key: "4" },
  ];
  const GRADES = [
    { n: "Again", k: "again", dir: "l" }, { n: "Hard", k: "hard", dir: "d" },
    { n: "Good", k: "good", dir: "r" }, { n: "Easy", k: "easy", dir: "u" },
  ];
  const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
  const wait = ms => new Promise(r => setTimeout(r, reduced() ? 0 : ms));
  const hue = s => { let x = 0; for (const c of String(s)) x = (x * 31 + c.charCodeAt(0)) >>> 0; return [38, 200, 160, 280, 340, 18, 120, 230][x % 8]; };
  const ivl = d => d == null ? "" : d <= 0 ? "10m" : d < 30 ? d + "d" : d < 365 ? Math.round(d / 30) + "mo" : (d / 365).toFixed(1).replace(/\.0$/, "") + "y";
  const dueIn = c => {
    if (!c.due) return { t: "New", k: "new" };
    if (!c.reps && !c.lapses && !c.interval) return { t: "New", k: "new" };
    const ms = new Date(c.due) - Date.now();
    if (ms <= 0) return { t: "Due", k: "due" };
    const d = Math.ceil(ms / 864e5);
    return d <= 1 && ms < 864e5 ? { t: ms < 36e5 ? Math.max(1, Math.round(ms / 6e4)) + "m" : Math.round(ms / 36e5) + "h", k: "soon" } : { t: "in " + ivl(d), k: "later" };
  };
  const goal = () => Math.max(5, +(localStorage.getItem("lx.goal") || 20));
  const typing = e => /INPUT|TEXTAREA|SELECT/.test((e.target || {}).tagName || "") || (e.target && e.target.isContentEditable);
  const ring = (pct, size, stroke, cls = "") => {
    const r = (size - stroke) / 2, c = 2 * Math.PI * r, off = c * (1 - Math.max(0, Math.min(1, pct || 0)));
    return `<svg class="lx-ring ${cls}" viewBox="0 0 ${size} ${size}" width="${size}" height="${size}" aria-hidden="true">
      <circle cx="${size / 2}" cy="${size / 2}" r="${r}" fill="none" stroke-width="${stroke}" class="trk"/>
      <circle cx="${size / 2}" cy="${size / 2}" r="${r}" fill="none" stroke-width="${stroke}" class="val" stroke-linecap="round"
        stroke-dasharray="${c.toFixed(2)}" stroke-dashoffset="${off.toFixed(2)}" transform="rotate(-90 ${size / 2} ${size / 2})"/></svg>`;
  };

  // Hand a request to Argus in the main chat (things that need tools, files or a conversation).
  // In Desktop mode Learn is a window over the Argus (Chat) window, so show("work") alone left the chat behind it:
  // nothing seemed to happen and every extra click sent the request again (Finn, 15 Dec 2026). Now the chat comes to
  // the front in a fresh conversation, and the same request can't be sent twice within a few seconds.
  let lastAsk = { text: "", at: 0 };
  function toChat() {
    try { show("work"); } catch (e) {}
    const W = window.ArgusWM;
    if (W && document.documentElement.classList.contains("os-desktop")) { try { W.open("main"); W.focus("main"); } catch (e) {} }
  }
  async function askChat(text) {
    const now = Date.now();
    if (text === lastAsk.text && now - lastAsk.at < 8000) { toChat(); return; }
    lastAsk = { text, at: now };
    toast(`Asking ${NAME()} in chat…`);
    toChat();
    try { if (typeof busy === "undefined" || !busy) { if (typeof newChat === "function") await newChat(); } } catch (e) {}
    setTimeout(() => { try { sendText(text); } catch (e) { const i = $("#input"); if (i) { i.value = text; i.focus(); } } }, 120);
  }
  async function draftChat(text) {
    toChat();
    try { if (typeof busy === "undefined" || !busy) { if (typeof newChat === "function") await newChat(); } } catch (e) {}
    setTimeout(() => { const i = $("#input"); if (i) { i.value = text; i.dispatchEvent(new Event("input")); i.focus(); } }, 120);
  }

  // ---------------------------------------------------------------- the app shell
  let APP = null; // { root, body, tab, decks, stats, deckPage, keys }

  async function learnView(el, deck) {
    if (APP && APP.keys) document.removeEventListener("keydown", APP.keys);
    el.innerHTML = "";
    const root = h("div", "lx-app"); root.tabIndex = -1;
    root.innerHTML = `
      <div class="lx-aurora"><i></i><i></i><i></i></div>
      <header class="lx-head">
        <div class="lx-brand">
          <span class="lx-logo">${L("graduation-cap")}</span>
          <div><div class="lx-title">Learn</div><div class="lx-sub">Spaced repetition, with ${esc(NAME())}</div></div>
        </div>
        <nav class="lx-tabs" role="tablist">${TABS.map(t => `<button role="tab" data-tab="${t.id}" title="${t.name} (${t.key})">${L(t.icon)}<span>${t.name}</span></button>`).join("")}<span class="lx-ind"></span></nav>
        <div class="lx-hacts">
          <span class="lx-streak" title="Study streak">${FLAME}<b>0</b></span>
          <button class="btn line sm lx-new" title="New card (N)">${L("plus")}<span>New card</span></button>
          <button class="btn accent sm lx-ai" title="Make cards with ${esc(NAME())}">${L("sparkles")}<span>Make with ${esc(NAME())}</span></button>
        </div>
      </header>
      <main class="lx-body"></main>`;
    el.append(root);
    APP = { root, body: $(".lx-body", root), tab: null, decks: [], stats: null, deckPage: null };
    $$(".lx-tabs button", root).forEach(b => b.onclick = () => go(b.dataset.tab));
    $(".lx-new", root).onclick = () => editor();
    $(".lx-ai", root).onclick = () => generator();
    APP.keys = e => {
      if (!root.isConnected) { document.removeEventListener("keydown", APP.keys); return; }
      if (root.querySelector(".lx-session, .lx-sheet") || typing(e) || e.metaKey || e.ctrlKey || e.altKey) return;
      const t = TABS.find(t => t.key === e.key);
      if (t) { e.preventDefault(); go(t.id); }
      else if (e.key === "n" || e.key === "N") { e.preventDefault(); editor(); }
      else if (e.key === "/") { e.preventDefault(); go("browse").then(() => { const s = $(".lx-search input", root); if (s) s.focus(); }); }
      else if (e.key === "Escape" && APP.deckPage) { e.preventDefault(); go("decks"); }
      else if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
        const i = TABS.findIndex(t => t.id === APP.tab); const j = i + (e.key === "ArrowRight" ? 1 : -1);
        if (i >= 0 && TABS[j]) { e.preventDefault(); go(TABS[j].id); }
      }
    };
    document.addEventListener("keydown", APP.keys);
    window.addEventListener("resize", moveInd);
    await refresh();
    await go("today", { instant: true });
    root.focus({ preventScroll: true });
    if (deck) session({ deck });
  }

  async function refresh() {
    APP.decks = (has("FlashDecks") ? await A().FlashDecks() : []) || [];
    APP.stats = has("FlashStats") ? await A().FlashStats().catch(() => null) : null;
    const s = $(".lx-streak", APP.root);
    if (s) { const n = (APP.stats && APP.stats.streak) || 0; $("b", s).textContent = n; s.classList.toggle("on", n > 0); s.title = n ? `${n}-day streak` : "Study today to start a streak"; }
  }

  function moveInd() {
    if (!APP || !APP.root.isConnected) return;
    const nav = $(".lx-tabs", APP.root), on = $(".lx-tabs button.on", APP.root), ind = $(".lx-ind", APP.root);
    if (!on) { ind.style.opacity = 0; return; }
    const a = nav.getBoundingClientRect(), b = on.getBoundingClientRect();
    ind.style.opacity = 1; ind.style.width = b.width + "px"; ind.style.transform = `translateX(${b.left - a.left}px)`;
  }

  // Go to a tab (or a deck page, sub = deck name) with a slide in the direction of travel.
  async function go(tab, o = {}) {
    const from = TABS.findIndex(t => t.id === (APP.deckPage ? "decks" : APP.tab));
    const to = TABS.findIndex(t => t.id === tab);
    const deeper = !!o.deck, back = !o.deck && APP.deckPage && tab === "decks";
    const dir = deeper ? "in" : back ? "out" : to > from ? "r" : to < from ? "l" : "f";
    APP.tab = tab; APP.deckPage = o.deck || null;
    $$(".lx-tabs button", APP.root).forEach(b => { const on = b.dataset.tab === tab; b.classList.toggle("on", on); b.setAttribute("aria-selected", on); });
    moveInd();
    const view = h("section", "lx-view");
    if (!o.instant && !reduced()) view.classList.add("enter-" + dir);
    const old = $$(".lx-view", APP.body);
    old.forEach(v => { if (o.instant || reduced()) v.remove(); else { v.classList.add("leave-" + dir); setTimeout(() => v.remove(), 320); } });
    APP.body.append(view);
    if (!o.keepData) await refresh();
    if (o.deck) await deckView(view, o.deck);
    else await ({ today: todayView, decks: decksView, browse: browseView, stats: statsView })[tab](view, o);
    APP.body.scrollTop = 0;
  }

  // ---------------------------------------------------------------- Today
  async function todayView(v) {
    const st = APP.stats || {}, decks = APP.decks;
    const due = decks.reduce((a, d) => a + (d.due || 0), 0);
    const g = goal(), done = st.today || 0;
    const hour = new Date().getHours(), hi = hour < 12 ? "Good morning" : hour < 18 ? "Good afternoon" : "Good evening";
    v.innerHTML = `
      <div class="lx-hero ${due ? "" : "clear"}">
        <div class="lx-hero-glow"></div>
        <div class="lx-hero-l">
          <div class="label">${hi}</div>
          <div class="lx-hero-num">${due}<span>${due === 1 ? "card due" : "cards due"}</span></div>
          <div class="lx-hero-sub">${due ? `About ${Math.max(1, Math.round(due * 0.4))} min across ${decks.filter(d => d.due).length} deck${decks.filter(d => d.due).length === 1 ? "" : "s"}. Cards you know come back less often.` : decks.length ? "All caught up. Practice a deck, or let " + esc(NAME()) + " make new cards." : "Make your first deck: paste notes and " + esc(NAME()) + " writes the cards."}</div>
          <div class="lx-hero-acts"></div>
        </div>
        <div class="lx-goal" title="Daily goal: click to change">
          ${ring(done / g, 132, 10, "goal")}
          <div class="lx-goal-in"><b>${done}</b><span>of ${g}</span><small>today</small></div>
        </div>
      </div>
      <div class="lx-grid2">
        <div class="lx-panel lx-continue"><div class="lx-ph"><span class="label">Continue</span></div><div class="lx-cont"></div></div>
        <div class="lx-panel lx-week"><div class="lx-ph"><span class="label">Next 7 days</span><span class="lx-muted small">${(st.forecast || []).reduce((a, b) => a + b, 0)} reviews</span></div><div class="lx-fc"></div></div>
      </div>
      <div class="lx-ph lx-sect"><span class="label">${L("sparkles", "i xs")} ${esc(NAME())} can help</span></div>
      <div class="lx-helps"></div>`;
    const acts = $(".lx-hero-acts", v);
    if (due) {
      const b = h("button", "btn accent lx-big", `${L("play")}<span>Study all due</span><span class="lx-kbd">↵</span>`); b.onclick = () => session({ deck: "" });
      acts.append(b);
      v._enter = b;
    } else if (decks.length) {
      const b = h("button", "btn accent lx-big", `${L("repeat")}<span>Practice ${esc(decks[0].name)}</span>`); b.onclick = () => session({ deck: decks[0].name, practice: true });
      acts.append(b);
    }
    const mk = h("button", "btn line lx-big", `${L("sparkles")}<span>Make cards with ${esc(NAME())}</span>`); mk.onclick = () => generator(); acts.append(mk);
    $(".lx-goal", v).onclick = () => {
      const n = prompt("Daily goal (cards a day)", String(g));
      if (n && +n > 0) { localStorage.setItem("lx.goal", String(Math.min(500, Math.round(+n)))); go("today", { keepData: true, instant: true }); }
    };
    // Continue: decks with cards due, else the most recent decks.
    const cont = $(".lx-cont", v);
    const list = (decks.filter(d => d.due).length ? decks.filter(d => d.due) : decks).slice(0, 4);
    list.forEach(d => {
      const r = h("button", "lx-crow", `<span class="lx-cdot" style="--h:${hue(d.name)}"></span><span class="t">${esc(d.name)}</span><span class="s">${d.cards} cards</span>${d.due ? `<span class="lx-pill due">${d.due} due</span>` : `<span class="lx-pill">Practice</span>`}${L("chevron-right", "i xs lx-chev")}`);
      r.onclick = () => d.due ? session({ deck: d.name }) : go("decks", { deck: d.name });
      cont.append(r);
    });
    if (!list.length) cont.append(h("div", "lx-muted lx-pad", "No decks yet."));
    // Forecast bars.
    const fc = st.forecast && st.forecast.length ? st.forecast : [due, 0, 0, 0, 0, 0, 0];
    const mx = Math.max(1, ...fc), days = ["Today", "Tmrw"];
    for (let i = 2; i < 7; i++) days.push(new Date(Date.now() + i * 864e5).toLocaleDateString(undefined, { weekday: "short" }));
    $(".lx-fc", v).innerHTML = fc.map((n, i) => `<div class="lx-fcb${i === 0 ? " now" : ""}" title="${n} on ${days[i]}"><b>${n || ""}</b><div><i style="height:${n ? Math.max(6, (n / mx) * 100) : 0}%;animation-delay:${i * 50}ms"></i></div><span>${days[i]}</span></div>`).join("");
    // Argus helpers.
    const weak = (st.weak || [])[0];
    const helps = [
      { icon: "notebook-pen", t: "Cards from notes", s: "Paste notes or a chapter; review the draft, keep what you want.", run: () => generator() },
      { icon: "paperclip", t: "Cards from a PDF or slides", s: `${NAME()} reads the file in chat and saves the deck here.`, run: () => draftChat("Use the tutor skill to make flashcards from the file I'm attaching. Deck: ") },
      { icon: "message-circle", t: "Quiz me in chat", s: "Questions one at a time; your answers update the schedule.", run: () => { if (!decks.some(d => d.due)) { toast(decks.length ? "Nothing is due right now. Nice work." : "Make a deck first, then I can quiz you."); return; } askChat(`Quiz me on my flashcards that are due${decks[0] ? ` (start with ${decks[0].name})` : ""}. Get them with flashcards_due (my real Learn cards, never files or test data). Ask one question at a time, wait for my answer, then grade it with flashcards_review.`); } },
      { icon: "calendar", t: "Plan my study week", s: "A day-by-day plan around what's due and your exams.", run: () => askChat("Use the study-planner skill to plan my study for the next 7 days. Check my real Learn decks and what's due with flashcards_due (never files or test data). Ask me for exam dates if you need them.") },
      weak ? { icon: "brain", t: "Fix a weak spot", s: `You've missed "${weak.front.slice(0, 60)}" ${weak.lapses}×.`, run: () => explainSheet(weak) } : null,
    ].filter(Boolean);
    const hb = $(".lx-helps", v);
    helps.forEach((x, i) => { const b = h("button", "lx-help", `<span class="lx-hi">${L(x.icon)}</span><span class="t">${esc(x.t)}</span><span class="s">${esc(x.s)}</span>`); b.style.animationDelay = (i * 50 + 120) + "ms"; b.onclick = x.run; hb.append(b); });
    // Enter starts studying.
    v.addEventListener("keydown", () => {});
    const onKey = e => { if (!v.isConnected) return document.removeEventListener("keydown", onKey); if (e.key === "Enter" && v._enter && !typing(e) && !APP.root.querySelector(".lx-session, .lx-sheet")) { e.preventDefault(); v._enter.click(); } };
    document.addEventListener("keydown", onKey);
  }

  // ---------------------------------------------------------------- Decks
  async function decksView(v) {
    const decks = APP.decks;
    v.innerHTML = `<div class="lx-vh"><div><h2>Decks</h2><div class="lx-muted">${decks.length} deck${decks.length === 1 ? "" : "s"} · ${decks.reduce((a, d) => a + d.cards, 0)} cards</div></div></div><div class="lx-decks"></div>`;
    const grid = $(".lx-decks", v);
    decks.forEach((d, i) => grid.append(deckTile(d, i)));
    const add = h("button", "lx-deck lx-adddeck", `<span class="lx-addi">${L("plus")}</span><b>New deck</b><span>Start with a card, paste a list, or let ${esc(NAME())} write it.</span>`);
    add.style.animationDelay = (decks.length * 50) + "ms";
    add.onclick = () => newDeckSheet();
    grid.append(add);
  }

  function deckTile(d, i) {
    const known = d.cards ? Math.max(0, d.cards - (d.due || 0) - (d.new || 0)) / d.cards : 0;
    const t = h("div", "lx-deck" + (d.due ? " has-due" : ""), `
      <div class="lx-deck-top"><span class="label">${pad(i + 1)}</span>${d.due ? `<span class="lx-due"><i></i>${d.due} due</span>` : `<span class="lx-ok">${L("check", "i xs")} Done</span>`}<button class="lx-dots" title="More">${L("ellipsis")}</button></div>
      <div class="lx-deck-name">${esc(d.name)}</div>
      <div class="lx-deck-foot">
        <div class="lx-deck-ring">${ring(known, 54, 5)}<span>${Math.round(known * 100)}<small>%</small></span></div>
        <div class="lx-deck-stats"><div><b>${d.cards}</b> cards</div><div><b>${d.new || 0}</b> new</div></div>
        <button class="lx-play" title="${d.due ? "Study" : "Practice"}">${L(d.due ? "play" : "repeat")}</button>
      </div><div class="lx-sheen"></div>`);
    t.tabIndex = 0;
    t.style.setProperty("--h", hue(d.name)); t.style.animationDelay = (i * 50) + "ms";
    t.onclick = e => { if (e.target.closest(".lx-dots, .lx-play")) return; go("decks", { deck: d.name }); };
    t.onkeydown = e => { if (e.key === "Enter") go("decks", { deck: d.name }); };
    $(".lx-play", t).onclick = () => session({ deck: d.name, practice: !d.due });
    $(".lx-dots", t).onclick = e => deckMenu(e.currentTarget, d);
    return t;
  }

  function deckMenu(anchor, d) {
    menu(anchor, [
      { icon: "play", t: d.due ? `Study ${d.due} due` : "Nothing due", off: !d.due, run: () => session({ deck: d.name }) },
      { icon: "repeat", t: "Practice (doesn't change the schedule)", run: () => session({ deck: d.name, practice: true }) },
      { icon: "star", t: "Practice starred", run: () => session({ deck: d.name, practice: true, starred: true }) },
      { icon: "plus", t: "Add a card", run: () => editor({ deck: d.name }) },
      { sep: true },
      { icon: "sparkles", t: `More cards with ${NAME()}`, run: () => generator(d.name) },
      { icon: "message-circle", t: "Quiz me in chat", run: () => askChat(`Quiz me on my ${d.name} flashcards. Get them with flashcards_due (my real Learn cards, never files or test data). One question at a time; wait for my answer, then grade it with flashcards_review.`) },
      { icon: "calendar", t: "Study plan for this deck", run: () => askChat(`Use the study-planner skill to plan how I learn my ${d.name} deck (${d.cards} cards, ${d.due} due); check it with flashcards_due, never files or test data. Ask for my exam date if you need it.`) },
      { sep: true },
      { icon: "pencil", t: "Rename", run: () => renameDeck(d) },
      { icon: "trash-2", t: "Delete deck", danger: true, run: () => deleteDeck(d) },
    ]);
  }

  async function renameDeck(d) {
    const n = prompt("Rename deck", d.name);
    if (!n || n.trim() === d.name) return;
    const err = await A().FlashRenameDeck(d.name, n.trim());
    if (err) return toast(err, "err");
    toast(`Renamed to ${n.trim()}`);
    go("decks", APP.deckPage ? { deck: n.trim() } : {});
  }
  async function deleteDeck(d) {
    if (!confirm(`Delete “${d.name}” and its ${d.cards} cards? This can't be undone.`)) return;
    const err = await A().FlashDeleteDeck(d.name);
    if (err) return toast(err, "err");
    toast(`Deleted ${d.name}`);
    go("decks");
  }

  function newDeckSheet() {
    const body = h("div", "lx-form", `
      <label class="lx-field"><span>Deck name</span><input class="field" placeholder="e.g. BIO101 or Spanish verbs" maxlength="80"></label>
      <div class="lx-choices">
        <button class="lx-choice" data-k="ai">${L("sparkles")}<b>From notes, with ${esc(NAME())}</b><span>Paste notes; get a draft deck to keep or trim.</span></button>
        <button class="lx-choice" data-k="paste">${L("clipboard-paste")}<b>Paste a list</b><span>One card per line: front :: back (or tab-separated, from a spreadsheet or Anki).</span></button>
        <button class="lx-choice" data-k="card">${L("pencil")}<b>Write cards myself</b><span>Start with one card.</span></button>
      </div>`);
    const s = sheet("New deck", body);
    const name = $("input", body); setTimeout(() => name.focus(), 60);
    $$(".lx-choice", body).forEach(b => b.onclick = () => {
      const n = name.value.trim();
      if (!n) { name.focus(); name.classList.add("shake"); setTimeout(() => name.classList.remove("shake"), 400); return; }
      s.close();
      if (b.dataset.k === "ai") generator(n); else if (b.dataset.k === "paste") importSheet(n); else editor({ deck: n });
    });
  }

  function importSheet(deck) {
    const body = h("div", "lx-form", `
      <label class="lx-field"><span>Deck</span>${deckInput(deck)}</label>
      <label class="lx-field"><span>Cards, one per line</span><textarea class="field mono" rows="10" placeholder="Mitochondria :: makes ATP for the cell&#10;Osmosis :: water moving across a membrane"></textarea></label>
      <div class="lx-muted small lx-count">0 cards</div>`);
    const ta = $("textarea", body), cnt = $(".lx-count", body);
    ta.oninput = () => { const n = ta.value.split("\n").filter(l => l.includes("::") || l.includes("\t")).length; cnt.textContent = `${n} card${n === 1 ? "" : "s"}`; };
    const s = sheet("Paste cards", body, [
      { t: "Cancel", cls: "ghost", run: () => s.close() },
      { t: "Add cards", cls: "accent", run: async () => {
        const dk = $("input[list]", body).value.trim() || "General";
        const r = await A().FlashImport(dk, ta.value);
        if (r.error) return toast(r.error, "err");
        s.close(); toast(`Added ${r.added} card${r.added === 1 ? "" : "s"}${r.skipped ? ` · ${r.skipped} skipped` : ""}`);
        go("decks", { deck: dk });
      } },
    ]);
  }

  // ---------------------------------------------------------------- a deck's page
  async function deckView(v, name) {
    const d = APP.decks.find(x => x.name === name) || { name, cards: 0, due: 0, new: 0 };
    const cards = (has("FlashCards") ? await A().FlashCards(name) : []) || [];
    const mature = cards.filter(c => c.interval >= 21).length, learning = cards.filter(c => (c.reps || c.lapses) && c.interval < 21).length;
    v.style.setProperty("--h", hue(name));
    v.innerHTML = `
      <button class="btn ghost xs lx-backbtn">${L("chevron-left", "i xs")} Decks</button>
      <div class="lx-dhero">
        <div class="lx-dhero-l">
          <div class="label">Deck</div>
          <h2 class="lx-dname">${esc(name)}</h2>
          <div class="lx-dstats">
            <div><b>${d.cards}</b><span>cards</span></div><div><b class="due">${d.due}</b><span>due</span></div>
            <div><b>${d.new}</b><span>new</span></div><div><b>${learning}</b><span>learning</span></div><div><b>${mature}</b><span>mature</span></div>
          </div>
          <div class="lx-bar3" title="New · learning · mature"><i class="n" style="flex:${d.new || 0}"></i><i class="l" style="flex:${learning}"></i><i class="m" style="flex:${mature}"></i></div>
        </div>
        <div class="lx-dacts"></div>
      </div>
      <div class="lx-ph lx-sect"><span class="label">Cards</span><span class="lx-muted small">${cards.length}</span></div>
      <div class="lx-list"></div>`;
    $(".lx-backbtn", v).onclick = () => go("decks");
    const acts = $(".lx-dacts", v);
    const st = h("button", "btn accent lx-big", `${L("play")}<span>${d.due ? `Study ${d.due} due` : "Nothing due"}</span>`); st.disabled = !d.due; st.onclick = () => session({ deck: name });
    const pr = h("button", "btn line lx-big", `${L("repeat")}<span>Practice</span>`); pr.onclick = () => session({ deck: name, practice: true });
    const ai = h("button", "btn line lx-big", `${L("sparkles")}<span>${esc(NAME())}</span>`); ai.onclick = e => menu(e.currentTarget, [
      { icon: "sparkles", t: "Make more cards from notes", run: () => generator(name) },
      { icon: "message-circle", t: "Quiz me in chat", run: () => askChat(`Quiz me on my ${name} flashcards. Get them with flashcards_due (my real Learn cards, never files or test data). One question at a time; wait for my answer, then grade it with flashcards_review.`) },
      { icon: "lightbulb", t: "Explain this topic simply", run: () => askChat(`Using my ${name} flashcards as the outline, teach me this topic simply, section by section, with examples. Check my understanding as we go.`) },
      { icon: "calendar", t: "Study plan for this deck", run: () => askChat(`Use the study-planner skill to plan how I learn my ${name} deck (${d.cards} cards, ${d.due} due); check it with flashcards_due, never files or test data. Ask for my exam date if you need it.`) },
    ]);
    const more = h("button", "btn ghost lx-big lx-sq", L("ellipsis")); more.onclick = e => deckMenu(e.currentTarget, d);
    acts.append(st, pr, ai, more);
    cardList($(".lx-list", v), cards, { deckCol: false });
  }

  // ---------------------------------------------------------------- Browse
  const BR = { q: "", deck: "", f: "all" };
  async function browseView(v) {
    const all = (has("FlashCards") ? await A().FlashCards("") : []) || [];
    v.innerHTML = `
      <div class="lx-vh"><div><h2>Browse</h2><div class="lx-muted">Search, edit and star every card</div></div></div>
      <div class="lx-tools">
        <label class="lx-search">${L("search")}<input placeholder="Search cards" value="${esc(BR.q)}"><span class="lx-kbd">/</span></label>
        <div class="lx-seg">${["all", "due", "new", "starred", "weak"].map(f => `<button data-f="${f}" class="${BR.f === f ? "on" : ""}">${f[0].toUpperCase() + f.slice(1)}</button>`).join("")}</div>
      </div>
      <div class="lx-chips"><button data-d="" class="${BR.deck ? "" : "on"}">All decks</button>${APP.decks.map(d => `<button data-d="${esc(d.name)}" class="${BR.deck === d.name ? "on" : ""}" style="--h:${hue(d.name)}"><i></i>${esc(d.name)}</button>`).join("")}</div>
      <div class="lx-list"></div>`;
    const list = $(".lx-list", v), inp = $(".lx-search input", v);
    const draw = () => {
      const q = BR.q.trim().toLowerCase();
      const rows = all.filter(c => (!BR.deck || c.deck === BR.deck) && (!q || (c.front + " " + c.back).toLowerCase().includes(q)) &&
        (BR.f === "all" || (BR.f === "due" && dueIn(c).k === "due") || (BR.f === "new" && dueIn(c).k === "new") || (BR.f === "starred" && c.starred) || (BR.f === "weak" && c.lapses > 0)));
      if (BR.f === "weak") rows.sort((a, b) => b.lapses - a.lapses);
      cardList(list, rows, { deckCol: !BR.deck, q, empty: all.length ? "No cards match." : "No cards yet. Press N to write one." });
    };
    let t; inp.oninput = () => { BR.q = inp.value; clearTimeout(t); t = setTimeout(draw, 90); };
    $$(".lx-seg button", v).forEach(b => b.onclick = () => { BR.f = b.dataset.f; $$(".lx-seg button", v).forEach(x => x.classList.toggle("on", x === b)); draw(); });
    $$(".lx-chips button", v).forEach(b => b.onclick = () => { BR.deck = b.dataset.d; $$(".lx-chips button", v).forEach(x => x.classList.toggle("on", x === b)); draw(); });
    draw();
  }

  // Card text: light inline formatting (**bold**, *italic*, `code`), and a "💡" paragraph as a memory hook.
  const inl = t => esc(t).replace(/\*\*(.+?)\*\*/g, "<strong>$1</strong>").replace(/(^|[^*])\*(?!\s)(.+?)\*/g, "$1<em>$2</em>").replace(/`([^`]+)`/g, "<code>$1</code>");
  const plain = t => String(t || "").replace(/\*\*(.+?)\*\*/g, "$1").replace(/`([^`]+)`/g, "$1");
  const rich = t => String(t || "").split(/\n{2,}/).map(p => {
    const m = p.match(/^\s*💡\s*([\s\S]*)$/);
    return m ? `<span class="lx-hook"><span class="lx-hook-l">Memory hook</span>${inl(m[1].trim())}</span>` : `<span class="lx-para">${inl(p)}</span>`;
  }).join("");
  const mark = (s, q) => { const e = esc(plain(s)); if (!q) return e; const i = e.toLowerCase().indexOf(esc(q)); return i < 0 ? e : e.slice(0, i) + "<mark>" + e.slice(i, i + esc(q).length) + "</mark>" + e.slice(i + esc(q).length); };
  function cardList(box, cards, o = {}) {
    box.innerHTML = "";
    if (!cards.length) { box.append(h("div", "lx-empty", `<div class="lx-empty-art"><span></span><span></span><span></span></div><b>${esc(o.empty || "No cards in this deck yet.")}</b>`)); return; }
    cards.slice(0, 400).forEach((c, i) => {
      const d = dueIn(c);
      const r = h("div", "lx-row", `
        <button class="lx-star ${c.starred ? "on" : ""}" title="Star">${L(c.starred ? "star" : "star")}</button>
        <div class="lx-rq"><div class="f">${mark(c.front, o.q)}</div><div class="b">${mark(c.back, o.q)}</div></div>
        ${o.deckCol ? `<span class="lx-dchip" style="--h:${hue(c.deck)}"><i></i>${esc(c.deck)}</span>` : ""}
        ${c.lapses ? `<span class="lx-lapse" title="Missed ${c.lapses}×">${c.lapses}×</span>` : "<span></span>"}
        <span class="lx-when ${d.k}">${d.t}</span>
        <button class="lx-dots" title="More">${L("ellipsis")}</button>`);
      r.style.animationDelay = Math.min(i, 20) * 18 + "ms";
      r.onclick = e => { if (e.target.closest(".lx-star, .lx-dots")) return; editor({ card: c }); };
      $(".lx-star", r).onclick = async () => { const res = await A().FlashStar(c.id, !c.starred); if (res && !res.error) { c.starred = !c.starred; $(".lx-star", r).classList.toggle("on", c.starred); } };
      $(".lx-dots", r).onclick = e => menu(e.currentTarget, [
        { icon: "pencil", t: "Edit", run: () => editor({ card: c }) },
        { icon: "lightbulb", t: `Explain with ${NAME()}`, run: () => explainSheet(c) },
        { icon: "rotate-ccw", t: "Reset to new", run: async () => { await A().FlashReset(c.id); toast("Card reset"); go(APP.tab, APP.deckPage ? { deck: APP.deckPage, instant: true } : { instant: true }); } },
        { icon: "trash-2", t: "Delete", danger: true, run: async () => { await A().FlashDelete(c.id); r.classList.add("gone"); setTimeout(() => r.remove(), 260); toast("Card deleted"); refresh(); } },
      ]);
      box.append(r);
    });
  }

  // ---------------------------------------------------------------- Stats
  async function statsView(v) {
    const st = APP.stats || { days: [], forecast: [], weak: [] };
    const tot = Math.max(1, st.total || 0);
    v.innerHTML = `
      <div class="lx-vh"><div><h2>Stats</h2><div class="lx-muted">How your memory is doing</div></div></div>
      <div class="lx-kpis">
        <div class="lx-kpi fire">${FLAME}<b>${st.streak || 0}</b><span>day streak</span><small>Best ${st.best || 0}</small></div>
        <div class="lx-kpi"><b>${st.retention >= 0 ? st.retention + "%" : "—"}</b><span>recall, 30 days</span><small>Answers you got</small></div>
        <div class="lx-kpi"><b>${st.today || 0}</b><span>reviews today</span><small>Goal ${goal()}</small></div>
        <div class="lx-kpi"><b>${st.mature || 0}</b><span>mature cards</span><small>21+ day interval</small></div>
      </div>
      <div class="lx-grid2">
        <div class="lx-panel"><div class="lx-ph"><span class="label">Last 12 weeks</span><span class="lx-muted small">${(st.days || []).reduce((a, d) => a + d.reviewed, 0)} reviews</span></div><div class="lx-heat"></div><div class="lx-heatkey"><span>Less</span><i class="l0"></i><i class="l1"></i><i class="l2"></i><i class="l3"></i><i class="l4"></i><span>More</span></div></div>
        <div class="lx-panel"><div class="lx-ph"><span class="label">Cards</span><span class="lx-muted small">${st.total || 0}</span></div>
          <div class="lx-donutwrap">${donut([[st.new || 0, "n"], [st.learning || 0, "l"], [st.mature || 0, "m"]], tot)}
            <div class="lx-legend"><div><i class="n"></i>New<b>${st.new || 0}</b></div><div><i class="l"></i>Learning<b>${st.learning || 0}</b></div><div><i class="m"></i>Mature<b>${st.mature || 0}</b></div></div></div></div>
      </div>
      <div class="lx-panel"><div class="lx-ph"><span class="label">Hardest cards</span><span class="lx-muted small">missed most often</span></div><div class="lx-weak"></div></div>`;
    const heat = $(".lx-heat", v), days = st.days || [], mx = Math.max(1, ...days.map(d => d.reviewed));
    const firstDow = days.length ? new Date(days[0].date + "T12:00").getDay() : 0;
    heat.innerHTML = Array.from({ length: firstDow }, () => `<i class="pad"></i>`).join("") + days.map((d, i) => {
      const lv = d.reviewed ? Math.min(4, 1 + Math.floor((d.reviewed / mx) * 3.99)) : 0;
      return `<i class="l${lv}" style="animation-delay:${i * 6}ms" title="${new Date(d.date + "T12:00").toLocaleDateString(undefined, { weekday: "short", month: "short", day: "numeric" })}: ${d.reviewed} review${d.reviewed === 1 ? "" : "s"}"></i>`;
    }).join("");
    const wk = $(".lx-weak", v);
    (st.weak || []).forEach(c => {
      const r = h("div", "lx-wrow", `<span class="lx-lapse">${c.lapses}×</span><div class="lx-rq"><div class="f">${esc(c.front)}</div><div class="b">${esc(plain(c.back))}</div></div><span class="lx-dchip" style="--h:${hue(c.deck)}"><i></i>${esc(c.deck)}</span>`);
      const b = h("button", "btn line xs", `${L("lightbulb", "i xs")} Explain`); b.onclick = () => explainSheet(c); r.append(b);
      wk.append(r);
    });
    if (!(st.weak || []).length) wk.append(h("div", "lx-muted lx-pad", "No trouble cards yet. Cards you miss show up here."));
  }
  function donut(parts, tot) {
    const r = 48, c = 2 * Math.PI * r; let acc = 0;
    return `<svg class="lx-donut" viewBox="0 0 120 120" width="132" height="132">${parts.map(([n, k]) => { const len = (n / tot) * c, s = `<circle cx="60" cy="60" r="${r}" fill="none" stroke-width="14" class="${k}" stroke-dasharray="${len.toFixed(2)} ${(c - len).toFixed(2)}" stroke-dashoffset="${(-acc).toFixed(2)}" transform="rotate(-90 60 60)"/>`; acc += len; return s; }).join("")}<text x="60" y="58" text-anchor="middle" class="big">${parts.reduce((a, p) => a + p[0], 0)}</text><text x="60" y="76" text-anchor="middle" class="sm">cards</text></svg>`;
  }

  // ---------------------------------------------------------------- study session
  async function session(o) {
    const deck = o.deck || "";
    let cards = o.practice
      ? ((has("FlashPractice") ? await A().FlashPractice(deck, 30, !!o.starred) : await A().FlashDue(deck)) || [])
      : ((await A().FlashDue(deck)) || []);
    const title = deck || "All decks";
    const ses = h("div", "lx-session" + (o.practice ? " practice" : ""));
    ses.style.setProperty("--h", hue(deck || "all"));
    ses.innerHTML = `
      <div class="lx-sbar">
        <button class="btn ghost xs lx-exit">${L("x", "i xs")} End</button>
        <div class="lx-stitle"><span class="lx-cdot" style="--h:${hue(deck || "all")}"></span>${esc(title)}${o.practice ? `<span class="lx-tag">Practice${o.starred ? " · starred" : ""}</span>` : ""}</div>
        <div class="lx-scount mono"></div>
      </div>
      <div class="lx-rail"><i></i></div>
      <div class="lx-scene">
        <div class="lx-ghost g2"></div><div class="lx-ghost g1"></div>
        <div class="lx-card" tabindex="0" role="button" aria-label="Flashcard. Space flips it.">
          <div class="lx-face lx-front"></div><div class="lx-face lx-backface"></div>
        </div>
      </div>
      <div class="lx-assist"></div>
      <div class="lx-controls"></div>
      <div class="lx-tally"></div>`;
    APP.root.append(ses);
    requestAnimationFrame(() => ses.classList.add("in"));
    let i = 0, flipped = false, busy = false;
    const tally = [0, 0, 0, 0];
    const card = $(".lx-card", ses), front = $(".lx-front", ses), backF = $(".lx-backface", ses);
    const controls = $(".lx-controls", ses), tallyEl = $(".lx-tally", ses), rail = $(".lx-rail i", ses), assist = $(".lx-assist", ses);
    const close = () => { document.removeEventListener("keydown", keys); ses.classList.remove("in"); ses.classList.add("out"); setTimeout(() => ses.remove(), 320); go(APP.deckPage ? "decks" : APP.tab, APP.deckPage ? { deck: APP.deckPage, instant: true } : { instant: true }); };
    $(".lx-exit", ses).onclick = close;

    const gradeSet = o.practice ? [{ n: "Missed", k: "again", dir: "l" }, { n: "Got it", k: "good", dir: "r" }] : GRADES;
    const drawTally = () => { tallyEl.innerHTML = gradeSet.map((g, gi) => `<span class="lx-t ${g.k}${tally[gi] ? " on" : ""}"><i></i>${g.n}<b>${tally[gi]}</b></span>`).join(""); };
    const flip = to => { if (busy || i >= cards.length) return; flipped = to == null ? !flipped : to; card.classList.toggle("flipped", flipped); drawControls(); };
    const drawControls = () => {
      controls.innerHTML = "";
      if (i >= cards.length) return;
      if (!flipped) {
        const b = h("button", "btn accent lx-showbtn", `Show answer<span class="lx-kbd">Space</span>`); b.onclick = () => flip(true);
        const hint = h("button", "btn ghost lx-hintbtn", `${L("lightbulb", "i xs")} Hint`); hint.onclick = () => runAssist("hint");
        controls.append(hint, b);
        return;
      }
      const row = h("div", "lx-grades" + (o.practice ? " two" : ""));
      gradeSet.forEach((g, gi) => {
        const nx = !o.practice && cards[i].next ? ivl(cards[i].next[gi]) : gi === 0 && !o.practice ? "10m" : "";
        const b = h("button", "lx-grade " + g.k, `<span class="gn">${g.n}</span>${nx ? `<span class="gh">${nx}</span>` : ""}<span class="lx-kbd">${gi + 1}</span>`);
        b.onclick = () => grade(gi);
        row.append(b);
      });
      controls.append(row);
    };
    const runAssist = async mode => {
      const c = cards[i]; if (!c) return;
      const labels = { hint: "Hint", explain: "Why this is right", mnemonic: "Memory hook" };
      assist.innerHTML = `<div class="lx-ai thinking"><div class="lx-ai-h">${L("sparkles", "i xs")} ${esc(NAME())} · ${labels[mode]}</div><div class="lx-shimmer"><i></i><i></i><i></i></div></div>`;
      const r = has("LearnAssist") ? await A().LearnAssist(mode, c.deck, c.front, mode === "hint" ? "" : c.back) : { error: "Not available in this version." };
      if (cards[i] !== c) return;
      assist.innerHTML = `<div class="lx-ai${r.error ? " err" : ""}"><div class="lx-ai-h">${L("sparkles", "i xs")} ${esc(NAME())} · ${labels[mode]}<button class="lx-ai-x" title="Close">${L("x", "i xs")}</button></div><div class="lx-ai-b">${r.error ? esc(r.error) : (window.MD && MD.render ? MD.render(r.text) : esc(r.text))}</div></div>`;
      $(".lx-ai-x", assist).onclick = () => assist.innerHTML = "";
    };
    const grade = async gi => {
      if (busy || !flipped || i >= cards.length) return;
      busy = true;
      const c = cards[i], g = gradeSet[gi];
      const btn = $$(".lx-grade", controls)[gi]; if (btn) btn.classList.add("hit");
      if (!o.practice) { try { await A().FlashReview(c.id, gi); } catch (e) {} }
      tally[gi]++; drawTally();
      if (o.practice && gi === 0) cards.push(c); // missed in practice: see it again at the end
      card.classList.add("fly-" + g.dir);
      await wait(420);
      i++; flipped = false; assist.innerHTML = "";
      card.style.transition = "none"; card.className = "lx-card"; void card.offsetWidth; card.style.transition = "";
      busy = false;
      draw(true);
    };
    const draw = enter => {
      const n = cards.length;
      $(".lx-scount", ses).innerHTML = n ? `<b>${Math.min(i + 1, n)}</b> / ${n}` : "";
      rail.style.width = (n ? (i / n) * 100 : 100) + "%";
      ses.classList.toggle("left-1", n - i <= 2); ses.classList.toggle("left-0", n - i <= 1);
      if (i >= n) return finish();
      const c = cards[i];
      front.innerHTML = `<div class="lx-fh"><span class="lx-chip">Question</span>${!deck ? `<span class="lx-dchip" style="--h:${hue(c.deck)}"><i></i>${esc(c.deck)}</span>` : ""}<span class="lx-sp"></span><button class="lx-cbtn lx-starbtn ${c.starred ? "on" : ""}" title="Star (S)">${L("star", "i xs")}</button><button class="lx-cbtn lx-editbtn" title="Edit (E)">${L("pencil", "i xs")}</button></div>
        <div class="lx-q">${esc(c.front)}</div><div class="lx-tap">Click or press <span class="lx-kbd">Space</span> to flip</div><div class="lx-corner">${pad(i + 1)}</div>`;
      backF.innerHTML = `<div class="lx-fh"><span class="lx-chip ok">Answer</span><span class="lx-sp"></span>
        <button class="lx-cbtn lx-aibtn" data-m="explain" title="Explain (X)">${L("lightbulb", "i xs")}<span>Explain</span></button>
        <button class="lx-cbtn lx-aibtn" data-m="mnemonic" title="Memory hook (M)">${L("brain", "i xs")}<span>Memory hook</span></button></div>
        <div class="lx-recall">${esc(c.front)}</div><div class="lx-a">${rich(c.back)}</div>
        <div class="lx-tap">${o.practice ? "Did you get it?" : "How well did you know it?"} <span class="lx-kbd">1</span>–<span class="lx-kbd">${gradeSet.length}</span></div>`;
      $(".lx-starbtn", front).onclick = e => { e.stopPropagation(); star(); };
      $(".lx-editbtn", front).onclick = e => { e.stopPropagation(); edit(); };
      $$(".lx-aibtn", backF).forEach(b => b.onclick = e => { e.stopPropagation(); runAssist(b.dataset.m); });
      if (enter) { card.classList.add("enter"); setTimeout(() => card.classList.remove("enter"), 450); }
      drawControls();
    };
    const star = async () => { const c = cards[i]; if (!c) return; const r = await A().FlashStar(c.id, !c.starred); if (r && !r.error) { c.starred = !c.starred; $(".lx-starbtn", front).classList.toggle("on", c.starred); toast(c.starred ? "Starred" : "Unstarred"); } };
    const edit = () => { const c = cards[i]; if (!c) return; editor({ card: c, onSave: nc => { Object.assign(c, nc); const f = flipped; draw(false); if (f) flip(true); } }); };
    const finish = () => {
      document.removeEventListener("keydown", keys);
      const done = tally.reduce((a, b) => a + b, 0);
      const good = done ? (o.practice ? tally[1] : tally[1] + tally[2] + tally[3]) / done : 0;
      $(".lx-scene", ses).remove(); controls.remove(); tallyEl.remove(); assist.remove();
      rail.style.width = "100%";
      const fin = h("div", "lx-finish", `
        <div class="lx-burst">${Array.from({ length: 22 }, (_, k) => `<i style="--a:${k * (360 / 22)}deg;--d:${(k % 4) * 50}ms"></i>`).join("")}</div>
        <div class="lx-fring">${ring(good, 156, 10, "fin")}<div class="lx-fnum"><div>${done ? Math.round(good * 100) : "—"}<small>${done ? "%" : ""}</small></div><span class="label">${done ? "recalled" : "nothing due"}</span></div></div>
        <div class="lx-ftitle">${done ? (good >= .85 ? "Brilliant session." : good >= .6 ? "Solid work." : "Good effort. These will stick.") : `Nothing due in ${esc(title)}.`}</div>
        <div class="lx-fsub">${done ? `${done} card${done === 1 ? "" : "s"} in ${esc(title)}.${o.practice ? " Practice doesn't change your schedule." : " Due cards come back on their own schedule."}` : "Come back tomorrow, or practice anyway."}</div>
        ${done ? `<div class="lx-fbars">${gradeSet.map((g, gi) => `<div class="lx-fb ${g.k}"><span>${g.n}</span><div><i style="width:${(tally[gi] / done) * 100}%"></i></div><b>${tally[gi]}</b></div>`).join("")}</div>` : ""}
        <div class="lx-facts"></div>`);
      const b1 = h("button", "btn accent", "Done"); b1.onclick = close;
      const b2 = h("button", "btn line", `${L("repeat", "i xs")} Practice ${esc(title)}`); b2.onclick = () => { ses.remove(); session({ deck, practice: true }); };
      const b3 = h("button", "btn line", `${L("sparkles", "i xs")} More cards`); b3.onclick = () => { close(); setTimeout(() => generator(deck), 350); };
      $(".lx-facts", fin).append(b1, b2, b3);
      ses.append(fin);
      refresh();
    };
    const keys = e => {
      if (!ses.isConnected) return document.removeEventListener("keydown", keys);
      if (APP.root.querySelector(".lx-sheet") || typing(e) || e.metaKey || e.ctrlKey || e.altKey) return;
      const k = e.key.toLowerCase();
      if (e.key === " " || e.key === "Enter") { e.preventDefault(); flip(); }
      else if (/^[1-4]$/.test(e.key) && flipped && +e.key <= gradeSet.length) { e.preventDefault(); grade(+e.key - 1); }
      else if (e.key === "Escape") { e.preventDefault(); close(); }
      else if (k === "s") { e.preventDefault(); star(); }
      else if (k === "e") { e.preventDefault(); edit(); }
      else if (k === "h" && !flipped) { e.preventDefault(); runAssist("hint"); }
      else if (k === "x" && flipped) { e.preventDefault(); runAssist("explain"); }
      else if (k === "m" && flipped) { e.preventDefault(); runAssist("mnemonic"); }
    };
    card.onclick = e => { if (!e.target.closest("button")) flip(); };
    document.addEventListener("keydown", keys);
    drawTally(); draw(false);
    card.focus({ preventScroll: true });
  }

  // ---------------------------------------------------------------- card editor (with Argus helpers)
  function deckInput(val) {
    const id = "lxdl" + Math.random().toString(36).slice(2, 7);
    return `<input class="field" list="${id}" value="${esc(val || "")}" placeholder="Deck" maxlength="80"><datalist id="${id}">${APP.decks.map(d => `<option value="${esc(d.name)}">`).join("")}</datalist>`;
  }
  function editor(o = {}) {
    const c = o.card;
    const deck = c ? c.deck : o.deck || APP.deckPage || (APP.decks[0] && APP.decks[0].name) || "";
    const body = h("div", "lx-form lx-editor", `
      <label class="lx-field"><span>Deck</span>${deckInput(deck)}</label>
      <label class="lx-field"><span>Front</span><textarea class="field lx-ef" rows="3" maxlength="600" placeholder="A question or a term">${esc(c ? c.front : "")}</textarea></label>
      <label class="lx-field"><span class="lx-flab">Back <button class="lx-aichip" data-m="answer" type="button">${L("sparkles", "i xs")} Write it for me</button></span><textarea class="field lx-eb" rows="4" maxlength="2000" placeholder="The answer, short and exact">${esc(c ? c.back : "")}</textarea></label>
      <div class="lx-airow"><button class="lx-aichip" data-m="improve" type="button">${L("sparkles", "i xs")} Make it clearer</button><button class="lx-aichip" data-m="mnemonic" type="button">${L("brain", "i xs")} Memory hook</button><span class="lx-aistat lx-muted small"></span></div>
      <div class="lx-preview"><div class="label">Preview</div><div class="lx-mini"><div class="lx-mini-in"><div class="lx-mini-f"></div><div class="lx-mini-b"></div></div></div><div class="lx-muted small">Hover to flip</div></div>`);
    const ef = $(".lx-ef", body), eb = $(".lx-eb", body), dk = $("input[list]", body), stat = $(".lx-aistat", body);
    const pv = () => { $(".lx-mini-f", body).textContent = ef.value || "Front"; $(".lx-mini-b", body).textContent = plain(eb.value) || "Back"; };
    ef.oninput = eb.oninput = pv; pv();
    $$(".lx-aichip", body).forEach(b => b.onclick = async () => {
      const m = b.dataset.m;
      if (!ef.value.trim()) { ef.focus(); ef.classList.add("shake"); setTimeout(() => ef.classList.remove("shake"), 400); return; }
      b.classList.add("busy"); b.disabled = true; stat.textContent = `${NAME()} is writing…`;
      const r = has("LearnAssist") ? await A().LearnAssist(m, dk.value, ef.value, eb.value) : { error: "Not available in this version." };
      b.classList.remove("busy"); b.disabled = false; stat.textContent = "";
      if (r.error) return toast(r.error, "err");
      if (m === "answer") eb.value = r.text;
      else if (m === "improve") { const f = /Front:\s*(.+)/i.exec(r.text), bk = /Back:\s*([\s\S]+)/i.exec(r.text); if (f) ef.value = f[1].trim(); if (bk) eb.value = bk[1].trim(); }
      else eb.value = (eb.value.trim() ? eb.value.trim() + "\n\n" : "") + "💡 " + r.text;
      pv(); eb.classList.add("flash"); setTimeout(() => eb.classList.remove("flash"), 700);
    });
    const save = async again => {
      const d = dk.value.trim() || "General";
      if (!ef.value.trim() || !eb.value.trim()) { (ef.value.trim() ? eb : ef).focus(); return; }
      const r = c ? await A().FlashUpdate(c.id, ef.value, eb.value) : await A().FlashAdd(d, ef.value, eb.value);
      if (r && r.error) return toast(r.error, "err");
      toast(c ? "Card saved" : `Added to ${d}`);
      if (o.onSave) o.onSave(r.card);
      if (again) { ef.value = ""; eb.value = ""; pv(); ef.focus(); refresh(); return; }
      s.close();
      if (!o.onSave) go(APP.tab, APP.deckPage ? { deck: APP.deckPage, instant: true } : { instant: true });
    };
    const acts = [{ t: "Cancel", cls: "ghost", run: () => s.close() }];
    if (!c) acts.push({ t: "Save & add another", cls: "line", run: () => save(true) });
    acts.push({ t: c ? "Save" : "Add card", cls: "accent", kbd: "Ctrl ↵", run: () => save(false) });
    const s = sheet(c ? "Edit card" : "New card", body, acts);
    body.addEventListener("keydown", e => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); save(false); } });
    setTimeout(() => (c ? eb : ef).focus(), 80);
  }

  // ---------------------------------------------------------------- Argus: a deck from notes
  function generator(deck) {
    const body = h("div", "lx-form lx-gen", `
      <div class="lx-genhead"><span class="lx-orb"></span><div><b>Paste your notes. ${esc(NAME())} writes the cards.</b><div class="lx-muted small">Lecture notes, a chapter, a summary. You choose what to keep.</div></div></div>
      <div class="lx-row2"><label class="lx-field"><span>Deck</span>${deckInput(deck || APP.deckPage || "")}</label>
        <label class="lx-field lx-n"><span>About</span><select class="field">${[8, 12, 20, 30].map(n => `<option ${n === 12 ? "selected" : ""}>${n}</option>`).join("")}</select></label></div>
      <label class="lx-field"><span>Notes</span><textarea class="field" rows="9" placeholder="Paste notes here…"></textarea></label>
      <button class="lx-filelink" type="button">${L("paperclip", "i xs")} Have a PDF or slides? ${esc(NAME())} can read the file in chat instead.</button>
      <div class="lx-draft"></div>`);
    const ta = $("textarea", body), dk = $("input[list]", body), n = $("select", body), draft = $(".lx-draft", body);
    $(".lx-filelink", body).onclick = () => { s.close(); draftChat(`Use the tutor skill to make flashcards from the file I'm attaching. Deck: ${dk.value || ""}`); };
    let cards = [];
    const run = async () => {
      if (!dk.value.trim()) { dk.focus(); dk.classList.add("shake"); setTimeout(() => dk.classList.remove("shake"), 400); return; }
      draft.innerHTML = `<div class="lx-ai thinking"><div class="lx-ai-h">${L("sparkles", "i xs")} ${esc(NAME())} is reading your notes</div><div class="lx-shimmer"><i></i><i></i><i></i><i></i></div></div>`;
      s.busy(true);
      const r = has("LearnGenerate") ? await A().LearnGenerate(dk.value.trim(), ta.value, +n.value) : { error: "Not available in this version." };
      s.busy(false);
      if (r.error) { draft.innerHTML = `<div class="lx-ai err"><div class="lx-ai-b">${esc(r.error)}</div></div>`; return; }
      cards = r.text.split("\n").map(l => { const [f, ...b] = l.split("::"); return { f: (f || "").trim(), b: b.join("::").trim(), on: true }; }).filter(x => x.f && x.b);
      draft.innerHTML = `<div class="lx-ph"><span class="label">${cards.length} cards drafted</span><span class="lx-muted small">Untick any you don't want; click text to edit</span></div><div class="lx-dlist"></div>`;
      const dl = $(".lx-dlist", draft);
      cards.forEach((x, i) => {
        const r = h("label", "lx-drow", `<input type="checkbox" checked><div><div class="f" contenteditable="true">${esc(x.f)}</div><div class="b" contenteditable="true">${esc(x.b)}</div></div>`);
        r.style.animationDelay = i * 35 + "ms";
        $("input", r).onchange = e => { x.on = e.target.checked; r.classList.toggle("off", !x.on); s.label(2, `Save ${cards.filter(c => c.on).length} cards`); };
        $(".f", r).oninput = e => x.f = e.target.textContent.trim(); $(".b", r).oninput = e => x.b = e.target.textContent.trim();
        dl.append(r);
      });
      s.label(1, "Write again"); s.label(2, `Save ${cards.length} cards`); s.show(2, true);
      setTimeout(() => draft.scrollIntoView({ behavior: reduced() ? "auto" : "smooth", block: "start" }), 60);
    };
    const s = sheet(`Make cards with ${NAME()}`, body, [
      { t: "Cancel", cls: "ghost", run: () => s.close() },
      { t: "Write cards", cls: "accent", icon: "sparkles", run },
      { t: "Save", cls: "accent", hidden: true, run: async () => {
        const keep = cards.filter(c => c.on && c.f && c.b);
        if (!keep.length) return toast("Pick at least one card", "err");
        const d = dk.value.trim();
        const r = await A().FlashImport(d, keep.map(c => `${c.f.replace(/::/g, ":")} :: ${c.b}`).join("\n"));
        if (r.error) return toast(r.error, "err");
        s.close(); toast(`Saved ${r.added} card${r.added === 1 ? "" : "s"} to ${d}`);
        go("decks", { deck: d });
      } },
    ]);
    s.el.querySelectorAll(".lx-sacts .btn")[1].classList.replace("accent", "line");
    setTimeout(() => (deck ? ta : dk).focus(), 80);
  }

  // A card you keep missing: Argus explains it in place, with a way to keep the hook on the card.
  async function explainSheet(c) {
    const body = h("div", "lx-form", `
      <div class="lx-excard"><div class="label">${esc(c.deck)}</div><div class="f">${esc(c.front)}</div><div class="b">${rich(c.back)}</div></div>
      <div class="lx-exout"><div class="lx-ai thinking"><div class="lx-ai-h">${L("sparkles", "i xs")} ${esc(NAME())} is explaining</div><div class="lx-shimmer"><i></i><i></i><i></i></div></div></div>`);
    const s = sheet("Explain", body, [
      { t: "Memory hook", cls: "line", icon: "brain", run: () => load("mnemonic") },
      { t: "Teach me in chat", cls: "line", icon: "message-circle", run: () => { s.close(); askChat(`I keep forgetting this flashcard from ${c.deck}. Teach it to me properly and check I understand:\nQ: ${c.front}\nA: ${c.back}`); } },
      { t: "Done", cls: "accent", run: () => s.close() },
    ]);
    const out = $(".lx-exout", body);
    async function load(mode) {
      out.innerHTML = `<div class="lx-ai thinking"><div class="lx-ai-h">${L("sparkles", "i xs")} ${esc(NAME())}</div><div class="lx-shimmer"><i></i><i></i><i></i></div></div>`;
      const r = has("LearnAssist") ? await A().LearnAssist(mode, c.deck, c.front, c.back) : { error: "Not available in this version." };
      out.innerHTML = `<div class="lx-ai${r.error ? " err" : ""}"><div class="lx-ai-h">${L("sparkles", "i xs")} ${esc(NAME())} · ${mode === "mnemonic" ? "Memory hook" : "Why this is right"}</div><div class="lx-ai-b">${r.error ? esc(r.error) : (window.MD && MD.render ? MD.render(r.text) : esc(r.text))}</div></div>`;
      if (!r.error && mode === "mnemonic" && c.id) {
        const k = h("button", "btn line xs lx-keep", `${L("plus", "i xs")} Add to the card`);
        k.onclick = async () => { const x = await A().FlashUpdate(c.id, c.front, c.back + "\n\n💡 " + r.text); if (!x.error) { c.back = x.card.back; toast("Hook added to the card"); k.remove(); } };
        $(".lx-ai", out).append(k);
      }
    }
    load("explain");
  }

  // ---------------------------------------------------------------- small parts: sheet, menu, toast
  function sheet(title, body, actions = []) {
    const wrap = h("div", "lx-sheet", `<div class="lx-scrim"></div><div class="lx-panel2" role="dialog" aria-label="${esc(title)}"><div class="lx-shead"><b>${esc(title)}</b><button class="lx-sx" title="Close (Esc)">${L("x")}</button></div><div class="lx-sbody"></div><div class="lx-sacts"></div></div>`);
    $(".lx-sbody", wrap).append(body);
    const acts = $(".lx-sacts", wrap);
    actions.forEach(a => { const b = h("button", "btn " + (a.cls || "line"), `${a.icon ? L(a.icon, "i xs") : ""}<span>${esc(a.t)}</span>${a.kbd ? `<span class="lx-kbd">${a.kbd}</span>` : ""}`); if (a.hidden) b.hidden = true; b.onclick = a.run; acts.append(b); });
    if (!actions.length) acts.remove();
    APP.root.append(wrap);
    requestAnimationFrame(() => wrap.classList.add("in"));
    const onKey = e => { if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); api.close(); } };
    const api = {
      el: wrap,
      close() { document.removeEventListener("keydown", onKey, true); wrap.classList.remove("in"); setTimeout(() => wrap.remove(), 280); },
      busy(on) { $$(".lx-sacts .btn", wrap).forEach(b => b.disabled = on); },
      label(i, t) { const b = $$(".lx-sacts .btn", wrap)[i]; if (b) $("span", b).textContent = t; },
      show(i, on) { const b = $$(".lx-sacts .btn", wrap)[i]; if (b) b.hidden = !on; },
    };
    document.addEventListener("keydown", onKey, true);
    $(".lx-scrim", wrap).onclick = api.close; $(".lx-sx", wrap).onclick = api.close;
    return api;
  }

  function menu(anchor, items) {
    $$(".lx-menu").forEach(m => m.remove());
    const m = h("div", "lx-menu");
    items.forEach(it => {
      if (it.sep) return m.append(h("div", "lx-msep"));
      const b = h("button", "lx-mi" + (it.danger ? " danger" : ""), `${L(it.icon, "i xs")}<span>${esc(it.t)}</span>`);
      b.disabled = !!it.off;
      b.onclick = e => { e.stopPropagation(); m.remove(); it.run(); };
      m.append(b);
    });
    APP.root.append(m);
    const ar = anchor.getBoundingClientRect(), rr = APP.root.getBoundingClientRect();
    const w = m.offsetWidth, hgt = m.offsetHeight;
    let x = ar.right - rr.left - w, y = ar.bottom - rr.top + 6;
    if (x < 8) x = 8;
    if (y + hgt > rr.height - 8) y = Math.max(8, ar.top - rr.top - hgt - 6);
    m.style.left = x + "px"; m.style.top = y + "px";
    requestAnimationFrame(() => m.classList.add("in"));
    const off = e => { if (!m.contains(e.target)) { m.remove(); document.removeEventListener("mousedown", off, true); document.removeEventListener("keydown", esc_, true); } };
    const esc_ = e => { if (e.key === "Escape") { e.stopPropagation(); m.remove(); document.removeEventListener("keydown", esc_, true); } };
    setTimeout(() => { document.addEventListener("mousedown", off, true); document.addEventListener("keydown", esc_, true); }, 0);
  }

  function toast(text, kind) {
    if (!APP) return;
    $$(".lx-toast", APP.root).forEach(t => t.remove());
    const t = h("div", "lx-toast" + (kind ? " " + kind : ""), `${L(kind === "err" ? "circle-alert" : "circle-check", "i xs")}<span>${esc(text)}</span>`);
    APP.root.append(t);
    requestAnimationFrame(() => t.classList.add("in"));
    setTimeout(() => { t.classList.remove("in"); setTimeout(() => t.remove(), 250); }, 2600);
  }

  window.VIEWS = window.VIEWS || {};
  window.VIEWS.learn = learnView;
  if (typeof COMMANDS !== "undefined") COMMANDS.push({ name: "learn", desc: "Learn: flashcards, decks and stats (spaced repetition)", run: () => show("learn") });
  window.LearnApp = { go: t => APP && go(t), session: o => APP && session(o || {}), editor: o => APP && editor(o || {}), generator: d => APP && generator(d) };
})();
