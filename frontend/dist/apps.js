// 0.34.0 Apps from the gateway (internal/connect/hub.go). Every app the gateway offers for the signed-in
// Argus account: search, filter by category, connect in one tap (OAuth where the gateway has it, a key field
// everywhere else), turn on or off, test, and choose per tool whether Argus asks first.
// Loaded after connectors.js and accounts.js.

let HV = null;            // last HubApps() view
let appsQuery = "";
let appsCat = "";
let appsShow = "all";     // all | connected | ready
let appsOpen = "";        // the app whose panel is open
let appsRedraw = null;

async function loadHub() { HV = await API().HubApps() || { apps: [] }; return HV; }

// The gateway's ids map onto the bundled brand icons where there is one; the rest get a letter tile.
// A product with its own bundled mark uses it; Sheets, Docs and Tasks have none bundled and keep the Google G.
const HUB_ICON = { gmail: "gmail", google_calendar: "gcalendar", google_sheets: "google", google_drive: "gdrive", google_docs: "google",
  google_tasks: "google", google_contacts: "gcontacts", google_classroom: "gclassroom", youtube: "youtube", github: "github", slack: "slack",
  notion: "notion", spotify: "spotify" };
function hubLogo(a, cls = "") {
  const ic = HUB_ICON[a.id];
  if (ic) return logo(ic, cls);
  const letter = esc((a.name || "?").replace(/[^A-Za-z0-9]/g, "").charAt(0).toUpperCase() || "?");
  return `<span class="blogo line hletter ${cls}"><span>${letter}</span></span>`;
}

const HUB_STATUS = {
  connected: ["Connected", ""], ready: ["Ready", ""], connecting: ["Waiting", "warn"], off: ["Off", "off"], not_connected: ["", "off"],
};
function hubStat(a) {
  const [t, cls] = HUB_STATUS[a.status] || HUB_STATUS.not_connected;
  if (!t) return "";
  const title = a.status === "connected" && a.account ? "Connected as " + a.account : a.status === "ready" ? "No key needed" : t;
  return acctStatus(t, cls, title);
}

// The one button on a row: Connect (one tap for OAuth), Add key, Turn on, or Manage.
function hubAction(a, redraw) {
  const b = h("button", "btn line sm");
  if (a.status === "connecting") {
    b.className = "btn ghost sm"; b.textContent = "Cancel";
    b.onclick = async e => { e.stopPropagation(); await API().HubCancel(a.id); redraw(); };
  } else if (a.status === "connected" || a.status === "ready") {
    b.className = "btn ghost sm"; b.innerHTML = `Manage${icon("down", "i sm")}`;
    b.onclick = e => { e.stopPropagation(); toggleApp(a.id, redraw); };
  } else if (a.status === "off") {
    b.textContent = "Turn on";
    b.onclick = async e => { e.stopPropagation(); b.disabled = true; const err = await API().HubSetEnabled(a.id, true); if (err) toast(err, "error"); redraw(); };
  } else if (a.kind === "oauth") {
    b.className = "btn accent sm"; b.textContent = "Connect";
    b.title = "Sign in to " + a.name + " in your browser. No keys needed.";
    b.onclick = async e => { e.stopPropagation(); await hubOAuth(a, b); redraw(); };
  } else if (a.kind === "key") {
    b.textContent = a.token_label ? "Add key" : "Set up";
    b.onclick = e => { e.stopPropagation(); toggleApp(a.id, redraw, true); };
  } else {
    b.className = "btn ghost sm"; b.textContent = "Soon"; b.disabled = true;
    b.title = "One-click sign-in for " + a.name + " isn't switched on yet";
  }
  return b;
}

async function hubOAuth(a, b) {
  if (b) b.disabled = true;
  const r = await API().HubConnect(a.id);
  if (b) b.disabled = false;
  if (r && r.status === "error") { toast(r.error, "error"); return false; }
  toast("Finish signing in to " + a.name + " in your browser");
  return true;
}

function toggleApp(id, redraw, focusKey) {
  appsOpen = appsOpen === id ? "" : id;
  redraw().then(() => { if (focusKey) { const f = document.querySelector(`.happ[data-id="${CSS.escape(id)}"] .hpanel input`); if (f) f.focus(); } });
}

