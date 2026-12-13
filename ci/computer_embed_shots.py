# Dec 2026 screenshots + checks: a bot's computer shows live in its thread (terminal.js embed), not in the Terminal
# app; Expand / Esc / Open in Terminal / Bring back; finished, lost and error states; the Both splitter in the
# Terminal app and in the card (drag, snap, keys, double-click, kept per view).
# Fake backend: ci/mock.js + the bot calls of ci/bots_shots.py + the terminal calls below.
# Run: SHOTS_THEMES=dark,light python3 ci/computer_embed_shots.py      (OUT=<dir> for the pictures)
import os, pathlib, sys, base64, json
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(os.environ.get("OUT", root / "shots")); out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
rstate = (root / "ci" / "router-state.json").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
BOTS = (root / "ci" / "bots_shots.py").read_text().split('BOTS = r"""')[1].split('"""')[0]
TERM = r"""
(() => {
  const go = () => {
    if (!window.__botA) return setTimeout(go, 5);
    const jpg = () => { const c = document.createElement('canvas'); c.width = 1280; c.height = 720; const x = c.getContext('2d');
      const g = x.createLinearGradient(0, 0, 1280, 720); g.addColorStop(0, '#1b2a4a'); g.addColorStop(1, '#0f3b33'); x.fillStyle = g; x.fillRect(0, 0, 1280, 720);
      x.fillStyle = '#F4F6FA'; x.fillRect(150, 90, 820, 500); x.fillStyle = '#DDE2EA'; x.fillRect(150, 90, 820, 34);
      x.fillStyle = '#3466FF'; x.fillRect(190, 170, 300, 52); x.fillStyle = '#9aa3b5'; x.fillRect(190, 250, 680, 20); x.fillRect(190, 290, 520, 20); x.fillRect(190, 330, 600, 20);
      x.fillStyle = '#0D1016'; x.fillRect(0, 686, 1280, 34); x.fillStyle = '#3ECF8E'; x.fillRect(12, 694, 18, 18);
      return c.toDataURL('image/jpeg', .8).split(',')[1]; };
    window.__jpg = jpg;
    const inst = { id: 'alpine-3', name: "Nova's computer", distro_id: 'alpine', state: 'running', accent: '#22C55E', ram_kb: 410000, owner: 'nova', owner_name: 'Nova', owner_color: '#22C55E', desktop_running: true };
    const tab = { id: 't3', env_id: 'alpine-3', env_name: "Nova's computer", instance_id: 'alpine-3', alive: true, shell: 'sh', cwd: '/root', owner: 'nova', owner_name: 'Nova', owner_color: '#22C55E' };
    const host = { id: 't0', env_id: 'host', env_name: 'This PC', alive: true, shell: 'bash', cwd: '~/Projects' };
    window.__own = { busy: true, driving: true, taken_over: false };
    window.__calls = { open: 0, resize: [], stream: [] };
    window.__deskOK = true;
    Object.assign(window.__botA, {
      TermInfo: async () => ({ user: 'sam', host: 'pc', shell: '/bin/bash', default_cwd: '~/Projects', distros: [], instances: [inst], tabs: [host, tab], checkpoints: [] }),
      TermOpen: async () => { window.__calls.open++; if (window.__openFail) throw new Error('bwrap: the instance is busy'); return tab; },
      TermOpenTab: async () => tab, TermClose: async () => ({ ok: true }),
      TermSnapshot: async () => ({ data_b64: window.__snap || '', seq: window.__snapSeq || 0, alive: true }), TermInput: async () => ({ ok: true }),
      TermResize: async (id, c, r) => { window.__calls.resize.push([id, c, r]); return { ok: true }; },
      TermTabCwd: async () => '', TermCheckpointList: async () => [],
      TermDesktopFrame: async () => { if (window.__deskDelay) await new Promise(r => setTimeout(r, window.__deskDelay)); return window.__deskOK ? ({ ok: true, instance_id: 'alpine-3', img_b64: jpg(), state: 'running', ram_kb: 410000 }) : ({ ok: false, instance_id: 'alpine-3', state: 'stopped', error: 'Desktop not started yet.' }); },
      TermDesktopStart: async () => ({ ok: true, instance_id: 'alpine-3', img_b64: jpg(), state: 'running', ram_kb: 410000 }),
      TermDesktopStop: async () => ({ ok: true }),
      TermDesktopStream: async (id, sub, on) => { window.__calls.stream.push([sub, on]); return { ok: true }; },
      TermDesktopInput: async () => ({ ok: true }),
      TermGetWorkspace: async () => ({ target: 'host' }), TermSetWorkspace: async () => ({ ok: true }),
      TermOwnerState: async () => Object.assign({ instance_id: 'alpine-3', owner: 'nova', owner_name: 'Nova', owner_color: '#22C55E' }, window.__own),
      TermComputerUseTakeOver: async (id, on) => { window.__own.taken_over = on; return { ok: true }; },
      TermComputerUseStop: async () => { window.__own.busy = false; window.__own.stopped = true; return { ok: true }; },
    });
  };
  go();
})();
"""
OUTPUT = ("\x1b[36m[Argus] $ apk add --no-cache chromium\x1b[0m\r\n(1/42) Installing libgcc (14.2.0-r6)\r\n(2/42) Installing libstdc++ (14.2.0-r6)\r\n"
          "(3/42) Installing chromium (139.0.7258.66-r0)\r\nExecuting busybox-1.37.0-r18.trigger\r\nOK: 412 MiB in 98 packages\r\n"
          "\x1b[36m[Argus] $ chromium --version\x1b[0m\r\nChromium 139.0.7258.66 Alpine Linux\r\n\x1b[1;32mroot@alpine\x1b[0m:\x1b[1;34m~\x1b[0m# ")
