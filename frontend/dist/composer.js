// Argus composer (v0.5): + menu attachments (images, files, folders), drag-and-drop and
// paste, the mic (local Whisper), and the two modes: Work (Plan / Build, Ctrl+Tab) and
// Approval (Ask / Auto with Shift+Tab; Full access by click only). Loaded before app.js; uses its helpers at call time.

let ATT = [];            // attachments from +, drop and paste: {kind, path, name, size, count, thumb, note}
let MODES = { work_mode: "build", approval: "ask", key_cycle: "" };
// 0.31.0: the approval switch has three positions. "autopilot" is the stored name of Full access.
const APPR = ["ask", "auto", "autopilot"];
const apprLabel = a => a === "autopilot" ? "Full access" : a === "auto" ? "Auto" : "Ask";
const nextAppr = a => APPR[(APPR.indexOf(a) + 1) % APPR.length];
// Shift+Tab: Ask -> Auto -> Ask, and Full access -> Ask. Never escalates to Full access.
const keyAppr = a => a === "ask" ? "auto" : "ask";
// Each approval wears its own icon on the mode chip (2026-12-19): a hand asks, a shield lets reads through, a bolt runs.
const APPR_ICON = { ask: "hand", auto: "shield-check", autopilot: "zap" };
// The optional cycling shortcut (Settings › Behaviour › Modes, off by default): Ask -> Auto -> Full access -> Ask. It
// is a deliberate opt-in, so unlike Shift+Tab it reaches Full access. "ctrl" is Cmd on a Mac.
const CYCLE_KEYS = { "ctrl+shift+a": ["Ctrl+Shift+A", "⌘⇧A"], "alt+a": ["Alt+A", "⌥A"] };
const cycleLabel = id => (CYCLE_KEYS[id] ? CYCLE_KEYS[id][/Mac/i.test(navigator.platform || "") ? 1 : 0] : "");
function isCycleKey(e, id) {
  if (!id || e.repeat) return false;
  const m = (e.code === "KeyA") || (e.key || "").toLowerCase() === "a";
  if (id === "ctrl+shift+a") return m && (e.ctrlKey || e.metaKey) && e.shiftKey && !e.altKey;
  if (id === "alt+a") return m && e.altKey && !e.ctrlKey && !e.metaKey && !e.shiftKey;
  return false;
}
let STT = null;          // last STTStatus
let rec = null;          // the recording in progress
// Unreleased: another surface borrows the mic: an agent's thread (bots.js) or the Browser (browser.js).
// {input, btn, bot, host, say, state}; null = the main composer. host is where the one-time setup card goes when the
// chat isn't on screen, say(text) shows the mic's short notes there, and state("rec" | "busy" | "idle") follows the
// recording. The transcript lands in input, followed by an "input" event.
let micTo = null;
function micClickFor(input, btn, bot, opts) {
  if (rec && !(micTo && micTo.bot === bot)) { micSay("The mic is recording for another chat."); if (opts && opts.say) opts.say("The mic is recording for another chat."); return; }
  if (!rec) micTo = Object.assign({ input, btn, bot }, opts || {});
  micClick();
}
// micSay: the mic's short notes go to the surface using it, else the chat's hint line.
function micSay(t) { if (micTo && typeof micTo.say === "function") micTo.say(t); else if (typeof toastLine === "function") toastLine(t); }
function micState(s) { if (micTo && typeof micTo.state === "function") { try { micTo.state(s); } catch (e) {} } }
// What bots.js reads of the composer: the shared modes and whose recording is running.
// A thread drawn again while it records hands the mic its new field and button.
micClickFor.rebind = (input, btn) => { if (rec && micTo) { micTo.input = input; micTo.btn = btn; } };
window.ComposerState = {
  modes: () => MODES, recBot: () => (rec && micTo ? micTo.bot : ""), micClickFor,
  // stop the borrowed recording: cancel throws it away, otherwise it is transcribed into the borrower's input
  stop: cancel => { if (rec) stopRec(!!cancel); },
  starting: () => recStarting,
};

const CIC = {
  image: '<rect x="2" y="2.5" width="12" height="11"/><path d="m2 11 3.5-3.5 3 3 2-2 3.5 3.5"/><rect x="9.5" y="4.5" width="2" height="2"/>',
  file: '<path d="M3.5 1.5h6l3 3v10h-9z"/><path d="M9.5 1.5v3h3"/>',
  folder: '<path d="M1.5 3.5h5l1.5 1.5h6.5v8h-13z"/>',
  mic: '<rect x="6" y="1.5" width="4" height="8"/><path d="M3.5 7.5a4.5 4.5 0 0 0 9 0M8 12v2.5M5.5 14.5h5"/>',
  slash: '<path d="m10.5 2.5-5 11"/>',
  at: '<circle cx="8" cy="8" r="2.5"/><path d="M10.5 8v1.25a1.75 1.75 0 0 0 3.5 0V8A6 6 0 1 0 11 13.2"/>',
  plan: '<path d="M3 3.5h10M3 8h10M3 12.5h6"/>',
  pilot: '<path d="m8 1.5 5 12.5-5-3-5 3z"/>',
  agent: '<rect x="2.5" y="4.5" width="11" height="8"/><path d="M8 2v2.5M5.5 8.5h.01M10.5 8.5h.01M1 8v2M15 8v2"/>',
  send: '<path d="m2 8 12-5.5L9.5 14 7.5 9z"/>',
  model: '<circle cx="3.5" cy="8" r="1.5"/><circle cx="12.5" cy="4" r="1.5"/><circle cx="12.5" cy="12" r="1.5"/><path d="M5 8h3l3-3.5M8 8l3 3.5"/>',
  views: '<rect x="2.5" y="2.5" width="4.5" height="4.5"/><rect x="9" y="2.5" width="4.5" height="4.5"/><rect x="2.5" y="9" width="4.5" height="4.5"/><rect x="9" y="9" width="4.5" height="4.5"/>',
};
if (window.Lucide) Lucide.fix(CIC);
const cmIcon = (n, cls = "i sm") => `<svg class="${cls}" viewBox="0 0 16 16">${CIC[n] || ""}</svg>`;
const fmtSize = n => !n ? "" : n >= 1048576 ? (n / 1048576).toFixed(1) + " MB" : n >= 1024 ? Math.round(n / 1024) + " KB" : n + " B";

