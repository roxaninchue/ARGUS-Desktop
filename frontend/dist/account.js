// Argus account: sign in / create an account (Google, GitHub, email + password)
// through Argus's sign-in service, and Settings › Account. Required (Dec 2026, signGate): connectors,
// chats stay on this computer either way; model keys sync with the account while
// signed in (keysync.go). Loaded after accounts.js.

IC.user = IC.user || '<circle cx="8" cy="5.5" r="2.75"/><path d="M2.5 14c.6-2.9 2.8-4.5 5.5-4.5s4.9 1.6 5.5 4.5"/>';
IC.mail = IC.mail || '<rect x="1.5" y="3.5" width="13" height="9"/><path d="m1.5 4 6.5 5 6.5-5"/>';

let ACCT = null; // last AccountState()
let signMode = "signin"; // signin | signup

async function loadAccount() { ACCT = await API().AccountState() || { signed_in: false, login: {} }; topAvatar(); signGate(ACCT); return ACCT; }

// The sign-in gate (Dec 2026): nobody uses the app signed out. Until the account says signed_in,
// a full-screen sign in / sign up page covers everything and there is no way past it (no skip,
// no back, Esc does nothing). Signing out or deleting the account brings it straight back.
// While the first account state is loading the app stays hidden (body.signwait in index.html).
let signGateEl = null, signGateKey = "";
// The field to start on: email, else the first visible field or button (code / MFA / pending steps).
const sgFirst = () => signGateEl && (signGateEl.querySelector("input[name=email]") || [...signGateEl.querySelectorAll("input, button:not([disabled])")].find(x => x.offsetParent !== null));
function signGate(st) {
  if (document.body.classList.contains("signwait")) startupMark("ui_visible");
  document.body.classList.remove("signwait");
  const out = !st || !st.signed_in;
  const locked = !!(st && st.locked); // the lock screen (Windows Hello / Touch ID) handles a sealed session
  const show = out && !locked;
  document.body.classList.toggle("signgated", show);
  if (!show) { if (signGateEl) { signGateEl.remove(); signGateEl = null; } signGateKey = ""; return; }
  const key = [st && st.pending, st && st.code && st.code.code, st && st.online, !!MFA, !!VERIFY].join("|");
  if (signGateEl && key === signGateKey) return; // keep what the user is typing
  signGateKey = key;
  if (!signGateEl) {
    signGateEl = h("div", "signgate");
    signGateEl.setAttribute("role", "dialog"); signGateEl.setAttribute("aria-modal", "true"); signGateEl.setAttribute("aria-label", "Sign in to " + BrandName.NAME);
    document.body.append(signGateEl);
  }
  signGateEl.innerHTML = "";
  const col = h("div", "sgcol");
  col.append(h("div", "sgbrand", `<img class="logo big" src="logo.svg" alt=""><div class="bname">${BrandName.UPPER}</div>`));
  const f = signinForm(async () => { await loadAccount(); });
  col.append(f); signGateEl.append(col);
  // A new account added from the user picker can go back to it (and the picker can remove it) instead of
  // being stuck on sign-in (Finn, 2026-12-11).
  if (window.Users && window.Users.count) window.Users.count().then(n => {
    if (n < 2 || !signGateEl || !signGateEl.contains(col) || col.querySelector(".sgback")) return;
    const b = h("button", "btn ghost sm sgback", "← Back to users");
    b.type = "button"; b.onclick = () => window.Users.switchUser();
    col.append(b);
  }).catch(() => {});
  const first = sgFirst();
  if (first && !signGateEl.contains(document.activeElement)) { try { first.focus(); } catch (e) {} setTimeout(() => { if (signGateEl && !signGateEl.contains(document.activeElement)) try { first.focus(); } catch (e) {} }, 400); }
}
// Nothing behind the gate keeps focus (the chat input grabs it on load).
document.addEventListener("focusin", e => {
  if (!signGateEl || !document.body.classList.contains("signgated") || signGateEl.contains(e.target)) return;
  if (document.body.classList.contains("userpicking")) return; // the user picker (users.js) is on top and keeps focus
  const f = sgFirst(); if (f) f.focus();
}, true);
// Keep keyboard focus inside the gate and swallow Esc so nothing behind it opens.
document.addEventListener("keydown", e => {
  if (!signGateEl || !document.body.classList.contains("signgated")) return;
  if (document.body.classList.contains("userpicking")) return; // the user picker (users.js) takes the keys
  if (e.key === "Escape") { e.stopImmediatePropagation(); e.preventDefault(); return; }
  if (!signGateEl.contains(e.target) && e.key !== "Tab") { e.stopImmediatePropagation(); e.preventDefault(); }
  if (e.key === "Tab") {
    const fs = [...signGateEl.querySelectorAll("button:not([disabled]), input, a[href]")].filter(x => x.offsetParent !== null);
    if (!fs.length) return;
    const i = fs.indexOf(document.activeElement);
    if (e.shiftKey && (i <= 0)) { e.preventDefault(); fs[fs.length - 1].focus(); }
    else if (!e.shiftKey && (i === -1 || i === fs.length - 1)) { e.preventDefault(); fs[0].focus(); }
  }
}, true);

