# 0.35.0 candidate: screenshots of Stage 4 job steps (a server started as a job, job_log, job_input, job_stop) and a
# job_input approval card, in light and dark (run: python ci/jobs_shots.py [outdir]). Uses ci/mock.js and the app's
# own event handlers (fire('tool' …), fire('confirm' …)), so what is drawn is what Go's events draw.
import json, os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else root / "shots"; out.mkdir(parents=True, exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()

errs, shots = [], []
with sync_playwright() as p:
    b = p.chromium.launch(**({"executable_path": os.environ["CHROME"]} if os.environ.get("CHROME") else {}))
    for theme in ("light", "dark"):
        pg = b.new_page(viewport={"width": 1180, "height": 860}, device_scale_factor=1)
        pg.add_init_script(f"window.__theme='{theme}';" + mock)
        pg.on("pageerror", lambda e: errs.append(f"{theme}: page error: {e}"))
        pg.goto(url); pg.wait_for_timeout(1200)
        pg.evaluate("""show('work'); fire('turn', {});
          fire('delta', 'Starting the dev server.');
          fire('tool', {id: 's1', name: 'run_shell', args: JSON.stringify({command: 'npm run dev'})});
          fire('tool_done', {id: 's1', result: 'Job 2 started: npm run dev. It is running (3s) and serves on http://localhost:5173. First output:\\n  VITE v5.4.2  ready in 412 ms\\n  ➜  Local:   http://localhost:5173/'});
          fire('tool', {id: 'l1', name: 'job_log', args: JSON.stringify({id: 2})});
          fire('tool_done', {id: 'l1', result: 'Job 2 is running (41s) and serves on http://localhost:5173. Last 2 lines:\\n  ➜  Local:   http://localhost:5173/\\n  page reload src/App.tsx'});
          fire('tool', {id: 'i1', name: 'job_input', args: JSON.stringify({id: 2, text: 'r'})});
          fire('confirm', {id: 'k1', title: 'Send this to job 2?', detail: 'r', kind: 'input', job: 2, job_cmd: 'npm run dev'});""")
        pg.wait_for_timeout(400)
        card = pg.locator("#log .card.confirm.inputcard").last
        if not card.count() or "Job 2" not in card.inner_text() or "npm run dev" not in card.inner_text():
            errs.append(f"{theme}: the input card doesn't name its job")
        if pg.evaluate("!!document.querySelector('#log .card.confirm.inputcard .al')"):
            errs.append(f"{theme}: an input card offers Always allow")
        f = out / f"job-input-card-{theme}.png"; card.screenshot(path=str(f)); shots.append(f)
        pg.screenshot(path=str(out / f"job-input-card-{theme}-full.png")); shots.append(out / f"job-input-card-{theme}-full.png")
        pg.evaluate("[...document.querySelectorAll('#log .card.confirm .yes')].pop().click()")
        pg.evaluate("""fire('tool_done', {id: 'i1', result: 'Sent 1 line to job 2. Output since:\\n  restarting server…'});
          fire('tool', {id: 'x1', name: 'job_stop', args: JSON.stringify({id: 2})});
          fire('tool_done', {id: 'x1', result: 'Stopped job 2.'});
          fire('tool', {id: 'u1', name: 'job_log', args: JSON.stringify({id: 7})});
          fire('tool_done', {id: 'u1', result: 'No job 7 in this chat.'});
          fire('delta', '\\n\\nThe dev server ran on http://localhost:5173 and is stopped now.'); fire('done', {seconds: 48});""")
        pg.wait_for_timeout(500)
        pg.evaluate("document.querySelectorAll('#log .msg.argus').forEach(m => m.classList.remove('hidesteps'))")
        # open the step list if it folded
        pg.evaluate("""[...document.querySelectorAll('#log .msg.argus .worked, #log .msg.argus .wk, #log .msg.argus .steps-toggle')].forEach(b => { try { if (b.getAttribute('aria-expanded') === 'false') b.click(); } catch (e) {} })""")
        pg.wait_for_timeout(300)
        rows = [" ".join(r.split()) for r in pg.evaluate("[...[...document.querySelectorAll('#log .msg.argus')].pop().querySelectorAll('.step .ph')].map(r => r.innerText)")]
        for want in ("Started the dev server job 2", "Read job 2's output", "Sent input to job 2", "Stopped job 2", "Didn't read job 7's output"):
            if not any(want in r for r in rows):
                errs.append(f"{theme}: no row {want!r} in {rows}")
        box = pg.evaluate("""() => { const s = [...[...document.querySelectorAll('#log .msg.argus')].pop().querySelectorAll('.step')].filter(x => x.offsetParent);
          if (!s.length) return null; const a = s[0].getBoundingClientRect(), z = s[s.length - 1].getBoundingClientRect();
          return {x: a.x, y: a.y, w: Math.max(a.width, z.width), h: z.bottom - a.y}; }""")
        f = out / f"job-steps-{theme}.png"
        if box:
            pg.screenshot(path=str(f), clip={"x": max(0, box["x"] - 8), "y": max(0, box["y"] - 8), "width": min(box["w"] + 16, 1180), "height": min(box["h"] + 16, 840)})
        else:
            errs.append(f"{theme}: no visible steps"); pg.screenshot(path=str(f))
        shots.append(f)
        pg.screenshot(path=str(out / f"job-steps-{theme}-full.png"), full_page=True); shots.append(out / f"job-steps-{theme}-full.png")
        pg.close()
    b.close()
for s in shots: print(s)
print("\n".join(errs) if errs else "no errors")
sys.exit(1 if errs else 0)
