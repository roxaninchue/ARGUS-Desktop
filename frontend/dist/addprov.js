// 0.39.0 "Add a provider" in one short flow (Go: addprovider_app.go).
// 1 pick a known service (its address is filled in, "Get a key" opens its key page) or Custom (any
// OpenAI-compatible address) · 2 paste the key, the app checks it and lists the models it found · 3 tick the
// ones to use, Add. Headers and hand-typed model names wait behind "More options".
(function () {
  "use strict";
  const api = () => window.go.main.App;
  const el = (t, c, x) => { const e = document.createElement(t); if (c) e.className = c; if (x != null) e.innerHTML = x; return e; };
  const E = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  const ic = (n, c) => (typeof icon === "function" ? icon(n, c || "i sm") : "");
  const isCustom = id => id === "custom" || /^custom-/.test(id || "");
  // Each tile shows the company's own mark (the owner, 15 Dec 2026: "use real icons for the companies"), bundled in
  // icons/ (sources in icons/LICENSE.md). A program with no public mark gets its initial on the same tile.
  const MARK = { argus: "logo.svg", anthropic: "claude", "cli-claude": "claudecode", "cli-codex": "codex", "cli-gemini": "geminicli",
    "cli-antigravity": "antigravity", "cli-opencode": "opencode", "cli-kimi": "kimi", "cli-cursor": "cursor", "cli-copilot": "githubcopilot",
    "cli-qwen": "qwen", "cli-goose": "goose", "cli-kiro": "kiro", "cli-grok": "grok", "cli-kilo": "kilocode", "cli-cline": "cline",
    "cli-devin": "devin", "cli-qoder": "qoder", "cli-codebuddy": "codebuddy", "cli-vibe": "mistral", xai: "grok" };
  const KNOWN = ["gemini", "openai", "groq", "cerebras", "openrouter", "mistral", "nvidia", "deepseek", "moonshot", "ollama"];
  function markFor(p) {
    const id = String(p.id || "");
    let f = MARK[id] || (KNOWN.includes(id) ? id : "");
    if (!f && /antigravity/i.test(p.short || "")) f = "antigravity";
    if (f) return `<span class="blogo apmark"><img src="${f.endsWith(".svg") ? f : "icons/" + f + ".svg"}" alt="" draggable="false"></span>`;
    const ch = (String(p.short || "?").match(/[A-Za-z0-9]/) || ["?"])[0].toUpperCase();
    return `<span class="blogo apmark initial" aria-hidden="true">${E(ch)}</span>`;
  }
  const LINE = d => `<span class="blogo line apmark"><svg class="i" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.3">${d}</svg></span>`;
  const ctxWords = n => !n ? "" : n >= 1e6 ? (n / 1e6).toFixed(n % 1e6 ? 1 : 0) + "M context" : Math.round(n / 1024) + "K context";

  function headersFrom(text) {
    const out = {};
    String(text || "").split("\n").forEach(l => { const i = l.indexOf(":"); if (i > 0) { const k = l.slice(0, i).trim(), v = l.slice(i + 1).trim(); if (k && v) out[k] = v; } });
    return out;
  }

  // mount draws the flow into box. opts.done(result) runs after a provider was added; opts.cancel closes it.
  function mount(box, opts = {}) {
    box.innerHTML = "";
    box.classList.add("addprov");
    const card = el("div", "apcard");
    box.append(card);
    const providers = ((typeof S !== "undefined" && S && S.providers) || []).filter(p => p.id !== "pollinations" && !isCustom(p.id));
    card.append(el("div", "apstep", "Pick a service"));
    const grid = el("div", "apgrid");
    const tiles = [];
    providers.forEach(p => {
      const sub = p.keyless ? "On this computer" : p.has_key ? "Has a key" : p.free ? "Free tier" : "Paid";
      const t = el("button", "aptile" + (p.has_key ? " has" : ""), `${markFor(p)}<span class="aptext"><span>${E(p.short)}</span><small>${E(sub)}</small></span>`);
      t.type = "button"; t.onclick = () => pick(p, t);
      tiles.push(t); grid.append(t);
    });
    const ct = el("button", "aptile", `${LINE('<path d="M2.5 4.5h11v7h-11z"/><path d="m5 7 1.5 1L5 9M8 9.5h3"/>')}<span class="aptext"><span>Custom</span><small>Any OpenAI-compatible URL</small></span>`);
    ct.type = "button"; ct.onclick = () => pick({ id: "custom", short: "Custom", custom: true }, ct);
    tiles.push(ct); grid.append(ct);
    // Any agent program on this computer that discovery missed (Go: programs_app.go).
    const pt = el("button", "aptile", `${LINE('<path d="M8 3v10M3 8h10"/>')}<span class="aptext"><span>Add a program</span><small>Any agent on this computer</small></span>`);
    pt.type = "button"; pt.onclick = () => pickProgram(pt);
    tiles.push(pt); grid.append(pt);
    card.append(grid);
    const form = el("div", "apform"); form.hidden = true;
    card.append(form);
    if (opts.cancel) {
      const acts = el("div", "apacts"); acts.style.marginTop = "14px";
      const c = el("button", "btn ghost sm", "Cancel"); c.type = "button"; c.onclick = opts.cancel;
      acts.append(el("span", "grow"), c); card.append(acts);
    }

    function pick(p, tile) {
      tiles.forEach(t => t.classList.toggle("on", t === tile));
      form.hidden = false; form.innerHTML = "";
      const custom = !!p.custom, local = !!p.keyless;
      let draftKey = "";
      form.append(el("div", "apstep", custom ? "Connect your service" : local ? "Check " + E(p.short) : "Paste your " + E(p.short) + " key"));
      let name = null, base = null;
      if (custom) {
        const r1 = el("div", "aprow");
        name = el("input", "field"); name.placeholder = "Name, like Work server"; name.setAttribute("aria-label", "Name");
        base = el("input", "field mono"); base.placeholder = "https://api.example.com/v1"; base.setAttribute("aria-label", "Address");
        r1.append(base, name);
        // One tap fills the usual address of a common OpenAI-compatible service.
        const pre = el("div", "appre");
        [["Ollama", "http://localhost:11434/v1", false], ["LM Studio", "http://localhost:1234/v1", false], ["llama.cpp", "http://localhost:8080/v1", false],
         ["vLLM", "http://localhost:8000/v1", false], ["Together", "https://api.together.xyz/v1", true], ["DeepInfra", "https://api.deepinfra.com/v1/openai", true],
         ["Fireworks", "https://api.fireworks.ai/inference/v1", true]].forEach(([n, u, k]) => {
          const b = el("button", "", E(n)); b.type = "button";
          b.onclick = () => { base.value = u; name.value = n; pre.querySelectorAll("button").forEach(x => x.classList.toggle("on", x === b)); (k ? key : check).focus(); };
          pre.append(b);
        });
        form.append(pre, r1);
      }
      const r2 = el("div", "aprow");
      let key = null;
      if (!local) {
        key = el("input", "field mono"); key.type = "password"; key.autocomplete = "off"; key.spellcheck = false;
        key.placeholder = custom ? "Key (if it needs one)" : (p.key_hint && p.key_hint !== "…" ? "Starts " + p.key_hint : "Paste your key");
        key.setAttribute("aria-label", "Key");
        r2.append(key);
        if (p.key_page) { const g = el("button", "btn line sm", `Get a key${ic("ext")}`); g.type = "button"; g.onclick = () => api().OpenURL(p.key_page); r2.append(g); }
      }
      const check = el("button", "btn accent sm", local ? "Check" : "Check key"); check.type = "button";
      r2.append(check); form.append(r2);
      // More options
      const more = el("button", "apmore", `More options ${ic("down")}`); more.type = "button";
      const adv = el("div", "apadv"); adv.hidden = true;
      if (!custom && p.base) adv.append(el("div", "aplab", `Address: <span class="mono">${E(p.base)}</span>`));
      let hdr = null;
      if (custom) {
        adv.append(el("div", "aplab", "Extra headers, one per line (Name: value)"));
        hdr = el("textarea", "field mono"); hdr.rows = 2; hdr.placeholder = "X-Team: blue"; adv.append(hdr);
      }
      adv.append(el("div", "aplab", "Model names to add by hand, if the list doesn't show them (comma separated)"));
      const extra = el("input", "field mono"); extra.placeholder = "my-model, my-model-large"; adv.append(extra);
      more.onclick = () => { adv.hidden = !adv.hidden; more.innerHTML = (adv.hidden ? "More options " : "Fewer options ") + ic(adv.hidden ? "down" : "up"); };
      form.append(more, adv);
      const msg = el("div", "apmsg"); form.append(msg);
      const list = el("div"); form.append(list);
      const draft = () => ({ id: p.id, name: name ? name.value.trim() : "", base: base ? base.value.trim() : "", key: key ? key.value.trim() : draftKey,
        headers: hdr ? headersFrom(hdr.value) : null, extra: extra.value.split(",").map(s => s.trim()).filter(Boolean) });
      const run = async () => {
        check.disabled = true; const was = check.textContent; check.textContent = "Checking…"; msg.innerHTML = ""; list.innerHTML = "";
        let c;
        try { c = await api().CheckProvider(draft()); } catch (e) { c = { ok: false, error: "Couldn't check that key.", hint: "Try again." }; }
        check.disabled = false; check.textContent = was;
        if (c && c.base && base) base.value = c.base; // the check fixed the address (added /v1)
        if (!c || !c.ok) { msg.innerHTML = `<span class="bad">${E(c && c.error || "That didn't work.")}</span>${c && c.hint ? `<span class="hint">${E(c.hint)}</span>` : ""}`; return; }
        showModels(c);
      };
      check.onclick = run;
      [key, base, name].forEach(i => i && (i.onkeydown = e => { if (e.key === "Enter") run(); }));
      setTimeout(() => (custom ? base : key || check).focus(), 0);

      function showModels(c) {
        const ms = c.models || [];
        const usable = ms.filter(m => m.tools).length;
        msg.innerHTML = `<span class="ok">${local ? E(p.short) + " is running." : "That key works."}</span> ${usable ? `Found ${usable} model${usable === 1 ? "" : "s"} that can do work. Tick the ones you want.` : ""}${c.note ? `<span class="hint">${E(c.note)}</span>` : ""}`;
        list.innerHTML = "";
        if (!ms.length) return;
        const box = el("div", "apmodels");
        ms.forEach(m => {
          const r = el("label", "apm" + (m.tools ? "" : " off"));
          const cb = el("input"); cb.type = "checkbox"; cb.value = m.id; cb.checked = !!m.suggest && m.tools; cb.disabled = !m.tools;
          const nm = m.name && m.name !== m.id ? `${E(m.name)}<span class="apid">${E(m.id)}</span>` : `<span class="mono">${E(m.id)}</span>`;
          const words = m.tools ? [m.free ? "Free" : "", ctxWords(m.context)].filter(Boolean).join(" · ") : (m.why || "Can't use tools");
          r.append(cb); r.insertAdjacentHTML("beforeend", `<span class="apn">${nm}</span><span class="apw">${E(words)}</span>`);
          if (!m.tools) r.title = "It can't use tools, so it can't do work or Design.";
          box.append(r);
        });
        const acts = el("div", "apacts"); acts.style.marginTop = "10px";
        const add = el("button", "btn accent sm", "Add " + E(custom ? (name.value.trim() || "service") : p.short)); add.type = "button";
        const out = el("span", "apmsg");
        acts.append(add, out);
        list.append(box, acts);
        add.onclick = async () => {
          const use = [...box.querySelectorAll("input:checked")].map(i => i.value);
          if (!use.length) { out.innerHTML = `<span class="bad">Tick at least one model.</span>`; return; }
          add.disabled = true; add.textContent = "Adding…";
          let r;
          try { r = await api().SaveProvider(draft(), use); } catch (e) { r = { ok: false, error: String(e) }; }
          if (!r || !r.ok) { add.disabled = false; add.textContent = "Add"; out.innerHTML = `<span class="bad">${E(r && r.error || "Couldn't add it.")}</span>`; return; }
          if (key) key.value = "";
          if (typeof toast === "function") try { toast((custom ? (name.value.trim() || "Your service") : p.short) + " added · " + use.length + " model" + (use.length === 1 ? "" : "s"), "ok"); } catch (e) {}
          if (window.ModelPill) ModelPill.sync();
          if (opts.done) opts.done(r);
        };
      }
    }
    function pickProgram(tile) {
      tiles.forEach(t => t.classList.toggle("on", t === tile));
      form.hidden = false; form.innerHTML = "";
      form.append(el("div", "apstep", "Add an agent program"));
      form.append(el("div", "aplab", "Argus finds it, checks it answers, and lists its models. It uses the program's own sign-in. Argus keeps doing the work with its own tools."));
      const r1 = el("div", "aprow");
      const prog = el("input", "field mono"); prog.placeholder = "Program, like argus or ~/bin/mybot"; prog.setAttribute("aria-label", "Program"); prog.spellcheck = false;
      const name = el("input", "field"); name.placeholder = "Name (optional)"; name.setAttribute("aria-label", "Name");
      r1.append(prog, name); form.append(r1);
      const kinds = el("div", "appre"); let kind = "auto";
      [["auto", "Find out for me"], ["acp", "ACP agent"], ["cmd", "Plain command"]].forEach(([k, n]) => {
        const b = el("button", k === "auto" ? "on" : "", E(n)); b.type = "button";
        b.onclick = () => { kind = k; kinds.querySelectorAll("button").forEach(x => x.classList.toggle("on", x === b)); argHint(); };
        kinds.append(b);
      });
      form.append(kinds);
      const r2 = el("div", "aprow");
      const args = el("input", "field mono"); args.setAttribute("aria-label", "Arguments"); args.spellcheck = false;
      const check = el("button", "btn accent sm", "Check"); check.type = "button";
      r2.append(args, check); form.append(r2);
      const argHint = () => { args.placeholder = kind === "cmd" ? "Arguments, like -p --model {model} (prompt goes on stdin)" : kind === "acp" ? "ACP arguments, like acp or --acp" : "Arguments (optional; leave empty to try the usual ones)"; };
      argHint();
      const more = el("button", "apmore", `More options ${ic("down")}`); more.type = "button";
      const adv = el("div", "apadv"); adv.hidden = true;
      adv.append(el("div", "aplab", "Model names to add by hand (comma separated)"));
      const extra = el("input", "field mono"); extra.placeholder = "fast, smart"; adv.append(extra);
      more.onclick = () => { adv.hidden = !adv.hidden; more.innerHTML = (adv.hidden ? "More options " : "Fewer options ") + ic(adv.hidden ? "down" : "up"); };
      form.append(more, adv);
      const msg = el("div", "apmsg"); form.append(msg);
      const list = el("div"); form.append(list);
      const draft = () => ({ name: name.value.trim(), program: prog.value.trim(), kind, args: args.value.trim(), models: extra.value.trim() });
      const label = () => name.value.trim() || prog.value.trim().split(/[\\/]/).pop() || "program";
      const run = async () => {
        check.disabled = true; check.textContent = "Checking…"; msg.innerHTML = ""; list.innerHTML = "";
        let c;
        try { c = await api().CheckProgram(draft()); } catch (e) { c = { ok: false, error: "Couldn't check that program." }; }
        check.disabled = false; check.textContent = "Check";
        if (!c || !c.ok) { msg.innerHTML = `<span class="bad">${E(c && c.error || "That didn't work.")}</span>${c && c.hint ? `<span class="hint">${E(c.hint)}</span>` : ""}`; return; }
        msg.innerHTML = `<span class="ok">${E(label())} answered.</span> Tick the models you want.${c.note ? `<span class="hint">${E(c.note)}</span>` : ""}`;
        const box = el("div", "apmodels");
        (c.models || []).forEach(m => {
          const r = el("label", "apm"); const cb = el("input"); cb.type = "checkbox"; cb.value = m.id; cb.checked = !!m.suggest;
          r.append(cb); r.insertAdjacentHTML("beforeend", `<span class="apn"><span class="mono">${E(m.id)}</span></span>`); box.append(r);
        });
        const acts = el("div", "apacts"); acts.style.marginTop = "10px";
        const add = el("button", "btn accent sm", "Add " + E(label())); add.type = "button";
        const out = el("span", "apmsg"); acts.append(add, out); list.append(box, acts);
        add.onclick = async () => {
          const use = [...box.querySelectorAll("input:checked")].map(i => i.value);
          if (!use.length) { out.innerHTML = `<span class="bad">Tick at least one model.</span>`; return; }
          add.disabled = true; add.textContent = "Adding…";
          let r;
          try { r = await api().SaveProgram(draft(), use); } catch (e) { r = { ok: false, error: String(e) }; }
          if (!r || !r.ok) { add.disabled = false; add.textContent = "Add"; out.innerHTML = `<span class="bad">${E(r && r.error || "Couldn't add it.")}</span>`; return; }
          if (typeof toast === "function") try { toast(label() + " added · " + use.length + " model" + (use.length === 1 ? "" : "s"), "ok"); } catch (e) {}
          if (window.ModelPill) ModelPill.sync();
          if (opts.done) opts.done(r);
        };
      };
      check.onclick = run;
      [prog, name, args].forEach(i => (i.onkeydown = e => { if (e.key === "Enter") run(); }));
      setTimeout(() => prog.focus(), 0);
    }
    if (opts.preselect) { const i = providers.findIndex(p => p.id === opts.preselect); if (i >= 0) tiles[i].click(); else if (opts.preselect === "custom") ct.click(); else if (opts.preselect === "program") pt.click(); }
  }

  window.AddProv = { mount, headersFrom };
})();
