# 0.25.0 screenshots of the Team view: bots with real tools (skills, own Linux computer, steps, approvals,
# desktop picture, a task from the lead). Fake backend: ci/mock.js plus the bot calls below.
# Targets: roster thread live lead editor intro routines files server home botpc botpc-taken deskoff empty
# Run: CHROME=/usr/bin/chromium SHOTS_THEMES=dark python3 ci/bots_shots.py [names...]
import os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = root / "shots"; out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
rstate = (root / "ci" / "router-state.json").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
BOTS = r"""
(() => {
  const now = Date.now();
  const kits = [
    { id: "web", name: "Web research", icon: "globe", desc: "Searches the web and reads pages and APIs.", tools: ["web_search", "fetch_page", "http_request"] },
    { id: "files", name: "Files", icon: "folder", desc: "Reads and writes files in its workspace.", tools: ["file_read"] },
    { id: "terminal", name: "Terminal", icon: "square-terminal", desc: "Runs commands, scripts and git.", tools: ["run_shell"] },
    { id: "desktop", name: "Linux desktop", icon: "monitor", desc: "Its own virtual Linux desktop with a browser, which you can watch and take over.", tools: ["distro_browser"], needs_sandbox: true },
    { id: "memory", name: "Memory", icon: "brain", desc: "Knows what you've told Argus and can save new facts.", tools: ["memory_search"] },
    { id: "data", name: "Data & reports", icon: "chart-column", desc: "Cleans CSVs, charts them and writes PDF reports.", tools: ["csv_report"] },
    { id: "alerts", name: "Alerts", icon: "bell", desc: "Sends you a notification when something needs you.", tools: ["notify"] },
  ];
  const mgr = { id: "manager", kind: "manager", name: "Argus", label: "Lead", portfolio: "Runs the team", color: "#3466FF", face: 0, pinned: true, kits: [] };
  const bots = window.__botsEmpty ? [mgr] : [mgr,
    { id: "nova", name: "Nova", label: "Research lead", portfolio: "Market intel, competitor tracking, Q4 strategy deck", color: "#22C55E", face: 0, reports_to: "manager", pinned: true, kits: ["web", "files", "desktop"], work_place: "sandbox", distro: "alpine", instance_id: "alpine-3", last_preview: "Three competitors raised prices this month.", last_at: now - 60000, running: !!window.__novaRunning, needs: window.__novaNeeds || "",
      routines: [{ id: "r1", task: "Check Linear, Height and Plane pricing pages and tell me what changed", every: "weekdays", at: "09:00", on: true, label: "Every weekday at 09:00", next: now + 3600e3 * 11 },
                 { id: "r2", task: "Summarize this week's AI model releases", every: "weekly", day: "mon", at: "08:00", on: false, label: "Every Monday at 08:00" }] },
    { id: "atlas", name: "Atlas", label: "Sales ops", portfolio: "Enterprise pipeline, key accounts, deal follow-ups", color: "#F59E0B", face: 4, reports_to: "nova", kits: ["web", "files", "memory"], work_place: "computer", last_preview: "Drafted follow-ups for Acme and Globex.", last_at: now - 3600e3 },
    { id: "vega", name: "Vega", label: "Engineering", try: ["Write a Python script that renames photos by the date they were taken, and test it", "Set up a tiny Go web server that says hello and show me it running"], portfolio: "Gateway reliability, model routing, release health", color: "#06B6D4", face: 1, reports_to: "manager", kits: ["web", "files", "terminal", "desktop"], work_place: "sandbox", distro: "debian", instance_id: "debian-2", last_at: now - 86400e3 * 2 },
  ];
  const threads = {
    nova: [
      { role: "user", from: "lead", content: "Check the pricing pages of Linear, Height and Plane and tell me who changed prices this month.", at: now - 300000 },
      { role: "assistant", content: "**Two of three changed prices.** Linear's Business plan went from $14 to $16 per seat; Height dropped its free tier to 5 users. Plane is unchanged.\n\nSources are in the steps above.", at: now - 240000, seconds: 47, route: "Argus Cloud", steps: [
        { id: "w1", name: "_words", plain: "Searching for each pricing page first." },
        { id: "s1", name: "web_search", args: '{"query":"Linear pricing"}', plain: "Searching the web", result: "1. Linear – Pricing https://linear.app/pricing", done: true },
        { id: "s2", name: "distro_browser", args: '{"action":"open","url":"linear.app/pricing"}', plain: "Opening linear.app/pricing", result: "Linear – Pricing\n[1] link \"Business\" …", done: true },
        { id: "s3", name: "fetch_page", args: '{"url":"https://height.app/pricing"}', plain: "Reading height.app/pricing", result: "Height pricing …", done: true },
        { id: "s4", name: "file_write", args: '{"path":"pricing-nov.md"}', plain: "Writing pricing-nov.md", result: "Wrote pricing-nov.md (1.2 KB)", done: true },
      ] },
    ],
  };
  if (window.__novaFiles) threads.nova.push(
    { role: "user", content: "Compare these two price lists and flag anything over 10% higher.", files: ["inbox/prices-oct.csv", "inbox/prices-nov.csv"], at: now - 120000 },
    { role: "assistant", content: "**Four items went up more than 10%.** The biggest jump is the brass floor lamp, $42 to $51 (+21%). The list is in price-jumps.md.", at: now - 60000, seconds: 22, route: "Argus Cloud", steps: [] },
    { role: "user", from: "routine", from_name: "Every weekday at 09:00", content: "Check Linear, Height and Plane pricing pages and tell me what changed", at: now - 30000 });
  if (window.__novaQueued) threads.nova.push({ role: "user", content: "Also add Jira to the list.", at: now, queued: true });
  Object.assign(window.go.main.App, {});
  const A = window.__botA = {
    BotStarters: async () => [
      { id: "researcher", name: "Nova", label: "Research", color: "#22C55E", face: 0, kits: ["web", "files", "desktop"], pitch: "Researches anything on the web, compares options and writes you a sourced brief." },
      { id: "coder", name: "Vega", label: "Engineering", color: "#06B6D4", face: 1, kits: ["web", "files", "terminal", "desktop"], pitch: "Writes and runs code in its own Linux computer, tests it, and hands you the result." },
      { id: "runner", name: "Atlas", label: "Web errands", color: "#F59E0B", face: 4, kits: ["web", "desktop"], pitch: "Uses websites in its own browser while you watch: finds, checks and fills things in." },
      { id: "writer", name: "Quill", label: "Writing", color: "#EC4899", face: 5, kits: ["web", "files", "memory"], pitch: "Drafts and edits emails, posts and docs in your voice, and saves them as files." },
      { id: "planner", name: "Juno", label: "Planning", color: "#6366F1", face: 3, kits: ["memory", "files", "alerts"], pitch: "Turns goals into realistic plans and checklists, and remembers what matters to you." },
      { id: "analyst", name: "Sol", label: "Data", color: "#7C5CFF", face: 2, kits: ["files", "data"], pitch: "Cleans your CSVs, charts them and writes a PDF report with the numbers that matter." },
    ],
    BotJobs: async () => window.__jobs || [],
    BotJobStop: async () => { window.__jobStopped = true; return true; },
    BotKits: async () => ({ kits, sandbox: true, distros: ["alpine", "debian", "ubuntu", "fedora", "arch"] }),
    BotsList: async () => ({ team_name: "My team", bots }),
    BotGet: async id => { const b = bots.find(x => x.id === id); return b ? { bot: b, instructions: "You are " + b.name + ".", messages: threads[id] || [] } : {}; },
  };
  const P = window.go.main.App;
  window.go.main.App = new Proxy({}, { get: (t, k) => A[k] || P[k] });
})();
"""
names = set(sys.argv[1:])
errs = []
with sync_playwright() as p:
    b = p.chromium.launch(**({"executable_path": os.environ["CHROME"]} if os.environ.get("CHROME") else {}))
    for theme in (os.environ.get("SHOTS_THEMES") or "dark").split(","):
        def page(extra=""):
            pg = b.new_page(viewport={"width": 1280, "height": 820}, device_scale_factor=1)
            pg.on("pageerror", lambda e: errs.append(f"{theme}: {e}"))
            pg.add_init_script(f"window.__theme='{theme}';window.__routerState={rstate};{extra}" + mock + ";\n" + BOTS)
            pg.goto(url); pg.wait_for_timeout(700)
            return pg
        def want(n): return not names or n in names
        if want("roster"):
            pg = page("window.__novaRunning=true;window.__novaNeeds='Needs your OK';")
            pg.evaluate("show('bots')"); pg.wait_for_timeout(500)
            pg.screenshot(path=str(out / f"bots-roster-{theme}.png")); pg.close()
        if want("thread"):
            pg = page("window.__novaQueued=true;")
            pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(600)
            pg.screenshot(path=str(out / f"bots-thread-{theme}.png")); pg.close()
        if want("live"):
            pg = page("window.__novaRunning=true;")
            pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(500)
            pg.evaluate("""() => {
              fire('bot_start', {id:'nova'});
              fire('bot_delta', {id:'nova', chunk:'Opening the order page in my browser.'});
              fire('bot_step', {id:'nova', step:{id:'x1', name:'distro_browser', args:'{"action":"open","url":"shop.example.com"}', plain:'Opening shop.example.com'}});
              fire('bot_step', {id:'nova', step:{id:'x1', name:'distro_browser', args:'{"action":"open","url":"shop.example.com"}', plain:'Opening shop.example.com', result:'Shop', done:true}});
              fire('bot_step', {id:'nova', step:{id:'x2', name:'distro_browser', args:'{"action":"click","ref":12}', plain:'Clicking Order now'}});
              const c = document.createElement('canvas'); c.width=320; c.height=180; const g=c.getContext('2d'); g.fillStyle='#1d2436'; g.fillRect(0,0,320,180); g.fillStyle='#e8ecf5'; g.fillRect(20,20,280,26); g.fillStyle='#3466FF'; g.fillRect(20,70,120,30); g.fillStyle='#9aa3b5'; g.fillRect(20,115,280,10); g.fillRect(20,133,200,10);
              const b64 = c.toDataURL('image/jpeg').split(',')[1];
              fire('computer_use', {bot:'nova', bot_name:'Nova', instance_id:'alpine-3', action:'click', detail:'Clicking Order now', img_b64:b64, active:true});
              Bots.confirm({id:'q1', bot:'nova', title:'Run a risky command?', detail:'rm -rf ./build'});
            }""")
            pg.wait_for_timeout(500)
            pg.screenshot(path=str(out / f"bots-live-{theme}.png")); pg.close()
        if want("lead"):
            pg = page()
            pg.wait_for_timeout(600)
            pg.evaluate("""async () => {
              await newChat(); sendText("Ask Nova to check competitor pricing for Linear, Height and Plane", []);
              fire('tool', {id:'t1', name:'ask_bot', args:'{"bot":"Nova","task":"Check pricing"}'});
              fire('tool_done', {id:'t1', result:'started: Nova is working on it'});
              fire('delta', 'Nova is on it and will report back.');
              fire('done', {});
              fire('bot_start', {id:'nova', from:'lead'});
              fire('bot_step', {id:'nova', step:{id:'z1', name:'web_search', args:'{"query":"Linear pricing"}', plain:'Searching the web for Linear pricing'}});
            }""")
            pg.wait_for_timeout(500)
            pg.evaluate("() => { const l = document.querySelector('#log'); if (l) l.scrollTop = l.scrollHeight; const c = document.querySelector('.bot-lead'); if (c) c.scrollIntoView({block:'center'}); }")
            pg.wait_for_timeout(200)
            pg.screenshot(path=str(out / f"bots-lead-{theme}.png")); pg.close()
        if want("editor"):
            pg = page()
            pg.evaluate("show('bots')"); pg.wait_for_timeout(400)
            pg.evaluate("Bots.openEditor('vega')"); pg.wait_for_timeout(500)
            pg.screenshot(path=str(out / f"bots-editor-{theme}.png")); pg.close()
        if want("intro"):
            pg = page()
            pg.evaluate("show('bots','vega')"); pg.wait_for_timeout(500)
            pg.screenshot(path=str(out / f"bots-intro-{theme}.png")); pg.close()
        if want("routines"):
            # 0.25.1: routines in the editor (one on, one paused).
            pg = page()
            pg.evaluate("show('bots')"); pg.wait_for_timeout(400)
            pg.evaluate("Bots.openEditor('nova')"); pg.wait_for_timeout(500)
            pg.evaluate("(() => { const r = document.querySelector('.bf-routines'); if (r) r.scrollIntoView({block:'center'}); })()"); pg.wait_for_timeout(200)
            n = pg.evaluate("document.querySelectorAll('.bf-rt').length")
            if n != 2: errs.append(f"{theme} routines: {n} routine rows, want 2")
            if not pg.evaluate("!!document.querySelector('.bf-rt.off')"): errs.append(f"{theme} routines: paused routine not marked")
            pg.screenshot(path=str(out / f"bots-routines-{theme}.png")); pg.close()
        if want("files"):
            # 0.25.1: files handed to a bot show as chips on the message; staged ones sit over the composer.
            pg = page("window.__novaFiles=true;")
            pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(500)
            pg.evaluate("Bots.dropFiles(['/home/luke/Downloads/q4-deck.pdf', '/home/luke/Downloads/notes.txt'])"); pg.wait_for_timeout(300)
            chips = pg.evaluate("document.querySelectorAll('.bot-files .bot-file').length")
            staged = pg.evaluate("document.querySelectorAll('.bot-tstaged:not([hidden]) .bot-file').length")
            if chips != 2: errs.append(f"{theme} files: {chips} chips on the message, want 2")
            if staged != 2: errs.append(f"{theme} files: {staged} staged chips, want 2")
            pg.evaluate("(() => { const l = document.querySelector('.bot-files'); if (l) l.scrollIntoView({block:'center'}); })()"); pg.wait_for_timeout(200)
            pg.screenshot(path=str(out / f"bots-files-{theme}.png")); pg.close()
        if want("server"):
            # 0.25.2: a server a bot left running sits over its composer with where it serves, Open and Stop.
            pg = page("window.__jobs=[{id:3, cmd:'cd /root/hello_server && go run .', running:true, url:'http://localhost:8080', started:Date.now(), owner:'bot:vega'}];")
            pg.evaluate("show('bots','vega')"); pg.wait_for_timeout(700)
            t = pg.evaluate("(() => { const j = document.querySelector('.bot-jobs:not([hidden]) .bot-job'); return j ? j.textContent.replace(/\\s+/g, ' ').trim() : ''; })()")
            if "Serving at localhost:8080" not in t or "Open" not in t or "Stop" not in t: errs.append(f"{theme} server: strip says {t!r}")
            pg.screenshot(path=str(out / f"bots-server-{theme}.png"))
            pg.click('.bot-job [data-j="stop"]'); pg.wait_for_timeout(200)
            if not pg.evaluate("!!window.__jobStopped"): errs.append(f"{theme} server: Stop didn't reach BotJobStop")
            pg.close()
        if want("home"):
            # 0.25.1: Your team on Home: who needs you first, then who's working, then fresh reports.
            pg = page("window.__novaNeeds='Needs your OK';")
            pg.evaluate("show('home')"); pg.wait_for_timeout(900)
            names_ = pg.evaluate("[...document.querySelectorAll('.hteamrow .tn')].map(e => e.textContent)")
            if names_[:2] != ["Nova", "Atlas"]: errs.append(f"{theme} home: team rows {names_}")
            pg.evaluate("(() => { const t = document.querySelector('.hteam'); if (t) t.scrollIntoView({block:'center'}); })()"); pg.wait_for_timeout(200)
            pg.screenshot(path=str(out / f"bots-home-{theme}.png")); pg.close()
        if want("botpc") or want("botpc-taken") or want("deskoff"):
            # 0.25.1: a bot's own computer beside its thread: the tab wears the bot's orb, one line says who's in control.
            for variant in (["botpc", "botpc-taken", "deskoff"] if not names else [n for n in ("botpc", "botpc-taken", "deskoff") if n in names]):
                taken = variant == "botpc-taken"
                off = variant == "deskoff"
                pg = page("" if off else "window.__novaRunning=true;")
                pg.evaluate("""([taken, off]) => {
                  const jpg = () => { const c = document.createElement('canvas'); c.width = 1280; c.height = 720; const x = c.getContext('2d');
                    x.fillStyle = '#1d2436'; x.fillRect(0, 0, 1280, 720); x.fillStyle = '#E8EBF2'; x.fillRect(120, 80, 1040, 560);
                    x.fillStyle = '#3466FF'; x.fillRect(160, 200, 260, 60); x.fillStyle = '#9aa3b5'; x.fillRect(160, 300, 800, 24); x.fillRect(160, 340, 600, 24);
                    x.fillStyle = '#0D1016'; x.fillRect(0, 686, 1280, 34); return c.toDataURL('image/jpeg', .7).split(',')[1]; };
                  const inst = { id: 'alpine-3', name: "Nova's computer", distro_id: 'alpine', state: 'running', accent: '#22C55E', ram_kb: 410000, owner: 'nova', owner_name: 'Nova', owner_color: '#22C55E' };
                  const tab = { id: 't3', env_id: 'alpine-3', env_name: "Nova's computer", instance_id: 'alpine-3', alive: true, shell: 'sh', cwd: '/root', owner: 'nova', owner_name: 'Nova', owner_color: '#22C55E' };
                  const host = { id: 't0', env_id: 'host', env_name: 'This PC', alive: true, shell: 'bash', cwd: '~/Projects' };
                  Object.assign(window.__botA, {
                    TermInfo: async () => ({ user: 'luke', host: 'pc', shell: '/bin/bash', default_cwd: '~/Projects', distros: [], instances: [inst], tabs: [host, tab], checkpoints: [] }),
                    TermOpen: async () => tab, TermOpenTab: async () => tab, TermClose: async () => ({ ok: true }),
                    TermSnapshot: async () => ({ data_b64: '', seq: 0, alive: true }), TermInput: async () => ({ ok: true }), TermResize: async () => ({ ok: true }),
                    TermTabCwd: async () => '', TermCheckpointList: async () => [],
                    TermDesktopFrame: async () => off ? ({ ok: false, instance_id: 'alpine-3', state: 'stopped', error: 'Desktop not started yet.' }) : ({ ok: true, instance_id: 'alpine-3', img_b64: jpg(), state: 'running', ram_kb: 410000 }),
                    TermDesktopStart: async () => off ? ({ ok: false, instance_id: 'alpine-3', state: 'stopped', error: 'Desktop not started yet.' }) : ({ ok: true, instance_id: 'alpine-3', img_b64: jpg(), state: 'running', ram_kb: 410000 }),
                    TermDesktopStop: async () => ({ ok: true }),
                    TermDesktopStream: async () => ({ ok: true }), TermDesktopInput: async () => { window.__deskInputs = (window.__deskInputs || 0) + 1; return { ok: true }; },
                    TermGetWorkspace: async () => ({ target: 'host' }), TermSetWorkspace: async () => { window.__targetSet = true; return { ok: true }; },
                    TermOwnerState: async () => ({ instance_id: 'alpine-3', owner: 'nova', owner_name: 'Nova', owner_color: '#22C55E', busy: !off, driving: !off, taken_over: taken }),
                  });
                }""", [taken, off])
                pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(500)
                pg.click('.bot-caps [data-a="desk"]'); pg.wait_for_timeout(900)
                bar = pg.evaluate("(() => { const b = document.querySelector('.tm-downer'); return b && !b.hidden ? b.textContent.trim() : ''; })()")
                want_txt = "You have control" if taken else "isn't working right now" if off else "Nova is working here"
                if want_txt not in bar: errs.append(f"{theme} {variant}: owner line says {bar!r}")
                if pg.evaluate("!!window.__targetSet"): errs.append(f"{theme} {variant}: watching Nova's computer made it Argus's target")
                if not pg.evaluate("!!document.querySelector('.tm-tab.bot .tm-torb')"): errs.append(f"{theme} {variant}: tab has no bot orb")
                if off:
                    st = pg.evaluate("(() => { const d = document.querySelector('.tm-desk'); const o = document.querySelector('.tm-doff'); const ap = document.querySelector('.tm-dapps'); const pw = document.querySelector('.tm-dpower'); return { power: d && d.dataset.power, off: o ? o.textContent.replace(/\\s+/g, ' ').trim() : '', apps: ap ? getComputedStyle(ap).display : '', pw: pw ? pw.textContent.trim() : '', bg: document.querySelector('.tm-doffscr') ? getComputedStyle(document.querySelector('.tm-doffscr')).backgroundColor : '' }; })()")
                    if st["power"] != "off" or "Off" not in st["off"] or st["apps"] != "none" or st["pw"] != "Start" or st["bg"] != "rgb(0, 0, 0)":
                        errs.append(f"{theme} deskoff: {st}")
                pg.mouse.click(900, 400); pg.wait_for_timeout(200)
                got = pg.evaluate("window.__deskInputs || 0")
                if not taken and not off and got: errs.append(f"{theme} {variant}: clicks reached the desktop while Nova drives ({got})")
                pg.screenshot(path=str(out / f"bots-{variant}-{theme}.png")); pg.close()
        if want("empty"):
            pg = page("window.__botsEmpty=true;")
            pg.evaluate("show('bots')"); pg.wait_for_timeout(500)
            pg.evaluate("document.querySelector('.ov, #overview, .overview') && 0")
            pg.screenshot(path=str(out / f"bots-empty-{theme}.png"), full_page=True); pg.close()
    b.close()
print("\n".join(errs) or "no page errors")
