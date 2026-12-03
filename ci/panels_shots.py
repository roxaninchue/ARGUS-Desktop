# Movable, dockable panels (0.40, panels.js) + the + menu: python ci/panels_shots.py [outdir]  (Playwright).
# Checks: Views list opens and opens a view on mouse click; Terminal has an icon; panels docked on one side share a
# column with a clickable tab header; drag a tab to float, move it (stays on screen), drag it to dock or join; Esc
# cancels a drag; right-click menu; layout survives reload; a closed panel leaves its tabs; resize keeps 440px of chat.
# Fails on any page error or failed check. Screenshots go to outdir.
import json, pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent; mock = (root/"ci"/"mock.js").read_text(); url = (root/"frontend"/"dist"/"index.html").as_uri()
out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/tmp/pgshots"); out.mkdir(parents=True, exist_ok=True)
FAKE = """window.__fmChanges={is_repo:true,branch:'main',root:'/x',total_added:14,total_removed:3,files:[
 {rel:'frontend/dist/style.css',status:'M',added:9,removed:3,lines:[{kind:'hunk',text:'@@ -1,6 +1,12 @@'},{kind:'ctx',old_ln:1,new_ln:1,text:'body{margin:0}'},{kind:'del',old_ln:2,text:'.hero{padding:70px}'},{kind:'add',new_ln:2,text:'.hero{padding:48px}'},{kind:'add',new_ln:3,text:'.btn:hover{background:#6b8cff}'}]},
 {rel:'frontend/dist/index.html',status:'M',added:5,removed:0,lines:[{kind:'add',new_ln:7,text:'<link rel=icon href=logo.svg>'}]}]};"""
fails = []
def ok(c, what):
    print(("PASS " if c else "FAIL ") + what)
    if not c: fails.append(what)
def groups(pg): return pg.evaluate("Panels.layout").get("groups")
def places(pg): return sorted((g["place"], g["members"]) for g in groups(pg))
def box(pg, sel): return pg.evaluate("s=>{const e=document.querySelector(s); if(!e) return null; const r=e.getBoundingClientRect(); return [r.x,r.y,r.width,r.height]}", sel)
def drag(pg, frm, to):
    pg.mouse.move(*frm); pg.mouse.down(); pg.mouse.move(frm[0] + 10, frm[1] + 4, steps=2); pg.mouse.move(*to, steps=12); pg.mouse.up(); pg.wait_for_timeout(250)
