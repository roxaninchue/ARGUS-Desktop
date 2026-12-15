# Screenshots of the Gemini-style account rows (steps.js appInfo/appLine, app.js appMark) with the fake backend:
# a Gmail turn whose first call needs a reconnect and whose next two run. Needs playwright + chromium.
# python3 ci/appsteps_shots.py -> shots/appsteps-*.png
import pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = root / "shots"; out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
errs = []
play = """async () => {
  await newChat(); sendText("Check my mail", []);
  const w = ms => new Promise(r => setTimeout(r, ms));
  fire("tool", { id: "a0", name: "app_tools", args: '{"app":"google"}' }); await w(60);
  fire("tool_done", { id: "a0", result: "Google:\\n- gmail_search (reads)" });
  fire("tool", { id: "a1", name: "app_run", args: '{"name":"gmail_search","summary":"Checking your unread mail","arguments":{"q":"is:unread"}}' }); await w(60);
  fire("tool_done", { id: "a1", result: "Error: the user's Google connection has expired. Argus showed them a Reconnect button." });
  fire("tool", { id: "a2", name: "app_run", args: '{"name":"gmail_search","summary":"Scanning your newsletters to count senders","arguments":{"q":"category:promotions"}}' }); await w(60);
  fire("tool_done", { id: "a2", result: "12 messages" });
  fire("tool", { id: "a3", name: "app_run", args: '{"name":"app_github_list_repos","arguments":{}}' }); await w(60);
  fire("tool_done", { id: "a3", result: "3 repos" });
  fire("tool", { id: "a4", name: "app_run", args: '{"name":"gcal_events","arguments":{}}' });
  await w(400);
}"""
with sync_playwright() as p:
    b = p.chromium.launch()
    for theme in ("dark", "light"):
        pg = b.new_page(viewport={"width": 1280, "height": 820}, device_scale_factor=2)
        pg.on("pageerror", lambda e: errs.append(str(e)))
        pg.add_init_script(f"window.__theme='{theme}';" + mock)
        pg.goto(url); pg.wait_for_timeout(1200)
        pg.evaluate(play)
        pg.wait_for_timeout(500)
        el = pg.query_selector(".msg.argus:last-of-type") or pg.query_selector(".msg.argus")
        (el or pg).screenshot(path=str(out / f"appsteps-{theme}.png"))
        pg.evaluate("document.querySelector('.step.app .head') && document.querySelector('.step.app .head').click()")
        pg.wait_for_timeout(300)
        (pg.query_selector(".msg.argus:last-of-type") or pg).screenshot(path=str(out / f"appsteps-{theme}-open.png"))
    b.close()
print("errors:", errs[:5])
sys.exit(1 if errs else 0)