// Profile pictures (blaze-auth 0.9.3): avatar_url is "" (letter avatar) or an https image.
// The letter is the first character of the name (else the email) on a colour hashed from it,
// the same colours and hash as the website.
const AV_COLORS = ["#0071e3", "#34a853", "#af52de", "#c76b00", "#ff2d55", "#5856d6", "#00a2b8", "#a2845e"]; // orange darkened (Dec 2026): white letters on #ff9500 were 2.2:1
function avLetter(u) { return ((u.name || u.email || "?").trim()[0] || "?").toUpperCase(); }
function avColor(u) { const s = (u.name || u.email || ""); let h = 0; for (let i = 0; i < s.length; i++) h = (h * 31 + s.charCodeAt(i)) >>> 0; return AV_COLORS[h % AV_COLORS.length]; }

// The top-bar avatar shows the signed-in account's picture or letter.
function topAvatar() {
  const b = $("#avatar"); if (!b) return;
  if (!b.dataset.icon) b.dataset.icon = b.innerHTML;
  const u = ACCT && ACCT.signed_in && ACCT.user;
  planBadge(u);
  if (!u) { b.innerHTML = b.dataset.icon; b.classList.remove("hasav"); b.style.background = ""; delete b.dataset.key; return; }
  const key = (u.avatar_url || "") + "|" + avLetter(u);
  if (b.dataset.key === key) return;
  b.dataset.key = key; b.classList.add("hasav");
  b.style.background = avColor(u); b.textContent = avLetter(u);
  if (/^https:\/\//.test(u.avatar_url || "")) {
    const img = new Image(); img.alt = ""; img.referrerPolicy = "no-referrer";
    img.onload = () => { if (b.dataset.key === key) { b.textContent = ""; b.append(img); } };
    img.src = u.avatar_url;
  }
}

// The plan badge (Basic / Standard / Pro) sits centred on the avatar's bottom edge, like the
// website's. The plan comes from Argus Cloud's /v1/billing/me (AccountPlan, cached 10 minutes).
const PLAN_NAMES = { basic: "Basic", standard: "Standard", pro: "Pro" };
let PLAN = "", planFor = "";
async function planBadge(u, force) {
  const b = $("#avatar"); if (!b) return;
  let wrap = b.parentElement;
  if (!wrap.classList.contains("avwrap")) { wrap = h("span", "avwrap"); b.before(wrap); wrap.append(b); }
  let pill = $(".avplan", wrap);
  const who = u ? u.id || u.email : "";
  if (!u) { PLAN = ""; planFor = ""; if (pill) pill.remove(); return; }
  if (force || who !== planFor) {
    planFor = who;
    try { PLAN = (API().AccountPlan ? await API().AccountPlan(!!force) : "") || ""; } catch (e) { PLAN = ""; }
  }
  if (!PLAN_NAMES[PLAN]) { if (pill) pill.remove(); return; }
  if (!pill) { pill = h("span", "avplan"); wrap.append(pill); }
  pill.textContent = PLAN_NAMES[PLAN]; pill.dataset.plan = PLAN;
}

// Picks a picture, centre-crops it to a 256 px square and compresses it under 256 KB
// (WebP from quality 0.85 down, PNG if WebP isn't available), then uploads it.
function pickAvatar(done) {
  const inp = document.createElement("input"); inp.type = "file"; inp.accept = "image/png,image/jpeg,image/webp";
  inp.onchange = async () => {
    const f = inp.files && inp.files[0]; if (!f) return;
    try {
      const url = await avatarDataURL(f);
      const r = await API().AccountAvatar(url);
      if (!r || r.error) { toast((r && r.error) || "Couldn't save the picture.", "bad"); return; }
      ACCT = r.state || await loadAccount(); topAvatar(); toast("Picture updated", "ok"); done && done();
    } catch (e) { toast("Couldn't read that picture.", "bad"); }
  };
  inp.click();
}

function avatarDataURL(file) {
  return new Promise((ok, bad) => {
    const img = new Image(), src = URL.createObjectURL(file);
    img.onerror = () => { URL.revokeObjectURL(src); bad(new Error("not an image")); };
    img.onload = () => {
      URL.revokeObjectURL(src);
      const n = Math.min(img.naturalWidth, img.naturalHeight), cv = document.createElement("canvas");
      cv.width = cv.height = 256;
      cv.getContext("2d").drawImage(img, (img.naturalWidth - n) / 2, (img.naturalHeight - n) / 2, n, n, 0, 0, 256, 256);
      const size = d => Math.floor((d.length - d.indexOf(",") - 1) * 3 / 4);
      for (let q = 0.85; q >= 0.3; q -= 0.1) {
        const d = cv.toDataURL("image/webp", q);
        if (d.startsWith("data:image/webp") && size(d) <= 256 * 1024) return ok(d);
      }
      const d = cv.toDataURL("image/png");
      if (size(d) <= 256 * 1024) return ok(d);
      bad(new Error("too big"));
    };
    img.src = src;
  });
}

