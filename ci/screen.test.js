// show_screen's card (pure_showscreen.go): ::screen[title](/argus/img/<id>.png)(live url) is drawn as a screen card with
// the screenshot this computer serves and a Watch live button; a web picture is never put in it, and a line with
// neither part stays text. Run: NODE_PATH=<jsdom> node ci/screen.test.js
const fs = require("fs"), path = require("path");
const { JSDOM } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

const dom = new JSDOM("<!doctype html><body></body>", { runScripts: "outside-only" });
const w = dom.window, d = w.document;
w.eval(fs.readFileSync(path.join(dist, "md.js"), "utf8"));
const MD = w.MD;
const box = html => { const el = d.createElement("div"); el.className = "md"; el.innerHTML = html; d.body.append(el); return el; };

let el = box(MD.render("Here it is.\n\n::screen[bright-lotus](/argus/img/0123456789abcdef.png)(https://live.example/vnc?id=1)\n\nDone."));
let c = el.querySelector("figure.rscreen");
ok(!!c, "a screen card is drawn");
ok(c && c.querySelector(".rstitle").textContent === "bright-lotus", "with its title");
ok(c && c.querySelector("img.rsimg").getAttribute("src") === "/argus/img/0123456789abcdef.png", "the screenshot this computer serves");
ok(c && c.querySelector(".rslive").dataset.live === "https://live.example/vnc?id=1", "Watch live carries the live link");
ok(!/::screen/.test(el.textContent), "the marker itself isn't shown");
ok(c && c.querySelector("button.rsfull"), "a screenshot has a full screen button");

el = box(MD.render("::screen[Orgo](/argus/img/0123456789abcdef.webp)()"));
c = el.querySelector("figure.rscreen");
ok(c && c.querySelector("img.rsimg") && !c.querySelector(".rslive"), "screenshot only: no Watch live");

el = box(MD.render("::screen[Orgo]()(https://live.example/v)"));
c = el.querySelector("figure.rscreen");
ok(c && !c.querySelector("img") && c.querySelector("button.rsempty.rslive"), "live link only: a Live view panel opens it");
ok(c && !c.querySelector(".rsfull"), "live link only: no full screen button (nothing to enlarge)");

el = box(MD.render("::screen[x](https://evil.example/a.png?d=SECRET)()"));
ok(!el.querySelector("figure.rscreen") && !el.querySelector("img[src^='https']"), "a web picture is never a screen card");
el = box(MD.render("::screen[x]()()"));
ok(!el.querySelector("figure.rscreen"), "neither part: no card");
el = box(MD.render('::screen[<b onclick=1>t</b>]()(https://live.example/v)'));
ok(!el.querySelector("b") && el.querySelector(".rstitle").textContent.includes("<b"), "the title is text, never markup");

console.log(`\n${n - fails}/${n} passed`);
process.exit(fails ? 1 : 0);
