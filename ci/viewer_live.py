# The in-app viewer in real browser engines (Chromium and WebKit, through Playwright), against the real Go side
# (viewer_live_test.go serves ViewerOpen/ViewerDoc/ViewerArchive and /argus/view/ over HTTP). What jsdom can't do is
# checked here: pictures decode, PDF.js draws pages, video and audio load and seek through byte ranges, fonts load,
# highlight.js colours code, the HTML preview runs no scripts.
#
#   python3 ci/viewer_live.py [out-dir]       (needs: go, ffmpeg, python playwright with chromium + webkit)
import json, os, pathlib, signal, socket, subprocess, sys, tempfile, time, zipfile, struct, zlib

root = pathlib.Path(__file__).resolve().parent.parent
out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else tempfile.mkdtemp(prefix="viewer-shots-"))
out.mkdir(parents=True, exist_ok=True)
fx = pathlib.Path(tempfile.mkdtemp(prefix="viewer-fx-"))


def png(path, w=640, h=400):
    rows = b"".join(b"\x00" + b"".join(bytes((x * 255 // w, y * 255 // h, 160)) for x in range(w)) for y in range(h))
    chunk = lambda t, d: struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)
    path.write_bytes(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + chunk(b"IDAT", zlib.compress(rows)) + chunk(b"IEND", b""))


def fixtures():
    png(fx / "gradient.png")
    for name in ("python-docx.docx", "openpyxl.xlsx", "python-pptx.pptx", "reportlab-base14.pdf"):
        (fx / name).write_bytes((root / "internal/dockit/testdata" / name).read_bytes())
    ff = ["ffmpeg", "-loglevel", "error", "-y"]
    subprocess.run(ff + ["-f", "lavfi", "-i", "testsrc=size=320x240:rate=25", "-t", "4", "-c:v", "libvpx", "-b:v", "300k", str(fx / "clip.webm")], check=True)
    subprocess.run(ff + ["-f", "lavfi", "-i", "sine=frequency=440:duration=5", str(fx / "tone.wav")], check=True)
    subprocess.run(ff + ["-f", "lavfi", "-i", "sine=frequency=330:duration=6", "-c:a", "libmp3lame", "-b:a", "128k", str(fx / "argus_intro.mp3")], check=True)
    # MPEG-4 Part 2 + MP2 in Matroska: no WebView decodes it, so it has to be converted.
    subprocess.run(ff + ["-f", "lavfi", "-i", "testsrc=size=320x240:rate=25:duration=3", "-f", "lavfi", "-i", "sine=duration=3", "-shortest", "-c:v", "mpeg4", "-c:a", "mp2", str(fx / "old.mkv")], check=True)
    (fx / "font.ttf").write_bytes((root / "frontend/dist/vendor/fonts/JetBrainsMonoNerdFont-Regular.ttf").read_bytes())
    (fx / "main.go").write_text('package main\n\nimport "fmt"\n\n// hello\nfunc main() {\n\tfmt.Println("hi", 42)\n}\n')
    (fx / "README.md").write_text("# Viewer\n\nSome **bold** and a list:\n\n- one\n- two\n\n| a | b |\n|---|---|\n| 1 | 2 |\n")
    (fx / "data.csv").write_text('name,qty,note\nPens,3,"blue, black"\nInk,12,refill\n')
    (fx / "conf.json").write_text(json.dumps({"name": "argus", "n": 3, "tags": ["a", "b"], "deep": {"x": None, "y": True}}))
    (fx / "page.html").write_text("<!doctype html><h1 id=h>Static</h1><script>document.getElementById('h').textContent='SCRIPT RAN';try{parent.__ran=1}catch(e){}</script>")
    with zipfile.ZipFile(fx / "bundle.zip", "w") as z:
        z.writestr("docs/a.txt", "hello"); z.writestr("docs/b/c.txt", "x" * 100); z.writestr("top.txt", "t")
    (fx / "blob.bin").write_bytes(bytes(range(256)) * 4)


def free_port():
    s = socket.socket(); s.bind(("127.0.0.1", 0)); p = s.getsockname()[1]; s.close(); return p


def main():
    fixtures()
    port = free_port()
    env = dict(os.environ, ARGUS_VIEWER_LIVE=f"127.0.0.1:{port}")
    srv = subprocess.Popen(["go", "test", "-tags", "webkit2_41", "-count=1", "-run", "^TestViewerLiveServer$", "-v", "."], cwd=root, env=env,
                           stdout=subprocess.PIPE, stderr=subprocess.STDOUT, start_new_session=True)
    try:
        for _ in range(600):
            try:
                socket.create_connection(("127.0.0.1", port), timeout=0.2).close(); break
            except OSError:
                if srv.poll() is not None: sys.exit("server exited:\n" + srv.stdout.read().decode())
                time.sleep(0.5)
        else:
            sys.exit("server never came up")
        return run(f"http://127.0.0.1:{port}/index.html")
    finally:
        os.killpg(srv.pid, signal.SIGTERM)


BRIDGE = """
(() => {
  const old = window.go.main.App, live = ["ViewerOpen", "ViewerOpenReply", "ViewerDoc", "ViewerArchive", "ViewerPlayable"];
  window.__appCalls = [];
  window.go.main.App = new Proxy({}, { get: (t, k) => live.includes(k)
    ? (...a) => fetch('/__api/' + k, { method: 'POST', body: JSON.stringify(a) }).then(r => r.json())
    : (k === 'FMOpen' || k === 'RevealFile') ? async (...a) => { window.__appCalls.push([k, ...a]); return null; } : old[k] });
})();
"""


def run(url):
    from playwright.sync_api import sync_playwright
    # A proxy in the environment would take WebKit's requests for 127.0.0.1 away from the local server.
    for k in [k for k in os.environ if k.lower() in ("http_proxy", "https_proxy", "all_proxy")]:
        os.environ.pop(k)
    mock = (root / "ci/mock.js").read_text()
    results, fails = [], 0
    with sync_playwright() as p:
        for engine in ("chromium", "webkit"):
            b = getattr(p, engine).launch()
            pg = b.new_page(viewport={"width": 1280, "height": 820})
            errs = []
            pg.on("pageerror", lambda e: errs.append(str(e)))
            pg.add_init_script("window.__theme='dark';" + mock + BRIDGE)
            pg.goto(url); pg.wait_for_timeout(800)

            def check(name, ok, detail=""):
                nonlocal fails
                results.append((engine, name, bool(ok), detail))
                if not ok: fails += 1
                print(("ok   " if ok else "FAIL ") + f"[{engine}] {name}" + (f" ({detail})" if detail else ""))

            def view(f, wait=900):
                pg.evaluate(f"ArgusViewer.open({json.dumps(str(fx / f))})"); pg.wait_for_timeout(wait)

            def shot(n): pg.screenshot(path=str(out / f"{engine}-{n}.png"))

            view("gradient.png")
            w = pg.evaluate("(() => { const i = document.querySelector('.vw-img'); return i ? [i.naturalWidth, i.naturalHeight, i.complete] : null })()")
            bgc = pg.evaluate("getComputedStyle(document.querySelector('.vw-bg .vw')).backgroundColor")
            check("the viewer is opaque over the app", bgc.startswith("rgb(") or bgc.endswith(", 1)"), bgc)
            check("a PNG decodes from /argus/view/", w and w[0] == 640 and w[1] == 400, str(w)); shot("image")
            pg.keyboard.press("+"); pg.wait_for_timeout(200)
            check("zoom in", pg.evaluate("document.querySelector('.vw-zoom').textContent") not in ("Fit", ""))

            view("reportlab-base14.pdf", 300)
            px = -1
            for _ in range(40):  # WebKit starts PDF.js's worker more slowly than Chromium
                px = pg.evaluate("""(() => { const c = document.querySelector('.vw-page canvas'); if (!c) return -1; const d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let ink = 0; for (let i = 0; i < d.length; i += 4) if (d[i] < 200) ink++; return ink; })()""")
                if px > 500: break
                pg.wait_for_timeout(250)
            check("the page counter starts on page 1", pg.evaluate("document.querySelector('.vw-pos').textContent").startswith("1 /"), pg.evaluate("document.querySelector('.vw-pos').textContent"))
            check("PDF.js draws the first page with ink on it", px > 500, f"{px} dark pixels; pages={pg.evaluate('document.querySelectorAll(\".vw-page\").length')}"); shot("pdf")

            view("clip.webm", 1500)
            v = pg.evaluate("(() => { const v = document.querySelector('.vw-b video'); return v ? [v.readyState, Math.round(v.duration || 0), v.videoWidth, v.error && v.error.code] : null })()")
            if engine == "webkit" and v and v[3]:
                check("WebM video (this WebKit build has no VP8; the fallback shows instead)", "can't be played" in pg.inner_text(".vw-b"), str(v))
            else:
                check("WebM video loads its metadata", v and v[0] >= 1 and v[1] == 4 and v[2] == 320, str(v))
                ranges = []
                pg.on("response", lambda r: ranges.append(r.status) if "/argus/view/" in r.url and r.status == 206 else None)
                t = pg.evaluate("new Promise(r => { const v = document.querySelector('.vw-b video'); v.pause(); v.onseeked = () => r(v.currentTime); v.currentTime = 3; setTimeout(() => r(-1), 3000); })")
                check("and seeks", abs(t - 3) < 0.3, f"currentTime {t}")
            shot("video")

            def media(sel, f, secs, wait=1200):
                view(f, wait)
                st = None
                for _ in range(60):  # a conversion may still be running
                    st = pg.evaluate(f"(() => {{ const m = document.querySelector('.vw-b {sel}'); return m ? [m.readyState, Math.round(m.duration || 0), m.error && m.error.code, m.currentSrc || m.src] : null }})()")
                    if st and st[0] >= 1 and st[1] == secs: break
                    if not st: break
                    pg.wait_for_timeout(250)
                return st

            a = media("audio", "argus_intro.mp3", 6)
            check("an MP3 plays (6 s), straight or from the converted copy", a and a[0] >= 1 and a[1] == 6 and "can't be played" not in pg.inner_text(".vw-b"), str(a)); shot("mp3")
            if a and a[0] >= 1:
                t = pg.evaluate("new Promise(r => { const a = document.querySelector('.vw-b audio'); a.pause(); a.onseeked = () => r(a.currentTime); a.currentTime = 4; setTimeout(() => r(-1), 3000); })")
                check("and the MP3 seeks", abs(t - 4) < 0.5, f"currentTime {t}")
            check("media streams from the loopback server", a and a[3] and a[3].startswith("http://127.0.0.1:") and "?t=" in a[3], str(a and a[3]))
            v2 = media("video", "old.mkv", 3, 2500)
            check("an MKV no engine decodes plays from ffmpeg's copy", v2 and v2[0] >= 1 and v2[1] == 3 and "can't be played" not in pg.inner_text(".vw-b"), str(v2)); shot("mkv")

            view("tone.wav", 1200)
            a = pg.evaluate("(() => { const a = document.querySelector('.vw-b audio'); return a ? [a.readyState, Math.round(a.duration || 0), a.error && a.error.code] : null })()")
            check("WAV audio loads, 5 s long", a and a[0] >= 1 and a[1] == 5, str(a)); shot("audio")

            for f, sel, name in [("python-docx.docx", ".vw-md", "Word"), ("openpyxl.xlsx", ".vw-grid td", "Excel"), ("python-pptx.pptx", ".vw-slide", "PowerPoint")]:
                view(f, 900)
                check(f"{name} is drawn from the real dockit", pg.evaluate(f"!!document.querySelector('{sel}')"), pg.inner_text(".vw-b")[:80].replace("\n", " ")); shot(name.lower())

            view("main.go")
            check("highlight.js colours Go", pg.evaluate("document.querySelectorAll('.vw-b .hljs-keyword').length") >= 3)
            col = pg.evaluate("getComputedStyle(document.querySelector('.vw-b .hljs-keyword')).color")
            check("keywords get the theme colour", col not in ("", "rgb(242, 242, 244)"), col); shot("code")
            view("README.md"); check("Markdown renders a table", pg.evaluate("!!document.querySelector('.vw-md table')")); shot("markdown")
            view("data.csv"); check("CSV header row", pg.evaluate("[...document.querySelectorAll('.vw-grid thead th')].map(t=>t.textContent).join(',')") == ",name,qty,note"); shot("csv")
            view("conf.json"); check("JSON tree", pg.evaluate("document.querySelectorAll('.vw-json .jk').length") >= 4); shot("json")
            view("page.html"); pg.evaluate("document.querySelectorAll('.vw-seg button')[1].click()"); pg.wait_for_timeout(800)
            fr = pg.frames[-1]
            inner = fr.evaluate("document.body ? document.body.innerText : ''") if fr != pg.main_frame else ""
            check("HTML preview renders but runs no script", "Static" in inner and "SCRIPT RAN" not in inner and not pg.evaluate("!!window.__ran"), repr(inner[:40])); shot("html")
            view("bundle.zip"); check("zip entries listed", pg.evaluate("document.querySelectorAll('.vw-arc tbody tr').length") == 3); shot("archive")
            view("font.ttf", 1200); check("font specimen loads the font", pg.evaluate("document.fonts.size >= 1 && !!document.querySelector('.vw-font')")); shot("font")
            view("blob.bin"); check("hex view", pg.evaluate("(document.querySelector('.vw-hex pre')||{}).textContent||''").startswith("00000000  00 01 02")); shot("binary")
            pg.keyboard.press("Escape"); pg.wait_for_timeout(200)
            check("Esc closes", not pg.evaluate("!!document.querySelector('.vw-bg')"))
            bad = [e for e in errs if "vw" in e or "Viewer" in e or "pdf" in e.lower()]
            check("no page errors from the viewer", not bad, "; ".join(bad[:2]))
            b.close()
    print(f"\n{sum(1 for r in results if r[2])}/{len(results)} passed · shots in {out}")
    return 1 if fails else 0


if __name__ == "__main__":
    sys.exit(main())
