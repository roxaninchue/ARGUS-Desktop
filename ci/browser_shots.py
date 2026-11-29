# 0.24.4 Browser view with a real browser behind it. Start the bridge first:
#   BROWSER_BRIDGE=127.0.0.1:8765 ARGUS_BROWSER_BIN=<chrome> go test -tags webkit2_41 -run TestBrowserBridge -timeout 20m .
# then: python ci/browser_shots.py   (OUT=dir, THEMES=dark,light)
import os, pathlib, sys, json, urllib.request
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(os.environ.get("OUT", root / "shots")); out.mkdir(exist_ok=True)
B = os.environ.get("BRIDGE", "http://127.0.0.1:8765")
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
rdash = (root / "internal" / "router" / "web" / "index.html").as_uri()
rstate = (root / "ci" / "router-state.json").read_text()
mock = f"window.__routerDash='{rdash}';window.__routerState={rstate};" + mock
BRIDGE = """
(() => { const B = %s;
  const add = () => { const A = window.go && window.go.main && window.go.main.App; if (!A || !window.fire) return setTimeout(add, 5);
    for (const m of ["BrowserOpen","BrowserClose","BrowserResize","BrowserNavigate","BrowserNav","BrowserSend","BrowserCopy","BrowserTabs","BrowserNewTab","BrowserSwitchTab","BrowserCloseTab","BrowserTakeOver"])
      A[m] = async (...args) => (await fetch(B + "/call/" + m, { method: "POST", body: JSON.stringify(args) })).json();
    const es = new EventSource(B + "/events"); es.onmessage = e => { const m = JSON.parse(e.data); window.fire(m.name, m.data); };
  }; add(); })();
""" % json.dumps(B)
urllib.request.install_opener(urllib.request.build_opener(urllib.request.ProxyHandler({})))
def tool(args):
    return urllib.request.urlopen(urllib.request.Request(B + "/tool", data=json.dumps(args).encode(), method="POST"), timeout=60).read().decode()
errs = []
site = os.environ.get("SITE", "http://127.0.0.1:8899/")
with sync_playwright() as p:
    b = p.chromium.launch()
    for theme in (os.environ.get("THEMES") or "dark").split(","):
        pg = b.new_page(viewport={"width": 1280, "height": 820})
        pg.add_init_script(f"window.__theme='{theme}';" + mock + BRIDGE)
        pg.on("pageerror", lambda e: errs.append(f"page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1200)
        pg.evaluate("show('browser')"); pg.wait_for_timeout(2500)
        pg.screenshot(path=str(out / f"browser-{theme}-home.png"))
        pg.fill(".ab-addr", site); pg.press(".ab-addr", "Enter"); pg.wait_for_timeout(4000)
        pg.screenshot(path=str(out / f"browser-{theme}-page.png"))
        # user scrolls with the wheel and clicks a link
        pg.mouse.move(700, 500); pg.mouse.wheel(0, 600); pg.wait_for_timeout(1200)
        pg.screenshot(path=str(out / f"browser-{theme}-scrolled.png"))
        st = pg.evaluate("ArgusBrowser.state")
        print(theme, "url:", st.get("url"), "title:", st.get("title"), "tabs:", len(st.get("tabs", [])))
        if not st.get("title"): errs.append("title not shown: %s" % st.get("title"))
        # Argus drives: open a page by the tool while the view is open; take a shot mid-action
        import threading
        res = {}
        th = threading.Thread(target=lambda: res.setdefault("o", tool({"action": "open", "url": os.environ.get("SITE2", "http://127.0.0.1:8899/menu.html")})))
        th.start(); pg.wait_for_timeout(700)
        pg.screenshot(path=str(out / f"browser-{theme}-argus.png")); th.join(); pg.wait_for_timeout(1500)
        print("tool:", res.get("o", "")[:160].replace("\n", " | "))
        pg.screenshot(path=str(out / f"browser-{theme}-after.png"))
        # take over
        pg.evaluate("ArgusBrowser.state"); pg.evaluate("go.main.App.BrowserTakeOver(true).then(v => fire('browser_state', v))"); pg.wait_for_timeout(500)
        pg.screenshot(path=str(out / f"browser-{theme}-taken.png"))
        pg.evaluate("go.main.App.BrowserTakeOver(false).then(v => fire('browser_state', v))"); pg.wait_for_timeout(300)
        # new tab
        pg.click(".ab-tadd"); pg.wait_for_timeout(1200)
        pg.screenshot(path=str(out / f"browser-{theme}-newtab.png"))
        n = len(pg.evaluate("ArgusBrowser.state").get("tabs", []))
        if n < 2: errs.append("new tab missing")
        pg.click(".ab-tab.on .ab-tx"); pg.wait_for_timeout(800)
        pg.evaluate("BrowserClose = null; show('work')")
    b.close()
print("\n".join(errs) or "ok"); sys.exit(1 if errs else 0)
