# Screenshots of the OS shell (docs/design/OS-SHELL-PLAN.md) with the fake backend: Desktop mode, the rail and
# app windows (step 4). Needs playwright + chromium. python3 ci/osshell_shots.py -> shots/os-*.png
import pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = root / "shots"; out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
users = "window.__users={show:false,current:'u1',users:[{id:'u1',name:'Finn',current:true,signed_in:true}]};"
errs = []
with sync_playwright() as p:
    b = p.chromium.launch()
    pg = b.new_page(viewport={"width": 1600, "height": 940}, device_scale_factor=1)
    pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.add_init_script("window.__theme='dark';window.__desktop=true;" + users + mock)
    pg.goto(url); pg.wait_for_selector("#osRail"); pg.wait_for_timeout(1200)
    shot = lambda n: (pg.wait_for_timeout(700), pg.screenshot(path=str(out / n)))

    # 1. Chat with Terminal beside it: the Dock's side pane is now a window snapped to the right half.
    pg.evaluate("Dock.open('terminal')"); shot("os-1-chat-terminal-beside.png")

    # 2. Floating app windows over the wallpaper on workspace 2: Files and Settings, Settings in front.
    pg.keyboard.press("Control+2"); pg.wait_for_timeout(300)
    pg.evaluate("show('files')"); pg.wait_for_timeout(400)
    pg.evaluate("show('settings', 'appearance')"); shot("os-2-floating-windows.png")

    # 3. Workspace 3: a snapped quarter layout (Files, Browser, Settings) around the desktop centre.
    pg.keyboard.press("Control+3"); pg.wait_for_timeout(300)
    pg.evaluate("show('files')"); pg.evaluate("ArgusWM.snap('files', 'tl')")
    pg.evaluate("show('memory')"); pg.evaluate("ArgusWM.snap('memory', 'bl')")
    pg.evaluate("show('jobs')"); pg.evaluate("ArgusWM.snap('jobs', 'right')")
    shot("os-3-snapped-quarters.png")

    # 4. An empty workspace: the desktop centre, with the rail marking 1-3 as in use.
    pg.keyboard.press("Control+4"); shot("os-4-empty-workspace.png")

    # 5. The launcher (step 5) over the empty desktop: "set" finds apps, settings and actions.
    pg.keyboard.press("Control+Space"); pg.wait_for_timeout(300); pg.keyboard.type("set"); shot("os-5-launcher.png")
    # 6. Message search: a query that matches what was said in a chat.
    pg.fill(".ol-in", ""); pg.keyboard.type("postgres"); pg.wait_for_timeout(500); shot("os-6-launcher-messages.png")
    # 7. Notifications (step 6): two toasts at the top right over workspace 3, the bell counting them.
    pg.keyboard.press("Escape"); pg.keyboard.press("Control+3"); pg.wait_for_timeout(300)
    pg.evaluate("""() => { const now = new Date().toISOString(), f = e => (window.__ev.notified || []).forEach(x => x(e));
      f({ id: 's1', kind: 'job', title: 'Scheduled job \u201cbackup-notes\u201d finished', body: 'Sent 1,204 files to the NAS.', at: now });
      f({ id: 's2', kind: 'task', title: 'Argus finished', body: 'All 42 tests pass now. The rounding fix is in price.ts.', chat: 'c1', at: now }); }""")
    shot("os-7-notifications.png")
    # 8. The history panel from the bell.
    pg.click("#osRail .or-bell"); shot("os-8-notification-panel.png")
    b.close()
print("\n".join(errs) if errs else "no page errors")
sys.exit(1 if errs else 0)
