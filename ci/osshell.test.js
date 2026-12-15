// OS shell (docs/design/OS-SHELL-PLAN.md) steps 1 and 2 in jsdom: run with jsdom on NODE_PATH, node ci/osshell.test.js.
// 1. Desktop mode on: the frosted border layers and the earth wallpaper are drawn; off: nothing changes.
// 3. Windows: min/max/close, drag, snap, resize, per-workspace layout, the desktop centre.
// 4. Apps as windows: Terminal, Files, Settings and Browser open windows of their own; Dock.open snaps beside the chat.
// 2. The rail: mark, workspaces 1-9 and 0, Chat/Terminal/Files/Browser and +, badge, power. Opening an app marks
//    the workspace, Ctrl+2 switches to an empty workspace (Home), Ctrl+1 brings the app back, power opens the picker.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

async function load(desktop) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600; w.__desktop = desktop;
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  return w;
}
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
const key = (w, k) => w.dispatchEvent(new w.KeyboardEvent("keydown", { key: k, ctrlKey: true, bubbles: true }));

(async () => {
  const w = await load(true), d = w.document, root = d.documentElement;
  for (let i = 0; i < 100 && !d.querySelector("#osRail"); i++) await tick();
  ok(root.classList.contains("os-desktop"), "Desktop mode: <html> gets os-desktop");
  ok(!!d.getElementById("osWall") && !!d.getElementById("osTint"), "frosted border layers are drawn");
  ok(/earth-graphite/.test(root.style.getPropertyValue("--os-wall")), "wallpaper is the Look's earth (Night Lights by default)");
  const rail = d.getElementById("osRail");
  ok(!!rail && root.classList.contains("os-rail"), "the rail is on the desktop");
  ok(rail && rail.querySelectorAll("[data-ws]").length === 10 && rail.querySelector('[data-ws="0"]'), "workspaces 1-9 and 0");
  ok(rail && ["chat", "terminal", "files", "browser"].every(a => rail.querySelector(`[data-app=${a}]`)) && rail.querySelector(".or-more"), "Chat, Terminal, Files, Browser and +");
  ok(rail && rail.querySelector(".or-badge") && rail.querySelector(".or-power"), "user badge and power button");
  ok(rail && rail.querySelector('[data-ws="1"]').classList.contains("on"), "workspace 1 is current at first");
  await tick(80);
  const chatView = w.eval("view");
  rail.querySelector("[data-app=terminal]").click(); await tick(60);
  const term = d.getElementById("aw-terminal");
  ok(term && term.classList.contains("wm-win") && !term.classList.contains("wm-hidden") && term.querySelector(".aw-body").children.length > 0, "Terminal opens from the rail in a window of its own");
  ok(w.eval("view") === chatView && !d.getElementById("app").classList.contains("wm-hidden"), "the Argus window keeps its view beside it");
  ok(rail.querySelector("[data-app=terminal]").classList.contains("on"), "Terminal shows as the open app");
  ok(rail.querySelector('[data-ws="1"]').classList.contains("has"), "workspace 1 gets its dot");
  key(w, "2"); await tick(60);
  const app = d.getElementById("app"), centre = d.getElementById("osCentre");
  ok(rail.querySelector('[data-ws="2"]').classList.contains("on") && app.classList.contains("wm-hidden") && term.classList.contains("wm-hidden"), "Ctrl+2: an empty workspace has no windows");
  ok(centre && !centre.classList.contains("covered") && /Workspace 2/.test(centre.textContent) && /ARGUS/.test(centre.textContent), "the desktop centre shows: wordmark, time, Workspace 2");
  { const chip = centre.querySelector(".oc-jobs");
    ok(chip && /^(No jobs running|\d+ jobs? running)$/.test(chip.textContent.trim()) && !/Agents/.test(centre.querySelector(".oc-chips").textContent), "the status chip counts jobs and says so (" + (chip ? chip.textContent.trim() : "none") + "); agents have their own widget"); }
  ok(/html\[data-theme=light\] #osCentre \{ color: var\(--ink/.test(fs.readFileSync(path.join(dist, "wm.css"), "utf8")), "light theme: the centre's wordmark, time and chips use --ink, not white");
  ok(!rail.querySelector('[data-ws="2"]').classList.contains("has"), "an empty workspace has no dot");
  key(w, "1"); await tick(60);
  ok(!term.classList.contains("wm-hidden") && w.eval("viewShown('terminal')"), "Ctrl+1 brings workspace 1's Terminal window back");
  term.querySelector(".winctl [data-w=close]").click(); await tick();
  ok(term.classList.contains("wm-hidden") && term.querySelector(".aw-body").children.length === 0 && !rail.querySelector("[data-app=terminal]").classList.contains("run"), "closing the Terminal window lets its session go");
  ok(/"cur":"1"/.test(w.localStorage.getItem("argus.os.ws.u1") || ""), "workspaces are saved per user");
  // Step 3: the window manager.
  const WM = w.ArgusWM, P = (t, x, y, el) => (el || w).dispatchEvent(new w.MouseEvent(t, { clientX: x, clientY: y, button: 0, bubbles: true }));
  ok(app.classList.contains("wm-win") && app.classList.contains("wm-max"), "the Argus window is a window, maximised at first");
  ok(centre.classList.contains("covered"), "a maximised window covers the desktop centre");
  d.querySelector('#top .winctl [data-w=min]').click(); await tick();
  ok(app.classList.contains("wm-hidden") && WM.state("main").state === "min", "minimise hides it");
  rail.querySelector("[data-app=chat]").click(); await tick(60);
  ok(!app.classList.contains("wm-hidden") && app.classList.contains("wm-max") && w.eval("view") === "work", "Chat on the rail brings it back, on Chat");
  d.querySelector('#top .winctl [data-w=max]').click(); await tick();
  ok(app.classList.contains("wm-float") && parseFloat(app.style.width) >= 520 && app.style.left, "maximise toggles to a floating window with a size");
  const top = d.getElementById("top"), x0 = parseFloat(app.style.left), y0 = parseFloat(app.style.top);
  P("pointerdown", x0 + 300, y0 + 20, top); P("pointermove", x0 + 360, y0 + 60); P("pointerup", x0 + 360, y0 + 60); await tick();
  ok(Math.round(parseFloat(app.style.left) - x0) === 60 && Math.round(parseFloat(app.style.top) - y0) === 40, "dragging the title bar moves it");
  P("pointerdown", x0 + 360, y0 + 60, top); P("pointermove", 66, 400); P("pointerup", 66, 400); await tick();
  const dk = WM.desk();
  ok(app.dataset.snap === "left" && Math.round(parseFloat(app.style.width)) === Math.round(dk.w / 2), "dragging to the left edge snaps to the left half");
  P("pointerdown", 300, 30, top); P("pointermove", w.innerWidth - 14, 30); P("pointerup", w.innerWidth - 14, 30); await tick();
  ok(app.dataset.snap === "tr", "the top right corner snaps to a quarter");
  const rz = app.querySelector(".wm-rz-se"), r0 = { w: parseFloat(app.style.width), h: parseFloat(app.style.height) };
  P("pointerdown", 1000, 400, rz); P("pointermove", 960, 470); P("pointerup", 960, 470); await tick();
  ok(Math.round(parseFloat(app.style.width)) === Math.max(520, Math.round(r0.w - 40)) && Math.round(parseFloat(app.style.height)) === Math.round(r0.h + 70), "the corner resizes it");
  { const r1 = { w: parseFloat(app.style.width), h: parseFloat(app.style.height) };
    P("pointerdown", 1000, 400, rz); P("pointermove", 1030, 430); P("pointercancel", 1030, 430); await tick();
    const r2 = { w: parseFloat(app.style.width), h: parseFloat(app.style.height) };
    P("pointermove", 1200, 600); await tick();
    ok(r2.w === r1.w + 30 && parseFloat(app.style.width) === r2.w && parseFloat(app.style.height) === r2.h && !d.body.classList.contains("wm-dragging"), "a cancelled resize stops: the window no longer follows the pointer"); }
  // Minimum sizes: the Argus window stops at 720x460 (below that its rail slides over the composer), from any edge,
  // when snapped into a half or quarter too small for it, and never grows past a smaller screen.
  { const x1 = parseFloat(app.style.left) + parseFloat(app.style.width), y1 = parseFloat(app.style.top) + parseFloat(app.style.height);
    P("pointerdown", x1, y1, rz); P("pointermove", x1 - 2000, y1 - 2000); P("pointerup", x1 - 2000, y1 - 2000); await tick();
    ok(Math.round(parseFloat(app.style.width)) === 720 && Math.round(parseFloat(app.style.height)) === 460, "the Argus window can't be resized below 720x460 (" + app.style.width + " x " + app.style.height + ")");
    const right = parseFloat(app.style.left) + parseFloat(app.style.width), rw = app.querySelector(".wm-rz-nw");
    P("pointerdown", parseFloat(app.style.left), parseFloat(app.style.top), rw); P("pointermove", parseFloat(app.style.left) + 500, parseFloat(app.style.top) + 300); P("pointerup", 0, 0); await tick();
    ok(Math.round(parseFloat(app.style.width)) === 720 && Math.round(parseFloat(app.style.left) + parseFloat(app.style.width)) === Math.round(right), "dragging the top-left corner in stops at the minimum without sliding the window");
    const W0 = w.innerWidth; w.innerWidth = 1100; w.dispatchEvent(new w.Event("resize")); await tick();
    w.eval('ArgusWM.snap("main", "right")'); await tick();
    const dk2 = WM.desk();
    ok(Math.round(parseFloat(app.style.width)) === 720 && Math.round(parseFloat(app.style.left) + 720) === Math.round(dk2.x + dk2.w), "a right half narrower than 720px grows to 720, still against the right edge");
    w.eval('ArgusWM.snap("main", "br")'); await tick();
    ok(Math.round(parseFloat(app.style.height)) === 460 && Math.round(parseFloat(app.style.top) + 460) === Math.round(dk2.y + dk2.h), "a bottom quarter shorter than 460px grows to 460 from the bottom");
    w.innerWidth = 600; w.dispatchEvent(new w.Event("resize")); await tick();
    const dk3 = WM.desk();
    ok(parseFloat(app.style.width) <= dk3.w && WM.minOf("main").w === dk3.w, "on a screen smaller than the minimum the window is clamped to the desk");
    w.innerWidth = W0; w.dispatchEvent(new w.Event("resize")); await tick();
    ok(WM.minOf("main").w === 720 && WM.minOf("files").w === 520, "Files keeps the default 520x360 minimum"); }
  top.dispatchEvent(new w.MouseEvent("dblclick", { bubbles: true })); await tick();
  ok(app.classList.contains("wm-max"), "double-clicking the title bar maximises");
  key(w, "2"); await tick(60);
  ok(app.classList.contains("wm-hidden"), "workspace 2 still has no windows");
  rail.querySelector("[data-app=files]").click(); await tick(60);
  const files = d.getElementById("aw-files");
  ok(files && !files.classList.contains("wm-hidden") && files.classList.contains("wm-float") && app.classList.contains("wm-hidden") && rail.querySelector('[data-ws="2"]').classList.contains("has"), "Files on workspace 2 opens its window there (floating), and 2 gets its dot");
  // Step 4: show() of an app view opens its window; a view argument redraws it; the Dock folds into windows.
  w.eval('show("settings", "appearance")'); await tick(80);
  const set = d.getElementById("aw-settings");
  ok(set && !set.classList.contains("wm-hidden") && set.querySelector(".settings") && w.eval("view") !== "settings", "show(settings) opens the Settings window, not the Argus window");
  ok(parseInt(set.style.zIndex) > parseInt(files.style.zIndex) && set.classList.contains("wm-front") && !files.classList.contains("wm-front"), "the newest window is in front");
  set.querySelector(".aw-bar").dispatchEvent(new w.MouseEvent("pointerdown", { clientX: 600, clientY: 200, button: 0, bubbles: true })); P("pointerup", 600, 200); await tick();
  files.dispatchEvent(new w.MouseEvent("pointerdown", { bubbles: true })); await tick();
  ok(files.classList.contains("wm-front") && parseInt(files.style.zIndex) > parseInt(set.style.zIndex), "clicking a window brings it to the front");
  // Z-order: app windows and the Argus window (#app) are in one stacking layer, so the one focused last is in front.
  const stackRoot = el => { // nearest ancestor that makes a stacking context (the ones this shell's CSS could set)
    for (let p = el.parentElement; p && p !== d.documentElement; p = p.parentElement) {
      const cs = w.getComputedStyle(p);
      if (cs.display === "contents") continue;
      if (cs.position === "fixed" || cs.position === "sticky" || (cs.position !== "static" && cs.zIndex !== "auto" && cs.zIndex !== "")) return p;
      if ((cs.opacity && cs.opacity !== "1") || (cs.transform && cs.transform !== "none") || (cs.filter && cs.filter !== "none") || cs.isolation === "isolate") return p;
    }
    return d.documentElement;
  };
  const host = d.getElementById("osApps");
  ok(host && w.getComputedStyle(host).display === "contents" && stackRoot(files) === stackRoot(app), "app windows and the Argus window share one stacking layer (#osApps makes none)");
  { const s0 = w.eval('ArgusWM.workspaceId'); key(w, "1"); await tick(60);
    w.eval('ArgusWM.open("files")'); w.eval('ArgusWM.focus("main")'); await tick();
    ok(parseInt(app.style.zIndex) > parseInt(files.style.zIndex), "focusing Chat puts it in front of an app window");
    files.dispatchEvent(new w.MouseEvent("pointerdown", { bubbles: true })); await tick();
    ok(parseInt(files.style.zIndex) > parseInt(app.style.zIndex) && files.classList.contains("wm-front"), "clicking an app window brings it in front of Chat");
    // The Chat app on the rail brings an open Argus window in front of Settings (it used to switch the view behind it).
    w.eval('show("settings", "mcp")'); await tick(80);
    const set1 = d.getElementById("aw-settings");
    ok(set1.classList.contains("wm-front") && parseInt(set1.style.zIndex) > parseInt(app.style.zIndex), "Settings opens in front of Chat");
    await tick(900); // no key press just before: a view focusing its input must not be what raises the window
    rail.querySelector("[data-app=chat]").click(); await tick(60);
    ok(app.classList.contains("wm-front") && !set1.classList.contains("wm-front") && parseInt(app.style.zIndex) > parseInt(set1.style.zIndex) && !set1.classList.contains("wm-hidden"),
      "clicking Chat on the rail brings the Argus window in front of Settings (Settings stays open behind)");
    ok(rail.querySelector("[data-app=chat]").classList.contains("on"), "the rail marks Chat as the app in front");
    w.eval('ArgusWM.close("files")'); key(w, s0); await tick(60); }
  // Keyboard: Super+Arrows move the window in front; tabbing into a window raises it, background focus doesn't.
  { const sup = k => w.dispatchEvent(new w.KeyboardEvent("keydown", { key: k, metaKey: true, bubbles: true }));
    files.dispatchEvent(new w.MouseEvent("pointerdown", { bubbles: true })); await tick();
    sup("ArrowLeft"); await tick();
    ok(files.dataset.snap === "left", "Super+Left snaps the window in front to the left half");
    sup("ArrowUp"); await tick();
    ok(files.dataset.snap === "tl", "Super+Up from the left half goes to the top-left quarter");
    sup("ArrowRight"); await tick();
    ok(files.dataset.snap === "tr", "Super+Right moves a quarter across");
    sup("ArrowUp"); await tick();
    ok(files.classList.contains("wm-max"), "Super+Up maximises");
    sup("ArrowDown"); await tick();
    ok(files.classList.contains("wm-float") && !files.dataset.snap && !files.classList.contains("wm-hidden"), "Super+Down restores a maximised window");
    sup("ArrowDown"); await tick();
    ok(files.classList.contains("wm-hidden"), "Super+Down minimises a floating window");
    w.eval('ArgusWM.open("files")'); await tick();
    const fb = d.createElement("button"); fb.textContent = "x"; set.querySelector(".aw-body").append(fb);
    ok(files.classList.contains("wm-front"), "opening a minimised window brings it back in front");
    await tick(850); fb.focus(); await tick(); // well after the last key press
    ok(files.classList.contains("wm-front") && !set.classList.contains("wm-front"), "focus moved by a view in the background doesn't raise its window");
    files.focus(); w.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Tab", bubbles: true })); fb.blur(); fb.focus(); await tick();
    ok(set.classList.contains("wm-front") && parseInt(set.style.zIndex) > parseInt(files.style.zIndex), "tabbing into a window brings it to the front");
    fb.remove(); files.dispatchEvent(new w.MouseEvent("pointerdown", { bubbles: true })); await tick(); }
  let focusEvents = 0; const countFocus = () => focusEvents++; w.addEventListener("argus-wm-focus", countFocus);
  for (let i = 0; i < 5; i++) files.dispatchEvent(new w.MouseEvent("pointerdown", { bubbles: true }));
  w.removeEventListener("argus-wm-focus", countFocus);
  ok(focusEvents === 0, "clicks inside the window in front don't refocus or repaint the rail");
  let moves = 0; const countMove = () => moves++; w.addEventListener("argus-wm-move", countMove);
  w.eval('ArgusWM.snap("files", "left"); ArgusWM.snap("files", "right"); ArgusWM.snap("settings", "left")'); await tick(60);
  w.removeEventListener("argus-wm-move", countMove);
  ok(moves === 1, "window moves tell the native browser view once per frame (" + moves + ")");
  { // a maximised window is solid: what is under it is hidden, and comes back when it steps aside
    w.eval('ArgusWM.snap("files", "left"); ArgusWM.focus("files"); ArgusWM.snap("settings", "max"); ArgusWM.focus("settings")'); await tick(40);
    ok(files.classList.contains("wm-under") && !set.classList.contains("wm-under"), "a window under a maximised one is hidden (wm-under), so it can't show through");
    ok(/\.wm-win\.wm-under \{ visibility: hidden; pointer-events: none; \}/.test(fs.readFileSync(path.join(dist, "wm.css"), "utf8")), "wm-under is not drawn and takes no clicks");
    w.eval('ArgusWM.focus("files")'); await tick(40);
    ok(!files.classList.contains("wm-under"), "brought in front of the maximised window, it shows again");
    w.eval('ArgusWM.focus("settings")'); await tick(40);
    ok(files.classList.contains("wm-under"), "the maximised window back in front covers it again");
    w.eval('ArgusWM.toggleMax("settings")'); await tick(40);
    ok(!files.classList.contains("wm-under"), "restored to a floating window, the one behind shows again");
    w.eval('ArgusWM.snap("settings", "max"); ArgusWM.minimise("settings")'); await tick(40);
    ok(!files.classList.contains("wm-under"), "a minimised maximised window covers nothing");
    w.eval('ArgusWM.open("settings")'); await tick(40);
  }
  { // a link in a reply opens on Ctrl/Cmd+click; a plain click leaves it to select
    const box = d.createElement("div"); box.className = "md"; box.innerHTML = '<p>See <a data-href="https://example.com/x">https://example.com/x</a></p>'; d.body.append(box);
    const opened = []; const ab = w.ArgusBrowser, api = w.go.main.App, oo = api.OpenURL, ao = ab.open;
    ab.open = u => opened.push("argus " + u); api.OpenURL = u => opened.push("own " + u);
    const lk = box.querySelector("a"), click = o => lk.dispatchEvent(new w.MouseEvent("click", Object.assign({ bubbles: true, cancelable: true }, o)));
    click({}); click({ detail: 2 });
    ok(opened.length === 0, "a plain or double click on a reply link opens nothing (the text can be selected and copied)");
    click({ ctrlKey: true }); click({ metaKey: true }); click({ ctrlKey: true, shiftKey: true });
    ok(opened.join("|") === "argus https://example.com/x|argus https://example.com/x|own https://example.com/x", "Ctrl/Cmd+click opens it in Argus's browser, Ctrl+Shift+click in your own (" + opened.join("|") + ")");
    ab.open = ao; api.OpenURL = oo; box.remove();
    ok(/\.md a\[data-href\][^{]*\{ cursor: text; user-select: text/.test(fs.readFileSync(path.join(dist, "native.css"), "utf8")), "reply links read as selectable text until Ctrl/Cmd is held");
  }
  w.eval('show("settings", "usage"); show("settings", "appearance")'); await tick(120);
  ok(set.querySelectorAll(".aw-body > .settings").length === 1, "two quick opens draw one view, not two");
  set.querySelector(".winctl [data-w=close]").click(); files.querySelector(".winctl [data-w=close]").click(); await tick();
  ok(files.classList.contains("wm-hidden") && set.classList.contains("wm-hidden") && !rail.querySelector('[data-ws="2"]').classList.contains("has"), "close takes them off workspace 2");
  rail.querySelector("[data-app=chat]").click(); await tick(60);
  await w.eval('Dock.open("browser")'); await tick(80);
  const br = d.getElementById("aw-browser");
  ok(br && br.dataset.snap === "right" && app.dataset.snap === "left" && !d.body.classList.contains("has-dock"), "Dock.open: the browser window snaps right, the chat left (no side pane)");
  ok(w.eval("Dock.kind") === "browser", "Dock.kind reports the app in its window");
  ok(WM.minOf("browser").w === 600 && WM.minOf("browser").h === 420 && WM.minOf("settings").w === 680, "app windows have their own minimum (Browser 600x420, Settings 680x440)");
  br.querySelector(".winctl [data-w=min]").click(); await tick();
  ok(br.classList.contains("wm-hidden") && w.eval("Dock.kind") === null && rail.querySelector("[data-app=browser]").classList.contains("run"), "a minimised window is off screen but still running");
  rail.querySelector("[data-app=browser]").click(); await tick(60);
  ok(!br.classList.contains("wm-hidden") && br.dataset.snap === "right", "the rail brings it back where it was");
  { // a drag whose pointerup is lost (let go over the native browser view) ends at the next press
    const PE = w.PointerEvent || w.MouseEvent, bar = br.querySelector(".aw-bar"), ttl = br.querySelector(".aw-title");
    const pe = (t, el, x, y) => el.dispatchEvent(new PE(t, { bubbles: true, cancelable: true, button: 0, clientX: x, clientY: y }));
    pe("pointerdown", ttl, 900, 40); pe("pointermove", w, 960, 90); await tick(40);
    ok(d.body.classList.contains("wm-dragging") && br.classList.contains("wm-moving"), "dragging marks the window it moves (wm-moving), so the browser view can follow it");
    const css = fs.readFileSync(path.join(dist, "wm.css"), "utf8");
    ok(/\.aw-bar \.winctl \{[^}]*margin: 0 2px 0 4px/.test(css), "app windows' min / max / close sit inside the bar, not pushed into the corner");
    ok(/body\.wm-dragging \*:not\(input\):not\(textarea\):not\(\[contenteditable\]\)/.test(css), "a drag never makes text fields unselectable (WebKit won't type into them)");
    pe("pointerdown", d.getElementById("app"), 300, 400); await tick(40);
    const left = br.style.left; pe("pointermove", w, 1000, 200); await tick(40);
    ok(!d.body.classList.contains("wm-dragging") && !br.classList.contains("wm-moving") && br.style.left === left, "with its pointerup lost, the next press ends the drag: the window stops following, the page is typeable again");
    rail.querySelector("[data-app=browser]").click(); await tick(60);
  }
  const bw = br.style.width;
  key(w, "5"); await tick(60);
  ok(br.classList.contains("wm-hidden") && br.style.width === bw && br.classList.contains("wm-float"), "a window on another workspace keeps its size while hidden (views don't relayout for a 1px window)");
  key(w, "4"); await tick(60);
  br.querySelector(".winctl [data-w=close]").click(); d.querySelector('#top .winctl [data-w=close]').click(); await tick();
  key(w, "1"); await tick(60);
  ok(!app.classList.contains("wm-hidden") && app.classList.contains("wm-max"), "workspace 1 keeps its window where it was");
  ok(/"main"/.test(w.localStorage.getItem("argus.os.wm.u1") || ""), "window layouts are saved per user");
  rail.querySelector(".or-power").click(); await tick(60);
  ok(!!d.getElementById("osPower") && /Shut down/.test(d.getElementById("osPower").textContent) && /Log out/.test(d.getElementById("osPower").textContent), "power opens Shut down / Log out (oswin.js)");
  d.querySelector("#osPower [data-p=logout]").click(); await tick(120);
  ok(!!d.querySelector(".userpick") && !d.getElementById("osPower"), "Log out opens the user picker");

  const w2 = await load(false), d2 = w2.document;
  for (let i = 0; i < 60 && !d2.querySelector("#avatar"); i++) await tick();
  await tick(100);
  ok(!d2.documentElement.classList.contains("os-desktop") && !d2.getElementById("osRail"), "Desktop mode off: the normal window, no rail");
  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
