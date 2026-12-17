// Concept 04 Desktop Rails (rails.js):
// 1. Left Side: Expandable & closable Team / Bots panel (expanded 260px | compact 60px BotOrb dock | closed)
//    with real SVG BotOrbs (Argus Lead + user bots), Teams/Agents switch, + New bot, and direct thread opening.
// 2. Right Side: Floating frosted-glass Overview card (Browser, Files, Changes/Diffs, Terminal, Connectors,
//    Subagents, Background Tasks) modeled after the compact right-hand workspace drawer.
const Rails = (() => {
  const vw = () => (window.ArgusWM && ArgusWM.width) ? ArgusWM.width() : window.innerWidth; // window width in desktop mode

  const TEAM_KEY = "argus-team-rail";
  const OVER_KEY = "argus-overview-rail";
  const FILTER_KEY = "argus-team-filter";

  // 0.26.4: with no saved choice the team rail starts compact, and opens wide only once the team
  // has more than its lead (a one-member "My team" panel beside a solo chat explained nothing).
  const teamSaved = localStorage.getItem(TEAM_KEY);
  // 0.28.0: the rail also holds your chats (Chats tab, the default). With no saved choice it starts open on
  // Chats; on Teams / Agents it keeps 0.26.4's rule (compact, wide once the team has more than its lead).
  const savedFilter0 = localStorage.getItem(FILTER_KEY);
  const onChats0 = !savedFilter0 || savedFilter0 === "chats";
  let teamState = teamSaved || (onChats0 ? "expanded" : "compact");
  if (!["expanded", "compact", "closed"].includes(teamState)) teamState = "expanded";
  let overOpen = localStorage.getItem(OVER_KEY);
  overOpen = overOpen === null ? vw() >= 1180 : overOpen === "open";
  const savedFilter = localStorage.getItem(FILTER_KEY);
  let teamFilter = ["agents", "teams", "chats"].includes(savedFilter) ? savedFilter : "chats";
  let chatsBox = null; // the Chats tab's list, kept across renders so search keeps its focus (chats.js)
  let chatsUnseen = false;

  let botsCache = [];
  let teamName = "My team";
  let activeBotId = null;
  let jobsCache = [];
  // Unreleased: rows taken off Background Tasks (× on a row, Clear in the header). jobs-logic.js; a stub without it.
  const JL = window.ArgusJobsLogic;
  const jobGone = JL ? JL.Removals() : { visible: l => l };
  let reqSeq = 0;
  let collapsedGroups = new Set();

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
        teams.push({ id: b.id, lead: b, members: mem });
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

  const rApi = () => (window.go && window.go.main && window.go.main.App) || {};
  const ic = (name, cls = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "");

  // ---------- top bar toggles ----------
  function mountToggles() {
    const top = $("#top");
    if (!top) return;

    if (!$("#teamRailBtn")) {
      const btn = h("button", "chip shicon rail-toggle", `${ic("panel-left", "i sm")}<span class="rail-dot" hidden></span>`);
      btn.id = "teamRailBtn";
      btn.type = "button";
      btn.title = "Toggle the left panel";
      btn.setAttribute("aria-label", "Toggle the left panel");
      btn.onclick = e => { e.stopPropagation(); toggleSide("left"); };
      top.prepend(btn);
    }

    if (!$("#overviewRailBtn")) {
      const btn = h("button", "chip shicon rail-toggle", `${ic("panel-right", "i sm")}<span class="rail-dot" hidden></span>`);
      btn.id = "overviewRailBtn";
      btn.type = "button";
      btn.title = "Toggle the right panel";
      btn.setAttribute("aria-label", "Toggle the right panel");
      btn.onclick = e => { e.stopPropagation(); toggleSide("right"); };
      const av = $("#avatar");
      if (av) av.before(btn);
      else top.append(btn);
    }
  }

  // v0.24.1: in a narrow window the team rail shows compact (icons) without changing the saved choice, so the
  // middle never gets squeezed to a sliver; widen the window and it opens again.
  const NARROW = 1040;
  let userWide = false; // the user opened it anyway while narrow
  const effTeam = () => (teamState === "expanded" && vw() < NARROW && !userWide) ? "compact" : teamState;
  let lastEff = null;
  // The Overview floats over the page when narrow, so it starts closed there until it is opened.
  const OV_NARROW = 1240;
  let overNarrowOpen = false;
  const effOver = () => overOpen && (vw() >= OV_NARROW || overNarrowOpen);
  let lastOver = null;
  window.addEventListener("resize", () => {
    if (vw() >= NARROW) userWide = false;
    if (vw() >= OV_NARROW) overNarrowOpen = false;
    if (effTeam() === lastEff && effOver() === lastOver) return;
    applyState(); renderTeam();
  });

  function applyState() {
    const teamEl = $("#teamRail");
    const overEl = $("#overviewRail");
    if (teamEl) {
      lastEff = effTeam();
      teamEl.dataset.state = lastEff;
      teamEl.hidden = lastEff === "closed";
    }
    if (overEl) {
      lastOver = effOver();
      overEl.dataset.open = lastOver ? "1" : "0";
      overEl.hidden = !lastOver;
    }
    syncToggles();
    document.body.classList.toggle("has-team-rail", teamState !== "closed");
    document.body.classList.toggle("has-overview-rail", effOver());
  }

  function setTeamState(next) {
    teamState = next;
    userWide = false;
    try { localStorage.setItem(TEAM_KEY, teamState); } catch (e) {}
    applyState();
    renderTeam();
  }

  // 0.40.1 the owner: "Overview and team panel should switch based on where it is." The top bar's left toggle opens and
  // closes whatever is docked on the left, the right toggle whatever is docked on the right (see panels.js). With the
  // default layout that is still Team on the left and Overview on the right. A panel that floats, or a side with
  // neither panel on it, falls back to that default.
  const SIDE_DEFAULT = { team: "left", overview: "right" };
  const placeOf = id => { const g = window.Panels && Panels.groupOf && Panels.groupOf(id); return g && (g.place === "left" || g.place === "right") ? g.place : null; };
  const isOpen = id => id === "team" ? teamState !== "closed" : effOver();
  function sideMembers(side) {
    const docked = ["team", "overview"].filter(id => placeOf(id) === side);
    if (docked.length) return docked;
    return ["team", "overview"].filter(id => !placeOf(id) && SIDE_DEFAULT[id] === side);
  }
  function toggleSide(side) {
    const mine = sideMembers(side);
    if (!mine.length) return;
    const anyOpen = mine.some(isOpen);
    mine.forEach(id => {
      if (isOpen(id) !== !anyOpen) id === "team" ? toggleTeam() : toggleOverview();
    });
  }
  let ovActivity = ""; // what the Overview has going on ("2 jobs running"), set by renderOverview
  function syncToggles() {
    [["left", "#teamRailBtn"], ["right", "#overviewRailBtn"]].forEach(([side, sel]) => {
      const b = $(sel); if (!b) return;
      const mine = sideMembers(side);
      const names = mine.map(id => id === "team" ? "Team" : "Overview").join(" and ");
      // 2026-12-09: "can we make the docker on the side with nothing disappear and appear only when something
      // is actually there". A side with no panel docked on it shows no toggle at all (it used to show a dead one).
      b.hidden = !mine.length;
      b.disabled = !mine.length;
      b.classList.toggle("on", mine.some(isOpen));
      // 2026-12-09: "the right dock expander has a green dot but nothing is docked there". The dot is the
      // Overview's activity (changes, running agents, background jobs), so it sits on the toggle that opens the
      // Overview, wherever it is docked, and the tooltip says what is going on.
      const dot = b.querySelector(".rail-dot");
      const ovHere = mine.includes("overview");
      if (dot) dot.hidden = !(ovHere && ovActivity);
      const t = names ? `Toggle ${names}` + (ovHere && ovActivity ? ` (${ovActivity})` : "") : `Nothing docked on the ${side}`;
      b.title = t; b.setAttribute("aria-label", t);
    });
  }
  window.addEventListener("panels:layout", () => syncToggles());
  window.addEventListener("load", () => setTimeout(syncToggles, 0));

  function toggleTeam() {
    if (teamState === "closed") setTeamState("expanded");
    else if (effTeam() === "compact") setTeamState(vw() < NARROW ? "closed" : "expanded");
    else setTeamState("closed");
  }

  function setOverview(open) {
    overOpen = !!open;
    try { localStorage.setItem(OVER_KEY, overOpen ? "open" : "closed"); } catch (e) {}
    applyState();
    if (overOpen) refreshOverview();
  }

  function toggleOverview() {
    if (vw() < OV_NARROW) { const open = !effOver(); overNarrowOpen = open; if (open && !overOpen) setOverview(true); else { applyState(); if (open) refreshOverview(); } return; }
    setOverview(!overOpen);
  }

  // ---------- Left Team Rail ----------
  // Bots is a Store app (store.js): until it is added the rail is Chats only, with the lead's orb and no team tabs.
  const botsOn = () => !window.ArgusStore || ArgusStore.installed("bots");
  function fallbackBots() {
    return [{
      id: "manager", kind: "manager", name: window.BrandName ? BrandName.NAME : "Argus",
      label: "Lead", color: "#3466FF", face: 0, enabled: true,
      portfolio: "Runs the team, routes work & keeps track of what you need.",
    }];
  }

  async function refreshTeam() {
    if (!botsOn()) { botsCache = fallbackBots(); renderTeam(); return; }
    try {
      if (typeof rApi().BotsList === "function") {
        const res = await rApi().BotsList();
        if (res && Array.isArray(res.bots) && res.bots.length) {
          teamName = res.team_name || "My team";
          botsCache = res.bots;
          if (!teamSaved && teamState === "compact" && res.bots.length > 1 && vw() >= 1080) teamState = "expanded";
        }
      }
    } catch (e) {}
    if (!botsCache.length) botsCache = fallbackBots();
    renderTeam();
  }

  function openManagerChat() {
    activeBotId = "manager";
    if (window.Shell) Shell.go("chat");
    else if (typeof show === "function") show("work");
    renderTeam();
  }

  async function openBotThread(id) {
    if (id === "manager") { openManagerChat(); return; }
    activeBotId = id;
    if (typeof show === "function") await show("bots");
    if (window.Bots && Bots.openBot) setTimeout(() => Bots.openBot(id), 30);
    renderTeam();
  }

  function openNewBot() {
    if (window.Bots && Bots.openNewChooser) {
      if (!viewShown("bots") && typeof show === "function") {
        show("bots").then(() => setTimeout(() => Bots.openNewChooser(), 40));
      } else {
        Bots.openNewChooser();
      }
    } else if (typeof show === "function") {
      show("bots");
    }
  }

  function orbMarkup(bot, size) {
    if (window.Bots && Bots.orbSvg) return Bots.orbSvg(bot, size, { manager: bot.id === "manager" });
    const bg = bot.id === "manager" ? "#3466FF" : (bot.color || "#7C5CFF");
    return `<span class="rt-orb-fb" style="width:${size}px;height:${size}px;background:${bg}"></span>`;
  }

  function renderTeam() {
    const el = $("#teamRail");
    if (!el || teamState === "closed") return;
    const team = botsOn();
    const bots = team && botsCache.length ? botsCache : fallbackBots();
    if (!team && teamFilter !== "chats") teamFilter = "chats";
    const curView = typeof view !== "undefined" ? view : "";
    const inMainChat = curView === "work" && !(typeof S !== "undefined" && S && S.project);

    if (effTeam() === "compact") {
      el.innerHTML = `
        <div class="rt-compact">
          <button type="button" class="rt-ib" data-a="expand" title="Expand panel" aria-label="Expand panel">${ic("chevron-right", "i sm")}</button>
          <button type="button" class="rt-ib rt-cchats${chatsUnseen ? " mcdot" : ""}" data-a="chats" title="Chats" aria-label="Chats">${ic("history", "i sm")}</button>
          <button type="button" class="rt-ib" data-a="newchat" title="New chat (Ctrl+N)" aria-label="New chat">${ic("square-pen", "i sm")}</button>
          <div class="rt-cdiv"></div>
          <div class="rt-clist">
            ${bots.map(b => {
              const on = b.id === "manager" ? (inMainChat || activeBotId === "manager" && curView === "work") : (curView === "bots" && activeBotId === b.id);
              return `<button type="button" class="rt-corb${on ? " on" : ""}${b.running ? " live" : ""}" data-id="${esc(b.id)}" title="${esc(b.name)}${b.label ? " · " + esc(b.label) : ""}">${orbMarkup(b, 34)}</button>`;
            }).join("")}
          </div>
          ${team ? `<button type="button" class="rt-ib rt-cadd" data-a="new" title="New bot" aria-label="New bot">${ic("plus", "i sm")}</button>` : ""}
        </div>
      `;
      const exp = $('[data-a="expand"]', el);
      if (exp) exp.onclick = () => { if (teamState === "expanded" && vw() < NARROW) { userWide = true; applyState(); renderTeam(); } else setTeamState("expanded"); };
      const add = $('[data-a="new"]', el);
      if (add) add.onclick = openNewBot;
      $('[data-a="chats"]', el).onclick = () => { teamFilter = "chats"; try { localStorage.setItem(FILTER_KEY, teamFilter); } catch (e) {} if (vw() < NARROW) { userWide = true; applyState(); renderTeam(); } else setTeamState("expanded"); };
      $('[data-a="newchat"]', el).onclick = () => window.Chats && Chats.newChat();
      $$(".rt-corb", el).forEach(b => b.onclick = () => openBotThread(b.dataset.id));
      return;
    }

    const mgr = bots.find(b => b.id === "manager") || bots[0];
    const others = bots.filter(b => b.id !== mgr.id);

    const rowHtml = (b, extraCls = "") => {
      const isMgr = b.id === "manager";
      const on = isMgr ? inMainChat : (curView === "bots" && activeBotId === b.id);
      const sub = b.last_preview || b.portfolio || b.label || "";
      const orbSz = extraCls.includes("is-mem") ? 28 : 34;
      return `<button type="button" class="rt-row${isMgr ? " is-mgr" : ""}${extraCls ? " " + extraCls : ""}${on ? " on" : ""}${b.running ? " live" : ""}" data-id="${esc(b.id)}">
        <span class="rt-orb">${orbMarkup(b, orbSz)}</span>
        <span class="rt-meta">
          <span class="rt-rtop">
            <span class="rt-rname">${esc(b.name)}</span>
            ${b.label ? `<span class="rt-role">${esc(b.label)}</span>` : ""}
          </span>
          ${sub ? `<span class="rt-sub">${esc(sub)}</span>` : ""}
        </span>
      </button>`;
    };

    let listHtml = rowHtml(mgr);
    if (teamFilter === "teams") {
      const { teams, solo } = groupTeams(bots);
      teams.forEach(t => {
        const all = [t.lead, ...t.members];
        const open = !collapsedGroups.has(t.id);
        const anyLive = all.some(b => b.running);
        const stack = all.slice(0, 3).map(b => `<span class="rt-sorb">${orbMarkup(b, 24)}</span>`).join("");
        const roles = [...new Set(all.map(b => (b.label || "").trim()).filter(Boolean))].slice(0, 3).join(" · ");
        listHtml += `<div class="rt-group${open ? " open" : ""}" data-gid="${esc(t.id)}">
          <button type="button" class="rt-ghd" data-g="${esc(t.id)}" aria-expanded="${open}">
            <span class="rt-stack">${stack}</span>
            <span class="rt-gmeta">
              <span class="rt-gtop">
                <span class="rt-gname">${esc(teamTitle(t))}</span>
                <span class="rt-gcnt">${all.length}</span>
              </span>
              <span class="rt-gsub">${anyLive ? `<span class="rt-glive">Active</span> · ` : ""}${esc(roles || `${all.length} agents`)}</span>
            </span>
            <span class="rt-gchev">${ic("chevron-down", "i xs")}</span>
          </button>
          ${open ? `<div class="rt-gmem">${all.map((b, i) => rowHtml(b, i === 0 ? "is-mem is-lead" : "is-mem")).join("")}</div>` : ""}
        </div>`;
      });
      if (solo.length) {
        if (teams.length) listHtml += `<div class="rt-seclbl">Solo agents</div>`;
        listHtml += solo.map(b => rowHtml(b)).join("");
      }
    } else {
      const flat = others.slice().sort((a, b) => (a.name || "").localeCompare(b.name || ""));
      listHtml += flat.map(b => rowHtml(b)).join("");
    }

    const chats = teamFilter === "chats" && !!window.Chats;
    el.innerHTML = `
      <div class="rt-inner">
        <div class="rt-hd">
          <div class="rt-htitle">
            <span class="rt-name">${chats ? "Chats" : esc(teamName)}</span>
            ${chats ? "" : `<span class="rt-cnt">${bots.length}</span>`}
          </div>
          <div class="rt-hacts">
            ${chats ? `<button type="button" class="rt-ib" data-a="newchat" title="New chat (Ctrl+N)" aria-label="New chat">${ic("square-pen", "i sm")}</button>`
              : `<button type="button" class="rt-ib" data-a="new" title="New bot" aria-label="New bot">${ic("plus", "i sm")}</button>`}
            <button type="button" class="rt-ib" data-a="compact" title="Collapse to orbs" aria-label="Collapse to orbs">${ic("chevron-left", "i sm")}</button>
            <button type="button" class="rt-ib" data-a="close" title="Close Team panel" aria-label="Close Team panel">${ic("x", "i sm")}</button>
          </div>
        </div>
        <div class="rt-tabs">
          ${window.Chats ? `<button type="button" class="rt-tab${chats ? " on" : ""}${chatsUnseen ? " mcdot" : ""}" data-f="chats">Chats</button>` : ""}
          ${team ? `<button type="button" class="rt-tab${teamFilter === "teams" ? " on" : ""}" data-f="teams">Teams</button>
          <button type="button" class="rt-tab${teamFilter === "agents" ? " on" : ""}" data-f="agents">Agents</button>` : ""}
          <span class="grow"></span>
          ${chats ? "" : `<button type="button" class="rt-manage" data-a="all" title="Open full Team workspace">Manage</button>`}
        </div>
        ${chats ? `<div class="rt-chats-slot"></div>` : `<div class="rt-list">${listHtml}</div>`}
        ${chats ? `<div class="rt-foot"><button type="button" class="rt-demo rt-newchat" data-a="newchat">${ic("square-pen", "i sm")}<span>New chat</span></button></div>`
          : others.length === 0 ? `<div class="rt-foot">
          <button type="button" class="rt-demo" data-a="demo">${ic("user-plus", "i sm")}<span>Meet your team</span></button>
        </div>` : ""}
      </div>
    `;

    const nb = $('[data-a="new"]', el); if (nb) nb.onclick = openNewBot;
    $$('[data-a="newchat"]', el).forEach(b => b.onclick = () => window.Chats && Chats.newChat());
    $('[data-a="compact"]', el).onclick = () => setTeamState("compact");
    $('[data-a="close"]', el).onclick = () => setTeamState("closed");
    const all = $('[data-a="all"]', el); if (all) all.onclick = () => { if (typeof show === "function") show("bots"); };
    if (chats) {
      const first = !chatsBox;
      if (first) chatsBox = h("div", "rt-chats");
      $(".rt-chats-slot", el).replaceWith(chatsBox);
      if (first) Chats.mount(chatsBox); else Chats.refresh();
    }
    $$(".rt-tab", el).forEach(t => t.onclick = () => {
      teamFilter = t.dataset.f;
      try { localStorage.setItem(FILTER_KEY, teamFilter); } catch (e) {}
      renderTeam();
    });
    $$(".rt-ghd", el).forEach(g => g.onclick = () => {
      const id = g.dataset.g;
      if (collapsedGroups.has(id)) collapsedGroups.delete(id);
      else collapsedGroups.add(id);
      renderTeam();
    });
    $$(".rt-row", el).forEach(r => r.onclick = () => openBotThread(r.dataset.id));
    const demoBtn = $('[data-a="demo"]', el);
    if (demoBtn) {
      // 0.25.0: the old button called a BotSeedDemo that never existed; it now opens the starter picker.
      demoBtn.onclick = () => { if (typeof show === "function") show("bots"); };
    }
  }

  // ---------- Right Overview Rail (Browser, Files, Diffs, Terminal, Connectors, Subagents, Tasks) ----------
  // 0.35.0: one entry per job. job_log's list is "Job 2 [running 4s] npm run dev" over an indented last line; before,
  // each job counted twice (its header and its last line) in Background Tasks.
  function parseJobs(raw) {
    if (!raw || typeof raw !== "string") return [];
    const lines = raw.split("\n").map(s => s.trim()).filter(Boolean);
    const out = [];
    for (const l of lines) {
      if (/^no (background )?jobs/i.test(l)) continue;
      if (/^Job \d+ \[/.test(l)) out.push(l);
    }
    return out;
  }

  // "Job 2 [running 4m12s] pnpm dev" reads "pnpm dev · running 4m12s" in the Overview (no debug brackets).
  function jobLabel(l) {
    const m = /^Job \d+ \[([^\]]+)\] (.*)$/.exec(l);
    return m ? m[2] + " · " + m[1] : l;
  }
  const jobRunning = l => /^Job \d+ \[running/.test(l);

  async function refreshOverview() {
    const seq = ++reqSeq;
    try {
      if (typeof rApi().Jobs === "function") {
        const txt = await rApi().Jobs();
        if (seq === reqSeq) jobsCache = parseJobs(txt);
      }
    } catch (e) {}
    renderOverview();
  }

  // Unreleased: × on a row removes that job (the app stops a running one first); Clear removes every finished one.
  async function removeJob(id) {
    if (!JL) return;
    const r = await JL.removeJob(rApi(), jobGone, id, renderOverview);
    if (r && !r.removed && r.error && !/^No job \d+/.test(r.error)) jobNote = r.error;
    refreshOverview();
  }
  async function clearJobs() {
    if (!JL) return;
    await JL.clearFinished(rApi(), jobGone, jobsCache, renderOverview);
    refreshOverview();
  }
  let jobNote = ""; // why a row is still there (a running job that didn't stop), shown once under the list

  function renderOverview() {
    const chg = (window.Changes && Changes.state) || { files: [], total_added: 0, total_removed: 0 };
    const diffCount = (chg.files && chg.files.length) || 0;
    const subList = (window.Agents && Agents.recs) ? Object.values(Agents.recs) : [];
    const runningSubs = subList.filter(r => r && r.v && (r.v.status === "running" || r.v.status === "queued"));
    const jobsShown = jobGone.visible(jobsCache); // without rows being removed or already removed
    const jobCount = jobsShown.length;
    const runningJobs = jobsShown.filter(jobRunning).length; // finished jobs stay listed but aren't "running"
    const finishedJobs = jobsShown.filter(l => /^Job \d+ \[exited/.test(l)).length;

    const plural = (k, one, many) => `${k} ${k === 1 ? one : many}`;
    ovActivity = [
      diffCount > 0 ? plural(diffCount, "changed file", "changed files") : "",
      runningSubs.length > 0 ? plural(runningSubs.length, "agent running", "agents running") : "",
      runningJobs > 0 ? plural(runningJobs, "job running", "jobs running") : "",
    ].filter(Boolean).join(", ");
    syncToggles();

    const el = $("#overviewRail");
    if (!el || !overOpen) return;

    const curView = typeof view !== "undefined" ? view : "";
    const onRow = k => curView === k || (window.Dock && Dock.kind === k);
    const diffStats = diffCount > 0
      ? `<span class="ov-diff-stat">${chg.total_added ? `<span class="da">+${chg.total_added}</span>` : ""}${chg.total_removed ? `<span class="dd">-${chg.total_removed}</span>` : ""}</span><span class="ov-badge">${diffCount}</span>`
      : `<span class="ov-muted">Clean</span>`;

    const subHtml = subList.length
      ? subList.slice(0, 3).map(r => {
          const v = r.v || {};
          return `<button type="button" class="ov-task" data-a="sub" data-h="${esc(v.handle || "")}">
            <span class="ov-sdot${v.status === "running" ? " live" : ""}"></span>
            <span class="ov-tname">${esc(v.handle || "agent")}</span>
            <span class="ov-tmeta">${esc(v.status || "done")}</span>
          </button>`;
        }).join("")
      : `<div class="ov-empty">No active background agents</div>`;

    const jobsHtml = jobCount
      ? jobsShown.slice(0, 3).map(j => {
          const id = (/^Job (\d+) \[/.exec(j) || [])[1] || "";
          return `
          <div class="ov-jrow">
            <button type="button" class="ov-task" data-a="jobs">
              <span class="ov-tic">${ic("square-terminal", "i xs")}</span>
              <span class="ov-tname">${esc(jobLabel(j))}</span>
            </button>
            ${id ? `<button type="button" class="ov-x" data-jx="${id}" title="${jobRunning(j) ? "Stop and remove" : "Remove"}" aria-label="Remove task">${ic("x", "i xs")}</button>` : ""}
          </div>`;
        }).join("")
      : `<div class="ov-empty">No running tasks</div>`;
    const jobNoteHtml = jobNote ? `<div class="ov-empty ov-jnote" role="status">${esc(jobNote)}</div>` : "";
    jobNote = "";

    el.innerHTML = `
      <div class="ov-card">
        <div class="ov-hd">
          <span class="ov-title">Overview</span>
          <button type="button" class="rt-ib" data-a="close" title="Close Overview" aria-label="Close Overview">${ic("x", "i sm")}</button>
        </div>

        <div class="ov-nav">
          <button type="button" class="ov-row${onRow("files") ? " on" : ""}" data-a="files">
            <span class="ov-ic">${ic("folder", "i sm")}</span>
            <span class="ov-lbl">Files</span><span class="ov-full" role="button" tabindex="-1" data-full="files" title="Open full view" aria-label="Open full view">${ic("maximize-2", "i xs")}</span>
          </button>
          <button type="button" class="ov-row" data-a="diffs">
            <span class="ov-ic">${ic("git-branch", "i sm")}</span>
            <span class="ov-lbl">Changes</span>
            <span class="ov-right">${diffStats}</span>
          </button>
          <button type="button" class="ov-row${onRow("terminal") ? " on" : ""}" data-a="terminal">
            <span class="ov-ic">${ic("square-terminal", "i sm")}</span>
            <span class="ov-lbl">Terminal</span><span class="ov-full" role="button" tabindex="-1" data-full="terminal" title="Open full view" aria-label="Open full view">${ic("maximize-2", "i xs")}</span>
          </button>
          <button type="button" class="ov-row${onRow("browser") ? " on" : ""}" data-a="browser">
            <span class="ov-ic">${ic("globe", "i sm")}</span>
            <span class="ov-lbl">Browser</span>
            <span class="ov-right"></span><span class="ov-full" role="button" tabindex="-1" data-full="browser" title="Open full view" aria-label="Open full view">${ic("maximize-2", "i xs")}</span>
          </button>
          <button type="button" class="ov-row${curView === "accounts" ? " on" : ""}" data-a="connectors">
            <span class="ov-ic">${ic("plug", "i sm")}</span>
            <span class="ov-lbl">Connectors</span>
            <span class="ov-right">${ic("chevron-right", "i xs")}</span>
          </button>
        </div>

        <div class="ov-sep"></div>

        <div class="ov-sec">
          <div class="ov-sechd">
            <span class="ov-seclbl">Subagents</span>
            <span class="ov-cnt">${subList.length}</span>
          </div>
          <div class="ov-tasks">${subHtml}</div>
        </div>

        <div class="ov-sep"></div>

        <div class="ov-sec">
          <div class="ov-sechd">
            <span class="ov-seclbl">Background Tasks</span>
            <span class="ov-cnt">${jobCount}</span>
            ${finishedJobs > 0 && JL ? `<button type="button" class="ov-clear" data-a="jclear" title="Remove finished tasks">Clear</button>` : ""}
          </div>
          <div class="ov-tasks">${jobsHtml}</div>${jobNoteHtml}
          <button type="button" class="ov-all" data-a="jobs">See all</button>
        </div>
      </div>
    `;

    $('[data-a="close"]', el).onclick = () => { if (vw() < OV_NARROW) { overNarrowOpen = false; applyState(); } else setOverview(false); };
    // 0.24.5: Files, Terminal and Browser open in the side pane beside the chat; the ⤢ on a row opens it full.
    const dockOr = k => { if (window.Dock) Dock.open(k); else if (typeof show === "function") show(k); };
    $$(".ov-full", el).forEach(f => f.onclick = ev => { ev.stopPropagation(); if (typeof show === "function") show(f.dataset.full); });
    $('[data-a="files"]', el).onclick = () => dockOr("files");
    $('[data-a="diffs"]', el).onclick = () => {
      if (typeof view !== "undefined" && view === "work" && window.Changes && Changes.toggleDrawer) {
        Changes.toggleDrawer();
      } else if (typeof show === "function") {
        show("files").then(() => {
          setTimeout(() => {
            const btn = document.querySelector(".fm-tab[data-m='changes'], .fm-changes-btn");
            if (btn) btn.click();
          }, 80);
        });
      }
    };
    $('[data-a="terminal"]', el).onclick = () => dockOr("terminal");
    $('[data-a="browser"]', el).onclick = () => dockOr("browser");
    $('[data-a="connectors"]', el).onclick = () => { if (typeof show === "function") show("accounts"); };
    $$('[data-a="jobs"]', el).forEach(b => b.onclick = () => { if (typeof show === "function") show("jobs"); });
    $$("[data-jx]", el).forEach(b => b.onclick = ev => { ev.stopPropagation(); ev.preventDefault(); removeJob(+b.dataset.jx); });
    const jc = $('[data-a="jclear"]', el);
    if (jc) jc.onclick = ev => { ev.stopPropagation(); clearJobs(); };
    $$('[data-a="sub"]', el).forEach(b => b.onclick = () => {
      if (typeof show === "function") show("work");
    });
  }

  function sync() {
    applyState();
    renderTeam();
    renderOverview();
  }

  function boot() {
    mountToggles();
    applyState();
    refreshTeam();
    refreshOverview();

    window.addEventListener("arguschanges", () => renderOverview());
    window.addEventListener("argus-ext", () => refreshTeam()); // Bots added or removed in the Store
    if (window.runtime && runtime.EventsOn) {
      runtime.EventsOn("done", () => { setTimeout(() => { refreshOverview(); refreshTeam(); }, 180); });
      // Go sends "agent" (a background agent changed) and "agent_removed"; there is no "agent_update".
      // Agents.recs updates on the same events, so render after it has.
      runtime.EventsOn("agent", () => setTimeout(renderOverview, 0));
      runtime.EventsOn("agent_removed", () => setTimeout(renderOverview, 0));
      runtime.EventsOn("jobs_changed", () => refreshOverview()); // 0.35.0: a chat started or stopped a job
    }
    // Keep rails synced whenever Shell.sync runs
    if (window.Shell && typeof Shell.sync === "function" && !Shell.sync.__rails) {
      const orig = Shell.sync;
      Shell.sync = function (...a) {
        const r = orig.apply(this, a);
        sync();
        return r;
      };
      Shell.sync.__rails = true;
    }
    // Observe bot modal saves / mutations lightly
    setInterval(() => {
      if (document.hidden) return;
      if (overOpen) refreshOverview();
    }, 15000);
  }

  if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", boot);
  else boot();

  // 0.28.0: a dot on Chats while a chat you aren't looking at has a reply you haven't seen.
  function chatsDot(on) {
    if (chatsUnseen === !!on) return;
    chatsUnseen = !!on;
    $$('#teamRail .rt-tab[data-f="chats"], #teamRail .rt-cchats').forEach(b => b.classList.toggle("mcdot", chatsUnseen));
  }

  return { parseJobs, removeJob, clearJobs, refreshTeam, refreshOverview, toggleTeam, toggleOverview, setTeamState, setOverview, sync, chatsDot };
})();
window.Rails = Rails;
