# Every bundled logo (frontend/dist/icons/*.svg) drawn at the account-row size (16px) and the tile size (28px), at 1x and
# 2x, on the light and dark ground, with a check that each one loads and draws something. Needs playwright + chromium.
# python3 ci/logos_shots.py -> shots/logos-1x.png, shots/logos-2x.png; exits 1 if a logo fails to load or draws nothing.
import io, pathlib, sys
from PIL import Image
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent
icons = root / "frontend" / "dist" / "icons"
out = root / "shots"; out.mkdir(exist_ok=True)
names = sorted(p.stem for p in icons.glob("*.svg"))
cells = "".join(
    f'<div class="c"><div class="g l"><img src="{n}.svg" class="s16"><img src="{n}.svg" class="s28"></div>'
    f'<div class="g d"><img src="{n}.svg" class="s16"><img src="{n}.svg" class="s28"></div><span>{n}</span></div>' for n in names)
page = f"""<!doctype html><html><head><base href="{icons.as_uri()}/"><style>
body {{ margin: 12px; font: 11px sans-serif; display: grid; grid-template-columns: repeat(8, 120px); gap: 8px; background: #888; }}
.c {{ display: flex; flex-direction: column; gap: 3px; }} .g {{ display: flex; gap: 8px; align-items: center; padding: 6px; }}
.l {{ background: #fff; }} .d {{ background: #15171a; }} .s16 {{ width: 16px; height: 16px; object-fit: contain; }}
.s28 {{ width: 28px; height: 28px; object-fit: contain; }} span {{ color: #000; }}
</style></head><body>{cells}</body></html>"""
html = out / "logos.html"; html.write_text(page)
bad = []
seen = {}
with sync_playwright() as p:
    b = p.chromium.launch()
    for scale in (1, 2):
        pg = b.new_page(viewport={"width": 1040, "height": 900}, device_scale_factor=scale)
        pg.goto(html.as_uri()); pg.wait_for_timeout(500)
        # file:// images taint a canvas, so each mark is judged from a screenshot of its light and dark cells:
        # it must load and change enough pixels from the plain ground on at least one of them.
        for cell in pg.query_selector_all(".c"):
            name = cell.query_selector("span").inner_text()
            for g, ground in (("l", (255, 255, 255)), ("d", (21, 23, 26))):
                img = cell.query_selector(f".{g} img.s16")
                if not img.evaluate("i => i.complete && i.naturalWidth > 0"):
                    bad.append(f"{scale}x {name}: does not load"); continue
                im = Image.open(io.BytesIO(img.screenshot())).convert("RGB")
                drawn = sum(1 for px in im.get_flattened_data() if sum(abs(a - b) for a, b in zip(px, ground)) > 60)
                seen.setdefault((scale, name), []).append(drawn)
        pg.screenshot(path=str(out / f"logos-{scale}x.png"), full_page=True)
    b.close()
for (scale, name), drawn in seen.items():
    if max(drawn) < 0.12 * (16 * scale) ** 2:  # under an eighth of the 16px box on both grounds: blank or near-invisible
        bad.append(f"{scale}x {name}: draws {max(drawn)} px of {(16 * scale) ** 2}")
bad = sorted(set(bad))
print("logos:", len(names), "problems:", bad or "none")
sys.exit(1 if bad else 0)