// ---------- markup ----------
// v0.17.1 pill composer (mobile v0.24.1): a thin + on the left, the field, then the quiet extras
// (recording line, mode chip) and the mic, with the round Send / Stop at the end.
function composerLead() {
  return `<button id="plus" class="plusbtn" title="Attach images, files or a folder · commands" aria-label="Attach and tools">${icon("plus", "i sm")}</button>`;
}
function composerTail() {
  return `<span id="recline" class="recline" style="display:none"><span class="rdot"></span><span class="rtime label ink">0:00</span><button class="btn ghost xs rcancel" title="Discard">${icon("x", "i sm")}</button></span>
    <button type="button" id="mpill" class="mpill" title="Model for this chat" aria-haspopup="listbox" aria-expanded="false"><span class="mpt">Auto</span><svg class="i xs mpcar" viewBox="0 0 16 16" aria-hidden="true"><path d="m4.5 6.5 3.5 3.5 3.5-3.5" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg></button>
    <button type="button" id="modeChip" class="modechip label" title="Modes · Ctrl+Tab / Shift+Tab" aria-haspopup="true" aria-expanded="false"></button>
    <div id="modePop" class="modepop" style="display:none">
      <div id="modes" class="modes">
        <div class="mdrow"><span class="mlab">Work <span class="kbd">Ctrl Tab</span></span><div class="mseg" id="mWork"><button data-m="plan" title="Reads and plans. Changes nothing.">Plan</button><button data-m="build" title="Can edit files and run commands.">Build</button></div></div>
        <div class="mdrow"><span class="mlab">Approval <span class="kbd">Shift Tab</span></span><div class="mseg" id="mAppr"><button data-a="ask" title="Asks before every command.">Ask</button><button data-a="auto" title="Read-only commands run. Others ask.">Auto</button><button data-a="autopilot" title="Nothing asks. Dangerous commands stay blocked.">Full access</button></div></div>
      </div>
    </div>
    <button id="mic" class="plusbtn mic" title="Voice input · Ctrl+Shift+M (local Whisper)" aria-label="Talk">${cmIcon("mic")}</button>`;
}
function composerBar() { return composerLead() + composerTail(); }

// ---------- v0.17.1 rotating placeholder (mobile v0.24.1 ComposerHints) ----------
// Every ~3 s the placeholder fades and slides to the next suggestion. Built only from what is on
// this computer: connected accounts, recent projects and the open folder, plus generic fallbacks.
// No network or model calls. It stops while the field is focused or has text, while recording,
// in Plan / Autopilot (their own placeholder), and when the system asks for reduced motion.
const Hints = (() => {
  const MAX = 8, ROTATE_MS = 3000, DEFAULT = ("Ask " + BrandName.NAME + " to do something…");
  const CONN = { google: ["Check my Gmail…", "What's on my calendar today?"], github: ["Check my GitHub notifications…"],
    spotify: ["Play something on Spotify…"], notion: ["Search my Notion…"], slack: ["Catch up on Slack…"] };
  const FALLBACKS = ["Run the tests here and fix what fails", "How much disk space is left?", "Design a landing page for…",
    "Make me flashcards on…", "Summarise a PDF for me…", "Draw a lion wearing sunglasses"];
  const clean = (t, n = 48) => { t = String(t || "").replace(/\s+/g, " ").trim(); return t.length > n ? t.slice(0, n - 1).trimEnd() + "…" : t; };
  const base = p => String(p || "").replace(/[\\/]+$/, "").split(/[\\/]/).pop();

  // sources: { connectors: ["google", …] (connected ids), projects: ["HomeGlow", …] (newest first), folder: "/path" }
  function build(src = {}) {
    const out = [];
    const add = h => { const t = clean(h); if (t && !out.includes(t) && out.length < MAX) out.push(t); };
    [...new Set((src.connectors || []).map(x => String(x).toLowerCase()))].flatMap(id => (CONN[id] || []).slice(0, 1)).slice(0, 3).forEach(add);
    (src.projects || []).map(p => clean(p, 28)).filter(Boolean).slice(0, 2).forEach(p => add(`Pick up ${p}…`));
    const f = base(src.folder);
    // 0.26.3: a design's folder (…/Argus-Designs/<name>, ~/.argus/designs) has no tests to run.
    const designish = /[\\/](\.argus[\\/]designs|[^\\/]*-Designs)[\\/]/i.test(String(src.folder || ""));
    // 0.26.3 retest: a design's own chat never gets folder hints (it showed "Run the tests in sandbox…",
    // the home folder's name, for a design saved outside Argus-Designs), and neither does the home folder.
    const inDesign = typeof convId === "string" && convId.startsWith("design-");
    const isHome = typeof S !== "undefined" && S && S.info && S.info.home && String(src.folder || "").replace(/[\\/]+$/, "") === String(S.info.home).replace(/[\\/]+$/, "");
    if (f && f !== "~" && !/^[A-Za-z]:$/.test(f) && !designish && !inDesign && !isHome) { add(`What's in ${clean(f, 24)}? Give me a tour`); add(`Run the tests in ${clean(f, 24)}…`); }
    FALLBACKS.forEach(x => { if (out.length < 6) add(x); });
    return out.slice(0, MAX);
  }

  let list = [], idx = 0, timer = 0;
  const reduced = () => { try { return matchMedia("(prefers-reduced-motion: reduce)").matches; } catch (e) { return false; } };
  const defaultMode = () => MODES.work_mode !== "plan" && MODES.approval !== "autopilot";

  async function gather() {
    const src = { connectors: [], projects: [], folder: (typeof S !== "undefined" && S && S.prefs && S.prefs.folder) || "" };
    try { const c = await API().Connectors(); src.connectors = ((c && c.connectors) || []).filter(x => x.status === "connected" && x.enabled !== false).map(x => x.id); } catch (e) {}
    try { src.projects = ((await API().Projects()) || []).map(p => p.name); } catch (e) {}
    return src;
  }

  // v0.19: the chat pane can be off-page (the app opens on Home), so look inside the pane, not the document.
  const root = () => (typeof pane !== "undefined" && pane) || document;
  function show(text, animate) {
    const i = $("#input", root()), ph = $(".phint", root()), ib = i && i.closest(".inbox"); if (!i || !ph || !ib) return;
    const on = defaultMode();
    ib.classList.toggle("hinting", on);
    if (!on) return;
    i.placeholder = text;
    if (!animate || ph.textContent === text) { ph.textContent = text; ph.className = "phint"; return; }
    ph.className = "phint out";
    setTimeout(() => { ph.textContent = text; ph.className = "phint in"; requestAnimationFrame(() => requestAnimationFrame(() => { ph.className = "phint"; })); }, 300);
  }

  // 0.26.4: once a chat is under way, starters like "Draw a lion wearing sunglasses" read as noise
  // beside it, so the field holds one steady line instead of rotating.
  const FOLLOW = "Ask a follow-up…";
  const inConversation = () => !!document.querySelector("#log .msg.user");
  function tick() {
    const i = $("#input", root());
    if (i && inConversation() && defaultMode()) { if (i.placeholder !== FOLLOW) show(FOLLOW, false); return; }
    if (!i || list.length < 2 || reduced() || !defaultMode() || document.activeElement === i || i.value || (typeof rec !== "undefined" && rec)) return;
    idx = (idx + 1) % list.length; show(list[idx], true);
  }

  async function start() {
    list = build(await gather());
    idx = 0; show(reduced() || !list.length ? DEFAULT : list[0], false);
    if (!timer) timer = setInterval(tick, ROTATE_MS);
  }

  return { build, start, show, tick, get list() { return list; }, MAX, ROTATE_MS, DEFAULT };
})();
window.Hints = Hints;

