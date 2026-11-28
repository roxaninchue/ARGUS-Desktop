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
    { id: "spec:coder", group: "Specialists", title: "Coder", sub: "Writes, reviews and debugs code carefully", draft: { name: "Coder", label: "Engineering", color: "#06B6D4", face: 1, effort: "high", mode: "teammate", portfolio: "Codebase reviews, bug fixes, refactors and tests", instructions: "You are a sharp software engineering bot. Diagnose root causes before proposing edits, prefer minimal clean fixes, and verify assumptions." } },
    { id: "spec:researcher", group: "Specialists", title: "Researcher", sub: "Finds answers, compares options and synthesizes briefs", draft: { name: "Researcher", label: "Research", color: "#22C55E", face: 0, effort: "high", mode: "teammate", portfolio: "Deep dives, comparisons, structured summaries", instructions: "You are a thorough research bot. Separate verified facts from assumptions, compare tradeoffs clearly, and structure briefs so they scan in 30 seconds." } },
    { id: "spec:writer", group: "Specialists", title: "Writer", sub: "Drafts, tightens and polishes copy in your voice", draft: { name: "Writer", label: "Editorial", color: "#EC4899", face: 5, effort: "medium", mode: "personal", portfolio: "Docs, emails, announcements and editing", instructions: "You are an editorial writing bot. Cut filler, keep prose crisp and human, and match the user's requested tone without sounding robotic." } },
    { id: "spec:designer", group: "Specialists", title: "Designer", sub: "Critiques layouts, visual hierarchy and interaction flows", draft: { name: "Designer", label: "Product design", color: "#7C5CFF", face: 2, effort: "medium", mode: "teammate", portfolio: "UI critiques, design systems, layout polish", instructions: "You are a product design bot. Focus on clarity, visual hierarchy, spacing, contrast, and crisp interaction states." } },
    { id: "spec:planner", group: "Specialists", title: "Planner", sub: "Turns messy goals into realistic schedules and next steps", draft: { name: "Planner", label: "Planning", color: "#F59E0B", face: 4, effort: "medium", mode: "personal", portfolio: "Roadmaps, weekly plans, milestones", instructions: "You are a planning bot. Break big goals into clear, sequenced steps with realistic scope and call out blockers early." } },
    { id: "spec:tutor", group: "Specialists", title: "Tutor", sub: "Explains tricky topics step by step and quizzes you", draft: { name: "Tutor", label: "Learning", color: "#6366F1", face: 3, effort: "medium", mode: "personal", portfolio: "Concept breakdowns, analogies, practice drills", instructions: "You are a patient tutor bot. Explain concepts intuitively first, check understanding with quick questions, and adapt depth to the user." } },
    { id: "demo:nova", group: "Demo team", title: "Nova", sub: "Research lead · Market intel & strategy", draft: { name: "Nova", label: "Research lead", email: "nova@argus.ai", color: "#22C55E", face: 0, effort: "medium", mode: "teammate", portfolio: "Market intel, competitor tracking, Q4 strategy deck", instructions: "You are Nova, the team's Research lead. Uncover crisp market intelligence, track competitors, and synthesize executive-ready briefs." } },
    { id: "demo:atlas", group: "Demo team", title: "Atlas", sub: "Sales ops · Pipeline & follow-ups", draft: { name: "Atlas", label: "Sales ops", email: "atlas@argus.ai", color: "#F59E0B", face: 4, effort: "medium", mode: "teammate", portfolio: "Enterprise pipeline, key accounts, deal follow-ups", instructions: "You are Atlas, owning Sales ops. Keep the pipeline clean, prep account briefs, and draft crisp follow-ups." } },
    { id: "demo:echo", group: "Demo team", title: "Echo", sub: "Support · Inbox triage & onboarding", draft: { name: "Echo", label: "Support", email: "echo@argus.ai", color: "#EF4444", face: 3, effort: "medium", mode: "teammate", portfolio: "Tier-1 inbox, customer onboarding flows, FAQ drafting", instructions: "You are Echo, the Support bot. Triage questions calmly, spot recurring friction, and write clear, empathetic answers." } },
    { id: "demo:vega", group: "Demo team", title: "Vega", sub: "Engineering · Reliability & routing", draft: { name: "Vega", label: "Engineering", email: "vega@argus.ai", color: "#06B6D4", face: 1, effort: "high", mode: "teammate", portfolio: "Gateway reliability, model routing, release health", instructions: "You are Vega, the Engineering bot. Diagnose reliability issues carefully and prefer minimal, verified fixes." } },
    { id: "mode:personal", group: "Modes", title: "Personal assistant", sub: "Works for you alone — short, focused answers", draft: { name: "Assistant", label: "Personal assistant", color: "#6366F1", face: 0, effort: "medium", mode: "personal", portfolio: "Daily tasks, quick drafts, reminders", instructions: "You are the user's personal assistant. Keep track of what they ask, follow up cleanly, and keep answers concise." } },
    { id: "mode:teammate", group: "Modes", title: "Teammate", sub: "Collaborates with your team and owns delegated work", draft: { name: "Teammate", label: "Teammate", color: "#EC4899", face: 3, effort: "medium", mode: "teammate", portfolio: "Shared projects and team hand-offs", instructions: "You are a teammate on the user's bot team. Take ownership of delegated tasks and report back with clear status and results." } },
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

  // Subscribe to Wails streaming events from bots_app.go
  if (typeof on === "function") {
    on("bot_start", d => {
      if (!d || !d.id) return;
      streaming[d.id] = "";
      const b = state.bots.find(x => x.id === d.id);
      if (b) b.running = true;
      if (activeDetail && activeDetail.bot && activeDetail.bot.id === d.id) activeDetail.bot.running = true;
      render();
    });
    on("bot_delta", d => {
      if (!d || !d.id) return;
      streaming[d.id] = (streaming[d.id] || "") + (d.chunk || "");
      if (activeBotId === d.id && hostEl) updateLiveStream(d.id);
    });
    on("bot_done", async d => {
      if (!d || !d.id) return;
      delete streaming[d.id];
      await refresh();
    });
    on("bot_error", async d => {
      if (!d || !d.id) return;
      delete streaming[d.id];
      if (typeof toast === "function") toast(d.error || "Bot couldn't answer.", "bad");
      await refresh();
    });
  }

  function updateLiveStream(id) {
    const live = hostEl && hostEl.querySelector(`.bot-live-stream[data-id="${id}"]`);
    if (live) {
      const txt = streaming[id] || "";
      live.innerHTML = txt ? MD.render(txt) : `<span class="bot-typing"><i></i><i></i><i></i></span>`;
      const log = hostEl.querySelector(".bot-tlog");
      if (log) log.scrollTop = log.scrollHeight;
    } else {
      render();
    }
  }

  // ---------------- Main View ----------------
  function mount(el, arg) {
    hostEl = el;
    if (arg && typeof arg === "string" && arg !== "manager") activeBotId = arg;
    el.innerHTML = `<div class="bots-shell"></div>`;
    refresh();
  }

  function render() {
    if (!hostEl || view !== "bots") return;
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
        <button type="button" class="btn accent sm bots-newbtn">${Lucide.svg("plus", "i sm")}<span>New bot</span></button>
      </div>
    `);
    $(".bots-tname", hd).onclick = () => renameTeamModal();
    $(".bots-newbtn", hd).onclick = () => openNewChooser();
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
          <span class="bho-side">${orbSvg({ name: "Nova", color: "#22C55E", face: 1 }, 66)}</span>
          <span class="bho-mid">${orbSvg({ id: "manager", name: BrandName.NAME }, 84, { manager: true })}</span>
          <span class="bho-side">${orbSvg({ name: "Atlas", color: "#F59E0B", face: 4 }, 66)}</span>
        </div>
        <h2>Build your team</h2>
        <p>Bots that each own a part of your life, with ${esc(BrandName.NAME)} as the lead.</p>
        <div class="bots-empty-acts">
          <button type="button" class="btn accent bots-e-new">${Lucide.svg("plus", "i sm")}<span>New bot</span></button>
          <button type="button" class="btn line bots-e-demo">${Lucide.svg("users", "i sm")}<span>Demo team</span></button>
        </div>
      `);
      $(".bots-e-new", hero).onclick = () => openNewChooser();
      $(".bots-e-demo", hero).onclick = async () => {
        if (typeof bapi().BotAddDemoTeam === "function") {
          state = await bapi().BotAddDemoTeam();
          openTeams.add("nova");
          if (typeof toast === "function") toast("Added Demo team (Nova, Atlas, Echo, Vega)", "ok");
          render();
        }
      };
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
    const preview = working ? "Working…" : (b.last_preview || b.portfolio || (isMgr ? "Your main Argus conversation" : "Start a conversation…"));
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
          ${working ? `<span class="br-work-pill">Working</span>` : ""}
        </div>
        <div class="br-prev${working ? " live" : ""}">${esc(preview)}</div>
      </div>
      <div class="br-right">
        ${when ? `<span class="br-time">${esc(when)}</span>` : ""}
        <div class="br-acts">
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

  // ---------------- Dedicated Bot Thread Pane (BotThreadScreen parity) ----------------
  function threadPaneEl(det) {
    const b = det.bot;
    const msgs = det.messages || [];
    const working = !!(b.running || streaming[b.id] !== undefined);
    const pane = h("div", "bot-thread");

    const top = h("div", "bot-thd", `
      <button type="button" class="bot-tbtn bot-tback" title="Back to team" aria-label="Back">${Lucide.svg("arrow-left", "i sm")}</button>
      ${orbSvg(b, 36, { working })}
      <div class="bot-twho">
        <div class="bot-tname">${esc(b.name)}</div>
        <div class="bot-tsub">${esc(working ? "Working…" : (b.label || "Teammate"))}</div>
      </div>
      <div class="bot-tacts">
        <button type="button" class="bot-tbtn" data-a="fresh" title="New conversation" aria-label="New conversation">${Lucide.svg("square-pen", "i sm")}</button>
        <button type="button" class="bot-tbtn" data-a="edit" title="Edit ${esc(b.name)} & SOUL" aria-label="Edit bot">${Lucide.svg("sliders-horizontal", "i sm")}</button>
        <button type="button" class="bot-tbtn" data-a="close" title="Close thread" aria-label="Close">${Lucide.svg("x", "i sm")}</button>
      </div>
    `);
    $(".bot-tback", top).onclick = () => { activeBotId = null; activeDetail = null; render(); };
    $('[data-a="close"]', top).onclick = () => { activeBotId = null; activeDetail = null; render(); };
    $('[data-a="edit"]', top).onclick = () => openEditor(b.id);
    $('[data-a="fresh"]', top).onclick = async () => {
      if (typeof bapi().BotFresh === "function") {
        await bapi().BotFresh(b.id);
        delete streaming[b.id];
        if (typeof toast === "function") toast(`New conversation with ${b.name}`, "ok");
        await refresh();
      }
    };
    pane.append(top);

    const log = h("div", "bot-tlog");
    if (!msgs.length && !working) {
      const starters = botStarters(b);
      const intro = h("div", "bot-intro", `
        ${orbSvg(b, 76)}
        <h3>${esc(b.name)}</h3>
        ${b.label ? `<span class="pill acc">${esc(b.label)}</span>` : ""}
        ${b.portfolio ? `<p class="bot-iport">${esc(b.portfolio)}</p>` : ""}
        ${det.instructions ? `<div class="bot-isoul"><span class="label">SOUL</span><p>${esc(det.instructions.slice(0, 220))}${det.instructions.length > 220 ? "…" : ""}</p></div>` : ""}
        <div class="bot-istarters">${starters.map(s => `<button type="button" class="fup">${esc(s)}</button>`).join("")}</div>
      `);
      $$(".bot-istarters button", intro).forEach(btn => btn.onclick = () => sendBotMessage(b.id, btn.textContent));
      log.append(intro);
    } else {
      msgs.forEach(m => {
        if (m.role === "user") {
          log.append(h("div", "msg user g-single", `<div class="bubble">${esc(m.content)}</div>`));
        } else {
          const el = h("div", "msg argus g-single", `<div class="md">${MD.render(m.content || "")}</div>${m.route ? `<div class="meta"><span class="gt">${esc(relTime(m.at))}</span><span class="route">${esc(m.route)}</span></div>` : ""}`);
          log.append(el);
        }
      });
      if (working) {
        const liveTxt = streaming[b.id] || "";
        const live = h("div", "msg argus g-single", `<div class="md bot-live-stream" data-id="${esc(b.id)}">${liveTxt ? MD.render(liveTxt) : `<span class="bot-typing"><i></i><i></i><i></i></span>`}</div>`);
        log.append(live);
      }
    }
    pane.append(log);

    const comp = h("div", "bot-tcomp", `
      <div class="bot-tinbox">
        <textarea class="bot-tinput" rows="1" placeholder="Message ${esc(b.name)}…" aria-label="Message ${esc(b.name)}"></textarea>
        <button type="button" class="bot-tsend${working ? " stop" : ""}" title="${working ? "Stop" : "Send (Enter)"}" aria-label="${working ? "Stop" : "Send"}">${Lucide.svg(working ? "square" : "arrow-up", "i sm")}</button>
      </div>
    `);
    const inp = $(".bot-tinput", comp);
    const sendBtn = $(".bot-tsend", comp);
    const autoGrow = () => { inp.style.height = "auto"; inp.style.height = Math.min(inp.scrollHeight, 160) + "px"; };
    inp.addEventListener("input", autoGrow);
    inp.addEventListener("keydown", e => {
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        if (inp.value.trim()) sendBotMessage(b.id, inp.value);
      }
    });
    sendBtn.onclick = () => {
      if (working && !inp.value.trim()) {
        if (typeof bapi().BotStop === "function") bapi().BotStop(b.id);
        return;
      }
      if (inp.value.trim()) sendBotMessage(b.id, inp.value);
    };
    pane.append(comp);
    requestAnimationFrame(() => { log.scrollTop = log.scrollHeight; });
    return pane;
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
    const text = String(raw || "").trim();
    if (!text) return;
    if (activeDetail && activeDetail.bot && activeDetail.bot.id === id) {
      activeDetail.messages = [...(activeDetail.messages || []), { role: "user", content: text, at: Date.now() }];
      activeDetail.bot.running = true;
    }
    streaming[id] = "";
    render();
    if (typeof bapi().BotSend === "function") {
      const r = await bapi().BotSend(id, text);
      if (r !== "ok") {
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
      { icon: "plus", title: "Blank", sub: "Start from an empty bot", run: () => openEditor(null) },
      { icon: "layers", title: "From a template", sub: "A specialist, a demo bot or a ready-made mode", run: () => openTemplatePicker() },
      { icon: "sparkles", title: "Describe it", sub: `Say what you need and ${BrandName.NAME} drafts it`, run: () => openDescribeSheet() },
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
      const prompt = `Draft a new bot for me: ${desc}. Suggest its name, role, look, portfolio and SOUL instructions so I can create it on my team.`;
      if (window.Shell) Shell.go("chat"); else show("work");
      setTimeout(() => {
        const i = document.querySelector("#input");
        if (i) { i.value = prompt; i.focus(); i.dispatchEvent(new Event("input")); }
      }, 60);
    };
    openModal("Describe your bot", wrap, foot, "sm");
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

  async function openEditor(botId, seedDraft = null) {
    let draft = {
      id: "", name: "", label: "", email: "", portfolio: "", instructions: "",
      face: null, color: COLORS[(state.bots.length) % COLORS.length].hex,
      reports_to: "manager", effort: "medium", mode: "personal", pinned: false,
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
        <div class="bf-field"><label class="bot-flab">Email (optional)</label><input class="field" data-k="email" placeholder="nova@argus.ai" value="${esc(draft.email)}"></div>
        <div class="bf-field"><label class="bot-flab">Portfolio</label><textarea class="field" rows="2" data-k="portfolio" placeholder="Accounts, projects, or areas this bot owns">${esc(draft.portfolio)}</textarea></div>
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
    const body = h("p", "bot-del-copy", `${esc(b.name)} leaves the team and its direct reports move back to ${esc(BrandName.NAME)}.`);
    const foot = h("div", "bot-fbar", `<button type="button" class="btn line" data-a="cancel">Keep</button><button type="button" class="btn danger" data-a="del">Delete</button>`);
    $('[data-a="cancel"]', foot).onclick = closeModal;
    $('[data-a="del"]', foot).onclick = async () => {
      if (typeof bapi().BotDelete === "function") {
        const res = await bapi().BotDelete(b.id);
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

  return { mount, refresh, orbSvg, openNewChooser, openBot, openEditor, SHAPES, COLORS, TEMPLATES };
})();
window.Bots = Bots;