// The open panel under a row: what it does, how to connect, Argus's switch, test, tools.
function hubPanel(a, redraw) {
  const x = h("div", "axp hpanel");
  const top = h("div", "hdesc", `<div>${esc(a.description)}</div>${a.free && a.free !== "free" ? `<div class="note2">${esc(a.free)}</div>` : ""}`);
  x.append(top);
  const live = a.connected;

  // Connect: one tap for OAuth, the key or fields otherwise.
  if (a.status === "connecting") {
    const w = h("div", "box pad pend", `<div class="waitline"><span class="sq"></span><span>Waiting for you to sign in to ${esc(a.name)} in your browser…</span></div>`);
    const kr = h("div", "keyrow"); kr.style.marginTop = "10px";
    const op = h("button", "btn line sm", `${icon("ext", "i sm")}Open the sign-in page again`); op.onclick = () => API().OpenURL(a.pending);
    const cn = h("button", "btn ghost sm", "Cancel"); cn.onclick = async () => { await API().HubCancel(a.id); redraw(); };
    kr.append(op, cn); w.append(kr); x.append(w);
  } else if (a.kind === "oauth" && !live) {
    const bx = h("div", "box pad oneclick", `<div><div class="ocbadge"><span class="dot"></span>One click</div><div class="t" style="margin-top:8px">Sign in to ${esc(a.name)} in your browser</div><div class="s">Approve access and you're done: no developer app, no keys. The connection is kept on your ${BrandName.NAME} account.</div></div>`);
    const b = h("button", "btn accent", "Connect"); b.onclick = async () => { await hubOAuth(a, b); redraw(); };
    bx.append(b); x.append(bx);
  } else if (a.kind === "oauth_soon" && !live) {
    x.append(h("div", "callout soonnote", `${icon("plug")}<div>One-click sign-in for ${esc(a.name)} is coming soon.</div>`));
  }
  if ((a.token_label || (a.fields || []).length) && (a.kind === "key" || live || a.kind === "none")) {
    const form = h("div", "box pad formgrid hkey");
    const inputs = {};
    let tok = null;
    if (a.token_label) {
      const fg = h("div", "fg", `<label class="label">${esc(a.token_label)}${a.token_optional ? ' <span class="weak">optional</span>' : ""}${live && a.via === "pasted" ? ' <span class="acc2">· saved</span>' : ""}</label>`);
      tok = h("input", "field mono"); tok.type = "password"; tok.autocomplete = "off"; tok.spellcheck = false;
      tok.placeholder = live && a.via === "pasted" ? "•••••••• saved · paste to replace" : "Paste it here";
      fg.append(tok); form.append(fg);
    }
    (a.fields || []).forEach(f => {
      const fg = h("div", "fg", `<label class="label">${esc(f.label)}${f.optional ? ' <span class="weak">optional</span>' : ""}</label>`);
      const inp = h("input", "field" + (f.secret ? " mono" : "")); inp.type = f.secret ? "password" : "text"; inp.autocomplete = "off"; inp.spellcheck = false;
      const saved = (a.field_values || {})[f.key];
      if (saved) inp.value = saved;
      if (f.secret && live) inp.placeholder = "•••••••• saved · type to replace";
      inputs[f.key] = inp; fg.append(inp); form.append(fg);
    });
    if (a.setup) {
      const d = h("details", "hsetup"); d.append(h("summary", "small sub", "Where do I get this?"), h("div", "small sub", esc(a.setup)));
      form.append(d);
    }
    const kr = h("div", "keyrow");
    const sv = h("button", "btn accent sm", live ? "Save" : "Connect");
    const out = h("span", "out small");
    sv.onclick = async () => {
      const fields = {}; Object.keys(inputs).forEach(k => fields[k] = inputs[k].value);
      if (tok && !tok.value.trim() && !live && !a.token_optional && !(a.fields || []).length) { out.className = "out small bad"; out.textContent = "Paste the " + a.token_label + " first."; tok.focus(); return; }
      sv.disabled = true; out.className = "out small sub"; out.textContent = "Checking…";
      const r = await API().HubSave(a.id, tok ? tok.value : "", fields);
      sv.disabled = false;
      if (r && r.ok) { toast(a.name + " is connected", "ok"); redraw(); return; }
      out.className = "out small bad"; out.textContent = (r && r.error) || "That didn't work.";
    };
    Object.values(inputs).concat(tok ? [tok] : []).forEach(i => i.onkeydown = e => { if (e.key === "Enter") sv.click(); });
    kr.append(sv, out); form.append(kr);
    if (live && a.kind === "oauth") { const d = h("details", "csetupwrap"); d.append(h("summary", "", `${icon("chev", "i sm")}<span>Settings for this connection</span>`), form); x.append(d); }
    else x.append(form);
  }

  // Use with Argus + test + disconnect.
  if (live || a.status === "ready" || (a.status === "off" && a.kind === "none")) {
    const bx = h("div", "box pad formgrid");
    const tg = h("label", "toggle", `<input type="checkbox" ${a.enabled ? "checked" : ""}><span><span class="tt">Let ${BrandName.NAME} use ${esc(a.name)}</span><span class="td">${live ? "When off, its tools are hidden from " + BrandName.NAME + "; the connection stays." : "No key needed. When off, its tools are hidden from " + BrandName.NAME + "."}</span></span>`);
    $("input", tg).onchange = async e => { const err = await API().HubSetEnabled(a.id, e.target.checked); if (err) toast(err, "error"); redraw(); };
    bx.append(tg);
    const kr = h("div", "keyrow");
    if (a.can_test) {
      const t = h("button", "btn line sm", `${icon("check", "i sm")}Test`);
      const out = h("span", "out small");
      t.onclick = async () => {
        t.disabled = true; out.className = "out small sub"; out.textContent = "Testing…";
        const r = await API().HubTest(a.id); t.disabled = false;
        if (r && r.ok) { out.className = "out small ok"; out.textContent = "Works" + (a.account ? " · " + a.account : ""); }
        else { out.className = "out small bad"; out.textContent = (r && r.error) || "It didn't answer."; }
      };
      kr.append(t, out);
    }
    if (live) {
      const dc = h("button", "btn ghost sm", "Disconnect");
      dc.onclick = async () => {
        if (!dc.dataset.sure) { dc.dataset.sure = 1; dc.textContent = "Disconnect? Click again"; return; }
        const err = await API().HubDisconnect(a.id); if (err) toast(err, "error"); else toast(a.name + " is disconnected");
        redraw();
      };
      kr.append(h("span", "grow"), dc);
    }
    if (kr.children.length) bx.append(kr);
    if (live && a.account) bx.append(h("div", "note2", `Connected${a.via === "oauth" ? " by sign-in" : " with a key"} · ${esc(a.account)}`));
    x.append(bx);
  }

  // Tools: reading runs, anything that changes things asks first.
  if ((a.tools || []).length) {
    const d = h("details", "htools");
    if (live || a.status === "ready") d.open = (a.tools || []).length <= 8;
    d.append(h("summary", "", `${icon("chev", "i sm")}<span>${a.tools.length} tools</span><span class="weak small">Reading runs without asking; anything that sends or changes things asks first.</span>`));
    const rows = h("div", "rows trows");
    a.tools.forEach(t => {
      const r = h("div", "r", `<div class="main"><div class="t"><span class="mono small">${esc(t.name)}</span><span class="pill ${t.risk === "write" ? "ink" : ""}">${esc(RISK[t.risk] || t.risk)}</span></div><div class="s">${esc(t.desc)}</div></div>`);
      const seg = h("div", "seg modes");
      [["ask", "Ask"], ["always", "Always allow"], ["off", "Off"]].forEach(([k, n]) => {
        const b = h("button", t.mode === k ? "on" : "", n);
        b.onclick = async () => {
          const err = await API().HubToolMode(a.id, t.name, k === t.default ? "" : k);
          if (err) { toast(err, "error"); return; }
          t.mode = k; $$("button", seg).forEach(y => y.classList.toggle("on", y === b));
        };
        seg.append(b);
      });
      const acts = h("div", "acts"); acts.append(seg); r.append(acts); rows.append(r);
    });
    d.append(rows); x.append(d);
  }
  return x;
}

