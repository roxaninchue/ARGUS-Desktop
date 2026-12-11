// jsdom test (Dec 2026): a file attached to a reply (reply_files.go) is drawn by md.js as the composer's attachment
// chip, and a click (or Enter) on it opens it in the in-app viewer (ViewerOpenReply, viewer.js), whose "Open with
// app" asks Go to open it with this computer's app; Alt-click shows it in its folder. Only this computer's own
// /argus/file/<key>/ route becomes a card. Run: node ci/replyfiles.test.js (jsdom on NODE_PATH)
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };
const K = "0123456789abcdef", K2 = "fedcba9876543210";

(async () => {
  // md.js on its own: the card's markup.
  {
    const dom = new JSDOM("<!doctype html><body></body>", { runScripts: "outside-only" });
    const w = dom.window, d = w.document;
    w.eval(fs.readFileSync(path.join(dist, "md.js"), "utf8"));
    const box = html => { const el = d.createElement("div"); el.className = "md"; el.innerHTML = html; d.body.append(el); return el; };

    let el = box(w.MD.render(`Here is the report.\n\n[report.pdf · 1.2 MB](/argus/file/${K}/report.pdf)\n[data.csv · 3 KB](/argus/file/${K2}/data.csv)\n\nDone.`));
    const row = el.querySelector(".rfiles");
    const cards = [...el.querySelectorAll("a.rfile")];
    ok(!!row && cards.length === 2 && cards.every(c => c.parentElement === row), "lines of files on their own become one row of cards");
    ok(cards.every(c => c.classList.contains("achip") && c.classList.contains("k-file")), "a card is the composer's attachment chip");
    ok(cards[0].dataset.file === `/argus/file/${K}/report.pdf` && cards[1].dataset.file === `/argus/file/${K2}/data.csv`, "each card carries its route in data-file");
    ok(cards[0].querySelector(".an").textContent === "report.pdf" && cards[0].querySelector(".am").textContent === "1.2 MB", "the name and the size are split");
    ok(cards.every(c => c.getAttribute("role") === "button" && c.getAttribute("tabindex") === "0" && !c.hasAttribute("href")), "a card is a focusable button with no href");
    ok(/Here is the report/.test(el.textContent) && /Done\./.test(el.textContent), "the text around the cards stays");

    el = box(w.MD.render(`The file [notes.txt · 12 B](/argus/file/${K}/notes.txt) is ready.`));
    const inl = el.querySelector("a.rfile");
    ok(!!inl && inl.closest("p, div") && /The file/.test(el.textContent) && /is ready\./.test(el.textContent), "a file in a sentence is a card inside it");

    el = box(w.MD.render(`See [my_*draft*_v2 & **final**.md · 2 KB](/argus/file/${K}/my_draft.md) here.`));
    const odd = el.querySelector("a.rfile .an");
    ok(odd && odd.textContent === "my_*draft*_v2 & **final**.md" && !el.querySelector("em, strong") && !/<strong>|<em>/.test(el.querySelector("a.rfile").outerHTML), "emphasis never reaches a file's name: " + (odd && odd.textContent));

    for (const pre of ["", "In a sentence: "]) {
      el = box(w.MD.render(pre + `[<img src=x onerror=alert(1)>.txt · 1 KB](/argus/file/${K}/x.txt)`));
      ok(!el.querySelector("img") && el.querySelector("a.rfile .an").textContent === "<img src=x onerror=alert(1)>.txt", "a name with markup is text, not HTML" + (pre ? " (inline)" : ""));
    }

    el = box(w.MD.render(`[data.csv · 3 KB](/argus/file/${K}/data.csv) and [x](/argus/file/nothex/x.csv) and [y](https://example.com/argus/file/${K}/y.csv)`));
    ok(el.querySelectorAll("a.rfile").length === 1, "only this computer's route with a real key is a card");

    el = box(w.MD.render(`[plain-name](/argus/file/${K}/plain-name)`));
    const nosize = el.querySelector("a.rfile");
    ok(nosize && nosize.querySelector(".an").textContent === "plain-name" && !nosize.querySelector(".am"), "a label with no size is just the name");
  }

  // steps.js: the step row's wording for attach_file.
  {
    const S = require(path.join(dist, "steps.js"));
    ok(S.describe("attach_file", JSON.stringify({ path: "/home/sam/out/report.pdf" })) === "Attaching report.pdf", "one file reads Attaching <name>");
    ok(S.describe("attach_file", JSON.stringify({ paths: ["a.csv", "b.csv"] })) === "Attaching 2 files", "several read Attaching N files");
    ok(S.past("Attaching report.pdf").verb === "Attached" && S.notDone("attach_file", JSON.stringify({ path: "r.pdf" })).obj === "attach r.pdf", "done and not-done wording");
    const why = {
      "Not attached: /x/a.pdf: there is no such file.": "No such file",
      "Not attached: big.zip: it is 50.0 MB, over the 40.0 MB limit for a file in a reply.": "Too big",
      "Not attached: d: it is a folder: attach the files in it (file_list lists them).": "A folder",
      "Not attached: .env: it holds keys or passwords and the user didn't approve attaching it.": "Declined",
    };
    ok(Object.entries(why).every(([r, w]) => S.notRun(r) && S.notRunWhy(r) === w), "a refusal reads as not run, with a short reason");
  }

  // The whole app: clicking a card opens it in the viewer; the viewer's "Open with app" asks Go to open it.
  {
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

    const calls = [];
    const App = w.go.main.App;
    App.OpenReplyFile = async href => { calls.push(["open", href]); return href.includes(K2) ? "That file is no longer available here." : ""; };
    App.RevealReplyFile = async href => { calls.push(["reveal", href]); return ""; };
    App.ViewerOpenReply = async href => { calls.push(["view", href]); return href.includes(K2) ? { kind: "error", name: "old.zip", error: "That file is no longer available here." } : { kind: "text", name: "report.pdf", ext: "pdf", size: 12, url: "/argus/view/" + "a".repeat(24) + "/report.pdf", text: "hello" }; };

    const host = d.createElement("div"); host.className = "md";
    host.innerHTML = w.MD.render(`[report.pdf · 1.2 MB](/argus/file/${K}/report.pdf)\n[old.zip · 9 MB](/argus/file/${K2}/old.zip)`);
    d.body.append(host);
    const [card, gone] = host.querySelectorAll("a.rfile");
    ok(!!(card && card.querySelector(".ak svg")), "the card has the file's icon (FileIcons)");

    const ev = new w.MouseEvent("click", { bubbles: true, cancelable: true });
    card.querySelector(".an").dispatchEvent(ev); await tick(60);
    ok(calls.length === 1 && calls[0][0] === "view" && calls[0][1] === `/argus/file/${K}/report.pdf`, "a click opens the file in the viewer through ViewerOpenReply: " + JSON.stringify(calls));
    ok(ev.defaultPrevented && !card.classList.contains("gone"), "the click is the card's own and an opened card stays as it was");
    const vw = d.querySelector(".vw-bg .vw");
    ok(!!vw && d.querySelector(".vw-n").textContent === "report.pdf" && /hello/.test(d.querySelector(".vw-b").textContent), "the viewer shows the card's file");
    ok(d.querySelector(".vw-copy").hidden, "a card's file has no path to copy (the page never sees it)");
    d.querySelector(".vw-app").click(); await tick();
    ok(calls.length === 2 && calls[1][0] === "open" && calls[1][1] === `/argus/file/${K}/report.pdf`, "Open with app asks Go by the card's link (OpenReplyFile)");
    d.querySelector(".vw-reveal").click(); await tick();
    ok(calls.length === 3 && calls[2][0] === "reveal" && calls[2][1] === `/argus/file/${K}/report.pdf`, "Show in folder goes by the card's link too");
    d.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true })); await tick();
    ok(!d.querySelector(".vw-bg"), "Esc closes the viewer");

    card.dispatchEvent(new w.MouseEvent("click", { bubbles: true, cancelable: true, altKey: true })); await tick();
    ok(calls.length === 4 && calls[3][0] === "reveal" && !d.querySelector(".vw-bg"), "Alt-click shows it in its folder, without the viewer");

    card.focus();
    card.dispatchEvent(new w.KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true })); await tick(60);
    ok(calls.length === 5 && calls[4][0] === "view" && d.querySelector(".vw-bg"), "Enter on a focused card opens it in the viewer");
    w.ArgusViewer.close();

    gone.click(); await tick(60);
    ok(gone.classList.contains("gone") && /no longer available/.test(gone.title), "a card whose file is gone is dimmed and says why");
    ok(/no longer available/.test(d.querySelector(".vw-b").textContent), "and the viewer says so too");
    w.ArgusViewer.close();

    ok(!errs.some(e => /OpenReplyFile|RevealReplyFile|ViewerOpen|ArgusViewer|rfile/.test(e)), "no script errors from the cards: " + errs.slice(0, 2).join(" | "));
  }

  console.log(`${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