function initials(u) {
  const s = (u.name || u.email || "?").trim();
  const p = s.split(/[\s@._-]+/).filter(Boolean);
  return ((p[0] || "?")[0] + (p.length > 1 && u.name ? p[1][0] : "")).toUpperCase();
}

function avatar(u, big) {
  const a = h("span", "uav" + (big ? " big" : ""), esc(avLetter(u)));
  a.style.background = avColor(u); a.style.color = "#fff";
  if (u.avatar_url && /^https:\/\//.test(u.avatar_url)) {
    const img = new Image(); img.alt = ""; img.referrerPolicy = "no-referrer";
    img.onload = () => { a.textContent = ""; a.append(img); };
    img.src = u.avatar_url;
  }
  return a;
}

// The two-factor step (blaze-auth 0.9.1): an authenticator app code, or a code emailed to
// the account. Without an app the email has already gone out (Go sends it).
let MFA = null;
function mfaForm(onDone) {
  const m = MFA, app = (m.methods || []).includes("app"), mail = (m.methods || []).includes("email"), rec = (m.methods || []).includes("recovery");
  let byEmail = !app || !!m.sent_to;
  const box = h("div", "signbox mfabox");
  const draw = () => {
    box.innerHTML = `<div class="label acc">Two-factor sign-in</div><h2>${byEmail ? "Check your email" : "Enter your code"}</h2>
      <p class="sub small">${byEmail ? (m.sent_to ? `${BrandName.NAME} sent a 6-digit code to <span class="mono">${esc(m.sent_to)}</span>. It works for 10 minutes.` : `${BrandName.NAME} can send a 6-digit code to <span class="mono">${esc(m.email_hint || "your email")}</span>.`) : ("Open your authenticator app and type the 6-digit code for " + BrandName.NAME + ".")}${rec ? " You can also use a recovery code." : ""}</p>
      <form class="formgrid signform" autocomplete="off">
        <div class="fg"><label class="label">${byEmail ? "6-digit code from the email" : "Code"}</label><input class="field mono" name="code" inputmode="numeric" autocomplete="one-time-code" placeholder="123456" required></div>
        <div class="out small" role="alert"></div>
        <button class="btn accent go" type="submit">Verify</button>
      </form>
      <div class="switch small sub mfalinks"></div>`;
    const out = $(".out", box), links = $(".mfalinks", box);
    if (m.send_error) { out.className = "out small bad"; out.textContent = m.send_error; m.send_error = ""; }
    const link = (t, f) => { const b = h("button", "btn ghost xs", t); b.type = "button"; b.onclick = f; links.append(b); };
    const send = async () => {
      out.className = "out small sub"; out.textContent = "Sending a code…";
      const r = await API().AccountMFAEmail(m.token);
      if (!r || r.error) { out.className = "out small bad"; out.textContent = (r && r.error) || "Couldn't send the code."; return; }
      m.sent_to = r.sent; byEmail = true; draw();
      const o = $(".out", box); o.className = "out small ok"; o.textContent = "Code sent.";
    };
    if (mail && !byEmail) link("Email me a code instead", send);
    if (byEmail && mail) link(m.sent_to ? "Send a new code" : "Send the code", send);
    if (byEmail && app) link("Use my authenticator app", () => { byEmail = false; draw(); });
    link("Start over", () => { MFA = null; box.replaceWith(signinForm(onDone)); });
    const form = $("form", box);
    form.onsubmit = async e => {
      e.preventDefault();
      const go = $(".go", box);
      go.disabled = true; out.className = "out small sub"; out.textContent = "Checking…";
      const r = await API().AccountMFAVerify(m.token, new FormData(form).get("code") || "");
      go.disabled = false;
      if (!r || r.error) { out.className = "out small bad"; out.textContent = (r && r.error) || "That code didn't work."; if (r && /expired/.test(r.error || "")) { MFA = null; setTimeout(() => box.replaceWith(signinForm(onDone)), 1500); } return; }
      MFA = null;
      ACCT = r.state || await loadAccount();
      toast("Signed in as " + ACCT.user.email, "ok");
      onDone && onDone();
    };
    setTimeout(() => { const i = $("input", box); if (i) i.focus(); }, 30);
  };
  draw();
  return box;
}

