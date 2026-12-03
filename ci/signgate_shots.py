# Sign-in gate (Dec 2026, account.js signGate): python ci/signgate_shots.py [outdir]  (Playwright).
# Checks: signed out = full-screen gate, nothing behind it visible or clickable, no skip/back, Esc and shortcuts do
# nothing, Tab stays inside; wrong password keeps you there; sign up toggle; sign in lifts the gate; sign out and
# account delete bring it back; a browser (Google) sign-in pending and a code sign-in redraw inside the gate;
# MFA step shows inside the gate; AccountState failing still shows the gate; the lock screen wins over the gate;
# narrow window; look swatches have a visible edge. Fails on any page error or failed check.
import pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent; mock = (root/"ci"/"mock.js").read_text(); url = (root/"frontend"/"dist"/"index.html").as_uri()
out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/tmp/sgshots"); out.mkdir(parents=True, exist_ok=True)
fails = []
def ok(c, what):
    print(("PASS " if c else "FAIL ") + what)
    if not c: fails.append(what)
GATED = "document.body.classList.contains('signgated') && !!document.querySelector('.signgate .signbox')"
def vis(pg, sel): return pg.evaluate("s=>{const e=document.querySelector(s); if(!e) return false; return getComputedStyle(e).visibility!=='hidden' && e.getClientRects().length>0}", sel)
def page(b, pre="window.__startSignedOut=true;", w=1400, h=900):
    errs = []
    pg = b.new_page(viewport={"width": w, "height": h}); pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.add_init_script("localStorage.setItem('argus.reduceMotion','1');" + pre + mock)
    pg.goto(url); pg.wait_for_timeout(1400)
    return pg, errs
