// The OS window's own buttons and Shut down (oswin.js, Go: oswin_app.go; 2026-12-10). jsdom:
//   NODE_PATH=<jsdom>/node_modules node ci/oswin.test.js
// 1. Desktop mode on Windows and macOS: minimise, full screen and close in the window bar along the top, in the system's
//    order, each calling the OS window (not the Argus window inside the desktop).
// 2. Full screen: nothing to drag. Out of full screen: the top border and the rail drag the window, the full
//    screen button turns into Leave full screen, and a double-click goes back.
// 3. Linux in Desktop mode and a normal window: no OS buttons (Linux left as it is; the window has its own).
// 4. Shut down: the power menu, the account menu, the launcher and /quit all call QuitApp; Log out still works.
// 5. A normal frameless window on Windows gets a full screen button beside min / max / close.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

// The Go side, as internal/oswin decides it.
function goWin(goos, desktop) {
  const controls = desktop && (goos === "windows" || goos === "darwin");
  const order = goos === "darwin" ? ["close", "min", "full"] : ["min", "full", "close"];
  const win = { fullscreen: desktop, maximised: false, minimised: false, calls: [], quit: 0 };
  const st = () => ({ controls, os: goos, order, fullscreen: win.fullscreen, maximised: win.maximised, draggable: controls && !win.fullscreen });
  return {
    win,
    api: {
      OSWindowState: async () => st(),
      OSMinimise: async () => {
        win.calls.push("min");
        if (win.noIconify) return win.tray ? (win.hidden = true, "tray") : "unsupported"; // a tiling desktop (internal/oswin.MinimiseOutcome)
        if (goos === "darwin" && win.fullscreen) win.fullscreen = false; win.minimised = true; return "";
      },
      OSToggleFullscreen: async () => { win.calls.push("full"); win.fullscreen = !win.fullscreen; return st(); },
      ToggleFullscreen: async () => { win.calls.push("F11"); win.fullscreen = !win.fullscreen; return win.fullscreen; },
      OSClose: async () => { win.calls.push("close"); },
      QuitApp: async () => { win.quit++; },
      CloseWindow: async () => { win.calls.push("closewindow"); },
      Minimise: async () => { win.calls.push("inner-or-os-min"); },
      ToggleMaximise: async () => { win.calls.push("maximise"); },
    },
  };
}

async function load(goos, desktop) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const g = goWin(goos, desktop);
  const errors = [];
  const vc = new VirtualConsole();
  vc.on("jsdomError", e => errors.push(String(e && e.message || e)));
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600; w.innerHeight = 900; w.__desktop = desktop; w.__os = goos;
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      Object.assign(w.go.main.App, g.api); // the Proxy's target: these win over its "" default
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  for (let i = 0; i < 100 && !(w.ArgusOSWin && w.ArgusOSWin.state); i++) await tick();
  await tick(120);
  return { w, d: w.document, g, errors };
}

const order = el => [...el.querySelectorAll("button")].map(b => b.dataset.os);
const cssVar = (w, el, v) => w.getComputedStyle(el).getPropertyValue(v).trim();