// Confirming the email (blaze-auth 0.10.0): a new account, or a sign-in to an account whose email
// isn't confirmed yet, waits for the 6-digit code the server already mailed.
let VERIFY = null;
function verifyForm(onDone) {
  const v = VERIFY;
  const box = h("div", "signbox mfabox verifybox");
  box.innerHTML = `<div class="label acc">${BrandName.NAME} account</div><h2>Confirm your email</h2>
    <p class="sub small">${BrandName.NAME} sent a 6-digit code to <span class="mono">${esc(v.email_hint || "your email")}</span>. It works for 10 minutes.</p>
    <form class="formgrid signform" autocomplete="off">
      <div class="fg"><label class="label">6-digit code from the email</label><input class="field mono" name="code" inputmode="numeric" autocomplete="one-time-code" placeholder="123456" required></div>
      <div class="out small" role="alert"></div>
      <button class="btn accent go" type="submit">Confirm</button>
    </form>
    <div class="switch small sub mfalinks"></div>`;
  const out = $(".out", box), links = $(".mfalinks", box);
  const link = (t, f) => { const b = h("button", "btn ghost xs", t); b.type = "button"; b.onclick = f; links.append(b); };
  link("Send a new code", async () => {
    out.className = "out small sub"; out.textContent = "Sending a code…";
    const r = await API().AccountVerifyResend(v.token);
    if (!r || r.error) { out.className = "out small bad"; out.textContent = (r && r.error) || "Couldn't send the code."; return; }
    out.className = "out small ok"; out.textContent = "Code sent.";
  });
  link("Start over", () => { VERIFY = null; box.replaceWith(signinForm(onDone)); });
  const form = $("form", box);
  form.onsubmit = async e => {
    e.preventDefault();
    const go = $(".go", box);
    go.disabled = true; out.className = "out small sub"; out.textContent = "Checking…";
    const r = await API().AccountVerifyEmail(v.token, new FormData(form).get("code") || "");
    go.disabled = false;
    if (r && r.mfa) { VERIFY = null; MFA = r.mfa; box.replaceWith(mfaForm(onDone)); return; }
    if (!r || r.error) { out.className = "out small bad"; out.textContent = (r && r.error) || "That code didn't work."; if (r && /expired/.test(r.error || "")) { VERIFY = null; setTimeout(() => box.replaceWith(signinForm(onDone)), 1500); } return; }
    VERIFY = null;
    ACCT = r.state || await loadAccount();
    toast("Welcome to " + BrandName.NAME, "ok");
    onDone && onDone();
  };
  setTimeout(() => { const i = $("input", box); if (i) i.focus(); }, 30);
  return box;
}

