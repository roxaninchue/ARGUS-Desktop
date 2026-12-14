// 0.40.0 Secure forms. Argus asks for a credential with an inline card: a lock and a short title, one line on what
// it's for, the right fields for the kind of secret (a reveal toggle on secret fields), Save, and "Secured by Argus".
// The card posts the values straight to Go (SecretFormSubmit), which writes them to the system keychain; they never
// go through the model, the chat history or any event. Saved, the card folds to a pill ("Saved GitLab access token").
// The same module draws Settings › Secrets and the Bots view's team secrets and per-bot access.
(() => {
  const api = () => window.go.main.App;
  const esc = s => String(s ?? "").replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const el = (tag, cls, html) => { const e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; };
  const svg = (n, cls = "i sm") => (window.Lucide ? Lucide.svg(n, cls) : "");
  const NAME = (window.BrandName && BrandName.NAME) || "Argus";

  const KINDS = {
    api_key: { label: "API key", icon: "key" },
    login: { label: "Login", icon: "user" },
    card: { label: "Card", icon: "credit-card" },
    oauth: { label: "OAuth client", icon: "shield-check" },
    ssh_key: { label: "SSH key", icon: "server" },
    custom: { label: "Custom", icon: "lock" },
  };
  // Services with their own glyph; anything else gets its kind's icon.
  const SERVICES = { github: "github", gitlab: "gitlab", slack: "message-circle", google: "globe", gmail: "mail", stripe: "wallet", aws: "cloud", openai: "sparkles", anthropic: "sparkles" };
  const iconFor = s => (s && SERVICES[s.service]) || (KINDS[s && s.type] || KINDS.custom).icon;

  // ---------------- client-side checks (Go checks again) ----------------
  const digits = v => String(v || "").replace(/\D/g, "");
  function luhn(n) {
    const d = digits(n); if (d.length < 12 || d.length > 19) return false;
    let sum = 0, dbl = false;
    for (let i = d.length - 1; i >= 0; i--) { let x = +d[i]; if (dbl) { x *= 2; if (x > 9) x -= 9; } sum += x; dbl = !dbl; }
    return sum % 10 === 0;
  }
  function expiryOK(v, now = new Date()) {
    const m = /^(0[1-9]|1[0-2])\s*\/\s*(\d{2}|\d{4})$/.exec(String(v || "").trim()); if (!m) return "Use MM/YY.";
    let y = +m[2]; if (y < 100) y += 2000;
    if (y < now.getFullYear() || (y === now.getFullYear() && +m[1] < now.getMonth() + 1)) return "This card has expired.";
    return "";
  }
  function check(form, values) {
    const bad = {};
    for (const f of form.fields || []) {
      const v = String(values[f.name] || "").trim();
      if (!v) { if (!f.optional) bad[f.name] = f.label + " is required."; continue; }
      if (form.type === "card" && f.name === "number" && !luhn(v)) bad[f.name] = "That card number doesn't look right.";
      if (form.type === "card" && f.name === "expiry") { const e = expiryOK(v); if (e) bad[f.name] = e; }
      if (form.type === "card" && f.name === "cvc" && !/^\d{3,4}$/.test(v)) bad[f.name] = "3 or 4 digits.";
      if (form.type === "ssh_key" && f.name === "private_key" && !/PRIVATE KEY/.test(v)) bad[f.name] = "Paste the whole private key, BEGIN and END lines included.";
    }
    return bad;
  }
  // Light formatting while typing: card numbers in groups of four, MM/YY.
  function formatter(f) {
    if (f.input === "cc-number") return v => digits(v).slice(0, 19).replace(/(\d{4})(?=\d)/g, "$1 ");
    if (f.input === "cc-exp") return v => { const d = digits(v).slice(0, 4); return d.length > 2 ? d.slice(0, 2) + "/" + d.slice(2) : d; };
    if (f.input === "cc-csc") return v => digits(v).slice(0, 4);
    return null;
  }

  // ---------------- the card ----------------
  function fieldEl(f) {
    const wrap = el("label", "sf-f" + (f.secret ? " secret" : ""));
    wrap.dataset.name = f.name;
    const lab = el("span", "sf-l", esc(f.label) + (f.optional ? ' <em>optional</em>' : ""));
    const box = el("span", "sf-in" + (f.multiline ? " multi" : ""));
    let inp;
    if (f.multiline) {
      inp = el("textarea", "field mono"); inp.rows = 4;
      if (f.secret) inp.classList.add("masked");
    } else {
      inp = el("input", "field");
      inp.type = f.secret ? "password" : (f.input === "email" ? "text" : f.input === "url" ? "url" : f.input === "tel" ? "tel" : "text");
      if (/^cc-/.test(f.input || "") || f.input === "postal-code" || f.input === "number") inp.inputMode = "numeric";
      if (f.input === "tel") inp.inputMode = "tel"; // Unreleased: a login's phone number (pure_signin.go)
    }
    inp.name = f.name;
    inp.autocomplete = "off"; inp.spellcheck = false;
    inp.setAttribute("autocapitalize", "off"); inp.setAttribute("data-noreveal", ""); // our own eye, below
    if (f.hint) inp.placeholder = f.hint;
    const fmt = formatter(f);
    if (fmt) inp.addEventListener("input", () => { inp.value = fmt(inp.value); });
    box.append(inp);
    if (f.secret) {
      const eye = el("button", "sf-eye", svg("eye")); eye.type = "button";
      const set = shown => {
        if (f.multiline) inp.classList.toggle("masked", !shown); else inp.type = shown ? "text" : "password";
        eye.innerHTML = svg(shown ? "eye-off" : "eye");
        eye.title = shown ? "Hide" : "Show"; eye.setAttribute("aria-label", shown ? "Hide " + f.label : "Show " + f.label);
        eye.setAttribute("aria-pressed", shown ? "true" : "false");
      };
      set(false);
      eye.addEventListener("mousedown", e => e.preventDefault());
      eye.onclick = e => { e.preventDefault(); set(eye.getAttribute("aria-pressed") !== "true"); inp.focus(); };
      box.append(eye);
      wrap._hide = () => set(false);
    }
    wrap.append(lab, box, el("span", "sf-err"));
    wrap._inp = inp;
    return wrap;
  }

  // card(form, {onDone}) is the form card. onDone({saved, secret}) runs when it closes.
  function card(form, opts = {}) {
    const c = el("div", "card sform");
    c.dataset.id = form.id;
    const ic = svg("lock", "i sm sf-lock");
    c.innerHTML = `<div class="sf-head">${ic}<span class="sf-title">${esc(form.title)}</span>${form.replace ? '<span class="sf-tag">New value</span>' : form.add_to ? '<span class="sf-tag">Adds to saved login</span>' : form.captured ? '<span class="sf-tag">Password captured</span>' : ""}</div>
      ${form.purpose ? `<div class="sf-purpose">${esc(form.purpose)}</div>` : ""}`;
    const f = el("form", "sf-fields"); f.noValidate = true; f.autocomplete = "off";
    const rows = (form.fields || []).map(fieldEl);
    rows.forEach(r => f.append(r));
    // account-migration: a sign-in the browser captured starts with its username filled in (never a secret value).
    const pre = form.prefill || {};
    rows.forEach(r => { const fd = (form.fields || []).find(x => x.name === r.dataset.name); if (pre[r.dataset.name] && fd && !fd.secret) r._inp.value = pre[r.dataset.name]; });
    let extra = {}; // the answer to "this site already has an account": _mode (update | keep | add) and _target
    const msg = el("div", "sf-msg");
    const acts = el("div", "sf-actions", `<button type="submit" class="btn accent sm sf-save">${svg("lock", "i xs")}<span>Save</span></button><button type="button" class="btn ghost sm sf-cancel">Not now</button>`);
    f.append(msg, acts);
    const where = (form.hosts || []).length ? ` · only sent to ${esc(form.hosts.join(", "))}` : "";
    const foot = el("div", "sf-foot", `${svg("shield-check", "i xs")}<span>Secured by ${esc(NAME)}</span><span class="sf-where">${where}</span>`);
    c.append(f, foot);
    const showErr = (bad, line) => {
      rows.forEach(r => { const e = bad[r.dataset.name] || ""; r.classList.toggle("bad", !!e); r.querySelector(".sf-err").textContent = e; });
      msg.textContent = line || "";
    };
    let busy = false;
    f.onsubmit = async e => {
      e.preventDefault();
      if (busy) return;
      rows.forEach(r => r._hide && r._hide());
      const values = {};
      rows.forEach(r => { values[r.dataset.name] = r._inp.value; });
      Object.assign(values, extra);
      const bad = check(form, values);
      if (Object.keys(bad).length) { showErr(bad, "Check the highlighted fields."); return; }
      busy = true; c.classList.add("busy");
      let r = null;
      try { r = await api().SecretFormSubmit(form.id, values); } catch (err) { r = { error: String(err) }; }
      for (const k in values) values[k] = ""; // nothing kept in this page once it's sent
      busy = false; c.classList.remove("busy");
      if (r && r.ok) {
        rows.forEach(x => { x._inp.value = ""; });
        fold(c, r.secret, true);
        if (opts.onDone) opts.onDone({ saved: true, secret: r.secret });
        return;
      }
      showErr((r && r.fields) || {}, (r && r.error) || "Couldn't save. Try again.");
      if (r && (r.existing || []).length) askExisting(r.existing);
    };
    // The site already has an account under another username: update it, keep the old one, or save both.
    const askExisting = list => {
      let box = c.querySelector(".sf-exist");
      if (box) box.remove();
      box = el("div", "sf-exist sf-via");
      const names = list.map(a => esc(a.username || a.host)).join(", ");
      box.innerHTML = `<div class="sf-via-q">Already saved for ${esc(list[0].host)}: ${names}</div><div class="sf-via-row"></div>`;
      const row = box.querySelector(".sf-via-row");
      const choices = list.map(a => [`Update ${a.username || "it"}`, { _mode: "update", _target: a.id }])
        .concat([["Keep the old one", { _mode: "keep" }], ["Save both", { _mode: "add" }]]);
      choices.forEach(([label, ans]) => {
        const b = el("button", "btn ghost sm sf-via-b", esc(label)); b.type = "button";
        b.onclick = () => { extra = ans; box.remove(); f.requestSubmit ? f.requestSubmit() : f.onsubmit(new Event("submit")); };
        row.append(b);
      });
      f.insertBefore(box, msg);
    };
    acts.querySelector(".sf-cancel").onclick = () => {
      rows.forEach(x => { x._inp.value = ""; });
      api().SecretFormCancel(form.id);
      fold(c, { title: form.title, type: form.type, service: form.service }, false);
      if (opts.onDone) opts.onDone({ saved: false });
    };
    // Dec 2026: a site that also signs in with Google, GitHub … asks how first; the fields wait until "Email" is picked.
    const via = form.via || [];
    if (via.length > 1) {
      const NAMES = { google: "Google", github: "GitHub", microsoft: "Microsoft", apple: "Apple", email: "Email and password" };
      const site = (form.hosts || [])[0] || "this site";
      const ask = el("div", "sf-via", `<div class="sf-via-q">How do you sign in to ${esc(site)}?</div><div class="sf-via-row"></div><div class="sf-via-err td"></div>`);
      const row = ask.querySelector(".sf-via-row");
      via.forEach(k => {
        const b = el("button", "btn ghost sm sf-via-b", esc(NAMES[k] || k)); b.type = "button"; b.dataset.via = k;
        b.onclick = async () => {
          row.querySelectorAll("button").forEach(x => { x.disabled = true; });
          let r = null;
          try { r = await api().SecretFormVia(form.id, k); } catch (err) { r = { error: String(err) }; }
          if (r && r.done && r.secret) { fold(c, r.secret, true); if (opts.onDone) opts.onDone({ saved: true, secret: r.secret }); return; }
          if (r && r.form) {
            const nc = card(r.form, opts);
            if (open[form.id] === c) open[form.id] = nc;
            c.replaceWith(nc);
            return;
          }
          row.querySelectorAll("button").forEach(x => { x.disabled = false; });
          ask.querySelector(".sf-via-err").textContent = (r && r.error) || "Couldn't switch. Try again.";
        };
        row.append(b);
      });
      f.style.display = "none";
      c.insertBefore(ask, f);
      ask.append(el("div", "sf-actions", `<button type="button" class="btn ghost sm sf-cancel2">Not now</button>`));
      ask.querySelector(".sf-cancel2").onclick = () => acts.querySelector(".sf-cancel").onclick();
      return c;
    }
    setTimeout(() => { const first = rows[0] && rows[0]._inp; if (first && opts.focus !== false) first.focus({ preventScroll: true }); }, 0);
    return c;
  }

  // pill is a saved (or skipped) secret's one line.
  function pill(s, saved = true) {
    const p = el("div", "sf-pill" + (saved ? "" : " skipped"));
    p.innerHTML = saved
      ? `<span class="sf-pic">${svg(iconFor(s), "i xs")}</span><span class="sf-pt">Saved ${esc(s.title || "secret")}</span>${s.preview ? `<span class="sf-pv mono">${esc(s.preview)}</span>` : ""}${svg("lock", "i xs sf-plock")}`
      : `<span class="sf-pic">${svg("lock", "i xs")}</span><span class="sf-pt">Didn't save ${esc(s.title || "secret")}</span>`;
    p.title = saved ? `Saved in your system keychain. ${NAME} uses it without seeing it.` : "Closed without saving";
    return p;
  }
  function fold(c, s, saved) {
    if (!c || c.classList.contains("folded-sf")) return;
    c.classList.add("folded-sf");
    c.replaceWith(pill(s, saved));
  }

  // ---------------- chat events ----------------
  const open = {};
  // show(form, target) puts the card in the chat (target = where; the app passes the live turn).
  function show(form, place) {
    const c = card(form);
    open[form.id] = c;
    if (place) place(c); else { const col = document.querySelector("#log .col"); if (col) col.append(c); }
    return c;
  }
  function done(d) {
    const c = d && open[d.id]; if (!c) return; delete open[d.id];
    if (!c.isConnected || c.classList.contains("folded-sf")) return;
    if (d.saved && d.secret) fold(c, d.secret, true);
    else fold(c, { title: (c.querySelector(".sf-title") || {}).textContent }, false);
  }
  function gone(d) {
    const c = d && open[d.id]; if (!c) return; delete open[d.id];
    if (!c.isConnected || c.classList.contains("folded-sf")) return;
    c.querySelectorAll("input,textarea").forEach(i => { i.value = ""; i.disabled = true; });
    c.classList.add("gone");
    const a = c.querySelector(".sf-actions"); if (a) a.innerHTML = '<span class="label">Closed</span>';
  }
  // fromResult is the pill for a request_secret step in a saved chat: "Saved GitLab access token (api_key) as secret …".
  function fromResult(result) {
    const r = String(result || "");
    const m = /^(?:Saved|Replaced the value of) (.+?) \((\w+)\) as secret ([a-z0-9_]+)\.(?: Preview: (.+?)\.)?/.exec(r);
    if (m) return pill({ title: m[1], type: m[2], id: m[3], preview: m[4] || "", service: (CACHE.find(s => s.id === m[3]) || {}).service }, true);
    if (/^Not saved/.test(r)) return pill({ title: "the secret" }, false);
    return null;
  }

  // ---------------- management (Settings › Secrets, Bots) ----------------
  let CACHE = [];
  async function list() { try { CACHE = (await api().Secrets()) || []; } catch (e) { CACHE = []; } return CACHE; }
  async function agents() { try { return (await api().SecretAgents()) || []; } catch (e) { return []; } }
  const when = ms => { if (!ms) return "never"; const d = (Date.now() - ms) / 1000; return d < 90 ? "just now" : d < 5400 ? Math.round(d / 60) + " min ago" : d < 129600 ? Math.round(d / 3600) + " h ago" : Math.round(d / 86400) + " d ago"; };
  const nameOf = (id, ags) => (ags.find(a => a.id === id) || { name: id.replace(/^bot:/, "") }).name;
  function accessLine(s, ags) {
    if (s.scope === "private") return `Private to ${NAME}'s chat`;
    if (!(s.allow || []).length) return "Shared with the team";
    return "Shared with " + s.allow.map(a => nameOf(a, ags)).join(", ");
  }

  // newForm is the "Add a secret" row: pick a kind, a title and a purpose, then the real card opens.
  function newForm(host, redraw) {
    const box = el("div", "sf-new");
    const kinds = Object.entries(KINDS).filter(([k]) => k !== "custom").map(([k, v]) => `<option value="${k}">${esc(v.label)}</option>`).join("");
    box.innerHTML = `<div class="keyrow"><select class="field sf-kind">${kinds}</select><input class="field sf-nt" placeholder="Title, e.g. GitLab access token"><input class="field sf-np" placeholder="What it's for (one line)"><button class="btn accent sm sf-go">${svg("plus", "i xs")}<span>Add</span></button></div><div class="td sf-nerr"></div>`;
    box.querySelector(".sf-go").onclick = async () => {
      const kind = box.querySelector(".sf-kind").value, title = box.querySelector(".sf-nt").value.trim(), purpose = box.querySelector(".sf-np").value.trim();
      const r = await api().SecretNew(kind, title || (KINDS[kind] || {}).label, purpose, []);
      const form = r && r.form, err = (r && r.error) || (!form ? "Couldn't open the form." : "");
      if (err) { box.querySelector(".sf-nerr").textContent = err; return; }
      const c = card(form, { onDone: () => setTimeout(redraw, 600) });
      box.replaceWith(c);
    };
    host.append(box);
  }

  function accessEditor(s, ags, redraw) {
    const p = el("div", "sf-acc");
    const priv = s.scope === "private";
    const allowAll = !(s.allow || []).length;
    p.innerHTML = `<label class="sf-chk"><input type="radio" name="sc-${esc(s.id)}" value="team" ${!priv ? "checked" : ""}> Team</label>
      <label class="sf-chk"><input type="radio" name="sc-${esc(s.id)}" value="private" ${priv ? "checked" : ""}> Only ${esc(NAME)}'s chat</label>
      <div class="sf-who ${priv ? "off" : ""}">${ags.map(a => `<label class="sf-chk"><input type="checkbox" value="${esc(a.id)}" ${a.id === "argus" ? "checked disabled" : (allowAll || (s.allow || []).includes(a.id)) ? "checked" : ""}> ${esc(a.name)}${a.label ? ` <em>${esc(a.label)}</em>` : ""}</label>`).join("")}</div>`;
    const save = async () => {
      const scope = p.querySelector('input[type=radio]:checked').value;
      const boxes = [...p.querySelectorAll(".sf-who input[type=checkbox]")];
      const on = boxes.filter(b => b.checked).map(b => b.value);
      const allow = on.length === boxes.length ? [] : on; // everyone ticked = the whole team, bots added later included
      await api().SecretUpdate(s.id, { scope, allow });
      redraw();
    };
    p.querySelectorAll("input").forEach(i => i.onchange = save);
    return p;
  }

  function rowEl(s, ags, redraw) {
    const r = el("div", "sf-row");
    const k = KINDS[s.type] || KINDS.custom;
    r.innerHTML = `<span class="sf-ric">${svg(iconFor(s), "i sm")}</span>
      <div class="sf-main"><div class="sf-rt"><b>${esc(s.title)}</b><span class="sf-kindl">${esc(k.label)}</span>${s.preview ? `<span class="mono sf-pv">${esc(s.preview)}</span>` : ""}</div>
        ${s.purpose ? `<div class="sf-rp">${esc(s.purpose)}</div>` : ""}
        <div class="sf-rm"><span>${esc(accessLine(s, ags))}</span><span>Used ${esc(when(s.last_used))}${s.used_by ? " by " + esc(nameOf(s.used_by, ags)) : ""}</span>${(s.hosts || []).length ? `<span>Only ${esc(s.hosts.join(", "))}</span>` : ""}</div></div>
      <div class="sf-ra"><button class="btn ghost xs" data-a="rename">Rename</button><button class="btn ghost xs" data-a="replace">Replace value</button><button class="btn ghost xs" data-a="access">Who can use it</button><button class="btn ghost xs" data-a="ref" title="Copy the placeholder agents use">Copy reference</button><button class="btn ghost xs danger" data-a="del">${svg("trash-2", "i xs")}</button></div>`;
    const slot = el("div", "sf-slot"); r.append(slot);
    const act = a => r.querySelector(`[data-a="${a}"]`);
    act("rename").onclick = () => {
      slot.innerHTML = "";
      const k2 = el("div", "keyrow", `<input class="field" value="${esc(s.title)}"><input class="field" placeholder="What it's for" value="${esc(s.purpose || "")}"><button class="btn accent sm">Save</button>`);
      k2.querySelector("button").onclick = async () => { const [t, p] = k2.querySelectorAll("input"); const e = await api().SecretUpdate(s.id, { title: t.value, purpose: p.value }); if (!e) redraw(); };
      slot.append(k2);
    };
    act("replace").onclick = async () => {
      slot.innerHTML = "";
      const res = await api().SecretReplace(s.id);
      const form = res && res.form, err = (res && res.error) || (!form ? "Couldn't open the form." : "");
      if (err) { slot.textContent = err; return; }
      slot.append(card(form, { onDone: () => setTimeout(redraw, 600) }));
    };
    act("access").onclick = () => { slot.innerHTML = ""; slot.append(accessEditor(s, ags, redraw)); };
    act("ref").onclick = () => { const ref = (s.refs || [])[0] || `{{secret:${s.id}}}`; if (navigator.clipboard) navigator.clipboard.writeText(ref); act("ref").textContent = "Copied"; setTimeout(() => { act("ref").textContent = "Copy reference"; }, 1400); };
    act("del").onclick = () => {
      slot.innerHTML = "";
      const c = el("div", "keyrow sf-del", `<span>Delete ${esc(s.title)} from your keychain? Anything that uses it stops working.</span><button class="btn danger sm">Delete</button><button class="btn ghost sm">Keep</button>`);
      const [y, n] = c.querySelectorAll("button");
      y.onclick = async () => { await api().SecretDelete(s.id); redraw(); };
      n.onclick = () => { slot.innerHTML = ""; };
      slot.append(c);
    };
    return r;
  }

  // manager(host) draws the list with every action. bot = "bot:<id>" shows only what that bot may use.
  async function manager(host, opts = {}) {
    const draw = async () => {
      const [all, ags] = await Promise.all([list(), agents()]);
      host.innerHTML = "";
      const head = el("div", "sf-mhead", `<div class="td">Saved in your system keychain. Agents use them by reference and never see the values. They stay on this computer.</div>`);
      host.append(head);
      const items = opts.bot ? all.filter(s => s.scope !== "private" && (!(s.allow || []).length || s.allow.includes(opts.bot))) : all;
      const rows = el("div", "sf-rows");
      if (!items.length) rows.append(el("div", "empty", opts.bot ? "No secrets shared with this bot yet." : `No saved secrets yet. Add one here, or ${esc(NAME)} asks with a secure form when it needs one.`));
      items.forEach(s => rows.append(rowEl(s, ags, draw)));
      host.append(rows);
      if (!opts.bot) newForm(host, draw);
      // account-migration: passwords saved in a browser or password manager come in from its CSV export.
      if (!opts.bot && typeof api().AccountImport === "function") {
        const imp = el("div", "sf-import keyrow", `<button type="button" class="btn line sm">${svg("upload", "i xs")}<span>Import passwords…</span></button><span class="td sf-import-msg">From a CSV export of Chrome, Edge, Firefox, Safari or a password manager.</span>`);
        imp.querySelector("button").onclick = async () => {
          const m = imp.querySelector(".sf-import-msg");
          const r = await api().AccountImport();
          if (!r || r.cancelled) return;
          if (r.error) { m.textContent = r.error; return; }
          m.textContent = `Added ${r.added}, updated ${r.updated}, already saved ${r.unchanged}` + (r.skipped ? `, skipped ${r.skipped}` : "") + ((r.failed || []).length ? `, couldn't save ${r.failed.length}` : "") + ". Delete the export file now: it holds your passwords in plain text.";
          setTimeout(draw, 2500);
        };
        host.append(imp);
      }
    };
    await draw();
    return draw;
  }

  // botAccess(botId) is the bot editor's "Secrets it can use" list: one switch per team secret.
  function botAccess(botId) {
    const g = el("div", "bf-sec sf-botacc", `<div class="bf-lab">${svg("lock", "i xs")} Secrets it can use</div><div class="sf-bl"></div>`);
    const listEl = g.querySelector(".sf-bl");
    const me = "bot:" + botId;
    (async () => {
      const [all, ags] = await Promise.all([list(), agents()]);
      const team = all.filter(s => s.scope !== "private");
      if (!team.length) { listEl.append(el("div", "td", "No team secrets yet. Add them in Settings › Secrets.")); return; }
      team.forEach(s => {
        const can = !(s.allow || []).length || s.allow.includes(me);
        const r = el("label", "sf-chk", `<input type="checkbox" ${can ? "checked" : ""}> ${svg(iconFor(s), "i xs")} ${esc(s.title)} <em>${esc((KINDS[s.type] || KINDS.custom).label)}</em>`);
        r.querySelector("input").onchange = async e => {
          let allow = (s.allow || []).slice();
          const everyone = ags.map(a => a.id);
          if (!allow.length) allow = everyone.slice();
          if (e.target.checked) { if (!allow.includes(me)) allow.push(me); } else allow = allow.filter(x => x !== me);
          if (everyone.every(a => allow.includes(a))) allow = [];
          await api().SecretUpdate(s.id, { allow });
          s.allow = allow;
        };
        listEl.append(r);
      });
    })();
    return g;
  }

  window.SecretForm = { card, pill, show, done, gone, fromResult, manager, botAccess, check, luhn, expiryOK, KINDS, list, get cached() { return CACHE; } };
  // Settings › Secrets.
  window.SETTINGS_FNS = window.SETTINGS_FNS || {};
  window.SETTINGS_FNS.secrets = async col => { const g = el("div", "group sf-settings"); col.append(g); await manager(g); };
  if (window.go && window.go.main && window.go.main.App && api().Secrets) list(); // the Settings row's count
})();
