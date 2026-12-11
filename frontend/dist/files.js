// Inbuilt File Manager + frosted-glass File/Folder Picker modal (files.js).
// Replaces native OS dialogs (PickFolder / ChooseFolder / AttachPick) and adds a full "Files" tab
// over Argus's liquid glass + seasonal canvas. Uses FileIcons for real type-based icons.
const FileManager = (() => {
  const IMAGE_EXTS = new Set(["png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "ico", "avif", "heic", "tif", "tiff"]);
  let lastDir = "";
  let viewMode = localStorage.getItem("argus.fm.view") || "list"; // "list" | "grid"
  let showHidden = localStorage.getItem("argus.fm.hidden") === "1";

  const hasBackend = () => !!(window.go && window.go.main && window.go.main.App && typeof window.go.main.App.FMList === "function");
  const fmtBytes = n => {
    if (n == null || n < 0) return "";
    if (n < 1024) return n + " B";
    if (n < 1048576) return (n / 1024).toFixed(n < 10240 ? 1 : 0) + " KB";
    if (n < 1073741824) return (n / 1048576).toFixed(1) + " MB";
    return (n / 1073741824).toFixed(2) + " GB";
  };
  const typeLabel = e => {
    if (e.is_dir) return "Folder";
    if (!e.ext) return "File";
    return e.ext.toUpperCase();
  };
  const FM_IC = {
    home: '<path d="M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"/><path d="M3 10a2 2 0 0 1 .709-1.528l7-5.999a2 2 0 0 1 2.582 0l7 5.999A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>',
    "file-text": '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M10 9H8M16 13H8M16 17H8"/>',
    "hard-drive": '<line x1="22" x2="2" y1="12" y2="12"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/><line x1="6" x2="6.01" y1="16" y2="16"/><line x1="10" x2="10.01" y1="16" y2="16"/>',
    "folder-plus": '<path d="M12 10v6M9 13h6"/><path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
    list: '<path d="M3 12h.01M3 18h.01M3 6h.01M8 12h13M8 18h13M8 6h13"/>',
    "folder-open": '<path d="m6 14 1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2"/>',
  };
  const ic = (name, cls = "i sm") => {
    if (FM_IC[name]) return `<svg class="${cls} lc" viewBox="0 0 24 24" aria-hidden="true">${FM_IC[name]}</svg>`;
    return window.Lucide && Lucide.svg ? Lucide.svg(name, cls) : "";
  };
  const placeIcon = name => {
    const map = {
      home: "home", monitor: "monitor", doc: "file-text", download: "download",
      folder: "folder", image: "image", audio: "music", video: "film", drive: "hard-drive",
    };
    return ic(map[name] || "folder", "i sm");
  };

  // Shared browser core used by both the full Files tab and the Picker modal.
  function buildBrowser(opts = {}) {
    const mode = opts.mode || "manager"; // "manager" | "folder" | "file" | "image"
    const isPicker = mode !== "manager";
    const isFolderPick = mode === "folder";
    const isImagePick = mode === "image";
    const multi = !!opts.multiple;

    const st = {
      dir: opts.startDir || lastDir || (S && S.prefs && S.prefs.folder) || "",
      listing: null,
      places: [],
      hist: [],
      histIdx: -1,
      selected: new Map(), // path -> entry
      primary: null,       // entry shown in preview
      filter: "",
      imagesOnly: isImagePick,
      sortBy: "name",      // "name" | "mod" | "size"
      sortAsc: true,
      editingPath: false,
      makingDir: false,
      renaming: false,
      confirmDel: false,
      previewSeq: 0,
      loadSeq: 0,
      changes: null,       // FMChangesResult for current dir
      statusMap: new Map(), // fullPath -> FMChangeFile
      changesMode: false,  // true when viewing "Changes" diff review in Files tab
      prevTab: "preview",  // "preview" | "diff"
    };

    const root = h("div", "fm-shell" + (isPicker ? " fm-modal-body" : "") + (isFolderPick ? " fm-noprev" : ""));
    root.innerHTML = `
      <aside class="fm-side">
        <div class="fm-sgrp" data-g="git" style="display:none">
          <div class="label fm-slbl">Git</div>
          <div class="fm-slist"></div>
        </div>
        <div class="fm-sgrp" data-g="place">
          <div class="label fm-slbl">Places</div>
          <div class="fm-slist"></div>
        </div>
        <div class="fm-sgrp" data-g="project" style="display:none">
          <div class="label fm-slbl">Projects</div>
          <div class="fm-slist"></div>
        </div>
      </aside>
      <section class="fm-center">
        <div class="fm-bar">
          <div class="fm-nav">
            <button type="button" class="btn ghost icon fm-back" title="Back" aria-label="Back">${ic("chevron-left")}</button>
            <button type="button" class="btn ghost icon fm-fwd" title="Forward" aria-label="Forward">${ic("chevron-right")}</button>
            <button type="button" class="btn ghost icon fm-up" title="Up one folder" aria-label="Up">${ic("arrow-up")}</button>
          </div>
          <div class="fm-pathwrap">
            <div class="fm-crumbs"></div>
            <form class="fm-pathform" style="display:none"><input class="field fm-pathin" placeholder="Type a path (e.g. ~/Projects)" aria-label="Folder path"></form>
            <button type="button" class="btn ghost icon fm-editpath" title="Type a path (Ctrl+L)" aria-label="Edit path">${ic("pencil")}</button>
          </div>
          <div class="fm-tools">
            <div class="fm-searchwrap">
              ${ic("search")}
              <input class="fm-search" placeholder="Filter…" aria-label="Filter files">
            </div>
            <button type="button" class="btn ghost icon fm-newdir" title="New folder" aria-label="New folder">${ic("folder-plus")}</button>
            <button type="button" class="btn ghost icon fm-viewbtn" title="Toggle List / Grid" aria-label="Toggle view"></button>
            <button type="button" class="btn ghost icon fm-hidbtn" title="Show hidden files" aria-label="Show hidden files">${ic("eye")}</button>
          </div>
        </div>
        <div class="fm-subbar">
          ${isImagePick ? `<label class="fm-imgonly"><input type="checkbox" checked><span>Images only</span></label>` : ""}
          <span class="fm-count sub"></span>
          <span class="grow"></span>
          <div class="seg fm-sort">
            <button type="button" data-s="name" class="on">Name</button>
            <button type="button" data-s="mod">Modified</button>
            <button type="button" data-s="size">Size</button>
          </div>
        </div>
        <div class="fm-newrow" style="display:none">
          <form class="fm-newform">
            ${FileIcons.svg("", true)}
            <input class="field fm-newin" placeholder="New folder name">
            <button type="submit" class="btn accent xs">Create</button>
            <button type="button" class="btn ghost xs fm-newcancel">Cancel</button>
          </form>
        </div>
        <div class="fm-cols" role="row">
          <button type="button" class="fc-name" data-s="name" role="columnheader">Name</button>
          <button type="button" class="fc-size" data-s="size" role="columnheader">Size</button>
          <button type="button" class="fc-type" data-s="type" role="columnheader">Type</button>
          <button type="button" class="fc-mod" data-s="mod" role="columnheader">Modified</button>
        </div>
        <div class="fm-list" tabindex="0" role="listbox" aria-label="Files" aria-multiselectable="${multi ? "true" : "false"}"></div>
        <div class="fm-chgview" style="display:none"></div>
        <div class="fm-err" style="display:none"></div>
        <div class="fm-pacts fm-narrowacts" style="display:none"></div>
      </section>
      <aside class="fm-prev">
        <div class="fm-prev-empty">
          ${FileIcons.svg("", true)}
          <div class="fm-pe-t">Select a file or folder</div>
          <div class="fm-pe-s">Double-click a folder to open it, or preview files right here.</div>
        </div>
        <div class="fm-prev-body" style="display:none"></div>
      </aside>
    `;

    const backBtn = $(".fm-back", root), fwdBtn = $(".fm-fwd", root), upBtn = $(".fm-up", root);
    const crumbsEl = $(".fm-crumbs", root), pathForm = $(".fm-pathform", root), pathIn = $(".fm-pathin", root), editPathBtn = $(".fm-editpath", root);
    const searchIn = $(".fm-search", root), newDirBtn = $(".fm-newdir", root), viewBtn = $(".fm-viewbtn", root), hidBtn = $(".fm-hidbtn", root);
    const newRow = $(".fm-newrow", root), newForm = $(".fm-newform", root), newIn = $(".fm-newin", root);
    const colsEl = $(".fm-cols", root), listEl = $(".fm-list", root), chgView = $(".fm-chgview", root), errEl = $(".fm-err", root), countEl = $(".fm-count", root);
    const subBar = $(".fm-subbar", root);
    const prevEmpty = $(".fm-prev-empty", root), prevBody = $(".fm-prev-body", root);

    function syncToolbar() {
      backBtn.disabled = st.histIdx <= 0;
      fwdBtn.disabled = st.histIdx < 0 || st.histIdx >= st.hist.length - 1;
      upBtn.disabled = !(st.listing && st.listing.parent);
      viewBtn.innerHTML = ic(viewMode === "grid" ? "list" : "layout-grid");
      viewBtn.title = viewMode === "grid" ? "Switch to list view" : "Switch to grid view";
      hidBtn.classList.toggle("on", showHidden);
      hidBtn.title = showHidden ? "Hide dotfiles" : "Show hidden files";
      colsEl.style.display = !st.changesMode && viewMode === "list" ? "" : "none";
      subBar.style.display = st.changesMode ? "none" : "";
      listEl.style.display = st.changesMode ? "none" : "";
      chgView.style.display = st.changesMode ? "" : "none";
      root.classList.toggle("fm-noprev", isFolderPick || st.changesMode);
      listEl.classList.toggle("grid", viewMode === "grid");
      // QA-polish: the active sort shows its direction, in the toggle and on the column header.
      const upward = (st.sortBy === "name" || st.sortBy === "type") ? st.sortAsc : !st.sortAsc;
      const dirText = { name: upward ? "A to Z" : "Z to A", type: upward ? "A to Z" : "Z to A", mod: upward ? "oldest first" : "newest first", size: upward ? "smallest first" : "largest first" }[st.sortBy];
      $$(".fm-sort button", root).forEach(b => {
        const on = b.dataset.s === st.sortBy;
        b.classList.toggle("on", on); b.dataset.dir = on ? (upward ? "up" : "down") : "";
        b.title = on ? `Sorted by ${b.textContent.trim().toLowerCase()}, ${dirText}. Click to reverse.` : `Sort by ${b.textContent.trim().toLowerCase()}`;
      });
      $$(".fm-cols [data-s]", root).forEach(c => {
        const on = c.dataset.s === st.sortBy;
        c.classList.toggle("on", on); c.dataset.dir = on ? (upward ? "up" : "down") : "";
        c.setAttribute("aria-sort", on ? (upward ? "ascending" : "descending") : "none");
      });
    }

    function notifySelection() {
      if (opts.onChange) opts.onChange({
        dir: st.listing ? st.listing.path : st.dir,
        selected: [...st.selected.values()],
        primary: st.primary,
      });
    }

    async function loadPlaces() {
      try { st.places = await API().FMPlaces() || []; } catch (e) { st.places = []; }
      paintPlaces();
    }

    function paintGitPlace() {
      const grp = $('.fm-sgrp[data-g="git"]', root);
      if (!grp || isPicker) return;
      const box = $(".fm-slist", grp);
      const ch = st.changes;
      if (!ch || !ch.is_repo) { grp.style.display = "none"; return; }
      grp.style.display = "";
      box.innerHTML = "";
      const n = (ch.files || []).length;
      const b = h("button", "fm-place fm-chgbtn" + (st.changesMode ? " on" : ""),
        `<svg class="i sm lc" viewBox="0 0 24 24" aria-hidden="true"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M9 10h6M12 7v6M9 17h6"/></svg><span>Changes</span><span class="fm-chgcnt">${n}</span>`);
      b.type = "button";
      b.title = `${ch.branch || "git"} · ${n} file${n === 1 ? "" : "s"} changed (+${ch.total_added || 0} -${ch.total_removed || 0})`;
      b.onclick = () => { st.changesMode = !st.changesMode; paintGitPlace(); paintPlaces(); paintChangesView(); syncToolbar(); };
      box.append(b);
    }

    function paintChangesView() {
      if (!st.changesMode) return;
      chgView.innerHTML = "";
      const ch = st.changes;
      const n = ch && ch.files ? ch.files.length : 0;
      const hd = h("div", "fm-chghd", `
        <span class="fm-chgt">File changes</span>
        ${ch && ch.branch ? `<span class="pill">${esc(ch.branch)}</span>` : ""}
        <span class="diff-stats">${ch && ch.total_added ? `<span class="da">+${ch.total_added}</span>` : ""}${ch && ch.total_removed ? `<span class="dd">-${ch.total_removed}</span>` : ""}</span>
        <span class="grow"></span>
        <button type="button" class="btn ghost icon fm-chgref" title="Refresh changes" aria-label="Refresh changes">${ic("refresh-cw")}</button>
        <button type="button" class="btn line xs fm-chgback">${ic("arrow-left")}<span>Files</span></button>
      `);
      $(".fm-chgref", hd).onclick = () => loadChanges(st.dir);
      $(".fm-chgback", hd).onclick = () => { st.changesMode = false; paintGitPlace(); paintPlaces(); syncToolbar(); };
      chgView.append(hd);
      const list = h("div", "diff-dlist");
      if (window.Changes) Changes.renderDiffList(list, ch);
      chgView.append(list);
    }

    async function loadChanges(dir) {
      if (isPicker || !API().FMChanges) return;
      try {
        const ch = await API().FMChanges(dir || st.dir || "");
        st.changes = ch;
        st.statusMap.clear();
        if (ch && ch.files) ch.files.forEach(f => st.statusMap.set(f.path, f));
        paintGitPlace();
        paintEntries();
        if (st.changesMode) paintChangesView();
      } catch (e) {}
    }

    function paintPlaces() {
      const cur = st.listing ? st.listing.path : st.dir;
      const pBox = $('.fm-sgrp[data-g="place"] .fm-slist', root);
      const prGrp = $('.fm-sgrp[data-g="project"]', root);
      const prBox = $(".fm-slist", prGrp);
      pBox.innerHTML = ""; prBox.innerHTML = "";
      let prCount = 0;
      st.places.forEach(pl => {
        const b = h("button", "fm-place" + (!st.changesMode && cur === pl.path ? " on" : ""), `${placeIcon(pl.icon)}<span>${esc(pl.name)}</span>`);
        b.type = "button"; b.title = pl.path;
        b.onclick = () => { st.changesMode = false; navigate(pl.path); };
        if (pl.kind === "project") { prBox.append(b); prCount++; } else pBox.append(b);
      });
      prGrp.style.display = prCount ? "" : "none";
    }

    async function navigate(dir, push = true) {
      const seq = ++st.loadSeq;
      const hadFocus = root.contains(document.activeElement);
      st.renaming = false; st.confirmDel = false; st.changesMode = false;
      let res;
      try { res = await API().FMList(dir || "", showHidden); }
      catch (err) { res = { path: st.dir, parent: st.listing && st.listing.parent, crumbs: st.listing && st.listing.crumbs, entries: [], error: String(err) }; }
      if (seq !== st.loadSeq || !root.isConnected) return;
      st.listing = res;
      if (res && res.path) {
        st.dir = res.path;
        lastDir = res.path;
        if (push) {
          if (st.hist[st.histIdx] !== res.path) {
            st.hist = st.hist.slice(0, st.histIdx + 1);
            st.hist.push(res.path);
            st.histIdx = st.hist.length - 1;
          }
        }
      }
      st.selected.clear(); st.primary = null; st.anchor = null;
      st.filter = ""; searchIn.value = "";
      setEditingPath(false);
      paintCrumbs(); paintPlaces(); paintEntries(); paintPreview(); syncToolbar(); notifySelection();
      // QA-polish: the list re-renders, so keep the keyboard in it (Enter, Backspace, Alt+arrows chain).
      if (hadFocus && !root.contains(document.activeElement)) listEl.focus({ preventScroll: true });
      loadChanges(st.dir);
    }

    function setEditingPath(on) {
      st.editingPath = on;
      crumbsEl.style.display = on ? "none" : "";
      pathForm.style.display = on ? "" : "none";
      if (on) {
        pathIn.value = (st.listing && st.listing.path) || st.dir || "";
        pathIn.focus(); pathIn.select();
      }
    }

    function paintCrumbs() {
      crumbsEl.innerHTML = "";
      const cs = (st.listing && st.listing.crumbs) || [];
      cs.forEach((c, i) => {
        if (i > 0 && cs[i - 1].name !== "/") crumbsEl.append(h("span", "fm-csep", "/"));
        const b = h("button", "fm-crumb" + (i === cs.length - 1 ? " cur" : ""), esc(c.name));
        b.type = "button"; b.title = c.path;
        b.onclick = () => navigate(c.path);
        crumbsEl.append(b);
      });
      crumbsEl.scrollLeft = crumbsEl.scrollWidth; crumbFade();
    }

    function visibleEntries() {
      let arr = (st.listing && st.listing.entries ? st.listing.entries : []).slice();
      if (isFolderPick) arr = arr.filter(e => e.is_dir);
      if (st.imagesOnly) arr = arr.filter(e => e.is_dir || IMAGE_EXTS.has((e.ext || "").toLowerCase()));
      const q = st.filter.trim().toLowerCase();
      if (q) arr = arr.filter(e => e.name.toLowerCase().includes(q));
      const mul = st.sortAsc ? 1 : -1;
      arr.sort((a, b) => {
        if (a.is_dir !== b.is_dir) return a.is_dir ? -1 : 1;
        if (st.sortBy === "mod") return (b.mod_unix - a.mod_unix) * mul;
        if (st.sortBy === "size") return (b.size - a.size) * mul;
        if (st.sortBy === "type") return ((a.ext || "").localeCompare(b.ext || "") || a.name.toLowerCase().localeCompare(b.name.toLowerCase())) * mul;
        return a.name.toLowerCase().localeCompare(b.name.toLowerCase()) * mul;
      });
      return arr;
    }

    function paintEntries() {
      listEl.innerHTML = "";
      if (st.listing && st.listing.error) {
        errEl.style.display = ""; errEl.textContent = "Couldn't open folder: " + st.listing.error;
        countEl.textContent = "";
        return;
      }
      errEl.style.display = "none";
      const arr = visibleEntries();
      const total = (st.listing && st.listing.entries ? st.listing.entries.length : 0);
      countEl.textContent = st.filter ? `${arr.length} of ${total} items` : `${arr.length} item${arr.length === 1 ? "" : "s"}`;
      if (!arr.length) {
        listEl.append(h("div", "empty", `<b>${st.filter ? "No matching items" : (isFolderPick ? "No subfolders here" : "This folder is empty")}</b><span>${st.filter ? "Try a different filter." : (isFolderPick ? "You can select this folder or create a new one." : "Create a new folder or pick another location.")}</span>`));
        return;
      }
      arr.forEach(e => {
        const sel = st.selected.has(e.path);
        const iconHtml = FileIcons.svg(e.name, e.is_dir);
        const ch = !isPicker ? st.statusMap.get(e.path) : null;
        const gst = ch && window.Changes ? (() => { const m = Changes.statusMeta(ch.status); return `<span class="fm-gst ${m.cls}" title="${m.title}">${m.label}</span>`; })() : "";
        const row = h("button", "fm-row" + (e.is_dir ? " is-dir" : "") + (sel ? " on" : "") + (e.hidden ? " is-hid" : ""),
          viewMode === "grid"
            ? `${iconHtml}<span class="fn" title="${esc(e.name)}">${esc(e.name)}</span><span class="fsub">${esc(e.is_dir ? "Folder" : fmtBytes(e.size))}</span>`
            : `${iconHtml}<span class="fnwrap"><span class="fn" title="${esc(e.name)}">${esc(e.name)}</span>${gst}</span><span class="fsize">${esc(e.is_dir ? "—" : fmtBytes(e.size))}</span><span class="ftype">${esc(typeLabel(e))}</span><span class="fmod">${esc(e.mod_text || "")}</span>`);
        row.type = "button"; row.dataset.path = e.path;
        row.setAttribute("role", "option"); row.setAttribute("aria-selected", sel ? "true" : "false");
        row.onclick = ev => {
          selectEntry(e, { toggle: multi && (ev.ctrlKey || ev.metaKey), range: multi && ev.shiftKey });
        };
        row.ondblclick = () => openEntry(e);
        listEl.append(row);
      });
    }

    // QA-polish: one selection path for mouse and keyboard (click, Ctrl/Cmd+click, Shift+click, arrows).
    function selectEntry(e, o = {}) {
      st.renaming = false; st.confirmDel = false;
      const arr = visibleEntries();
      if (o.range && st.anchor) {
        const a = arr.findIndex(x => x.path === st.anchor), b = arr.findIndex(x => x.path === e.path);
        if (a >= 0 && b >= 0) {
          if (!o.toggle) st.selected.clear();
          arr.slice(Math.min(a, b), Math.max(a, b) + 1).forEach(x => st.selected.set(x.path, x));
        }
      } else if (o.toggle) {
        if (st.selected.has(e.path)) st.selected.delete(e.path); else st.selected.set(e.path, e);
        st.anchor = e.path;
      } else {
        st.selected.clear(); st.selected.set(e.path, e); st.anchor = e.path;
      }
      st.primary = e;
      $$(".fm-row", listEl).forEach(r => {
        const on = st.selected.has(r.dataset.path);
        r.classList.toggle("on", on); r.setAttribute("aria-selected", on ? "true" : "false");
        if (r.dataset.path === e.path) { if (r.scrollIntoView) r.scrollIntoView({ block: "nearest" }); if (o.focus !== false && document.activeElement !== r) r.focus({ preventScroll: true }); }
      });
      paintPreview();
      notifySelection();
    }

    function openEntry(e) {
      if (!e) return;
      if (e.is_dir) { navigate(e.path); return; }
      if (isPicker && opts.onCommit) {
        st.selected.clear(); st.selected.set(e.path, e);
        opts.onCommit([e]);
      } else if (window.ArgusViewer) {
        // Dec 2026: files open in Argus's own viewer (viewer.js); ← and → walk this folder's files.
        ArgusViewer.open(e.path, { list: visibleEntries().filter(x => !x.is_dir).map(x => x.path) });
      } else if (API().FMOpen) {
        API().FMOpen(e.path);
      }
    }

    // The items an action works on: every selected item, or the one in the preview.
    const targets = e => st.selected.size > 1 ? [...st.selected.values()] : [e];

    async function paintPreview() {
      const e = st.primary;
      if (!e) {
        prevEmpty.style.display = ""; prevBody.style.display = "none";
        const nb = $(".fm-narrowacts", root); if (nb) { nb.innerHTML = ""; nb.style.display = "none"; }
        return;
      }
      prevEmpty.style.display = "none"; prevBody.style.display = "";
      const seq = ++st.previewSeq;
      const changed = !isPicker && !e.is_dir ? st.statusMap.get(e.path) : null;
      if (!changed) st.prevTab = "preview";
      prevBody.innerHTML = `
        <div class="fm-phead">
          ${FileIcons.svg(e.name, e.is_dir, "fm-picon")}
          <div class="fm-pmeta">
            <div class="fm-pname" title="${esc(e.name)}">${esc(e.name)}</div>
            <div class="fm-psub">${esc(typeLabel(e))}${!e.is_dir ? " · " + fmtBytes(e.size) : ""}${e.mod_text ? " · " + e.mod_text : ""}</div>
          </div>
        </div>
        ${changed ? `<div class="seg fm-pseg"><button type="button" data-t="preview" class="${st.prevTab === "preview" ? "on" : ""}">Preview</button><button type="button" data-t="diff" class="${st.prevTab === "diff" ? "on" : ""}">Diff${changed.added || changed.removed ? ` (+${changed.added} -${changed.removed})` : ""}</button></div>` : ""}
        <div class="fm-pstage"><div class="skel s1"></div><div class="skel s2"></div></div>
        <div class="fm-pacts"></div>
      `;
      if (changed) {
        $$(".fm-pseg button", prevBody).forEach(b => b.onclick = () => { st.prevTab = b.dataset.t; paintPreview(); });
      }
      paintPreviewActions(e);
      if (changed && st.prevTab === "diff" && window.Changes) {
        const stage = $(".fm-pstage", prevBody);
        stage.innerHTML = "";
        stage.classList.add("fm-pdiff");
        const card = Changes.renderCard(changed);
        const hd = $(".diff-hd", card); if (hd) hd.style.display = "none";
        stage.append(card);
        return;
      }
      let pv = null;
      try { pv = await API().FMPreview(e.path); } catch (err) { pv = { kind: "error", error: String(err) }; }
      if (seq !== st.previewSeq || !prevBody.isConnected) return;
      const stage = $(".fm-pstage", prevBody); if (!stage) return;
      if (!pv || pv.kind === "error") {
        stage.innerHTML = `<div class="fm-pnote">${esc((pv && pv.error) || "Preview unavailable.")}</div>`;
      } else if (pv.kind === "image" && pv.data_url) {
        stage.innerHTML = `<div class="fm-pimg"><img alt="${esc(e.name)}" src="${pv.data_url}"></div>`;
      } else if (pv.kind === "text") {
        stage.innerHTML = `<div class="fm-ptext"><pre>${esc(pv.text || "")}</pre>${pv.trunc ? `<div class="fm-ptrunc">Showing first 64 KB · ${pv.lines}+ lines</div>` : ""}</div>`;
      } else if (pv.kind === "folder") {
        stage.innerHTML = `<div class="fm-pfolder">${FileIcons.svg(e.name, true)}<span>${pv.items} item${pv.items === 1 ? "" : "s"} inside</span></div>`;
      } else {
        stage.innerHTML = `<div class="fm-pnote">Binary file · ${fmtBytes(e.size)}</div>`;
      }
    }

    function paintPreviewActions(e) {
      // QA-polish QP-12: when the window is too narrow for the preview pane, the actions move to a
      // bar under the list instead of disappearing with the pane.
      const narrow = $(".fm-narrowacts", root);
      const prevShown = getComputedStyle($(".fm-prev", root)).display !== "none";
      if (narrow) { narrow.innerHTML = ""; narrow.style.display = prevShown || isPicker || !e ? "none" : ""; }
      const box = prevShown ? $(".fm-pacts", prevBody) : narrow;
      if (!prevShown) { const pb = $(".fm-pacts", prevBody); if (pb) pb.innerHTML = ""; }
      if (!box) return;
      box.innerHTML = "";
      if (isPicker) {
        if (e.is_dir) {
          const openB = h("button", "btn line sm full", `${ic("folder-open")}<span>Open folder</span>`);
          openB.type = "button"; openB.onclick = () => navigate(e.path);
          box.append(openB);
        }
        return;
      }
      // Full File Manager actions
      if (st.renaming) {
        const rf = h("form", "fm-renform", `<input class="field fm-renin" value="${esc(e.name)}"><div class="fm-rbtns"><button type="submit" class="btn accent xs">Save</button><button type="button" class="btn ghost xs fm-rencancel">Cancel</button></div>`);
        rf.onsubmit = async ev => {
          ev.preventDefault();
          const nn = $(".fm-renin", rf).value.trim(); if (!nn) return;
          try {
            const to = await API().FMRename(e.path, nn);
            st.renaming = false;
            await navigate(st.dir, false);
            reselect(to);
          } catch (err) { toast(String(err)); }
        };
        const cancelRen = () => { st.renaming = false; paintPreviewActions(e); focusRow(e.path); };
        $(".fm-rencancel", rf).onclick = cancelRen;
        $(".fm-renin", rf).addEventListener("keydown", ev => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); cancelRen(); } });
        box.append(rf);
        // Like every desktop file manager: the name is selected, the extension is not.
        setTimeout(() => {
          const inp = $(".fm-renin", rf); if (!inp) return;
          inp.focus();
          const dot = e.is_dir ? -1 : e.name.lastIndexOf(".");
          inp.setSelectionRange(0, dot > 0 ? dot : e.name.length);
        }, 0);
        return;
      }
      if (st.confirmDel) {
        const items = targets(e);
        const what = items.length > 1 ? `${items.length} items` : `“${esc(items[0].name)}”`;
        const cf = h("div", "fm-delconf", `<div class="fm-delmsg">Move ${what} to the Trash?</div><div class="fm-rbtns"><button type="button" class="btn danger xs fm-delyes">Move to Trash</button><button type="button" class="btn ghost xs fm-delno">Cancel</button></div>`);
        $(".fm-delyes", cf).onclick = async () => {
          const failed = [];
          for (const it of items) {
            try { await API().FMDelete(it.path); } catch (err) { failed.push(`${it.name}: ${err}`); }
          }
          st.confirmDel = false;
          await navigate(st.dir, false);
          if (failed.length) toast(failed.length === items.length && items.length === 1 ? failed[0] : `Couldn't move ${failed.length} of ${items.length} to the Trash. ${failed[0]}`);
        };
        const cancelDel = () => { st.confirmDel = false; paintPreviewActions(e); focusRow(e.path); };
        $(".fm-delno", cf).onclick = cancelDel;
        cf.addEventListener("keydown", ev => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); cancelDel(); } });
        box.append(cf);
        setTimeout(() => { const no = $(".fm-delno", cf); if (no) no.focus(); }, 0);
        return;
      }

      const attB = h("button", "btn accent sm full", `${ic("paperclip")}<span>Attach to Chat</span>`);
      attB.type = "button";
      attB.onclick = async () => {
        const paths = [...st.selected.keys()];
        if (!paths.length) paths.push(e.path);
        const res = API().AttachPaths ? await API().AttachPaths(paths) : [];
        if (window.Shell) await Shell.go("chat"); else show("work");
        if (res && res.length && typeof addAttach === "function") addAttach(res);
      };
      box.append(attB);

      if (e.is_dir) {
        const openB = h("button", "btn line sm full", `${ic("folder-open")}<span>Open folder</span>`);
        openB.type = "button"; openB.onclick = () => navigate(e.path);
        const useB = h("button", "btn line sm full", `${ic("check")}<span>Set as working folder</span>`);
        useB.type = "button";
        useB.onclick = async () => {
          if (API().SetFolder) await API().SetFolder(e.path);
          if (S && S.prefs) S.prefs.folder = e.path;
          if (typeof setFolder === "function") setFolder(e.path);
          if (typeof filesCache !== "undefined") { filesCache = null; filesAt = 0; }
          toast(`Working folder set to ${e.name}`);
          loadPlaces();
        };
        box.append(openB, useB);
      } else {
        const openB = h("button", "btn line sm full", `${ic("external-link")}<span>Open with default app</span>`);
        openB.type = "button"; openB.onclick = () => API().FMOpen && API().FMOpen(e.path);
        box.append(openB);
      }

      const row2 = h("div", "fm-pactrow");
      const renB = h("button", "btn ghost sm", `${ic("pencil")}<span>Rename</span>`);
      renB.type = "button"; renB.onclick = () => { st.renaming = true; paintPreviewActions(e); };
      const delB = h("button", "btn ghost sm danger", `${ic("trash-2")}<span>Trash</span>`);
      delB.type = "button"; delB.onclick = () => { st.confirmDel = true; paintPreviewActions(e); };
      if (st.selected.size > 1) { renB.disabled = true; renB.title = "Select one item to rename"; }
      row2.append(renB, delB);
      box.append(row2);
    }

    function toast(msg) {
      const t = h("div", "toast htoast", esc(msg));
      document.body.append(t);
      setTimeout(() => t.remove(), 3000);
    }

    // Wire toolbar controls
    backBtn.onclick = () => { if (st.histIdx > 0) { st.histIdx--; navigate(st.hist[st.histIdx], false); } };
    fwdBtn.onclick = () => { if (st.histIdx < st.hist.length - 1) { st.histIdx++; navigate(st.hist[st.histIdx], false); } };
    upBtn.onclick = () => { if (st.listing && st.listing.parent) navigate(st.listing.parent); };
    editPathBtn.onclick = () => setEditingPath(!st.editingPath);
    pathForm.onsubmit = ev => { ev.preventDefault(); const v = pathIn.value.trim(); if (v) navigate(v); else setEditingPath(false); };
    pathIn.addEventListener("keydown", ev => { if (ev.key === "Escape") { ev.stopPropagation(); setEditingPath(false); } });
    searchIn.addEventListener("input", () => { st.filter = searchIn.value; paintEntries(); });
    viewBtn.onclick = () => { viewMode = viewMode === "grid" ? "list" : "grid"; localStorage.setItem("argus.fm.view", viewMode); syncToolbar(); paintEntries(); };
    hidBtn.onclick = () => { showHidden = !showHidden; localStorage.setItem("argus.fm.hidden", showHidden ? "1" : "0"); navigate(st.dir, false); };
    $$(".fm-sort button, .fm-cols [data-s]", root).forEach(b => b.onclick = () => {
      if (st.sortBy === b.dataset.s) st.sortAsc = !st.sortAsc; else { st.sortBy = b.dataset.s; st.sortAsc = true; }
      syncToolbar(); paintEntries();
    });
    const imgCb = $(".fm-imgonly input", root);
    if (imgCb) imgCb.onchange = () => { st.imagesOnly = imgCb.checked; paintEntries(); };
    newDirBtn.onclick = () => { newRow.style.display = ""; newIn.value = ""; newIn.focus(); };
    $(".fm-newcancel", newRow).onclick = () => { newRow.style.display = "none"; };
    newIn.addEventListener("keydown", ev => { if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); newRow.style.display = "none"; listEl.focus(); } });
    newForm.onsubmit = async ev => {
      ev.preventDefault();
      const name = newIn.value.trim(); if (!name) return;
      try {
        const created = await API().FMMkdir(st.dir, name);
        newRow.style.display = "none";
        await navigate(isFolderPick ? created : st.dir, isFolderPick);
        if (!isFolderPick) reselect(created);
      } catch (err) { toast(String(err)); }
    };

    // Keyboard navigation inside the file list
    root.addEventListener("keydown", ev => {
      const mod = ev.ctrlKey || ev.metaKey;
      if (mod && ev.key.toLowerCase() === "l") { ev.preventDefault(); setEditingPath(true); return; }
      if (ev.target && ev.target.matches("input, textarea, select")) return;
      if (!ev.target || !(ev.target === listEl || listEl.contains(ev.target))) {
        if (ev.key === "Backspace" && st.listing && st.listing.parent && !ev.target.closest(".fm-pacts")) { ev.preventDefault(); navigate(st.listing.parent); }
        return;
      }
      const arr = visibleEntries();
      const cur = st.primary ? arr.findIndex(x => x.path === st.primary.path) : -1;
      const cols = viewMode === "grid" ? Math.max(1, Math.round(listEl.clientWidth / (($(".fm-row", listEl) || {}).offsetWidth || listEl.clientWidth))) : 1;
      const step = n => { if (!arr.length) return; const i = Math.max(0, Math.min(arr.length - 1, cur < 0 ? 0 : cur + n)); selectEntry(arr[i], { range: multi && ev.shiftKey }); };
      if (ev.altKey && ev.key === "ArrowLeft") { ev.preventDefault(); backBtn.click(); return; }
      if (ev.altKey && ev.key === "ArrowRight") { ev.preventDefault(); fwdBtn.click(); return; }
      if (ev.altKey && ev.key === "ArrowUp") { ev.preventDefault(); upBtn.click(); return; }
      switch (ev.key) {
        case "ArrowDown": ev.preventDefault(); step(cols); return;
        case "ArrowUp": ev.preventDefault(); step(-cols); return;
        case "ArrowRight": if (cols > 1) { ev.preventDefault(); step(1); } return;
        case "ArrowLeft": if (cols > 1) { ev.preventDefault(); step(-1); } return;
        case "Home": ev.preventDefault(); if (arr.length) selectEntry(arr[0], { range: multi && ev.shiftKey }); return;
        case "End": ev.preventDefault(); if (arr.length) selectEntry(arr[arr.length - 1], { range: multi && ev.shiftKey }); return;
        case "Enter": ev.preventDefault(); if (st.primary) openEntry(st.primary); return;
        case "Backspace": if (mod && !isPicker && st.primary) { ev.preventDefault(); st.confirmDel = true; paintPreviewActions(st.primary); return; }
          if (st.listing && st.listing.parent) { ev.preventDefault(); navigate(st.listing.parent); } return;
        case "Delete": if (!isPicker && st.primary) { ev.preventDefault(); st.confirmDel = true; paintPreviewActions(st.primary); } return;
        case "F2": if (!isPicker && st.primary && st.selected.size <= 1) { ev.preventDefault(); st.renaming = true; paintPreviewActions(st.primary); } return;
      }
      if (mod && ev.key.toLowerCase() === "a" && multi) {
        ev.preventDefault();
        arr.forEach(x => st.selected.set(x.path, x));
        if (!st.primary && arr.length) st.primary = arr[0];
        $$(".fm-row", listEl).forEach(r => { r.classList.add("on"); r.setAttribute("aria-selected", "true"); });
        paintPreview(); notifySelection();
      }
    });
    function focusRow(path) { const r = $$(".fm-row", listEl).find(x => x.dataset.path === path); if (r) r.focus({ preventScroll: true }); else listEl.focus(); }
    function reselect(path) {
      const e = path && st.listing && st.listing.entries ? st.listing.entries.find(x => x.path === path) : null;
      if (e) selectEntry(e);
    }

    loadPlaces();
    navigate(st.dir).then(() => {
      // 0.33.1: "Show in Files" lands on the file itself, selected.
      if (!opts.selectPath || !st.listing || !st.listing.entries) return;
      const e = st.listing.entries.find(x => x.path === opts.selectPath);
      if (!e) return;
      st.selected.clear(); st.selected.set(e.path, e); st.primary = e;
      paintEntries(); paintPreview(); notifySelection();
      const row = $$(".fm-row", listEl).find(r => r.dataset.path === e.path); if (row && row.scrollIntoView) row.scrollIntoView({ block: "nearest" });
    });
    // Re-home the actions when the window crosses the width where the preview pane hides.
    if (!isPicker && window.ResizeObserver) {
      let wasShown = null;
      new ResizeObserver(() => {
        crumbsEl.scrollLeft = crumbsEl.scrollWidth; crumbFade(); // keep the current folder in view as the window narrows
        const shown = getComputedStyle($(".fm-prev", root)).display !== "none";
        if (shown !== wasShown) { wasShown = shown; if (st.primary) paintPreviewActions(st.primary); }
      }).observe(root);
    }
    // QA-polish: a path scrolled to its end cut the first visible segment mid-word ("me / ari"); fade the cut edge.
    function crumbFade() { crumbsEl.classList.toggle("fm-cut", crumbsEl.scrollLeft > 0); }
    crumbsEl.addEventListener("scroll", crumbFade, { passive: true });
    return { el: root, state: st, navigate };
  }

  // Full-page Files view (VIEWS.files)
  function filesView(container) {
    const page = h("div", "fmpage");
    container.append(page);
    if (!hasBackend()) {
      page.append(h("div", "empty", "<b>File Manager unavailable</b><span>Restart Argus Desktop to load the file manager backend.</span>"));
      return;
    }
    const go = pendingOpen; pendingOpen = null;
    const br = buildBrowser({ mode: "manager", multiple: true, startDir: go ? go.dir : "", selectPath: go ? go.select : "" });
    page.append(br.el);
  }

  // 0.33.1: "Open folder" / "Show in folder" anywhere in Argus opens Argus's own Files view (it was the
  // system file manager in some places and Files in others). The system one stays one click away in Files.
  let pendingOpen = null;
  const parentOf = p => { const s = String(p || "").replace(/[\\/]+$/, ""); const i = Math.max(s.lastIndexOf("/"), s.lastIndexOf("\\")); return i > 0 ? s.slice(0, i) : s; };
  function openAt(dir, select) {
    if (!dir) return;
    if (!hasBackend()) { if (API().FMOpen) API().FMOpen(dir); return; }
    pendingOpen = { dir, select: select || "" };
    if (window.Shell && Shell.go) Shell.go("files"); else if (typeof show === "function") show("files");
  }
  const reveal = path => path && openAt(parentOf(path), path);

  // Frosted-glass Picker Modal (replaces native OS PickFolder / ChooseFolder / AttachPick)
  function pick(opts = {}) {
    const mode = opts.mode || "folder"; // "folder" | "file" | "image"
    if (!hasBackend()) {
      if (mode === "folder") return opts.setWorking === false ? API().ChooseFolder() : API().PickFolder();
      return API().AttachPick ? API().AttachPick(mode) : Promise.resolve([]);
    }
    return new Promise(resolve => {
      const scrim = h("div", "fm-scrim");
      const title = opts.title || (mode === "folder" ? "Choose a folder" : mode === "image" ? "Attach images" : "Attach files");
      const modal = h("div", "modal fm-modal", `
        <div class="fm-mhd">
          <div class="fm-mtitle">${FileIcons.svg(mode === "image" ? "a.png" : mode === "file" ? "a.txt" : "", mode === "folder")}<span>${esc(title)}</span></div>
          <button type="button" class="btn ghost icon fm-mclose" title="Cancel (Esc)" aria-label="Close">${icon("x", "i sm")}</button>
        </div>
        <div class="fm-mbody"></div>
        <div class="fm-mft">
          <button type="button" class="btn ghost xs fm-native" title="Use the OS file dialog instead">System dialog…</button>
          <span class="fm-msel sub"></span>
          <span class="grow"></span>
          <button type="button" class="btn line sm fm-cancel">Cancel</button>
          <button type="button" class="btn accent sm fm-ok">${mode === "folder" ? "Open folder" : "Attach"}</button>
        </div>
      `);
      scrim.append(modal);
      document.body.append(scrim);

      const okBtn = $(".fm-ok", modal), selLbl = $(".fm-msel", modal);
      let latest = { dir: "", selected: [], primary: null };

      const finish = val => {
        document.removeEventListener("keydown", onKey, true);
        scrim.remove();
        resolve(val);
      };
      const onKey = ev => {
        if (ev.key === "Escape") { ev.preventDefault(); ev.stopPropagation(); finish(mode === "folder" ? "" : []); }
      };
      document.addEventListener("keydown", onKey, true);

      const br = buildBrowser({
        mode,
        startDir: opts.startDir || (S && S.prefs && S.prefs.folder) || "",
        multiple: mode !== "folder",
        onChange(info) {
          latest = info;
          if (mode === "folder") {
            const pickDir = (info.primary && info.primary.is_dir) ? info.primary.path : info.dir;
            selLbl.textContent = pickDir || "";
            okBtn.disabled = !pickDir;
            okBtn.textContent = (info.primary && info.primary.is_dir) ? `Open “${info.primary.name}”` : "Use this folder";
          } else {
            const files = info.selected.filter(x => !x.is_dir);
            selLbl.textContent = files.length ? `${files.length} file${files.length === 1 ? "" : "s"} selected` : "Select one or more files";
            okBtn.disabled = !files.length;
            okBtn.textContent = files.length > 1 ? `Attach (${files.length})` : "Attach";
          }
        },
        async onCommit(entries) {
          const paths = entries.filter(x => !x.is_dir).map(x => x.path);
          if (!paths.length) return;
          const res = API().AttachPaths ? await API().AttachPaths(paths) : [];
          finish(res || []);
        },
      });
      $(".fm-mbody", modal).append(br.el);

      $(".fm-mclose", modal).onclick = () => finish(mode === "folder" ? "" : []);
      $(".fm-cancel", modal).onclick = () => finish(mode === "folder" ? "" : []);
      scrim.onclick = ev => { if (ev.target === scrim) finish(mode === "folder" ? "" : []); };
      $(".fm-native", modal).onclick = async () => {
        scrim.remove();
        document.removeEventListener("keydown", onKey, true);
        if (mode === "folder") {
          const d = opts.setWorking === false ? await API().ChooseFolder() : await API().PickFolder();
          resolve(d || "");
        } else {
          resolve((await API().AttachPick(mode)) || []);
        }
      };
      okBtn.onclick = async () => {
        if (mode === "folder") {
          const chosen = (latest.primary && latest.primary.is_dir) ? latest.primary.path : latest.dir;
          if (!chosen) return;
          if (opts.setWorking !== false && API().SetFolder) await API().SetFolder(chosen);
          finish(chosen);
        } else {
          const paths = latest.selected.filter(x => !x.is_dir).map(x => x.path);
          if (!paths.length) return;
          const res = API().AttachPaths ? await API().AttachPaths(paths) : [];
          finish(res || []);
        }
      };
    });
  }

  // Convenience helpers matching the existing call sites cleanly.
  async function pickFolder(opts = {}) {
    return pick({ mode: "folder", title: opts.title || "Choose a folder", setWorking: opts.setWorking !== false, startDir: opts.startDir });
  }
  async function pickAttach(kind = "file") {
    if (kind === "folder") {
      const dir = await pick({ mode: "folder", title: "Attach a folder", setWorking: false });
      if (!dir) return [];
      return (API().AttachPaths ? await API().AttachPaths([dir]) : []) || [];
    }
    return pick({ mode: kind === "image" ? "image" : "file", title: kind === "image" ? "Attach images" : "Attach files" });
  }

  window.VIEWS = window.VIEWS || {};
  window.VIEWS.files = filesView;
  return { pick, pickFolder, pickAttach, filesView, hasBackend, openAt, reveal };
})();
window.FileManager = FileManager;