// The sign-in / sign-up form. onDone runs after a successful sign-in.
function signinForm(onDone) {
  if (MFA) return mfaForm(onDone);
  if (VERIFY) return verifyForm(onDone);
  const st = ACCT || { login: {} };
  const box = h("div", "signbox");
  const pend = st.pending;
  if (pend === "code" && st.code) {
    // 0.26.1: sign in with a code. Approve it on any device or browser where you're signed in.
    const c = st.code;
    box.innerHTML = `<div class="label acc">${BrandName.NAME} account</div><h2>Sign in with a code</h2>
      <p class="sub small">Open the page below on any phone or computer where you're signed in to ${BrandName.NAME} and approve this code. Nothing to type here.</p>
      <div class="devcode mono" aria-label="Your code">${esc(c.code)}</div>
      <div class="keyrow" style="margin-top:12px"><button class="btn accent sm open">Open the approval page</button><button class="btn line sm copy">Copy code</button><button class="btn ghost sm cancel">Cancel</button></div>
      <div class="small sub" style="margin-top:10px"><span class="mono">${esc(c.url)}</span></div>
      <div class="waitline" style="margin-top:12px"><span class="sq"></span><span>Waiting for approval…</span></div>`;
    $(".open", box).onclick = () => API().OpenURL(c.full || c.url);
    $(".copy", box).onclick = async () => { try { await navigator.clipboard.writeText(c.code); toast("Code copied", "ok"); } catch (e) { toast(c.code); } };
    $(".cancel", box).onclick = async () => { await API().AccountCancel(); await loadAccount(); box.replaceWith(signinForm(onDone)); };
    return box;
  }
  if (pend) {
    box.innerHTML = `<div class="label acc">${BrandName.NAME} account</div><h2>Finish in your browser</h2>
      <div class="waitline"><span class="sq"></span><span>Waiting for ${esc(pend === "github" ? "GitHub" : "Google")} to send you back to ${BrandName.NAME}…</span></div>
      <div class="keyrow" style="margin-top:16px"><button class="btn line sm cancel">Cancel</button></div>`;
    $(".cancel", box).onclick = async () => { await API().AccountCancel(); await loadAccount(); box.replaceWith(signinForm(onDone)); };
    return box;
  }
  const up = signMode === "signup";
  box.innerHTML = `<div class="label acc">${BrandName.NAME} account</div><h2>${up ? ("Create your " + BrandName.NAME + " account") : ("Sign in to " + BrandName.NAME)}</h2>
    <p class="sub small">${up ? "You need an account to use " + BrandName.NAME + "." : "Sign in to use " + BrandName.NAME + "."} Your chats, connectors and keys stay on this computer.</p>
    <div class="oauthbtns"></div>
    <div class="ordiv"><span class="label weak">or with email</span></div>
    <form class="formgrid signform" autocomplete="on">
      <div class="fg nm" ${up ? "" : "hidden"}><label class="label">Name <span class="weak">optional</span></label><input class="field" name="name" autocomplete="name" placeholder="Your name"></div>
      <div class="fg"><label class="label">Email</label><input class="field" name="email" type="email" autocomplete="email" placeholder="you@example.com" required></div>
      <div class="fg"><label class="label">Password</label><input class="field" name="password" type="password" autocomplete="${up ? "new-password" : "current-password"}" placeholder="${up ? "At least 8 characters" : "Your password"}" required></div>
      <div class="out small" role="alert"></div>
      <button class="btn accent go" type="submit">${up ? "Create account" : "Sign in"}</button>
    </form>
    <div class="switch small sub">${up ? "Already have an account?" : ("New to " + BrandName.NAME + "?")} <button class="btn ghost xs sw">${up ? "Sign in" : "Create an account"}</button></div>`;
  const ob = $(".oauthbtns", box);
  [["google", "Google"], ["github", "GitHub"]].forEach(([id, name]) => {
    const on = st.login && st.login[id];
    const b = h("button", "btn line obtn", `${logo(id)}<span>Continue with ${name}</span>${on ? "" : '<span class="soon label weak">Soon</span>'}`);
    b.type = "button";
    b.disabled = !on;
    b.title = on ? `Sign in with your ${name} account in the browser` : `Sign in with ${name} isn't switched on yet`;
    b.onclick = async () => {
      const err = await API().AccountSignIn(id);
      if (err) { toast(err, "error"); return; }
      await loadAccount(); box.replaceWith(signinForm(onDone));
    };
    ob.append(b);
  });
  // 0.26.1: a code works without a browser redirect to this computer (headless, remote, locked-down machines).
  const cb = h("button", "btn line obtn", `${icon("key", "i sm")}<span>Sign in with a code</span>`);
  cb.type = "button"; cb.disabled = !st.online; cb.title = "Approve a code from your phone or another browser";
  cb.onclick = async () => {
    cb.disabled = true;
    const r = await API().AccountSignInCode();
    cb.disabled = false;
    if (!r || r.error) { toast((r && r.error) || "Couldn't start a code sign-in.", "error"); return; }
    await loadAccount(); box.replaceWith(signinForm(onDone));
  };
  ob.append(cb);
  if (!st.online) $(".ordiv", box).insertAdjacentHTML("afterend", `<div class="callout small">${icon("x")}<div>${BrandName.NAME} can't reach its sign-in service right now. Check your connection.</div></div>`);
  $(".sw", box).onclick = () => { signMode = up ? "signin" : "signup"; box.replaceWith(signinForm(onDone)); };
  const form = $("form", box);
  form.onsubmit = async e => {
    e.preventDefault();
    const out = $(".out", box), go = $(".go", box), f = new FormData(form);
    go.disabled = true; out.className = "out small sub"; out.textContent = up ? "Creating your account…" : "Signing in…";
    const r = await API().AccountEmail(up ? "signup" : "signin", f.get("name") || "", f.get("email") || "", f.get("password") || "");
    go.disabled = false;
    if (r && r.mfa) { MFA = r.mfa; box.replaceWith(mfaForm(onDone)); return; }
    if (r && r.verify) { VERIFY = r.verify; box.replaceWith(verifyForm(onDone)); return; }
    if (!r || r.error) { out.className = "out small bad"; out.textContent = (r && r.error) || "Sign-in failed."; return; }
    ACCT = r.state || await loadAccount();
    toast(up ? ("Welcome to " + BrandName.NAME) : "Signed in as " + ACCT.user.email, "ok");
    onDone && onDone();
  };
  return box;
}