function hubRow(a, redraw) {
  const wrap = h("div", "aitem happ" + (appsOpen === a.id ? " open" : ""));
  wrap.dataset.id = a.id;
  const r = h("div", "arow click");
  const cap = a.status === "connected" && a.account ? `${esc(a.account)} · ${esc(a.description)}` : esc(a.description);
  r.innerHTML = `${hubLogo(a)}<div class="am"><div class="an">${esc(a.name)}</div><div class="ac">${cap}</div></div><div class="ar">${hubStat(a)}</div>`;
  $(".ar", r).append(hubAction(a, redraw));
  r.onclick = e => { if (!e.target.closest("button")) toggleApp(a.id, redraw); };
  wrap.append(r);
  if (appsOpen === a.id) wrap.append(hubPanel(a, redraw));
  return wrap;
}

function hubSignedOut() {
  const box = h("div", "box pad hsignin", `<div><div class="t">Sign in to use apps</div><div class="s">Gmail, GitHub, Notion, Slack and 60 more connect through your ${BrandName.NAME} account, so every ${BrandName.NAME} app you sign in to has them.</div></div>`);
  const b = h("button", "btn accent sm", "Sign in"); b.onclick = () => show("signin");
  box.append(b);
  return box;
}

// The Apps tab: search, categories, connected first.
async function drawApps(body, redraw) {
  await loadHub();
  const list = h("div", "alist");
  if (!HV.signed_in) { list.append(hubSignedOut()); body.innerHTML = ""; body.append(list); return; }
  const apps = HV.apps || [];
  if (!apps.length) {
    const msg = HV.error ? esc(HV.error) : HV.loaded ? "No apps are offered right now." : "Loading the apps…";
    const e = h("div", "abox"); e.append(h("div", "aempty", msg));
    const rl = h("button", "btn line sm", `${icon("retry", "i sm")}Try again`); rl.style.margin = "0 16px 16px";
    rl.onclick = async () => { rl.disabled = true; const err = await API().HubReload(); if (err) toast(err, "error"); redraw(); };
    e.append(rl); list.append(e);
    if (!HV.loaded && !HV.error) setTimeout(() => { if (appsRedraw === redraw) redraw(); }, 1500);
    body.innerHTML = ""; body.append(list); return;
  }
  // search + filters
  const bar = h("div", "hsbar");
  const q = h("input", "field hsearch"); q.type = "search"; q.placeholder = `Search ${apps.length} apps and their tools`; q.value = appsQuery;
  const seg = h("div", "seg hshow");
  const nConn = apps.filter(a => a.connected).length;
  [["all", "All"], ["connected", `Connected${nConn ? " " + nConn : ""}`], ["ready", "Ready to use"]].forEach(([k, n]) => {
    const b = h("button", appsShow === k ? "on" : "", esc(n));
    b.onclick = () => { appsShow = k; redraw(); };
    seg.append(b);
  });
  bar.append(q, seg); list.append(bar);
  const cats = [...new Set(apps.map(a => a.category).filter(Boolean))].sort();
  const chips = h("div", "hcats");
  [""].concat(cats).forEach(c => {
    const b = h("button", "chip" + (appsCat === c ? " on" : ""), esc(c || "Every category"));
    b.onclick = () => { appsCat = appsCat === c ? "" : c; redraw(); };
    chips.append(b);
  });
  list.append(chips);
  const holder = h("div");
  list.append(holder);
  const paint = () => {
    const words = appsQuery.toLowerCase().split(/\s+/).filter(Boolean);
    const match = a => {
      if (appsCat && a.category !== appsCat) return false;
      if (appsShow === "connected" && !a.connected) return false;
      if (appsShow === "ready" && !(a.status === "connected" || a.status === "ready")) return false;
      if (!words.length) return true;
      const hay = (a.name + " " + a.description + " " + a.category + " " + (a.tools || []).map(t => t.name + " " + t.desc).join(" ")).toLowerCase();
      return words.every(w => hay.includes(w));
    };
    const shown = apps.filter(match);
    const order = a => a.status === "connecting" ? 0 : a.status === "connected" ? 1 : a.kind === "oauth" ? 2 : a.status === "ready" ? 4 : 3;
    holder.innerHTML = "";
    if (!shown.length) { const e = h("div", "abox"); e.append(h("div", "aempty", "No app matches. Try another word or category.")); holder.append(e); return; }
    // group by category when nothing narrows it; one list when searching
    const groups = {};
    shown.forEach(a => { const k = words.length || appsCat ? "" : a.category || "Other"; (groups[k] = groups[k] || []).push(a); });
    Object.keys(groups).sort().forEach(k => {
      const items = groups[k].sort((x, y) => order(x) - order(y) || x.name.localeCompare(y.name));
      if (k) holder.append(acctSection(k, items.length));
      const b = h("div", "abox"); items.forEach(a => b.append(hubRow(a, redraw))); holder.append(b);
    });
  };
  q.oninput = () => { appsQuery = q.value; paint(); };
  paint();
  list.append(h("div", "anote", `Apps connect to your ${BrandName.NAME} account through ${BrandName.NAME} Connect, so the keys and sign-ins stay off this computer. ${HV.ready ? `${BrandName.NAME} can use ${HV.ready} of them now.` : ""} Reading tools run without asking; anything that sends, posts or changes things shows an approval card.`));
  const focused = document.activeElement && document.activeElement.classList.contains("hsearch");
  body.innerHTML = ""; body.append(list);
  if (focused) { q.focus(); q.setSelectionRange(q.value.length, q.value.length); }
}

