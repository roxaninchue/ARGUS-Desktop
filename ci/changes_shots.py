# 0.35.0 candidate: the Overview's Changes row with a file this chat wrote in a folder that isn't a git repository
# (the owner's "~/Argus test": file_write hello.py, then file_edit), in Look "Night Lights" (graphite), dark, and the diff
# review it opens. Run: python ci/changes_shots.py [outdir]. Uses ci/mock.js (window.__fmChanges is what FMChanges
# returns: the shape Go's FMChanges gives for a chat-written file outside git).
import json, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(sys.argv[1]) if len(sys.argv) > 1 else root / "shots"; out.mkdir(parents=True, exist_ok=True)
mock = (root / "ci" / "mock.js").read_text()
url = (root / "frontend" / "dist" / "index.html").as_uri()
CHG = {"is_repo": False, "root": "", "branch": "", "total_added": 2, "total_removed": 0, "chat_files": 1, "files": [
    {"path": "/home/sam/Argus test/hello.py", "rel": "hello.py", "status": "A", "added": 2, "removed": 0,
     "lines": [{"kind": "hunk", "text": "@@ -0,0 +1,2 @@"}, {"kind": "add", "new_ln": 1, "text": "print('hello')"},
               {"kind": "add", "new_ln": 2, "text": "print('bye')"}]}]}
errs, shots = [], []
with sync_playwright() as p:
    b = p.chromium.launch()
    pg = b.new_page(viewport={"width": 1440, "height": 900}, device_scale_factor=1)
    pg.add_init_script("localStorage.setItem('argus.look','graphite');localStorage.setItem('argus.reduceMotion','1');"
                       "localStorage.setItem('argus-overview-rail','open');window.__theme='dark';"
                       f"window.__fmChanges={json.dumps(CHG)};" + mock)
    pg.on("pageerror", lambda e: errs.append(f"page error: {e}"))
    pg.goto(url); pg.wait_for_timeout(1200)
    pg.evaluate("S.prefs.theme='dark'; applyTheme(); show('work'); S.prefs.folder='~/Argus test';")
    pg.evaluate("""fire('turn', {});
      fire('tool', {id: 'w1', name: 'file_write', args: JSON.stringify({path: 'hello.py', content: "print('hi')\\n"})});
      fire('tool_done', {id: 'w1', result: 'Wrote 1 line to hello.py (new file).'});
      fire('tool', {id: 'e1', name: 'file_edit', args: JSON.stringify({path: 'hello.py', old_text: "print('hi')\\n", new_text: "print('hello')\\nprint('bye')\\n"})});
      fire('tool_done', {id: 'e1', result: 'Edited hello.py: 1 line replaced with 2.'});
      fire('delta', 'Wrote hello.py, then edited it.'); fire('done', {seconds: 4});""")
    pg.wait_for_timeout(600)
    pg.evaluate("Changes.refresh(true)"); pg.wait_for_timeout(300)
    row = pg.locator('#overviewRail [data-a="diffs"]')
    if not row.count():
        errs.append("no Changes row in the Overview")
    else:
        txt = row.inner_text()
        if "Clean" in txt or "1" not in txt:
            errs.append(f"Changes row reads {txt!r}")
    f = out / "overview-changes-dark.png"; pg.screenshot(path=str(f)); shots.append(f)
    card = pg.locator("#overviewRail .ov-card")
    if card.count():
        f = out / "overview-changes-dark-panel.png"; card.screenshot(path=str(f)); shots.append(f)
    row.click(); pg.wait_for_timeout(500)
    if not pg.evaluate("!!document.querySelector('.diff-drawer .diff-card .diff-name') && /hello\\.py/.test(document.querySelector('.diff-drawer .diff-card .diff-name').textContent)"):
        errs.append("the review doesn't list hello.py")
    f = out / "overview-changes-dark-review.png"; pg.screenshot(path=str(f)); shots.append(f)
    b.close()
for s in shots: print(s)
print("\n".join(errs) if errs else "no errors")
sys.exit(1 if errs else 0)
