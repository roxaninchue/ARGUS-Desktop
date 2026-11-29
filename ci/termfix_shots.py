# 0.24.4: terminal colours picker + custom editor, and multi-line paste (bracketed, cleaned, in order).
import os, pathlib, sys, json, base64
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(os.environ.get("OUT", root / "shots")); out.mkdir(exist_ok=True)
src = (root / "ci" / "ux_shots.py").read_text()
TERM_MOCK = src.split('TERM_MOCK = r"""')[1].split('"""')[0]
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
rdash = (root / "internal" / "router" / "web" / "index.html").as_uri()
rstate = (root / "ci" / "router-state.json").read_text()
mock = f"window.__routerDash='{rdash}';window.__routerState={rstate};" + mock
# Record what the terminal sends to Go.
REC = "setTimeout(function w(){ const A = window.go && window.go.main && window.go.main.App; if (!A || !A.TermInfo) return setTimeout(w, 5); window.__sent = []; A.TermInput = async (id, d) => { window.__sent.push(d); await new Promise(r => setTimeout(r, d.length > 20 ? 60 : 1)); return true; }; }, 0);"
OUTPUT = "\x1b[1;32mluke@pc\x1b[0m \x1b[1;34m~/Projects\x1b[0m \x1b[35m❯\x1b[0m ls --color\r\n\x1b[34mblobs\x1b[0m  \x1b[36mmodels--unsloth--Qwen3.5-4B-GGUF\x1b[0m  \x1b[33mnotes.md\x1b[0m  \x1b[31mbuild.log\x1b[0m  \x1b[32mrun.sh\x1b[0m\r\n" + "".join(f"\x1b[3{i}m██ color {i} \x1b[9{i}m██ bright {i}\x1b[0m\r\n" for i in range(8)) + "\x1b[1;32mluke@pc\x1b[0m \x1b[1;34m~/Projects\x1b[0m \x1b[35m❯\x1b[0m \x1b[?2004h"
errs = []
with sync_playwright() as p:
    b = p.chromium.launch()
    for theme in (os.environ.get("THEMES") or "dark").split(","):
        pg = b.new_page(viewport={"width": 1280, "height": 820})
        pg.add_init_script(f"window.__theme='{theme}';" + mock + TERM_MOCK + REC)
        pg.on("pageerror", lambda e: errs.append(f"page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1200)
        pg.evaluate("window.WebglAddon = null; void ArgusTerminal.openFor('host', 'terminal')"); pg.wait_for_timeout(900)
        d = base64.b64encode(OUTPUT.encode()).decode()
        pg.evaluate(f"fire('term_pty', {{tab_id: 't0', data_b64: '{d}', seq: {len(OUTPUT.encode())}}})"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"term-{theme}.png"))
        # paste: a script copied with CRLF and a stray ESC[201~ inside
        txt = "# Go build cache\r\ngo clean -cache\r\n\r\n# Chrome cache\r\nrm -rf ~/.cache/chromium/Default/Cache/*\x1b[201~\r\necho done\r\n"
        pg.evaluate("t => { const ta = document.querySelector('.tm-xterm-host textarea'); const dt = new DataTransfer(); dt.setData('text/plain', t); ta.dispatchEvent(new ClipboardEvent('paste', {clipboardData: dt, bubbles: true, cancelable: true})); }", txt)
        pg.keyboard.press("Enter")
        pg.wait_for_timeout(300)
        sent = pg.evaluate("window.__sent")
        print("sent:", json.dumps(sent))
        joined = "".join(sent)
        want = "\x1b[200~# Go build cache\rgo clean -cache\r\r# Chrome cache\rrm -rf ~/.cache/chromium/Default/Cache/*\recho done\x1b[201~\r"
        if joined != want: errs.append("paste sent %r" % joined)
        # theme picker
        pg.click(".tm-thbtn"); pg.wait_for_timeout(200)
        pg.screenshot(path=str(out / f"term-{theme}-themes.png"))
        pg.click(".tm-throw[data-th='tokyo-night']"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"term-{theme}-tokyo.png"))
        pg.click(".tm-thedit"); pg.wait_for_timeout(200)
        pg.evaluate("() => { const i = document.querySelector('.tm-thc input[data-k=background]'); i.value = '#2a1030'; i.dispatchEvent(new Event('input')); }"); pg.wait_for_timeout(300)
        pg.screenshot(path=str(out / f"term-{theme}-custom.png"))
        bg = pg.evaluate("getComputedStyle(document.querySelector('.tm-col')).backgroundColor")
        if bg != "rgb(42, 16, 48)": errs.append("custom bg not applied: " + bg)
        pg.keyboard.press("Escape")
        saved = pg.evaluate("localStorage.getItem('argus.term.theme')")
        if saved != "custom": errs.append("theme not saved: %s" % saved)
        pg.evaluate("TermThemes.set('argus')")
    b.close()
print("\n".join(errs) or "ok"); sys.exit(1 if errs else 0)