// Signed-in account card (Settings › Account and the top of Accounts).
function accountCard(compact, redraw) {
  const u = ACCT.user;
  const card = h("div", "ucard" + (compact ? " compact" : ""));
  const via = (u.providers || []).map(p => p === "github" ? "GitHub" : p === "google" ? "Google" : p);
  if (u.has_password) via.push("Email");
  const since = u.created_at ? new Date(u.created_at * 1000).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric" }) : "";
  card.append(avatar(u, !compact));
  const main = h("div", "um", `<div class="label acc">${BrandName.NAME} account</div><div class="un">${esc(u.name || u.email.split("@")[0])}</div><div class="ue mono">${esc(u.email)}</div>`);
  card.append(main);
  const acts = h("div", "uacts");
  if (compact) {
    const m = h("button", "btn ghost sm", `Manage${icon("chev", "i sm")}`); m.onclick = () => show("settings", "account"); acts.append(m);
    card.classList.add("click"); card.onclick = e => { if (!e.target.closest("button")) show("settings", "account"); };
  } else {
    main.append(h("div", "upills", via.map(v => `<span class="pill">${esc(v)}</span>`).join("") + (u.email_verified ? '<span class="pill acc">Verified</span>' : "")));
    if (since) main.append(h("div", "note2", `Member since ${esc(since)}`));
    const pic = h("button", "btn line sm", u.avatar_url ? "Change picture" : "Add picture");
    pic.onclick = () => pickAvatar(redraw); acts.append(pic);
    if (u.avatar_url) {
      const rm = h("button", "btn ghost sm", "Remove picture");
      rm.onclick = async () => { rm.disabled = true; const r = await API().AccountAvatar(""); if (!r || r.error) { rm.disabled = false; toast((r && r.error) || "Couldn't remove the picture.", "bad"); return; } ACCT = r.state || await loadAccount(); topAvatar(); redraw && redraw(); };
      acts.append(rm);
    }
    const so = h("button", "btn line sm", "Sign out");
    so.onclick = async () => { so.disabled = true; await API().AccountSignOut(); await loadAccount(); toast(("Signed out of " + BrandName.NAME)); redraw && redraw(); };
    acts.append(so);
  }
  card.append(acts);
  return card;
}

function signedOutCard() {
  const card = h("div", "ucard compact out click", `<span class="uav off">${icon("user")}</span><div class="um"><div class="label">${BrandName.NAME} account</div><div class="un">Not signed in</div><div class="ue">Sign in with Google, GitHub or email.</div></div>`);
  const b = h("button", "btn line sm", "Sign in");
  b.onclick = e => { e.stopPropagation(); show("signin"); };
  card.onclick = () => show("signin");
  const a = h("div", "uacts"); a.append(b); card.append(a);
  return card;
}

// Full-screen sign-in page.
async function signinView(el, mode) {
  if (mode === "signup" || mode === "signin") signMode = mode;
  await loadAccount();
  const pg = h("div", "page signpage"); const col = h("div", "col"); pg.append(col); el.append(pg);
  if (ACCT.signed_in) { show("settings", "account"); return; }
  col.append(signinForm(() => show("settings", "account")));
}

window.VIEWS = window.VIEWS || {};
window.VIEWS.signin = signinView;

SECTIONS.unshift(["account", "Account", "user"]);
window.SETTINGS_FNS = window.SETTINGS_FNS || {};
window.SETTINGS_FNS.account = async (col, redraw) => {
  await loadAccount();
  if (!ACCT.signed_in) {
    col.append(signinForm(redraw));
    return;
  }
  col.append(accountCard(false, redraw));
  const g = group("What your account does", "");
  g.append(h("div", "box pad note2 acctnote", ("Your " + BrandName.NAME + " account is who you are across " + BrandName.NAME + " apps. One-click connectors work with or without it, and your connectors never leave this computer. Your chats and memory stay here too unless you switch on Sync across devices below, which keeps an encrypted copy only your passphrase opens. Your model keys follow your account to " + BrandName.NAME + " on your phone and other computers.")));
  col.append(g);
  const ks = group("Model keys", ("Shared with " + BrandName.NAME + " CLI on this computer. While you're signed in, they also sync, encrypted, with " + BrandName.NAME + " on your phone and your other computers."));
  const kb = h("div", "box pad keyrow");
  const kn = h("div", "note2", "");
  const fmt = st => st && st.lastSync ? "Last synced " + new Date(st.lastSync * 1000).toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" }) : "Not synced yet";
  try { kn.textContent = fmt(await API().KeySyncState()); } catch (e) { kn.textContent = ""; }
  const sb = h("button", "btn line sm", "Sync now");
  sb.onclick = async () => {
    sb.disabled = true;
    const st = await API().KeySyncNow();
    sb.disabled = false;
    kn.textContent = fmt(st);
    if (st && st.message) toast(st.message, st.available === false ? undefined : "ok");
  };
  kb.append(kn, sb); ks.append(kb); col.append(ks);
  col.append(securityGroup(redraw));
  const d = group("Delete account");
  const bx = h("div", "box pad keyrow dangerrow");
  bx.append(h("div", "note2", ("Deletes your " + BrandName.NAME + " account and signs out everywhere. Nothing on this computer is removed.")));
  const del = h("button", "btn ghost sm danger", "Delete account");
  del.onclick = async () => {
    if (!del.dataset.sure) { del.dataset.sure = 1; del.textContent = "Delete for good? Click again"; return; }
    del.disabled = true;
    const err = await API().AccountDelete();
    if (err) { toast(err, "error"); del.disabled = false; return; }
    await loadAccount(); toast(("Your " + BrandName.NAME + " account is deleted")); redraw();
  };
  bx.append(del); d.append(bx); col.append(d);
};

