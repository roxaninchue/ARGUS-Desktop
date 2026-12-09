// The user picker (users_app.go): ARGUS opens like an operating system. Every launch after a user's
// first sign-in shows their badge in a circle in the middle of the screen, the name their Argus knows
// them by under it, and arrows either side to switch users; with only one user the arrows are pluses
// that add a user. The first sign-in screen (account.js signGate) and the Windows Hello / Touch ID lock
// (bioLockScreen) are unchanged: the picker sits over them and goes away once a user comes in.
(function () {
  let el = null, st = null, idx = 0, busy = false, clockT = null, setting = false, adding = false;
  const ARROW_L = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 5l-7 7 7 7"/></svg>';
  const ARROW_R = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 5l7 7-7 7"/></svg>';
  const PLUS = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>';
  const GO = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14M13 6l6 6-6 6"/></svg>';

  const many = () => st && st.users && st.users.length > 1;
  const sel = () => st.users[idx];

  function close() {
    if (clockT) { clearInterval(clockT); clockT = null; }
    if (el) { el.remove(); el = null; }
    document.body.classList.remove("userpicking");
  }

  function badge(u) {
    const b = h("div", "upav");
    const inner = h("div", "upin");
    inner.style.background = avColor(u); inner.textContent = avLetter(u);
    if (/^(https:\/\/|data:image\/)/.test(u.avatar || "")) {
      const img = new Image(); img.alt = ""; img.referrerPolicy = "no-referrer";
      img.onload = () => { inner.textContent = ""; inner.append(img); };
      img.src = u.avatar;
    }
    b.append(inner);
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
    const side = many() ? ["prev", ARROW_L, "Previous user", "next", ARROW_R, "Next user"] : ["add", PLUS, "Add a user", "add", PLUS, "Add a user"];
    const line = !u.signed_in ? "New account · not set up yet" : u.kind === "instance" ? `Instance ${u.num || 2} · same account` : many() ? `${u.current ? "Signed in" : esc(u.email || "User")} · ${idx + 1} of ${n}` : "Only user on this computer";
    el.innerHTML = `<div class="upbrand"><img class="logo" src="logo.svg" alt=""><span>${BrandName.UPPER}</span></div>
      <div class="upclock"><div class="upt"></div><div class="upd"></div></div>
      <div class="upstage">
        <div class="uprow"><button class="upnav ${side[0]}" aria-label="${side[2]}" title="${side[2]}">${side[1]}</button><div class="upslot"></div><button class="upnav ${side[3]}" aria-label="${side[5]}" title="${side[5]}">${side[4]}</button></div>
        <div class="upname">${esc(u.name)}</div>
        <div class="upline">${line}</div>
        ${many() ? `<div class="updots">${st.users.map((_, i) => `<i class="${i === idx ? "on" : ""}"></i>`).join("")}</div>` : ""}
        <div class="upgo"></div>
        <div class="out small upout" role="alert">${msg ? esc(msg) : ""}</div>
        <div class="uplinks"></div>
      </div>`;
    $(".upslot", el).append(badge(u));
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
      links.innerHTML = `<button class="btn ghost xs cancel">Cancel</button>`;
      $(".cancel", links).onclick = () => { adding = false; draw(); };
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
      setTimeout(() => inp.focus(), 30);
    } else {
      go.innerHTML = `<button class="btn accent upenter">${u.signed_in ? "Continue" : "Set up"} <span class="upgi">${GO}</span></button>`;
      const b = $("button", go); b.onclick = () => enter(""); setTimeout(() => b.focus(), 30);
    }
    if (!setting && !adding) {
      const bits = [];
      if (u.current && u.signed_in && !u.has_pin) bits.push(`<button class="btn ghost xs setpin">Set a PIN</button>`);
      if (many()) bits.push(`<button class="btn ghost xs addu">Add a user</button>`);
      bits.push(`<span class="uphint">${many() ? "← → switch user · Enter to open" : "+ adds a user · Enter to open"}</span>`);
      links.innerHTML = bits.join("");
      const sp = $(".setpin", links); if (sp) sp.onclick = () => { setting = true; draw(); };
      const au = $(".addu", links); if (au) au.onclick = choose;
    }
    $$(".upnav.prev", el).forEach(b => b.onclick = () => move(-1));
    $$(".upnav.next", el).forEach(b => b.onclick = () => move(1));
    $$(".upnav.add", el).forEach(b => b.onclick = choose);
  }

  function choose() { if (busy) return; setting = false; adding = true; draw(); }

  function move(d) { if (!many() || busy) return; setting = false; adding = false; idx = (idx + d + st.users.length) % st.users.length; draw(); }

  async function enter(pin) {
    if (busy) return;
    busy = true;
    const u = sel();
    if (!u.current) { $(".upout", el).className = "out small sub upout"; $(".upout", el).textContent = `Opening ${BrandName.NAME} as ${u.name}…`; }
    const err = await API().UsersEnter(u.id, pin || "");
    busy = false;
    if (err) { if (el) { draw(err); $(".upout", el).className = "out small bad upout"; } return; }
    if (u.current) close(); // another user's Argus is starting; this one quits
  }

  async function add(kind) {
    if (busy) return;
    busy = true;
    $(".upout", el).className = "out small sub upout"; $(".upout", el).textContent = kind === "instance" ? "Starting another instance…" : "Setting up a new account…";
    const err = await API().UsersAdd(kind, sel().id);
    busy = false;
    if (err) { $(".upout", el).className = "out small bad upout"; $(".upout", el).textContent = err; }
  }

  async function refresh() {
    try { st = await API().UsersState(); } finally { document.body.classList.remove("userwait"); }
    if (!st || !st.show || !st.users || !st.users.length) { close(); return; }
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
    if (e.key === "ArrowLeft" && !(e.target && e.target.tagName === "INPUT" && e.target.value)) { e.preventDefault(); move(-1); }
    else if (e.key === "ArrowRight" && !(e.target && e.target.tagName === "INPUT" && e.target.value)) { e.preventDefault(); move(1); }
    else if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); if (adding || setting) { adding = setting = false; draw(); } }
    if (!el.contains(e.target)) { e.stopPropagation(); }
  }, true);
  document.addEventListener("focusin", e => {
    if (!el || el.contains(e.target)) return;
    const f = $("input, .upenter", el); if (f) f.focus();
  }, true);

  window.Users = { refresh, switchUser: async () => { const s = await API().UsersSwitch(); if (s && s.show) { setting = adding = false; show(s); } } };
  COMMANDS.push({ name: "switch-user", desc: "Switch user, or add a new one", run: () => window.Users.switchUser() });
  // Until the first answer, nothing shows (so the app doesn't flash before the picker).
  document.body.classList.add("userwait");
  setTimeout(() => document.body.classList.remove("userwait"), 8000); // never stuck hidden
  refresh().catch(() => {});
})();