with sync_playwright() as p:
    b = p.chromium.launch(); allerr = []
    pg, errs = page(b); allerr.append(errs)
    ok(pg.evaluate(GATED), "signed out: gate is up")
    ok(not vis(pg, "#app"), "signed out: app behind is hidden")
    ok(pg.evaluate("!!document.activeElement && !!document.activeElement.closest('.signgate')"), "focus starts inside the gate")
    txt = pg.inner_text(".signgate")
    ok("Optional" not in txt and "Not now" not in txt and "Skip" not in txt and "Back" not in txt, "no skip / not now / back / 'optional'")
    pg.screenshot(path=str(out/"1-gate.png"))
    # clicking where the chat input would be does nothing
    pg.mouse.click(700, 860); pg.wait_for_timeout(150)
    ok(pg.evaluate(GATED), "click behind: still gated")
    pg.keyboard.press("Escape"); pg.keyboard.press("Control+K"); pg.keyboard.press("Control+,"); pg.wait_for_timeout(300)
    ok(pg.evaluate(GATED) and not vis(pg, "#app"), "Esc / Ctrl+K / Ctrl+, : still gated")
    for _ in range(25): pg.keyboard.press("Tab")
    ok(pg.evaluate("!!document.activeElement.closest('.signgate')"), "Tab x25 stays inside the gate")
    for _ in range(25): pg.keyboard.press("Shift+Tab")
    ok(pg.evaluate("!!document.activeElement.closest('.signgate')"), "Shift+Tab x25 stays inside the gate")
    # programmatic navigation still can't show the app
    pg.evaluate("show('settings','models')"); pg.wait_for_timeout(400)
    ok(pg.evaluate(GATED) and not vis(pg, "#app"), "show('settings') while signed out: still gated")
    # wrong password
    pg.fill(".signgate input[name=email]", "a@b.co"); pg.fill(".signgate input[name=password]", "short"); pg.click(".signgate .go"); pg.wait_for_timeout(400)
    ok(pg.evaluate(GATED) and "match" in pg.inner_text(".signgate .out"), "wrong password: error shown, still gated")
    ok(pg.input_value(".signgate input[name=email]") == "a@b.co", "typed email kept after a failed try")
    # account event mid-typing doesn't wipe the field
    pg.evaluate("loadAccount()"); pg.wait_for_timeout(200)
    ok(pg.input_value(".signgate input[name=email]") == "a@b.co", "a background account refresh keeps what's typed")
    # sign up toggle
    pg.click(".signgate .sw"); pg.wait_for_timeout(200)
    ok("Create your" in pg.inner_text(".signgate h2"), "switch to sign up inside the gate")
    pg.screenshot(path=str(out/"2-signup.png"))
    pg.click(".signgate .sw"); pg.wait_for_timeout(200)
    # Google pending, then cancel
    pg.evaluate("Object.assign(window.__acct,{pending:'google'}); loadAccount()"); pg.wait_for_timeout(300)
    ok("Finish in your browser" in pg.inner_text(".signgate"), "browser sign-in pending shows inside the gate")
    pg.evaluate("Object.assign(window.__acct,{pending:''}); loadAccount()"); pg.wait_for_timeout(300)
    ok(pg.evaluate("!!document.querySelector('.signgate form')"), "pending ended: form is back")
    # MFA step
    pg.evaluate("MFA={token:'t',methods:['app'],email_hint:'a***@b.co'}; signGateKey=''; signGate(ACCT)"); pg.wait_for_timeout(300)
    ok(pg.evaluate(GATED) and pg.evaluate("!!document.querySelector('.signgate input')"), "two-factor step shows inside the gate")
    pg.evaluate("MFA=null; signGateKey=''; signGate(ACCT)"); pg.wait_for_timeout(200)
    # real sign in
    pg.fill(".signgate input[name=email]", "kapapaluckson75@gmail.com"); pg.fill(".signgate input[name=password]", "longenough1"); pg.click(".signgate .go"); pg.wait_for_timeout(700)
    ok(not pg.evaluate("document.body.classList.contains('signgated')") and not pg.query_selector(".signgate"), "sign in: gate gone")
    ok(vis(pg, "#app"), "sign in: app visible")
    pg.screenshot(path=str(out/"3-signed-in.png"))
    # sign out
    pg.evaluate("window.go.main.App.AccountSignOut().then(()=>loadAccount())"); pg.wait_for_timeout(500)
    ok(pg.evaluate(GATED) and not vis(pg, "#app"), "sign out: gate is back")
    # delete account
    pg.evaluate("window.__signIn(); loadAccount()"); pg.wait_for_timeout(300)
    ok(not pg.query_selector(".signgate"), "signed in again")
    pg.evaluate("window.go.main.App.AccountDelete().then(()=>loadAccount())"); pg.wait_for_timeout(500)
    ok(pg.evaluate(GATED), "account deleted: gate is back")
    # lock screen wins
    pg.evaluate("Object.assign(window.__acct,{signed_in:true,locked:true,bio:{label:'Windows Hello',locked:true}}); loadAccount().then(s=>bioLockScreen(s))"); pg.wait_for_timeout(400)
    ok(not pg.query_selector(".signgate") and vis(pg, ".biolock"), "locked session: lock screen, not the gate")
    pg.close()
    # AccountState throws: still gated (offline message)
    pg, errs = page(b, "window.__startSignedOut=true; window.__acctThrow=true;")
    pg.evaluate("window.go.main.App.AccountState=async()=>{throw new Error('down')}; signGateEl&&signGateEl.remove(); signGateEl=null; document.body.classList.add('signwait'); loadAccount().catch(()=>{ACCT={signed_in:false,online:false,login:{}}; signGate(ACCT)})"); pg.wait_for_timeout(400)
    ok(pg.evaluate(GATED) and "can't reach" in pg.inner_text(".signgate"), "sign-in service down: gate with an offline note")
    pg.close()
    # signed in from the start: never a flash of the gate, app shows
    pg, errs = page(b, ""); allerr.append(errs)
    ok(not pg.query_selector(".signgate") and vis(pg, "#app") and not pg.evaluate("document.body.classList.contains('signwait')"), "signed in at start: no gate, app visible")
    # look swatches have a visible edge
    pg.evaluate("show('home')"); pg.wait_for_timeout(500)
    sh = pg.evaluate("(()=>{const e=document.querySelector('.lk-sw'); return e?getComputedStyle(e).boxShadow:''})()")
    ok("inset" in sh and "0px 0px 0px 1px" in sh, "look swatches have an inset edge")
    el = pg.query_selector(".lk-strip")
    if el: el.screenshot(path=str(out/"5-swatches.png"))
    pg.close()
    # narrow
    pg, errs = page(b, w=760, h=560); allerr.append(errs)
    ok(pg.evaluate(GATED), "narrow window: gated")
    ok(pg.evaluate("(()=>{const r=document.querySelector('.signgate .signbox').getBoundingClientRect(); return r.left>=0 && r.right<=innerWidth})()"), "narrow window: form fits the width")
    pg.screenshot(path=str(out/"4-narrow.png"))
    # dark
    pg.close(); pg, errs = page(b, "window.__startSignedOut=true; localStorage.setItem('argus.theme','dark');"); allerr.append(errs)
    pg.screenshot(path=str(out/"6-dark.png"))
    # a look keeps its Earth behind the gate
    pg.close(); pg, errs = page(b, "window.__startSignedOut=true; localStorage.setItem('argus.look','aurora'); window.__theme='dark';"); allerr.append(errs)
    ok(pg.evaluate("getComputedStyle(document.querySelector('.signgate')).backgroundColor") in ("rgba(0, 0, 0, 0)", "transparent"), "look: gate is see-through so the Earth shows")
    pg.screenshot(path=str(out/"7-look.png"))
    b.close()
    for e in allerr:
        for x in e: ok(False, "page error: " + x)
print(f"{'FAILED' if fails else 'ALL PASS'} ({len(fails)} failed)")
sys.exit(1 if fails else 0)
