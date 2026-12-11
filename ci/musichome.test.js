// jsdom test for the Spotify-style Music screen (Dec 2026, music.js paint/home/dock): the rail, the greeting and
// quick picks, card shelves from MediaMusicHome that keep coming as you scroll (a shelf seen before isn't drawn twice),
// a song card plays through MediaStoreOpen into the bottom bar, a playlist card opens its tracks and Back returns
// without loading Home again.
// Run: NODE_PATH=<dir with jsdom> node ci/musichome.test.js
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
const L = require(path.join(dist, "media-logic.js"));

let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

// ---- the pure rules ----
ok(L.greeting(3) === "Good night" && L.greeting(5) === "Good morning" && L.greeting(11) === "Good morning" && L.greeting(12) === "Good afternoon" && L.greeting(17) === "Good afternoon" && L.greeting(18) === "Good evening" && L.greeting(23) === "Good evening", "logic: greeting by hour");
{
  const T = k => ({ k, t: k });
  const songs = ["a", "b", "c", "d", "e", "f", "g", "h"].map(T), by = new Map(songs.map(s => [s.k, s]));
  const q = L.quickPicks({ songs, recent: ["c", "a", "zz", "c"], liked: ["a", "h"] }, by, 6).map(t => t.k);
  ok(JSON.stringify(q) === JSON.stringify(["c", "a", "h", "b", "d", "e"]), "logic: quick picks are recent, then liked, then the library, once each (" + q + ")");
  ok(L.quickPicks({}, null).length === 0, "logic: no library, no quick picks");
}
ok(L.nearEnd(0, 800, 1300) && !L.nearEnd(0, 800, 1500) && L.nearEnd(900, 800, 2000), "logic: near the end within 600 px");
{
  const have = [{ id: "s1", title: "Quick picks", items: [1] }];
  const got = L.newShelves(have, [{ id: "s1", title: "Other", items: [1] }, { id: "s2", title: "quick picks", items: [1] }, { id: "s3", title: "Empty", items: [] }, { id: "s4", title: "New", items: [1] }, { id: "s4", title: "New again", items: [1] }]);
  ok(got.length === 1 && got[0].id === "s4", "logic: a shelf seen before (by id or title) or empty is skipped (" + got.map(s => s.id) + ")");
}

