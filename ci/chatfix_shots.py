# 0.24.4 checks: words before a card stay above it; inline-step parts render cards and stay stacked.
import os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(os.environ.get("OUT", root / "shots")); out.mkdir(exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
rdash = (root / "internal" / "router" / "web" / "index.html").as_uri()
rstate = (root / "ci" / "router-state.json").read_text()
mock = f"window.__routerDash='{rdash}';window.__routerState={rstate};" + mock
A = r"""Alright, here's the full picture of what's eating space and creating noise on your machine:

:::card Biggest Space Hogs
| Item | Size | Notes |
|---|---|---|
| `~/.cache` | 59 GB | caches |
| `~/Downloads` | 12 GB | old installers |
| Docker images/containers/build cache | 9 GB | `docker system prune` |
:::

:::card Quick Clean Script
```bash
# 1. Empty trash
rm -rf ~/.local/share/Trash/*
# 2. NPM cache
npm cache clean --force
```
:::

The **59 GB** `.cache` is the monster. Let me peek inside to see what's dominating:"""
B = r"""Found the culprits. Here's your **clean-up priority list**:

:::card Details
| Cache | Size | What it is | Safe to trim? |
|---|---|---|---|
| `~/.cache/huggingface` | 21 GB | ML model downloads | Yes — delete unused models |
| `~/.cache/uv` | 15 GB | Python package cache | Yes — `uv cache clean` |
| `~/.cache/pip` | 3.3 GB | Python package cache | Yes — `pip cache purge` |
:::

Want me to run any of these, or investigate the HuggingFace models first?"""
errs = []
with sync_playwright() as p:
    b = p.chromium.launch()
    for theme in (os.environ.get("THEMES") or "dark").split(","):
        pg = b.new_page(viewport={"width": 1280, "height": 900})
        pg.add_init_script(f"window.__theme='{theme}';" + mock)
        pg.on("pageerror", lambda e: errs.append(f"page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1200)
        pg.evaluate("""async ([a, bb]) => { show('work'); await newChat(); sendText("Clean up my disk", []);
          fire('delta', 'Those ran in the Alpine instance, not your actual PC. Let me run them on your host machine.');
          fire('tool', {id: 's1', name: 'run_shell', args: '{"command":"du -sh ~/.cache"}'}); fire('tool_done', {id: 's1', result: '59G'});
          for (const ch of a.match(/[\\s\\S]{1,40}/g)) fire('delta', ch);
          fire('tool', {id: 's2', name: 'run_shell', args: '{"command":"du -sh ~/.cache/*"}'}); fire('tool_done', {id: 's2', result: 'ok'});
          for (const ch of bb.match(/[\\s\\S]{1,40}/g)) fire('delta', ch);
          fire('done', {seconds: 535}); }""", [A, B])
        pg.wait_for_timeout(600)
        r = pg.evaluate("""() => { const t = [...document.querySelectorAll('#log .msg.argus')].pop();
          const segs = [...t.querySelectorAll('.md.mdseg, .md:not(.mdseg):not(.abody):not(.short)')];
          const raw = t.innerText.includes(':::');
          const kids = [...t.querySelectorAll('.md.hascards > *')].map(e => e.className.split(' ')[0] + ':' + e.innerText.slice(0, 30).replace(/\\n/g, ' '));
          const disp = [...t.querySelectorAll('.mdseg')].map(e => getComputedStyle(e).display);
          return { raw, kids, disp }; }""")
        print(theme, r)
        if r["raw"]: errs.append("raw ::: markers shown")
        if any(d != "block" for d in r["disp"]): errs.append("segment not block: %s" % r["disp"])
        last = [k for k in r["kids"]][-3:]
        if not (last[0].startswith("short:Found") and last[1].startswith("acard")): errs.append("lead not above card: %s" % last)
        t = pg.locator("#log .msg.argus").last
        t.scroll_into_view_if_needed(); pg.wait_for_timeout(200)
        pg.screenshot(path=str(out / f"chatfix-{theme}.png"), full_page=False)
        pg.evaluate("document.querySelector('#log').scrollTop = 0")
        pg.evaluate("[...document.querySelectorAll('#log .msg.argus')].pop().scrollIntoView({block:'start'})"); pg.wait_for_timeout(200)
        pg.screenshot(path=str(out / f"chatfix-{theme}-top.png"))
    b.close()
print("\n".join(errs) or "ok"); sys.exit(1 if errs else 0)
