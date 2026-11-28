# v0.24.1 UX checks with the fake backend (run: python ci/ux_shots.py; CHROME=... for a local headless shell).
# 1. Answered approval cards fold to one line above the reply, and the reply's start stays in view.
# 2. A Linux desktop that starts while its view is re-mounted still shows its picture (the "stuck on loading
#    until I open an app" bug), with the loading screen while it starts.
# 3. The terminal bars stay on one line and inside the window at narrow widths.
# 4. A double click on the desktop selects nothing.
import os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = root / "shots"; out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
sample = (root / "ci" / "sample").as_uri()
rdash = (root / "internal" / "router" / "web" / "index.html").as_uri()
rstate = (root / "ci" / "router-state.json").read_text()
mock = f"window.__routerDash='{rdash}';window.__routerState={rstate};" + mock

TERM_MOCK = r"""
(() => {
  const wait = ms => new Promise(r => setTimeout(r, ms));
  const jpg = () => { const c = document.createElement('canvas'); c.width = 1280; c.height = 720; const x = c.getContext('2d');
    x.fillStyle = '#142E24'; x.fillRect(0, 0, 1280, 720); x.fillStyle = '#E8EBF2'; x.fillRect(200, 120, 700, 420);
    x.fillStyle = '#0B0E14'; x.fillRect(200, 120, 700, 26); x.fillStyle = '#0D1016'; x.fillRect(0, 686, 1280, 34);
    return c.toDataURL('image/jpeg', .7).split(',')[1]; };
  window.__desk = { started: false, starts: 0, gen: 0 };
  const inst = { id: 'i1', name: 'Alpine #1', distro_id: 'alpine', state: 'running', accent: '#3ECF8E', ram_kb: 330000 };
  const tab = { id: 't1', env_id: 'alpine', env_name: 'Alpine #1', instance_id: 'i1', alive: true, shell: 'sh', cwd: '/root' };
  const host = { id: 't0', env_id: 'host', env_name: 'This PC', alive: true, shell: 'bash', cwd: '~/Projects' };
  const add = () => {
    const A = window.go && window.go.main && window.go.main.App; if (!A) return setTimeout(add, 5);
    Object.assign(A, {
      TermInfo: async () => ({ user: 'luke', host: 'pc', shell: '/bin/bash', default_cwd: '~/Projects', distros: [], instances: [inst], tabs: [host, tab], checkpoints: [] }),
      TermOpen: async () => tab, TermOpenTab: async () => tab, TermClose: async () => ({ ok: true }),
      TermSnapshot: async () => ({ data_b64: '', seq: 0, alive: true }), TermInput: async () => ({ ok: true }), TermResize: async () => ({ ok: true }),
      TermTabCwd: async () => '', TermCheckpointList: async () => [],
      TermDesktopFrame: async () => window.__desk.started ? { ok: true, instance_id: 'i1', img_b64: jpg(), state: 'running', ram_kb: 330000 } : { ok: false, instance_id: 'i1', state: 'running', error: 'Desktop is not started yet.' },
      TermDesktopStart: async id => {
        window.__desk.starts++; const gen = window.__desk.gen;
        for (const [step, pct] of [['packages', 10], ['display', 45], ['desktop', 70]]) window.fire('desktop_boot', { instance_id: id, step, pct, msg: '' });
        // The test releases the start when it has checked the loading screen.
        await new Promise(r => { window.__desk.release = r; });
        if (gen !== window.__desk.gen) return { ok: false, instance_id: id, error: 'superseded' };
        window.__desk.started = true; window.fire('desktop_boot', { instance_id: id, step: 'ready', pct: 100 });
        return { ok: true, instance_id: id, img_b64: jpg(), state: 'running', ram_kb: 330000 };
      },
      // Like Go before v0.24.1 when a stream already ran: subscribing pushes nothing until the screen changes.
      TermDesktopStream: async () => ({ ok: true }),
      TermDesktopInput: async () => ({ ok: true }),
      TermInstanceSetState: async () => ({ ok: true }), TermGetWorkspace: async () => ({ target: 'host' }), TermSetWorkspace: async () => ({ ok: true }),
    });
  };
  add();
})();
"""

