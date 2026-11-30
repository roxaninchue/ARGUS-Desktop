// Argus Mobile-style Model Picker & ComposerTopRow (ModelPicker.kt + ModelList.kt + ModelPick.kt parity).
// Reads GET /v1/models/live via Go's LiveModels(force) + persists pick/effort via SetModelPick(key, effort).
const ModelPicker = (() => {
  const FAST_MS = 1500;
  const FILTERS = [
    { id: "all", label: "All", icon: "" },
    { id: "tools", label: "Tools", icon: "wrench" },
    { id: "vision", label: "Vision", icon: "eye" },
    { id: "fast", label: "Fast", icon: "zap" },
  ];

  // Distinctive monochrome maker badges (clean vector glyphs with round caps/joins, ci/nosquare safe).
  const MAKER_META = {
    claude: { title: "Anthropic", short: "A", tint: "#D97757", icon: "icons/claude.svg" },
    gemini: { title: "Google", short: "G", tint: "#4285F4", icon: "icons/gemini.svg" },
    gemma: { title: "Google", short: "G", tint: "#4285F4", icon: "icons/gemma.svg" },
    openai: { title: "OpenAI", short: "O", tint: "#10A37F", icon: "icons/openai.svg", inv: true },
    deepseek: { title: "DeepSeek", short: "D", tint: "#4D6BFE", icon: "icons/deepseek.svg" },
    qwen: { title: "Qwen", short: "Q", tint: "#615CED", icon: "icons/qwen.svg" },
    kimi: { title: "Moonshot", short: "K", tint: "#22C55E", icon: "icons/kimi.svg" },
    moonshot: { title: "Moonshot", short: "M", tint: "#22C55E", icon: "icons/moonshot.svg", inv: true },
    zhipu: { title: "Zhipu", short: "Z", tint: "#3B82F6", icon: "icons/zhipu.svg" },
    nvidia: { title: "NVIDIA", short: "N", tint: "#76B900", icon: "icons/nvidia.svg" },
    mistral: { title: "Mistral", short: "M", tint: "#FA520F", icon: "icons/mistral.svg" },
    meta: { title: "Meta", short: "M", tint: "#0668E1", icon: "icons/meta.svg" },
    grok: { title: "xAI", short: "X", tint: "#8B5CF6", icon: "icons/xai.svg", inv: true },
    minimax: { title: "MiniMax", short: "M", tint: "#EC4899", icon: "icons/minimax.svg" },
    hunyuan: { title: "Tencent", short: "H", tint: "#006EFF", icon: "icons/hunyuan.svg" },
    stepfun: { title: "StepFun", short: "S", tint: "#06B6D4", icon: "icons/stepfun.svg" },
    cohere: { title: "Cohere", short: "C", tint: "#39594D", icon: "icons/cohere.svg" },
    doubao: { title: "ByteDance", short: "B", tint: "#3370FF", icon: "icons/doubao.svg" },
    baidu: { title: "Baidu", short: "E", tint: "#2932E1", icon: "icons/baidu.svg" },
    xiaomimimo: { title: "Xiaomi", short: "Mi", tint: "#FF6900", icon: "icons/xiaomi.svg", inv: true },
    amazon: { title: "Amazon", short: "A", tint: "#FF9900", icon: "icons/amazon.svg" },
    openbmb: { title: "OpenBMB", short: "O", tint: "#3B82F6", icon: "icons/openbmb.svg" },
    liquid: { title: "Liquid AI", short: "L", tint: "#6366F1", icon: "icons/liquid.svg" },
    upstage: { title: "Upstage", short: "U", tint: "#7C3AED", icon: "icons/upstage.svg" },
    meituan: { title: "Meituan", short: "M", tint: "#F59E0B", icon: "icons/meituan.svg" },
    reflection: { title: "Reflection AI", short: "R", tint: "#0EA5E9", icon: "icons/reflection.svg" },
    poolside: { title: "Poolside", short: "P", tint: "#14B8A6", icon: "icons/poolside.svg" },
    recursive: { title: "Recursive", short: "R", tint: "#F97316", icon: "icons/recursive.svg" },
    particle: { title: "Particle AI", short: "P", tint: "#A855F7", icon: "icons/particle.svg" },
    sdaia: { title: "SDAIA", short: "S", tint: "#10B981", icon: "icons/sdaia.svg" },
    kilo: { title: "Kilo", short: "K", tint: "#EAB308", icon: "icons/kilo.svg" },
    groq: { title: "Groq", short: "G", tint: "#F55036", icon: "icons/groq.svg" },
    openrouter: { title: "OpenRouter", short: "OR", tint: "#64748B", icon: "icons/openrouter.svg" },
    cerebras: { title: "Cerebras", short: "C", tint: "#F97316", icon: "icons/cerebras.svg" },
    ollama: { title: "Ollama", short: "OL", tint: "#9CA3AF", icon: "icons/ollama.svg" },
  };

  const bapi = () => (window.go && window.go.main && window.go.main.App) || {};
  let state = { members: [], pick: "", effort: "", recent: [], down: [], signed_in: false, mode: "cloud", updated_at: 0, error: "" };
  let loading = false;
  let effortOpen = false;
  let modalBg = null;

  const sameKey = name => String(name || "").toLowerCase().replace(/[^a-z0-9]/g, "");

  function brandOf(name, key = "", provider = "") {
    const s = (String(name || "") + " " + String(key || "")).toLowerCase();
    const w = (...rs) => rs.some(r => new RegExp("(^|[^a-z])" + r).test(s));
    if (w("claude", "opus", "sonnet", "haiku", "fable")) return "claude";
    if (w("gemma")) return "gemma";
    if (w("gemini")) return "gemini";
    if (w("kimi")) return "kimi";
    if (w("moonshot")) return "moonshot";
    if (w("glm", "zhipu", "chatglm")) return "zhipu";
    if (w("deepseek")) return "deepseek";
    if (w("qwen", "qwq")) return "qwen";
    if (w("mimo")) return "xiaomimimo";
    if (w("nemotron", "nvidia")) return "nvidia";
    if (w("mistral", "mixtral", "codestral", "devstral", "magistral", "ministral", "pixtral", "voxtral")) return "mistral";
    if (w("hunyuan", "hy\\d")) return "hunyuan";
    if (w("grok")) return "grok";
    if (w("gpt", "o\\d(-|\\s|$)", "chatgpt", "codex")) return "openai";
    if (w("llama", "meta", "muse")) return "meta";
    if (w("minimax", "abab")) return "minimax";
    if (w("step")) return "stepfun";
    if (w("command", "cohere", "aya", "north")) return "cohere";
    if (w("doubao", "seed")) return "doubao";
    if (w("ernie")) return "baidu";
    if (w("nova")) return "amazon";
    if (w("minicpm")) return "openbmb";
    if (w("liquid", "lfm")) return "liquid";
    if (w("upstage", "solar")) return "upstage";
    if (w("longcat", "meituan")) return "meituan";
    if (w("reflection", "beam")) return "reflection";
    if (w("poolside", "laguna")) return "poolside";
    if (w("flint", "recursive")) return "recursive";
    if (w("particle")) return "particle";
    if (w("allam", "sdaia")) return "sdaia";
    if (w("kilo-auto", "kilo/")) return "kilo";
    const prov = String(provider || "").trim().toLowerCase().replace(/[^a-z0-9]/g, "");
    if (MAKER_META[prov]) return prov;
    if (prov) return prov;
    return null;
  }

  function makerTitle(brand) {
    if (brand && MAKER_META[brand]) return MAKER_META[brand].title;
    if (brand) return brand[0].toUpperCase() + brand.slice(1);
    return "Other";
  }

  function barsOf(ms, success) {
    const lat = ms || 0;
    let b = lat <= 0 ? 3 : lat <= 1500 ? 4 : lat <= 3000 ? 3 : lat <= 5000 ? 2 : 1;
    // Unmeasured entries (latency_ms == 0 and success == 0) have no probe failures yet -> keep 3 bars (healthy).
    if (typeof success === "number" && (lat > 0 || success > 0)) {
      if (success < 0.7) b -= 2;
      else if (success < 0.9) b -= 1;
    }
    return Math.max(1, Math.min(4, b));
  }

  function speedText(ms) {
    if (!ms || ms <= 0) return "";
    return ms < 10000 ? (ms / 1000).toFixed(1) + "s" : Math.round(ms / 1000) + "s";
  }

  function toneOf(row, isDown) {
    if (isDown) return "down";
    const lat = (row.best && row.best.latency_ms) || 0;
    if (row.bars >= 4 || (lat <= 0 && row.bars >= 3)) return "good";
    if (row.bars >= 2) return "slow";
    return "bad";
  }

  // Fold duplicate models served by multiple providers into one clean row (healthiest, then fastest).
  function buildRows(members) {
    const groups = new Map();
    (members || []).forEach(m => {
      if (!m || !m.key || m.key === "blaze-auto") return;
      const k = sameKey(m.name || m.model);
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k).push(m);
    });
    const out = [];
    groups.forEach(list => {
      const sorted = list.slice().sort((a, b) => {
        const ba = barsOf(a.latency_ms || 0, a.success), bb = barsOf(b.latency_ms || 0, b.success);
        if (bb !== ba) return bb - ba;
        const ma = a.latency_ms > 0 ? a.latency_ms : 1e9, mb = b.latency_ms > 0 ? b.latency_ms : 1e9;
        return ma - mb;
      });
      const best = sorted[0];
      const brand = brandOf(best.name, best.key, best.provider);
      let dispName = best.name || best.model;
      if (sameKey(dispName) === "free" && String(best.key || "").includes("kilo-auto")) {
        dispName = "Kilo Auto Free";
      }
      out.push({
        name: dispName,
        best,
        keys: new Set(list.map(x => x.key)),
        bars: barsOf(best.latency_ms || 0, best.success),
        brand,
        tools: list.some(x => x.tools),
        vision: list.some(x => x.vision),
        efforts: best.efforts && best.efforts.length ? best.efforts : (list.find(x => x.efforts && x.efforts.length)?.efforts || []),
      });
    });
    return out;
  }

  function buildSections(rows, filter, query, downSet) {
    const words = String(query || "").trim().toLowerCase().split(/\s+/).filter(Boolean);
    const matchesQuery = r => {
      if (!words.length) return true;
      const hay = (r.name + " " + (r.brand || "") + " " + makerTitle(r.brand)).toLowerCase();
      return words.every(w => hay.includes(w));
    };
    const matchesFilter = r => {
      if (filter === "tools") return r.tools;
      if (filter === "vision") return r.vision;
      if (filter === "fast") return r.best.latency_ms > 0 && r.best.latency_ms <= FAST_MS;
      return true;
    };
    const byMaker = new Map();
    rows.filter(r => matchesQuery(r) && matchesFilter(r)).forEach(r => {
      const down = [...r.keys].some(k => downSet.has(k));
      const item = { row: r, down, tone: toneOf(r, down) };
      const title = makerTitle(r.brand);
      if (!byMaker.has(title)) byMaker.set(title, { title, brand: r.brand, items: [] });
      const sec = byMaker.get(title);
      if (!sec.brand && r.brand) sec.brand = r.brand;
      sec.items.push(item);
    });
    const secs = [...byMaker.values()];
    secs.forEach(s => s.items.sort((a, b) => {
      if (a.down !== b.down) return a.down ? 1 : -1;
      if (b.row.bars !== a.row.bars) return b.row.bars - a.row.bars;
      const ma = a.row.best.latency_ms > 0 ? a.row.best.latency_ms : 1e9;
      const mb = b.row.best.latency_ms > 0 ? b.row.best.latency_ms : 1e9;
      return ma - mb;
    }));
    secs.sort((a, b) => {
      if (a.title === "Other" && b.title !== "Other") return 1;
      if (b.title === "Other" && a.title !== "Other") return -1;
      return a.title.localeCompare(b.title);
    });
    return secs;
  }

  function formatNameHtml(name) {
    const safe = esc(name || "");
    return safe.replace(/(^|[\s-])(\d+(?:\.\d+)?[bB])(?![A-Za-z0-9])/g, '$1<span class="mp-sz">$2</span>');
  }

  function makerLogoImg(meta, px) {
    return `<img class="mp-logo${meta.inv ? " mp-inv" : ""}" src="${meta.icon}" alt="" width="${px}" height="${px}" draggable="false">`;
  }

  function makerDiscHtml(brand, tools, size = 34) {
    const meta = brand && MAKER_META[brand];
    if (meta && meta.icon) {
      const imgSz = Math.round(size * 0.58);
      return `<span class="mp-disc mp-disc-img" style="width:${size}px;height:${size}px;--mt:${meta.tint}" aria-hidden="true">${makerLogoImg(meta, imgSz)}</span>`;
    }
    if (meta) {
      return `<span class="mp-disc" style="width:${size}px;height:${size}px;--mt:${meta.tint}" aria-hidden="true">${esc(meta.short)}</span>`;
    }
    return `<span class="mp-disc mp-disc-ico" style="width:${size}px;height:${size}px" aria-hidden="true">${Lucide.svg(tools ? "wrench" : "message-circle", "i sm")}</span>`;
  }

  function prettyFallbackName(key) {
    const raw = String(key || "").split("/").pop().replace(/:free$/i, "");
    return raw.split(/[-_\s]+/).filter(Boolean).map(w => w[0].toUpperCase() + w.slice(1)).join(" ") || key;
  }

  function currentChoiceInfo() {
    const rows = buildRows(state.members);
    const downSet = new Set(state.down || []);
    const customMode = state.mode === "custom";
    const key = state.pick || "";
    if (customMode) {
      const customLbl = (window.CloudModels && CloudModels.choice && CloudModels.choice.custom) || "Custom";
      return { auto: false, custom: true, label: customLbl, brand: null, efforts: [], effort: "", down: false, offList: false, row: null };
    }
    if (!key) {
      return { auto: true, custom: false, label: "Auto", brand: null, efforts: [], effort: "", down: false, offList: false, row: null };
    }
    const row = rows.find(r => r.keys.has(key)) || null;
    const isDown = downSet.has(key) || (row ? [...row.keys].some(k => downSet.has(k)) : false);
    const listKnown = (state.members || []).length > 0;
    const offList = listKnown && !row;
    const baseName = row ? row.name : prettyFallbackName(key);
    const label = (isDown || offList) ? `${baseName} · unavailable` : baseName;
    const efforts = (!isDown && row && row.efforts) ? row.efforts : [];
    const eff = efforts.length ? (efforts.includes(state.effort) ? state.effort : (row.best.default_effort && efforts.includes(row.best.default_effort) ? row.best.default_effort : efforts[0])) : "";
    return { auto: false, custom: false, label, brand: row ? row.brand : brandOf(baseName, key), efforts, effort: eff, down: isDown, offList, row };
  }

  // ---------------- Data sync ----------------
  async function load(force = false) {
    if (typeof bapi().LiveModels !== "function") return state;
    loading = true;
    syncChips();
    try {
      const res = await bapi().LiveModels(!!force);
      if (res && typeof res === "object") state = res;
    } catch (e) {}
    loading = false;
    syncChips();
    if (modalBg) paintSheet();
    return state;
  }

  async function pickModel(key, effort = "") {
    effortOpen = false;
    if (typeof bapi().SetModelPick === "function") {
      try {
        const res = await bapi().SetModelPick(key || "", effort || "");
        if (res && typeof res === "object") state = res;
      } catch (e) {}
    } else {
      state.pick = key || "";
      state.effort = effort || "";
      state.mode = "cloud";
    }
    if (window.CloudModels && CloudModels.load) CloudModels.load();
    syncChips();
    if (modalBg) paintSheet();
  }

  // ---------------- ComposerTopRow (integrated inside Chat .inbox & Bot threads) ----------------
  function mountTopRow(inbox, isBot = false) {
    if (!inbox) return null;
    let bar = inbox.querySelector(".mp-toprow");
    if (!bar) {
      bar = h("div", "mp-toprow" + (isBot ? " is-bot" : ""));
      if (isBot) {
        inbox.prepend(bar);
      } else {
        const before = inbox.querySelector("#quote") || inbox.querySelector("#attach") || inbox.querySelector(".irow");
        if (before) inbox.insertBefore(bar, before); else inbox.prepend(bar);
      }
    }
    renderTopRow(bar);
    inbox.classList.add("has-mprow");
    return bar;
  }

  function renderTopRow(bar) {
    if (!bar) return;
    const info = currentChoiceInfo();
    const mMeta = info.brand && MAKER_META[info.brand];
    const mIcon = info.custom
      ? Lucide.svg("key", "i sm")
      : info.auto
        ? Lucide.svg("sparkles", "i sm")
        : mMeta && mMeta.icon
          ? `<span class="mp-minidisc mp-mini-img" style="--mt:${mMeta.tint}">${makerLogoImg(mMeta, 14)}</span>`
          : mMeta
            ? `<span class="mp-minidisc" style="--mt:${mMeta.tint}">${esc(mMeta.short)}</span>`
            : Lucide.svg("cpu", "i sm");
    const capEff = s => s ? s[0].toUpperCase() + s.slice(1) : "";
    const showEffort = !info.auto && !info.custom && info.efforts.length > 0 && info.effort;
    const liveCount = buildRows(state.members).length;

    bar.innerHTML = `
      ${effortOpen && showEffort ? `<div class="mp-efpop">
        <div class="mp-efhd">Effort</div>
        ${info.efforts.map(ef => `<button type="button" class="mp-efopt${ef === info.effort ? " on" : ""}" data-ef="${esc(ef)}"><span>${esc(capEff(ef))}</span>${ef === info.effort ? Lucide.svg("check", "i sm") : ""}</button>`).join("")}
      </div>` : ""}
      <div class="mp-trline">
        <div class="mp-trleft">
          <button type="button" class="mp-chip mp-mchip${info.down || info.offList ? " warn" : ""}" title="Choose model (${esc(info.label)})">
            <span class="mp-cico">${mIcon}</span>
            <span class="mp-clbl">${esc(info.label)}</span>
            ${Lucide.svg("chevron-down", "i xs")}
          </button>
        </div>
        ${showEffort ? `<div class="mp-trmid">
          <button type="button" class="mp-chip mp-echip${effortOpen ? " open" : ""}" title="Reasoning effort: ${esc(capEff(info.effort))}">
            <span class="mp-cico">${Lucide.svg("brain", "i sm")}</span>
            <span class="mp-clbl">${esc(capEff(info.effort))}</span>
            ${Lucide.svg(effortOpen ? "chevron-up" : "chevron-down", "i xs")}
          </button>
        </div>` : ""}
        <div class="mp-trright">
          ${info.custom ? `<button type="button" class="mp-chip mp-modechip" title="Using Custom providers · click to switch"><span>Custom</span></button>`
            : liveCount > 0 ? `<span class="mp-livecnt" title="${liveCount} healthy models ready on gateway"><i class="mp-ldot"></i>${liveCount} models live</span>` : ""}
        </div>
      </div>
    `;

    $(".mp-mchip", bar).onclick = e => { e.stopPropagation(); effortOpen = false; open(); };
    const ec = $(".mp-echip", bar);
    if (ec) ec.onclick = e => { e.stopPropagation(); effortOpen = !effortOpen; syncChips(); };
    const mc = $(".mp-modechip", bar);
    if (mc) mc.onclick = e => { e.stopPropagation(); open(); };
    $$(".mp-efopt", bar).forEach(btn => btn.onclick = e => {
      e.stopPropagation();
      pickModel(state.pick, btn.dataset.ef);
    });
  }

  function syncChips() {
    const chatInbox = document.querySelector("#composer .inbox");
    if (chatInbox) mountTopRow(chatInbox, false);
    const botComp = document.querySelector(".bot-tcomp");
    if (botComp) {
      let wrap = botComp.querySelector(".mp-toprow");
      if (!wrap) {
        wrap = h("div", "mp-toprow is-bot");
        botComp.prepend(wrap);
      }
      renderTopRow(wrap);
    }
    // Keep top bar #routeText synced too.
    const rt = document.getElementById("routeText");
    if (rt && state.mode !== "custom") {
      const info = currentChoiceInfo();
      rt.textContent = info.auto ? (BrandName.NAME + " Cloud") : info.label;
    }
  }

  // ---------------- Full Argus Mobile ModelSheet ----------------
  let sheetQuery = "";
  let sheetFilter = "all";

  function close() {
    if (modalBg) { modalBg.remove(); modalBg = null; }
  }

  function open() {
    sheetQuery = "";
    sheetFilter = "all";
    close();
    const bg = h("div", "mp-mbg");
    const dlg = h("div", "mp-dialog");
    bg.append(dlg);
    document.body.append(bg);
    modalBg = bg;
    // Close only on X or Esc (matching Argus Mobile 0.55.12 UI rule: accidental backdrop drags never dismiss it).
    const onEsc = e => {
      if (e.key === "Escape" && modalBg === bg) { close(); removeEventListener("keydown", onEsc); }
    };
    addEventListener("keydown", onEsc);
    paintSheet();
    load(true);
  }

  function paintSheet() {
    if (!modalBg) return;
    const dlg = modalBg.querySelector(".mp-dialog");
    if (!dlg) return;
    const rows = buildRows(state.members);
    const downSet = new Set(state.down || []);
    const info = currentChoiceInfo();
    const isAuto = !state.pick && state.mode !== "custom";
    const browsing = !sheetQuery.trim() && sheetFilter === "all";
    const sections = buildSections(rows, sheetFilter, sheetQuery, downSet);
    const recentRows = (state.recent || [])
      .map(k => rows.find(r => r.keys.has(k)))
      .filter((r, i, arr) => r && arr.indexOf(r) === i && ![...r.keys].some(k => downSet.has(k)))
      .slice(0, 2);

    const prevFocus = document.activeElement && document.activeElement.classList.contains("mp-search") ? document.activeElement.selectionStart : null;

    dlg.innerHTML = `
      <div class="mp-grid">
        <div class="mp-left">
          <div class="mp-hd">
            <h3>Model</h3>
            <div class="mp-hdacts">
              <button type="button" class="mp-ibtn${loading ? " spin" : ""}" data-a="refresh" title="Refresh live models from gateway" aria-label="Refresh">${Lucide.svg("refresh-cw", "i sm")}</button>
              <button type="button" class="mp-ibtn" data-a="close" title="Close (Esc)" aria-label="Close">${Lucide.svg("x", "i sm")}</button>
            </div>
          </div>
          <div class="mp-sbox">
            ${Lucide.svg("search", "i sm")}
            <input type="text" class="mp-search" placeholder="Search models…" value="${esc(sheetQuery)}" aria-label="Search models">
            ${sheetQuery ? `<button type="button" class="mp-sclear" aria-label="Clear search">${Lucide.svg("x", "i xs")}</button>` : ""}
          </div>
          <div class="mp-filters" role="tablist" aria-label="Filter models">
            ${FILTERS.map(f => `<button type="button" role="tab" aria-selected="${sheetFilter === f.id}" class="mp-fchip${sheetFilter === f.id ? " on" : ""}" data-f="${f.id}">${f.icon ? Lucide.svg(f.icon, "i xs") : ""}<span>${esc(f.label)}</span></button>`).join("")}
          </div>

          <button type="button" class="mp-auto${isAuto ? " on" : ""}">
            <span class="mp-auto-ico">${Lucide.svg("sparkles", "i")}</span>
            <span class="mp-auto-txt"><b>Auto</b><span>Picks the fastest healthy model</span></span>
            <span class="mp-tick${isAuto ? " on" : ""}">${isAuto ? Lucide.svg("check", "i xs") : ""}</span>
          </button>

          ${(info.down || info.offList) && !isAuto && !info.custom ? `
            <button type="button" class="mp-warn">
              ${Lucide.svg("triangle-alert", "i sm")}
              <span><b>${esc(info.label.replace(/ · unavailable$/, ""))}</b> — ${info.down ? "didn't answer lately, so messages go Auto until it's healthy." : "not on the live list right now."} Click to stay on Auto.</span>
            </button>` : ""}

          ${browsing && recentRows.length ? `
            <div class="mp-rhead">${Lucide.svg("history", "i xs")}<span>Recent</span></div>
            <div class="mp-recents">
              ${recentRows.map(r => {
                const sp = speedText(r.best.latency_ms);
                const tn = toneOf(r, false);
                return `<button type="button" class="mp-rcard" data-key="${esc(r.best.key)}">
                  ${makerDiscHtml(r.brand, r.tools, 30)}
                  <span class="mp-rname">${formatNameHtml(r.name)}</span>
                  <span class="mp-st ${tn}"><i class="mp-sdot"></i>${sp ? `<span>${esc(sp)}</span>` : ""}</span>
                </button>`;
              }).join("")}
            </div>` : ""}

          <div class="mp-lfoot">
            <button type="button" class="btn ghost xs mp-custlink">${Lucide.svg("key", "i sm")}<span>Custom providers &amp; keys…</span></button>
          </div>
        </div>

        <div class="mp-right">
          ${renderCatalogHtml(sections, rows.length, info.row)}
        </div>
      </div>
    `;

    $('[data-a="close"]', dlg).onclick = close;
    $('[data-a="refresh"]', dlg).onclick = () => load(true);
    const sInp = $(".mp-search", dlg);
    sInp.addEventListener("input", () => { sheetQuery = sInp.value; paintCatalogOnly(); });
    if (prevFocus !== null) { sInp.focus(); sInp.setSelectionRange(prevFocus, prevFocus); }
    const sc = $(".mp-sclear", dlg);
    if (sc) sc.onclick = () => { sheetQuery = ""; paintSheet(); $(".mp-search", dlg)?.focus(); };

    $$(".mp-fchip", dlg).forEach(b => b.onclick = () => { sheetFilter = b.dataset.f; paintSheet(); });
    $(".mp-auto", dlg).onclick = async () => { await pickModel("", ""); close(); };
    const wb = $(".mp-warn", dlg);
    if (wb) wb.onclick = async () => { await pickModel("", ""); close(); };
    $$(".mp-rcard", dlg).forEach(b => b.onclick = async () => { await pickModel(b.dataset.key, state.effort); close(); });
    $(".mp-custlink", dlg).onclick = () => { close(); if (typeof show === "function") show("settings", "models"); };
    wireCatalogClicks(dlg);
  }

  function renderCatalogHtml(sections, totalRows, pickedRow) {
    if (loading && !totalRows) {
      return `<div class="mp-empty">${Lucide.svg("loader", "i")}<span>Loading live models from gateway…</span></div>`;
    }
    if (!totalRows) {
      const msg = !state.signed_in
        ? `Sign in to your ${BrandName.NAME} account to load live models. Auto still works.`
        : state.error
          ? `Couldn't load live models (${state.error}). Auto still works.`
          : "No healthy models listed yet. Auto still works.";
      return `<div class="mp-empty"><span>${esc(msg)}</span></div>`;
    }
    if (!sections.length) {
      const msg = sheetQuery.trim()
        ? `No model matches “${sheetQuery.trim()}”.`
        : `No ${sheetFilter} models right now.`;
      return `<div class="mp-empty"><span>${esc(msg)}</span></div>`;
    }
    return sections.map(sec => {
      const meta = sec.brand && MAKER_META[sec.brand];
      const hdrBadge = meta && meta.icon
        ? makerLogoImg(meta, 15)
        : meta
          ? `<span class="mp-hbadge" style="--mt:${meta.tint}">${esc(meta.short)}</span>`
          : Lucide.svg("cpu", "i xs");
      const itemsHtml = sec.items.map(it => {
        const r = it.row;
        const on = !!(pickedRow && r.name === pickedRow.name && state.mode !== "custom");
        const sp = it.down ? "Failing" : speedText(r.best.latency_ms);
        return `<button type="button" class="mp-row${on ? " on" : ""}${it.down ? " down" : ""}" data-key="${esc(r.best.key)}">
          ${makerDiscHtml(r.brand, r.tools, 36)}
          <span class="mp-rtitle">${formatNameHtml(r.name)}</span>
          <span class="mp-caps">
            ${r.tools ? `<span title="Supports tools">${Lucide.svg("wrench", "i xs")}</span>` : ""}
            ${r.vision ? `<span title="Supports vision / images">${Lucide.svg("eye", "i xs")}</span>` : ""}
            ${r.efforts && r.efforts.length ? `<span title="Reasoning effort control">${Lucide.svg("brain", "i xs")}</span>` : ""}
          </span>
          <span class="mp-st ${it.tone}"><i class="mp-sdot"></i>${sp ? `<span>${esc(sp)}</span>` : ""}</span>
          <span class="mp-tick${on ? " on" : ""}">${on ? Lucide.svg("check", "i xs") : ""}</span>
        </button>`;
      }).join("");
      return `<div class="mp-sec">
        <div class="mp-sechd"><span class="mp-seclogo">${hdrBadge}</span><span class="mp-sectitle">${esc(sec.title)}</span><span class="mp-seccnt">${sec.items.length}</span></div>
        <div class="mp-secrows">${itemsHtml}</div>
      </div>`;
    }).join("");
  }

  function paintCatalogOnly() {
    if (!modalBg) return;
    const right = modalBg.querySelector(".mp-right");
    if (!right) return;
    const rows = buildRows(state.members);
    const downSet = new Set(state.down || []);
    const info = currentChoiceInfo();
    const sections = buildSections(rows, sheetFilter, sheetQuery, downSet);
    right.innerHTML = renderCatalogHtml(sections, rows.length, info.row);
    wireCatalogClicks(modalBg);
  }

  function wireCatalogClicks(root) {
    $$(".mp-row", root).forEach(b => b.onclick = async () => {
      await pickModel(b.dataset.key, state.effort);
      close();
    });
  }

  // Observe #view direct children so Chat & Bot composers automatically receive ComposerTopRow.
  function install() {
    // Wire modelPopover (from + menu / Avatar menu / #route button) to open our Argus Mobile ModelSheet!
    window.modelPopover = () => open();

    const v = document.getElementById("view");
    let raf = 0;
    const schedule = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; syncChips(); }); };
    if (v && typeof MutationObserver === "function") {
      new MutationObserver(schedule).observe(v, { childList: true });
    }
    document.addEventListener("click", () => { if (effortOpen) { effortOpen = false; syncChips(); } });
    if (typeof on === "function") {
      on("account", () => load(true));
      on("model", () => load(false));
    }
    // Initial sync + background live fetch once Wails is ready.
    setTimeout(() => { syncChips(); load(false); }, 350);
  }

  install();
  return { open, close, load, pickModel, syncChips, buildRows, buildSections, brandOf, get state() { return state; } };
})();
window.ModelPicker = ModelPicker;
