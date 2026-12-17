// v0.27 Music screen (frontend/dist/music.js) in jsdom: node ci/music.test.js with jsdom on NODE_PATH.
// The Spotify-style layout: a left rail, Home with a greeting, quick picks and YouTube Music shelves
// of square cards that keep loading while you scroll (MediaMusicHome), a playlist or album page
// (MediaMusicList), songs that stream when they play (MediaStoreOpen), and the now-playing bar.
// Strict: every step checks what the backend was asked, not only what the page shows.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (c, m) => { n++; if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

// The fake Home feed: page "" -> 2 shelves, "p2" -> a repeated shelf + 1 new, "p3" -> the end.
const thumb = c => "data:image/svg+xml;utf8," + encodeURIComponent(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10" fill="${c}"/></svg>`);
const song = (id, title, author) => ({ source: "youtube", id, title, author, thumb: thumb("#f72585"), square: true, licence: "YouTube", extra: { kind: "song" } });
const list = (id, title, author, kind) => ({ source: "ytmusic", id, title, author, thumb: thumb("#3a0ca3"), square: true, licence: "YouTube", extra: { kind } });
const PAGES = {
  "": { shelves: [
    { id: "s-quick", title: "Quick picks", subtitle: "", items: [song("v1", "Calm Down", "Rema"), song("v2", "Last Last", "Burna Boy"), list("VLPL1", "Afro Hits", "YouTube Music", "playlist"), song("v3", "Free Mind", "Tems")] },
    { id: "s-albums", title: "Albums for you", subtitle: "Based on what you play", items: [list("MPREb_1", "Love, Damini", "Burna Boy", "album"), list("VLPL2", "Amapiano Now", "YouTube Music", "playlist")] },
  ], next: "p2", from: "ytmusic" },
  p2: { shelves: [
    { id: "s-quick", title: "Quick picks", items: [song("v1", "Calm Down", "Rema")] },
    { id: "s-chill", title: "Chill <b>vibes</b>", items: [song("v4", "<img src=x onerror=\"window.__xss=1\">Lo-fi", "Chill Room"), song("v5", "Rain", "Ana")] },
    { id: "s-empty", title: "Empty", items: [] },
  ], next: "p3", from: "search" },
  p3: { shelves: [{ id: "s-last", title: "Last shelf", items: [song("v6", "Sunday", "Yo Maps")] }], next: "", from: "search" },
};
const LISTS = { VLPL1: { title: "Afro Hits", author: "YouTube Music", thumb: thumb("#3a0ca3"), items: [song("v7", "Essence", "Wizkid"), song("v8", "Peru", "Fireboy DML"), song("v9", "Water", "Tyla")] } };

async function load(opts = {}) {
  const html = require("./apps.js")(fs.readFileSync(path.join(dist, "index.html"), "utf8"), ["music", "video"]); // Store apps (store.js)
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const media = fs.readFileSync(path.join(__dirname, "media-mock.js"), "utf8");
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
    beforeParse(w) {
      w.__theme = "dark"; w.innerWidth = 1600;
      w.__users = { show: false, current: "u1", users: [{ id: "u1", name: "Kofi", current: true, signed_in: true }] };
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.HTMLMediaElement.prototype.play = function () { this.__played = (this.__played || 0) + 1; return Promise.resolve(); };
      w.HTMLMediaElement.prototype.pause = function () {};
      w.HTMLMediaElement.prototype.load = function () {};
      w.eval(mock); w.eval(media);
      // Music Home on top of the media mock, with every call logged.
      w.__calls = [];
      const old = w.go.main.App, log = (k, a) => w.__calls.push([k, ...a]);
      const X = {
        MediaMusicHome: async next => { log("home", [next]); await new Promise(r => setTimeout(r, 15)); if (opts.homeFail && opts.homeFail(next)) throw new Error("YouTube Music answered 503"); return JSON.parse(JSON.stringify(PAGES[next] || { shelves: [], next: "" })); },
        MediaMusicList: async id => { log("list", [id]); return LISTS[id] ? JSON.parse(JSON.stringify(LISTS[id])) : { error: "That playlist is private.", items: [] }; },
        MediaStoreOpen: async (kind, it) => { log("open", [kind, it.id]); await new Promise(r => setTimeout(r, 15)); if (opts.openFail && opts.openFail(it.id)) return { error: "Video unavailable" }; return { detail: { title: it.title, author: it.author }, choices: [], stream: "/media/s/" + it.id, stream_ms: 200000 }; },
      };
      w.go.main.App = new Proxy({}, { get: (t, k) => X[k] || old[k] });
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  await tick(300); // let the app's own start-up (which shows Chat) settle first
  return w;
}
const calls = (w, k) => w.__calls.filter(c => c[0] === k);
const scroll = w => w.document.querySelector(".mzmain").dispatchEvent(new w.Event("scroll"));

(async () => {
  // ---------------------------------------------------------------- layout and Home
  let w = await load(), d = w.document, $ = s => d.querySelector(s), $$ = s => [...d.querySelectorAll(s)];
  w.show("music"); await tick(120);
  ok($(".mzmusic > .mzrail") && $(".mzmusic > .mzmain") && $(".mzmusic > .mzdock"), "Music has a rail, a page and a now-playing bar");
  ok(!$(".mzmusic .mzbody") && !$(".mzmusic aside"), "the old right-hand player column is gone");
  ok(JSON.stringify($$(".mzr-nav [data-t]").map(b => b.dataset.t)) === JSON.stringify(["home", "store", "library", "downloads"]), "rail: Home, Search, Your Library, Downloads");
  ok($(".mzr-nav [data-t=home]").classList.contains("on") && $$(".mzr-nav .on").length === 1, "Home is the page Music opens on, and only it is lit");
  const L = w.ArgusMediaLogic;
  ok($(".mzgreet h1").textContent === L.greeting(new Date().getHours()), "the greeting follows the hour (" + $(".mzgreet h1").textContent + ")");
  const rpl = $$(".mzr-pl").map(b => b.querySelector(".t").textContent);
  ok(JSON.stringify(rpl) === JSON.stringify(["Liked Songs", "Road trip", "Sunday"]), "rail lists Liked Songs, then your playlists (" + rpl.join(", ") + ")");
  ok(/Downloads/.test($(".mzr-nav [data-t=downloads]").textContent) && $(".mzr-nav [data-t=downloads] .mzbadge") && $(".mzr-nav [data-t=downloads] .mzbadge").textContent === "2", "rail Downloads shows the 2 running downloads");

  const qp = $$(".mzqp");
  ok(qp.length >= 4 && qp.length <= 8, "quick picks: between 4 and 8 tiles (" + qp.length + ")");
  ok(qp[0].dataset.id === "liked" && qp[1].dataset.id === "pl:p1" && qp[2].dataset.id === "pl:p2", "quick picks start with Liked Songs, then your playlists");
  ok(qp.some(q => q.dataset.id === "mix:0"), "quick picks include a daily mix");
  ok(new Set(qp.map(q => q.dataset.id)).size === qp.length, "no quick pick twice");

  ok(calls(w, "home").length === 1 && calls(w, "home")[0][1] === "", "Home asked for the first page once, with no cursor");
  let shelves = $$(".mzshelf");
  ok(shelves.length === 2 && shelves[0].querySelector(".t").textContent === "Quick picks" && shelves[1].querySelector(".s").textContent === "Based on what you play", "first page draws its 2 shelves with titles and subtitles");
  ok($$(".mzshelf")[0].querySelectorAll(".mzcard").length === 4 && $$(".mzcard").length === 6, "every item is a card (4 + 2)");
  ok($$(".mzcard .mzcov img").length === 6 && $$(".mzcard .mzfab").length === 6, "every card has a square cover and a play button");
  ok($$(".mzcard[data-kind=list]").map(c => c.querySelector(".s").textContent).join("|") === "Playlist · YouTube Music|Album · Burna Boy|Playlist · YouTube Music", "playlist and album cards say what they are");

  // ---------------------------------------------------------------- infinite scroll
  scroll(w); scroll(w); scroll(w); await tick(5);
  ok(/Loading more/.test($(".mzfeedfoot").textContent), "while the next page loads, the foot says so");
  await tick(80);
  ok(calls(w, "home").length === 2 && calls(w, "home")[1][1] === "p2", "three scrolls while loading made one call, with the cursor p2");
  shelves = $$(".mzshelf");
  ok(shelves.length === 3 && shelves[2].dataset.id === "s-chill", "page 2 added only its new shelf (the repeat and the empty one are dropped)");
  ok(shelves[2].querySelector(".t").textContent === "Chill <b>vibes</b>" && !shelves[2].querySelector("b"), "shelf titles are text, not HTML");
  ok(!w.__xss && !d.querySelector(".mzshelf img[src=x]"), "a card title can't inject markup");
  scroll(w); await tick(80);
  ok(calls(w, "home").length === 3 && calls(w, "home")[2][1] === "p3" && $$(".mzshelf").length === 4, "next scroll loads p3");
  ok(/That's all for now/.test($(".mzfeedfoot").textContent), "a page with no next cursor ends the feed");
  scroll(w); scroll(w); await tick(60);
  ok(calls(w, "home").length === 3, "after the end, scrolling asks for nothing");

  // ---------------------------------------------------------------- leave and come back
  $(".mzr-nav [data-t=store]").click(); await tick(60);
  ok($("h1").textContent === "Search" && $(".mzr-nav [data-t=store]").classList.contains("on") && $(".mzsearch"), "Search opens the Store in the page");
  $(".mzr-nav [data-t=home]").click(); await tick(60);
  ok($$(".mzshelf").length === 4 && calls(w, "home").length === 3, "back on Home the shelves are still there and nothing is fetched again");

  // ---------------------------------------------------------------- play a song card
  const card = $$(".mzshelf")[0].querySelectorAll(".mzcard")[1]; // Last Last
  card.click(); await tick(5);
  ok(/Loading/.test($(".mzdk-l .s").textContent) && $(".mzdk-l .t").textContent === "Last Last", "the bar shows the song at once and says it's loading");
  await tick(60);
  const M = w.ArgusMusic, st = M.state();
  ok(st.count === 3 && st.index === 1 && st.key === "stream:youtube:v2", "the queue is the shelf's 3 songs (not the playlist card), starting on the one clicked");
  ok(calls(w, "open").some(c => c[1] === "audio" && c[2] === "v2"), "its stream was asked for through MediaStoreOpen");
  ok(calls(w, "open").some(c => c[2] === "v3") && !calls(w, "open").some(c => c[2] === "v1"), "the next song's stream is fetched ahead; the one before is not");
  const a = [...d.querySelectorAll("audio")][0] || null;
  ok(M.cur().stream === "/media/s/v2" && M.cur().d === 200000, "the track got its stream and its length");
  ok($(".mzdk-l .t").textContent === "Last Last" && $(".mzdk-l .s").textContent === "Burna Boy" && $(".mzprog .b").textContent === "3:20", "the bar shows title, artist and length");
  ok(!$(".mzmini.in"), "the corner mini player stays hidden while Music is open");

  // ---------------------------------------------------------------- the corner mini player: clear of the rail, seek, close
  w.show("work"); await tick(60);
  const mm = $("#mzMini");
  ok(mm && mm.classList.contains("in"), "on another view the mini player shows");
  ok(/var\(--os-left/.test(w.getComputedStyle(mm).left) || /--os-left/.test([...d.styleSheets].map(x => [...x.cssRules].map(r => r.cssText).join("")).join("")), "the mini player sits right of the desktop rail (--os-left), clear of the power button");
  const bar = mm.querySelector(".bar");
  ok(bar && bar.getAttribute("role") === "slider" && bar.tabIndex === 0, "its progress bar is a focusable seek slider");
  w.eval("(() => { const d = Object.getOwnPropertyDescriptor(HTMLMediaElement.prototype, 'currentTime'); Object.defineProperty(HTMLMediaElement.prototype, 'currentTime', { configurable: true, get() { return this.__ct || 0; }, set(v) { this.__ct = v; window.__seek = v; } }); })()");
  bar.dispatchEvent(new w.KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true })); await tick(5);
  ok(w.__seek === 5, "Right arrow on the bar seeks 5 s ahead (" + w.__seek + ")");
  bar.getBoundingClientRect = () => ({ left: 100, width: 200, top: 0, height: 10, right: 300, bottom: 10 });
  bar.dispatchEvent(new w.MouseEvent("pointerdown", { clientX: 200, bubbles: true }));
  bar.dispatchEvent(new w.MouseEvent("pointerup", { clientX: 200, bubbles: true })); await tick(5);
  ok(Math.abs(w.__seek - M.cur().d / 2000) < 0.01, "clicking the middle of the bar seeks to half the song (" + w.__seek + ")");
  ok(mm.querySelector(".x[aria-label='Close player']"), "the mini player has a close button");
  mm.querySelector(".x").click(); await tick(20);
  ok(!mm.classList.contains("in") && !M.playing(), "closing it hides it completely and stops the music");
  w.show("files"); await tick(40);
  ok(!$("#mzMini").classList.contains("in"), "it stays closed on other views");
  w.show("music"); await tick(120);
  M.next(); await tick(60);
  ok(M.state().key === "stream:youtube:v3" && calls(w, "open").filter(c => c[2] === "v3").length === 1, "Next plays the prefetched song without asking for it twice");

  // ---------------------------------------------------------------- the drawer and the like button
  $(".mzdk-r [data-p=queue]").click(); await tick(20);
  ok($(".mzdrawer") && !$(".mzdrawer").hidden && $(".mzdrawer .label").textContent === "Queue" && $$(".mzdrawer .mznp-panel .mzrow").length >= 1, "Queue opens a drawer over the page");
  $(".mzdrawer .close").click(); await tick(20);
  ok($(".mzdrawer").hidden, "the drawer closes");
  $(".mzdk-l .like").click(); await tick(20);
  ok(/Download it first/.test((d.querySelector(".mztoast") || {}).textContent || ""), "liking a streamed song asks you to download it first");

  // ---------------------------------------------------------------- a playlist card
  $$(".mzcard[data-kind=list]")[0].click(); await tick(80);
  ok(calls(w, "list").length === 1 && calls(w, "list")[0][1] === "VLPL1", "a playlist card opens it with MediaMusicList");
  ok($(".mzlp-head h1").textContent === "Afro Hits" && /3 songs/.test($(".mzlp-head .s").textContent) && $$(".mzlrow").length === 3, "the playlist page lists its 3 songs");
  ok(!$(".mzr-nav .on"), "no rail item is lit on a playlist page");
  $$(".mzlrow")[2].click(); await tick(60);
  ok(M.state().key === "stream:youtube:v9" && M.state().count === 3, "clicking a row plays from it, with the playlist as the queue");
  $(".mzlp-head .mzfab").click(); await tick(60);
  ok(M.state().key === "stream:youtube:v7" && M.state().index === 0, "the big play button starts at the top");
  $(".mzlp-top .back").click(); await tick(40);
  ok($$(".mzshelf").length === 4 && calls(w, "home").length === 3, "Back returns to Home as it was");
  $$(".mzcard[data-kind=list]")[0].querySelector(".mzfab").click(); await tick(60);
  ok(calls(w, "list").length === 1 && M.state().key === "stream:youtube:v7", "the card's play button plays the playlist without opening it again (cached)");
  $$(".mzcard[data-kind=list]")[2].click(); await tick(80);
  ok(/Couldn't open it/.test($(".mzlp-rows").textContent) && /private/.test($(".mzlp-rows").textContent) && $(".mzlp-rows button"), "a playlist that won't open says why and offers Try again");

  // ---------------------------------------------------------------- the rail
  $(".mzr-pl[data-liked]").click(); await tick(40);
  ok($(".mzr-nav [data-t=library]").classList.contains("on") && $(".mzr-pl[data-liked]").classList.contains("on") && /Liked · 2/.test($(".mzmain").textContent), "Liked Songs in the rail opens your liked songs");
  $(".mzr-pl[data-pl=p1]").click(); await tick(40);
  ok(/Road trip · 3/.test($(".mzmain").textContent) && $(".mzr-pl[data-pl=p1]").classList.contains("on"), "a playlist in the rail opens it");

  // ---------------------------------------------------------------- errors
  let fail = true;
  w = await load({ homeFail: () => fail, openFail: id => id === "v1" }); d = w.document;
  w.show("music"); await tick(120);
  ok(/Couldn't load Home/.test(d.querySelector(".mzfeedfoot").textContent) && /503/.test(d.querySelector(".mzfeedfoot").textContent), "a feed that fails says so with the reason");
  d.querySelector(".mzmain").dispatchEvent(new w.Event("scroll")); await tick(60);
  ok(calls(w, "home").length === 1, "after an error, scrolling doesn't hammer the feed");
  fail = false; d.querySelector(".mzfeedfoot .retry").click(); await tick(80);
  ok(calls(w, "home").length === 2 && calls(w, "home")[1][1] === "" && d.querySelectorAll(".mzshelf").length === 2, "Try again asks for the same page and draws it");
  d.querySelector(".mzcard").click(); await tick(80);
  ok(d.querySelector(".mzdk-c .mzerr") && /Video unavailable/.test(d.querySelector(".mzdk-c .mzerr").textContent) && d.querySelector(".mzdk-c .skip"), "a song that won't stream shows why, with Skip");
  d.querySelector(".mzdk-c .skip").click(); await tick(80);
  ok(w.ArgusMusic.state().key === "stream:youtube:v2" && !d.querySelector(".mzdk-c .mzerr"), "Skip moves on to the next song");

  // An empty library: no quick picks, Home still works.
  w = await load(); d = w.document;
  w.eval("Object.assign(window.__media.lib, { liked: [], playlists: [], recent: [], songs: [] })");
  w.eval("(() => { const o = window.go.main.App; window.go.main.App = new Proxy({}, { get: (t, k) => k === 'MediaMixes' ? async () => [] : o[k] }); })()");
  w.show("music"); await tick(120);
  ok(d.querySelectorAll(".mzqp").length === 0 && d.querySelector(".mzquick").classList.contains("none"), "an empty library shows no quick picks");
  ok(d.querySelectorAll(".mzshelf").length === 2, "and Home's shelves still load");
  ok(d.querySelector(".mzdock.idle") && /Nothing playing/.test(d.querySelector(".mzdock").textContent), "the bar says nothing is playing");

  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
