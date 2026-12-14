// Interactive questions (Unreleased): the card an ask_user question shows on, for background agents (agents.js),
// specialists (specialists.js), bots (bots.js) and the main chat (app.js, pure_ask.go). One card holds one or more questions; each has radio options
// (pick one), an "Other" field to type your own answer (typing selects it), or only a text field when it offers no
// options. One Submit answers the whole card, and only once every question has an answer.
//
// The event (internal/agents/ask.go, Ask.Event) carries questions: [{id, prompt, options: [{label, description}],
// allow_free_text}] and an optional title; an older event with only question and choices is shown as one question.
// The answer sent back is {"answers":[{"id","choice"}|{"id","text"}]} as JSON, or for an event without questions the
// plain text, as before.
//
// A card the asker no longer waits on is locked (lock): read-only, with a status line instead of Submit. The main chat
// draws a saved ask_user call again from its arguments and its tool result (fromSaved), answered with the picks.
window.QuestionCard = (() => {
  let uid = 0;
  const OTHER = "\u0000other";

  function el(tag, cls, text) {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  // normalize gives the card's questions whatever shape the event came in.
  function normalize(q) {
    if (Array.isArray(q.questions) && q.questions.length) {
      return q.questions.map((x, i) => ({
        id: String(x.id || "q" + (i + 1)),
        prompt: String(x.prompt || x.question || ""),
        options: (x.options || []).map(o => typeof o === "string" ? { label: o } : { label: String(o.label || ""), description: o.description || "" }).filter(o => o.label),
        free: x.allow_free_text !== false,
      })).map(x => (x.options.length ? x : Object.assign(x, { free: true })));
    }
    return [{ id: "q1", prompt: String(q.question || ""), options: (q.choices || []).map(c => ({ label: String(c) })), free: true }];
  }

  // build returns the card. send(answer) gets the reply string; opts.cls is the card's class (its surface's look).
  function build(q, send, opts) {
    opts = opts || {};
    const structured = Array.isArray(q.questions) && q.questions.length > 0;
    const qs = normalize(q);
    const n = ++uid;
    const card = el("div", (opts.cls || "ag-q") + " qcard");
    card.setAttribute("role", "group");
    const head = el("div", "label acc", "Question" + (qs.length > 1 ? "s" : ""));
    head.id = "qc" + n + "-h";
    card.setAttribute("aria-labelledby", head.id);
    card.append(head);
    if (q.title) card.append(el("div", "qc-title qtext", q.title));

    const rows = qs.map((x, i) => {
      const fs = el("fieldset", "qc-q");
      const lg = el("legend", "qtext qc-prompt", x.prompt);
      fs.append(lg);
      const name = "qc" + n + "-" + i;
      const err = el("div", "qc-err");
      err.id = name + "-err";
      err.setAttribute("aria-live", "polite");
      const row = { x, fs, err, radios: [], other: null, text: null };
      if (x.options.length) {
        const grp = el("div", "qc-opts");
        grp.setAttribute("role", "radiogroup");
        grp.setAttribute("aria-label", x.prompt);
        x.options.forEach((o, j) => {
          const lab = el("label", "qc-opt");
          const r = el("input"); r.type = "radio"; r.name = name; r.value = o.label; r.id = name + "-" + j;
          const body = el("span", "qc-body");
          body.append(el("span", "qc-lab", o.label));
          if (o.description) body.append(el("span", "qc-desc", o.description));
          lab.append(r, body);
          grp.append(lab);
          row.radios.push(r);
        });
        if (x.free) {
          const lab = el("div", "qc-opt qc-other");
          const r = el("input"); r.type = "radio"; r.name = name; r.value = OTHER; r.id = name + "-other";
          r.setAttribute("aria-label", "Other: type your own answer");
          const t = el("input", "field qc-text"); t.type = "text"; t.placeholder = "Other: type your own answer";
          t.setAttribute("aria-label", "Your own answer to: " + x.prompt);
          t.addEventListener("input", () => { if (t.value.trim()) r.checked = true; mark(row); clear(row); });
          t.addEventListener("focus", () => { if (t.value.trim()) r.checked = true; mark(row); });
          lab.addEventListener("mousedown", e => { r.checked = true; mark(row); clear(row); if (e.target !== t) setTimeout(() => t.focus(), 0); });
          lab.append(r, t);
          grp.append(lab);
          row.radios.push(r);
          row.other = r; row.text = t;
        }
        grp.addEventListener("change", () => { mark(row); clear(row); });
        fs.append(grp);
      } else {
        const t = el("input", "field qc-text qc-only"); t.type = "text"; t.placeholder = "Type your answer…";
        t.setAttribute("aria-label", x.prompt);
        t.addEventListener("input", () => clear(row));
        fs.append(t);
        row.text = t;
      }
      fs.setAttribute("aria-describedby", err.id);
      fs.append(err);
      card.append(fs);
      return row;
    });

    const acts = el("div", "actions qc-acts");
    const btn = el("button", "btn accent sm qc-submit", "Submit"); btn.type = "button";
    acts.append(btn);
    card.append(acts);

    function mark(row) { row.radios.forEach(r => r.closest(".qc-opt").classList.toggle("on", r.checked)); }
    function clear(row) { row.err.textContent = ""; row.fs.classList.remove("bad"); row.fs.removeAttribute("aria-invalid"); }

    // answer is the row's answer, or "" when it has none yet.
    function answer(row) {
      if (!row.radios.length) { const v = row.text.value.trim(); return v ? { id: row.x.id, text: v } : null; }
      const r = row.radios.find(r => r.checked);
      if (!r) return null;
      if (r === row.other) { const v = row.text.value.trim(); return v ? { id: row.x.id, text: v } : null; }
      return { id: row.x.id, choice: r.value };
    }

    let sent = false;
    function submit() {
      if (sent) return;
      const answers = [];
      let first = null;
      rows.forEach(row => {
        const a = answer(row);
        if (a) { answers.push(a); clear(row); return; }
        const typing = row.other && row.other.checked;
        row.err.textContent = typing || !row.radios.length ? "Type your answer." : (row.other ? "Pick an option or type your own answer." : "Pick an option.");
        row.fs.classList.add("bad");
        row.fs.setAttribute("aria-invalid", "true");
        if (!first) first = row;
      });
      if (first) {
        const target = (first.other && first.other.checked) || !first.radios.length ? first.text : (first.radios.find(r => r.checked) || first.radios[0]);
        if (target) target.focus();
        return;
      }
      sent = true;
      btn.disabled = true;
      card.classList.add("sent");
      card._qcAnswers = answers;
      if (structured) send(JSON.stringify({ answers }));
      else send(answers[0].choice || answers[0].text);
    }
    btn.addEventListener("click", submit);
    // Enter in a text field, or Ctrl/Cmd+Enter anywhere on the card, submits it.
    card.addEventListener("keydown", e => {
      if (e.key !== "Enter" || e.isComposing) return;
      if (e.ctrlKey || e.metaKey || (e.target && e.target.classList && e.target.classList.contains("qc-text"))) { e.preventDefault(); submit(); }
    });
    card._qcSubmit = submit;
    card._qcRows = rows;
    card._qcStop = () => { sent = true; };
    return card;
  }

  // show puts answers ([{id, choice}|{id, text}], matched by id, else by position) on a card's controls.
  function show(card, answers) {
    const rows = card._qcRows || [];
    (answers || []).forEach((a, i) => {
      const row = rows.find(r => r.x.id === a.id) || (a.id == null || !rows.some(r => r.x.id === a.id) ? rows[a.index != null ? a.index : i] : null);
      if (!row || !a) return;
      const v = a.choice != null ? a.choice : a.text;
      if (v == null || v === "") return;
      const opt = a.choice != null ? row.radios.find(r => r !== row.other && r.value.toLowerCase() === String(a.choice).toLowerCase()) : null;
      if (opt) opt.checked = true;
      else if (row.other) { row.other.checked = true; row.text.value = v; }
      else if (row.text) row.text.value = v;
      row.radios.forEach(r => r.closest(".qc-opt").classList.toggle("on", r.checked));
    });
  }

  // lock turns a card read-only: its controls disabled, Submit replaced by a status line (Answered, Stopped…), so a
  // card the turn no longer waits on can't be answered and an answered one shows what was picked.
  function lock(card, status, answers) {
    if (!card) return card;
    if (answers) show(card, answers);
    if (card._qcStop) card._qcStop();
    card.classList.remove("sent");
    card.classList.add("locked");
    card.classList.toggle("answered", /^Answered/.test(status || ""));
    card.querySelectorAll("input, button").forEach(x => { x.disabled = true; });
    card.querySelectorAll(".qc-err").forEach(x => { x.textContent = ""; });
    const acts = card.querySelector(".qc-acts");
    if (acts) { acts.innerHTML = ""; acts.append(el("span", "label qc-status", status || "Answered")); }
    return card;
  }

  // ---------------- a saved chat (the main chat's ask_user, pure_ask.go) ----------------

  // fromArgs is the event a saved ask_user call stands for, from its arguments (as forgiving as Go's ParseAsk about
  // questions sent as a JSON string).
  function fromArgs(args) {
    let a = args;
    if (typeof a === "string") { try { a = JSON.parse(a || "{}"); } catch (e) { a = {}; } }
    a = a || {};
    let qs = a.questions;
    if (typeof qs === "string") { try { qs = JSON.parse(qs); } catch (e) { qs = null; } }
    const q = { question: a.question || "", choices: a.choices || [] };
    if (Array.isArray(qs) && qs.length) { q.questions = qs; q.title = a.question || ""; }
    return q;
  }

  // unquote reads a Go %q string; anything JSON can't read keeps its text without the quotes.
  function unquote(s) { try { return JSON.parse(s); } catch (e) { return String(s).replace(/^"|"$/g, ""); } }

  // parseResult reads the answers out of the tool result Ask.FormatAnswer wrote: "The user answered: …" for the old
  // shape, or one "- id ("prompt"): chose option "X" | typed their own answer "X" | no answer" line per question.
  // null when the result holds no answer (a stopped card, an error, the away-reply).
  function parseResult(q, result) {
    const r = String(result || "");
    const qs = normalize(q);
    const legacy = /^The user answered: ([\s\S]*)$/.exec(r);
    if (legacy) {
      const v = legacy[1].split("\n")[0];
      const hit = (qs[0] ? qs[0].options : []).find(o => o.label.toLowerCase() === v.trim().toLowerCase());
      return [hit ? { id: qs[0].id, index: 0, choice: hit.label } : { id: qs[0] ? qs[0].id : "q1", index: 0, text: v }];
    }
    if (!/^The user answered (the question|\d+ questions):/.test(r)) return null;
    const out = [];
    const Q = '"(?:[^"\\\\]|\\\\.)*"';
    const re = new RegExp("^- (\\S+) \\((" + Q + ")\\): (?:(chose option|typed their own answer) (" + Q + ")|no answer)$");
    r.split("\n").slice(1).forEach(line => {
      const m = re.exec(line);
      if (!m) return;
      const i = out.length;
      const prompt = unquote(m[2]);
      const at = qs.findIndex(x => x.prompt === prompt);
      const a = { id: (qs[at >= 0 ? at : i] || {}).id || m[1], index: at >= 0 ? at : i };
      if (m[3] === "chose option") a.choice = unquote(m[4]);
      else if (m[3]) a.text = unquote(m[4]);
      out.push(a);
    });
    return out;
  }

  // fromSaved is a saved ask_user call drawn again: the card with what was picked, read-only. null when there is no
  // card to show (the call was refused, or Full access answered it for the user).
  function fromSaved(args, result, opts) {
    const q = fromArgs(args);
    if (!normalize(q).some(x => x.prompt)) return null;
    const r = String(result || "");
    let status = "";
    const answers = parseResult(q, r);
    if (answers) status = "Answered";
    else if (/^Not answered: the user sent a message/.test(r)) status = "Answered in chat";
    else if (/^Not answered: the turn was stopped/.test(r)) status = "Stopped";
    else if (/^Not answered:/.test(r)) status = "Not answered";
    else return null;
    return lock(build(q, () => {}, opts), status, answers);
  }

  // focus puts the keyboard on the card's first control.
  function focus(card) {
    const f = card && card.querySelector("input");
    if (f) f.focus({ preventScroll: true });
  }

  return { build, normalize, focus, show, lock, fromArgs, parseResult, fromSaved };
})();
