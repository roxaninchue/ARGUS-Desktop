// Opening the Terminal builds one terminal (Dec 2026, "Still slow"): node ci/termopen.test.js.
// One open from the composer used to mount the view twice (a second AppWin.open in the same tick saw the old view)
// and build the xterm four times, each with a WebGL context, a font wait and a snapshot: about 11 s and a black/grey
// flicker on a machine drawing in software. Now: one mount, one terminal, one snapshot, in Desktop mode and docked.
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
      w.ResizeObserver = w.ResizeObserver || class { observe() {} disconnect() {} };
      // A stand-in xterm that counts how many get built.
      w.__built = 0;
      w.Terminal = class {
        constructor(o) { w.__built++; this.options = o; this.cols = 100; this.rows = 30; }
        loadAddon(a) { if (a && a.activate) a.activate(this); }
        open(el) { this.element = w.document.createElement("div"); this.element.className = "xterm"; el.append(this.element); }
        write() {} focus() {} dispose() { this.element && this.element.remove(); } onData() { return { dispose() {} }; }
        attachCustomKeyEventHandler() {} getSelection() { return ""; } onResize() { return { dispose() {} }; } onTitleChange() { return { dispose() {} }; }
        onScroll() { return { dispose() {} }; } onSelectionChange() { return { dispose() {} }; } onRender() { return { dispose() {} }; }
        get buffer() { return { active: { viewportY: 0, baseY: 0, length: 0, getLine: () => null } }; }
        registerLinkProvider() { return { dispose() {} }; } refresh() {} clear() {} reset() {} resize() {} scrollToBottom() {}
      };
      w.FitAddon = { FitAddon: class { activate() {} fit() {} proposeDimensions() { return { cols: 100, rows: 30 }; } dispose() {} } };
      w.WebglAddon = null;
      w.eval(mock);
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  return w;
}
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

async function run(desktop) {
  const w = await load(desktop), d = w.document;
  for (let i = 0; i < 100 && !(w.go && w.go.main && w.go.main.App && w.ArgusTerminal); i++) await tick();
  await tick(200);
  const A = w.go.main.App, calls = { snap: 0, mounts: 0 };
  const host = { id: "t0", env_id: "host", env_name: "This PC", alive: true, shell: "bash", cwd: "~" };
  let opened = false;
  Object.assign(A, {
    TermInfo: async () => ({ user: "sam", host: "pc", shell: "/bin/bash", default_cwd: "~", distros: [], instances: [], tabs: opened ? [host] : [], checkpoints: [] }),
    TermOpen: async () => { opened = true; return host; }, TermOpenTab: async () => { opened = true; return host; },
    TermSnapshot: async () => { calls.snap++; return { tab_id: "t0", data_b64: "", seq: 0, alive: true, cwd: "~" }; },
    TermResize: async () => true, TermInput: async () => true, TermTabCwd: async () => "~", TermCheckpointList: async () => [],
    TermGetWorkspace: async () => ({ target: "host" }), TermSetWorkspace: async () => ({ ok: true }),
  });
  const view = w.VIEWS.terminal;
  w.VIEWS.terminal = el => { calls.mounts++; return view(el); };
  w.__built = 0;
  // What the composer's Terminal button does, plus a second open in the same tick (the race that drew it twice).
  const a = w.ArgusTerminal.openFor("host", "terminal");
  if (desktop && w.AppWin) w.AppWin.open("terminal", undefined, { beside: true });
  await a;
  await tick(400);
  const where = desktop ? "Desktop mode" : "docked";
  ok(calls.mounts === 1, `${where}: the Terminal view mounts once (${calls.mounts})`);
  ok(w.__built === 1, `${where}: one terminal is built (${w.__built})`);
  ok(calls.snap === 1, `${where}: one snapshot is read (${calls.snap})`);
  ok(d.querySelectorAll(".tm-xterm-host .xterm").length === 1, `${where}: one terminal on screen`);
  // Opening it again while it shows keeps the same terminal.
  await w.ArgusTerminal.openFor("host", "terminal");
  await tick(100);
  ok(w.__built === 1 && calls.snap === 1, `${where}: opening it again keeps the terminal (${w.__built} built, ${calls.snap} snapshots)`);
  w.close();
}

(async () => {
  await run(true);
  await run(false);
  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.error(e); process.exit(1); });
