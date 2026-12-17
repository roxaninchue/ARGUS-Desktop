// The in-app file viewer (frontend/dist/viewer.js) in jsdom: NODE_PATH=<dir with jsdom> node ci/viewer.test.js
// Every kind it shows, with the Go side mocked (ViewerOpen, ViewerDoc, ViewerArchive, FMOpen, RevealFile), and the
// Files app opening a file into it. Strict: checks what was asked of Go as well as what is on screen, and that
// nothing from a file (names, cells, entries, Markdown, HTML) can run or inject markup.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
const URL0 = k => "/argus/view/" + String(k).padEnd(24, "0").slice(0, 24) + "/f";

// The files the mock Go side knows, by path.
const XSS = '<img src=x onerror="window.__xss=1">';
const F = {
  "/d/pic.png": { kind: "image", ext: "png", size: 2048, mod_text: "10:02", url: URL0("pic") },
  "/d/clip.mp4": { kind: "video", ext: "mp4", size: 5e6, url: URL0("clip"), stream: "http://127.0.0.1:5555" + URL0("clip") + "?t=tok" },
  "/d/movie.mkv": { kind: "video", ext: "mkv", size: 9e6, url: URL0("movie"), stream: "http://127.0.0.1:5555" + URL0("movie") + "?t=tok" },
  "/d/intro.mp3": { kind: "audio", ext: "mp3", size: 19e3, url: URL0("intro"), stream: "http://127.0.0.1:5555" + URL0("intro") + "?t=tok" },
  "/d/song.flac": { kind: "audio", ext: "flac", size: 3e6, url: URL0("song") },
  "/d/paper.pdf": { kind: "pdf", ext: "pdf", size: 9e4, url: URL0("paper") },
  "/d/letter.docx": { kind: "doc", ext: "docx", size: 9e3, url: URL0("letter") },
  "/d/book.xlsx": { kind: "doc", ext: "xlsx", size: 9e3, url: URL0("book") },
  "/d/deck.pptx": { kind: "doc", ext: "pptx", size: 9e3, url: URL0("deck") },
  "/d/README.md": { kind: "markdown", ext: "md", size: 60, url: URL0("readme"), text: "# Hello\n\nSome **bold** text.\n\n" + XSS + "\n" },
  "/d/data.csv": { kind: "csv", ext: "csv", size: 60, url: URL0("data"), text: 'name,qty,note\nPens,3,"blue, black"\n' + XSS + ',4,"multi\nline"\n' },
  "/d/conf.json": { kind: "json", ext: "json", size: 60, url: URL0("conf"), text: '{"name":"argus","n":3,"ok":true,"none":null,"list":[1,2,{"deep":"' + XSS.replace(/"/g, '\\"') + '"}]}' },
  "/d/bad.json": { kind: "json", ext: "json", size: 20, url: URL0("bad"), text: '{\n  "a": 1,\n  "b": \n}' },
  "/d/page.html": { kind: "html", ext: "html", size: 80, url: URL0("page"), text: "<!doctype html><h1>Hi</h1><script>parent.__ran=1<\/script>" },
  "/d/main.go": { kind: "text", ext: "go", size: 70, url: URL0("main"), text: 'package main\n\nimport "fmt"\n\nfunc main() {\n\tfmt.Println("hello")\n}\n' },
  "/d/notes.txt": { kind: "text", ext: "txt", size: 40, url: URL0("notes"), text: "alpha beta\nGamma alpha\n" + XSS + "\nALPHA\n" },
  "/d/huge.log": { kind: "text", ext: "log", size: 9e6, url: URL0("huge"), text: "line\n".repeat(10), trunc: true },
  "/d/empty.txt": { kind: "text", ext: "txt", size: 0, url: URL0("empty"), text: "" },
  "/d/stuff.zip": { kind: "archive", ext: "zip", size: 4e3, url: URL0("stuff") },
  "/d/Inter.woff2": { kind: "font", ext: "woff2", size: 9e4, url: URL0("font") },
  "/d/blob.bin": { kind: "binary", ext: "bin", size: 300, url: URL0("blob"), hex: "48656c6c6f00ff7e" + "41".repeat(20) },
  "/d/sub": { kind: "folder", ext: "", size: 0 },
  "/d/gone.txt": { kind: "error", ext: "txt", size: 0, error: "This file isn't there any more." },
};
for (const [p, f] of Object.entries(F)) { f.path = p; f.name = p.split("/").pop(); }
F["/d/" + XSS + ".txt"] = { kind: "text", ext: "txt", size: 2, url: URL0("xssname"), text: "hi", path: "/d/" + XSS + ".txt", name: XSS + ".txt" };

const DOCS = {
  [URL0("letter")]: () => ({ kind: "docx", markdown: "# Dear Kofi\n\nThanks for **everything**.\n\n- one\n- two\n\n" + XSS }),
  [URL0("book")]: part => (part === "Q2" ? { kind: "xlsx", sheets: ["Q1", "Q2"], sheet: "Q2", rows: [["only q2"]], cols: 1, total_rows: 1, total_cols: 1 }
    : { kind: "xlsx", sheets: ["Q1", "Q2"], sheet: "Q1", rows: [["Item", "Qty"], ["Pens", "3"], [XSS, ""]], cols: 2, total_rows: 5000, total_cols: 2 }),
  [URL0("deck")]: () => ({ kind: "pptx", pages: 2, slides: [{ n: 1, text: "Welcome\nTo the deck" }, { n: 2, text: "" }] }),
  [URL0("paper")]: () => ({ kind: "pdf", pages: 2, text: "--- Page 1 ---\nHello PDF text" }),
};
const ARCH = { [URL0("stuff")]: { format: "zip", total: 4, size: 15, entries: [{ name: "docs/", dir: true }, { name: "docs/a.txt", size: 5, mod: "01 Dec 2026 10:00" }, { name: "../evil.sh", size: 5 }, { name: XSS, size: 5 }] } };

async function load(opts = {}) {
  const html = require("./apps.js")(fs.readFileSync(path.join(dist, "index.html"), "utf8"), ["music", "video"]); // Store apps (store.js)
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const vc = new VirtualConsole(), errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.HTMLMediaElement.prototype.play = function () { return Promise.resolve(); };
      w.HTMLMediaElement.prototype.pause = function () { this.__paused = (this.__paused || 0) + 1; };
      w.HTMLMediaElement.prototype.load = function () {};
      w.eval(mock);
      w.__calls = [];
      const old = w.go.main.App, log = (...a) => w.__calls.push(a);
      const X = {
        ViewerOpen: async p => { log("open", p); await new Promise(r => setTimeout(r, 5)); return F[p] ? JSON.parse(JSON.stringify(F[p])) : { kind: "error", name: p.split("/").pop(), error: "This file isn't there any more." }; },
        ViewerDoc: async (u, part) => { log("doc", u, part); return DOCS[u] ? DOCS[u](part) : { error: "Open the file again; the viewer lost track of it." }; },
        ViewerArchive: async u => { log("arc", u); return ARCH[u] || { error: "nope", entries: [] }; },
        FMOpen: async p => { log("fmopen", p); return null; },
        ViewerPlayable: async u => { log("play", u); await new Promise(r => setTimeout(r, 20)); return (w.__playable || {})[u] || { error: "This video's format can't be played here, and converting it needs ffmpeg, which isn't installed." }; },
        RevealFile: async p => { log("reveal", p); },
        FMPlaces: async () => [{ name: "Home", path: "/d", icon: "home" }],
        FMList: async dir => ({ path: "/d", crumbs: [{ name: "d", path: "/d" }], entries: [
          { name: "sub", path: "/d/sub", is_dir: true, size: 0, ext: "", mod_text: "", mod_unix: 1 },
          { name: "main.go", path: "/d/main.go", is_dir: false, size: 70, ext: "go", mod_text: "", mod_unix: 1 },
          { name: "notes.txt", path: "/d/notes.txt", is_dir: false, size: 40, ext: "txt", mod_text: "", mod_unix: 1 },
          { name: "pic.png", path: "/d/pic.png", is_dir: false, size: 2048, ext: "png", mod_text: "", mod_unix: 1 }] }),
        FMPreview: async p => ({ kind: "text", name: p.split("/").pop(), path: p, size: 1, text: "x" }),
      };
      w.go.main.App = new Proxy({}, { get: (t, k) => X[k] || old[k] });
    },
  });
  const w = dom.window;
  // The viewer loads highlight.js on first use with a <script src>; jsdom here fetches nothing, so run the file.
  new w.MutationObserver(ms => ms.forEach(m => m.addedNodes.forEach(n => {
    if (n.tagName === "SCRIPT" && /highlight\.min\.js$/.test(n.src || "")) setTimeout(() => { w.eval(fs.readFileSync(path.join(dist, "vendor/hljs/highlight.min.js"), "utf8")); n.onload && n.onload(); }, 5);
  }))).observe(w.document.head, { childList: true });
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  await tick(300);
  return { w, d: w.document, errs };
}
const calls = (w, k) => w.__calls.filter(c => c[0] === k);
const key = (w, el, k, o = {}) => el.dispatchEvent(new w.KeyboardEvent("keydown", Object.assign({ key: k, bubbles: true, cancelable: true }, o)));