function initComposer(p) {
  MODES = (S && S.modes) || MODES;
  $$("#mWork button", p).forEach(b => b.onclick = () => setWorkMode(b.dataset.m));
  $$("#mAppr button", p).forEach(b => b.onclick = () => setApproval(b.dataset.a));
  $("#mic", p).onclick = () => { if (!rec) micTo = null; micClick(); };
  // 0.33.0: the mode chip is always shown and opens a small panel with both switches above it.
  const chip = $("#modeChip", p), mpop = $("#modePop", p);
  // Looks give the composer box a glass blur and clip it, which traps a fixed panel inside the box (the owner, 2026-12-02:
  // "hitting the button doesn't open the options"). The panel lives on the chat pane instead, outside the box.
  p.append(mpop);
  const closeModes = () => { mpop.style.display = "none"; chip.classList.remove("open"); chip.setAttribute("aria-expanded", "false"); };
  chip.onclick = e => {
    e.stopPropagation();
    if (mpop.style.display !== "none") { closeModes(); return; }
    if (typeof menuOpen === "function" && menuOpen()) closeMenu();
    mpop.style.display = ""; chip.classList.add("open"); chip.setAttribute("aria-expanded", "true");
    const r = chip.getBoundingClientRect();
    mpop.style.bottom = (innerHeight - r.top + 8) + "px";
    mpop.style.right = Math.max(8, innerWidth - r.right) + "px";
  };
  mpop.addEventListener("click", e => e.stopPropagation());
  addEventListener("click", () => { if (mpop.style.display !== "none") closeModes(); });
  addEventListener("keydown", e => { if (e.key === "Escape" && mpop.style.display !== "none") closeModes(); });
  addEventListener("keydown", e => { if (e.key === "Escape" && rec && !(micTo && micTo.bot) && pane && $(".rov", pane)) { e.preventDefault(); stopRec(true); } }, true);
  $(".rcancel", p).onclick = () => stopRec(true);
  const input = $("#input", p);
  input.addEventListener("paste", onPaste);
  // Files dropped anywhere on the window attach to the message (Wails resolves real paths).
  if (window.runtime && typeof window.runtime.OnFileDrop === "function") {
    // 0.25.1: with a bot's thread open, a drop hands the files to that bot instead of the chat.
    try { window.runtime.OnFileDrop((x, y, paths) => { if (window.Bots && Bots.dropFiles && Bots.dropFiles(paths)) return; attachPaths(paths); }, false); } catch (e) {}
  }
  let depth = 0;
  const isFiles = e => e.dataTransfer && [...(e.dataTransfer.types || [])].includes("Files");
  addEventListener("dragenter", e => { if (isFiles(e)) { depth++; document.body.classList.add("dropping"); } });
  addEventListener("dragleave", e => { if (isFiles(e) && --depth <= 0) { depth = 0; document.body.classList.remove("dropping"); } });
  addEventListener("drop", () => { depth = 0; document.body.classList.remove("dropping"); });
  addEventListener("dragover", e => { if (isFiles(e)) e.preventDefault(); });
  drawModes(p);
  setTimeout(() => Hints.start(), 0);
}