def menu_row(pg, text): return pg.evaluate("t=>{const b=[...document.querySelectorAll('#menu .mi')].find(x=>x.querySelector('.mn')&&x.querySelector('.mn').textContent.trim().startsWith(t)); if(!b) return null; b.scrollIntoView({block:'nearest'}); const q=b.getBoundingClientRect(); return [q.x+40,q.y+q.height/2, b.querySelector('svg path,svg g')?1:0]}", text)
W, H = 1600, 950
with sync_playwright() as p:
    b = p.chromium.launch(); errs = []
    pg = b.new_page(viewport={"width": W, "height": H}); pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.add_init_script("localStorage.setItem('argus.reduceMotion','1');localStorage.setItem('argus-team-filter','chats');" + FAKE + mock)
    pg.goto(url); pg.wait_for_timeout(1500); pg.evaluate("show('work')"); pg.wait_for_timeout(300)
    # + menu, mouse only
    pg.click("#plus"); pg.wait_for_timeout(300)
    r = menu_row(pg, "Views"); pg.mouse.click(r[0], r[1]); pg.wait_for_timeout(400)
    ok(pg.evaluate("menu.kind") == "sub", "+ › Views opens its list on click")
    t = menu_row(pg, "Terminal"); ok(bool(t and t[2]), "Terminal row has an icon")
    pg.screenshot(path=str(out/"1-plus-views.png"))
    m = menu_row(pg, "Memory"); pg.mouse.click(m[0], m[1]); pg.wait_for_timeout(400)
    ok(pg.evaluate("view") == "memory", "clicking a view opens it")
    pg.evaluate("show('work')"); pg.wait_for_timeout(300)
    # default: Review + Overview share the right column under a tab header
    pg.evaluate("Changes.setDrawer(true)"); pg.wait_for_timeout(800)
    tabs = pg.evaluate("[...document.querySelectorAll('.pg-col[data-g=R] .pg-tab')].map(t=>t.dataset.p)")
    ok(tabs == ["review", "overview"], f"right column tabs {tabs}")
    ok(box(pg, "#view")[2] >= 440, "chat keeps its width")
    pg.screenshot(path=str(out/"2-review-overview-tabs.png"))
    pg.locator(".pg-col[data-g=R] .pg-tab", has_text="Overview").click(); pg.wait_for_timeout(200)
    ok(pg.evaluate("Panels.groupOf('overview').active") == "overview", "tab click switches panel")
    ok(pg.evaluate("getComputedStyle(document.querySelector('.diff-drawer')).display") == "none", "other panel hidden")
    pg.locator(".pg-col[data-g=R] .pg-tab", has_text="Review").click(); pg.wait_for_timeout(200)
    # drag Review out to float, move it, keep it on screen
    t = box(pg, ".pg-col[data-g=R] .pg-tab[data-p=review]"); drag(pg, (t[0] + 20, t[1] + 10), (720, 300))
    ok(pg.evaluate("Panels.groupOf('review').place") == "float", "drag tab out floats it")
    fc = pg.evaluate("Panels.groupOf('review').id"); s = box(pg, f".pg-col[data-g={fc}] .pg-super"); r0 = box(pg, f".pg-col[data-g={fc}]")
    drag(pg, (s[0] + s[2] - 60, s[1] + 12), (s[0] + s[2] - 210, s[1] + 92)); r1 = box(pg, f".pg-col[data-g={fc}]")
    ok(abs(r1[0] - r0[0] + 150) < 3 and abs(r1[1] - r0[1] - 80) < 3, "floating window follows the pointer")
    pg.screenshot(path=str(out/"3-review-floating.png"))
    s = box(pg, f".pg-col[data-g={fc}] .pg-super"); drag(pg, (s[0] + s[2] - 60, s[1] + 12), (W // 2, -300)); r2 = box(pg, f".pg-col[data-g={fc}]")
    ok(r2[1] >= 0 and r2[0] >= 0 and r2[0] + r2[2] <= W, "floating window stays on screen")
    # Esc cancels a drag
    before = groups(pg); t = box(pg, f".pg-col[data-g={fc}] .pg-tab")
    pg.mouse.move(t[0] + 10, t[1] + 10); pg.mouse.down(); pg.mouse.move(t[0] + 40, t[1] + 40, steps=3); pg.mouse.move(30, 500, steps=5); pg.keyboard.press("Escape"); pg.mouse.up(); pg.wait_for_timeout(200)
    ok(groups(pg) == before and not pg.evaluate("document.querySelectorAll('.pg-hint,.pg-ghost').length"), "Esc cancels a drag")
    # dock it left beside the chats (joins that column)
    t = box(pg, f".pg-col[data-g={fc}] .pg-tab"); drag(pg, (t[0] + 20, t[1] + 10), (30, 500))
    g = pg.evaluate("Panels.groupOf('review')"); ok(g["place"] == "left" and g["active"] == "review", "drop on the left joins the left column")
    # Overview by its own header into the left column too
    h = box(pg, "#overviewRail .ov-title") or box(pg, "#overviewRail .ov-hd"); drag(pg, (h[0] + 10, h[1] + 8), (120, 400))
    ok(pg.evaluate("Panels.groupOf('overview').place") == "left", "drag by a panel's own header")
    pg.screenshot(path=str(out/"4-left-tabs.png"))
    # right-click menu
    t = box(pg, ".pg-col[data-g=L] .pg-tab[data-p=team]"); pg.mouse.click(t[0] + 10, t[1] + 10, button="right"); pg.wait_for_timeout(150)
    items = pg.evaluate("[...document.querySelectorAll('.pg-menu button')].map(b=>b.textContent)")
    ok(items == ["Dock right", "Float", "Reset layout"], f"menu {items}")
    pg.keyboard.press("Escape")
    # persist
    lay = places(pg); pg.reload(); pg.wait_for_timeout(1500); pg.evaluate("show('work')"); pg.wait_for_timeout(300)
    _n = places(pg)
    if _n != lay: print("before", lay, "after", _n)
    ok(_n == lay, "layout survives reload")
    # a closed panel leaves its tabs
    pg.evaluate("Rails.setOverview(false)"); pg.wait_for_timeout(200)
    ok("overview" not in pg.evaluate("[...document.querySelectorAll('.pg-tab')].map(t=>t.dataset.p)"), "closed panel drops its tab")
    pg.evaluate("Rails.setOverview(true)"); pg.evaluate("Panels.reset()"); pg.wait_for_timeout(300)
    ok(groups(pg)[1]["members"] == ["review", "side", "overview"], "reset layout")
    # resize keeps the chat usable
    e = box(pg, ".pg-col[data-g=R] > .pg-edge"); drag(pg, (e[0] + 5, e[1] + 100), (60, e[1] + 100))
    ok(box(pg, "#view")[2] >= 439, "resize keeps 440px of chat")
    pg.evaluate("Panels.reset()")
    # dark
    pg.evaluate("S.prefs.theme='dark'; applyTheme()"); pg.evaluate("Changes.setDrawer(true)"); pg.wait_for_timeout(500)
    pg.evaluate("Panels.move('overview',{place:'float', rect:{x:520,y:60,w:300,h:470}})"); pg.wait_for_timeout(300)
    pg.screenshot(path=str(out/"5-dark-float.png")); pg.evaluate("Panels.reset()")
    ok(not errs, f"no page errors {errs}")
    b.close()
sys.exit(1 if fails else 0)
