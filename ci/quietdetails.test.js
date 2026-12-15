// jsdom test: the chat's small details stay quiet (2026-12-15 review, item 15): no red dots beside "Read", no "The start
// of this chat" label, no route dot without a name, and message actions only on the newest answer until hovered or
// focused. Run: NODE_PATH=<jsdom> node ci/quietdetails.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);

  await w.newChat(); await tick(150);
  w.sendText("Check my unread mail", []); await tick(120);
  w.fire("tool", { id: "a1", name: "app_run", args: '{"name":"gmail_search","summary":"Checking your unread mail"}' }); await tick(40);
  w.fire("tool_done", { id: "a1", result: "ok" });
  w.fire("delta", "You have 14 unread."); await tick(40); w.fire("done", {}); await tick(200);

  const st = d.querySelector("#log .msg.user > .dstat");
  ok(st && st.querySelector(".dsd") && !st.querySelector(".dd"), "delivery dots are .dsd, not the diff counter's red .dd");
  const css = fs.readFileSync(path.join(dist, "chat.css"), "utf8");
  ok(/\.msg\.user > \.dstat:not\(\[data-state=sending\]\) \.dsd \{ display: none; \}/.test(css), "the dots show only while sending; Sent and Read are the word alone");
  ok(!/\.dstat[^{]*\.dd\b/.test(css), "no delivery rule still styles .dd");

  const bar = d.querySelector("#log .olderbar");
  ok(!bar || !/start of this chat/i.test(bar.textContent), "no \"The start of this chat\" label over a chat");
  ok(/\.olderbar\.end \{ min-height: 0; margin: 0; \}/.test(fs.readFileSync(path.join(dist, "onechat.css"), "utf8")), "and the empty end bar takes no space");

  const routeDots = [...d.querySelectorAll("#log .meta .route")].filter(r => r.querySelector(".dot") && !r.textContent.trim());
  ok(routeDots.length === 0, "no route dot without a route name beside it");

  ok(/\.msg:not\(\.newest\) > \.meta \.gm \.ga \{ opacity: 0;/.test(css) && /\.msg:not\(\.newest\):focus-within > \.meta \.gm \.ga/.test(css),
    "Copy, Quote and Retry show on the newest answer; elsewhere on hover or keyboard focus");
  const newest = [...d.querySelectorAll("#log .msg.argus")].pop();
  ok(newest && newest.classList.contains("newest") && newest.querySelectorAll(".meta .gm .ga").length >= 2, "the newest answer keeps its actions");
  ok(errs.length === 0, "no page errors: " + errs.slice(0, 2).join(" / "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