(async () => {
  // ---------- Windows, Desktop mode ----------
  {
    const { w, d, g, errors } = await load("windows", true), root = d.documentElement;
    const ctl = d.getElementById("osWinCtl"), rail = d.getElementById("osRail");
    ok(!!ctl, "Windows desktop mode: the OS window buttons are drawn");
    ok(ctl && rail && ctl.parentNode === d.body && !rail.contains(ctl), "they sit in the window bar, not squeezed onto the rail (2026-12-15)");
    ok(root.classList.contains("os-winctl") && /--os-top:\s*40px/.test([...d.querySelectorAll("style")].map(x => x.textContent).join("")), "the window bar gives the screen a 40 px top for them");
    ok(ctl && order(ctl).join() === "min,full,close", "Windows order: minimise, full screen, close (" + (ctl && order(ctl)) + ")");
    ok(ctl && ctl.classList.contains("oswc-win") && !ctl.classList.contains("oswc-mac"), "Windows look");
    ok(ctl && [...ctl.querySelectorAll("button")].every(b => b.title && b.getAttribute("aria-label") && b.querySelector("svg")), "every button has a title, a label and an icon");
    ok(ctl && [...ctl.querySelectorAll("button")].every(b => b.style.getPropertyValue("--wails-draggable") === "no-drag"), "the buttons never start a drag");
    ok(root.classList.contains("os-winctl") && root.classList.contains("os-full") && !root.classList.contains("os-drag"), "full screen at launch: nothing to drag");
    const strip = d.getElementById("osDrag");
    ok(strip && strip.style.getPropertyValue("--wails-draggable") === "drag", "the top border strip is a drag handle");
    ok(strip && w.getComputedStyle(strip).display === "none", "it is off while full screen");
    ok(rail && cssVar(w, rail, "--wails-draggable") !== "drag", "the rail doesn't drag in full screen");
    const full = ctl.querySelector("[data-os=full]");
    ok(full.title === "Leave full screen", "in full screen the button says Leave full screen");

    full.click(); await tick(60);
    ok(g.win.calls.includes("full") && !g.win.fullscreen, "full screen button calls the OS window (OSToggleFullscreen)");
    ok(root.classList.contains("os-drag") && !root.classList.contains("os-full"), "out of full screen the window can be dragged");
    ok(w.getComputedStyle(strip).display === "block", "the top strip takes the mouse");
    ok(cssVar(w, rail, "--wails-draggable") === "drag", "the empty part of the rail drags");
    ok(cssVar(w, rail.querySelector(".or-power"), "--wails-draggable") === "no-drag" && cssVar(w, rail.querySelector("[data-ws='1']"), "--wails-draggable") === "no-drag", "the rail's buttons still click instead of dragging");
    ok(full.title === "Full screen", "the button now says Full screen");

    strip.dispatchEvent(new w.MouseEvent("dblclick", { bubbles: true })); await tick(60);
    ok(g.win.fullscreen && root.classList.contains("os-full") && !root.classList.contains("os-drag"), "double-click on the strip goes back to full screen");

    full.click(); await tick(60);
    rail.querySelector(".or-grow").dispatchEvent(new w.MouseEvent("dblclick", { bubbles: true })); await tick(60);
    ok(g.win.fullscreen, "double-click on the empty rail goes back to full screen too");
    const before = g.win.calls.length;
    rail.querySelector("[data-ws='2']").dispatchEvent(new w.MouseEvent("dblclick", { bubbles: true })); await tick(60);
    ok(g.win.calls.length === before, "double-clicking a rail button doesn't toggle full screen");

    // F11 (os.js) changes the window: a resize reads the state again.
    await w.go.main.App.ToggleFullscreen(); w.dispatchEvent(new w.Event("resize")); await tick(250);
    ok(!g.win.fullscreen && root.classList.contains("os-drag") && full.title === "Full screen", "after F11 or the system leaves full screen, the drag handle comes on (resize)");

    ctl.querySelector("[data-os=min]").click(); await tick(60);
    ok(g.win.calls.includes("min") && g.win.minimised, "minimise calls the OS window (OSMinimise)");
    ok(!g.win.calls.includes("inner-or-os-min"), "not the Argus window inside the desktop");
    // A desktop with no minimised windows (Hyprland, Sway…): never a button that does nothing.
    const toasts = () => [...d.querySelectorAll("#toasts *")].map(e => e.textContent).join(" | ");
    g.win.noIconify = true; g.win.tray = false; g.win.minimised = false;
    ctl.querySelector("[data-os=min]").click(); await tick(80);
    ok(!g.win.minimised && /doesn't minimise windows/.test(toasts()), "no minimised windows and no tray: it says why nothing happened");
    g.win.tray = true;
    ctl.querySelector("[data-os=min]").click(); await tick(80);
    ok(g.win.hidden, "no minimised windows but a tray: the window goes to the tray");
    g.win.noIconify = false;
    // A mouse press doesn't leave the button focused (its ring stayed lit, as if stuck).
    const minB = ctl.querySelector("[data-os=min]");
    minB.focus(); minB.dispatchEvent(new w.MouseEvent("click", { bubbles: true, detail: 1 })); await tick(60);
    ok(d.activeElement !== minB, "a mouse press on minimise lets go of focus");
    minB.focus(); minB.dispatchEvent(new w.MouseEvent("click", { bubbles: true, detail: 0 })); await tick(60);
    ok(d.activeElement === minB, "a keyboard press keeps focus where it is");
    ctl.querySelector("[data-os=close]").click(); await tick(60);
    ok(g.win.calls.includes("close") && g.win.quit === 0, "close calls OSClose (tray or quit, as the window's own close)");

    // The Argus window's own top-bar buttons still act on the inner window (os.js frame), not the OS window.
    const inner = d.querySelector("#top .winctl");
    ok(inner && !inner.querySelector("[data-w=full]"), "Desktop mode: the inner window's bar has no OS full screen button");

    // Shut down from the power menu.
    const power = rail.querySelector(".or-power");
    ok(/Shut down/.test(power.title) && power.getAttribute("aria-haspopup") === "menu", "the power button says it shuts down or logs out");
    power.click(); await tick(40);
    let m = d.getElementById("osPower");
    ok(m && m.querySelectorAll("[role=menuitem]").length === 2, "power opens a menu with two items");
    ok(m && /Shut down Argus/.test(m.textContent), "Shut down Argus is there");
    power.click(); await tick(40);
    ok(!d.getElementById("osPower"), "power again closes it");
    power.click(); await tick(40);
    d.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Escape", bubbles: true })); await tick(40);
    ok(!d.getElementById("osPower"), "Escape closes it");
    power.click(); await tick(40);
    d.getElementById("view").dispatchEvent(new w.MouseEvent("mousedown", { bubbles: true })); await tick(40);
    ok(!d.getElementById("osPower"), "a click elsewhere closes it");
    power.click(); await tick(40);
    d.querySelector("#osPower [data-p=shutdown]").click(); await tick(60);
    ok(g.win.quit === 1 && !d.getElementById("osPower"), "Shut down calls QuitApp once");

    // The launcher and /quit.
    ok(w.eval("COMMANDS.filter(c => c.name === 'quit').length") === 1, "/quit is in the command menu once");
    await w.eval("COMMANDS.find(c => c.name === 'quit').run()"); await tick(40);
    ok(g.win.quit === 2, "/quit shuts down");
    const lsrc = fs.readFileSync(path.join(dist, "launcher.js"), "utf8");
    ok(/name: "Shut down", icon: "power"/.test(lsrc), "the launcher lists Shut down");
    ok(!/icon: "maximize",/.test(lsrc), "the launcher's Fullscreen icon is one Lucide has (maximize-2)");
    ok(errors.length === 0, "no page errors (" + errors.slice(0, 2).join(" | ") + ")");
  }

  // ---------- macOS, Desktop mode ----------
  {
    const { d, g, errors } = await load("darwin", true);
    const ctl = d.getElementById("osWinCtl");
    ok(!!ctl && ctl.classList.contains("oswc-mac"), "macOS desktop mode: the traffic lights are drawn");
    ok(ctl && order(ctl).join() === "close,min,full", "macOS order: close, minimise, full screen (" + (ctl && order(ctl)) + ")");
    ctl.querySelector("[data-os=min]").click(); await tick(60);
    ok(g.win.calls.includes("min") && g.win.minimised && !g.win.fullscreen, "minimise from full screen works on macOS (leaves full screen first)");
    ok(errors.length === 0, "macOS: no page errors (" + errors.slice(0, 2).join(" | ") + ")");
  }

  // ---------- Linux, Desktop mode: left as it is ----------
  {
    const { d, g, errors } = await load("linux", true), root = d.documentElement;
    ok(!d.getElementById("osWinCtl") && !d.getElementById("osDrag"), "Linux desktop mode: no OS window buttons, no drag strip");
    ok(!root.classList.contains("os-winctl") && !root.classList.contains("os-drag"), "Linux: no OS window classes");
    ok(!!d.getElementById("osRail") && !!d.querySelector("#osRail .or-power"), "Linux keeps its rail and power button");
    d.querySelector("#osRail .or-power").click(); await tick(40);
    ok(!!d.getElementById("osPower"), "Linux still gets Shut down from the power button");
    d.querySelector("#osPower [data-p=shutdown]").click(); await tick(40);
    ok(g.win.quit === 1, "Linux Shut down quits");
    ok(errors.length === 0, "Linux: no page errors (" + errors.slice(0, 2).join(" | ") + ")");
  }

  // ---------- Normal window (Desktop mode off) ----------
  {
    const { w, d, g, errors } = await load("windows", false);
    ok(!d.getElementById("osWinCtl") && !d.getElementById("osRail"), "normal window: no rail, no OS buttons from oswin.js");
    const inner = d.querySelector("#top .winctl");
    ok(inner && [...inner.querySelectorAll("button")].map(b => b.dataset.w).join() === "min,full,max,close", "Windows normal window: minimise, full screen, maximise, close in the top bar");
    inner.querySelector("[data-w=full]").click(); await tick(40);
    ok(g.win.calls.includes("F11"), "its full screen button toggles full screen");
    const c0 = g.win.calls.filter(c => c === "F11").length;
    w.dispatchEvent(new w.KeyboardEvent("keydown", { key: "F11", bubbles: true })); await tick(40);
    ok(g.win.calls.filter(c => c === "F11").length === c0 + 1, "F11 toggles it once");
    ok(d.getElementById("top").style.getPropertyValue("--wails-draggable") === "drag", "the top bar still drags the window");
    // Shut down in the account menu.
    const av = d.querySelector("#avatar");
    ok(!!av, "the account button is there");
    if (av) {
      av.click(); await tick(150);
      const row = [...d.querySelectorAll(".shmenu .opt")].find(b => /Shut down/.test(b.textContent));
      ok(!!row, "the account menu has Shut down");
      if (row) { row.click(); await tick(60); }
      ok(g.win.quit === 1, "Shut down in the account menu quits");
    }
    ok(errors.length === 0, "normal window: no page errors (" + errors.slice(0, 2).join(" | ") + ")");
  }

  // ---------- macOS normal window: the system's own buttons, nothing added ----------
  {
    const { d, errors } = await load("darwin", false);
    ok(!d.getElementById("osWinCtl") && !d.querySelector("#top .winctl"), "macOS normal window: the system's traffic lights, nothing drawn over them");
    ok(errors.length === 0, "macOS normal window: no page errors");
  }

  console.log(`\n${n - fails}/${n} passed`); process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL", e); process.exit(1); });
