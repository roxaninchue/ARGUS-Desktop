# Unreleased (Finn, 12 Dec 2026): Background Tasks' × and Clear in a real browser engine (run: python ci/jobsremove_shots.py
# [outdir]; WEBKIT=1 also runs WebKit, the engine of the macOS app). Uses ci/mock.js with a stand-in for the Go side
# (JobDismiss / JobsClear, the rules of jobs_dismiss_app.go). Checks: the × is hidden until the row is hovered, shows
# on hover and on keyboard focus, sits at the row's right edge inside the card, removes the row without opening the
# Jobs page; Clear sits by the count, removes finished jobs only and then hides. Screenshots in light and dark.
import os, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else root / "shots"; out.mkdir(parents=True, exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
fake = """
(() => {
  const B = window.__jobsB = { jobs: [
    { id: 1, state: 'exited -1', cmd: 'perchm login google 2>&1' },
    { id: 2, state: 'exited 0', cmd: 'perch login github 2>&1' },
    { id: 3, state: 'running 4m12s', cmd: 'pnpm dev' }], calls: [], killed: [], opened: [] };
  const list = () => B.jobs.length ? B.jobs.map(j => `Job ${j.id} [${j.state}] ${j.cmd}\\n   ok`).join('\\n') : 'No background jobs.';
  const A = window.go.main.App;
  A.Jobs = async () => list();
  A.JobDismiss = async id => { B.calls.push(['dismiss', id]); const j = B.jobs.find(x => x.id === id);
    if (!j) return { removed: false, error: `No job ${id}.` }; const r = /^running/.test(j.state); if (r) B.killed.push(id);
    B.jobs = B.jobs.filter(x => x !== j); return { removed: true, stopped: r }; };
  A.JobsClear = async () => { B.calls.push(['clear']); const n = B.jobs.length; B.jobs = B.jobs.filter(j => !/^exited/.test(j.state)); return n - B.jobs.length; };
})();
"""

errs, shots, checks = [], [], 0
def check(cond, msg):
    global checks
    checks += 1
    if not cond: errs.append(msg)

engines = ["chromium"] + (["webkit"] if os.environ.get("WEBKIT") else [])
with sync_playwright() as p:
    for eng in engines:
        b = getattr(p, eng).launch()
        for theme in ("dark", "light"):
            tag = f"{eng}/{theme}"
            pg = b.new_page(viewport={"width": 1400, "height": 900}, device_scale_factor=2)
            pg.add_init_script(f"window.__theme='{theme}'; localStorage.setItem('argus-overview-rail','open');" + mock)
            pg.on("pageerror", lambda e, tag=tag: errs.append(f"{tag}: page error: {e}"))
            pg.goto(url); pg.wait_for_timeout(900)
            pg.evaluate(fake)
            pg.evaluate("Rails.refreshOverview()"); pg.wait_for_timeout(300)
            pg.evaluate("window.__realShow = window.show; window.show = v => { __jobsB.opened.push(v); return Promise.resolve(); }; 0")  # ; 0: an expression that ends in a function gets called
            sec = pg.locator("#overviewRail .ov-sec", has_text="Background Tasks")
            rows = sec.locator(".ov-jrow")
            check(rows.count() == 3, f"{tag}: want 3 rows, got {rows.count()}")
            x0 = rows.nth(0).locator(".ov-x")
            op = lambda loc: float(loc.evaluate("e => getComputedStyle(e).opacity"))
            pg.mouse.move(5, 890); pg.wait_for_timeout(200)
            check(op(x0) == 0, f"{tag}: × visible without hover ({op(x0)})")
            f = out / f"jobs-remove-{eng}-{theme}-idle.png"; sec.screenshot(path=str(f)); shots.append(f)
            rows.nth(0).hover(); pg.wait_for_timeout(450)
            check(op(x0) >= 0.99, f"{tag}: × not shown on hover ({op(x0)})")
            rb, xb = rows.nth(0).bounding_box(), x0.bounding_box()
            check(xb and rb and abs((rb["x"] + rb["width"]) - (xb["x"] + xb["width"])) <= 8 and xb["y"] >= rb["y"] - 1 and xb["y"] + xb["height"] <= rb["y"] + rb["height"] + 1,
                  f"{tag}: × not at the row's right edge: row {rb} x {xb}")
            check(pg.evaluate("e => { const r = e.getBoundingClientRect(); const t = document.elementFromPoint(r.x + r.width/2, r.y + r.height/2); return !!t && !!t.closest('.ov-x'); }", x0.element_handle()),
                  f"{tag}: × is covered by something else")
            f = out / f"jobs-remove-{eng}-{theme}-hover.png"; sec.screenshot(path=str(f)); shots.append(f)
            # Keyboard: focus the row's button and Tab to its ×.
            pg.mouse.move(5, 890); pg.wait_for_timeout(150)
            rows.nth(1).locator(".ov-task").focus(); pg.keyboard.press("Tab"); pg.wait_for_timeout(450)
            focused = pg.evaluate("document.activeElement && document.activeElement.getAttribute('aria-label')")
            check(focused == "Remove task", f"{tag}: Tab from the row doesn't reach its × ({focused})")
            check(op(rows.nth(1).locator(".ov-x")) >= 0.99, f"{tag}: focused × not visible")
            f = out / f"jobs-remove-{eng}-{theme}-focus.png"; sec.screenshot(path=str(f)); shots.append(f)
            # Click the × of the first row.
            rows.nth(0).hover(); x0.click(); pg.wait_for_timeout(300)
            B = pg.evaluate("__jobsB")
            check(["dismiss", 1] in B["calls"] and rows.count() == 2, f"{tag}: × didn't remove row 1: {B['calls']} rows={rows.count()}")
            check(not B["opened"], f"{tag}: × opened {B['opened']}")
            clr = sec.locator(".ov-clear")
            check(clr.count() == 1 and clr.is_visible(), f"{tag}: Clear not shown")
            cb, nb = clr.bounding_box(), sec.locator(".ov-cnt").bounding_box()
            check(cb and nb and abs((cb["y"] + cb["height"] / 2) - (nb["y"] + nb["height"] / 2)) <= 3 and 0 <= cb["x"] - (nb["x"] + nb["width"]) <= 12,
                  f"{tag}: Clear isn't next to the count: {cb} {nb}")
            f = out / f"jobs-remove-{eng}-{theme}-clear.png"; sec.screenshot(path=str(f)); shots.append(f)
            clr.click(); pg.wait_for_timeout(300)
            B = pg.evaluate("__jobsB")
            check(rows.count() == 1 and "pnpm dev" in sec.inner_text() and not B["killed"], f"{tag}: Clear wrong: rows={rows.count()} killed={B['killed']}")
            check(sec.locator(".ov-clear").count() == 0, f"{tag}: Clear still shown with nothing finished")
            check(not B["opened"], f"{tag}: Clear opened {B['opened']}")
            f = out / f"jobs-remove-{eng}-{theme}-after.png"; sec.screenshot(path=str(f)); shots.append(f)
            # The running job's ×.
            rows.nth(0).hover(); rows.nth(0).locator(".ov-x").click(); pg.wait_for_timeout(300)
            B = pg.evaluate("__jobsB")
            check(3 in B["killed"] and rows.count() == 0, f"{tag}: running job's × didn't stop+remove: {B}")
            # The Jobs page ("See all").
            pg.evaluate("""__jobsB.jobs = [{id: 11, state: 'exited -1', cmd: 'perchm login google 2>&1'}, {id: 12, state: 'exited 0', cmd: 'perch login github 2>&1'}, {id: 13, state: 'running 4m12s', cmd: 'pnpm dev'}];
              window.show = window.__realShow; show('jobs')""")
            pg.wait_for_timeout(500)
            jr = pg.locator(".rows .r.jobrow")
            check(jr.count() == 3, f"{tag}: Jobs page rows {jr.count()}")
            jx = jr.nth(0).locator(".jobx")
            pg.mouse.move(5, 5); pg.wait_for_timeout(150)
            check(op(jx) == 0, f"{tag}: Jobs page × visible without hover")
            jr.nth(0).hover(); pg.wait_for_timeout(450)
            check(op(jx) >= 0.99, f"{tag}: Jobs page × not shown on hover")
            f = out / f"jobs-remove-{eng}-{theme}-page.png"; pg.locator(".rows").first.screenshot(path=str(f)); shots.append(f)
            jx.click(); pg.wait_for_timeout(300)
            check(jr.count() == 2, f"{tag}: Jobs page × didn't remove ({jr.count()})")
            pg.locator(".jobs-clear").click(); pg.wait_for_timeout(300)
            check(jr.count() == 1 and not pg.locator(".jobs-clear").is_visible(), f"{tag}: Jobs page Clear wrong")
            pg.close()
        b.close()

for s in shots: print("shot", s)
for e in errs: print("FAIL", e)
print(f"{checks - len(errs)}/{checks} checks passed")
sys.exit(1 if errs else 0)