(async () => {
  const { w, d, errs } = await load();
  const $ = s => d.querySelector(s), $$ = s => [...d.querySelectorAll(s)], V = w.ArgusViewer;
  const open = async (p, o) => { await V.open(p, o); await tick(40); };
  ok(!!V && !!w.ArgusViewerLogic && !w.hljs, "viewer and its rules are loaded; highlight.js waits for the first code view");

  // ---------------------------------------------------------------- the window
  const opener = d.createElement("button"); d.body.append(opener); opener.focus();
  await open("/d/main.go", { list: ["/d/main.go", "/d/notes.txt", "/d/pic.png"] });
  ok($(".vw-bg .vw[role=dialog][aria-modal=true]"), "it opens as a modal dialog over the app");
  ok(calls(w, "open").length === 1 && calls(w, "open")[0][1] === "/d/main.go", "it asked Go for the file once, by its path");
  ok($(".vw-n").textContent === "main.go" && $(".vw-s").textContent === "GO source \u00b7 70 B", "header: name, then kind and size (" + $(".vw-s").textContent + ")");
  ok(d.activeElement === $(".vw-close"), "focus moves to Close");
  ok(!$(".vw-prev").hidden && $(".vw-prev").disabled && !$(".vw-next").disabled, "first of three: Previous is off, Next is on");
  ok(!$(".vw-copy").hidden && !$(".vw-reveal").hidden && !$(".vw-app").hidden, "a file with a path offers Copy path, Show in folder and Open with app");

  // ---------------------------------------------------------------- code
  for (let i = 0; i < 50 && !w.hljs; i++) await tick(20); await tick(20);
  ok(!!w.hljs, "highlight.js loads when code is first shown");
  const code = $(".vw-b code");
  ok(code.classList.contains("hljs") && code.querySelector(".hljs-keyword") && /package/.test(code.querySelector(".hljs-keyword").textContent), "Go source is highlighted");
  ok($(".vw-gut").textContent === "1\n2\n3\n4\n5\n6\n7", "line numbers match the lines (7, no extra for the final newline)");
  ok(code.textContent === F["/d/main.go"].text, "the text is shown exactly");
  $(".vw-wrapb").click();
  ok($(".vw-code").classList.contains("wrap") && $(".vw-wrapb").classList.contains("on"), "Wrap lines toggles wrapping");
  $(".vw-wrapb").click();
  $(".vw-app").click(); await tick();
  ok(calls(w, "fmopen").length === 1 && calls(w, "fmopen")[0][1] === "/d/main.go", "Open with app hands the path to FMOpen");
  $(".vw-reveal").click(); await tick();
  ok(calls(w, "reveal").length === 1 && calls(w, "reveal")[0][1] === "/d/main.go", "Show in folder reveals it");

  // ---------------------------------------------------------------- walking the folder
  key(w, d.body, "ArrowRight"); await tick(50);
  ok($(".vw-n").textContent === "notes.txt" && calls(w, "open").length === 2, "→ opens the next file");
  ok(!$(".vw-prev").disabled && !$(".vw-next").disabled, "in the middle both arrows are on");
  // find
  key(w, d.body, "f", { ctrlKey: true }); await tick();
  const fin = $(".vw-find input");
  ok(fin && d.activeElement === fin, "Ctrl+F opens Find and focuses it");
  fin.value = "alpha"; fin.dispatchEvent(new w.Event("input")); await tick();
  ok($$(".vw-b mark").length === 3 && $(".vw-b mark.on").textContent === "alpha" && $(".vw-fc").textContent === "1 / 3", "Find marks every match, case-insensitive, and counts them");
  key(w, fin, "Enter"); await tick();
  ok($(".vw-fc").textContent === "2 / 3" && $$(".vw-b mark")[1].classList.contains("on"), "Enter goes to the next match");
  key(w, fin, "Enter", { shiftKey: true }); key(w, fin, "Enter", { shiftKey: true }); await tick();
  ok($(".vw-fc").textContent === "3 / 3", "Shift+Enter goes back, wrapping round");
  key(w, fin, "ArrowRight"); await tick(40);
  ok($(".vw-n").textContent === "notes.txt", "arrows typed in Find don't change the file");
  fin.value = "zzz"; fin.dispatchEvent(new w.Event("input")); await tick();
  ok($(".vw-fc").textContent === "No matches" && !$(".vw-b mark"), "no match says so");
  ok(!w.__xss && !$(".vw-b img"), "file text is never markup (a line with an <img onerror> stays text)");
  key(w, fin, "Escape"); await tick();
  ok(!$(".vw-find") && $(".vw-bg"), "Esc in Find closes Find, not the viewer");
  key(w, d.body, "ArrowRight"); await tick(60);
  ok($(".vw-n").textContent === "pic.png" && $(".vw-next").disabled, "→ again reaches the last file; Next is off");
  key(w, d.body, "ArrowRight"); await tick(40);
  ok(calls(w, "open").length === 3, "→ at the end asks for nothing (no wrap)");

  // ---------------------------------------------------------------- pictures
  const img = $(".vw-img");
  ok(img && img.getAttribute("src") === F["/d/pic.png"].url && img.alt === "pic.png", "a picture loads from its /argus/view/ address");
  Object.defineProperty(img, "naturalWidth", { value: 800 }); Object.defineProperty(img, "naturalHeight", { value: 600 });
  img.dispatchEvent(new w.Event("load")); await tick();
  ok($(".vw-zoom").textContent === "Fit", "it starts fitted");
  key(w, d.body, "+"); await tick();
  ok($(".vw-zoom").textContent === "125%" && img.style.width === "1000px" && $(".vw-stage").classList.contains("zoomed"), "+ zooms in a step from 100% (" + $(".vw-zoom").textContent + ", " + img.style.width + ")");
  key(w, d.body, "+"); key(w, d.body, "-"); key(w, d.body, "-"); await tick();
  ok($(".vw-zoom").textContent === "100%" && img.style.width === "800px", "- zooms back out");
  $$(".vw-tools .vw-btn").find(b => b.getAttribute("aria-label") === "Rotate").click(); await tick();
  ok(img.style.getPropertyValue("--r") === "90deg", "Rotate turns it a quarter");
  key(w, d.body, "0"); await tick();
  ok($(".vw-zoom").textContent === "Fit" && !$(".vw-stage").classList.contains("zoomed"), "0 fits it again");
  img.dispatchEvent(new w.Event("error")); await tick();
  ok(/format can't be shown/.test($(".vw-b").textContent) && $(".vw-fb-app"), "a picture that won't decode says so and offers the app");
  key(w, d.body, "ArrowLeft"); await tick(60);
  ok($(".vw-n").textContent === "notes.txt", "← goes back");

  // ---------------------------------------------------------------- Esc and focus
  key(w, d.body, "Escape"); await tick();
  ok(!$(".vw-bg") && !V.isOpen(), "Esc closes the viewer");
  ok(d.activeElement === opener, "focus goes back where it was");

  // ---------------------------------------------------------------- video and audio
  w.ArgusMusic.state = () => ({ playing: true }); let toggled = 0; w.ArgusMusic.toggle = () => { toggled++; };
  await open("/d/clip.mp4");
  const v = $(".vw-b video");
  ok(v && v.getAttribute("src") === F["/d/clip.mp4"].stream && v.controls && v.hasAttribute("playsinline"), "video plays from the loopback stream first, with controls");
  v.dispatchEvent(new w.Event("play"));
  ok(toggled === 1, "playing a video pauses Music");
  v.dispatchEvent(new w.Event("error")); await tick();
  ok(v.isConnected && v.getAttribute("src") === F["/d/clip.mp4"].url, "when the stream fails it tries the same-origin address");
  v.dispatchEvent(new w.Event("error")); await tick(5);
  ok(/Converting for playback/.test($(".vw-b").textContent), "then it says it is converting");
  await tick(60);
  ok(calls(w, "play").slice(-1)[0][1] === F["/d/clip.mp4"].url, "and asks Go for a playable copy of that file");
  ok(/needs ffmpeg/.test($(".vw-b").textContent) && $(".vw-fb-app") && !$(".vw-converting"), "a video nothing can play says why and offers the app");
  $(".vw-fb-app").click(); await tick();
  ok(calls(w, "fmopen").slice(-1)[0][1] === "/d/clip.mp4", "and that button opens it with the app");
  // A song the WebView can't decode plays from the copy ffmpeg made.
  const CONV = { url: URL0("introogg"), stream: "http://127.0.0.1:5555" + URL0("introogg") + "?t=tok", mime: "audio/ogg" };
  w.__playable = { [F["/d/intro.mp3"].url]: CONV };
  await open("/d/intro.mp3");
  let ia = $(".vw-b audio");
  ok(ia && ia.getAttribute("src") === F["/d/intro.mp3"].stream && $(".vw-at").textContent === "intro.mp3", "an MP3 starts on the loopback stream");
  ia.dispatchEvent(new w.Event("error")); await tick(5);
  ia.dispatchEvent(new w.Event("error")); await tick(60);
  ok(ia.isConnected && ia.getAttribute("src") === CONV.stream && !$(".vw-converting"), "when neither address plays, the converted copy plays in the same player");
  ia.dispatchEvent(new w.Event("error")); await tick();
  ok(ia.isConnected && ia.getAttribute("src") === CONV.url, "the copy also falls back to its same-origin address");
  const playsBefore = calls(w, "play").length;
  ia.dispatchEvent(new w.Event("error")); await tick(60);
  ok(calls(w, "play").length === playsBefore && /audio format can't be played/.test($(".vw-b").textContent), "it converts once, then offers the app");
  // Leaving while it converts doesn't paint over the next file.
  w.__playable = {};
  await open("/d/movie.mkv");
  const mv = $(".vw-b video");
  mv.dispatchEvent(new w.Event("error")); await tick(2); mv.dispatchEvent(new w.Event("error")); await tick(2);
  await open("/d/main.go"); await tick(60);
  ok($(".vw-b .vw-code") && !/needs ffmpeg/.test($(".vw-b").textContent), "a conversion that ends after moving on changes nothing");
  // Closing stops media without starting a conversion.
  await open("/d/intro.mp3");
  const n0 = calls(w, "play").length; key(w, d.body, "Escape"); await tick(60);
  ok(calls(w, "play").length === n0 && !$(".vw-bg"), "closing a song doesn't try to convert it");

  await open("/d/song.flac");
  const au = $(".vw-b audio");
  ok(au && au.getAttribute("src") === F["/d/song.flac"].url && $(".vw-at").textContent === "song.flac", "audio has its player and its name");
  const paused = au.__paused || 0;
  await open("/d/notes.txt");
  ok((au.__paused || 0) > paused && !au.getAttribute("src"), "moving on stops the audio and lets go of the file");

  // ---------------------------------------------------------------- PDF
  let pdfAsk = null, rendered = 0;
  V._pdfjs = () => ({ getDocument: o => { pdfAsk = o; return { promise: Promise.resolve({ numPages: 3, getPage: async i => ({ getViewport: ({ scale }) => ({ width: 600 * scale, height: 800 * scale }), render: () => { rendered++; return { promise: Promise.resolve() }; } }) }) }; } });
  await open("/d/paper.pdf"); await tick(40);
  ok(pdfAsk && pdfAsk.url === F["/d/paper.pdf"].url && pdfAsk.isEvalSupported === false, "PDF.js gets the file's address, with eval off");
  ok($$(".vw-page").length === 3 && $$(".vw-page canvas").length === 3 && $(".vw-pos").textContent === "1 / 3", "every page gets a canvas (first pages drawn at once without IntersectionObserver)");
  const pages = $$(".vw-page"); pages.forEach((p, i) => { Object.defineProperty(p, "offsetTop", { value: 18 + i * 1000 }); Object.defineProperty(p, "offsetHeight", { value: 990 }); });
  $(".vw-b").scrollTop = 1500; $(".vw-b").dispatchEvent(new w.Event("scroll")); await tick();
  ok($(".vw-pos").textContent === "2 / 3", "the page counter follows the page at the top (" + $(".vw-pos").textContent + ")");
  $$(".vw-seg button")[1].click(); await tick(40);
  ok(/Hello PDF text/.test($(".vw-pdftext").textContent) && calls(w, "doc").slice(-1)[0][1] === F["/d/paper.pdf"].url, "the Text tab shows the PDF's text from Go");
  V._pdfjs = () => ({ getDocument: () => ({ promise: Promise.reject(new Error("bad pdf")) }) });
  await open("/d/paper.pdf"); await tick(40);
  ok(/pages couldn't be drawn/.test($(".vw-note").textContent) && /Hello PDF text/.test($(".vw-pdftext").textContent), "a PDF that PDF.js can't open falls back to its text");
  V._pdfjs = () => { throw new Error("no pdf.js"); };
  await open("/d/paper.pdf"); await tick(40);
  ok(/Hello PDF text/.test($(".vw-b").textContent), "without PDF.js at all, the text still shows");

  // ---------------------------------------------------------------- Office
  await open("/d/letter.docx"); await tick();
  ok($(".vw-md h1") && $(".vw-md h1").textContent === "Dear Kofi" && $(".vw-md strong") && $$(".vw-md li").length === 2, "Word: headings, bold and lists drawn from its Markdown");
  ok($(".vw-s").textContent.startsWith("Word document"), "Word is named in the header");
  ok(!w.__xss && !$(".vw-md img[src=x]"), "markup in a document is not run");
  await open("/d/book.xlsx"); await tick();
  ok($$(".vw-grid thead th").map(t => t.textContent).join(",") === ",A,B", "Excel: lettered columns");
  ok($$(".vw-grid tbody tr").length === 3 && $$(".vw-grid tbody td.rn").map(t => t.textContent).join(",") === "1,2,3", "and numbered rows");
  ok($$(".vw-grid tbody td")[5].classList.contains("num") && !$$(".vw-grid tbody td")[4].classList.contains("num"), "numbers line up right");
  ok(/Showing 3 of 5000 rows/.test($(".vw-note").textContent), "a cut sheet says how much is shown");
  ok($$(".vw-seg button").map(b => b.textContent).join(",") === "Q1,Q2" && $(".vw-seg button.on").textContent === "Q1", "a tab per sheet, the active one on");
  $$(".vw-seg button")[1].click(); await tick();
  ok(calls(w, "doc").slice(-1)[0][2] === "Q2" && /only q2/.test($(".vw-grid").textContent) && $$(".vw-seg").length === 1, "a sheet tab asks Go for that sheet, keeping one set of tabs");
  ok(!w.__xss && !$(".vw-grid img"), "cells are text");
  await open("/d/deck.pptx"); await tick();
  ok($$(".vw-slide").length === 2 && $(".vw-slide h2").textContent === "Welcome" && /No text on this slide/.test($$(".vw-slide")[1].textContent), "PowerPoint: a card per slide, its first line as the title");

  // ---------------------------------------------------------------- Markdown, CSV, JSON, HTML
  await open("/d/README.md");
  ok($(".vw-md h1").textContent === "Hello" && $(".vw-md strong").textContent === "bold" && !w.__xss && !$(".vw-md img[src=x]"), "Markdown is drawn, and raw HTML in it doesn't run");
  $$(".vw-seg button")[1].click(); await tick();
  ok($(".vw-b code") && /# Hello/.test($(".vw-b code").textContent) && $(".vw-findb"), "Source shows the Markdown as code, with Find");
  $$(".vw-seg button")[0].click(); await tick();
  ok(!$(".vw-findb") && !$(".vw-wrapb") && $(".vw-md"), "back to View, the code tools go away");

  await open("/d/data.csv");
  ok($$(".vw-grid thead th").map(t => t.textContent).join("|") === "|name|qty|note", "CSV: the first row is the header");
  ok($$(".vw-grid tbody tr").length === 2 && $$(".vw-grid tbody tr")[0].children[3].textContent === "blue, black", "quoted commas stay in their cell");
  ok($$(".vw-grid tbody tr")[1].children[3].textContent === "multi\nline" && !w.__xss && !$(".vw-grid img"), "quoted newlines too; cells are text");

  await open("/d/conf.json");
  ok($(".vw-json details[open] summary .jt").textContent === "{5}" && $$(".vw-json .jk").map(k => k.textContent).slice(0, 5).join(",") === "name,n,ok,none,list", "JSON: a tree with the keys in order");
  ok($(".vw-json .js").textContent === '"argus"' && $(".vw-json .jd").textContent === "3" && $(".vw-json .jb").textContent === "true" && $(".vw-json .jn").textContent === "null", "strings, numbers, booleans and null are told apart");
  ok(!w.__xss && !$(".vw-json img"), "string values are text");
  await open("/d/bad.json");
  ok(/Not valid JSON: line 4, column 1/.test($(".vw-note").textContent) && $(".vw-b code"), "broken JSON shows as text with where it breaks (" + $(".vw-note").textContent + ")");

  await open("/d/page.html");
  ok($(".vw-b code.hljs") && $(".vw-seg button.on").textContent === "Source", "HTML opens on its source, highlighted");
  $$(".vw-seg button")[1].click(); await tick();
  const fr = $(".vw-frame");
  ok(fr && fr.getAttribute("sandbox") === "" && fr.srcdoc === F["/d/page.html"].text && !w.__ran, "Preview is a frame sandboxed with every permission off (no scripts, no Argus)");

  // ---------------------------------------------------------------- big, empty, archive, font, bytes, folder, errors
  await open("/d/huge.log");
  ok(/Showing the first 50 B of 8.6 MB/.test($(".vw-note").textContent), "a cut text file says so (" + $(".vw-note").textContent + ")");
  await open("/d/empty.txt");
  ok($(".vw-code.empty") && $(".vw-gut").textContent === "1", "an empty file shows an empty editor");

  await open("/d/stuff.zip"); await tick();
  ok(calls(w, "arc").slice(-1)[0][1] === F["/d/stuff.zip"].url, "an archive is listed by Go");
  ok(/4 items \(3 files\) · 15 B unpacked · ZIP/.test($(".vw-note").textContent), "with a summary (" + $(".vw-note").textContent + ")");
  const arcRows = $$(".vw-arc tbody tr");
  ok(arcRows.length === 4 && arcRows[0].classList.contains("dir") && arcRows[1].children[0].style.paddingLeft === "26px", "folders are marked and their files indented");
  ok(arcRows[2].children[0].textContent.includes("evil.sh") && !w.__xss && !$(".vw-arc td img"), "entry names are text, and a ../ name is just shown");

  w.FontFace = function (fam, src) { this.fam = fam; this.src = src; this.load = async () => this; };
  w.document.fonts = { add() {} };
  await open("/d/Inter.woff2"); await tick();
  ok($(".vw-font") && $$(".vw-fs").length === 6 && /^vwf/.test($(".vw-font").style.fontFamily.replace(/['"]/g, "")), "a font shows a specimen in itself");
  w.FontFace = function () { this.load = async () => { throw new Error("bad"); }; };
  await open("/d/Inter.woff2"); await tick();
  ok(/font couldn't be loaded/.test($(".vw-b").textContent), "a font that won't load says so");

  await open("/d/blob.bin");
  ok(/^00000000  48 65 6c 6c 6f 00 ff 7e 41 41 41 41 41 41 41 41  Hello..~AAAAAAAA/.test($(".vw-hex pre").textContent) && $$(".vw-hex pre")[0].textContent.split("\n").length === 2, "anything else: a hex view of its first bytes");
  await open("/d/sub");
  ok(/This is a folder/.test($(".vw-b").textContent) && $(".vw-app").hidden, "a folder says so, with no Open with app");
  await open("/d/gone.txt");
  ok(/isn't there any more/.test($(".vw-b").textContent) && $(".vw-app").hidden && !$(".vw-fb-app"), "a missing file says so, with nothing to open");
  await open("/d/" + XSS + ".txt");
  ok($(".vw-n").textContent === XSS + ".txt" && !w.__xss && !$(".vw-h img"), "a file name is text in the header");

  // A slow file overtaken by the next one never paints over it.
  const slow = w.go.main.App.ViewerOpen;
  V.open("/d/main.go"); V.open("/d/notes.txt"); await tick(80);
  ok($(".vw-n").textContent === "notes.txt" && /alpha beta/.test($(".vw-b").textContent), "only the last file asked for is shown");
  V.close();

  // ---------------------------------------------------------------- the Files app opens files here
  w.show("files"); await tick(300);
  const row = [...d.querySelectorAll(".fm-row")].find(r => r.dataset.path === "/d/notes.txt");
  ok(!!row, "Files lists the folder");
  const before = calls(w, "fmopen").length;
  row.dispatchEvent(new w.MouseEvent("dblclick", { bubbles: true })); await tick(60);
  ok(V.isOpen() && $(".vw-n").textContent === "notes.txt" && calls(w, "fmopen").length === before, "double-clicking a file opens it in the viewer, not the system app");
  ok(!$(".vw-prev").disabled && !$(".vw-next").disabled, "with the folder's files to walk (folders left out)");
  key(w, d.body, "ArrowLeft"); await tick(60);
  ok($(".vw-n").textContent === "main.go" && $(".vw-prev").disabled, "← walks to the folder's first file");
  key(w, d.body, "Escape"); await tick();
  const dir = [...d.querySelectorAll(".fm-row")].find(r => r.dataset.path === "/d/sub");
  const opensBefore = calls(w, "open").length;
  dir.dispatchEvent(new w.MouseEvent("dblclick", { bubbles: true })); await tick(60);
  ok(!V.isOpen() && calls(w, "open").length === opensBefore, "a folder still opens in Files, not the viewer");

  ok(!errs.some(e => /viewer|Viewer|vw-/.test(e)), "no script errors from the viewer: " + errs.filter(e => /viewer|Viewer|vw-/.test(e)).slice(0, 2).join(" | "));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
