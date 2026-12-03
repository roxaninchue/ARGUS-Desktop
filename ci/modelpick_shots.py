# Model picker screenshots (0.39.x): python ci/modelpick_shots.py [outdir]  (Playwright). Chat pill menu, Settings › Models,
# its default/add menus, and Add a provider › Custom with presets. Fails on any page error.
import pathlib, sys
from playwright.sync_api import sync_playwright
root = pathlib.Path(__file__).resolve().parent.parent; mock = (root/"ci"/"mock.js").read_text(); url = (root/"frontend"/"dist"/"index.html").as_uri()
out = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/tmp/mpshots"); out.mkdir(parents=True, exist_ok=True)
EXTRA = r"""
(function(){ const A = () => window.go.main.App;
 const G = [{provider:"gemini",short:"Google Gemini",models:[
   {provider:"gemini",short:"Google Gemini",id:"gemini-3.8-flash",name:"Gemini 3.8 Flash",tools:true,free:true,health:"ok",status:"Working"},
   {provider:"gemini",short:"Google Gemini",id:"gemini-3.8-pro",name:"Gemini 3.8 Pro",tools:true,health:"",status:"Ready"},
   {provider:"gemini",short:"Google Gemini",id:"gemma-3-27b-it",tools:false,health:"off",status:"Chat only",why:"Can't use tools, so it can't do work or Design"}]},
  {provider:"groq",short:"Groq",models:[
   {provider:"groq",short:"Groq",id:"openai/gpt-oss-120b",tools:true,free:true,health:"resting",status:"Resting"},
   {provider:"groq",short:"Groq",id:"moonshotai/kimi-k2-instruct",tools:true,free:true,status:"Ready"}]},
  {provider:"custom-lm-studio",short:"LM Studio",models:[{provider:"custom-lm-studio",short:"LM Studio",id:"qwen3-coder-30b",tools:true,status:"Ready"}]}];
 let cur = {auto:false,provider:"groq",model:"openai/gpt-oss-120b",short:"gpt-oss-120b",label:"Groq · openai/gpt-oss-120b",own:true};
 const patch = () => { const a = A(); if (!a) return setTimeout(patch, 20);
  a.ChatModel = async () => cur;
  a.ModelMenu = async () => ({current:cur, def:"Auto", recent:[G[0].models[0]], groups:G});
  a.SetChatModel = async (p,m) => { cur = p==="auto"?{auto:true,short:"Auto"}:!p?{auto:true}:{provider:p,model:m,short:m.split("/").pop(),own:true}; return cur; };
  a.CheckProvider = async d => ({ok:true, base: /\/v1$/.test(d.base)?"":(d.base||"").replace(/\/$/,"")+"/v1", models:[{id:"qwen3-coder-30b",tools:true,suggest:true,context:131072},{id:"llama-3.3-70b-instruct",tools:true,context:131072},{id:"nomic-embed-text",tools:false,why:"Can't use tools"}]});
 }; patch(); })();"""
with sync_playwright() as p:
    b = p.chromium.launch(); errs = []
    for md in ("light", "dark"):
        pg = b.new_page(viewport={"width": 1440, "height": 900}); pg.on("pageerror", lambda e: errs.append(str(e)))
        pg.add_init_script(f"localStorage.setItem('argus.reduceMotion','1');window.__theme='{md}';" + mock + EXTRA)
        pg.goto(url); pg.wait_for_timeout(1200); pg.evaluate(f"S.prefs.theme='{md}'; applyTheme()")
        pg.evaluate("show('work')" if pg.evaluate("typeof show") == "function" else "0"); pg.wait_for_timeout(400)
        if pg.locator("#mpill").count():
            pg.evaluate("ModelPill.sync()"); pg.wait_for_timeout(300)
            pg.click("#mpill"); pg.wait_for_timeout(500); pg.screenshot(path=str(out/f"1-chat-menu-{md}.png"))
            pg.keyboard.press("Escape")
        pg.evaluate("show('settings','models')"); pg.wait_for_timeout(700); pg.screenshot(path=str(out/f"2-settings-models-{md}.png"))
        if md == "light":
            pg.click(".mset .mbtn"); pg.wait_for_timeout(500); pg.screenshot(path=str(out/"3-settings-default-menu.png")); pg.mouse.click(5, 5)
            pg.evaluate("window.__openAddProvider=true; show('settings','providers')"); pg.wait_for_timeout(700)
            pg.locator(".aptile", has_text="Custom").click(); pg.wait_for_timeout(200)
            pg.locator(".appre button", has_text="LM Studio").click(); pg.wait_for_timeout(100)
            pg.fill(".apform input.field.mono[aria-label=Address]", "localhost:1234")
            pg.locator(".apform .btn.accent", has_text="Check").click(); pg.wait_for_timeout(500)
            pg.screenshot(path=str(out/"4-add-custom.png"), full_page=True)
        pg.close()
    b.close()
print("errors:", errs); sys.exit(1 if errs else 0)
