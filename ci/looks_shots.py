# Looks visibility audit (0.33.1): run: python ci/looks_shots.py  (Playwright). For each look in light and dark, on Home, Chat and
# Settings › Appearance, compares every visible text element's colour vs the pixels actually behind it (looks render over a photo).
import pathlib, sys, json, io
from PIL import Image
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent; mock=(root/"ci"/"mock.js").read_text(); url=(root/"frontend"/"dist"/"index.html").as_uri()
JS = r"""() => { const out=[]; const seen=new Set();
 for (const el of document.querySelectorAll('body *')) {
  if (!el.offsetParent && getComputedStyle(el).position!=='fixed') continue;
  const t=[...el.childNodes].filter(n=>n.nodeType===3&&n.textContent.trim()).map(n=>n.textContent.trim()).join(' ');
  if(!t) continue; if(el.closest('.shim')) continue; const cs=getComputedStyle(el); if(cs.visibility==='hidden'||+cs.opacity<0.2) continue;
  const r=el.getBoundingClientRect(); if(r.width<4||r.height<6||r.bottom<0||r.top>innerHeight||r.right<0||r.left>innerWidth) continue;
  const top=document.elementFromPoint(Math.min(innerWidth-1,Math.max(0,r.left+Math.min(r.width/2,20))), Math.min(innerHeight-1,Math.max(0,r.top+r.height/2)));
  if(top && top!==el && !el.contains(top) && !top.contains(el)) continue;
  const sel=el.tagName.toLowerCase()+(el.className&&typeof el.className==='string'?'.'+el.className.trim().split(/\s+/).slice(0,2).join('.'):'');
  out.push({t:t.slice(0,40),c:cs.color,cc:cs.color,x:r.left,y:r.top,w:r.width,h:r.height,sel,fs:parseFloat(cs.fontSize),fw:+cs.fontWeight});
 } return out; }"""
def lum(c):
    def ch(v):
        v/=255; return v/12.92 if v<=0.03928 else ((v+0.055)/1.055)**2.4
    return 0.2126*ch(c[0])+0.7152*ch(c[1])+0.0722*ch(c[2])
def ratio(a,b):
    la,lb=sorted([lum(a),lum(b)],reverse=True); return (la+0.05)/(lb+0.05)
def parse(c):
    import re; v=[float(x) for x in re.findall(r"[\d.]+",c)]; return v[:3], (v[3] if len(v)>3 else 1)
looks=(sys.argv[1] if len(sys.argv)>1 else "classic,graphite,aurora,dawn,mission,daylight").split(","); modes=(sys.argv[2] if len(sys.argv)>2 else "light,dark").split(",")
report={}
with sync_playwright() as p:
    b=p.chromium.launch()
    for lk in looks:
      for md in modes:
        pg=b.new_page(viewport={"width":1440,"height":900})
        pg.add_init_script(f"localStorage.setItem('argus.look','{'' if lk=='classic' else lk}');localStorage.setItem('argus.reduceMotion','1');window.__theme='{md}';"+mock)
        pg.goto(url); pg.wait_for_timeout(1200); pg.evaluate(f"S.prefs.theme='{md}'; applyTheme()"); pg.wait_for_timeout(250)
        bad=[]
        def audit(view):
            img=Image.open(io.BytesIO(pg.screenshot())).convert("RGB"); W,H=img.size
            for e in pg.evaluate(JS):
                rgb,a=parse(e["c"])
                x0,y0=max(0,int(e["x"])),max(0,int(e["y"])); x1,y1=min(W,int(e["x"]+e["w"])),min(H,int(e["y"]+e["h"]))
                if x1-x0<2 or y1-y0<2: continue
                px=list(img.crop((x0,y0,x1,y1)).resize((min(60,x1-x0),min(20,y1-y0))).getdata())
                # background = most common colour bucket in the box; text = given colour blended
                from collections import Counter
                bucket=Counter((r//12,g//12,b_//12) for r,g,b_ in px).most_common(1)[0][0]
                bg=[v*12+6 for v in bucket]
                fg=[rgb[i]*a+bg[i]*(1-a) for i in range(3)]
                r=ratio(fg,bg); need=3.0 if (e["fs"]>=18 or (e["fs"]>=14 and e["fw"]>=600)) else 4.5
                if r<min(need,3.0): bad.append((view,round(r,2),e["sel"],e["t"],e["c"],tuple(bg)))
        audit("home")
        pg.evaluate("show('work')"); pg.wait_for_timeout(300)
        pg.evaluate("sendText('Make a hello.txt in my project', [], [])"); pg.wait_for_timeout(150)
        pg.evaluate("""fire('thinking',0); fire('delta','I\\'ll create it with one command.'); fire('tool',{id:'b',name:'run_shell',args:'{"command":"echo hi > hello.txt"}'}); fire('confirm',{id:'c1',title:'Run this command?',detail:'echo hi > hello.txt'});""")
        pg.wait_for_timeout(400); audit("chat")
        pg.evaluate("show('settings','appearance')"); pg.wait_for_timeout(500); audit("appearance")
        report[f"{lk}-{md}"]=bad; pg.close()
for k,v in report.items():
    print(f"== {k}: {len(v)} below 3:1")
    for x in v[:12]: print("  ",x)
n=sum(len(v) for v in report.values())
print("looks shots ok" if not n else f"{n} text elements below 3:1"); sys.exit(1 if n else 0)
