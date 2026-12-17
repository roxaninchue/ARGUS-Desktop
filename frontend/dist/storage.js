// storage.js: Doctor › Storage. What Argus keeps on disk, biggest first, and a safe way to give it back
// (storage_app.go). Removing asks twice on the same button: "Remove" → "Remove 5.1 GB?".
window.ArgusStorage = (function () {
  "use strict";
  const api = () => (window.go && window.go.main && window.go.main.App) || {};
  const esc = s => String(s == null ? "" : s).replace(/[&<>"']/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  function size(b) {
    b = +b || 0;
    if (b < 1024) return b + " B";
    const u = ["KB", "MB", "GB", "TB"]; let i = -1;
    do { b /= 1024; i++; } while (b >= 1024 && i < u.length - 1);
    return (b >= 100 || i === 0 ? Math.round(b) : b.toFixed(1)) + " " + u[i];
  }
  function ago(ms) {
    if (!ms) return "";
    const d = Math.floor((Date.now() - ms) / 864e5);
    if (d <= 0) return "used today";
    if (d === 1) return "used yesterday";
    if (d < 14) return `used ${d} days ago`;
    if (d < 60) return `unused for ${d} days`;
    return "unused since " + new Date(ms).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
  }
  const STALE = 14 * 864e5;
  function el(tag, cls, html) { const e = document.createElement(tag); if (cls) e.className = cls; if (html != null) e.innerHTML = html; return e; }

  function confirmBtn(label, ask, run) {
    const b = el("button", "btn line sm st-btn", label); let armed = 0;
    b.onclick = async ev => {
      ev.stopPropagation();
      if (!armed) { armed = setTimeout(() => { armed = 0; b.textContent = label; b.classList.remove("armed"); }, 4000); b.textContent = ask; b.classList.add("armed"); return; }
      clearTimeout(armed); armed = 0; b.disabled = true; b.textContent = "Removing…";
      try { await run(); } finally { b.disabled = false; }
    };
    return b;
  }

  function mount(col) {
    const box = el("section", "st-box");
    box.innerHTML = `<div class="st-head"><div><div class="st-title">Storage</div><div class="st-sub">What ${esc((window.BrandName && BrandName.NAME) || "Argus")} keeps on this PC</div></div></div>
      <div class="st-sum"><div class="st-total">…</div><div class="st-bar"></div><div class="st-note"></div></div><div class="rows st-rows"><div class="empty">Measuring…</div></div>`;
    const head = box.querySelector(".st-head"), rows = box.querySelector(".st-rows");
    const refresh = el("button", "btn ghost sm", "Refresh"); head.append(refresh);
    col.append(box);
    const draw = async fresh => {
      let rep;
      try { rep = await api().StorageReport(!!fresh); } catch (e) { rows.innerHTML = `<div class="empty">Couldn't measure storage: ${esc(e)}</div>`; return; }
      if (!rep) return;
      const items = rep.items || [];
      box.querySelector(".st-total").innerHTML = `<b>${size(rep.total)}</b> in ${(rep.files || 0).toLocaleString()} files`;
      const bar = box.querySelector(".st-bar"); bar.innerHTML = "";
      const tot = Math.max(1, rep.total);
      items.filter(i => i.bytes / tot > 0.005).forEach(i => {
        const seg = el("i", "st-seg k-" + i.kind + (i.kind === "instance" && i.last_used && Date.now() - i.last_used >= STALE && i.removable ? " stale" : ""));
        seg.style.flexGrow = String(i.bytes); seg.title = `${i.name}: ${size(i.bytes)}`; bar.append(seg);
      });
      box.querySelector(".st-note").textContent = rep.stale > 0 ? `${size(rep.stale)} is in computers you haven't used for two weeks or more.` : "Nothing here has gone unused for long.";
      rows.innerHTML = "";
      items.forEach(i => {
        const stale = i.kind === "instance" && i.removable && i.last_used && Date.now() - i.last_used >= STALE;
        const what = i.kind === "instance" ? [i.distro || "Linux computer", i.state === "frozen" ? "frozen" : i.state, ago(i.last_used)].filter(Boolean).join(" · ")
          : i.kind === "checkpoints" ? `${(i.files || 0).toLocaleString()} files · restore points before commands ran` : (i.why || "");
        const r = el("div", "r st-row" + (stale ? " stale" : ""), `<span class="st-dot k-${esc(i.kind)}"></span><div class="main"><div class="t">${esc(i.name)}${stale ? ' <span class="pill st-pill">Unused</span>' : ""}</div><div class="s">${esc(what)}</div></div><div class="st-size">${size(i.bytes)}</div>`);
        const acts = el("div", "acts");
        if (i.kind === "instance" && i.removable) acts.append(confirmBtn("Remove", `Remove ${size(i.bytes)}?`, async () => { const res = await api().StorageRemoveInstance(i.id); if (res && res.error) alert(res.error); draw(true); }));
        else if (i.kind === "instance" && i.why) acts.append(el("span", "st-why", esc(i.why)));
        if (i.kind === "checkpoints" && i.bytes > 0) acts.append(confirmBtn("Keep newest 5", "Trim old ones?", async () => { await api().StoragePruneCheckpoints(5); draw(true); }));
        r.append(acts); rows.append(r);
      });
      if (!items.length) rows.innerHTML = `<div class="empty">Nothing stored yet.</div>`;
    };
    refresh.onclick = () => { rows.innerHTML = `<div class="empty">Measuring…</div>`; draw(true); };
    draw(false);
    return { draw };
  }
  return { mount, size, ago };
})();
