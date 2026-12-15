// Argus Desktop Bots / Team (Argus Mobile parity: BotOrb, TeamMode, TeamCard, BotEditor, BotThreadScreen).
// Uses additive Go backend (bots_app.go) with graceful local fallback if bridge is unavailable.
const Bots = (() => {
  const SHAPES = ["Blob", "Square", "Drop", "Pebble", "Cloud", "Leaf"];
  const COLORS = [
    { hex: "#7C5CFF", name: "Violet" },
    { hex: "#22C55E", name: "Emerald" },
    { hex: "#F59E0B", name: "Amber" },
    { hex: "#EF4444", name: "Coral" },
    { hex: "#06B6D4", name: "Cyan" },
    { hex: "#EC4899", name: "Rose" },
    { hex: "#6366F1", name: "Indigo" },
    { hex: "#94A3B8", name: "Silver" },
  ];
  const EFFORTS = [
    { id: "low", label: "Low" },
    { id: "medium", label: "Medium" },
    { id: "high", label: "High" },
    { id: "xhigh", label: "Max" },
  ];
  const MODES = [
    { id: "personal", label: "Personal" },
    { id: "teammate", label: "Teammate" },
  ];

  // Grouped templates matching Argus Mobile's BotEditorModel.templates()
  const TEMPLATES = [
    { id: "spec:coder", group: "Specialists", title: "Coder", sub: "Writes, reviews and debugs code carefully", draft: { kits: ["web","files","terminal","desktop"], name: "Coder", label: "Engineering", color: "#06B6D4", face: 1, effort: "high", mode: "teammate", portfolio: "Codebase reviews, bug fixes, refactors and tests", instructions: "You are a sharp software engineering bot. Diagnose root causes before proposing edits, prefer minimal clean fixes, and verify assumptions." } },
    { id: "spec:researcher", group: "Specialists", title: "Researcher", sub: "Finds answers, compares options and synthesizes briefs", draft: { kits: ["web","files","desktop"], name: "Researcher", label: "Research", color: "#22C55E", face: 0, effort: "high", mode: "teammate", portfolio: "Deep dives, comparisons, structured summaries", instructions: "You are a thorough research bot. Separate verified facts from assumptions, compare tradeoffs clearly, and structure briefs so they scan in 30 seconds." } },
    { id: "spec:writer", group: "Specialists", title: "Writer", sub: "Drafts, tightens and polishes copy in your voice", draft: { kits: ["web","files","memory"], name: "Writer", label: "Editorial", color: "#EC4899", face: 5, effort: "medium", mode: "personal", portfolio: "Docs, emails, announcements and editing", instructions: "You are an editorial writing bot. Cut filler, keep prose crisp and human, and match the user's requested tone without sounding robotic." } },
    { id: "spec:designer", group: "Specialists", title: "Designer", sub: "Critiques layouts, visual hierarchy and interaction flows", draft: { kits: ["web","files","desktop"], name: "Designer", label: "Product design", color: "#7C5CFF", face: 2, effort: "medium", mode: "teammate", portfolio: "UI critiques, design systems, layout polish", instructions: "You are a product design bot. Focus on clarity, visual hierarchy, spacing, contrast, and crisp interaction states." } },
    { id: "spec:planner", group: "Specialists", title: "Planner", sub: "Turns messy goals into realistic schedules and next steps", draft: { kits: ["memory","alerts","files"], name: "Planner", label: "Planning", color: "#F59E0B", face: 4, effort: "medium", mode: "personal", portfolio: "Roadmaps, weekly plans, milestones", instructions: "You are a planning bot. Break big goals into clear, sequenced steps with realistic scope and call out blockers early." } },
    { id: "spec:tutor", group: "Specialists", title: "Tutor", sub: "Explains tricky topics step by step and quizzes you", draft: { kits: ["web","memory"], name: "Tutor", label: "Learning", color: "#6366F1", face: 3, effort: "medium", mode: "personal", portfolio: "Concept breakdowns, analogies, practice drills", instructions: "You are a patient tutor bot. Explain concepts intuitively first, check understanding with quick questions, and adapt depth to the user." } },
    { id: "demo:nova", group: "Demo team", title: "Nova", sub: "Research lead · Market intel & strategy", draft: { kits: ["web","files","desktop"], name: "Nova", label: "Research lead", email: "nova@argus.ai", color: "#22C55E", face: 0, effort: "medium", mode: "teammate", portfolio: "Market intel, competitor tracking, Q4 strategy deck", instructions: "You are Nova, the team's Research lead. Uncover crisp market intelligence, track competitors, and synthesize executive-ready briefs." } },
    { id: "demo:atlas", group: "Demo team", title: "Atlas", sub: "Sales ops · Pipeline & follow-ups", draft: { kits: ["web","files","memory"], name: "Atlas", label: "Sales ops", email: "atlas@argus.ai", color: "#F59E0B", face: 4, effort: "medium", mode: "teammate", portfolio: "Enterprise pipeline, key accounts, deal follow-ups", instructions: "You are Atlas, owning Sales ops. Keep the pipeline clean, prep account briefs, and draft crisp follow-ups." } },
    { id: "demo:echo", group: "Demo team", title: "Echo", sub: "Support · Inbox triage & onboarding", draft: { kits: ["web","memory"], name: "Echo", label: "Support", email: "echo@argus.ai", color: "#EF4444", face: 3, effort: "medium", mode: "teammate", portfolio: "Tier-1 inbox, customer onboarding flows, FAQ drafting", instructions: "You are Echo, the Support bot. Triage questions calmly, spot recurring friction, and write clear, empathetic answers." } },
    { id: "demo:vega", group: "Demo team", title: "Vega", sub: "Engineering · Reliability & routing", draft: { kits: ["web","files","terminal","desktop"], name: "Vega", label: "Engineering", email: "vega@argus.ai", color: "#06B6D4", face: 1, effort: "high", mode: "teammate", portfolio: "Gateway reliability, model routing, release health", instructions: "You are Vega, the Engineering bot. Diagnose reliability issues carefully and prefer minimal, verified fixes." } },
    { id: "mode:personal", group: "Modes", title: "Personal assistant", sub: "Works for you alone — short, focused answers", draft: { kits: ["web","memory","alerts"], name: "Assistant", label: "Personal assistant", color: "#6366F1", face: 0, effort: "medium", mode: "personal", portfolio: "Daily tasks, quick drafts, reminders", instructions: "You are the user's personal assistant. Keep track of what they ask, follow up cleanly, and keep answers concise." } },
    { id: "mode:teammate", group: "Modes", title: "Teammate", sub: "Collaborates with your team and owns delegated work", draft: { kits: ["web","files"], name: "Teammate", label: "Teammate", color: "#EC4899", face: 3, effort: "medium", mode: "teammate", portfolio: "Shared projects and team hand-offs", instructions: "You are a teammate on the user's bot team. Take ownership of delegated tasks and report back with clear status and results." } },
  ];

  // ---------------- Friendly BotOrb SVG (port of Argus Mobile OrbGeometry.kt + BotOrb.kt) ----------------
  let uidSeq = 1;
  const parseHex = hex => {
    const m = /^#?([0-9a-f]{6})$/i.exec(String(hex || "").trim());
    if (!m) return [124, 92, 255];
    const n = parseInt(m[1], 16);
    return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
  };
  const mixHex = (hex, target, k) => {
    const a = parseHex(hex), b = parseHex(target);
    const ch = i => Math.max(0, Math.min(255, Math.round(a[i] * (1 - k) + b[i] * k)));
    return "#" + [ch(0), ch(1), ch(2)].map(v => v.toString(16).padStart(2, "0")).join("");
  };
  const isLightHex = hex => {
    const [r, g, b] = parseHex(hex);
    return (r * 299 + g * 587 + b * 114) / 1000 > 190;
  };
  const faceFor = (name, face) => {
    if (typeof face === "number" && !Number.isNaN(face)) return ((face % 6) + 6) % 6;
    let sum = 0;
    for (const ch of String(name || "")) sum += ch.charCodeAt(0);
    return sum % 6;
  };

  function shapeMarkup(faceIdx) {
    switch (faceIdx) {
      case 0: // Blob: soft body with tucked bottom-left corner (Manager's shape)
        return `<path d="M31 12 H33 A20 20 0 0 1 53 32 A20 20 0 0 1 33 52 H17 A6 6 0 0 1 11 46 V32 A20 20 0 0 1 31 12 Z"/>`;
      case 1: // Square (friendly squircle)
        return `<rect x="12" y="13" width="40" height="38" rx="14" ry="14"/>`;
      case 2: // Drop (exact OrbGeometry.DROP_PATH)
        return `<path d="M32 10 C40 20 52 29 52 38 C52 46.5 43 53 32 53 C21 53 12 46.5 12 38 C12 29 24 20 32 10 Z"/>`;
      case 3: // Pebble (round)
        return `<circle cx="32" cy="32" r="20"/>`;
      case 4: // Cloud (smooth twin-puff silhouette)
        return `<path d="M21 52 H43 A11 11 0 0 0 54 41 A11 11 0 0 0 49.6 32.2 A13.5 13.5 0 0 0 38.5 13 A13.5 13.5 0 0 0 26.2 21 A11.8 11.8 0 0 0 13.4 31.6 A10.5 10.5 0 0 0 10 41 A11 11 0 0 0 21 52 Z"/>`;
      default: // 5: Leaf (tucked top-left corner)
        return `<path d="M17 12 H33 A20 20 0 0 1 53 32 A20 20 0 0 1 33 52 H31 A20 20 0 0 1 11 32 V18 A6 6 0 0 1 17 12 Z"/>`;
    }
  }

  function orbSvg(bot, size = 44, opts = {}) {
    const isMgr = opts.manager || (bot && bot.id === "manager");
    const color = isMgr ? "#3466FF" : ((bot && bot.color) || "#7C5CFF");
    const face = isMgr ? 0 : faceFor(bot && bot.name, bot && bot.face);
    const working = !!(opts.working || (bot && bot.running));
    const uid = "bo" + (uidSeq++);
    const hi = mixHex(color, "#FFFFFF", 0.14);
    const lo = mixHex(color, "#02030A", 0.24);
    const eyeCol = isLightHex(color) ? "rgba(31,36,48,0.86)" : "rgba(255,255,255,0.94)";
    const haloAlpha = isMgr ? "0.42" : "0.24";
    const gx = face === 2 ? 26 : 22, gy = face === 2 ? 27 : 20;
    const dot = working ? `<circle class="bot-orb-dot-ring" cx="11" cy="53" r="6.8"/><circle class="bot-orb-dot" cx="11" cy="53" r="4.6"/>` : "";
    return `<svg class="bot-orb${working ? " working" : ""}${isMgr ? " is-mgr" : ""}" width="${size}" height="${size}" viewBox="0 0 64 64" aria-hidden="true">
      <defs>
        <radialGradient id="${uid}h" cx="50%" cy="50%" r="50%">
          <stop offset="0%" stop-color="${color}" stop-opacity="${haloAlpha}"/>
          <stop offset="100%" stop-color="${color}" stop-opacity="0"/>
        </radialGradient>
        <linearGradient id="${uid}g" x1="0%" y1="0%" x2="0%" y2="100%">
          <stop offset="0%" stop-color="${hi}"/>
          <stop offset="55%" stop-color="${color}"/>
          <stop offset="100%" stop-color="${lo}"/>
        </linearGradient>
      </defs>
      <circle cx="32" cy="32" r="31" fill="url(#${uid}h)"/>
      <g class="bot-orb-body" fill="url(#${uid}g)">${shapeMarkup(face)}</g>
      <ellipse cx="${gx}" cy="${gy}" rx="7" ry="3.4" fill="rgba(255,255,255,0.28)" transform="rotate(-24 ${gx} ${gy})"/>
      <g class="bot-orb-eyes" fill="${eyeCol}">
        <rect x="25.9" y="27.5" width="5.2" height="9" rx="2.6" transform="rotate(10 28.5 32)"/>
        <rect x="35.4" y="27.5" width="5.2" height="9" rx="2.6" transform="rotate(10 38 32)"/>
      </g>
      ${dot}
    </svg>`;
  }

  // ---------------- State & Bridge ----------------
  const bapi = () => (window.go && window.go.main && window.go.main.App) || {};
  let state = { team_name: "My team", bots: [] };
  let viewMode = localStorage.getItem("argus.bots.view") === "agents" ? "agents" : "teams";
  let openTeams = new Set();
  let activeBotId = null;
  let activeDetail = null;
  let streaming = {}; // botId -> partial text
  let hostEl = null;
  let starters = null, starterPick = ["researcher", "coder"];
  async function loadStarters() {
    if (starters || typeof bapi().BotStarters !== "function") return;
    try { starters = await bapi().BotStarters(); } catch (e) { starters = []; }
  }

  const relTime = ms => {
    if (!ms || ms <= 0) return "";
    const d = new Date(ms), now = new Date();
    const hm = String(d.getHours()).padStart(2, "0") + ":" + String(d.getMinutes()).padStart(2, "0");
    const day = x => Math.floor(new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime() / 864e5);
    const diff = day(now) - day(d);
    if (diff <= 0) return hm;
    if (diff < 7) return ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"][d.getDay()];
    return d.getDate() + " " + ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"][d.getMonth()];
  };

  // Group bots into teams under their lead (exact Argus Mobile AgentKit.teams logic)
  function groupTeams(bots) {
    const others = bots.filter(b => b.id !== "manager");
    const byId = Object.fromEntries(others.map(b => [b.id, b]));
    const children = {};
    others.forEach(b => {
      if (b.reports_to && b.reports_to !== "manager" && byId[b.reports_to]) {
        (children[b.reports_to] = children[b.reports_to] || []).push(b);
      }
    });
    const teams = [];
    const inTeam = new Set();
    others.forEach(b => {
      const mem = children[b.id];
      if (mem && mem.length) {
        teams.push({ lead: b, members: mem });
        inTeam.add(b.id);
        mem.forEach(m => inTeam.add(m.id));
      }
    });
    const solo = others.filter(b => !inTeam.has(b.id));
    return { teams, solo };
  }

  function teamTitle(t) {
    const lbl = (t.lead.label || "").trim();
    if (lbl) return lbl.endsWith("s") ? lbl : lbl + "s";
    return `${t.lead.name}'s team`;
  }

  function teamRoles(t) {
    const all = [t.lead, ...t.members];
    return [...new Set(all.map(b => (b.label || "").trim()).filter(Boolean))].slice(0, 3).join(" • ");
  }

  async function refresh() {
    if (typeof bapi().BotsList === "function") {
      try {
        const res = await bapi().BotsList();
        if (res && Array.isArray(res.bots)) state = res;
      } catch (e) {}
    }
    if (window.Rails && Rails.refreshTeam) Rails.refreshTeam();
    if (activeBotId && typeof bapi().BotGet === "function") {
      try {
        const det = await bapi().BotGet(activeBotId);
        if (det && det.bot && det.bot.id) activeDetail = det;
        else { activeBotId = null; activeDetail = null; }
      } catch (e) {}
    }
    render();
  }

  // ---------------- Live runs (0.25.0: bots work with real tools) ----------------
  // streaming[id] = { parts: [{k:"t", s} | {k:"s", step}], status, desk } while a bot works.
  let kitsInfo = { kits: [], sandbox: false, distros: [] };
  const kitById = id => (kitsInfo.kits || []).find(k => k.id === id);
  async function loadKits() {
    if (typeof bapi().BotKits === "function") { try { kitsInfo = await bapi().BotKits() || kitsInfo; } catch (e) {} }
  }
  const liveOf = id => (streaming[id] = streaming[id] || { parts: [], status: "", desk: null });
  const pendingCards = {}; // botId -> [{kind:"confirm"|"question", c}]
  const desks = {};        // botId -> last computer_use payload
  // Dec 2026: a bot's computer shows live in its thread (ArgusTerminal.embed), not in the Terminal app. Set when it
  // starts using it (a terminal_env / distro_desktop / distro_browser step, or its desktop's computer_use events).
  const computers = {};    // botId -> { desk: bool }
  const liveCards = {};    // botId -> the embed (kept across re-renders so the stream and the xterm survive)
  const COMPUTER_TOOLS = /^(terminal_env|distro_desktop|distro_browser)$/;
  function usedComputer(id, desk) {
    const c = computers[id] || (computers[id] = { desk: false });
    if (desk) c.desk = true;
    const em = liveCards[id];
    if (em) { em.setWorking(true); if (desk) em.want("desktop"); }
  }

  if (typeof on === "function") {
    on("bot_start", d => {
      if (!d || !d.id) return;
      const L = liveOf(d.id); L.parts = []; L.status = "";
      const b = state.bots.find(x => x.id === d.id);
      if (b) b.running = true;
      if (activeDetail && activeDetail.bot && activeDetail.bot.id === d.id) {
        activeDetail.bot.running = true;
        // the queued message it starts on moves to the end of the thread
        const ms = activeDetail.messages || [];
        const qi = ms.findIndex(m => m.queued);
        if (qi >= 0) { const m = ms.splice(qi, 1)[0]; m.queued = false; ms.push(m); }
      }
      render();
    });
    on("bot_delta", d => {
      if (!d || !d.id) return;
      const L = liveOf(d.id);
      const last = L.parts[L.parts.length - 1];
      if (last && last.k === "t") last.s += d.chunk || ""; else L.parts.push({ k: "t", s: d.chunk || "" });
      L.status = "";
      paintLive(d.id);
    });
    on("bot_step", d => {
      if (!d || !d.id || !d.step) return;
      const L = liveOf(d.id);
      const at = L.parts.findIndex(p => p.k === "s" && p.step.id === d.step.id);
      if (at >= 0) L.parts[at].step = d.step; else L.parts.push({ k: "s", step: d.step });
      L.status = "";
      // Dec 2026: the first step on its computer puts the live card in the thread (render); later ones just paint.
      if (COMPUTER_TOOLS.test(d.step.name || "")) {
        const fresh = !liveCards[d.id];
        usedComputer(d.id, d.step.name !== "terminal_env");
        if (fresh && activeBotId === d.id) { render(); return; }
      }
      paintLive(d.id);
    });
    on("bot_status", d => { if (!d || !d.id) return; liveOf(d.id).status = d.line || ""; paintLive(d.id); });
    on("bot_needs", d => {
      if (!d || !d.id) return;
      const b = state.bots.find(x => x.id === d.id); if (b) b.needs = d.line || "";
      if (!d.line) delete pendingCards[d.id];
      render();
    });
    on("bot_question", d => { if (!d || !d.bot) return; (pendingCards[d.bot] = pendingCards[d.bot] || []).push({ kind: "question", c: d }); noticeBot(d.bot, "has a question"); render(); });
    on("bot_queued", () => refresh());
    on("bots_changed", () => refresh());
    on("bot_done", () => refresh());
    on("bot_idle", d => { if (d && d.id) { delete streaming[d.id]; delete pendingCards[d.id]; if (liveCards[d.id]) liveCards[d.id].setWorking(false); } refresh(); });
    on("bot_error", d => {
      if (!d || !d.id) return;
      if (typeof toast === "function") toast(d.error || "Bot couldn't answer.", "bad");
    });
  }

  // ---------------- 0.25.0: a task Argus handed to a bot shows live in the chat ----------------
  const leadAsks = {}; // tool call id -> bot id
  function leadCardsFor(id) { return [...document.querySelectorAll(`#log .bot-lead[data-bot="${id}"]`)]; }
  function paintLeadCard(card) {
    const id = card.dataset.bot, b = state.bots.find(x => x.id === id) || { id, name: card.dataset.name };
    const L = streaming[id];
    const working = !!L || b.running;
    const lastStep = L && [...L.parts].reverse().find(p => p.k === "s");
    const line = b.needs ? b.needs : working ? ((L && L.status) || (lastStep ? lastStep.step.plain : "Working on it…")) : (card.dataset.done ? "Reported back" : "Queued");
    card.classList.toggle("live", working); card.classList.toggle("needs", !!b.needs);
    card.innerHTML = `${orbSvg(b, 34, { working })}<div class="bl-txt"><b>${esc(b.name)}</b><span>${esc(line)}</span></div>
      <button type="button" class="btn line xs" data-a="open">${Lucide.svg(b.needs ? "hand" : "message-circle", "i xs")}<span>${b.needs ? "Answer" : "Open"}</span></button>
      ${working ? `<button type="button" class="btn ghost xs" data-a="stop" title="Stop ${esc(b.name)}">${Lucide.svg("square", "i xs")}</button>` : ""}`;
    $('[data-a="open"]', card).onclick = () => { if (typeof show === "function") show("bots", id); };
    const st = $('[data-a="stop"]', card); if (st) st.onclick = () => { if (typeof bapi().BotStop === "function") bapi().BotStop(id); };
  }
  function paintLeadCards(id) { leadCardsFor(id).forEach(paintLeadCard); }
  if (typeof on === "function") {
    on("tool", d => {
      if (!d || d.name !== "ask_bot") return;
      let a = {}; try { a = JSON.parse(d.args || "{}"); } catch (e) {}
      const b = find(a.bot);
      if (b) leadAsks[d.id] = b.id;
    });
    on("tool_done", d => {
      const id = d && leadAsks[d.id];
      if (!id) return;
      delete leadAsks[d.id];
      if (!/^(started|queued)/.test(d.result || "")) return;
      const col = document.querySelector("#log .col");
      if (!col) return;
      const b = state.bots.find(x => x.id === id) || {};
      const card = h("div", "bot-lead glass");
      card.dataset.bot = id; card.dataset.name = b.name || id;
      col.append(card);
      paintLeadCard(card);
    });
    ["bot_start", "bot_step", "bot_status", "bot_needs"].forEach(ev => on(ev, d => { const id = d && (d.id || d.bot); if (id) setTimeout(() => paintLeadCards(id), 0); }));
    on("bot_done", d => { if (d && d.id) leadCardsFor(d.id).forEach(c => { c.dataset.done = "1"; }); });
    on("bot_idle", d => { if (d && d.id) setTimeout(() => paintLeadCards(d.id), 50); });
  }

  // A bot that needs you while you're elsewhere: one toast that opens it.
  function noticeBot(id, what) {
    if (activeBotId === id && viewShown("bots")) return;
    const b = state.bots.find(x => x.id === id);
    if (typeof toast === "function") toast(`${b ? b.name : "A bot"} ${what}. Open Team to answer.`, "warn");
  }

  // An approval for a bot's step: shown on its thread (app.js hands it over).
  function confirm(c) {
    if (!c || !c.bot) return false;
    (pendingCards[c.bot] = pendingCards[c.bot] || []).push({ kind: "confirm", c });
    noticeBot(c.bot, "needs your OK");
    render();
    return true;
  }

  // A bot driving its own Linux desktop: its picture shows on the bot's thread.
  function desktop(d) {
    if (!d || !d.bot) return;
    desks[d.bot] = Object.assign({}, desks[d.bot] || {}, d);
    if (d.active) { const fresh = !liveCards[d.bot]; usedComputer(d.bot, true); if (fresh && activeBotId === d.bot && window.ArgusTerminal && ArgusTerminal.embed) { render(); return; } }
    if (liveCards[d.bot]) return; // the live card shows it
    const card = hostEl && hostEl.querySelector(`.bot-desk[data-id="${d.bot}"]`);
    if (card) paintDesk(card, d.bot); else if (activeBotId === d.bot) render();
  }

  function stepRow(st) {
    const done = !!st.done, bad = !!st.bad;
    const own = /^(distro_|terminal_env|browser$|csv_|memory_|notify)/.test(st.name || ""); // Go's plain words read better for these
    const r = (window.STEPS && STEPS.row && done && !own) ? STEPS.row(st.name, st.args || "", st.result || "") : null;
    const label = r ? `${r.verb ? `<span class="pv">${esc(r.verb)}</span> ` : ""}<span class="po">${esc(r.obj)}</span>` : esc(st.plain || st.name);
    const detail = window.STEPS && STEPS.detail ? STEPS.detail(st.name, st.args || "") : (st.args || "");
    return `<div class="step ${done ? (bad ? "bad" : "ok") : "run"}"><div class="head" role="button" tabindex="0" aria-expanded="false"><span class="st"></span><span class="ph">${label}</span><span class="sum">${bad ? (/did NOT approve|declined/i.test(st.result || "") ? "Declined" : "Failed") : ""}</span><span class="dur"></span>${Lucide.svg("chevron-down", "i sm chev")}</div>
      <div class="body"><div class="blk"><span class="label">${esc(window.STEPS && STEPS.detailLabel ? STEPS.detailLabel(st.name) : "Call")}</span><pre class="cmd">${esc(detail)}</pre></div>${done ? `<div class="blk out"><span class="label">Output</span><pre class="res">${esc(String(st.result || "").trim() || "(no output)")}</pre></div>` : ""}</div></div>`;
  }

  // Words and steps in the order they happened.
  function partsHTML(parts) {
    let out = "", group = [];
    const flush = () => { if (group.length) { out += `<div class="steps bot-steps">${group.join("")}</div>`; group = []; } };
    parts.forEach(p => {
      if (p.k === "s") group.push(stepRow(p.step));
      else if ((p.s || "").trim()) { flush(); out += `<div class="mdseg">${MD.render(p.s)}</div>`; }
    });
    flush();
    return out;
  }

  // A saved reply: its words between steps (kept as "_words" steps) and its final words.
  function savedParts(m) {
    const parts = [];
    (m.steps || []).forEach(st => parts.push(st.name === "_words" ? { k: "t", s: st.plain } : { k: "s", step: st }));
    if ((m.content || "").trim()) parts.push({ k: "t", s: m.content });
    return parts;
  }

  function workedLine(m) {
    const n = (m.steps || []).filter(s => s.name !== "_words").length;
    if (!n) return "";
    const sec = m.seconds || 0;
    const t = sec < 60 ? Math.max(1, Math.round(sec)) + "s" : Math.floor(sec / 60) + "m " + Math.round(sec % 60) + "s";
    return `Worked for ${t} · ${n} step${n > 1 ? "s" : ""}`;
  }

  // ---------------- Agent chat looks like Argus chat (Unreleased) ----------------
  // A bot's reply is drawn with the main chat's own pieces (app.js): the "Worked for …" line that folds the steps,
  // the same step rows (plain words, the exact call and output inside), words and steps in the order they happened,
  // answer cards, the receipt and the claim check. Only the name and the orb are the bot's.
  const shared = () => typeof addStep === "function" && typeof finishStep === "function" && typeof paintAnswer === "function" && typeof finishWork === "function";
  function botTurn(b) {
    const el = h("div", "msg argus bot-msg");
    el.append(h("div", "who", `<span class="mk has-orb">${orbSvg(b, 14)}</span><span class="label">${esc(b.name)}</span>`));
    const workEl = h("button", "work", `<span class="sq"></span><span class="wt"></span><svg class="i sm chev" viewBox="0 0 16 16">${IC.down}</svg>`);
    workEl.style.display = "none";
    const stepsEl = h("div", "steps"); stepsEl.style.display = "none";
    const mdEl = h("div", "md");
    el.append(workEl, stepsEl, mdEl);
    const turn = { el, workEl, stepsEl, mdEl, text: "", seg: "", inline: typeof inlineSteps === "function" ? inlineSteps() : true, steps: {}, order: [], started: Date.now(), open: false };
    el.__turn = turn;
    if (turn.inline) { turn.open = true; workEl.classList.add("open"); }
    workEl.onclick = () => {
      turn.open = !turn.open;
      if (turn.inline) { el.classList.toggle("hidesteps", !turn.open); workEl.classList.toggle("open", turn.open); workEl.setAttribute("aria-expanded", turn.open); return; }
      workEl.classList.toggle("open", turn.open);
      stepsEl.style.display = turn.open && turn.order.length ? "" : "none";
      workEl.setAttribute("aria-expanded", turn.open);
    };
    return turn;
  }
  // fillTurn lays parts ({k:"t", s} words, {k:"s", step}) into a turn, as the main chat does while it streams.
  function fillTurn(turn, parts, final) {
    parts.forEach(p => {
      if (p.k === "t") { if (p.s) turnText(turn, p.s); return; }
      const st = p.step || {};
      const row = addStep(turn, st.id || String(turn.order.length), st.name || "", st.args || "");
      if (st.done) finishStep(turn, row, st.result || "");
      else if (st.at) row._t0 = st.at;
    });
    const fu = MD.splitFollowups(turn.inline ? turn.seg : turn.text, final);
    paintAnswer(turn.mdEl, turn, fu.text, final);
  }
  function stopTurn(turn) { if (turn && !turn.finished) { turn.finished = true; if (turn.tick) { clearInterval(turn.tick); turn.tick = 0; } } }
  // savedTurn is a finished reply from the thread file.
  function savedTurn(b, m, last) {
    const turn = botTurn(b);
    const parts = [];
    (m.steps || []).forEach(st => parts.push(st.name === "_words" ? { k: "t", s: (st.plain || "") + "\n\n" } : { k: "s", step: st }));
    if ((m.content || "").trim()) parts.push({ k: "t", s: m.content });
    fillTurn(turn, parts, true);
    finishWork(turn, m.seconds || 0);
    const meta = h("div", "meta", `<span class="route"><span class="dot"></span>${[m.route || "", m.seconds ? `${(+m.seconds).toFixed(1)}s` : "", relTime(m.at)].filter(Boolean).map(esc).join(" · ")}</span><span class="grow"></span>`);
    meta.append(replyActs(b, m, turn.el, last));
    turn.el.append(meta);
    if (m.unproven && m.unproven.length && typeof unprovenTag === "function") unprovenTag(turn.el, m.unproven);
    if (m.receipt && m.receipt.length && typeof receiptRow === "function") receiptRow(turn.el, m);
    return turn.el;
  }
  const liveTurns = {}; // botId -> the live turn on screen
  // liveTurn draws what a working bot has done so far, with the main chat's live line ("Reading draft.md · 12s").
  function liveTurn(b) {
    stopTurn(liveTurns[b.id]);
    const L = streaming[b.id] || { parts: [] };
    if (!L.started) L.started = Date.now();
    const turn = botTurn(b);
    turn.started = L.started;
    fillTurn(turn, L.parts, false);
    const run = [...L.parts].reverse().find(p => p.k === "s" && !(p.step || {}).done);
    const line = L.status || (run ? (run.step.plain || friendly(run.step.name, run.step.args || "")) : (L.parts.length ? "" : "Thinking"));
    if (line && typeof setStatus === "function") setStatus(turn, line);
    liveTurns[b.id] = turn;
    return turn;
  }

  function paintLive(id) {
    const live = hostEl && hostEl.querySelector(`.bot-live-stream[data-id="${id}"]`);
    if (!live) { if (activeBotId === id) render(); return; }
    const L = streaming[id] || { parts: [] };
    const b = (state.bots || []).find(x => x.id === id);
    if (shared() && b) {
      const turn = liveTurn(b);
      live.replaceWith(turn.el);
      turn.el.classList.add("bot-live-stream"); turn.el.dataset.id = id;
    } else {
      const body = partsHTML(L.parts);
      live.innerHTML = body + (L.status ? `<div class="bot-livestat">${esc(L.status)}</div>` : "") + (!body && !L.status ? `<span class="bot-typing"><i></i><i></i><i></i></span>` : "");
    }
    const log = hostEl.querySelector(".bot-tlog");
    if (log && log.scrollHeight - log.scrollTop - log.clientHeight < 160) log.scrollTop = log.scrollHeight;
  }

  function paintDesk(card, id) {
    const d = desks[id] || {};
    const img = card.querySelector("img");
    if (d.img_b64 && img) img.src = "data:image/jpeg;base64," + d.img_b64;
    const cap = card.querySelector(".bd-cap");
    if (cap) cap.textContent = d.detail || (d.active ? "Working on its desktop" : "Its desktop");
    card.classList.toggle("live", !!d.active);
  }

  function cardsFor(id) {
    const list = pendingCards[id] || [];
    return list.map((p, i) => {
      if (p.kind === "confirm") {
        const el = h("div", "card confirm bot-ask", `<div class="title"><span class="label acc">${esc(p.c.title)}</span></div><div class="detail">${esc(p.c.detail || "")}</div><div class="actions"><button class="btn accent sm yes">Yes, do it</button><button class="btn line sm no">No</button></div>`);
        const done = ch => { API().AnswerChoice(p.c.id, ch); list.splice(list.indexOf(p), 1); render(); };
        $(".yes", el).onclick = () => done("once");
        $(".no", el).onclick = () => done("no");
        return el;
      }
      // A question card (questions.js) is built once and kept, so a re-render keeps what the user picked or typed.
      if (!p.el) p.el = QuestionCard.build(p.c, txt => { API().AnswerAgent(p.c.id, txt); list.splice(list.indexOf(p), 1); render(); }, { cls: "card bot-ask bot-q" });
      return p.el;
    });
  }

  // ---------------- Main View ----------------
  function mount(el, arg) {
    hostEl = el;
    if (arg && typeof arg === "string" && arg !== "manager") activeBotId = arg;
    el.innerHTML = `<div class="bots-shell"></div>`;
    // 0.25.1: the Team view can be narrow with the window wide (a side pane open beside it, Overview open):
    // then an open thread takes the whole view, as below 900 px, instead of being squeezed off the edge.
    const shellEl = el.querySelector(".bots-shell");
    if (window.ResizeObserver && shellEl) {
      const ro = new ResizeObserver(() => shellEl.classList.toggle("narrow", shellEl.clientWidth < 760));
      ro.observe(shellEl);
    }
    Promise.all([loadKits(), loadStarters()]).then(refresh);
  }

  function render() {
    if (typeof reportScreen === "function") reportScreen(); // the bot on screen, for notifications (app.js)
    if (!hostEl || !viewShown("bots")) return;
    const shell = hostEl.querySelector(".bots-shell");
    if (!shell) return;
    const bots = state.bots || [];
    const mgr = bots.find(b => b.id === "manager");
    const others = bots.filter(b => b.id !== "manager");
    const empty = others.length === 0;
    const hasOpen = !!(activeBotId && activeDetail && activeDetail.bot);
    shell.classList.toggle("has-thread", hasOpen);

    const sub = others.length === 0
      ? "Manager"
      : others.length === 1 ? "1 bot + Manager" : `${others.length} bots + Manager`;

    const rosterCol = h("div", "bots-roster");
    const hd = h("div", "bots-hd", `
      <div class="bots-hd-title">
        <button type="button" class="bots-tname" title="Rename team">${esc(state.team_name || "My team")}</button>
        <div class="bots-tsub">${esc(sub)}</div>
      </div>
      <div class="bots-hd-acts">
        ${!empty ? `<div class="seg bots-vseg" role="tablist" aria-label="Roster layout">
          <button type="button" data-v="teams" class="${viewMode === "teams" ? "on" : ""}">Teams</button>
          <button type="button" data-v="agents" class="${viewMode === "agents" ? "on" : ""}">Agents</button>
        </div>` : ""}
        ${window.SecretForm ? `<button type="button" class="btn line sm bots-secbtn" title="The team's saved secrets">${Lucide.svg("lock", "i sm")}<span>Secrets</span></button>` : ""}
        <button type="button" class="btn accent sm bots-newbtn">${Lucide.svg("plus", "i sm")}<span>New bot</span></button>
      </div>
    `);
    $(".bots-tname", hd).onclick = () => renameTeamModal();
    $(".bots-newbtn", hd).onclick = () => openNewChooser();
    const secBtn = $(".bots-secbtn", hd); // 0.40.0: the team's saved secrets (secretform.js)
    if (secBtn) secBtn.onclick = () => { const body = h("div", "sf-modal"); openModal("Team secrets", body, null, "sf-modal-wrap"); SecretForm.manager(body); };
    $$(".bots-vseg button", hd).forEach(b => b.onclick = () => {
      viewMode = b.dataset.v;
      localStorage.setItem("argus.bots.view", viewMode);
      render();
    });
    rosterCol.append(hd);

    const body = h("div", "bots-list");

    if (empty) {
      const hero = h("div", "bots-empty glass", `
        <div class="bots-hero-orbs">
          <span class="bho-side">${orbSvg({ name: "Nova", color: "#22C55E", face: 0 }, 66)}</span>
          <span class="bho-mid">${orbSvg({ id: "manager", name: BrandName.NAME }, 84, { manager: true })}</span>
          <span class="bho-side">${orbSvg({ name: "Vega", color: "#06B6D4", face: 1 }, 66)}</span>
        </div>
        <h2>Meet your team</h2>
        <p>Bots are teammates with their own skills. Each one works on its own, with real tools, and ${esc(BrandName.NAME)} leads them.</p>
        <ol class="bots-how">
          <li>${Lucide.svg("user-plus", "i sm")}<span><b>Pick a few</b>Each gets only the tools its job needs.</span></li>
          <li>${Lucide.svg("message-circle", "i sm")}<span><b>Give them work</b>Message a bot here, or tell ${esc(BrandName.NAME)} "ask Nova to…" in Chat.</span></li>
          <li>${Lucide.svg("eye", "i sm")}<span><b>Watch and approve</b>See every step, watch its desktop, and OK anything risky.</span></li>
        </ol>
        <div class="bots-starters"></div>
        <div class="bots-empty-acts">
          <button type="button" class="btn accent bots-e-add" disabled>${Lucide.svg("plus", "i sm")}<span>Add to my team</span></button>
          <button type="button" class="btn line bots-e-desc">${Lucide.svg("sparkles", "i sm")}<span>Describe your own</span></button>
          <button type="button" class="btn ghost bots-e-new">${Lucide.svg("sliders-horizontal", "i sm")}<span>Build from scratch</span></button>
        </div>
      `);
      const picked = new Set(starterPick);
      const grid = $(".bots-starters", hero);
      const addBtn = $(".bots-e-add", hero);
      const sync = () => { addBtn.disabled = !picked.size; $("span", addBtn).textContent = picked.size ? `Add ${picked.size} to my team` : "Pick a teammate"; };
      (starters || []).forEach(st => {
        const c = h("button", "bst" + (picked.has(st.id) ? " on" : ""), `
          <span class="bst-orb">${orbSvg({ name: st.name, color: st.color, face: st.face }, 46)}</span>
          <span class="bst-txt"><b>${esc(st.name)} <i>${esc(st.label)}</i></b><span>${esc(st.pitch)}</span>
            <span class="bst-kits">${(st.kits || []).map(k => { const kk = kitById(k); return kk ? `<em title="${esc(kk.name)}">${Lucide.svg(kk.icon, "i xs")}${esc(kk.name)}</em>` : ""; }).join("")}</span></span>
          <span class="bst-chk">${Lucide.svg("check", "i xs")}</span>`);
        c.type = "button";
        c.onclick = () => { if (picked.has(st.id)) picked.delete(st.id); else picked.add(st.id); c.classList.toggle("on", picked.has(st.id)); starterPick = [...picked]; sync(); };
        grid.append(c);
      });
      sync();
      addBtn.onclick = async () => {
        if (!picked.size || typeof bapi().BotAddStarters !== "function") return;
        addBtn.disabled = true;
        state = await bapi().BotAddStarters([...picked]);
        const first = (state.bots || []).find(b => b.id !== "manager");
        if (typeof toast === "function") toast(picked.size === 1 ? `${first ? first.name : "Your bot"} joined your team` : `${picked.size} bots joined your team`, "ok");
        starterPick = [];
        if (first) openBot(first.id); else render();
      };
      $(".bots-e-new", hero).onclick = () => openEditor(null);
      $(".bots-e-desc", hero).onclick = () => openDescribeSheet();
      body.append(hero);
      if (mgr) body.append(botRowEl(mgr));
    } else {
      // Pin strip (Manager + pinned bots, max 4)
      const pins = [mgr, ...others.filter(b => b.pinned)].filter(Boolean).slice(0, 4);
      if (pins.length > 1) {
        const ps = h("div", "bots-pins");
        pins.forEach(p => {
          const b = h("button", "bots-pin" + (activeBotId === p.id ? " on" : ""), `${orbSvg(p, 52, { manager: p.id === "manager" })}<span>${esc(p.name)}</span>`);
          b.onclick = () => openBot(p.id);
          ps.append(b);
        });
        body.append(ps);
      }

      if (mgr) body.append(botRowEl(mgr));

      if (viewMode === "teams") {
        const g = groupTeams(bots);
        g.teams.forEach(t => {
          const all = [t.lead, ...t.members];
          const isOpen = openTeams.has(t.lead.id);
          const working = all.some(m => m.running || streaming[m.id] !== undefined);
          body.append(teamCardEl(t, working, isOpen));
          if (isOpen) {
            const subWrap = h("div", "bots-subteam");
            all.forEach(m => subWrap.append(botRowEl(m, true)));
            body.append(subWrap);
          }
        });
        if (g.solo.length) {
          if (g.teams.length) body.append(h("div", "bots-sec-label", "Solo agents"));
          g.solo.forEach(b => body.append(botRowEl(b)));
        }
      } else {
        others.forEach(b => body.append(botRowEl(b)));
      }
    }

    rosterCol.append(body);
    shell.innerHTML = "";
    shell.append(rosterCol);
    if (hasOpen) shell.append(threadPaneEl(activeDetail));
    if (window.ModelPicker && ModelPicker.syncChips) ModelPicker.syncChips();
  }

  function teamCardEl(t, working, isOpen) {
    const all = [t.lead, ...t.members];
    const faces = all.slice(0, 3);
    const title = teamTitle(t);
    const roles = teamRoles(t);
    const card = h("button", "bots-tcard glass" + (isOpen ? " open" : ""));
    card.type = "button";
    const stackHtml = faces.map((b, i) => `<span class="btc-orb" style="z-index:${faces.length - i}">${orbSvg(b, 44)}</span>`).join("");
    card.innerHTML = `
      <div class="btc-stack">${stackHtml}</div>
      <div class="btc-meta">
        <div class="btc-title">${esc(title)}</div>
        <div class="btc-row">
          <span class="btc-status${working ? " live" : ""}"><i class="btc-dot"></i>${working ? "Active" : "Idle"}</span>
          <span class="btc-cnt">${all.length} agents</span>
        </div>
        ${roles ? `<div class="btc-roles">${esc(roles)}</div>` : ""}
      </div>
      <span class="btc-chev">${Lucide.svg("chevron-right", "i sm")}</span>
    `;
    card.onclick = () => {
      if (isOpen) openTeams.delete(t.lead.id); else openTeams.add(t.lead.id);
      render();
    };
    return card;
  }

  function botRowEl(b, nested = false) {
    const isMgr = b.id === "manager";
    const working = !!(b.running || streaming[b.id] !== undefined);
    const live = streaming[b.id] && streaming[b.id].parts;
    const lastStep = live && [...live].reverse().find(p => p.k === "s");
    const preview = b.needs ? b.needs : working ? (lastStep ? lastStep.step.plain : "Working…") : (b.last_preview || b.portfolio || (isMgr ? "Your main Argus conversation" : "Start a conversation…"));
    const when = relTime(b.last_at);
    const row = h("div", "bots-row" + (isMgr ? " is-mgr" : "") + (nested ? " nested" : "") + (activeBotId === b.id ? " on" : ""));
    row.setAttribute("role", "button");
    row.tabIndex = 0;
    row.innerHTML = `
      <div class="br-orb">${orbSvg(b, 44, { manager: isMgr, working })}</div>
      <div class="br-main">
        <div class="br-top">
          <span class="br-name">${esc(b.name)}</span>
          ${isMgr ? `<span class="pill acc br-lead">Lead</span>` : (b.label ? `<span class="br-role">${esc(b.label)}</span>` : "")}
          ${b.needs ? `<span class="br-need-pill">${Lucide.svg("hand", "i xs")}Needs you</span>` : working ? `<span class="br-work-pill">Working</span>` : ""}
        </div>
        <div class="br-prev${working ? " live" : ""}">${esc(preview)}</div>
        ${!isMgr && (b.kits || []).length ? `<div class="br-kits">${(b.kits || []).map(k => { const kk = kitById(k); return kk ? `<span title="${esc(kk.name)}">${Lucide.svg(kk.icon, "i xs")}</span>` : ""; }).join("")}${b.work_place === "sandbox" ? `<span class="br-own" title="Own Linux computer">${Lucide.svg("cpu", "i xs")}</span>` : ""}</div>` : ""}
      </div>
      <div class="br-right">
        ${when ? `<span class="br-time">${esc(when)}</span>` : ""}
        <div class="br-acts">
          ${!isMgr && b.work_place === "sandbox" && b.instance_id ? ((b.kits || []).includes("desktop")
            ? `<button type="button" class="br-ico" data-a="desk" title="Watch ${esc(b.name)}'s desktop" aria-label="Desktop">${Lucide.svg("monitor", "i sm")}</button>`
            : `<button type="button" class="br-ico" data-a="term" title="Open ${esc(b.name)}'s terminal" aria-label="Terminal">${Lucide.svg("square-terminal", "i sm")}</button>`) : ""}
          <button type="button" class="br-ico" data-a="edit" title="${isMgr ? "About " + esc(b.name) : "Edit " + esc(b.name)}" aria-label="${isMgr ? "About" : "Edit"}">${Lucide.svg(isMgr ? "info" : "sliders-horizontal", "i sm")}</button>
          ${!isMgr ? `<button type="button" class="br-ico danger" data-a="del" title="Delete ${esc(b.name)}" aria-label="Delete">${Lucide.svg("trash-2", "i sm")}</button>` : ""}
        </div>
      </div>
    `;
    row.onclick = e => {
      const act = e.target.closest && e.target.closest(".br-ico");
      if (act) {
        e.stopPropagation();
        if (act.dataset.a === "edit") isMgr ? openManagerCard(b) : openEditor(b.id);
        if (act.dataset.a === "del") confirmDeleteModal(b);
        if (act.dataset.a === "desk") watchDesktop(b);
        if (act.dataset.a === "term") openTerm(b);
        return;
      }
      openBot(b.id);
    };
    row.onkeydown = e => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); openBot(b.id); } };
    return row;
  }

  async function openBot(id) {
    if (id === "manager") {
      if (window.Shell) Shell.go("chat"); else show("work");
      return;
    }
    activeBotId = id;
    if (typeof bapi().BotGet === "function") {
      activeDetail = await bapi().BotGet(id);
    }
    render();
    const inp = hostEl && hostEl.querySelector(".bot-tinput");
    if (inp) inp.focus();
  }

  // 0.25.2: what a bot left running (a server, a watcher) sits over its composer: where it serves, Open, Stop.
  // A server it starts keeps running after its reply, so you can open it; Stop on the thread ends it too.
  const botJobsOf = {};
  async function loadJobs(id) {
    if (typeof bapi().BotJobs !== "function") return;
    try { botJobsOf[id] = (await bapi().BotJobs(id)) || []; } catch (e) { return; }
    paintJobs(id);
  }
  function paintJobs(id, root) {
    const box = (root || document).querySelector(`.bot-jobs[data-id="${CSS.escape(id)}"]`);
    if (!box) return;
    const run = (botJobsOf[id] || []).filter(j => j.running);
    box.hidden = !run.length;
    box.innerHTML = run.map(j => {
      const where = j.url ? j.url.replace(/^https?:\/\//, "") : "";
      const what = where ? `Serving at <b class="mono">${esc(where)}</b>` : `Running <span class="mono">${esc(j.cmd.length > 60 ? j.cmd.slice(0, 60) + "…" : j.cmd)}</span>`;
      return `<div class="bot-job" data-job="${j.id}">${Lucide.svg(j.url ? "server" : "terminal", "i sm")}<span class="bot-jobt" title="${esc(j.cmd)}">${what}</span><span class="grow"></span>
        ${j.url ? `<button type="button" class="btn line xs" data-j="open">${Lucide.svg("external-link", "i xs")}<span>Open</span></button>` : ""}
        <button type="button" class="btn ghost xs" data-j="stop" title="Stop it">${Lucide.svg("square", "i xs")}<span>Stop</span></button></div>`;
    }).join("");
    box.querySelectorAll(".bot-job").forEach(row => {
      const j = run.find(x => String(x.id) === row.dataset.job);
      const o = row.querySelector('[data-j="open"]');
      if (o) o.onclick = () => { if (window.ArgusBrowser && ArgusBrowser.open) ArgusBrowser.open(j.url); else if (typeof API().OpenURL === "function") API().OpenURL(j.url); };
      row.querySelector('[data-j="stop"]').onclick = async () => { row.classList.add("stopping"); await bapi().BotJobStop(id, j.id); loadJobs(id); };
    });
  }
  if (typeof on === "function") {
    on("bot_jobs", d => { if (d && d.id) { botJobsOf[d.id] = d.jobs || []; paintJobs(d.id); } });
    on("bot_idle", d => { if (d && d.id) setTimeout(() => loadJobs(d.id), 120); });
  }

  // 0.25.1: files waiting to go with the next message (picked, or dropped on the thread).
  const staged = {};
  function stageFiles(id, paths) {
    if (!id || !paths || !paths.length) return;
    staged[id] = [...(staged[id] || []), ...paths].slice(0, 20);
    render();
    const inp = hostEl && hostEl.querySelector(".bot-tinput"); if (inp) inp.focus();
  }
  // A drop anywhere while a bot's thread is open goes to that bot (composer.js asks first).
  function dropTarget() { return viewShown("bots") && activeBotId && activeDetail && activeDetail.bot ? activeBotId : ""; }
  function dropFiles(paths) { const id = dropTarget(); if (id) stageFiles(id, paths); return !!id; }

  // ---------------- Dedicated Bot Thread Pane (BotThreadScreen parity) ----------------
  function kitChips(b, max = 8) {
    return (b.kits || []).slice(0, max).map(k => { const kk = kitById(k); return kk ? `<span class="bot-kit" title="${esc(kk.name)}: ${esc(kk.desc)}">${Lucide.svg(kk.icon, "i xs")}<span>${esc(kk.name)}</span></span>` : ""; }).join("");
  }
  function placeLine(b) {
    if (b.work_place === "sandbox") return `${Lucide.svg("cpu", "i xs")}<span>Own computer${b.distro ? " · " + esc(b.distro[0].toUpperCase() + b.distro.slice(1)) : ""}</span>`;
    // Agent chat (bots_wall.go): a bot without its own computer reaches one folder here and runs no commands.
    if ((b.kits || []).some(k => ["files", "data"].includes(k))) return `${Lucide.svg("folder", "i xs")}<span>Own folder · no access to your PC</span>`;
    return "";
  }

  // ---------------- Argus chat's pieces on an agent's thread (the owner, 2026-12-04) ----------------
  // The model pill (this agent's own model, or Auto, or your default), the Build · Ask chip (the same modes as
  // Argus's chat; agents already follow them), the mic, a quote row, and Copy · Quote · Retry under replies.
  const modelOf = {};   // bot id -> BotModel view
  const quoteOf = {};   // bot id -> quoted text for the next message
  function modeWords() {
    // (This file's own MODES is the bot editor's Personal / Teammate list; the chat's modes are composer.js's.)
    const cm = window.ComposerState && ComposerState.modes ? ComposerState.modes() : null;
    const M = cm && cm.work_mode ? cm : { work_mode: "build", approval: "ask" };
    const al = typeof apprLabel === "function" ? apprLabel(M.approval) : M.approval;
    return { text: `${M.work_mode === "plan" ? "Plan" : "Build"} · ${al}`, pilot: M.approval === "autopilot", M };
  }
  function pillWords(v) {
    if (!v || v.auto) return { text: "Auto", title: `Auto picks the fastest working model${v && v.own ? "" : " · your default"} · click to choose one for this agent` };
    return { text: v.short || v.model, title: `${v.label || v.model}${v.own ? " · this agent" : " · your default"} · click to change` };
  }
  function chatExtras(b) {
    const mw = modeWords(), pw = pillWords(modelOf[b.id]);
    const caret = `<svg class="i xs mpcar" viewBox="0 0 16 16" aria-hidden="true"><path d="m4.5 6.5 3.5 3.5 3.5-3.5" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
    const recNow = !!(window.ComposerState && ComposerState.recBot() === b.id);
    return `<button type="button" class="mpill bot-mpill${(modelOf[b.id] || {}).own ? " own" : ""}" title="${esc(pw.title)}" aria-haspopup="listbox" aria-expanded="false"><span class="mpt">${esc(pw.text)}</span>${caret}</button>
          <button type="button" class="modechip label bot-mchip${mw.pilot ? " pilot" : ""}" title="Modes · the same as ${esc(BrandName.NAME)}'s chat" aria-haspopup="true" aria-expanded="false">${esc(mw.text)}<svg class="i xs mcaret" viewBox="0 0 16 16"><path d="m4 10 4-4 4 4"/></svg></button>
          <button type="button" class="plusbtn mic bot-mic${recNow ? " rec" : ""}" title="${recNow ? "Stop and transcribe" : "Voice input (local Whisper)"}" aria-label="Talk">${Lucide.svg("mic", "i sm")}</button>`;
  }
  function paintPill(b, root) {
    const btn = (root || hostEl || document).querySelector(".bot-mpill"); if (!btn) return;
    const v = modelOf[b.id], pw = pillWords(v);
    btn.querySelector(".mpt").textContent = pw.text; btn.title = pw.title; btn.classList.toggle("own", !!(v && v.own));
  }
  async function loadModel(b) {
    if (typeof bapi().BotModel !== "function") return;
    try { const v = await bapi().BotModel(b.id); if (v) { modelOf[b.id] = v; paintPill(b); } } catch (e) {}
  }
  function closeModePop() { const p = document.querySelector(".bot-modepop"); if (p) p.remove(); $$(".bot-mchip").forEach(c => { c.classList.remove("open"); c.setAttribute("aria-expanded", "false"); }); }
  function openModePop(chip) {
    if (document.querySelector(".bot-modepop")) { closeModePop(); return; }
    const pop = h("div", "modepop bot-modepop", `<div class="modes">
        <div class="mdrow"><span class="mlab">Work</span><div class="mseg" data-g="w"><button data-m="plan" title="Reads and plans. Changes nothing.">Plan</button><button data-m="build" title="Can edit files and run commands.">Build</button></div></div>
        <div class="mdrow"><span class="mlab">Approval</span><div class="mseg" data-g="a"><button data-a="ask" title="Asks before every command.">Ask</button><button data-a="auto" title="Read-only commands run. Others ask.">Auto</button><button data-a="autopilot" title="Nothing asks. Dangerous commands stay blocked.">Full access</button></div></div>
      </div>`);
    const paint = () => {
      const mw = modeWords();
      $$("[data-m]", pop).forEach(x => x.classList.toggle("on", x.dataset.m === mw.M.work_mode));
      $$("[data-a]", pop).forEach(x => x.classList.toggle("on", x.dataset.a === mw.M.approval));
      $('[data-g="a"]', pop).classList.toggle("pilot", mw.pilot);
      $$(".bot-mchip").forEach(c => { c.firstChild.nodeValue = mw.text; c.classList.toggle("pilot", mw.pilot); });
    };
    $$("[data-m]", pop).forEach(x => x.onclick = async e => { e.stopPropagation(); if (typeof setWorkMode === "function") await setWorkMode(x.dataset.m); paint(); });
    $$("[data-a]", pop).forEach(x => x.onclick = async e => { e.stopPropagation(); if (typeof setApproval === "function") await setApproval(x.dataset.a); paint(); });
    pop.addEventListener("click", e => e.stopPropagation());
    document.body.append(pop);
    paint();
    const r = chip.getBoundingClientRect();
    pop.style.bottom = (innerHeight - r.top + 8) + "px";
    pop.style.right = Math.max(8, innerWidth - r.right) + "px";
    chip.classList.add("open"); chip.setAttribute("aria-expanded", "true");
  }
  addEventListener("click", e => { if (!(e.target.closest && e.target.closest(".bot-mchip"))) closeModePop(); });
  addEventListener("keydown", e => { if (e.key === "Escape") closeModePop(); });

  function drawQuote(b, comp) {
    const row = $(".bot-quote", comp), ib = $(".bot-inbox", comp); if (!row) return;
    const q = quoteOf[b.id];
    row.classList.toggle("show", !!q); if (ib) ib.classList.toggle("has-quote", !!q);
    if (!q) { row.innerHTML = ""; return; }
    row.innerHTML = `<span class="qbar" aria-hidden="true"></span><span class="qbody"><span class="qmeta">${Lucide.svg("quote", "i sm")}<span class="qwho">Replying to ${esc(b.name)}</span></span><span class="qtext"></span></span><button type="button" class="qx" title="Remove quote" aria-label="Remove quote">${Lucide.svg("x", "i sm")}</button>`;
    $(".qtext", row).textContent = q;
    $(".qx", row).onclick = () => { delete quoteOf[b.id]; drawQuote(b, comp); const i = $(".bot-tinput", comp); if (i) i.focus(); };
  }
  function wireExtras(b, comp, inp) {
    const pill = $(".bot-mpill", comp);
    pill.onclick = e => {
      e.stopPropagation();
      if (!window.ModelPill || !ModelPill.pickFor) return;
      ModelPill.pickFor(pill, { mode: "bot", current: modelOf[b.id] || { auto: true }, onPick: async (prov, model) => {
        if (typeof bapi().SetBotModel !== "function") return { error: "This build can't set an agent's model." };
        const v = await bapi().SetBotModel(b.id, prov, model);
        if (!v || v.error) return { error: (v && v.error) || "Couldn't change the model." };
        modelOf[b.id] = v; paintPill(b);
        if (typeof toast === "function") toast(!prov ? `${b.name} follows your default` : v.auto ? `${b.name} uses Auto` : `${b.name} uses ${v.short || model}`, "ok");
        return v;
      } });
    };
    const chip = $(".bot-mchip", comp);
    chip.onclick = e => { e.stopPropagation(); openModePop(chip); };
    const mic = $(".bot-mic", comp);
    // The main composer's mic (composer.js) writes into this agent's field while its thread is open.
    if (window.ComposerState && ComposerState.recBot() === b.id) ComposerState.micClickFor.rebind(inp, mic);
    mic.onclick = () => { if (window.ComposerState) ComposerState.micClickFor(inp, mic, b.id); };
    drawQuote(b, comp);
    if (!modelOf[b.id]) loadModel(b);
  }

  function userBubble(words) {
    if (!String(words || "").trim()) return "";
    const pq = window.Bubbles && Bubbles.parseQuote ? Bubbles.parseQuote(words) : null;
    if (!pq) return `<div class="bubble">${esc(words)}</div>`;
    return `<div class="bubble has-quote"><div class="uquote"><span class="uqbar" aria-hidden="true"></span><div class="uqbody"><span class="uqmeta">${Lucide.svg("quote", "i xs")}<span>${esc(activeDetail && activeDetail.bot ? activeDetail.bot.name : "")}</span></span><span class="uqtext">${esc(pq.quote)}</span></div></div>${pq.body ? `<div class="utext">${esc(pq.body)}</div>` : ""}</div>`;
  }

  // Copy · Quote · Retry under an answer, as in the main chat (Retry on the newest one only).
  function replyActs(b, m, el, last) {
    const gm = h("span", "gm bot-gm");
    const acts = [["copy", "Copy", "copy"], ["quote", "Quote", "quote"]];
    if (last) acts.push(["retry", "Retry", "rotate-ccw"]);
    gm.innerHTML = acts.map(([k, l, ic]) => `<button type="button" class="bga" data-a="${k}" title="${l}" aria-label="${l}">${Lucide.svg(ic, "i sm")}</button>`).join("");
    gm.addEventListener("mousedown", e => { if (e.target.closest('[data-a="quote"]')) e.preventDefault(); });
    gm.onclick = async e => {
      const a = e.target.closest(".bga"); if (!a) return;
      e.stopPropagation();
      const k = a.dataset.a;
      if (k === "copy") {
        try { navigator.clipboard.writeText(m.content || ""); } catch (x) {}
        a.classList.add("copied"); a.title = "Copied"; a.innerHTML = Lucide.svg("check", "i sm");
        clearTimeout(a._t); a._t = setTimeout(() => { a.classList.remove("copied"); a.title = "Copy"; a.innerHTML = Lucide.svg("copy", "i sm"); }, 1200);
      } else if (k === "quote") {
        let picked = "";
        try { const sel = getSelection(); if (sel && !sel.isCollapsed && el.contains(sel.anchorNode)) picked = sel.toString().trim(); } catch (x) {}
        let q = picked || String(m.content || "").trim();
        if (window.Bubbles && Bubbles.cleanQuote) q = Bubbles.cleanQuote(q);
        if (q.length > 240) { const c = q.slice(0, 239), sp = c.lastIndexOf(" "); q = (sp > 156 ? c.slice(0, sp) : c).trimEnd() + "…"; }
        if (!q) return;
        quoteOf[b.id] = q;
        const comp = hostEl && hostEl.querySelector(".bot-composer");
        if (comp) { drawQuote(b, comp); const i = $(".bot-tinput", comp); if (i) { i.focus(); i.dispatchEvent(new Event("input")); } }
      } else if (k === "retry") {
        if (typeof bapi().BotRetry !== "function") return;
        a.disabled = true;
        const r = await bapi().BotRetry(b.id);
        if (r === "ok") { delete streaming[b.id]; liveOf(b.id); await refresh(); }
        else { a.disabled = false; if (typeof toast === "function") toast(r === "busy" ? `${b.name} is still working` : "Nothing to ask again.", "bad"); }
      }
    };
    return gm;
  }

  function threadPaneEl(det) {
    const b = det.bot;
    const msgs = det.messages || [];
    const working = !!(b.running || streaming[b.id] !== undefined);
    const pane = h("div", "bot-thread");
    const hasPC = b.work_place === "sandbox" && b.instance_id;
    const hasDesk = hasPC && (b.kits || []).includes("desktop");

    const top = h("div", "bot-thd", `
      ${orbSvg(b, 36, { working })}
      <div class="bot-twho">
        <div class="bot-tname">${esc(b.name)}</div>
        <div class="bot-tsub">${esc(b.needs || (working ? "Working…" : (b.label || "Teammate")))}</div>
      </div>
      <div class="bot-tacts">
        <button type="button" class="bot-tbtn" data-a="fresh" title="New conversation" aria-label="New conversation">${Lucide.svg("square-pen", "i sm")}</button>
        <button type="button" class="bot-tbtn" data-a="edit" title="Change ${esc(b.name)}" aria-label="Change bot">${Lucide.svg("sliders-horizontal", "i sm")}</button>
        <button type="button" class="bot-tbtn danger" data-a="del" title="Delete ${esc(b.name)}" aria-label="Delete bot">${Lucide.svg("trash-2", "i sm")}</button>
        <button type="button" class="bot-tbtn" data-a="close" title="Back to the team" aria-label="Close">${Lucide.svg("x", "i sm")}</button>
      </div>
    `);
    $('[data-a="del"]', top).onclick = () => confirmDeleteModal(b);
    $('[data-a="close"]', top).onclick = () => { activeBotId = null; activeDetail = null; render(); };
    $('[data-a="edit"]', top).onclick = () => openChangeSheet(b); // Argus makes the change; "Edit by hand" is one tap away
    $('[data-a="fresh"]', top).onclick = async () => {
      if (typeof bapi().BotFresh === "function") {
        await bapi().BotFresh(b.id);
        delete streaming[b.id];
        if (typeof toast === "function") toast(`New conversation with ${b.name}`, "ok");
        await refresh();
      }
    };
    pane.append(top);

    // What it can use and where it works, always in view under the header.
    const kitIcons = (b.kits || []).map(k => { const kk = kitById(k); return kk ? `<span class="bot-kic" title="${esc(kk.name)}: ${esc(kk.desc)}">${Lucide.svg(kk.icon, "i xs")}</span>` : ""; }).join("");
    const place = placeLine(b);
    const hasFiles = (b.kits || []).some(k => ["files", "terminal", "data"].includes(k));
    if (kitIcons || place) {
      const caps = h("div", "bot-caps", `
        <button type="button" class="bot-kits-btn" title="Skills · change in settings">${kitIcons || `<span class="bot-kic">${Lucide.svg("message-circle", "i xs")}</span>`}</button>
        ${place ? `<span class="bot-place" title="Where ${esc(b.name)} works">${place}</span>` : ""}
        <span class="grow"></span>
        ${hasDesk ? `<button type="button" class="btn line xs" data-a="desk" title="Watch ${esc(b.name)}'s desktop beside this thread">${Lucide.svg("monitor", "i xs")}<span>Desktop</span></button>` : ""}
        ${hasPC ? `<button type="button" class="btn line xs" data-a="term" title="Open ${esc(b.name)}'s terminal">${Lucide.svg("square-terminal", "i xs")}<span>Terminal</span></button>` : ""}
        ${hasFiles ? `<button type="button" class="btn line xs" data-a="folder" title="Open ${esc(b.name)}'s files">${Lucide.svg("folder", "i xs")}<span>Files</span></button>` : ""}`);
      $(".bot-kits-btn", caps).onclick = () => openEditor(b.id);
      const dk = $('[data-a="desk"]', caps); if (dk) dk.onclick = () => watchDesktop(b);
      const tm = $('[data-a="term"]', caps); if (tm) tm.onclick = () => openTerm(b);
      const fo = $('[data-a="folder"]', caps); if (fo) fo.onclick = async () => {
        // 0.33.1: a bot's files open in Argus's Files view, like every other folder (was the system file manager).
        const p = window.FileManager && FileManager.openAt && typeof bapi().BotOpenWorkspace === "function" ? await bapi().BotOpenWorkspace(b.id) : "";
        if (p) FileManager.openAt(p); else if (typeof bapi().BotRevealWorkspace === "function") bapi().BotRevealWorkspace(b.id);
      };
      pane.append(caps);
    }

    const log = h("div", "bot-tlog");
    if (!msgs.length && !working) {
      const tries = (b.try && b.try.length) ? b.try : botStarters(b);
      const can = (b.kits || []).map(k => kitById(k)).filter(Boolean);
      const intro = h("div", "bot-intro", `
        ${orbSvg(b, 76)}
        <h3>${esc(b.name)}</h3>
        ${b.label ? `<span class="pill acc">${esc(b.label)}</span>` : ""}
        ${b.portfolio ? `<p class="bot-iport">${esc(b.portfolio)}</p>` : ""}
        ${can.length ? `<div class="bot-ican">${can.map(k => `<div class="bot-icanrow">${Lucide.svg(k.icon, "i sm")}<div><b>${esc(k.name)}</b><span>${esc(k.desc)}</span></div></div>`).join("")}</div>` : `<p class="bot-iport">No skills yet: it answers from what it knows. Add skills in its settings.</p>`}
        ${b.work_place === "sandbox" ? `<p class="bot-inote">${Lucide.svg("shield-check", "i xs")} Works in its own Linux computer. Your PC, your network and other agents' computers are out of its reach. It's set up the first time it needs it.</p>` : `<p class="bot-inote">${Lucide.svg("shield-check", "i xs")} Your PC, your network and other agents' computers are out of its reach${(b.kits || []).some(k => ["files", "data"].includes(k)) ? "; it works in its own folder only" : ""}.</p>`}
        <div class="bot-itry">Try</div>
        <div class="bot-istarters">${tries.map(s => `<button type="button" class="fup">${esc(s)}</button>`).join("")}</div>
        <p class="bot-itip">${Lucide.svg("sparkles", "i xs")} In Chat you can also say "ask ${esc(b.name)} to…" and ${esc(BrandName.NAME)} hands it over.</p>
      `);
      $$(".bot-istarters button", intro).forEach(btn => btn.onclick = () => sendBotMessage(b.id, btn.textContent));
      log.append(intro);
    } else {
      const lastReply = [...msgs].reverse().find(m => m.role !== "user");
      msgs.forEach(m => {
        if (m.role === "user") {
          const lead = m.from === "lead", mate = String(m.from || "").startsWith("bot:"), rout = m.from === "routine";
          const words = m.files && m.files.length ? String(m.content || "").replace(/\n*\[Files from the user[\s\S]*\]\s*$/, "") : m.content;
          const chips = m.files && m.files.length ? `<div class="bot-files">${m.files.map(f => `<span class="bot-file">${Lucide.svg(/\.[a-z0-9]{1,5}$/i.test(f) ? "file" : "folder", "i xs")}<span>${esc(f)}</span></span>`).join("")}</div>` : "";
          log.append(h("div", "msg user bot-umsg" + (m.queued ? " queued" : "") + (lead || mate || rout ? " from-lead" : ""), `${lead ? `<div class="bot-from">${Lucide.svg("sparkles", "i xs")} Task from ${esc(BrandName.NAME)}</div>` : mate ? `<div class="bot-from">${Lucide.svg("users", "i xs")} Task from ${esc(m.from_name || "a teammate")}</div>` : rout ? `<div class="bot-from">${Lucide.svg("repeat", "i xs")} Routine${m.from_name ? " · " + esc(m.from_name) : ""}</div>` : ""}${chips}${userBubble(words)}${m.queued ? `<div class="bot-qd">Queued · starts when ${esc(b.name)} finishes</div>` : ""}`));
        } else if (shared()) {
          log.append(savedTurn(b, m, m === lastReply && !working));
        } else {
          const wl = workedLine(m);
          const el = h("div", "msg argus g-single", `<div class="md">${partsHTML(savedParts(m))}</div><div class="meta">${wl ? `<span class="gt">${esc(wl)}</span>` : ""}<span class="gt">${esc(relTime(m.at))}</span>${m.route ? `<span class="route">${esc(m.route)}</span>` : ""}<span class="grow"></span></div>`);
          $(".meta", el).append(replyActs(b, m, el, m === lastReply && !working));
          // Unreleased: the team's replies carry Argus's receipt and claim check (app.js receiptRow, unprovenTag).
          if (m.unproven && m.unproven.length && typeof unprovenTag === "function") unprovenTag(el, m.unproven);
          if (m.receipt && m.receipt.length && typeof receiptRow === "function") receiptRow(el, m);
          log.append(el);
        }
      });
      if (working) {
        const live = h("div", "msg argus g-single", `<div class="md bot-live-stream" data-id="${esc(b.id)}"></div>`);
        log.append(live);
      }
    }
    // Dec 2026: its computer, live in the thread from the moment it starts using it (ArgusTerminal.embed): Expand
    // grows it over the thread, Open in Terminal hands it to the Terminal app. The strip's Desktop / Terminal buttons
    // still open the Terminal app. The card is kept across re-renders so its stream and terminal survive.
    const em = liveCardFor(b, working);
    if (em) log.append(em.el);
    // Its desktop while it works on it (a still picture), where the live card can't be shown.
    if (!em && desks[b.id] && (working || desks[b.id].active)) {
      const dc = h("div", "bot-desk glass", `<div class="bd-hd">${Lucide.svg("monitor", "i sm")}<span class="bd-cap"></span><span class="grow"></span><button type="button" class="btn line xs" data-a="watch">${Lucide.svg("eye", "i xs")}<span>Watch</span></button></div><img alt="${esc(b.name)}'s desktop">`);
      dc.dataset.id = b.id;
      $('[data-a="watch"]', dc).onclick = () => watchDesktop(b);
      $("img", dc).onclick = () => watchDesktop(b);
      paintDesk(dc, b.id);
      log.append(dc);
    }
    cardsFor(b.id).forEach(c => log.append(c));
    pane.append(log);
    if (working) requestAnimationFrame(() => paintLive(b.id));
    if (em) requestAnimationFrame(() => em.placed());

    // Agent chat looks like Argus chat: the main composer's pill (round + attach, the field, the round send / stop).
    const stagedN = (staged[b.id] || []).length;
    const comp = h("div", "bot-tcomp bot-composer", `
      <div class="bot-jobs" data-id="${esc(b.id)}" hidden></div>
      <div class="cwrap"><div class="inbox bot-inbox${working ? " busy" : ""}${stagedN ? " has-text hasatt" : ""}">
        <div class="attach bot-tstaged"${stagedN ? "" : " hidden"}><div class="chips achips">${(staged[b.id] || []).map((p, i) => `<span class="achip"><span class="ak">${Lucide.svg("file", "i xs")}</span><span class="an">${esc(String(p).split(/[\\/]/).pop())}</span><button type="button" class="ax" data-unstage="${i}" aria-label="Remove">${Lucide.svg("x", "i xs")}</button></span>`).join("")}</div></div>
        <div class="quoterow bot-quote"></div>
        <div class="irow">
          <button type="button" class="plusbtn bot-tattach" title="Hand ${esc(b.name)} files (or drop them here)" aria-label="Attach files">${Lucide.svg("plus", "i sm")}</button>
          <div class="ifield"><textarea class="bot-tinput" rows="1" placeholder="${working ? `Add to what ${esc(b.name)} is doing…` : `Ask ${esc(b.name)} to do something…`}" aria-label="Message ${esc(b.name)}"></textarea></div>
          ${chatExtras(b)}
          <button type="button" class="sendbtn bot-tsend${working ? " stop" : ""}" data-stop="${working}" title="${working ? "Stop" : "Send (Enter)"}" aria-label="${working ? "Stop" : "Send"}">${Lucide.svg(working ? "square" : "arrow-up", "i sm")}</button>
        </div>
      </div>
      <div class="hintline"><span class="label weak">Shift+Enter new line · ${esc(b.work_place === "sandbox" ? `${b.name} works in its own computer` : `${b.name} can't reach your PC`)}</span></div></div>
    `);
    const inp = $(".bot-tinput", comp);
    const sendBtn = $(".bot-tsend", comp);
    wireExtras(b, comp, inp);
    paintJobs(b.id, comp);
    loadJobs(b.id);
    $(".bot-tattach", comp).onclick = async () => {
      const picked = window.FileManager && FileManager.pickAttach ? await FileManager.pickAttach("file") : (typeof API().AttachPick === "function" ? await API().AttachPick("file") : []);
      stageFiles(b.id, (picked || []).map(x => x.path).filter(Boolean));
    };
    $$("[data-unstage]", comp).forEach(x => x.onclick = () => { (staged[b.id] || []).splice(+x.dataset.unstage, 1); render(); });
    const autoGrow = () => {
      inp.style.height = "auto"; inp.style.height = Math.min(inp.scrollHeight, 160) + "px";
      const has = !!inp.value.trim();
      const ib = comp.querySelector(".bot-inbox"); if (ib) ib.classList.toggle("has-text", has || (staged[b.id] || []).length > 0);
      if (working) { sendBtn.classList.toggle("stop", !has); sendBtn.dataset.stop = String(!has); sendBtn.innerHTML = Lucide.svg(has ? "arrow-up" : "square", "i sm"); sendBtn.title = has ? "Queue (Enter)" : "Stop"; }
    };
    inp.addEventListener("input", autoGrow);
    inp.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        if (inp.value.trim() || (staged[b.id] || []).length) sendBotMessage(b.id, inp.value);
      }
    });
    sendBtn.onclick = () => {
      const hasFiles = (staged[b.id] || []).length > 0;
      if (working && !inp.value.trim() && !hasFiles) {
        if (typeof bapi().BotStop === "function") {
          // 0.25.2: say it's stopping at once; the run ends when its command is killed (a second or two).
          sendBtn.disabled = true; sendBtn.title = "Stopping…"; sendBtn.classList.add("stopping");
          liveOf(b.id).status = "Stopping…"; paintLive(b.id);
          bapi().BotStop(b.id);
        }
        return;
      }
      if (inp.value.trim() || hasFiles) sendBotMessage(b.id, inp.value);
    };
    pane.append(comp);
    if (msgs.length || working) requestAnimationFrame(() => { log.scrollTop = log.scrollHeight; });
    return pane;
  }

  function liveCardFor(b, working) {
    if (!computers[b.id] || !b.instance_id || !(window.ArgusTerminal && ArgusTerminal.embed)) return null;
    let em = liveCards[b.id];
    if (em && em.inst !== b.instance_id) { em.dispose(); em = null; delete liveCards[b.id]; }
    if (!em) {
      em = liveCards[b.id] = ArgusTerminal.embed({
        instanceId: b.instance_id, owner: { id: b.id, name: b.name, color: b.color }, working,
        mode: computers[b.id].desk ? "desktop" : undefined, pane: ".bot-thread",
        onDismiss: () => { delete liveCards[b.id]; delete computers[b.id]; },
      });
      if (computers[b.id].desk) em.want("desktop");
    } else if (!working) em.setWorking(false); // it comes back to life when the bot uses its computer again (usedComputer)
    return em;
  }

  async function watchDesktop(b) {
    if (!b.instance_id) return;
    if (window.ArgusTerminal && ArgusTerminal.openFor) await ArgusTerminal.openFor(b.instance_id, "desktop");
  }
  async function openTerm(b) {
    if (!b.instance_id) return;
    if (window.ArgusTerminal && ArgusTerminal.openFor) await ArgusTerminal.openFor(b.instance_id, "terminal");
  }

  function botStarters(b) {
    const lbl = (b.label || "").toLowerCase();
    if (/research/.test(lbl)) return ["Summarize the top 3 priorities for this week", "Compare two approaches and recommend one"];
    if (/engineer|code/.test(lbl)) return ["Review my architecture for weak spots", "Help me plan a clean refactor"];
    if (/sales/.test(lbl)) return ["Draft a concise follow-up email", "Prep an account brief template"];
    if (/support/.test(lbl)) return ["Draft a calm reply to a tricky user question", "List common onboarding friction points"];
    return [`Introduce yourself and how you can help`, `What should we tackle first?`];
  }

  async function sendBotMessage(id, raw) {
    let text = String(raw || "").trim();
    const q = quoteOf[id];
    if (q && (text || (staged[id] || []).length)) { text = q.split("\n").map(l => "> " + l).join("\n") + "\n\n" + text; delete quoteOf[id]; }
    const files = (staged[id] || []).slice();
    if (!text && !files.length) return;
    if (files.length) {
      delete staged[id];
      if (typeof bapi().BotSendFiles !== "function") return;
      if (typeof toast === "function") toast(`Handing ${files.length === 1 ? "the file" : files.length + " files"} over…`, "ok");
      const r = await bapi().BotSendFiles(id, text, files);
      if (r === "no_files") { staged[id] = files; render(); if (typeof toast === "function") toast("This bot has no Files skill. Add Files in its settings to hand it files.", "bad"); return; }
      if (r !== "ok" && r !== "queued") { if (typeof toast === "function") toast(String(r).startsWith("error: ") ? String(r).slice(7) : "Couldn't hand the files over.", "bad"); }
      if (r === "ok") liveOf(id);
      await refresh();
      return;
    }
    const busy = !!(streaming[id] !== undefined || (activeDetail && activeDetail.bot && activeDetail.bot.id === id && activeDetail.bot.running));
    if (activeDetail && activeDetail.bot && activeDetail.bot.id === id) {
      activeDetail.messages = [...(activeDetail.messages || []), { role: "user", content: text, at: Date.now(), queued: busy }];
      activeDetail.bot.running = true;
    }
    if (!busy) liveOf(id);
    render();
    if (typeof bapi().BotSend === "function") {
      const r = await bapi().BotSend(id, text);
      if (r !== "ok" && r !== "queued") {
        delete streaming[id];
        if (typeof toast === "function") toast("Couldn't send message to bot.", "bad");
        await refresh();
      }
    }
  }

  // ---------------- Modals: New Bot Chooser, Templates, Describe, Editor, Manager Card ----------------
  let modalBg = null;
  function closeModal() { if (modalBg) { modalBg.remove(); modalBg = null; } }

  function openModal(title, bodyEl, footerEl, cls = "") {
    closeModal();
    const bg = h("div", "bot-mbg");
    const box = h("div", "bot-dialog" + (cls ? " bot-" + cls : ""));
    box.innerHTML = `<div class="bot-mhd"><h3>${esc(title)}</h3><button type="button" class="bot-mclose" aria-label="Close">${Lucide.svg("x", "i sm")}</button></div>`;
    $(".bot-mclose", box).onclick = closeModal;
    const bwrap = h("div", "bot-mbody");
    bwrap.append(bodyEl);
    box.append(bwrap);
    if (footerEl) {
      const fwrap = h("div", "bot-mfoot");
      fwrap.append(footerEl);
      box.append(fwrap);
    }
    bg.append(box);
    bg.onclick = e => { if (e.target === bg) closeModal(); };
    document.body.append(bg);
    modalBg = bg;
    const onEsc = e => { if (e.key === "Escape" && modalBg === bg) { closeModal(); removeEventListener("keydown", onEsc); } };
    addEventListener("keydown", onEsc);
    return box;
  }

  function openNewChooser() {
    const list = h("div", "bot-choices");
    const items = [
      // 2026-12-15 (Finn): the user says what the bot is for and Argus sets the rest up; the form is the fallback.
      { icon: "sparkles", title: "Describe it", sub: `Say what it's for. ${BrandName.NAME} sets up the rest`, run: () => openDescribeSheet() },
      { icon: "layers", title: "From a template", sub: "A specialist, a demo bot or a ready-made mode", run: () => openTemplatePicker() },
      { icon: "plus", title: "Set it up yourself", sub: "Every field, by hand", run: () => openEditor(null) },
    ];
    items.forEach(it => {
      const b = h("button", "bot-choice", `<span class="bc-ico">${Lucide.svg(it.icon, "i")}</span><span class="bc-txt"><b>${esc(it.title)}</b><span>${esc(it.sub)}</span></span>${Lucide.svg("chevron-right", "i sm")}`);
      b.type = "button";
      b.onclick = it.run;
      list.append(b);
    });
    openModal("New bot", list, null, "sm");
  }

  function uniqueName(base) {
    const names = new Set((state.bots || []).map(b => b.name.toLowerCase()));
    if (!names.has(base.toLowerCase()) && base.toLowerCase() !== "argus" && base.toLowerCase() !== "manager") return base;
    for (let n = 2; ; n++) {
      const cand = `${base} ${n}`;
      if (!names.has(cand.toLowerCase())) return cand;
    }
  }

  function openTemplatePicker() {
    const wrap = h("div", "bot-tlist");
    let lastGroup = "";
    TEMPLATES.forEach(t => {
      if (t.group !== lastGroup) {
        lastGroup = t.group;
        wrap.append(h("div", "bot-tgrp", esc(t.group)));
      }
      const b = h("button", "bot-choice tpl", `<span class="bc-orb">${orbSvg(t.draft, 36)}</span><span class="bc-txt"><b>${esc(t.title)}</b><span>${esc(t.sub)}</span></span>${Lucide.svg("chevron-right", "i sm")}`);
      b.type = "button";
      b.onclick = () => openEditor(null, { ...t.draft, name: uniqueName(t.draft.name) });
      wrap.append(b);
    });
    openModal("From a template", wrap, null, "md");
  }

  function openDescribeSheet() {
    const wrap = h("div", "bot-desc-wrap", `
      <label class="bot-flab">What should this bot own?</label>
      <textarea class="field bot-desc-ta" rows="4" placeholder="Keeps my reading list, summarizes articles, and reminds me on Sundays…"></textarea>
    `);
    const ta = $(".bot-desc-ta", wrap);
    const foot = h("div", "bot-fbar", `<button type="button" class="btn line" data-a="cancel">Cancel</button><button type="button" class="btn accent" data-a="go" disabled>${Lucide.svg("sparkles", "i sm")}<span>Ask ${esc(BrandName.NAME)}</span></button>`);
    const go = $('[data-a="go"]', foot);
    ta.addEventListener("input", () => { go.disabled = !ta.value.trim(); });
    $('[data-a="cancel"]', foot).onclick = closeModal;
    go.onclick = () => {
      const desc = ta.value.trim().replace(/\.$/, "");
      if (!desc) return;
      closeModal();
      const prompt = `Make me a bot that ${desc.replace(/^(a bot )?(that|to|which|who)\s+/i, "")}.`;
      askLead(prompt);
    };
    openModal("Describe your bot", wrap, foot, "sm");
    setTimeout(() => ta.focus(), 20);
  }

  // askLead sends a request to Argus in the main chat (it designs or changes the bot there and asks if anything's
  // unclear). Falls back to putting the words in the composer when sending isn't available.
  function askLead(text) {
    if (window.Shell) Shell.go("chat"); else show("work");
    setTimeout(() => {
      if (typeof sendText === "function") { sendText(text, []); return; }
      const i = document.querySelector("#input");
      if (i) { i.value = text; i.focus(); i.dispatchEvent(new Event("input")); }
    }, 60);
  }

  // "Change with Argus": the user says what should change; Argus words it and saves it (edit_bot).
  function openChangeSheet(b) {
    const wrap = h("div", "bot-desc-wrap", `
      <label class="bot-flab">What should change about ${esc(b.name)}?</label>
      <textarea class="field bot-desc-ta" rows="3" placeholder="Give it the terminal, keep its reports shorter, and have it focus on Zambian banks…"></textarea>
    `);
    const ta = $(".bot-desc-ta", wrap);
    const foot = h("div", "bot-fbar", `<button type="button" class="btn line" data-a="form">Edit by hand</button><button type="button" class="btn accent" data-a="go" disabled>${Lucide.svg("sparkles", "i sm")}<span>Ask ${esc(BrandName.NAME)}</span></button>`);
    const go = $('[data-a="go"]', foot);
    ta.addEventListener("input", () => { go.disabled = !ta.value.trim(); });
    ta.addEventListener("keydown", e => { if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !go.disabled) go.click(); });
    $('[data-a="form"]', foot).onclick = () => { closeModal(); openEditor(b.id); };
    go.onclick = () => { const t = ta.value.trim(); if (!t) return; closeModal(); askLead(`Change my bot ${b.name}: ${t}`); };
    openModal(`Change ${b.name}`, wrap, foot, "sm");
    setTimeout(() => ta.focus(), 20);
  }

  function openManagerCard(m) {
    const wrap = h("div", "bot-mgr-card", `
      <div class="bmc-head">
        ${orbSvg(m, 64, { manager: true })}
        <div>
          <div class="bmc-title">${esc(m.name)} <span class="pill acc">Lead</span></div>
          <p class="bmc-port">${esc(m.portfolio || "Runs the team: routes work, creates bots, keeps the roster tidy, and keeps track of what you need.")}</p>
        </div>
      </div>
      <p class="bmc-note">The built-in team lead. Its name, label, look and instructions are locked, and it can't be deleted.</p>
    `);
    const foot = h("div", "bot-fbar", `<button type="button" class="btn line" data-a="chat">${Lucide.svg("message-circle", "i sm")}<span>Open main Chat</span></button><button type="button" class="btn accent" data-a="close">Close</button>`);
    $('[data-a="close"]', foot).onclick = closeModal;
    $('[data-a="chat"]', foot).onclick = () => { closeModal(); openBot("manager"); };
    openModal(m.name, wrap, foot, "sm");
  }

  const botNeedsPlace = d => (d.kits || []).some(k => ["files", "terminal", "desktop", "data"].includes(k));
  const placeOf = d => {
    if (d.place === "computer" || !kitsInfo.sandbox) return "computer";
    if (d.place === "sandbox" || (d.kits || []).some(k => k === "terminal" || k === "desktop")) return "sandbox";
    return "computer";
  };

  // ---------------- 0.25.1: routines (tasks a bot does on a schedule) ----------------
  const EVERY = [["hourly", "Every hour"], ["daily", "Every day"], ["weekdays", "Weekdays"], ["weekly", "Every week"]];
  const DAYS = ["mon", "tue", "wed", "thu", "fri", "sat", "sun"];
  const nextWord = ms => { if (!ms) return ""; const d = new Date(ms); return "Next " + d.toLocaleDateString(undefined, { weekday: "short" }) + " " + d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit", hourCycle: "h23" }); };
  function routinesHTML(d) {
    if (!d.id) return `<div class="bf-sec bf-routines"><div class="bot-flab">Routines <span class="bf-hint">Save the bot first, then give it tasks to do on a schedule.</span></div></div>`;
    const rs = d.routines || [];
    return `<div class="bf-sec bf-routines">
      <div class="bot-flab">Routines <span class="bf-hint">Tasks it does on its own, on a schedule, while ${esc(BrandName.NAME)} is open. Results land in its thread and on Home.</span></div>
      ${rs.map(r => `<div class="bf-rt${r.on ? "" : " off"}" data-rid="${esc(r.id)}">${Lucide.svg("repeat", "i sm")}<div class="bf-rtx"><b>${esc(r.label || r.every)}</b><span>${esc(r.task)}</span>${r.on && r.next ? `<i>${esc(nextWord(r.next))}</i>` : ""}</div>
        <button type="button" class="btn ghost xs" data-ra="toggle">${r.on ? "Pause" : "Resume"}</button><button type="button" class="br-ico danger" data-ra="del" title="Remove routine" aria-label="Remove routine">${Lucide.svg("trash-2", "i sm")}</button></div>`).join("")}
      <div class="bf-rtadd">
        <textarea class="field" rows="2" data-rt="task" placeholder="e.g. Check Linear, Height and Plane pricing pages and tell me what changed"></textarea>
        <div class="bf-rtwhen">
          <select class="field" data-rt="every">${EVERY.map(([v, l]) => `<option value="${v}"${v === "weekdays" ? " selected" : ""}>${l}</option>`).join("")}</select>
          <select class="field" data-rt="day" hidden>${DAYS.map(x => `<option value="${x}">${x[0].toUpperCase() + x.slice(1)}</option>`).join("")}</select>
          <input class="field" type="time" data-rt="at" value="09:00">
          <button type="button" class="btn line xs" data-rt="add">${Lucide.svg("plus", "i xs")}<span>Add routine</span></button>
        </div>
      </div>
    </div>`;
  }
  function wireRoutines(form, d, redraw) {
    const box = $(".bf-routines", form);
    if (!box || !d.id) return;
    const ev = $('[data-rt="every"]', box), day = $('[data-rt="day"]', box), at = $('[data-rt="at"]', box);
    const sync = () => { day.hidden = ev.value !== "weekly"; at.hidden = ev.value === "hourly"; };
    if (ev) { ev.onchange = sync; sync(); }
    const apply = r => { if (r && r.ok && r.bot) { d.routines = r.bot.routines || []; redraw(); } else if (typeof toast === "function") toast((r && r.error) || "Couldn't save the routine.", "bad"); };
    const add = $('[data-rt="add"]', box);
    if (add) add.onclick = async () => {
      const task = $('[data-rt="task"]', box).value.trim();
      if (!task) { $('[data-rt="task"]', box).focus(); return; }
      if (typeof bapi().BotRoutineSave !== "function") return;
      apply(await bapi().BotRoutineSave(d.id, { id: "", task, every: ev.value, at: at.value, day: day.value, on: true }));
    };
    $$(".bf-rt", box).forEach(row => {
      const r = (d.routines || []).find(x => x.id === row.dataset.rid);
      if (!r) return;
      $('[data-ra="toggle"]', row).onclick = async () => apply(await bapi().BotRoutineSave(d.id, { ...r, on: !r.on }));
      $('[data-ra="del"]', row).onclick = async () => { await bapi().BotRoutineDelete(d.id, r.id); d.routines = (d.routines || []).filter(x => x.id !== r.id); redraw(); };
    });
  }

  async function openEditor(botId, seedDraft = null) {
    if (!kitsInfo.kits.length) await loadKits();
    let draft = {
      id: "", name: "", label: "", email: "", portfolio: "", instructions: "",
      face: null, color: COLORS[(state.bots.length) % COLORS.length].hex,
      reports_to: "manager", effort: "medium", mode: "personal", pinned: false,
      kits: ["web"], place: "", folder: "", distro: "",
    };
    if (botId) {
      const det = typeof bapi().BotGet === "function" ? await bapi().BotGet(botId) : null;
      if (det && det.bot && det.bot.id) {
        draft = { ...draft, ...det.bot, instructions: det.instructions || "" };
      }
    } else if (seedDraft) {
      draft = { ...draft, ...seedDraft };
    }

    const isNew = !draft.id;
    const form = h("div", "bot-form");

    const drawForm = () => {
      const activeFace = faceFor(draft.name, draft.face);
      const repOpts = (state.bots || []).filter(b => b.id !== draft.id);
      form.innerHTML = `
        <div class="bf-preview">${orbSvg(draft, 72)}</div>
        <div class="bf-grid">
          <div class="bf-field"><label class="bot-flab">Name</label><input class="field" data-k="name" placeholder="Nova" value="${esc(draft.name)}"></div>
          <div class="bf-field"><label class="bot-flab">Role / label</label><input class="field" data-k="label" placeholder="Research, Sales ops…" value="${esc(draft.label)}"></div>
        </div>
        <div class="bf-field"><label class="bot-flab">Portfolio</label><textarea class="field" rows="2" data-k="portfolio" placeholder="Accounts, projects, or areas this bot owns">${esc(draft.portfolio)}</textarea></div>
        <div class="bf-sec">
          <div class="bot-flab">Skills <span class="bf-hint">Real tools it can use. Give it only what its job needs.</span></div>
          <div class="bf-kits">
            ${(kitsInfo.kits || []).map(k => {
              const off = k.needs_sandbox && (!kitsInfo.sandbox || draft.place === "computer");
              const on = (draft.kits || []).includes(k.id);
              return `<button type="button" class="bf-kit${on ? " on" : ""}${off ? " off" : ""}" data-kit="${esc(k.id)}" ${off ? `disabled title="Needs its own Linux computer (Linux with bubblewrap)"` : ""}>${Lucide.svg(k.icon, "i sm")}<span><b>${esc(k.name)}</b><i>${esc(k.desc)}</i></span><span class="bf-kchk">${Lucide.svg("check", "i xs")}</span></button>`;
            }).join("")}
          </div>
        </div>
        <div class="bf-sec bf-where" ${botNeedsPlace(draft) ? "" : 'style="display:none"'}>
          <div class="bot-flab">Works in</div>
          <div class="seg bf-seg">
            <button type="button" data-place="sandbox" class="${placeOf(draft) === "sandbox" ? "on" : ""}" ${kitsInfo.sandbox ? "" : "disabled"}>Its own Linux computer</button>
            <button type="button" data-place="computer" class="${placeOf(draft) === "computer" ? "on" : ""}">Its own folder here (no terminal)</button>
          </div>
          <div class="bf-whereline">${placeOf(draft) === "sandbox"
            ? `${Lucide.svg("shield-check", "i xs")} Isolated: its commands and files never touch yours. <select class="field bf-distro">${(kitsInfo.distros || ["alpine"]).map(d => `<option value="${d}"${(draft.distro || "alpine") === d ? " selected" : ""}>${d[0].toUpperCase() + d.slice(1)}</option>`).join("")}</select>`
            : `${Lucide.svg("folder", "i xs")} <span class="bf-folder">${esc(draft.folder || "Its own workspace folder")}</span> <button type="button" class="btn line xs bf-pick">Choose…</button>${draft.folder ? ` <button type="button" class="btn ghost xs bf-unpick">Reset</button>` : ""}`}
          </div>
        </div>
        ${routinesHTML(draft)}
        <div class="bf-field"><label class="bot-flab">Instructions (SOUL)</label><textarea class="field" rows="3" data-k="instructions" placeholder="How this bot should think, speak, and work (optional)">${esc(draft.instructions)}</textarea></div>
        <div class="bf-sec">
          <div class="bot-flab">Look</div>
          <div class="bf-faces">
            ${SHAPES.map((lbl, i) => `<button type="button" class="bf-face${activeFace === i ? " on" : ""}" data-face="${i}" title="${lbl}" aria-label="${lbl}">${orbSvg({ name: draft.name, color: draft.color, face: i }, 38)}</button>`).join("")}
          </div>
          <div class="bf-swatches">
            ${COLORS.map(c => `<button type="button" class="bf-sw${draft.color.toLowerCase() === c.hex.toLowerCase() ? " on" : ""}" data-col="${c.hex}" title="${c.name}" aria-label="${c.name}" style="background:${c.hex}"></button>`).join("")}
            <label class="btn line xs bf-anycol" title="Pick any colour">${Lucide.svg("palette", "i sm")}<span>Any colour</span><input type="color" value="${esc(draft.color)}"></label>
          </div>
        </div>
        <div class="bf-sec">
          <div class="bot-flab">Reports to</div>
          <div class="bf-chips">
            ${repOpts.map(o => `<button type="button" class="bf-chip${(draft.reports_to || "manager") === o.id ? " on" : ""}" data-rep="${esc(o.id)}">${esc(o.name)}</button>`).join("")}
          </div>
        </div>
        <div class="bf-grid">
          <div class="bf-sec">
            <div class="bot-flab">Effort</div>
            <div class="seg bf-seg">${EFFORTS.map(e => `<button type="button" data-eff="${e.id}" class="${draft.effort === e.id ? "on" : ""}">${e.label}</button>`).join("")}</div>
          </div>
          <div class="bf-sec">
            <div class="bot-flab">Mode</div>
            <div class="seg bf-seg">${MODES.map(m => `<button type="button" data-mode="${m.id}" class="${draft.mode === m.id ? "on" : ""}">${m.label}</button>`).join("")}</div>
          </div>
        </div>
        <div class="bf-err" style="display:none"></div>
      `;

      const updatePreview = () => {
        const pv = $(".bf-preview", form);
        if (pv) pv.innerHTML = orbSvg(draft, 72);
        $$(".bf-face", form).forEach((btn, idx) => {
          btn.classList.toggle("on", faceFor(draft.name, draft.face) === idx);
          btn.innerHTML = orbSvg({ name: draft.name, color: draft.color, face: idx }, 38);
        });
      };

      $$("[data-k]", form).forEach(inp => inp.addEventListener("input", () => {
        draft[inp.dataset.k] = inp.value;
        if (inp.dataset.k === "name" && draft.face === null) updatePreview();
        saveBtn.disabled = !draft.name.trim();
      }));
      $$(".bf-face", form).forEach(b => b.onclick = () => { draft.face = +b.dataset.face; updatePreview(); });
      $$(".bf-sw", form).forEach(b => b.onclick = () => {
        draft.color = b.dataset.col;
        $$(".bf-sw", form).forEach(x => x.classList.toggle("on", x.dataset.col.toLowerCase() === draft.color.toLowerCase()));
        const ci = $('.bf-anycol input[type="color"]', form); if (ci) ci.value = draft.color;
        updatePreview();
      });
      const ci = $('.bf-anycol input[type="color"]', form);
      if (ci) ci.addEventListener("input", () => {
        draft.color = ci.value.toUpperCase();
        $$(".bf-sw", form).forEach(x => x.classList.toggle("on", x.dataset.col.toLowerCase() === draft.color.toLowerCase()));
        updatePreview();
      });
      $$(".bf-kit", form).forEach(b => b.onclick = () => {
        const k = b.dataset.kit, set = new Set(draft.kits || []);
        if (set.has(k)) set.delete(k); else set.add(k);
        draft.kits = (kitsInfo.kits || []).map(x => x.id).filter(x => set.has(x));
        drawForm();
      });
      $$("[data-place]", form).forEach(b => b.onclick = () => {
        draft.place = b.dataset.place;
        if (draft.place === "computer") draft.kits = (draft.kits || []).filter(k => { const kk = kitById(k); return !(kk && kk.needs_sandbox); });
        drawForm();
      });
      const ds = $(".bf-distro", form); if (ds) ds.onchange = () => { draft.distro = ds.value; };
      const pk = $(".bf-pick", form); if (pk) pk.onclick = async () => {
        // 0.33.1: Argus's own folder picker, as everywhere else (was the system dialog). It doesn't move the chat's folder.
        const d = window.FileManager ? await FileManager.pickFolder({ title: "Choose the bot's folder", setWorking: false, startDir: draft.folder || "" }) : (typeof bapi().ChooseFolder === "function" ? await bapi().ChooseFolder() : "");
        if (d) { draft.folder = d; drawForm(); }
      };
      const up = $(".bf-unpick", form); if (up) up.onclick = () => { draft.folder = ""; drawForm(); };
      wireRoutines(form, draft, drawForm);
      if (!isNew && window.SecretForm) form.append(SecretForm.botAccess(draft.id)); // 0.40.0: which secrets it can use
      $$(".bf-chip", form).forEach(b => b.onclick = () => {
        draft.reports_to = b.dataset.rep;
        $$(".bf-chip", form).forEach(x => x.classList.toggle("on", x.dataset.rep === draft.reports_to));
      });
      $$("[data-eff]", form).forEach(b => b.onclick = () => {
        draft.effort = b.dataset.eff;
        $$("[data-eff]", form).forEach(x => x.classList.toggle("on", x.dataset.eff === draft.effort));
      });
      $$("[data-mode]", form).forEach(b => b.onclick = () => {
        draft.mode = b.dataset.mode;
        $$("[data-mode]", form).forEach(x => x.classList.toggle("on", x.dataset.mode === draft.mode));
      });
    };

    const foot = h("div", "bot-fbar", `
      ${!isNew ? `<button type="button" class="btn danger sm" data-a="del">${Lucide.svg("trash-2", "i sm")}<span>Delete</span></button>` : ""}
      <span class="grow"></span>
      <button type="button" class="btn line" data-a="cancel">Cancel</button>
      <button type="button" class="btn accent" data-a="save">${isNew ? "Add bot" : "Save"}</button>
    `);
    const saveBtn = $('[data-a="save"]', foot);
    saveBtn.disabled = !draft.name.trim();
    $('[data-a="cancel"]', foot).onclick = closeModal;
    const delBtn = $('[data-a="del"]', foot);
    if (delBtn) delBtn.onclick = () => confirmDeleteModal(draft);

    saveBtn.onclick = async () => {
      const req = {
        id: draft.id || "",
        name: draft.name,
        label: draft.label,
        email: draft.email,
        portfolio: draft.portfolio,
        instructions: draft.instructions,
        face: draft.face,
        color: draft.color,
        reports_to: draft.reports_to || "manager",
        effort: draft.effort || "medium",
        mode: draft.mode || "personal",
        pinned: !!draft.pinned,
        kits: draft.kits || [],
        place: draft.place || "",
        folder: draft.folder || "",
        distro: draft.distro || "",
      };
      if (typeof bapi().BotSave === "function") {
        const res = await bapi().BotSave(req);
        if (!res || !res.ok) {
          const err = $(".bf-err", form);
          if (err) { err.textContent = (res && res.error) || "Couldn't save bot."; err.style.display = ""; }
          return;
        }
        closeModal();
        if (typeof toast === "function") toast(isNew ? `${res.bot.name} added` : "Saved", "ok");
        await refresh();
        if (isNew && res.bot) openBot(res.bot.id);
      }
    };

    drawForm();
    openModal(isNew ? "New bot" : `Edit ${draft.name || "bot"}`, form, foot, "lg");
    const nameInp = $('[data-k="name"]', form);
    if (nameInp && isNew) setTimeout(() => nameInp.focus(), 20);
  }

  function confirmDeleteModal(b) {
    const body = h("div", "bot-del-copy", `<p>${esc(b.name)} leaves the team and its direct reports move back to ${esc(BrandName.NAME)}.</p>${b.instance_id ? `
      <label class="bot-del-keep"><input type="checkbox" data-k="keep"><span><b>Keep ${esc(b.name)}'s computer</b>Its Linux computer and the files in it stay as one of your instances. Otherwise it's deleted with ${esc(b.name)}.</span></label>` : ""}`);
    const foot = h("div", "bot-fbar", `<button type="button" class="btn line" data-a="cancel">Keep</button><button type="button" class="btn danger" data-a="del">Delete</button>`);
    $('[data-a="cancel"]', foot).onclick = closeModal;
    $('[data-a="del"]', foot).onclick = async () => {
      if (typeof bapi().BotDelete === "function") {
        const keep = !!(body.querySelector('[data-k="keep"]') || {}).checked;
        const res = keep && typeof bapi().BotDeleteKeep === "function" ? await bapi().BotDeleteKeep(b.id, true) : await bapi().BotDelete(b.id);
        closeModal();
        if (res && res.ok) {
          if (activeBotId === b.id) { activeBotId = null; activeDetail = null; }
          if (typeof toast === "function") toast(`${b.name} removed`, "ok");
          await refresh();
        } else if (typeof toast === "function") {
          toast((res && res.error) || "Couldn't remove bot.", "bad");
        }
      }
    };
    openModal(`Delete ${b.name}?`, body, foot, "sm");
  }

  function renameTeamModal() {
    const wrap = h("div", "bot-desc-wrap", `<label class="bot-flab">Team name</label><input class="field" value="${esc(state.team_name || "My team")}" placeholder="My team">`);
    const inp = $("input", wrap);
    const foot = h("div", "bot-fbar", `<button type="button" class="btn line" data-a="cancel">Cancel</button><button type="button" class="btn accent" data-a="save">Save</button>`);
    $('[data-a="cancel"]', foot).onclick = closeModal;
    const commit = async () => {
      if (typeof bapi().BotSetTeamName === "function") {
        state.team_name = await bapi().BotSetTeamName(inp.value);
      }
      closeModal();
      render();
    };
    $('[data-a="save"]', foot).onclick = commit;
    inp.addEventListener("keydown", e => { if (e.key === "Enter") commit(); });
    openModal("Rename team", wrap, foot, "sm");
    setTimeout(() => { inp.focus(); inp.select(); }, 20);
  }

  // Register view cleanly in window.VIEWS
  window.VIEWS = window.VIEWS || {};
  window.VIEWS.bots = (el, arg) => mount(el, arg);

  function find(q) { q = String(q || "").toLowerCase().replace(/^@/, "").trim(); return (state.bots || []).find(b => b.id === q || (b.name || "").toLowerCase() === q) || null; }
  return { dropTarget, dropFiles, find, mount, refresh, orbSvg, openNewChooser, openBot, openEditor, confirm, desktop, SHAPES, COLORS, TEMPLATES, get kits() { return kitsInfo; }, get active() { return activeBotId; } };
})();
window.Bots = Bots;
setTimeout(() => { if (window.go && window.go.main) Bots.refresh(); }, 900); // know the team before the first handoff
