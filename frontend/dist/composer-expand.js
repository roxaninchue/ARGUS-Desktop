// The composer's floating editor (2026-12-14: "add an expand button that brings up a floating text editor to see
// and structure the message"). The expand button in the field (app.js, shown once the message is more than a line) or
// Ctrl/Cmd+Shift+E, or Shift+Enter in the field (with a new line at the caret), opens the message in a large editor over the app. It is the same text, not a copy: every change
// goes straight back into #input (and its input event, so the field's height, the send button and hints follow).
// The toolbar structures the selected lines: bullets, numbers, quote, a code block, inline code, and Tidy (trailing
// spaces off, runs of blank lines folded to one). Ctrl/Cmd+Enter sends, Esc or Done goes back to the field.
const ComposerExpand = (() => {
  const ic = (n, c = "i sm") => (window.Lucide && Lucide.svg ? Lucide.svg(n, c) : "");
  let scrim = null, ta = null, src = null;

  const field = () => document.getElementById("input");
  const push = () => {
    if (!src) return;
    src.value = ta.value;
    src.dispatchEvent(new Event("input", { bubbles: true }));
    count();
  };
  const count = () => {
    const v = ta.value, words = (v.trim().match(/\S+/g) || []).length, lines = v ? v.split("\n").length : 0;
    scrim.querySelector(".cxp-count").textContent = `${words} word${words === 1 ? "" : "s"} · ${lines} line${lines === 1 ? "" : "s"}`;
  };

  // The whole lines the selection touches, as [start, end) offsets.
  function lineSpan() {
    const v = ta.value, a = ta.selectionStart, b = ta.selectionEnd;
    const s = v.lastIndexOf("\n", a - 1) + 1;
    let e = v.indexOf("\n", b > a && v[b - 1] === "\n" ? b - 1 : b); if (e < 0) e = v.length;
    return [s, e];
  }
  function replace(s, e, text, selA, selB) {
    ta.focus(); ta.setSelectionRange(s, e);
    // execCommand keeps the editor's undo history; fall back to setRangeText where it is gone.
    if (!document.execCommand || !document.execCommand("insertText", false, text)) ta.setRangeText(text, s, e, "end");
    if (selA != null) ta.setSelectionRange(selA, selB == null ? selA : selB);
    push();
  }
  // Prefix every selected line; pressing it again on lines that all carry the prefix takes it off.
  function prefixLines(kind) {
    const [s, e] = lineSpan(), lines = ta.value.slice(s, e).split("\n");
    const pats = { bullet: /^(\s*)[-*•]\s+/, number: /^(\s*)\d+[.)]\s+/, quote: /^(\s*)>\s?/ };
    const all = lines.filter(l => l.trim()).every(l => pats[kind].test(l));
    let n = 0;
    const out = lines.map(l => {
      if (all) return l.replace(pats[kind], "$1");
      if (!l.trim()) return l;
      const bare = l.replace(pats.bullet, "$1").replace(pats.number, "$1").replace(pats.quote, "$1");
      const ind = bare.match(/^\s*/)[0], body = bare.slice(ind.length);
      return ind + (kind === "bullet" ? "- " : kind === "number" ? `${++n}. ` : "> ") + body;
    }).join("\n");
    replace(s, e, out, s, s + out.length);
  }
  function codeBlock() {
    const a = ta.selectionStart, b = ta.selectionEnd, v = ta.value;
    if (a === b) { const t = "```\n\n```"; replace(a, b, (a && v[a - 1] !== "\n" ? "\n" : "") + t, null); const at = ta.selectionStart - 4; ta.setSelectionRange(at, at); return; }
    const [s, e] = lineSpan(), body = v.slice(s, e);
    const m = body.match(/^```[^\n]*\n([\s\S]*)\n```$/);
    const out = m ? m[1] : "```\n" + body + "\n```";
    replace(s, e, out, s, s + out.length);
  }
  function inlineCode() {
    const a = ta.selectionStart, b = ta.selectionEnd, sel = ta.value.slice(a, b);
    if (sel.startsWith("`") && sel.endsWith("`") && sel.length > 1) return replace(a, b, sel.slice(1, -1), a, b - 2);
    replace(a, b, "`" + sel + "`", a + 1, b + 1);
  }
  function tidy() {
    const out = ta.value.replace(/[ \t]+$/gm, "").replace(/\n{3,}/g, "\n\n").replace(/^\n+/, "").replace(/\n+$/, "");
    if (out !== ta.value) replace(0, ta.value.length, out, out.length);
  }

  function close(focusField = true) {
    if (!scrim) return;
    push();
    scrim.remove(); scrim = null; ta = null;
    removeEventListener("keydown", onKey, true);
    const f = src; src = null;
    if (f && focusField) { f.focus(); const n = f.value.length; f.setSelectionRange(n, n); f.scrollTop = f.scrollHeight; }
  }
  function send() {
    const f = src;
    close(false);
    if (f && f.value.trim() && typeof submit === "function") submit();
    else if (f) f.focus();
  }
  function onKey(e) {
    if (!scrim) return;
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); return; }
    if ((e.ctrlKey || e.metaKey) && e.key === "Enter") { e.preventDefault(); e.stopPropagation(); send(); return; }
    if ((e.ctrlKey || e.metaKey) && e.shiftKey && (e.key === "E" || e.key === "e")) { e.preventDefault(); e.stopPropagation(); close(); return; }
    if (e.target === ta && e.key === "Tab" && !e.ctrlKey && !e.altKey) { // indent or outdent the selected lines
      e.preventDefault();
      const [s, en] = lineSpan(), lines = ta.value.slice(s, en).split("\n");
      const out = lines.map(l => e.shiftKey ? l.replace(/^( {1,2}|\t)/, "") : "  " + l).join("\n");
      if (lines.length === 1 && !e.shiftKey && ta.selectionStart === ta.selectionEnd) replace(ta.selectionStart, ta.selectionEnd, "  ", ta.selectionStart + 2);
      else replace(s, en, out, s, s + out.length);
    }
  }

  // open({newline}): newline (Shift+Enter in the field) puts a line break where the caret was, as the key would have,
  // when the message already has text; an empty field opens empty.
  function open(opts) {
    const f = field(); if (!f) return;
    if (scrim) { close(); return; }
    src = f;
    scrim = document.createElement("div"); scrim.className = "cxp-scrim";
    const mac = /Mac/.test(navigator.platform), mod = mac ? "⌘" : "Ctrl";
    scrim.innerHTML = `<div class="cxp" role="dialog" aria-modal="true" aria-label="Edit message">
      <div class="cxp-head"><span class="cxp-title">Message</span><span class="cxp-count"></span><span class="cxp-grow"></span>
        <button type="button" class="cxp-tb cxp-min" title="Back to the field (Esc)" aria-label="Back to the field">${ic("minimize-2")}</button></div>
      <div class="cxp-tools" role="toolbar" aria-label="Structure">
        <button type="button" class="cxp-tb" data-a="bullet" title="Bulleted list">• List</button>
        <button type="button" class="cxp-tb" data-a="number" title="Numbered list">1. List</button>
        <button type="button" class="cxp-tb" data-a="quote" title="Quote">${ic("quote")}Quote</button>
        <span class="cxp-sep"></span>
        <button type="button" class="cxp-tb" data-a="block" title="Code block">${ic("code")}Block</button>
        <button type="button" class="cxp-tb" data-a="inline" title="Inline code"><code>\`x\`</code></button>
        <span class="cxp-sep"></span>
        <button type="button" class="cxp-tb" data-a="tidy" title="Trim trailing spaces and extra blank lines">Tidy</button>
      </div>
      <textarea class="cxp-ta" spellcheck="true" placeholder="${(f.getAttribute("placeholder") || "Write your message…").replace(/"/g, "&quot;")}"></textarea>
      <div class="cxp-foot"><span class="cxp-keys"><kbd>${mod}</kbd> <kbd>Enter</kbd> to send · <kbd>Tab</kbd> indents · <kbd>Esc</kbd> back</span><span class="cxp-grow"></span>
        <button type="button" class="btn sm cxp-done">Done</button>
        <button type="button" class="btn accent sm cxp-send">${ic("arrow-up")}Send</button></div>
    </div>`;
    document.body.append(scrim);
    ta = scrim.querySelector(".cxp-ta");
    ta.value = f.value;
    let at = f.selectionEnd != null ? f.selectionEnd : f.value.length;
    if (opts && opts.newline && f.value) {
      const a = f.selectionStart != null ? f.selectionStart : at;
      ta.value = f.value.slice(0, a) + "\n" + f.value.slice(at);
      at = a + 1;
      f.value = ta.value; f.dispatchEvent(new Event("input", { bubbles: true }));
    }
    ta.addEventListener("input", push);
    scrim.addEventListener("mousedown", e => { if (e.target === scrim) close(); });
    scrim.querySelector(".cxp-min").onclick = () => close();
    scrim.querySelector(".cxp-done").onclick = () => close();
    scrim.querySelector(".cxp-send").onclick = send;
    const acts = { bullet: () => prefixLines("bullet"), number: () => prefixLines("number"), quote: () => prefixLines("quote"), block: codeBlock, inline: inlineCode, tidy };
    scrim.querySelectorAll(".cxp-tools [data-a]").forEach(b => { b.onmousedown = e => e.preventDefault(); b.onclick = () => acts[b.dataset.a](); });
    addEventListener("keydown", onKey, true);
    count();
    requestAnimationFrame(() => { if (!ta) return; ta.focus(); ta.setSelectionRange(at, at); });
  }

  return { open, close, isOpen: () => !!scrim };
})();
window.ComposerExpand = ComposerExpand;