(async () => {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const media = fs.readFileSync(path.join(__dirname, "media-mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const page = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const sq = (id, title, kind = "song", src = "youtube") => ({ source: src, id, title, author: "Artist " + id, thumb: "data:image/gif;base64,R0lGODlhAQABAAAAACw=", square: true, extra: { kind } });
  const pages = {
    "": { shelves: [{ id: "h1", title: "Quick picks for you", items: [sq("v1", "Calm Down"), sq("v2", "Last Last")] }, { id: "h2", title: "Mixed for you", items: [sq("VLmix", "Afro Mix", "playlist", "ytmusic"), sq("MPREalb", "Rave & Roses", "album", "ytmusic")] }], next: "p2", from: "ytmusic" },
    p2: { shelves: [{ id: "h2", title: "Mixed for you", items: [sq("x", "dup")] }, { id: "g1", title: "Chill", items: [sq("v3", "Free Mind")] }], next: "p3", from: "ytmusic" },
    p3: { shelves: [{ id: "q1", title: "Amapiano hits", items: [sq("v4", "Umshove")] }], next: "", from: "search" },
  };
  const calls = { home: [], list: [], open: [] };
  const dom = new JSDOM(page, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.__theme = "dark";
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.HTMLMediaElement.prototype.play = function () { this.__playing = true; return Promise.resolve(); };
      w.HTMLMediaElement.prototype.pause = function () { this.__playing = false; };
      Object.defineProperty(w.HTMLMediaElement.prototype, "paused", { get() { return !this.__playing; }, configurable: true });
      w.HTMLMediaElement.prototype.load = function () {};
      w.eval(mock);
      w.eval(media);
      const base = w.go.main.App;
      const extra = {
        MediaMusicHome: async next => { calls.home.push(next); if (w.__homeFail) return { shelves: [], next: "", error: "YouTube Music didn't answer." }; return JSON.parse(JSON.stringify(pages[next] || { shelves: [], next: "" })); },
        MediaMusicList: async id => { calls.list.push(id); return { title: "Afro Mix", author: "YouTube Music", thumb: "", items: [sq("t1", "Track One"), sq("t2", "Track Two")] }; },
        MediaStoreOpen: async (kind, it) => { calls.open.push(it.id); return { detail: { title: it.title, author: it.author }, choices: [], stream: "/media/s/" + it.id, stream_ms: 200000 }; },
      };
      w.go.main.App = new Proxy({}, { get: (t, k) => extra[k] || base[k] });
    },
  });
  const w = dom.window, d = w.document;
  if (d.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
  for (let i = 0; i < 100 && !d.querySelector("#input"); i++) await tick(30);
  w.eval('show("music")'); await tick(250);
  const root = d.querySelector(".mzmusic");
  ok(!!root && root.classList.contains("mzspot"), "music: the Spotify-style screen opens");
  const rail = root && root.querySelector(".mzrail");
  ok(rail && [...rail.querySelectorAll("[data-t]")].map(b => b.dataset.t).join() === "home,store,library,downloads", "rail: Home, Search, Library, Downloads");
  ok(rail && rail.querySelector('[data-t="home"]').classList.contains("on"), "rail: Home is the first screen");
  ok(rail && rail.querySelectorAll("[data-p]").length === 2 && /Road trip/.test(rail.textContent), "rail: your playlists are listed");
  const greet = root.querySelector(".mzgreet");
  ok(greet && greet.textContent === L.greeting(new Date().getHours()), "home: the greeting fits the hour");
  ok(root.querySelectorAll(".mzqp").length === 6, "home: six quick picks from the library");
  ok(calls.home.length >= 1 && calls.home[0] === "", "home: the first page is asked with no cursor");
  const titles = () => [...root.querySelectorAll(".mzshelf h2")].map(h => h.textContent);
  ok(titles().slice(0, 2).join("|") === "Quick picks for you|Mixed for you", "home: shelves from the first page (" + titles() + ")");
  ok(root.querySelectorAll(".mzshelf .mzcard").length >= 4 && root.querySelector('.mzcard[data-kind="album"]'), "home: square cards, an album among them");
  // Scrolling to the end loads the next pages (jsdom has no layout, so every scroll is at the end).
  while (calls.home.length < 3) { root.dispatchEvent(new w.Event("scroll")); await tick(60); }
  root.dispatchEvent(new w.Event("scroll")); await tick(60);
  ok(JSON.stringify(calls.home) === JSON.stringify(["", "p2", "p3"]), "scroll: the cursor is followed and the feed stops at its end (" + calls.home + ")");
  ok(titles().join("|") === "Quick picks for you|Mixed for you|Chill|Amapiano hits", "scroll: new shelves appended once each (" + titles() + ")");
  // A song card plays through the Store and shows in the bottom bar.
  [...root.querySelectorAll(".mzcard")].find(c => /Calm Down/.test(c.textContent)).click(); await tick(120);
  ok(calls.open.includes("v1"), "card: a song opens through MediaStoreOpen");
  const dock = root.querySelector(".mzdock");
  ok(dock && /Calm Down/.test(dock.textContent) && dock.querySelector(".pp") && dock.querySelector(".vol input"), "dock: the bottom bar shows the song with its controls");
  ok(w.ArgusMusic.cur() && w.ArgusMusic.cur().stream === "/media/s/v1", "dock: the stream is what plays");
  // A playlist card opens its tracks; Back returns to Home without loading it again.
  const before = calls.home.length;
  [...root.querySelectorAll(".mzcard")].find(c => /Afro Mix/.test(c.textContent)).click(); await tick(120);
  ok(calls.list[0] === "VLmix" && root.querySelectorAll(".mzrow-s").length === 2 && /Track Two/.test(root.textContent), "playlist: its tracks are listed");
  root.querySelectorAll(".mzrow-s")[1].click(); await tick(120);
  ok(calls.open.includes("t2") && /Track Two/.test(root.querySelector(".mzdock").textContent), "playlist: a track plays");
  root.querySelector(".mzback").click(); await tick(80);
  ok(!!root.querySelector(".mzgreet") && titles().length === 4 && calls.home.length === before, "playlist: Back shows Home as it was, with no new load");
  // Library is still one click away.
  rail.querySelector('[data-t="library"]').click(); await tick(80);
  const r2 = d.querySelector(".mzmusic");
  ok(r2.querySelector('.mzrail [data-t="library"]').classList.contains("on") && r2.querySelector(".mzchips"), "rail: Your library shows the library");
  ok(errs.length === 0, "no page errors" + (errs.length ? ": " + errs.slice(0, 3).join(" | ") : ""));
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})().catch(e => { console.log("FAIL crashed: " + (e && e.stack || e)); process.exit(1); });
