# The inlined page (internal/inlineassets) must behave exactly like index.html as written, and start faster.
#   ARGUS_INLINE_DUMP=/tmp/argus_inlined.html go test ./internal/inlineassets -run TestRealIndex
#   python ci/inline_check.py /tmp/argus_inlined.html          (Playwright)
# Serves frontend/dist over HTTP, one request at a time (as the webview's host answers them), loads both pages with
# ci/mock.js and checks: no page errors; the same globals; the same DOM; the same computed styles on every element;
# the same after opening a few views. Then times both with 0, 2 and 5 ms per request. Fails on any difference.
import functools, http.server, pathlib, statistics, sys, threading, time
from playwright.sync_api import sync_playwright

root = pathlib.Path(__file__).resolve().parent.parent
dist = root / "frontend" / "dist"
inlined = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/tmp/argus_inlined.html").read_bytes()
mock = (root / "ci" / "mock.js").read_text()
DELAY = [0.0]
lock = threading.Lock()

class H(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *a): pass
    def do_GET(self):
        with lock:
            time.sleep(DELAY[0])
            if self.path.split("?")[0] == "/inlined.html":
                self.send_response(200); self.send_header("Content-Type", "text/html; charset=utf-8")
                self.send_header("Content-Length", str(len(inlined))); self.end_headers(); self.wfile.write(inlined); return
            return super().do_GET()

srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(H, directory=str(dist)))
srv.daemon_threads = True
threading.Thread(target=srv.serve_forever, daemon=True).start()
base = f"http://127.0.0.1:{srv.server_address[1]}/"

fails = []
def ok(c, what):
    print(("PASS " if c else "FAIL ") + what)
    if not c: fails.append(what)

# Fingerprint: every element's tag, id, classes and a handful of computed styles, in document order. Animated bits
# (the orb's dots, clocks) are left out so two loads compare equal.
FP = """() => {
  const props = ['display','position','width','height','color','background-color','font-family','font-size','margin-top','padding-left','border-top-width','z-index','opacity','visibility'];
  const skip = e => e.closest('svg.hmorb, argus-emblem, .oc-time, time, .ag-time, .sp-time');
  const out = [];
  for (const e of document.querySelectorAll('body *')) {
    if (skip(e) || e.tagName === 'SCRIPT' || e.tagName === 'STYLE' || e.tagName === 'LINK') continue;
    const cs = getComputedStyle(e);
    out.push([e.tagName, e.id, typeof e.className === 'string' ? e.className : '', props.map(p => cs.getPropertyValue(p)).join('|')].join(' '));
  }
  return out;
}"""
GLOBALS = "() => Object.keys(window).filter(k => !k.startsWith('__')).sort()"

def load(pg, page):
    errs = []
    pg.on("pageerror", lambda e: errs.append(str(e)))
    pg.add_init_script(mock)
    pg.goto(base + page, wait_until="load")
    pg.wait_for_timeout(1500)
    return errs

with sync_playwright() as p:
    b = p.chromium.launch()
    res = {}
    for page in ("index.html", "inlined.html"):
        ctx = b.new_context(viewport={"width": 1600, "height": 950}, reduced_motion="reduce"); pg = ctx.new_page()
        errs = load(pg, page)
        r = {"errs": errs, "globals": pg.evaluate(GLOBALS), "fp": pg.evaluate(FP),
             "requests": pg.evaluate("performance.getEntriesByType('resource').length")}
        for v in ("memory", "home", "work"):
            pg.evaluate(f"show({v!r})"); pg.wait_for_timeout(400); r["fp_" + v] = pg.evaluate(FP)
        r["errs"] = list(errs)
        res[page] = r; ctx.close()
    a, z = res["index.html"], res["inlined.html"]
    ok(not a["errs"] and not z["errs"], f"no page errors (as written: {a['errs'][:2]}, inlined: {z['errs'][:2]})")
    ok(a["globals"] == z["globals"], f"same globals ({len(a['globals'])}); only in one: {sorted(set(a['globals']) ^ set(z['globals']))[:8]}")
    for k in ("fp", "fp_memory", "fp_home", "fp_work"):
        same = a[k] == z[k]
        diff = next((f"{x!r} vs {y!r}" for x, y in zip(a[k], z[k]) if x != y), f"{len(a[k])} vs {len(z[k])} elements")
        ok(same, f"{k}: same DOM and computed styles on {len(a[k])} elements" + ("" if same else f"; first difference: {diff[:300]}"))
    ok(z["requests"] < a["requests"] / 4, f"requests at startup: {a['requests']} as written, {z['requests']} inlined")

    for d in (0.0, 0.002, 0.005):
        DELAY[0] = d; t = {}
        for page in ("index.html", "inlined.html"):
            xs = []
            for _ in range(5):
                ctx = b.new_context(viewport={"width": 1600, "height": 950}); pg = ctx.new_page(); pg.add_init_script(mock)
                pg.goto(base + page, wait_until="load")
                xs.append(pg.evaluate("performance.getEntriesByType('navigation')[0].domContentLoadedEventEnd")); ctx.close()
            t[page] = statistics.median(xs)
        print(f"     {d*1000:.0f} ms per request: ready in {t['index.html']:.0f} ms as written, {t['inlined.html']:.0f} ms inlined")
        ok(t["inlined.html"] < t["index.html"], f"inlined starts faster at {d*1000:.0f} ms per request")
    b.close()

print(f"\n{len(fails)} failed" if fails else "\nall passed")
sys.exit(1 if fails else 0)