errs = []
with sync_playwright() as p:
    b = p.chromium.launch(**({"executable_path": os.environ["CHROME"]} if os.environ.get("CHROME") else {}))
    for theme in (os.environ.get("SHOTS_THEMES") or "dark,light").split(","):
        pg = b.new_page(viewport={"width": 1280, "height": 820}, device_scale_factor=1)
        pg.add_init_script(f"window.__theme='{theme}';window.__sample='{sample}';" + mock + TERM_MOCK)
        pg.on("pageerror", lambda e: errs.append(f"{theme}: page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1200)

        # 1. Approval cards.
        pg.evaluate("""show('work'); loadConv(window.__conv);
          fire('turn', {});
          fire('confirm', {id: 'c1', title: 'Edit a file outside this project?', detail: '/home/luke/.config/hypr/hyprland.lua'});""")
        pg.wait_for_timeout(200)
        pg.evaluate("[...document.querySelectorAll('#log .card.confirm .yes')].pop().click()")
        pg.evaluate("""fire('confirm', {id: 'c2', title: 'Run a risky command?', detail: 'rm -rf ~/.config/conky && echo "conky config removed"; ls -d ~/.config/conky 2>/dev/null || echo gone; cat ~/.config/hypr/autostart.lua'});""")
        pg.wait_for_timeout(200)
        pg.evaluate("[...document.querySelectorAll('#log .card.confirm .yes')].pop().click()")
        pg.evaluate("""fire('confirm', {id: 'c3', title: 'Run a risky command?', detail: 'hyprctl reload'});""")
        pg.wait_for_timeout(200)
        pg.evaluate("[...document.querySelectorAll('#log .card.confirm .no')].pop().click()")
        pg.evaluate("""fire('delta', 'Deleted entirely:\\n\\n- `~/.config/conky/` gone\\n- `~/.config/hypr/hyprland.lua` removed the conky window rule\\n- Hyprland reloaded\\n\\nNothing stats-related is left running.'); fire('done', {seconds: 9});""")
        pg.wait_for_timeout(500)
        r = pg.evaluate("""() => {
          const t = window.__lastReply; if (!t) return {err: 'no reply'};
          const kids = [...t.children].filter(e => getComputedStyle(e).display !== 'none');
          const last = kids[kids.length - 1];
          const cards = [...t.querySelectorAll('.card.confirm')];
          const md = t.querySelector('.md'), log = document.querySelector('#log');
          const mr = md.getBoundingClientRect(), lr = log.getBoundingClientRect();
          return { lastIsMd: last === md || last.contains(md) || (md.compareDocumentPosition(last) & 2) > 0 || last.classList.contains('meta') || last.classList.contains('fups'),
                   cardsBeforeMd: cards.every(c => c.compareDocumentPosition(md) & 4),
                   folded: cards.filter(c => c.classList.contains('folded')).length, n: cards.length,
                   cardH: Math.max(...cards.map(c => c.getBoundingClientRect().height)),
                   mdVisible: mr.top >= lr.top - 1 && mr.top < lr.bottom,
                   declined: (cards[2] && cards[2].querySelector('.cf-st') || {}).textContent };
        }""")
        pg.screenshot(path=str(out / f"ux-cards-folded-{theme}.png"))
        if not r or r.get("err"): errs.append(f"{theme}: cards: {r}")
        else:
            if not r["cardsBeforeMd"]: errs.append(f"{theme}: approval cards should sit above the reply text")
            if r["folded"] != r["n"] or r["n"] != 3: errs.append(f"{theme}: all 3 answered cards should fold ({r['folded']}/{r['n']})")
            if r["cardH"] > 44: errs.append(f"{theme}: a folded card should be one line (was {r['cardH']}px)")
            if not r["mdVisible"]: errs.append(f"{theme}: the reply's first line should be on screen after the turn ends")
            if r["declined"] != "Declined": errs.append(f"{theme}: a declined card should say Declined (was {r['declined']!r})")
        pg.evaluate("document.querySelector('#log .card.confirm .cf-sum').click()"); pg.wait_for_timeout(150)
        if pg.evaluate("document.querySelector('#log .card.confirm').classList.contains('folded')"):
            errs.append(f"{theme}: clicking a folded card should open it")
        pg.screenshot(path=str(out / f"ux-cards-open-{theme}.png"))

        # 2. Desktop start with a re-mount in the middle (and a second open from the composer).
        pg.evaluate("window.__desk.started = false; window.__desk.starts = 0; window.__desk.gen++")
        pg.evaluate("void ArgusTerminal.openFor('i1', 'desktop')"); pg.wait_for_timeout(400)
        if not pg.evaluate("!!document.querySelector('.tm-dstage .tm-boot')"):
            errs.append(f"{theme}: the desktop should show the loading screen while it starts")
        pg.screenshot(path=str(out / f"ux-desktop-loading-{theme}.png"))
        pg.evaluate("show('work')"); pg.wait_for_timeout(100)
        pg.evaluate("void ArgusTerminal.openFor('i1', 'desktop')"); pg.wait_for_timeout(300)
        pg.evaluate("window.__desk.release && window.__desk.release()"); pg.wait_for_timeout(1500)
        st = pg.evaluate("""() => { const s = document.querySelector('.tm-dstage'); return { img: !!(s && s.querySelector('img.tm-dimg')), boot: !!(s && s.querySelector('.tm-boot')), html: s ? s.innerText.slice(0, 80) : 'no stage' }; }""")
        if not st["img"]:
            pg.wait_for_timeout(3000)
            st = pg.evaluate("""() => { const s = document.querySelector('.tm-dstage'); return { img: !!(s && s.querySelector('img.tm-dimg')), html: s ? s.innerText.slice(0, 80) : 'no stage' }; }""")
            errs.append(f"{theme}: desktop picture should show without opening an app (img now={st['img']}, {st['html']!r})")
        pg.screenshot(path=str(out / f"ux-desktop-started-{theme}.png"))

        # 4. Double click selects nothing.
        pg.mouse.dblclick(640, 450); pg.wait_for_timeout(100)
        sel = pg.evaluate("String(window.getSelection())")
        rng = pg.evaluate("window.getSelection().rangeCount && !window.getSelection().isCollapsed")
        if rng: errs.append(f"{theme}: a double click on the desktop selected something ({sel[:40]!r})")

        # 3. Narrow windows.
        for w, h in ((1100, 820), (920, 1000), (700, 900)):
            pg.set_viewport_size({"width": w, "height": h}); pg.wait_for_timeout(350)
            m = pg.evaluate("""() => { const sh = document.querySelector('.tm-shell'), top = document.querySelector('.tm-top'), bar = document.querySelector('.tm-dbar');
              if (!sh) return {err: 'no terminal'}; const sr = sh.getBoundingClientRect();
              const over = [...sh.querySelectorAll('.tm-top button, .tm-dbar button')].filter(b => { const r = b.getBoundingClientRect(); const box = b.closest('.tm-tools, .tm-tabs, .tm-dbar').getBoundingClientRect(); return r.width && (r.left < box.left - 1 || r.right > box.right + 1) && getComputedStyle(b.closest('.tm-tools, .tm-tabs, .tm-dbar')).overflowX === 'visible'; }).length;
              const outside = [...sh.querySelectorAll('.tm-top, .tm-dbar, .tm-tools, .tm-tabs')].filter(e => e.getBoundingClientRect().right > sr.right + 1).length;
              return { shW: sr.width, topH: top.getBoundingClientRect().height, barH: bar ? bar.getBoundingClientRect().height : 0, over, outside }; }""")
            pg.screenshot(path=str(out / f"ux-desktop-{w}-{theme}.png"))
            if m.get("err"): errs.append(f"{theme} {w}px: {m['err']}"); continue
            if m["outside"]: errs.append(f"{theme} {w}px: a terminal bar runs past the window edge")
            if m["over"]: errs.append(f"{theme} {w}px: {m['over']} buttons are cut off")
            if m["barH"] > 48: errs.append(f"{theme} {w}px: the desktop bar wrapped ({m['barH']}px)")
            if m["topH"] > (100 if m["shW"] <= 920 else 56): errs.append(f"{theme} {w}px: the tab bar wrapped ({m['topH']}px)")
        pg.close()
    b.close()
(out / "UX-ERRORS.txt").write_text("\n".join(errs))
print("\n".join(errs) if errs else "ux shots ok")
sys.exit(1 if errs else 0)