// Account › Security: emailed sign-in codes (blaze-auth 0.9.1). Switching needs a code from the email.
function securityGroup(redraw) {
  const u = ACCT.user, tf = u.two_factor_methods || {};
  const g = group("Security", tf.app ? "Two-factor sign-in with your authenticator app is on." : "Ask for a second step when you sign in on a new device.");
  const bx = h("div", "box pad");
  const row = h("label", "toggle", `<input type="checkbox" ${tf.email ? "checked" : ""}><span><span class="tt">Email codes</span><span class="td" style="display:block">When you sign in, ${BrandName.NAME} emails a 6-digit code to <span class="mono">${esc(u.email)}</span>.</span></span>`);
  const cb = $("input", row), step = h("div", "keyrow mfastep"), out = h("div", "out small", "");
  step.hidden = true;
  cb.onchange = async () => {
    const want = cb.checked; cb.checked = !want; cb.disabled = true;
    out.className = "out small sub"; out.textContent = "Sending a code…";
    const r = await API().AccountEmailCodesSend(want);
    cb.disabled = false;
    if (!r || r.error) { out.className = "out small bad"; out.textContent = (r && r.error) || "Couldn't send the code."; return; }
    out.className = "out small sub"; out.textContent = `Enter the code sent to ${r.sent || u.email}${!want && tf.app ? " (or an app code)" : ""}.`;
    step.innerHTML = `<input class="field mono" inputmode="numeric" autocomplete="one-time-code" placeholder="123456"><button class="btn accent sm">${want ? "Turn on" : "Turn off"}</button><button class="btn ghost sm">Cancel</button>`;
    step.hidden = false;
    const [inp] = $$("input", step), [ok, cancel] = $$("button", step);
    inp.focus();
    cancel.onclick = () => { step.hidden = true; out.textContent = ""; };
    const done = async () => {
      ok.disabled = true;
      const s = await API().AccountEmailCodesSet(want, inp.value);
      ok.disabled = false;
      if (!s || s.error) { out.className = "out small bad"; out.textContent = (s && s.error) || "That code didn't work."; return; }
      ACCT = s.state || await loadAccount();
      toast(want ? "Email codes are on" : "Email codes are off", "ok");
      redraw && redraw();
    };
    ok.onclick = done; inp.onkeydown = e => { if (e.key === "Enter") done(); };
  };
  bx.append(row, step, out);
  const bio = bioRow(redraw);
  if (bio) bx.prepend(bio);
  g.append(bx);
  return g;
}

// 0.20.0 Account › Security: Unlock with Windows Hello / Touch ID (biolock_app.go). Hidden where the
// platform has none (Linux). The row explains when the build can only check presence (unsigned macOS).
function bioRow(redraw) {
  const b = ACCT && ACCT.bio;
  if (!b || (!b.available && !b.on)) return null;
  const what = b.label || "Windows Hello";
  const desc = !b.available ? esc(b.reason || (what + " isn't available right now."))
    : b.on ? (b.key_bound ? `Your sign-in is sealed by ${esc(what)}. ${BrandName.NAME} opens with one fingerprint, face or PIN tap, and asks again before deleting your account.`
      : `${BrandName.NAME} asks for ${esc(what)} when it opens and before deleting your account. This build can't seal your sign-in to ${esc(what)} yet, so it stays in your keychain.`)
    : `Open ${BrandName.NAME} and approve sensitive actions with your fingerprint, face or PIN instead of signing in again.`;
  const wrap = h("div", "biorow");
  const row = h("label", "toggle", `<input type="checkbox" ${b.on ? "checked" : ""} ${b.available || b.on ? "" : "disabled"}><span><span class="tt">Unlock with ${esc(what)}</span><span class="td" style="display:block">${desc}</span></span>`);
  const cb = $("input", row), out = h("div", "out small", "");
  cb.onchange = async () => {
    const want = cb.checked; cb.checked = !want; cb.disabled = true;
    out.className = "out small sub"; out.textContent = `Waiting for ${what}…`;
    const err = await (want ? API().BioEnable() : API().BioDisable());
    cb.disabled = false;
    if (err && err !== "cancelled") { out.className = "out small bad"; out.textContent = err; return; }
    out.textContent = "";
    if (!err) { ACCT = await loadAccount(); toast(want ? `${what} is on` : `${what} is off`, "ok"); redraw && redraw(); }
  };
  wrap.append(row, out);
  if (b.on) {
    const lk = h("button", "btn line sm", "Lock now");
    lk.onclick = () => API().BioLock();
    const kr = h("div", "keyrow"); kr.append(lk); wrap.append(kr);
  }
  return wrap;
}