B64 = base64.b64encode(OUTPUT.encode()).decode()
SEQ = len(OUTPUT.encode())
errs = []
def check(cond, msg):
    print(("ok   " if cond else "FAIL ") + msg)
    if not cond: errs.append(msg)

def shot(pg, name, sel=None, pad=16):
    if sel:
        box = pg.evaluate("""([s, p]) => { const e = document.querySelector(s); if (!e) return null; const r = e.getBoundingClientRect();
          return { x: Math.max(0, r.left - p), y: Math.max(0, r.top - p), width: Math.min(innerWidth, r.width + 2 * p), height: Math.min(innerHeight, r.height + 2 * p) }; }""", [sel, pad])
        if box and box["width"] > 0 and box["height"] > 0:
            pg.screenshot(path=str(out / f"{name}.png"), clip=box); return
    pg.screenshot(path=str(out / f"{name}.png"))

with sync_playwright() as p:
    b = p.chromium.launch(**({"executable_path": os.environ["CHROME"]} if os.environ.get("CHROME") else {}))
    for theme in (os.environ.get("SHOTS_THEMES") or "dark").split(","):
        def page(w=1280, h=820, extra=""):
            pg = b.new_page(viewport={"width": w, "height": h}, device_scale_factor=1)
            pg.on("pageerror", lambda e: errs.append(f"{theme}: page error {e} {(e.stack or '')[:400]}"))
            pg.add_init_script(f"window.__theme='{theme}';window.__routerState={rstate};window.__novaRunning=true;{extra}" + mock + ";\n" + BOTS + ";\n" + TERM)
            pg.goto(url); pg.wait_for_timeout(700)
            pg.evaluate("window.WebglAddon = null")
            return pg
        T = theme
        # 1. The bot starts its desktop: a live card in the thread, the Terminal app stays shut.
        pg = page()
        pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(500)
        pg.evaluate("""fire('bot_step', { id: 'nova', step: { id: 's9', name: 'distro_desktop', plain: 'Starting isolated desktop', args: '{"action":"start"}' } })""")
        pg.wait_for_timeout(900)
        check(pg.evaluate("!!document.querySelector('.bot-thread .tme')"), f"{T}: live card in the thread")
        check(not pg.evaluate("!!(document.querySelector('.tm-shell') && document.querySelector('.tm-shell').isConnected)"), f"{T}: Terminal app not opened")
        check(pg.evaluate("!!document.querySelector('.tme img.tme-dimg')"), f"{T}: card shows the desktop picture")
        check(pg.evaluate("document.querySelector('.tme').dataset.mode === undefined && document.querySelector('.tme-body').dataset.mode === 'desktop'"), f"{T}: card opened on the desktop")
        st = pg.evaluate("document.querySelector('.tme-stext').textContent")
        check("watch-only" in st, f"{T}: status line says {st!r}")
        check(pg.evaluate("[...document.querySelectorAll('.tme-acts [data-o]')].map(b => b.dataset.o).join(',')") == "take,stop", f"{T}: Take over + Stop in the header")
        check(any(s[1] for s in pg.evaluate("window.__calls.stream")), f"{T}: card subscribed to the desktop stream")
        pg.evaluate("document.querySelector('.tme').scrollIntoView({block:'center'})"); pg.wait_for_timeout(150)
        shot(pg, f"embed-desktop-{T}", ".tme")
        pg.hover(".tme-frame"); pg.wait_for_timeout(250)
        shot(pg, f"embed-desktop-hover-{T}", ".tme")
        # Terminal mode: the bot's commands in a second xterm on its tab.
        pg.click('.tme-seg [data-m="terminal"]'); pg.wait_for_timeout(700)
        pg.evaluate(f"fire('term_pty', {{ tab_id: 't3', data_b64: '{B64}', seq: {SEQ} }})"); pg.wait_for_timeout(300)
        check(pg.evaluate("!!document.querySelector('.tme .xterm')"), f"{T}: card terminal attached")
        txt = pg.evaluate("(document.querySelector('.tme .xterm-rows') || {}).textContent || ''")
        check("chromium" in txt, f"{T}: card terminal shows the bot's commands")
        check(pg.evaluate("window.__calls.resize.length") > 0, f"{T}: card sized the shell while the Terminal app is closed")
        pg.mouse.move(5, 5); pg.wait_for_timeout(250)
        shot(pg, f"embed-terminal-{T}", ".tme")
        # Both, inside the card.
        pg.click('.tme-seg [data-m="split"]'); pg.wait_for_timeout(500)
        check(pg.evaluate("!document.querySelector('.tme .tm-split').hidden"), f"{T}: card splitter shown in Both")
        pg.mouse.move(5, 5); pg.wait_for_timeout(250)
        shot(pg, f"embed-both-{T}", ".tme")
        # Expand (mid-flight and settled), Esc back.
        pg.hover(".tme-frame"); pg.wait_for_timeout(200)
        pg.click(".tme-expand"); pg.wait_for_timeout(110)
        shot(pg, f"embed-expand-mid-{T}", ".bot-thread", 0)
        pg.wait_for_timeout(450)
        check(pg.evaluate("document.querySelector('.tme').classList.contains('tme-x')"), f"{T}: expanded")
        r = pg.evaluate("(() => { const a = document.querySelector('.tme').getBoundingClientRect(), p = document.querySelector('.bot-thread').getBoundingClientRect(); return [a.left - p.left, a.top - p.top, p.right - a.right, p.bottom - a.bottom].map(Math.round); })()")
        check(all(10 <= v <= 14 for v in r), f"{T}: expanded fills the thread with a 12px inset {r}")
        shot(pg, f"embed-expanded-{T}", ".bot-thread", 0)
        pg.keyboard.press("Escape"); pg.wait_for_timeout(500)
        check(not pg.evaluate("document.querySelector('.tme').classList.contains('tme-x')"), f"{T}: Esc collapsed it")
        check(not pg.evaluate("!!document.querySelector('.tme-scrim:not(.out)')"), f"{T}: scrim gone")
        # Open in Terminal: the Terminal app shows it, the card says so and offers Bring back.
        pg.click('.tme-seg [data-m="desktop"]'); pg.wait_for_timeout(400)
        pg.hover(".tme-frame"); pg.click(".tme-open"); pg.wait_for_timeout(1500)
        check(pg.evaluate("!!document.querySelector('.tm-shell')"), f"{T}: Open in Terminal opened the Terminal app")
        check(pg.evaluate("document.querySelector('.tme-veil').dataset.kind") == "away", f"{T}: card shows Watching in Terminal")
        check(pg.evaluate("window.__calls.stream.filter(s => s[0].startsWith('chat-')).slice(-1)[0][1]") is False, f"{T}: card let go of its stream")
        pg.evaluate("document.querySelector('.tme').scrollIntoView({block:'center'})"); pg.wait_for_timeout(200)
        shot(pg, f"embed-away-{T}")
        shot(pg, f"embed-away-card-{T}", ".tme")
        pg.click('.tme-veil [data-v="back"]'); pg.wait_for_timeout(800)
        check(pg.evaluate("document.querySelector('.tme-veil').hidden"), f"{T}: Bring back shows it live again")
        # The Terminal app's Both splitter.
        pg.evaluate("document.querySelector('[data-tm=\"split\"]') && document.querySelector('[data-tm=\"split\"]').click()"); pg.wait_for_timeout(900)
        info = pg.evaluate("""(() => { const s = document.querySelector('.tm-col .tm-split'); const c = document.querySelector('.tm-col'); if (!s || s.hidden) return null;
          const r = s.getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2, w: r.width, h: r.height, orient: c.dataset.orient, role: s.getAttribute('role'), now: s.getAttribute('aria-valuenow') }; })()""")
        check(info is not None, f"{T}: Terminal Both has a splitter")
        if info:
            check(info["role"] == "separator" and info["now"] == "50", f"{T}: separator role, aria-valuenow 50 ({info['role']}, {info['now']})")
            horiz = info["orient"] == "row"
            pg.mouse.move(info["x"], info["y"]); pg.wait_for_timeout(250)
            shot(pg, f"split-hover-{T}", ".tm-col", 0)
            pg.mouse.down()
            for i in range(1, 9):
                pg.mouse.move(info["x"] - (i * 25 if horiz else 0), info["y"] - (0 if horiz else i * 12)); pg.wait_for_timeout(20)
            pg.wait_for_timeout(150)
            check(pg.evaluate("document.body.classList.contains('tm-sizing')"), f"{T}: dragging marks the body")
            shot(pg, f"split-drag-{T}", ".tm-col", 0)
            pg.mouse.up(); pg.wait_for_timeout(350)
            v = pg.evaluate("localStorage.getItem('argus.term.split.app.' + document.querySelector('.tm-col').dataset.orient)")
            check(v is not None and float(v) < 0.5, f"{T}: ratio kept for the Terminal ({v})")
            # pull past the minimum: it pushes back, then springs to the minimum
            cur = pg.evaluate("(() => { const r = document.querySelector('.tm-col .tm-split').getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; })()")
            pg.mouse.move(cur["x"], cur["y"]); pg.mouse.down()
            pg.mouse.move(cur["x"] - (2000 if horiz else 0), cur["y"] - (0 if horiz else 900), steps=6); pg.wait_for_timeout(80)
            over = pg.evaluate("parseFloat(getComputedStyle(document.querySelector('.tm-col')).getPropertyValue('--tm-split'))")
            pg.mouse.up(); pg.wait_for_timeout(350)
            fin = pg.evaluate("parseFloat(getComputedStyle(document.querySelector('.tm-col')).getPropertyValue('--tm-split'))")
            px = pg.evaluate("(() => { const a = document.querySelector('.tm-col .tm-stage').getBoundingClientRect(); return Math.round(document.querySelector('.tm-col').dataset.orient === 'row' ? a.width : a.height); })()")
            check(over < fin and px >= 95, f"{T}: past the minimum it resists and springs back ({over:.3f} -> {fin:.3f}, pane {px}px)")
            # keys and double-click
            pg.focus(".tm-col .tm-split"); pg.keyboard.press("ArrowRight" if horiz else "ArrowDown"); pg.wait_for_timeout(260)
            k = pg.evaluate("parseFloat(getComputedStyle(document.querySelector('.tm-col')).getPropertyValue('--tm-split'))")
            check(abs(k - fin - 0.02) < 0.005, f"{T}: arrow key moves it 2% ({fin:.3f} -> {k:.3f})")
            shot(pg, f"split-focus-{T}", ".tm-col", 0)
            pg.dblclick(".tm-col .tm-split"); pg.wait_for_timeout(350)
            d = pg.evaluate("document.querySelector('.tm-col .tm-split').getAttribute('aria-valuenow')")
            check(d == "50", f"{T}: double-click resets to half ({d})")
            # near the middle it snaps
            pg.dblclick(".tm-col .tm-split"); pg.wait_for_timeout(300)
            info2 = pg.evaluate("(() => { const r = document.querySelector('.tm-col .tm-split').getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; })()")
            pg.mouse.move(info2["x"], info2["y"]); pg.mouse.down(); pg.mouse.move(info2["x"] + (60 if horiz else 0), info2["y"] + (0 if horiz else 40), steps=4)
            pg.mouse.move(info2["x"] + (6 if horiz else 0), info2["y"] + (0 if horiz else 5), steps=3); pg.wait_for_timeout(60)
            snapped = pg.evaluate("document.querySelector('.tm-col').classList.contains('tm-snapped')")
            pg.mouse.up(); pg.wait_for_timeout(200)
            check(snapped and pg.evaluate("document.querySelector('.tm-col .tm-split').getAttribute('aria-valuenow')") == "50", f"{T}: snaps to half near the middle")
            shot(pg, f"terminal-both-{T}")
        # Finished: the card keeps its last picture.
        pg.evaluate("fire('bot_idle', { id: 'nova' })"); pg.wait_for_timeout(700)
        check(pg.evaluate("(document.querySelector('.tme') || {}).dataset ? document.querySelector('.tme').dataset.phase : ''") == "ended", f"{T}: card ended when the bot finished")
        check(pg.evaluate("!!document.querySelector('.tme img.tme-dimg')"), f"{T}: ended card keeps the last picture")
        pg.evaluate("ArgusTerminal && document.querySelector('.tm-shell') && 0")
        pg.close()

        # 2. Narrow chat + states: connecting skeleton, error with Try again, lost with Reconnect, finished.
        for w in (720, 1600):
            pg = page(w, 820, "window.__deskDelay=1500;")
            pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(500)
            pg.evaluate("""fire('bot_step', { id: 'nova', step: { id: 's9', name: 'distro_desktop', plain: 'Starting isolated desktop', args: '{"action":"start"}' } })"""); pg.wait_for_timeout(250)
            check(pg.evaluate("document.querySelector('.tme-veil').dataset.kind") == "skel", f"{T} {w}px: skeleton while connecting")
            pg.evaluate("document.querySelector('.tme').scrollIntoView({block:'center'})")
            shot(pg, f"embed-connecting-{w}-{T}", ".tme")
            pg.wait_for_timeout(1600)
            ov = pg.evaluate("(() => { const c = document.querySelector('.tme'); return [...c.querySelectorAll('*')].filter(e => { const r = e.getBoundingClientRect(), k = c.getBoundingClientRect(); return r.width && (r.right > k.right + 1 || r.left < k.left - 1); }).map(e => e.className).slice(0, 5); })()")
            check(not ov, f"{T} {w}px: nothing overflows the card {ov}")
            pg.hover(".tme-frame"); pg.wait_for_timeout(250)
            shot(pg, f"embed-{w}-{T}", ".tme")
            pg.evaluate("window.__deskDelay = 0; fire('desktop_boot', { instance_id: 'alpine-3', step: 'packages', pct: 18, msg: '' })"); pg.wait_for_timeout(50)
            pg.close()
        pg = page(900, 820, "window.__openFail=true;")
        pg.evaluate("show('bots','nova')"); pg.wait_for_timeout(500)
        pg.evaluate("""fire('bot_step', { id: 'nova', step: { id: 's8', name: 'terminal_env', plain: 'Running in Linux environment', args: '{"action":"run"}' } })"""); pg.wait_for_timeout(700)
        check(pg.evaluate("document.querySelector('.tme-veil').dataset.kind") == "error", f"{T}: error state when its terminal can't open")
        pg.evaluate("document.querySelector('.tme').scrollIntoView({block:'center'})")
        shot(pg, f"embed-error-{T}", ".tme")
        pg.evaluate("window.__openFail = false"); pg.click('.tme-veil [data-v="retry"]'); pg.wait_for_timeout(700)
        check(pg.evaluate("document.querySelector('.tme-veil').hidden"), f"{T}: Try again connects")
        pg.evaluate("fire('term_exit', { tab_id: 't3' })"); pg.wait_for_timeout(300)
        check(pg.evaluate("document.querySelector('.tme-veil').dataset.kind") == "lost", f"{T}: lost state when its terminal closes")
        shot(pg, f"embed-lost-{T}", ".tme")
        pg.click('.tme-veil [data-v="retry"]'); pg.wait_for_timeout(700)
        check(pg.evaluate("document.querySelector('.tme-veil').hidden"), f"{T}: Reconnect works")
        pg.evaluate("fire('bot_idle', { id: 'nova' })"); pg.wait_for_timeout(600)
        shot(pg, f"embed-ended-{T}", ".tme")
        pg.close()
print("\n".join(errs) if errs else "all good")
sys.exit(1 if errs else 0)