// ---------- modes ----------
function drawModes(p = pane) {
  if (!p) return;
  $$("#mWork button", p).forEach(b => b.classList.toggle("on", b.dataset.m === MODES.work_mode));
  $$("#mAppr button", p).forEach(b => b.classList.toggle("on", b.dataset.a === MODES.approval));
  $("#mAppr", p).classList.toggle("pilot", MODES.approval === "autopilot");
  const ib = $(".inbox", p);
  if (ib) { ib.classList.toggle("plan", MODES.work_mode === "plan"); ib.classList.toggle("pilot", MODES.approval === "autopilot"); }
  const i = $("#input", p);
  if (i) i.placeholder = MODES.work_mode === "plan" ? ("Plan mode: " + BrandName.NAME + " reads and scouts, then proposes a plan. It changes nothing.") : (MODES.approval === "autopilot" ? ("Full access: commands run without asking.") : (Hints.list[0] && $(".phint", p) && $(".phint", p).textContent) || ("Ask " + BrandName.NAME + " to do something…"));
  if (typeof Hints !== "undefined") { const ib2 = $(".inbox", p); if (ib2) ib2.classList.toggle("hinting", MODES.work_mode !== "plan" && MODES.approval !== "autopilot" && !!($(".phint", p) || {}).textContent); }
  if (S) S.modes = MODES;
  const chip = $("#modeChip", p);
  if (chip) {
    const ai = window.Lucide && Lucide.svg ? Lucide.svg(APPR_ICON[MODES.approval] || "hand", "i xs mappr") : "";
    chip.innerHTML = `${ai}${MODES.work_mode === "plan" ? "Plan" : "Build"} · ${apprLabel(MODES.approval)}<svg class="i xs mcaret" viewBox="0 0 16 16"><path d="m4 10 4-4 4 4"/></svg>`;
    chip.dataset.appr = MODES.approval;
    chip.classList.toggle("pilot", MODES.approval === "autopilot");
    chip.title = "Modes · Ctrl+Tab / Shift+Tab" + (MODES.key_cycle ? " · " + cycleLabel(MODES.key_cycle) + " cycles Approval" : "");
  }
  hintText(p);
}
function applyModes(m) { if (m && m.work_mode) { MODES = { work_mode: m.work_mode, approval: m.approval, key_cycle: m.key_cycle || "" }; drawModes(); } }
// The chips show the new mode at once, but a backend refusal puts the old one back and says so: the approval chip must
// never claim Ask while the agent still runs on Auto or Full access.
function modeFailed(prev, what, e) {
  MODES = prev; drawModes();
  const msg = "Couldn't change " + what + ": " + ((e && e.message) || e || "unknown error");
  if (typeof toastLine === "function") toastLine(msg); else console.error(msg);
}
async function setWorkMode(m) {
  const prev = { ...MODES };
  MODES.work_mode = m === "plan" ? "plan" : "build"; drawModes();
  try { applyModes(await API().SetWorkMode(MODES.work_mode)); } catch (e) { modeFailed(prev, "the work mode", e); return; }
  flashMode(MODES.work_mode);
}
async function setApproval(m) {
  const prev = { ...MODES };
  MODES.approval = APPR.includes(m) ? m : "ask"; drawModes();
  try { applyModes(await API().SetApprovalMode(MODES.approval)); } catch (e) { modeFailed(prev, "the approval mode", e); return; }
  flashMode(MODES.approval);
}
function flashMode(m) {
  const el = $(`#modes [data-m="${m}"], #modes [data-a="${m}"]`, pane); if (!el) return;
  el.classList.remove("flash"); void el.offsetWidth; el.classList.add("flash");
}

// Ctrl+Tab cycles Plan/Build, Shift+Tab toggles Ask / Auto (Alt+Tab belongs to the OS).
function modeKeys(e) {
  if (view !== "work" && view !== "design") return false;
  if ((e.ctrlKey || e.metaKey) && e.shiftKey && !e.altKey && (e.key || "").toLowerCase() === "m") { e.preventDefault(); if (!rec) micTo = null; micClick(); return true; }
  if (isCycleKey(e, MODES.key_cycle)) {
    e.preventDefault();
    const n = nextAppr(MODES.approval);
    setApproval(n);
    toastLine("Approval: " + apprLabel(n) + (n === "autopilot" ? ". Nothing asks; dangerous commands stay blocked." : n === "auto" ? ". Read-only commands run, others ask." : ". Asks before every command."));
    return true;
  }
  if (e.key !== "Tab" || e.altKey || e.metaKey) return false;
  if (e.ctrlKey && !e.shiftKey) { e.preventDefault(); setWorkMode(MODES.work_mode === "plan" ? "build" : "plan"); return true; }
  if (e.shiftKey && !e.ctrlKey) {
    // 0.33.0: Shift+Tab changes Approval wherever focus is in the chat (a button, the + menu, the log). Before, it
    // only worked with focus in the composer, so after a click it moved focus instead (the + button lit up). It
    // still moves focus in another text field or a dialog, where typing people expect that.
    const a = document.activeElement;
    const typing = a && a !== document.body && !a.closest("#composer") && (a.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(a.tagName));
    if (typing || (a && a.closest && a.closest("dialog, .modal, .overlay, .pop"))) return false;
    // Full access is never reached from the keyboard: Shift+Tab toggles Ask and Auto, and from Full access it steps
    // back down to Ask. Full access takes a deliberate click on its chip.
    e.preventDefault(); setApproval(keyAppr(MODES.approval)); return true;
  }
  return false;
}
addEventListener("keydown", e => { if (!e.defaultPrevented) modeKeys(e); }, true);

function hintText(p = pane) {
  const el = p && $("#hint", p); if (!el) return;
  if (busy) { el.textContent = (MODES.approval === "autopilot" ? "Working with full access…" : "Working…") + " send a message to interrupt · Stop ends this answer"; return; }
  el.closest(".hintline") && el.closest(".hintline").classList.remove("flash");
  el.innerHTML = `/ commands · @ files · + attach · Shift+Enter editor<span class="hk"><span class="kbd">Ctrl Tab</span> ${MODES.work_mode === "plan" ? "Plan" : "Build"} · <span class="kbd">Shift Tab</span> ${apprLabel(MODES.approval)}</span>`;
}

// ---------- attachments ----------
function addAttach(list) {
  let skipped = 0;
  (list || []).forEach(a => {
    if (!a || !a.path) { if (a && a.note) toastLine(a.note); return; }
    if (ATT.some(x => x.path === a.path)) return;
    if (ATT.length >= 12) { skipped++; return; }
    ATT.push(a);
  });
  if (skipped) toastLine(`Up to 12 attachments per message.`);
  drawAttach();
  const i = $("#input"); if (i) i.focus();
}
async function attachPaths(paths) { if (paths && paths.length) addAttach(await API().AttachPaths(paths)); }
async function pick(kind) { addAttach(window.FileManager ? await FileManager.pickAttach(kind) : await API().AttachPick(kind)); }

