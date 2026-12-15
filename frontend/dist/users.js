// The user picker (users_app.go): ARGUS opens like an operating system. Every launch after a user's
// first sign-in shows their badge in a circle in the middle of the screen, the name their Argus knows
// them by under it, and arrows either side to switch users; with only one user the arrows are pluses
// that add a user. The first sign-in screen (account.js signGate) and the Windows Hello / Touch ID lock
// (bioLockScreen) are unchanged: the picker sits over them and goes away once a user comes in.
(function () {
  let el = null, st = null, idx = 0, busy = false, clockT = null, setting = false, adding = false, slide = "", confirmRm = false, naming = false, sheet = null;
  const ARROW_L = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 5l-7 7 7 7"/></svg>';
  const ARROW_R = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 5l7 7-7 7"/></svg>';
  const PLUS = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>';
  const POWER = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 3v8"/><path d="M6.4 6.6a8 8 0 1 0 11.2 0"/></svg>';
  // A bin, not the word Remove (the owner, 15 Dec 2026: "use something obvious like a bin or some real icon").
  const BIN = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M3 6h18M8 6V4h8v2M19 6l-1 14H6L5 6M10 11v6M14 11v6"/></svg>';
  const GO = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14M13 6l6 6-6 6"/></svg>';

  const many = () => st && st.users && st.users.length > 1;
  const sel = () => st.users[idx];
  const EDIT = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h4L19 9l-4-4L4 16z"/><path d="M14 6l4 4"/></svg>';
  const reduced = () => window.ArgusMotion ? !window.ArgusMotion.enabled : !!(window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  // Numbers at any size (2026-12-15: "millions of instances of one account"): in full where there's room
  // (Instance 1,048,576), short on a badge (1.0M).
  const fmtN = n => Number(n || 0).toLocaleString("en-US");
  const shortN = n => n < 10000 ? String(n) : n < 1e6 ? (n < 1e5 ? (n / 1e3).toFixed(1).replace(/\.0$/, "") : Math.floor(n / 1e3)) + "K" : (n < 1e7 ? (n / 1e6).toFixed(1).replace(/\.0$/, "") : Math.floor(n / 1e6)) + "M";
  const PER_GROUP = 5; // chips a user's capsule shows on the shelf, the original included

  // Telling users apart (2026-12-15: "keeping them both named Lena is difficult. Maybe a way to tell an
  // instance from the original"). An instance carries a number on its badge and a tag under its name (its label,
  // else "Instance 2"); the user it copies says "Original" once it has copies. Either can be renamed.
  const rootOf = u => (u && u.kind === "instance" && u.of) || (u && u.id);
  const twins = u => st.users.filter(x => x !== u && x.name === u.name).length > 0;
  function tagOf(u) {
    if (!u || !u.signed_in) return "";
    if (u.label) return u.label;
    if (u.kind === "instance") return "Instance " + fmtN(u.num || 2);
    if (u.copies > 0) return "Original";
    return "";
  }
  const fullName = u => u.name + (tagOf(u) ? " · " + tagOf(u) : "");
  // The shelf's groups: each user with its instances, in the order the list gives (originals first).
  function groups() {
    const out = [], at = {};
    st.users.forEach((u, i) => {
      const k = rootOf(u);
      if (at[k] == null) { at[k] = out.length; out.push([]); }
      out[at[k]].push(i);
    });
    return out;
  }

  function close() {
    if (clockT) { clearInterval(clockT); clockT = null; }
    if (el) { el.remove(); el = null; }
    document.body.classList.remove("userpicking");
  }

  const PERSON = '<svg class="upghost" viewBox="0 0 64 64" fill="currentColor"><circle cx="32" cy="24" r="11"/><path d="M12 54c2-11 10-17 20-17s18 6 20 17z"/></svg>';

  function badge(u, mini) {
    const b = h("div", mini ? "upmini" : "upav");
    if (u && u.kind === "instance") { b.classList.add("inst"); const pip = h("span", "uppip"); pip.textContent = shortN(u.num || 2); if (String(pip.textContent).length > 3) pip.classList.add("wide"); b.append(pip); }
    if (!u) { const inner = h("div", "upin empty"); inner.innerHTML = PERSON; b.append(inner); return b; } // the new user's slot
    const inner = h("div", "upin");
    inner.style.background = avColor(u); inner.textContent = avLetter(u);
    if (/^(https:\/\/|data:image\/)/.test(u.avatar || "")) {
      const img = new Image(); img.alt = ""; img.referrerPolicy = "no-referrer";
      img.onload = () => { inner.textContent = ""; inner.append(img); };
      img.src = u.avatar;
    }
    b.prepend(inner);
    return b;
  }

  function tick() {
    if (!el) return;
    const d = new Date();
    $(".upt", el).textContent = pad(d.getHours()) + ":" + pad(d.getMinutes());
    $(".upd", el).textContent = d.toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" });
  }

  function draw(msg) {
    if (!el) {
      el = h("div", "userpick");
      el.setAttribute("role", "dialog"); el.setAttribute("aria-modal", "true"); el.setAttribute("aria-label", "Choose a user");
      document.body.append(el);
      document.body.classList.add("userpicking");
      clockT = setInterval(tick, 10000);
    }
    const u = sel(), n = st.users.length;
    const side = adding ? ["back", ARROW_L, "Back to " + u.name, "none", "", ""] : many() ? ["prev", ARROW_L, "Previous user", "next", ARROW_R, "Next user"] : ["add", PLUS, "Add a user", "add", PLUS, "Add a user"];
    const canName = !adding && !setting && u.signed_in && (u.kind === "instance" || u.copies > 0 || !!u.label || twins(u));
    const tag = adding ? "" : tagOf(u);
    const line = adding ? "Add a user" : !u.signed_in ? "New account · not set up yet" : u.dup && !confirmRm ? `Same account as ${esc(u.dup)}` : u.kind === "instance" ? "Same account · its own chats and memory" : u.copies > 0 ? `${esc(u.email || "Signed in")} · ${u.copies === 1 ? "1 instance" : fmtN(u.copies) + " instances"}` : many() ? esc(u.email || (u.current ? "Signed in" : "User")) : "Only user on this computer";
    el.innerHTML = `<div class="upbrand"><img class="logo" src="logo.svg" alt=""><span>${BrandName.UPPER}</span></div>
      <div class="upclock"><div class="upt"></div><div class="upd"></div></div>
      <div class="upstage">
        <div class="uprow"><button class="upnav ${side[0]}" aria-label="${side[2]}" title="${side[2]}">${side[1]}</button><div class="upslot"></div><button class="upnav ${side[3]}" aria-label="${side[5]}" title="${side[5]}">${side[4]}</button></div>
        <div class="upname">${adding ? "New user" : esc(u.name)}</div>
        <div class="uptagrow">${naming ? `<div class="uptagedit"><input maxlength="24" placeholder="${u.kind === "instance" ? "Instance " + (u.num || 2) : "Original"}" aria-label="Label for ${esc(u.name)}" value="${esc(u.label || "")}"><button class="upbtn" aria-label="Save label">${GO}</button></div>` : tag || canName ? `<span class="uptag ${u.kind === "instance" ? "inst" : "orig"}${tag ? "" : " empty"}">${tag ? esc(tag) : "Add a label"}${canName ? `<button class="uptagbtn" aria-label="Rename ${esc(fullName(u))}" title="Rename">${EDIT}</button>` : ""}</span>` : ""}</div>
        <div class="upline">${line}</div>
        <div class="upgo"></div>
        <div class="out small upout" role="alert">${msg ? esc(msg) : ""}</div>
        <div class="uplinks"></div>
      </div>
      ${many() && !adding ? shelf() : ""}
      ${sheet ? `<div class="upsheet" role="dialog" aria-label="${esc(sheet.title)}"></div>` : ""}
      <div class="uppower"><button class="upoff" aria-label="Shut down ${BrandName.NAME}" title="Quit ${BrandName.NAME} completely"><span class="upoffi">${POWER}</span><span class="upoffl">Shut Down</span></button></div>`;
    const slot = $(".upslot", el);
    slot.append(badge(adding ? null : u));
    $$(".upchip[data-i]", el).forEach(c => { if (!c.dataset.edge) c.append(badge(st.users[+c.dataset.i], true)); c.onclick = () => pick(+c.dataset.i); });
    const ac = $(".upchip.addc", el); if (ac) ac.onclick = choose;
    $$(".upchip.more", el).forEach(c => c.onclick = () => openSheet(c.dataset.of));
    if (sheet) drawSheet();
    const on = $(".upchip.on", el); if (on && on.scrollIntoView) on.scrollIntoView({ block: "nearest", inline: "center" });
    if (slide) { [slot, $(".upname", el), $(".uptagrow", el), $(".upline", el)].forEach(x => x && x.classList.add(slide)); slide = ""; }
    const tb = $(".uptagbtn", el); if (tb) tb.onclick = e => { e.stopPropagation(); naming = true; draw(); };
    if (naming) {
      const inp = $(".uptagedit input", el);
      const save = async () => {
        const err = API().UsersLabel ? await API().UsersLabel(u.id, inp.value) : "";
        if (err) { $(".upout", el).className = "out small bad upout"; $(".upout", el).textContent = err; return; }
        u.label = inp.value.trim().replace(/\s+/g, " ").slice(0, 24); naming = false; draw();
      };
      $(".uptagedit button", el).onclick = save;
      inp.onkeydown = e => { if (e.key === "Enter") { e.preventDefault(); save(); } if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); naming = false; draw(); } };
      setTimeout(() => { inp.focus(); inp.select(); }, 30);
    }
    // Clicking the badge opens that user, like Enter.
    if (!adding && !setting) { const av = $(".upav", slot); av.classList.add("go"); av.setAttribute("role", "button"); av.setAttribute("aria-label", "Open as " + u.name); av.tabIndex = -1; av.onclick = () => enter($(".upfield input", el) ? $(".upfield input", el).value : ""); }
    tick();
    const go = $(".upgo", el), links = $(".uplinks", el);
    if (adding) {
      // The plus: another instance of this user (same account and model keys, its own chats and memory), or a
      // separate account that signs in on its first boot (Google, GitHub, email, a code).
      go.innerHTML = `<div class="upchoose" role="group" aria-label="Add a user">
        <button class="upopt inst"><b>Another instance of ${esc(u.name)}</b><span>Same account and model keys. Its own chats and memory.</span></button>
        <button class="upopt acct"><b>A new account</b><span>Signs in with Google, GitHub, email or a code.</span></button></div>`;
      $(".inst", go).onclick = () => add("instance");
      $(".acct", go).onclick = () => add("account");
      if (!u.signed_in) $(".inst", go).disabled = true;
      setTimeout(() => { const f = $(".upopt:not([disabled])", go); if (f) f.focus(); }, 30);
      links.innerHTML = `<span class="uphint">← or Esc goes back to ${esc(u.name)}</span>`;
    } else if (setting) {
      go.innerHTML = `<div class="upfield"><input class="mono" type="password" inputmode="numeric" maxlength="12" placeholder="New PIN (4 to 12 digits)" autocomplete="new-password"><button class="upbtn" aria-label="Save PIN">${GO}</button></div>`;
      const inp = $("input", go);
      const save = async () => {
        const err = await API().UsersSetPIN(inp.value);
        if (err) { $(".upout", el).className = "out small bad upout"; $(".upout", el).textContent = err; return; }
        setting = false; await refresh(); toast("PIN set", "ok");
      };
      $("button", go).onclick = save; inp.onkeydown = e => { if (e.key === "Enter") save(); if (e.key === "Escape") { setting = false; draw(); } };
      setTimeout(() => inp.focus(), 30);
      links.innerHTML = `<button class="btn ghost xs cancel">Cancel</button>`;
      $(".cancel", links).onclick = () => { setting = false; draw(); };
    } else if (u.has_pin) {
      go.innerHTML = `<div class="upfield"><input class="mono" type="password" inputmode="numeric" maxlength="12" placeholder="PIN" autocomplete="current-password"><button class="upbtn" aria-label="Enter">${GO}</button></div>`;
      const inp = $("input", go);
      $("button", go).onclick = () => enter(inp.value);
      inp.onkeydown = e => { if (e.key === "Enter") enter(inp.value); };
      if (!naming) setTimeout(() => inp.focus(), 30);
    } else {
      go.innerHTML = `<button class="btn accent upenter">${u.signed_in ? "Continue" : "Set up"} <span class="upgi">${GO}</span></button>`;
      const b = $("button", go); b.onclick = () => enter(""); if (!naming) setTimeout(() => b.focus(), 30);
    }
    if (!setting && !adding) {
      const bits = [];
      if (u.current && u.signed_in && !u.has_pin) bits.push(`<button class="btn ghost xs setpin">Set a PIN</button>`);
      if (u.removable) {
        const what = u.dup ? "Remove this copy" : `Remove ${u.name || "this user"}`;
        bits.push(confirmRm ? `<button class="btn ghost xs rmu danger" aria-label="${esc(what)} for good">${BIN}<span>Remove for good</span></button>`
          : `<button class="btn ghost xs rmu icon" title="${esc(what)}" aria-label="${esc(what)}">${BIN}</button>`);
      }
      bits.push(`<span class="uphint">${many() ? "← → switch · Enter to open" : "+ adds a user · Enter to open"}</span>`);
      links.innerHTML = bits.join("");
      const sp = $(".setpin", links); if (sp) sp.onclick = () => { setting = true; draw(); };
      const au = $(".addu", links); if (au) au.onclick = choose;
      const rm = $(".rmu", links); if (rm) rm.onclick = () => remove(u, rm);
    }
    // Shut Down, as under a Mac's login window: quits completely, tray included (QuitApp), like the launcher's.
    $(".upoff", el).onclick = () => { if (window.ArgusOSWin) ArgusOSWin.shutdown(); else if (API().QuitApp) API().QuitApp(); };
    $$(".upnav.prev", el).forEach(b => b.onclick = () => move(-1));
    $$(".upnav.next", el).forEach(b => b.onclick = () => move(1));
    $$(".upnav.add", el).forEach(b => b.onclick = choose);
    $$(".upnav.back", el).forEach(b => b.onclick = back);
  }

  // The shelf: one capsule per user. A capsule holds the original and at most PER_GROUP - 1 instances (those
  // around the one selected), then a "+N" chip that opens every instance, so the shelf is the same size with
  // 3 instances or 3 million.
  function shelf() {
    const chip = i => `<button class="upchip${i === idx ? " on" : ""}${st.users[i].current ? " cur" : ""}" role="option" aria-selected="${i === idx}" data-i="${i}" title="${esc(fullName(st.users[i]))}" aria-label="${esc(fullName(st.users[i]))}"></button>`;
    // Many separate users: the shelf shows the 7 capsules around the selected one, with how many sit either side.
    const all = groups(), gi = Math.max(0, all.findIndex(g => g.includes(idx))), MAXC = 7;
    const g0 = Math.max(0, Math.min(gi - 3, all.length - MAXC)), win = all.slice(g0, g0 + MAXC);
    const edge = (n, i, side) => n > 0 ? `<button class="upchip edge" data-i="${i}" data-edge="1" title="${fmtN(n)} more users" aria-label="${fmtN(n)} more users ${side}">${shortN(n)}</button>` : "";
    const caps = win.map(g => {
      const head = g.filter(i => st.users[i].kind !== "instance"), inst = g.filter(i => st.users[i].kind === "instance");
      const room = PER_GROUP - head.length;
      let from = 0;
      const at = inst.indexOf(idx);
      if (at >= 0) from = Math.max(0, Math.min(at - Math.floor(room / 2), inst.length - room));
      const shown = inst.slice(from, from + room);
      const root = st.users[g[0]], total = head.length && root.kind !== "instance" ? (root.copies || 0) : inst.length;
      const rest = Math.max(0, total - shown.length);
      const more = rest > 0 ? `<button class="upchip more" data-of="${esc(rootOf(st.users[g[0]]))}" title="All ${fmtN(total)} instances" aria-label="All ${fmtN(total)} instances of ${esc(root.name)}">+${shortN(rest)}</button>` : "";
      return `<div class="upgrp${head.length + shown.length > 1 || more ? " multi" : ""}">${head.map(chip).join("")}${shown.map(chip).join("")}${more}</div>`;
    });
    const before = all.slice(0, g0).length, after = all.length - g0 - win.length;
    return `<div class="upshelf" role="listbox" aria-label="Users">${edge(before, before ? all[g0 - 1][0] : 0, "before")}${caps.join("")}${edge(after, after ? all[g0 + win.length][0] : 0, "after")}<button class="upchip addc" title="Add a user" aria-label="Add a user">${PLUS}</button></div>`;
  }

  // Keep the cards the picker has in its order: each user, then its instances by number. Cards from UsersFind
  // join their user's group; a card already here is updated, never doubled.
  function place(cards) {
    const by = new Map(st.users.map(u => [u.id, u]));
    cards.forEach(c => by.set(c.id, Object.assign(by.get(c.id) || {}, c)));
    const order = new Map();
    st.users.forEach(u => { const r = rootOf(u); if (!order.has(r)) order.set(r, order.size); });
    const cur = st.users[idx] && st.users[idx].id;
    st.users = [...by.values()].sort((a, b) => {
      const ga = order.has(rootOf(a)) ? order.get(rootOf(a)) : 1e9, gb = order.has(rootOf(b)) ? order.get(rootOf(b)) : 1e9;
      if (ga !== gb) return ga - gb;
      const na = a.kind === "instance" ? a.num || 2 : 1, nb = b.kind === "instance" ? b.num || 2 : 1;
      return na - nb;
    });
    const i = st.users.findIndex(u => u.id === cur);
    if (i >= 0) idx = i;
  }
  const loaded = of => st.users.filter(u => u.kind === "instance" && u.of === of);
  const totalOf = of => { const r = st.users.find(u => u.id === of); return r ? r.copies || 0 : loaded(of).length; };

  // Arrowing past the instances the picker has fetches the next page (in number order) before moving on.
  async function more(of) {
    if (!API().UsersFind) return false;
    const have = loaded(of), nums = have.map(u => u.num || 2).sort((a, b) => a - b);
    let run = 0; // the instances fetched in order so far (this Argus's own user may sit further on)
    const max = nums.length ? nums[Math.min(nums.length, 24) - 1] : 0;
    run = nums.filter(n => n <= max).length;
    const p = await API().UsersFind(of, "", Math.max(run, have.length - 1), 50);
    const fresh = (p && p.users || []).filter(c => !have.some(u => u.id === c.id));
    if (!fresh.length) return false;
    place(fresh);
    return true;
  }

  // Every instance, a page at a time: a search (a number or part of a label) and a list that only ever draws the
  // rows on screen, so a million rows cost what thirty do.
  const ROW = 52;
  function openSheet(of) {
    const r = st.users.find(u => u.id === of) || st.users.find(u => u.of === of);
    sheet = { of, title: `${r ? r.name : "User"}'s instances`, q: "", total: totalOf(of), pages: new Map(), want: new Set(), gen: 0, top: 0 };
    naming = false; setting = false;
    draw();
  }
  function closeSheet() { sheet = null; draw(); }
  function drawSheet() {
    const box = $(".upsheet", el);
    box.innerHTML = `<div class="upsh">
        <div class="upshhead"><div><b>${esc(sheet.title)}</b><span class="upshcount">${fmtN(sheet.total)} ${sheet.q ? "found" : sheet.total === 1 ? "instance" : "instances"}</span></div><button class="upbtn upshx" aria-label="Close" title="Close (Esc)"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M6 6l12 12M18 6L6 18"/></svg></button></div>
        <div class="upshsearch"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="11" cy="11" r="7"/><path d="M20 20l-4-4"/></svg><input placeholder="Jump to a number, or search labels" aria-label="Find an instance" value="${esc(sheet.q)}"></div>
        <div class="upshlist" tabindex="-1"><div class="upshspace"></div></div>
      </div>`;
    $(".upshx", box).onclick = closeSheet;
    box.onclick = e => { if (e.target === box) closeSheet(); };
    const list = $(".upshlist", box), inp = $("input", box);
    list.scrollTop = sheet.top;
    let t = null;
    inp.oninput = () => { clearTimeout(t); t = setTimeout(() => { sheet.q = inp.value; sheet.pages = new Map(); sheet.want = new Set(); sheet.gen++; sheet.top = 0; list.scrollTop = 0; rows(true); }, 140); };
    inp.onkeydown = e => {
      if (e.key === "Enter") { e.preventDefault(); const f = $(".upshrow", list); if (f) f.click(); }
      if (e.key === "ArrowDown") { e.preventDefault(); const f = $(".upshrow", list); if (f) f.focus(); }
    };
    list.onkeydown = e => {
      const r = e.target.closest && e.target.closest(".upshrow"); if (!r) return;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault(); const i = +r.dataset.n + (e.key === "ArrowDown" ? 1 : -1);
        if (i < 0) { inp.focus(); return; }
        list.scrollTop = Math.max(list.scrollTop, (i + 1) * ROW - list.clientHeight); list.scrollTop = Math.min(list.scrollTop, i * ROW);
        rows(); const nx = $(`.upshrow[data-n="${i}"]`, list); if (nx) nx.focus();
      }
    };
    let raf = 0; // at most one redraw a frame however fast the wheel spins
    list.onscroll = () => { sheet.top = list.scrollTop; if (!raf) raf = requestAnimationFrame(() => { raf = 0; rows(); }); };
    rows(true);
    setTimeout(() => inp.focus(), 30);
  }
  const PAGE = 100;
  async function fetchPage(p) {
    if (!sheet || sheet.want.has(p) || !API().UsersFind) return;
    sheet.want.add(p);
    const gen = sheet.gen;
    const r = await API().UsersFind(sheet.of, sheet.q, p * PAGE, PAGE);
    if (!sheet || gen !== sheet.gen) return;
    sheet.total = r && r.total || 0;
    sheet.pages.set(p, r && r.users || []);
    rows(true);
  }
  function rows(force) {
    if (!sheet || !el) return;
    const list = $(".upshlist", el); if (!list) return;
    const space = $(".upshspace", list), count = $(".upshcount", el);
    space.style.height = sheet.total * ROW + "px";
    if (count) count.textContent = `${fmtN(sheet.total)} ${sheet.q ? "found" : sheet.total === 1 ? "instance" : "instances"}`;
    const h = list.clientHeight || 420, first = Math.max(0, Math.floor(list.scrollTop / ROW) - 4), last = Math.min(sheet.total || PAGE, Math.ceil((list.scrollTop + h) / ROW) + 4);
    const key = first + ":" + last + ":" + sheet.gen + ":" + sheet.pages.size;
    if (!force && key === sheet.drawn) return;
    sheet.drawn = key;
    // Ask only for the pages on screen, and only once the list slows down: dragging the scrollbar across a million
    // rows asks for the page it lands on, not every page it passes.
    clearTimeout(sheet.fetchT);
    const need = () => { for (let p = Math.floor(first / PAGE); p <= Math.floor(Math.max(first, last - 1) / PAGE); p++) if (!sheet.pages.has(p)) fetchPage(p); };
    if (force || !sheet.pages.size) need(); else sheet.fetchT = setTimeout(need, 90);
    if (sheet.pages.size > 12) { const keep = Math.floor(first / PAGE); [...sheet.pages.keys()].forEach(p => { if (Math.abs(p - keep) > 3) { sheet.pages.delete(p); sheet.want.delete(p); } }); } // hold a few pages, not all of them
    const focusN = document.activeElement && document.activeElement.classList && document.activeElement.classList.contains("upshrow") ? document.activeElement.dataset.n : null;
    $$(".upshrow, .upshnone", list).forEach(x => x.remove());
    if (sheet.pages.size && !sheet.total) { const n = h_("upshnone"); n.textContent = sheet.q ? `No instance matches “${sheet.q}”.` : "No instances yet."; list.append(n); return; }
    for (let i = first; i < last; i++) {
      const pg = sheet.pages.get(Math.floor(i / PAGE)), u = pg && pg[i % PAGE];
      const row = document.createElement("button");
      row.className = "upshrow" + (u ? "" : " wait") + (u && st.users[idx] && st.users[idx].id === u.id ? " on" : "");
      row.style.top = i * ROW + "px"; row.dataset.n = i;
      if (u) {
        row.append(badge(u, true));
        const t = document.createElement("span"); t.className = "upshname";
        t.innerHTML = `<b>${u.label ? esc(u.label) : "Instance " + fmtN(u.num || 2)}</b><span>${u.label ? "Instance " + fmtN(u.num || 2) + " · " : ""}${u.current ? "This Argus" : u.has_pin ? "PIN" : "Same account"}</span>`;
        row.append(t);
        row.onclick = () => { place([u]); idx = st.users.findIndex(x => x.id === u.id); sheet = null; slide = "fromr"; draw(); };
      } else row.innerHTML = `<span class="upmini ghost"></span><span class="upshname"><i></i></span>`;
      list.append(row);
    }
    if (focusN != null) { const f = $(`.upshrow[data-n="${focusN}"]`, list); if (f) f.focus(); }
  }
  const h_ = c => { const d = document.createElement("div"); d.className = c; return d; };

  // The plus: the picker moves over to an empty badge for the new user, with the two ways to add one under it.
  function choose() { if (busy) return; setting = false; naming = false; adding = true; slide = "fromr"; draw(); }
  function back() { if (!adding) return; adding = false; slide = "froml"; draw(); }

  function pick(i) { if (busy || i === idx || adding) return; confirmRm = false; naming = false; setting = false; slide = i > idx ? "fromr" : "froml"; idx = i; draw(); }
  async function move(d) {
    if (busy || sheet) return; confirmRm = false; naming = false;
    if (adding) { if (d < 0) back(); return; }
    if (!many()) return;
    setting = false;
    // At the last instance the picker has of a user with more of them, fetch the next ones first.
    const u = sel(), of = rootOf(u), nx = st.users[idx + 1];
    if (d > 0 && (!nx || rootOf(nx) !== of) && loaded(of).length < totalOf(of)) { busy = true; try { await more(of); } finally { busy = false; } }
    slide = d > 0 ? "fromr" : "froml"; idx = (idx + d + st.users.length) % st.users.length; draw();
  }

  async function enter(pin) {
    if (busy) return;
    busy = true;
    const u = sel();
    if (!u.current) { $(".upout", el).className = "out small sub upout"; $(".upout", el).textContent = `Opening ${BrandName.NAME} as ${u.name}…`; }
    if (!u.current && el) el.classList.add("opening"); // the badge breathes while their Argus starts
    const err = await API().UsersEnter(u.id, pin || "");
    busy = false;
    if (err) { if (el) { el.classList.remove("opening"); draw(err); $(".upout", el).className = "out small bad upout"; const f = $(".upfield", el); if (f) { f.classList.add("shake"); } } return; }
    if (u.current) leave(); // another user's Argus is starting; this one quits
  }

  // Going in (2026-12-15: no transition at all): the picker lifts away, the badge growing and the glass
  // fading, while the desktop settles in under it. Reduced motion: a plain fade.
  function leave() {
    if (!el) return;
    if (reduced()) { close(); return; }
    const pickEl = el;
    el = null; // the picker is done: keys and focus go back to the app now
    if (clockT) { clearInterval(clockT); clockT = null; }
    pickEl.classList.add("leaving");
    document.body.classList.remove("userpicking");
    document.body.classList.add("userarrive");
    let gone = false;
    const end = () => { if (gone) return; gone = true; pickEl.remove(); setTimeout(() => document.body.classList.remove("userarrive"), 260); };
    pickEl.addEventListener("animationend", e => { if (e.target === pickEl) end(); });
    setTimeout(end, 700); // never left on screen
  }

  async function add(kind) {
    if (busy) return;
    busy = true;
    $(".upout", el).className = "out small sub upout"; $(".upout", el).textContent = kind === "instance" ? "Starting another instance…" : "Setting up a new account…";
    const err = await API().UsersAdd(kind, sel().id);
    busy = false;
    if (err) { $(".upout", el).className = "out small bad upout"; $(".upout", el).textContent = err; }
  }

  // Remove: a new account that was never set up goes at once. Any set-up account asks first, since its own chats and
  // memory go with it; another user's account with a PIN takes that PIN (the field above), so no one else wipes it.
  async function remove(u, btn) {
    if (busy) return;
    const out = $(".upout", el);
    if (u.signed_in && !confirmRm) {
      confirmRm = true;
      draw();
      $(".upout", el).className = "out small bad upout";
      $(".upout", el).textContent = u.dup
        ? `This removes ${u.name}'s copy of ${u.email || "this account"}, with the chats and memory made in it. ${u.dup} keeps everything else.`
        : `This removes ${u.name || "this user"}${u.email ? ` (${u.email})` : ""} from this computer, with the chats and memory made in it. The account itself isn't deleted.`;
      return;
    }
    const f = $(".upfield input", el);
    busy = true;
    const err = await API().UsersRemove(u.id, f ? f.value : "");
    busy = false;
    if (err === "pin") {
      $(".upout", el).className = "out small bad upout";
      $(".upout", el).textContent = `Enter ${u.name || "this user"}'s PIN, then press Remove for good.`;
      if (f) f.focus();
      return;
    }
    confirmRm = false;
    if (err) { draw(err); $(".upout", el).className = "out small bad upout"; const fl = $(".upfield", el); if (fl) fl.classList.add("shake"); return; }
    if (!u.current) { idx = Math.max(0, idx - 1); await refresh(); toast("User removed", "ok"); }
  }

  async function refresh() {
    try { st = await API().UsersState(); } finally { document.body.classList.remove("userwait"); }
    if (st && st.notice) toast(st.notice, "ok");
    if (!st || !st.show || !st.users || !st.users.length) {
      // No picker this launch (a switch to another user, or the first boot): the desktop still settles in
      // rather than popping on.
      const first = !el && !window.__usersArrived;
      close();
      if (first && !reduced()) { window.__usersArrived = true; document.body.classList.add("userarrive"); setTimeout(() => document.body.classList.remove("userarrive"), 700); }
      return;
    }
    show(st);
  }

  function show(s) {
    st = s;
    const i = st.users.findIndex(u => u.current);
    if (!el) idx = i >= 0 ? i : 0;
    idx = Math.min(idx, st.users.length - 1);
    draw();
  }

  // Keys: arrows switch, Enter opens; nothing behind the picker gets them.
  document.addEventListener("keydown", e => {
    if (!el) return;
    const typing = naming || (e.target && e.target.tagName === "INPUT" && e.target.value);
    if (sheet && (e.key === "ArrowLeft" || e.key === "ArrowRight")) { /* the sheet's search field keeps them */ }
    else if (e.key === "ArrowLeft" && !typing) { e.preventDefault(); move(-1); }
    else if (e.key === "ArrowRight" && !typing) { e.preventDefault(); move(1); }
    else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); if (sheet) closeSheet(); else if (adding) back(); else if (naming) { naming = false; draw(); } else if (setting) { setting = false; draw(); } }
    if (!el.contains(e.target)) { e.stopPropagation(); }
  }, true);
  document.addEventListener("focusin", e => {
    if (!el || el.contains(e.target)) return;
    const f = $(".upsheet input", el) || $("input, .upenter", el); if (f) f.focus();
  }, true);

  window.Users = { refresh, count: async () => { const s = await API().UsersState(); return s && s.users ? s.users.length : 0; }, switchUser: async () => { const s = await API().UsersSwitch(); if (s && s.show) { setting = adding = false; show(s); } } };
  COMMANDS.push({ name: "switch-user", desc: "Switch user, or add a new one", run: () => window.Users.switchUser() });
  // Until the first answer, nothing shows (so the app doesn't flash before the picker).
  document.body.classList.add("userwait");
  setTimeout(() => document.body.classList.remove("userwait"), 8000); // never stuck hidden
  refresh().catch(() => {});
})();