// The All tab's short Apps section: what's connected, and the way to every app.
async function drawAppsSummary(list, redraw) {
  try { await loadHub(); } catch (e) { return; }
  if (!HV.signed_in) return;
  const conn = (HV.apps || []).filter(a => a.connected || a.status === "connecting");
  const all = h("button", "btn ghost xs", `Browse ${(HV.apps || []).length || ""} apps${icon("chev", "i sm")}`);
  all.onclick = () => { acctTab = "apps"; redraw(); };
  list.append(acctSection("Apps", conn.length, all));
  const b = h("div", "abox");
  conn.forEach(a => b.append(hubRow(a, redraw)));
  if (!conn.length) b.append(h("div", "aempty", `Connect Gmail, GitHub, Notion, Slack and more in one tap, so ${BrandName.NAME} can work with them.`));
  list.append(b);
}

window.drawApps = drawApps;
window.drawAppsSummary = drawAppsSummary;

// A chat card when Argus needs an app that isn't connected or is off.
// The card goes in at once, inside the turn that asked for it. It used to wait for the app list from the gateway first:
// when that call was slow the reply finished and the card landed after it, and when it failed (offline, signed out,
// gateway down) the handler threw and no card was shown at all, while the agent told the user it had shown one.
on("hub_suggest", d => {
  const enable = d.action === "enable";
  let a = ((HV && HV.apps) || []).find(x => x.id === d.id) || { id: d.id, name: d.name, kind: "" };
  const card = chatCard(`<div class="title">${hubLogo(a)}<span class="label acc">${enable ? "Turn on" : "Connect"} ${esc(d.name)}</span></div><div>${esc(d.reason || "")}</div>
    <div class="actions"><button class="btn accent sm go">${enable ? "Turn on" : "Connect"} ${esc(d.name)}</button><button class="btn ghost sm no">Not now</button></div>`);
  const fresh = async () => { try { await loadHub(); } catch (e) {} a = ((HV && HV.apps) || []).find(x => x.id === d.id) || a; return a; };
  fresh();
  $(".go", card).onclick = async () => {
    if (!a.kind) await fresh();
    if (enable) { const err = await API().HubSetEnabled(d.id, true); if (err) { toast(err, "error"); return; } card.classList.add("done"); $(".actions", card).innerHTML = `<span class="label ok">Turned on</span>`; if (typeof CONNECTED_TEXT === "function" && !busy) sendText(CONNECTED_TEXT(d.name), []); return; }
    if (a.kind === "oauth") { if (await hubOAuth(a)) { if (typeof carryOnWhenDone === "function") carryOnWhenDone(card, d.name || a.name || "It"); else { card.classList.add("done"); $(".actions", card).innerHTML = `<span class="label">Finish in your browser, then say “continue”</span>`; } } return; }
    appsOpen = d.id; acctTab = "apps"; show("accounts", "apps");
  };
  $(".no", card).onclick = () => ArgusMotion.dismiss(card);
});

COMMANDS.splice(COMMANDS.findIndex(c => c.name === "update"), 0, { name: "apps", desc: "Connect apps from " + BrandName.NAME + " Connect", sub: async () => {
  await loadHub();
  if (!HV.signed_in) return [{ name: "Sign in", desc: "Apps connect through your " + BrandName.NAME + " account", run: () => show("signin") }];
  return (HV.apps || []).map(a => ({ name: a.name, desc: ((HUB_STATUS[a.status] || [""])[0] || (a.kind === "oauth" ? "One-click connect" : "Needs a key")) + " · " + a.description, run: () => { appsOpen = a.id; acctTab = "apps"; show("accounts", "apps"); } }));
} });