async function onPaste(e) {
  const items = [...((e.clipboardData && e.clipboardData.items) || [])].filter(it => it.kind === "file" && /^image\//.test(it.type));
  if (!items.length) return;
  e.preventDefault();
  for (const it of items) {
    const f = it.getAsFile(); if (!f) continue;
    if (f.size > 12 * 1048576) { toastLine("That image is over 12 MB."); continue; }
    const url = await new Promise(r => { const fr = new FileReader(); fr.onload = () => r(fr.result); fr.onerror = () => r(""); fr.readAsDataURL(f); });
    if (url) addAttach([await API().AttachPasted(f.name || "image.png", url)]);
  }
}

function attachChip(a, onRemove) {
  const meta = a.kind === "folder" ? `${a.count || 0} item${a.count === 1 ? "" : "s"}` : fmtSize(a.size);
  const vis = a.thumb ? `<img src="${a.thumb}" alt="">`
    : `<span class="ak">${window.FileIcons ? FileIcons.svg(a.name || a.path, a.kind === "folder") : cmIcon(a.kind === "image" ? "image" : a.kind === "folder" ? "folder" : "file")}</span>`;
  const c = h("span", "achip k-" + a.kind, `${vis}<span class="an" title="${esc(a.path)}">${esc(a.name || base(a.path))}</span>${meta ? `<span class="am">${esc(meta)}</span>` : ""}`);
  if (onRemove) { const x = h("button", "ax", icon("x", "i sm")); x.title = "Remove"; x.onclick = onRemove; c.append(x); }
  if (window.CSVKit && (!window.ArgusStore || ArgusStore.installed("csv"))) CSVKit.decorate(c, a); // W2: a CSV chip gets a "Table" button (local clean + chart + report)
  if (a.kind === "image" && (a.path || a.thumb)) {
    // Dec 2026: a picture chip opens full size in the viewer (it used to do nothing). The file on disk when it is
    // still there; else the preview the chip carries. The remove button keeps its own click.
    c.classList.add("openable"); c.tabIndex = 0; c.setAttribute("role", "button");
    c.setAttribute("aria-label", "Open " + (a.name || base(a.path || "") || "picture"));
    const go = async e => {
      if (e.target.closest && e.target.closest(".ax, button")) return;
      e.preventDefault(); e.stopPropagation();
      openAttachedImage(a);
    };
    c.addEventListener("click", go);
    c.addEventListener("keydown", e => { if (e.key === "Enter" || e.key === " ") go(e); });
  }
  return c;
}

async function openAttachedImage(a) {
  const V = window.ArgusViewer; if (!V) return;
  if (a.path && typeof API().ViewerOpen === "function") {
    const f = await V.open(a.path);
    if (!(f && f.kind === "error") || !a.thumb) return;  // gone from disk: fall back to the preview we still hold
  }
  if (a.thumb) V.openImage(a.thumb, a.name || base(a.path || ""));
}

function drawAttach() {
  const a = $("#attach", pane); if (!a) return;
  a.innerHTML = "";
  attachments.forEach((f, i) => {
    const ic = window.FileIcons ? FileIcons.svg(f, false) : "@";
    const c = h("span", "fchip", `${ic}<span class="fn" title="${esc(f)}">${esc(f)}</span><button type="button" class="fx" title="Remove" aria-label="Remove">×</button>`);
    $("button", c).onclick = () => { attachments.splice(i, 1); drawAttach(); };
    a.append(c);
  });
  ATT.forEach((x, i) => a.append(attachChip(x, () => { ATT.splice(i, 1); drawAttach(); })));
  if (typeof sendLabel === "function") sendLabel();
  const warn = $("#visionwarn", pane);
  const imgs = ATT.some(x => x.kind === "image");
  if (warn) {
    warn.style.display = imgs && S && !S.vision_model ? "" : "none";
    warn.innerHTML = `${cmIcon("image")}<span>None of your models can see images, so ${BrandName.NAME} sends them as file paths. Add a model that can see pictures, or use ${BrandName.NAME} Cloud.</span><a class="go">Add a model</a>`;
    const g = $(".go", warn); if (g) g.onclick = () => addModels();
  }
}

// Backspace on an empty input removes the last chip.
function popAttach() {
  if (ATT.length) { ATT.pop(); drawAttach(); return true; }
  if (attachments.length) { attachments.pop(); drawAttach(); return true; }
  return false;
}

function takeAttach() { const a = ATT.slice(); ATT = []; return a; }

// The + menu: attachments first, then the command menu.
function plusItems() {
  return [
    { name: "Image…", icon: "image", desc: "png, jpg, gif, webp · or paste one", run: () => pick("image") },
    { name: "File…", icon: "file", desc: "any file; text goes in the message", run: () => pick("file") },
    { name: "Folder…", icon: "folder", desc: "Argus gets its file tree", run: () => pick("folder") },
    ...(!window.ArgusStore || ArgusStore.installed("csv") ? [{ name: "CSV report…", icon: "file", desc: "clean a CSV · table, chart, MD/PDF · on this computer", run: () => (window.ArgusStore ? ArgusStore.use("csv") : Promise.resolve()).then(() => window.CSVKit && CSVKit.pick()) }] : []), // a Store app, loaded on first use
    { name: "Run in background", icon: "agent", desc: "send this message to a background agent · Alt+Enter", run: () => submitBackground() },
    { name: "Voice", icon: "mic", desc: "speak instead of typing · Ctrl+Shift+M", run: () => micClick() },
    { name: "@ File", icon: "at", desc: "or type @ in the box", run: () => { const i = $("#input"); i.value += (i.value && !i.value.endsWith(" ") ? " @" : "@"); i.focus(); i.dispatchEvent(new Event("input")); } },
    { name: MODES.work_mode === "plan" ? "Build mode" : "Plan mode", icon: "plan", desc: (MODES.work_mode === "plan" ? "switch back to every tool (now Plan)" : "read and scout only, then a plan") + " · Ctrl+Tab", run: () => setWorkMode(MODES.work_mode === "plan" ? "build" : "plan") },
    { name: apprLabel(nextAppr(MODES.approval)), icon: "pilot", desc: "approval is " + apprLabel(MODES.approval) + " now · Shift+Tab", run: () => setApproval(nextAppr(MODES.approval)) },
    { name: "Model", icon: "model", desc: (($("#routeText") || {}).textContent || "") + (window.CloudModels && CloudModels.on() ? "" : " · Custom"), run: () => { const r = $("#route"); modelPopover($("#plus") || r); } },
    { name: "Commands", icon: "slash", desc: "type / in the box", sub: async () => COMMANDS.map(c => ({ ...c, slash: true })) },
  ];
}

// User bubble attachments (sent and saved chats).
function attachRow(list) {
  if (!list || !list.length) return null;
  const r = h("div", "chips achips");
  list.forEach(a => r.append(attachChip(a)));
  return r;
}

let toastT = 0;
function toastLine(t) {
  const el = pane && $("#hint", pane); if (!el) return;
  el.textContent = t; clearTimeout(toastT); toastT = setTimeout(hintText, 4000);
  if (el.closest(".hintline")) el.closest(".hintline").classList.add("flash");
}

// ---------- voice ----------
async function micClick() {
  if (rec) { stopRec(false); return; }
  try { STT = await API().STTStatus(); } catch (e) { STT = null; }
  if (!STT || typeof STT !== "object") { voiceCard({ error: "Voice input isn't available in this build." }); return; }
  if (!STT.ready) { voiceCard(STT); return; }
  startRec();
}

// The one-time setup card: what it downloads, with consent and progress.
function voiceCard(st) {
  closeVoice();
  const box = h("div", "vcard");
  box.id = "vcard";
  if (st.error) {
    box.innerHTML = `<div class="vh"><span class="label acc">Voice input</span></div><div class="vt">${esc(st.error)}</div><div class="actions"><button class="btn line sm no">OK</button></div>`;
  } else if (st.engine_how === "manual" && !st.engine) {
    box.innerHTML = `<div class="vh"><span class="label acc">Voice input</span></div><div class="vt">${esc(st.note || "Voice input needs whisper.cpp.")}</div><div class="actions"><button class="btn line sm no">OK</button></div>`;
  } else {
    const m = (st.models || []).find(x => x.name === st.model) || { name: st.model, mb: st.model_mb };
    const parts = [];
    if (!st.engine && st.engine_how === "download") parts.push(`whisper.cpp (about ${st.engine_mb || 10} MB)`);
    if (!st.engine && st.engine_how === "brew") parts.push("whisper.cpp with Homebrew");
    if (!st.have_model) parts.push(`the Whisper <b>${esc(m.name)}</b> model (${m.mb} MB)`);
    box.innerHTML = `<div class="vh"><span class="label acc">Set up voice input</span><span class="label weak">Free · runs on this PC</span></div>
      <div class="vt">${BrandName.NAME} turns speech into text with Whisper, on your own computer. Nothing you say leaves it. It needs a one-time download of ${parts.join(" and ")}.</div>
      <div class="vmodels seg">${(st.models || []).map(x => `<button data-m="${x.name}" class="${x.name === st.model ? "on" : ""}" title="${esc(x.note)}">${esc(x.name)} · ${x.mb} MB</button>`).join("")}</div>
      <div class="vprog" style="display:none"><div class="bar bprog ind"><i></i></div><div class="label weak vpt"></div></div>
      <div class="actions"><button class="btn accent sm yes">Download and set up</button><button class="btn line sm no">Not now</button></div>`;
    $$(".vmodels button", box).forEach(b => b.onclick = async () => { const n = await API().SetSTT(b.dataset.m, ""); STT = n; voiceCard(n); });
    $(".yes", box).onclick = async () => {
      $$("button", box).forEach(b => b.disabled = true);
      $(".vprog", box).style.display = ""; $(".vpt", box).textContent = "Starting…";
      const r = await API().STTSetup();
      if (r === "busy") $(".vpt", box).textContent = "Already downloading…";
    };
  }
  const no = $(".no", box); if (no) no.onclick = () => closeVoice();
  const own = micTo && micTo.host && micTo.host.isConnected ? micTo.host : null;
  const host = own || $(".inbox", pane) || $(".cwrap", pane);
  if (host) { host.prepend(box); host.classList.add("has-vcard"); }
  if (own) micState("card");
}
function closeVoice() { const v = $("#vcard"); if (v) { const host = v.parentElement; v.remove(); if (host) host.classList.remove("has-vcard"); if (micTo && host === micTo.host && !rec) micState("idle"); } }

on("stt_progress", p => {
  const box = $("#vcard"); if (!box) return;
  const pr = $(".vprog", box); if (pr) pr.style.display = "";
  BrandProgress.set($(".bar", box), p.pct);
  const t = $(".vpt", box); if (t) t.textContent = p.text || "";
});
on("stt_ready", st => { STT = st; closeVoice(); micSay("Voice input is ready. Speak now."); startRec(); });
on("stt_error", msg => {
  const box = $("#vcard"); if (!box) { micSay(msg); return; }
  $(".vpt", box).textContent = msg; $(".bar", box).classList.add("bad");
  $$("button", box).forEach(b => b.disabled = false);
  $(".yes", box).textContent = "Try again";
});
on("rec_limit", () => { if (rec) stopRec(false); });

// webMicStart opens the window's microphone and starts collecting mono float chunks.
// Returns {rec} on success, {denied} when the user or OS refused, {} when there is no
// usable WebView microphone. The AudioContext is resumed explicitly: WebKit (and Chromium's
// autoplay policy) start it "suspended" when it is created outside a click (after an await,
// or from the stt_ready event), and a suspended context never calls onaudioprocess, so the
// recording came back empty ("Nothing was recorded"). Anything opened is released on failure
// so the mic indicator never stays on.
async function webMicStart() {
  const md = navigator.mediaDevices;
  if (!md || !md.getUserMedia) return {};
  let stream = null, ctx = null;
  try {
    stream = await md.getUserMedia({ audio: { channelCount: 1, echoCancellation: true, noiseSuppression: true } });
    const AC = window.AudioContext || window.webkitAudioContext;
    if (!AC) throw new Error("no AudioContext");
    ctx = new AC();
    if (ctx.state === "suspended" && ctx.resume) { try { await ctx.resume(); } catch (e) {} }
    if (ctx.state && ctx.state !== "running") throw new Error("audio context " + ctx.state);
    const src = ctx.createMediaStreamSource(stream);
    const node = ctx.createScriptProcessor(4096, 1, 1);
    const chunks = [];
    node.onaudioprocess = ev => chunks.push(new Float32Array(ev.inputBuffer.getChannelData(0)));
    src.connect(node); node.connect(ctx.destination);
    return { rec: { kind: "web", stream, ctx, node, src, chunks, rate: ctx.sampleRate, t0: Date.now() } };
  } catch (e) {
    try { if (stream) stream.getTracks().forEach(x => x.stop()); } catch (_) {}
    try { if (ctx) ctx.close(); } catch (_) {}
    return { denied: !!(e && (e.name === "NotAllowedError" || e.name === "SecurityError")) };
  }
}

// webMicStop releases a webMicStart recording.
function webMicStop(r) {
  try { r.node.disconnect(); r.src.disconnect(); } catch (e) {}
  try { r.stream.getTracks().forEach(x => x.stop()); } catch (e) {}
  try { r.ctx.close(); } catch (e) {}
}

let recStarting = false; // a second click while the mic is still opening must not start a second recording
async function startRec() {
  if (rec || recStarting) return;
  recStarting = true;
  try { await startRecInner(); } finally { recStarting = false; }
}
async function startRecInner() {
  // 1) The window's own microphone (WebView2 on Windows, WKWebView on macOS).
  const w = await webMicStart();
  if (w.rec) { rec = w.rec; recUI(true); return; }
  if (w.denied && !(STT && STT.native)) { voiceCard({ error: (BrandName.NAME + " isn't allowed to use the microphone. Allow it in your system's privacy settings, then try again.") }); return; }
  // 2) A recorder program (WebKitGTK on Linux has no WebView microphone).
  if (STT && STT.native) {
    const err = await API().RecStart();
    if (!err) { rec = { kind: "native", t0: Date.now() }; recUI(true); return; }
    voiceCard({ error: err }); return;
  }
  voiceCard({ error: ("No microphone is available to " + BrandName.NAME + " here. Check that one is connected and allowed. On Linux, installing pipewire (pw-record), pulseaudio-utils or alsa-utils also works.") });
}

async function stopRec(cancel) {
  const r = rec; if (!r) return;
  rec = null; recUI(false);
  let t = null;
  if (r.kind === "web") {
    webMicStop(r);
    if (cancel) return;
    const secs = (Date.now() - r.t0) / 1000;
    if (secs < 0.4) { micSay("Hold on a little longer: click the mic, speak, then click again."); micState("idle"); return; }
    if (!r.chunks.length) { micSay("Nothing was recorded. Check that a microphone is connected and allowed."); micState("idle"); return; }
    micBusy(true);
    try { t = await API().Transcribe(wavB64(r.chunks, r.rate)); } catch (e) { t = { error: String(e) }; }
  } else {
    micBusy(!cancel);
    try { t = await API().RecStop(!!cancel); } catch (e) { t = { error: String(e) }; }
    if (cancel) { micBusy(false); return; }
  }
  micBusy(false);
  if (!t) return;
  if (t.error) { micSay(t.error); return; }
  if (!t.text) { micSay("Didn't catch any words. Try again a little closer to the mic."); return; }
  insertText(t.text);
}

function insertText(s) {
  const to = micTo && micTo.input && micTo.input.isConnected ? micTo.input : null;
  micTo = null;
  const i = to || $("#input"); if (!i) return;
  const a = i.selectionStart ?? i.value.length, b = i.selectionEnd ?? i.value.length;
  const pre = i.value.slice(0, a), post = i.value.slice(b);
  const sep = pre && !/\s$/.test(pre) ? " " : "";
  i.value = pre + sep + s + post;
  const at = (pre + sep + s).length; i.focus(); i.setSelectionRange(at, at);
  if (to) i.dispatchEvent(new Event("input")); else grow();
}

let recTimer = 0;
function recUI(onOff) {
  const bot = micTo && micTo.btn;
  const m = bot ? (micTo.btn.isConnected ? micTo.btn : null) : $("#mic", pane), line = bot ? null : $("#recline", pane);
  clearInterval(recTimer);
  micState(onOff ? "rec" : "idle");
  if (m) {
    m.classList.toggle("rec", onOff);
    m.title = onOff ? "Stop and transcribe" : (bot ? "Voice input (local Whisper)" : "Voice input · Ctrl+Shift+M (local Whisper)");
  }
  // 2026-12-14 ("looks basic"): the main chat's recording no longer squeezes a pill beside a half-hidden
  // placeholder. The field itself becomes the recording: a pulsing dot, the time, a live waveform and Discard.
  if (line) line.style.display = "none";
  const ov = bot ? null : recOverlay(onOff);
  if (onOff) {
    const t0 = Date.now(), tl = ov && $(".rov-time", ov);
    const tick = () => {
      const s = Math.floor((Date.now() - t0) / 1000), t = `${Math.floor(s / 60)}:${pad(s % 60)}`;
      if (tl) tl.textContent = t;
      if (micTo && micTo.btn && micTo.btn.isConnected) micTo.btn.title = `Recording ${t} · click to stop and transcribe`;
      if (s >= 180 && rec) stopRec(false);
    };
    tick(); recTimer = setInterval(tick, 1000);
  }
}
// recOverlay shows or removes the in-field recording strip of the main chat's composer and drives its waveform: the
// microphone's real level when the recording is the web kind (an AnalyserNode on its source), a calm idle wave when
// the native recorder has no level to read. Escape or Discard throws the recording away.
let recRaf = 0;
function recOverlay(onOff) {
  const field = pane && $(".ifield", pane), ib = pane && $(".inbox", pane);
  cancelAnimationFrame(recRaf); recRaf = 0;
  let ov = field && $(".rov", field);
  if (ib) ib.classList.toggle("recording", !!onOff);
  if (!onOff) {
    if (ov) { ov.classList.add("out"); setTimeout(() => ov.remove(), 160); }
    if (rec === null && recOverlay.an) { try { recOverlay.an.disconnect(); } catch (e) {} recOverlay.an = null; }
    return null;
  }
  if (!field) return null;
  if (!ov) {
    ov = document.createElement("div"); ov.className = "rov"; ov.setAttribute("role", "status"); ov.setAttribute("aria-live", "polite");
    ov.innerHTML = `<span class="rov-dot" aria-hidden="true"></span><span class="rov-lab">Listening</span><span class="rov-time">0:00</span><canvas class="rov-wave" aria-hidden="true"></canvas><button type="button" class="rov-x" title="Discard (Esc)" aria-label="Discard the recording">${icon("x", "i sm")}<span>Discard</span></button>`;
    field.append(ov);
    $(".rov-x", ov).onclick = () => stopRec(true);
  }
  let an = null, buf = null;
  if (rec && rec.kind === "web" && rec.ctx && rec.src) {
    try { an = rec.ctx.createAnalyser(); an.fftSize = 512; rec.src.connect(an); buf = new Uint8Array(an.fftSize); recOverlay.an = an; } catch (e) { an = null; }
  }
  const cv = $(".rov-wave", ov), g = cv.getContext && cv.getContext("2d");
  const bars = [], reduced = matchMedia && matchMedia("(prefers-reduced-motion: reduce)").matches;
  let last = 0;
  const draw = now => {
    if (!ov.isConnected || !rec) return;
    recRaf = requestAnimationFrame(draw);
    if (now - last < 50) return; last = now; // ~20 bars a second, scrolling left like a voice memo
    let lvl;
    if (an) { an.getByteTimeDomainData(buf); let sum = 0; for (let i = 0; i < buf.length; i++) { const v = (buf[i] - 128) / 128; sum += v * v; } lvl = Math.min(1, Math.sqrt(sum / buf.length) * 4.5); }
    else lvl = reduced ? .25 : .18 + .14 * Math.abs(Math.sin(now / 380)) + Math.random() * .08;
    const dpr = devicePixelRatio || 1, w = cv.clientWidth, h = cv.clientHeight;
    if (!g || !w || !h) return;
    if (cv.width !== Math.round(w * dpr)) { cv.width = Math.round(w * dpr); cv.height = Math.round(h * dpr); }
    const step = 4, n = Math.floor(w / step);
    bars.push(lvl); while (bars.length > n) bars.shift();
    g.setTransform(dpr, 0, 0, dpr, 0, 0); g.clearRect(0, 0, w, h);
    const ink = getComputedStyle(cv).color;
    for (let i = 0; i < bars.length; i++) {
      const bh = Math.max(2, bars[i] * (h - 2)), x = w - (bars.length - i) * step, a = .35 + .65 * (i / Math.max(1, bars.length - 1));
      g.globalAlpha = a; g.fillStyle = ink;
      const y = (h - bh) / 2; g.beginPath(); if (g.roundRect) g.roundRect(x, y, 2, bh, 1); else g.rect(x, y, 2, bh); g.fill();
    }
  };
  recRaf = requestAnimationFrame(draw);
  return ov;
}
function micBusy(b) {
  const m = micTo && micTo.btn ? (micTo.btn.isConnected ? micTo.btn : null) : $("#mic", pane);
  if (m) { m.classList.toggle("busy", b); m.disabled = b; }
  micState(b ? "busy" : "idle");
  if (micTo && micTo.say) return;
  if (b) toastLine("Transcribing on this PC…"); else hintText();
}

// Mono float chunks at `rate` → 16 kHz 16-bit WAV, base64.
function wavB64(chunks, rate) {
  let n = 0; chunks.forEach(c => n += c.length);
  const all = new Float32Array(n); let o = 0; chunks.forEach(c => { all.set(c, o); o += c.length; });
  const ratio = rate / 16000, len = Math.floor(all.length / ratio);
  const buf = new ArrayBuffer(44 + len * 2), v = new DataView(buf);
  const str = (p, s) => { for (let i = 0; i < s.length; i++) v.setUint8(p + i, s.charCodeAt(i)); };
  str(0, "RIFF"); v.setUint32(4, 36 + len * 2, true); str(8, "WAVE"); str(12, "fmt "); v.setUint32(16, 16, true);
  v.setUint16(20, 1, true); v.setUint16(22, 1, true); v.setUint32(24, 16000, true); v.setUint32(28, 32000, true);
  v.setUint16(32, 2, true); v.setUint16(34, 16, true); str(36, "data"); v.setUint32(40, len * 2, true);
  for (let i = 0; i < len; i++) {
    const a = Math.floor(i * ratio), b = Math.min(all.length, Math.floor((i + 1) * ratio));
    // Downsampling averages the source samples in this slot; when the source is slower than
    // 16 kHz (ratio < 1, e.g. a Bluetooth headset at 8 kHz) the slot can be empty, so take the
    // nearest sample instead of writing silence.
    let s = 0; for (let j = a; j < b; j++) s += all[j];
    const x = Math.max(-1, Math.min(1, b > a ? s / (b - a) : (all[Math.min(a, all.length - 1)] || 0)));
    v.setInt16(44 + i * 2, x < 0 ? x * 0x8000 : x * 0x7fff, true);
  }
  const bytes = new Uint8Array(buf); let bin = "";
  for (let i = 0; i < bytes.length; i += 0x8000) bin += String.fromCharCode.apply(null, bytes.subarray(i, i + 0x8000));
  return btoa(bin);
}

// ---------- events from Go ----------
on("modes", m => applyModes(m));
on("autoreply", () => {
  // Autopilot answered the agent's question: close this answer, note it, and keep streaming.
  if (typeof current === "undefined" || !current) return;
  thinking(false);
  renderAnswer(current, true);
  const col = $("#log .col", pane);
  col.append(apNote());
  current = argusMsg(); col.append(current.el);
  thinking(true, "Deciding and continuing");
  scrollDown();
});
function apNote() { return h("div", "apnote", `<span class="label acc">Autopilot</span><span>You're away, so ${BrandName.NAME} decides by best practice and keeps going.</span>`); }
on("ap_blocked", b => {
  if (!current) return;
  current.el.append(h("div", "apnote bad", `<span class="label ink">Blocked</span><span>${esc(b.title)} <span class="mono">${esc((b.detail || "").slice(0, 120))}</span>: ${esc(b.why)}.</span>`));
});