// The lock screen: Argus opened with the lock on. One button, tried once by itself.
let bioLockEl = null, bioAutoTried = false;
function bioLockScreen(st) {
  const show = !!(st && st.locked);
  document.body.classList.toggle("biolocked", show);
  if (!show) { if (bioLockEl) { bioLockEl.remove(); bioLockEl = null; } bioAutoTried = false; return; }
  if (bioLockEl) return;
  const what = (st.bio && st.bio.label) || "Windows Hello";
  bioLockEl = h("div", "biolock", `<div class="bioc"><img class="logo big" src="logo.svg" alt=""><div class="bname">${BrandName.UPPER}</div>
    <h2>${BrandName.NAME} is locked</h2><p class="sub small">${st.user && st.user.email ? `Signed in as <span class="mono">${esc(st.user.email)}</span>.` : ""}</p>
    <button class="btn accent go">Unlock with ${esc(what)}</button><div class="out small" role="alert"></div>
    <button class="btn ghost xs other">Sign in another way</button></div>`);
  const go = $(".go", bioLockEl), out = $(".out", bioLockEl);
  const unlock = async () => {
    go.disabled = true; out.className = "out small sub"; out.textContent = `Waiting for ${what}…`;
    const err = await API().BioUnlock();
    go.disabled = false;
    if (!err) { out.textContent = ""; return; } // the "account" event takes the lock screen away
    out.className = err === "cancelled" ? "out small sub" : "out small bad";
    out.textContent = err === "cancelled" ? "" : err;
  };
  go.onclick = unlock;
  $(".other", bioLockEl).onclick = async () => { await API().BioSignInAgain(); };
  document.body.append(bioLockEl);
  if (!bioAutoTried && document.hasFocus()) { bioAutoTried = true; setTimeout(unlock, 300); }
}

// Offered once after the first sign-in on a computer with Windows Hello or Touch ID.
let bioOfferEl = null;
function bioOffer(st) {
  const b = st && st.bio;
  if (!b || !b.offer || st.locked || bioOfferEl || document.body.classList.contains("onboarding")) return;
  const what = b.label || "Windows Hello";
  bioOfferEl = h("div", "biooffer", `<div class="bioc"><div class="label acc">${BrandName.NAME} account</div><h2>Unlock with ${esc(what)} next time?</h2>
    <p class="sub small">${BrandName.NAME} seals your sign-in with ${esc(what)}, then opens and approves sensitive actions with one fingerprint, face or PIN tap. You can change this in Settings › Account › Security.</p>
    <div class="out small" role="alert"></div><div class="keyrow"><button class="btn accent yes">Turn on</button><button class="btn ghost no">Not now</button></div></div>`);
  const close = async () => { await API().BioOfferSeen(); if (bioOfferEl) { bioOfferEl.remove(); bioOfferEl = null; } };
  $(".no", bioOfferEl).onclick = close;
  $(".yes", bioOfferEl).onclick = async e => {
    const btn = e.currentTarget, out = $(".out", bioOfferEl); btn.disabled = true;
    out.className = "out small sub"; out.textContent = `Waiting for ${what}…`;
    const err = await API().BioEnable();
    btn.disabled = false;
    if (err && err !== "cancelled") { out.className = "out small bad"; out.textContent = err; return; }
    if (err === "cancelled") { out.textContent = ""; return; }
    toast(`${what} is on`, "ok"); await close();
  };
  document.body.append(bioOfferEl);
}

// A Google/GitHub sign-in that needs a second factor comes back here.
on("account_mfa", m => { MFA = m; if (signGateEl) { signGateKey = ""; signGate(ACCT); return; } if (document.body.classList.contains("onboarding") && window.Onboard) Onboard.redraw(); else show("signin"); }); // v0.19.14: setup signs in in place

on("account", async st => {
  ACCT = st || await loadAccount();
  topAvatar(); signGate(ACCT);
  bioLockScreen(ACCT); bioOffer(ACCT);
  if (document.body.classList.contains("onboarding") && window.Onboard) { if (window.CloudModels) await CloudModels.load(); Onboard.redraw(); return; } // setup's sign-in step
  if (view === "signin") { if (ACCT.signed_in) show("settings", "account"); else show("signin"); }
  if (viewShown("settings") && settingsSection === "account") show("settings", "account");
  if (viewShown("accounts") && connRedraw) connRedraw();
});

COMMANDS.splice(COMMANDS.findIndex(c => c.name === "accounts"), 0, { name: "account", desc: "Your Argus account: sign in, sign out", run: () => { loadAccount().then(a => show(a.signed_in ? "settings" : "signin", a.signed_in ? "account" : undefined)); } });

// Show the account's picture in the top bar once the app is up (the service is optional).
// The lock screen must be up before anything else is usable, so ask at once (the avatar call stays).
loadAccount().then(st => bioLockScreen(st)).catch(() => { ACCT = { signed_in: false, online: false, login: {} }; signGate(ACCT); }); // can't ask: stay locked, say why
setTimeout(() => { loadAccount().then(st => { bioLockScreen(st); bioOffer(st); }).catch(() => {}); }, 1500);
