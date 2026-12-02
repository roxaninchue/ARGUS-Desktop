# 0.28.0 multiple chats (chats.js, mainchats.go) and the side panels lining up. Asserts and saves shots/chats-*.png.
#   python3 ci/chats_shots.py            (THEMES=dark,light; CHROME=/path/to/chromium optional)
import os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(os.environ.get("OUT", root / "shots")); out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
rdash = (root / "internal" / "router" / "web" / "index.html").as_uri()
mock = f"window.__routerDash='{rdash}';window.__routerState={(root / 'ci' / 'router-state.json').read_text()};" + mock
url = (root / "frontend" / "dist" / "index.html").as_uri()
errs = []
def ok(c, m):
    if not c: errs.append(m)
titles = "[...document.querySelectorAll('#teamRail .mc-t')].map(e=>e.textContent)"
with sync_playwright() as p:
    b = p.chromium.launch(executable_path=os.environ["CHROME"]) if os.environ.get("CHROME") else p.chromium.launch()
    for theme in (os.environ.get("THEMES") or "dark,light").split(","):
        pg = b.new_page(viewport={"width": 1600, "height": 940})
        pg.add_init_script(f"window.__theme='{theme}';localStorage.setItem('argus-overview-rail','open');" + mock)
        pg.on("pageerror", lambda e: errs.append(f"page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1400); pg.evaluate("Shell.go('chat')"); pg.wait_for_timeout(700)
        # the rail opens on Chats: sections by day, the open chat marked, project and older chats listed
        secs = pg.evaluate("[...document.querySelectorAll('#teamRail .mc-sec')].map(e=>e.textContent)")
        ok(secs == ["Today", "Yesterday", "Previous 7 days", "Older"], f"sections {secs}")
        ok(pg.evaluate("document.querySelector('#teamRail .mc-row.on .mc-t').textContent") == "HomeGlow Tests and Fixes", "the open chat is marked")
        ok(pg.evaluate("!!document.querySelector('#teamRail .rt-tab.mcdot')"), "a dot on Chats for an unseen reply")
        # the panels line up: same top, 14px gutters, no band behind the chat column
        r = pg.evaluate("""(()=>{const g=s=>document.querySelector(s).getBoundingClientRect();const a=g('#teamRail .rt-inner'),o=g('#overviewRail .ov-card');
          return [a.top,o.top,a.left,innerWidth-o.right,getComputedStyle(document.querySelector('.chatpane')).backgroundColor]})()""")
        ok(abs(r[0] - r[1]) < 1 and abs(r[2] - 14) < 1 and abs(r[3] - 14) < 1, f"panels line up {r}")
        ok(r[4] in ("rgba(0, 0, 0, 0)", "transparent"), f"chat column paints no band: {r[4]}")
        pg.screenshot(path=str(out / f"chats-list-{theme}.png"))
        # an older chat opens read-only; Go to newest goes back
        pg.click("#teamRail .mc-row:has-text('Postgres Backup Plan') .mc-open"); pg.wait_for_timeout(500)
        ok(pg.evaluate("OneChat.state.readOnly && !!document.querySelector('.mc-ro') && document.querySelector('.chatpane').classList.contains('mc-readonly')"), "older chat is read-only")
        ok(pg.evaluate("document.querySelectorAll('#log .msg.user').length") == 1, "only that chat's messages show")
        ok(pg.evaluate("[...document.querySelectorAll('#log .ga[data-a=retry]')].every(e=>getComputedStyle(e).display==='none')"), "no Retry in a read-only chat")
        ok(not pg.evaluate("!!document.querySelector('#teamRail .rt-tab.mcdot')"), "opening it clears the dot")
        pg.screenshot(path=str(out / f"chats-older-{theme}.png"))
        pg.click(".mc-robtn"); pg.wait_for_timeout(400)
        ok(not pg.evaluate("OneChat.state.readOnly") and not pg.evaluate("!!document.querySelector('.mc-ro')"), "back to the newest chat")
        # rename / delete + undo from the row menu
        pg.hover("#teamRail .mc-row:has-text('Kitchen')"); pg.click("#teamRail .mc-row:has-text('Kitchen') .mc-more"); pg.wait_for_timeout(200)
        ok(pg.evaluate("[...document.querySelectorAll('.mc-mi')].map(e=>e.textContent)") == ["Rename", "Copy", "Delete"], "row menu")
        pg.screenshot(path=str(out / f"chats-menu-{theme}.png"))
        pg.click(".mc-mi:has-text('Rename')"); pg.fill(".mc-ren", "Kitchen redo"); pg.keyboard.press("Enter"); pg.wait_for_timeout(300)
        ok("Kitchen redo" in pg.evaluate(titles), "renamed")
        pg.hover("#teamRail .mc-row:has-text('Kitchen redo')"); pg.click("#teamRail .mc-row:has-text('Kitchen redo') .mc-more"); pg.click(".mc-mi:has-text('Delete')"); pg.wait_for_timeout(300)
        ok("Kitchen redo" not in pg.evaluate(titles) and pg.evaluate("document.querySelector('.mc-undo.show') && document.querySelector('.mc-undo').textContent.includes('Chat deleted')"), "deleted with Undo")
        pg.screenshot(path=str(out / f"chats-undo-{theme}.png"))
        pg.click(".mc-ubtn"); pg.wait_for_timeout(300)
        ok("Kitchen redo" in pg.evaluate(titles), "Undo brings it back")
        # search over words with a snippet
        pg.fill("#teamRail .mc-q", "K40"); pg.wait_for_timeout(400)
        rows = pg.evaluate("[...document.querySelectorAll('#teamRail .mc-row')].map(e=>e.innerText)")
        ok(len(rows) == 1 and "K40,000" in rows[0], f"search {rows}")
        pg.fill("#teamRail .mc-q", "zzzz"); pg.wait_for_timeout(400)
        ok(pg.evaluate("document.querySelector('#teamRail .mc-empty').textContent") == "No chats match.", "no match")
        pg.fill("#teamRail .mc-q", ""); pg.wait_for_timeout(300)
        # ✎ New chat opens an empty chat; again on it stays put
        pg.click("#teamRail .rt-newchat"); pg.wait_for_timeout(500)
        g = pg.evaluate("OneChat.state.chat")
        ok(pg.evaluate("!!document.querySelector('#log .hero')"), "a new chat opens empty")
        pg.keyboard.press("Control+n"); pg.wait_for_timeout(400)
        ok(pg.evaluate("OneChat.state.chat") == g, "New chat on an empty chat stays put")
        # compact rail: Chats and New chat buttons
        pg.click("#teamRail [data-a=compact]"); pg.wait_for_timeout(300)
        ok(pg.evaluate("!!document.querySelector('#teamRail .rt-cchats') && !!document.querySelector('#teamRail .rt-compact [data-a=newchat]')"), "compact rail keeps Chats and New chat")
        pg.screenshot(path=str(out / f"chats-compact-{theme}.png"))
        pg.click("#teamRail .rt-cchats"); pg.wait_for_timeout(300)
        ok(pg.evaluate("!!document.querySelector('#teamRail .mc-list')"), "Chats opens the list")
        pg.close()
    b.close()
print("\n".join(errs) if errs else "no failures")
sys.exit(1 if errs else 0)
