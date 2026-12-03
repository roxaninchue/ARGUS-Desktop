# 0.34.0 candidate: screenshots of a file_write approval card with its diff, a file_edit card, and the loop guard's
# row, in light and dark (run: python ci/writes_shots.py [outdir]). Uses ci/mock.js and the app's own event
# handlers (fire('confirm' …), fire('loopguard' …)), so what is drawn is what Go's events draw.
import json, os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else root / "shots"; out.mkdir(parents=True, exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()

CREATE = "--- /dev/null\n+++ b/snake/index.html\n@@ -0,0 +1,9 @@\n+<!doctype html>\n+<html lang=\"en\">\n+<head>\n+  <meta charset=\"utf-8\">\n+  <title>Snake</title>\n+  <link rel=\"stylesheet\" href=\"style.css\">\n+</head>\n+<body><canvas id=\"board\" width=\"400\" height=\"400\"></canvas><script src=\"game.js\"></script></body>\n+</html>"
EDIT = "--- a/pure.go\n+++ b/pure.go\n@@ -12,7 +12,8 @@\n \tstarted := time.Now()\n \tshrink := 0\n-\tfor step := 0; ; step++ {\n-\t\tif step >= 8 {\n+\tguard := &loopGuard{}\n+\tfor step := 0; ; step++ {\n+\t\tif step >= pureMaxSteps {\n \t\t\tline := \"Stopped\"\n \t\t\ta.temit(s, \"delta\", line)\n \t\t\treturn"

errs, shots = [], []
with sync_playwright() as p:
    b = p.chromium.launch(**({"executable_path": os.environ["CHROME"]} if os.environ.get("CHROME") else {}))
    for theme in ("light", "dark"):
        pg = b.new_page(viewport={"width": 1180, "height": 860}, device_scale_factor=1)
        pg.add_init_script(f"window.__theme='{theme}';" + mock)
        pg.on("pageerror", lambda e: errs.append(f"{theme}: page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1200)
        pg.evaluate("""show('work'); fire('turn', {});
          fire('delta', 'I will create the page first.');
          fire('tool', {id: 'w1', name: 'file_write', args: JSON.stringify({path: 'snake/index.html', content: '...'})});
          fire('confirm', {id: 'k1', title: 'Create this file?', detail: 'snake/index.html', kind: 'file', diff: window.__d1});""".replace("window.__d1", json.dumps(CREATE)))
        pg.wait_for_timeout(400)
        card = pg.locator("#log .card.confirm.filecard").last
        if not card.count() or not pg.evaluate("!!document.querySelector('#log .card.confirm .cf-diff .dl.d-add')"):
            errs.append(f"{theme}: no diff on the write card")
        f = out / f"write-card-{theme}.png"; card.screenshot(path=str(f)); shots.append(f)
        pg.screenshot(path=str(out / f"write-card-{theme}-full.png")); shots.append(out / f"write-card-{theme}-full.png")
        if pg.evaluate("!!document.querySelector('#log .card.confirm.filecard .al')"):
            errs.append(f"{theme}: a file card offers Always allow")
        pg.evaluate("[...document.querySelectorAll('#log .card.confirm .yes')].pop().click()")
        pg.evaluate("""fire('tool_done', {id: 'w1', result: 'Wrote 9 lines to snake/index.html (new file).'});
          fire('tool', {id: 'e1', name: 'file_edit', args: JSON.stringify({path: 'pure.go', old_text: 'a', new_text: 'b'})});
          fire('confirm', {id: 'k2', title: 'Edit this file?', detail: 'pure.go', kind: 'file', diff: %s});""" % json.dumps(EDIT))
        pg.wait_for_timeout(300)
        card = pg.locator("#log .card.confirm.filecard").last
        f = out / f"edit-card-{theme}.png"; card.screenshot(path=str(f)); shots.append(f)
        pg.evaluate("[...document.querySelectorAll('#log .card.confirm .yes')].pop().click()")
        # The loop guard: three near-identical reads (the third runs, noted), then a sixth command that doesn't run.
        pg.evaluate("""fire('tool_done', {id: 'e1', result: 'Edited pure.go: 2 lines replaced with 3.'});
          for (let i = 1; i <= 3; i++) {
            fire('tool', {id: 'r' + i, name: 'file_read', args: JSON.stringify({path: 'loopguard.go', offset: i === 3 ? 2 : 1})});
            if (i === 3) fire('loopguard', {id: 'r3', name: 'file_read', count: 3, sim: 89, ran: true});
            fire('tool_done', {id: 'r' + i, result: '    1  package main' + (i === 3 ? '\\n[Same as 2 earlier calls this turn (~89% alike).]' : '')});
          }
          for (let i = 1; i <= 6; i++) {
            fire('tool', {id: 'c' + i, name: 'run_shell', args: JSON.stringify({command: 'go test ./... -run TestEval' + (i % 2)})});
            if (i >= 3) fire('loopguard', {id: 'c' + i, name: 'run_shell', count: i, sim: 97, ran: i < 6});
            fire('tool_done', {id: 'c' + i, result: i < 6 ? 'exit 1 · ~/code\\nFAIL TestEval' : 'Not run: this call matches 5 earlier calls this turn.'});
          }
          fire('delta', '\\n\\nThe eval test still fails on the same line.'); fire('done', {seconds: 21});""")
        pg.wait_for_timeout(500)
        rows = pg.evaluate("[...document.querySelectorAll('#log .loopg')].map(r => r.innerText)")
        if len(rows) != 2 or "×6 (run_shell)" not in rows[-1] or "Not run." not in rows[-1]:
            errs.append(f"{theme}: loop guard rows {rows}")
        pg.evaluate("document.querySelectorAll('#log .msg.argus').forEach(m => m.classList.remove('hidesteps'))")
        el = pg.locator("#log .loopg").last
        el.scroll_into_view_if_needed(); pg.wait_for_timeout(150)
        box = pg.evaluate("""() => { const z = [...document.querySelectorAll('#log .loopg')].pop();
          const r = z.parentElement.getBoundingClientRect(); return {x: r.x, y: Math.max(0, r.y), w: r.width, h: Math.min(r.height, 820)}; }""")
        f = out / f"loopguard-{theme}.png"
        pg.screenshot(path=str(f), clip={"x": box["x"] - 8, "y": box["y"], "width": min(box["w"] + 16, 1180), "height": box["h"]}); shots.append(f)
        f = out / f"loopguard-{theme}-row.png"; el.screenshot(path=str(f)); shots.append(f)
        pg.close()
    b.close()
for s in shots: print(s)
print("\n".join(errs) if errs else "no errors")
sys.exit(1 if errs else 0)
