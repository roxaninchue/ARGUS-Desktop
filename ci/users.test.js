// jsdom test for the user picker (users.js): every launch after the first sign-in opens on the
// user's badge, their name under it and arrows to switch users, or pluses when they are the only
// user; Enter goes in, a wrong PIN says so, + adds a user. Run: node ci/users.test.js (jsdom on NODE_PATH)
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0, n = 0;
const ok = (cond, msg) => { n++; if (!cond) { fails++; console.log("FAIL " + msg); } else console.log("ok   " + msg); };

async function page(users) {
  const html = fs.readFileSync(path.join(dist, "index.html"), "utf8");
  const mock = fs.readFileSync(path.join(__dirname, "mock.js"), "utf8");
  const vc = new VirtualConsole(); const errs = [];
  vc.on("jsdomError", e => errs.push(String(e && (e.detail || e.message || e))));
  const src = html
    .replace(/<script src="([^"]+)"><\/script>/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<script>" + fs.readFileSync(path.join(dist, f), "utf8").replace(/<\/script/gi, "<\\/script") + "</script>" : "")
    .replace(/<link rel="stylesheet" href="([^"]+)">/g, (_, f) => fs.existsSync(path.join(dist, f)) ? "<style>" + fs.readFileSync(path.join(dist, f), "utf8") + "</style>" : "");
  const dom = new JSDOM(src, {
    url: "http://argus.test/index.html", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: vc,
    beforeParse(w) {
      w.matchMedia = w.matchMedia || (() => ({ matches: false, addEventListener() {}, removeEventListener() {}, addListener() {}, removeListener() {} }));
      w.HTMLCanvasElement.prototype.getContext = () => null;
      w.Element.prototype.scrollIntoView = function () {};
      w.eval(mock);
      w.__acct.signed_in = true;
      w.__acct.user = { id: "u1", name: "Kofi Mensah", email: "kofi@example.com", avatar_url: "", providers: ["google"], created_at: 1760000000 };
      w.__users = users;
    },
  });
  const w = dom.window;
  if (w.document.readyState !== "complete") await new Promise(r => w.addEventListener("load", r));
  return { w, d: w.document, errs };
}
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));
const wait = async (f, tries = 100) => { for (let i = 0; i < tries && !f(); i++) await tick(40); return f(); };
const key = (w, k) => w.document.dispatchEvent(new w.KeyboardEvent("keydown", { key: k, bubbles: true }));

(async () => {
  // One user: the badge, the name, pluses either side.
  {
    const { w, d, errs } = await page({ show: true, current: "main", users: [{ id: "main", name: "Kofi", email: "kofi@example.com", avatar: "", has_pin: false, signed_in: true, current: true }] });
    await wait(() => d.querySelector(".userpick"));
    let p = d.querySelector(".userpick");
    ok(!!p, "picker opens after the first sign-in");
    ok(p && p.querySelector(".upav .upin").textContent === "K", "badge shows the letter");
    ok(p && p.querySelector(".upname").textContent === "Kofi", "name under the badge");
    ok(p && p.querySelectorAll(".upnav.add").length === 2 && !p.querySelector(".upnav.prev"), "one user: a plus either side, no arrows");
    ok(d.body.classList.contains("userpicking"), "the app behind is hidden");
    p.querySelector(".upnav.add").click(); await tick(60);
    const pk = d.querySelector(".userpick");
    ok(pk.querySelector(".upin.empty .upghost") && pk.querySelector(".upname").textContent === "New user", "plus moves over to an empty badge for the new user");
    ok(pk.querySelector(".upopt.inst") && pk.querySelector(".upopt.acct"), "with the two ways to add one under it");
    ok(!pk.querySelector(".upenter") && pk.querySelector(".upnav.back"), "no Continue on the empty badge, an arrow back");
    ok(/Another instance of Kofi/.test(pk.querySelector(".upopt.inst").textContent), "the instance option names the user");
    pk.querySelector(".upopt.inst").click(); await tick(60);
    ok((w.__userCalls || []).some(c => c[0] === "add" && c[1] === "instance" && c[2] === "main"), "another instance of this user");
    pk.querySelector(".upopt.acct").click(); await tick(60);
    ok((w.__userCalls || []).some(c => c[0] === "add" && c[1] === "account"), "or a new account with its own sign-in");
    key(w, "Escape"); await tick();
    ok(!pk.querySelector(".upopt") && pk.querySelector(".upname").textContent === "Kofi", "Esc goes back to the user");
    // Shut Down, bottom centre as under a Mac's login window: quits Argus completely.
    const off = pk.querySelector(".uppower .upoff");
    ok(off && /Shut Down/.test(off.textContent), "a Shut Down button at the bottom");
    let shut = 0; w.ArgusOSWin.shutdown = () => { shut++; };
    if (off) off.click();
    ok(shut === 1, "Shut Down quits the app");
    pk.querySelector(".upnav.add").click(); await tick(); pk.querySelector(".upnav.back").click(); await tick();
    ok(!pk.querySelector(".upopt"), "the back arrow goes back too");
    d.querySelector(".upav.go").click(); await tick(800);
    ok(!d.querySelector(".userpick") && !d.body.classList.contains("userpicking"), "clicking the badge goes in and the picker leaves");
    ok(!errs.length, "no script errors (" + errs.slice(0, 2).join(" | ") + ")");
  }
  // Several users: arrows switch, the PIN is asked, a wrong PIN says so.
  {
    const { w, d } = await page({ show: true, current: "main", users: [
      { id: "main", name: "Kofi", email: "kofi@example.com", has_pin: true, pin: "2468", signed_in: true, current: true },
      { id: "u2", name: "Lena", email: "lena@example.com", has_pin: false, signed_in: true, current: false, kind: "account" },
      { id: "u3", name: "New user", has_pin: false, signed_in: false, current: false, kind: "account" },
      { id: "u4", name: "Kofi", has_pin: false, signed_in: true, current: false, kind: "instance", num: 2, of: "main" }] });
    await wait(() => d.querySelector(".userpick"));
    const p = () => d.querySelector(".userpick");
    ok(p().querySelector(".upnav.prev") && p().querySelector(".upnav.next"), "several users: arrows either side");
    ok(p().querySelectorAll(".upshelf .upchip[data-i]").length === 4, "the shelf has every user, one click away");
    ok(!!p().querySelector(".upfield input"), "a user with a PIN is asked for it");
    const inp = p().querySelector(".upfield input"); inp.value = "1111"; p().querySelector(".upbtn").click();
    await wait(() => /PIN isn't right/.test(p().textContent), 30);
    ok(/PIN isn't right/.test(p().textContent), "wrong PIN says so and stays");
    p().querySelector(".upnav.next").click(); await tick();
    ok(p().querySelector(".upname").textContent === "Lena", "right arrow shows the next user");
    key(w, "ArrowRight"); await tick();
    ok(p().querySelector(".upname").textContent === "New user" && /Set up/.test(p().querySelector(".upenter").textContent), "a user not set up yet offers Set up");
    key(w, "ArrowRight"); await tick();
    ok(p().querySelector(".upname").textContent === "Kofi" && /Instance 2/.test(p().querySelector(".uptag").textContent), "an instance says which one");
    ok(p().querySelector(".upav.inst .uppip").textContent === "2", "an instance's badge carries its number");
    key(w, "ArrowRight"); await tick();
    ok(p().querySelector(".upname").textContent === "Kofi", "arrows wrap around");
    key(w, "ArrowLeft"); await tick(); key(w, "ArrowLeft"); await tick(); key(w, "ArrowLeft"); await tick();
    p().querySelector(".upenter").click(); await tick(60);
    ok((w.__userCalls || []).some(c => c[0] === "enter" && c[1] === "u2"), "entering another user asks for their Argus");
    ok(!!p().querySelector(".upshelf .upchip.addc"), "the shelf ends with a plus to add a user");
    p().querySelector('.upchip[data-i="2"]').click(); await tick();
    ok(p().querySelector(".upname").textContent === "New user" && p().querySelector('.upchip[data-i="2"]').classList.contains("on"), "clicking a user on the shelf goes straight to them");
    p().querySelector(".upshelf .upchip.addc").click(); await tick();
    ok(!!p().querySelector(".upopt.inst"), "the shelf's plus adds a user");
  }
  // 2026-12-15: two Lenas were hard to tell apart. The original says so, the instance carries its
  // number and tag, either can be labelled, and going in lifts the picker away instead of cutting.
  {
    const { w, d } = await page({ show: true, current: "main", users: [
      { id: "main", name: "Lena", email: "lena@example.org", signed_in: true, current: true, copies: 1 },
      { id: "i2", name: "Lena", email: "lena@example.org", signed_in: true, kind: "instance", num: 2, of: "main" }] });
    w.go.main.App.UsersLabel = async (id, label) => { (w.__userCalls = w.__userCalls || []).push(["label", id, label]); return ""; };
    await wait(() => d.querySelector(".userpick"));
    const p = () => d.querySelector(".userpick");
    ok(/Original/.test(p().querySelector(".uptag").textContent) && /1 instance/.test(p().querySelector(".upline").textContent), "the original says it is the original");
    ok(p().querySelectorAll(".upgrp.multi .upchip").length === 2, "an instance sits in its original's capsule on the shelf");
    ok(p().querySelector(".upchip.on .upmini") && !p().querySelector(".upchip.on .uppip"), "the original's chip has no number");
    ok(!!p().querySelector('.upchip[data-i="1"] .uppip'), "the instance's chip does");
    key(w, "ArrowRight"); await tick();
    ok(/Instance 2/.test(p().querySelector(".uptag").textContent), "the instance's tag");
    p().querySelector(".uptagbtn").click(); await tick(60);
    const inp = p().querySelector(".uptagedit input");
    ok(!!inp, "rename opens a field");
    key(w, "ArrowLeft"); await tick();
    ok(!!p().querySelector(".uptagedit input"), "arrows don't switch users while naming");
    inp.value = "Work"; p().querySelector(".uptagedit button").click(); await tick(60);
    ok((w.__userCalls || []).some(c => c[0] === "label" && c[1] === "i2" && c[2] === "Work"), "the label is saved");
    ok(p().querySelector(".uptag").textContent.trim().startsWith("Work") && p().querySelector('.upchip[data-i="1"]').title === "Lena · Work", "and shown on the tag and the shelf");
    p().querySelector(".uptagbtn").click(); await tick(60);
    key(w, "Escape"); await tick();
    ok(!p().querySelector(".uptagedit") && /Work/.test(p().querySelector(".uptag").textContent), "Esc leaves the label as it was");
    key(w, "ArrowLeft"); await tick();
    p().querySelector(".upenter").click(); await tick(30);
    const leaving = d.querySelector(".userpick.leaving");
    ok(!!leaving && d.body.classList.contains("userarrive") && !d.body.classList.contains("userpicking"), "going in lifts the picker away over the desktop");
    await tick(800);
    ok(!d.querySelector(".userpick"), "then it's gone");
  }
  // 2026-12-15: "consider how it would look if I made millions of instances of one account", and "the
  // resources must go to what's necessary". A million instances: the picker holds 24 of them, the shelf shows a
  // few and "+N", the sheet draws only the rows on screen and asks for one page at a time.
  {
    const N = 1000000;
    const us = [{ id: "main", name: "Lena", email: "lena@example.org", signed_in: true, current: true, copies: N }];
    for (let i = 2; i <= 25; i++) us.push({ id: "main-i" + i, name: "Lena", email: "lena@example.org", signed_in: true, kind: "instance", num: i, of: "main" });
    us.push({ id: "ana", name: "Ana", email: "ana@x.io", signed_in: true });
    const { w, d, errs } = await page({ show: true, current: "main", users: us });
    w.__instanceCount = { main: N };
    await wait(() => d.querySelector(".userpick"));
    const p = () => d.querySelector(".userpick");
    ok(/1,000,000 instances/.test(p().querySelector(".upline").textContent), "the count reads in full: 1,000,000 instances");
    const caps = p().querySelectorAll(".upgrp");
    ok(caps[0].querySelectorAll(".upchip[data-i]").length === 5 && /\+999K/.test(caps[0].querySelector(".upchip.more").textContent), "a capsule holds 5 badges and +999K, not a million");
    ok(p().querySelectorAll(".upchip").length < 12, "the whole shelf stays under a dozen chips");
    for (let i = 0; i < 24; i++) key(w, "ArrowRight"), await tick(5);
    await tick(80);
    ok(/Instance 25/.test(p().querySelector(".uptag").textContent), "arrows walk through the instances");
    const before = (w.__userCalls || []).filter(c => c[0] === "find").length;
    key(w, "ArrowRight"); await tick(120);
    const finds = (w.__userCalls || []).filter(c => c[0] === "find");
    ok(finds.length === before + 1 && /Instance 26/.test(p().querySelector(".uptag").textContent), "past the ones it has, it fetches the next page once and keeps going");
    ok(p().querySelector(".upchip.on .uppip") && p().querySelectorAll(".upgrp")[0].querySelectorAll(".upchip[data-i]").length === 5, "the capsule follows the selected instance and stays 5 wide");
    p().querySelector(".upchip.more").click(); await tick(120);
    const sh = () => d.querySelector(".upsheet");
    ok(!!sh() && /1,000,000 instances/.test(sh().textContent), "+N opens every instance");
    ok(sh().querySelectorAll(".upshrow").length > 0 && sh().querySelectorAll(".upshrow").length <= 30, "the sheet draws only the rows on screen (" + sh().querySelectorAll(".upshrow").length + ")");
    ok(sh().querySelector(".upshspace").style.height === N * 52 + "px", "with a spacer as tall as a million rows, so the scrollbar is honest");
    const pages = (w.__userCalls || []).filter(c => c[0] === "find").length;
    ok(pages - finds.length === 1, "and asks for one page to fill them");
    const inp = sh().querySelector(".upshsearch input");
    inp.value = "777777"; inp.dispatchEvent(new w.Event("input")); await tick(300);
    ok(/Taxes/.test(sh().querySelector(".upshrow b").textContent) && /777,777/.test(sh().querySelector(".upshrow").textContent), "typing a number jumps to it");
    sh().querySelector(".upshrow").click(); await tick(80);
    ok(!sh() && /Taxes/.test(p().querySelector(".uptag").textContent) && p().querySelector(".upav .uppip").textContent === "777K", "picking it brings it to the middle, its badge reads 777K");
    p().querySelector(".upchip.more").click(); await tick(80);
    key(w, "Escape"); await tick(40);
    ok(!sh() && !!p(), "Esc closes the sheet, not the picker");
    ok(!errs.length, "no errors: " + errs.join(" | "));
  }
  // Many separate users: the shelf shows a window of 7 capsules with counts either side.
  {
    const us = [];
    for (let i = 0; i < 40; i++) us.push({ id: "u" + i, name: "User " + i, email: i + "@x.io", signed_in: true, current: i === 20 });
    const { d } = await page({ show: true, current: "u20", users: us });
    await wait(() => d.querySelector(".userpick"));
    const p = d.querySelector(".userpick");
    ok(p.querySelectorAll(".upgrp").length === 7 && p.querySelectorAll(".upchip.edge").length === 2, "40 users: 7 capsules and a count at each end");
    ok(p.querySelector(".upchip.edge").textContent === "17", "17 before the window");
  }
  // First boot (not signed in, one user): no picker, the sign-in screen as before.
  {
    const { d } = await page({ show: false, current: "main", users: [{ id: "main", name: "", signed_in: false, current: true }] });
    await tick(400);
    ok(!d.querySelector(".userpick") && !d.body.classList.contains("userwait"), "first boot: no picker, nothing held hidden");
  }
  // 2026-12-11: a new account that isn't set up can be removed; a second copy of an account says so and asks first.
  {
    const { w, d } = await page({ show: true, current: "main", users: [
      { id: "main", name: "Lena", email: "lena@example.org", signed_in: true, current: true },
      { id: "u2", name: "Lena", email: "lena@example.org", signed_in: true, removable: true, dup: "Lena" },
      { id: "u3", name: "New user", signed_in: false, removable: true }] });
    await wait(() => d.querySelector(".userpick"));
    const p = () => d.querySelector(".userpick");
    ok(!p().querySelector(".rmu"), "the first user has no Remove");
    key(w, "ArrowRight"); await tick();
    ok(/Same account as Lena/.test(p().querySelector(".upline").textContent), "a copy says whose account it repeats");
    p().querySelector(".rmu").click(); await tick();
    ok(!(w.__userCalls || []).some(c => c[0] === "remove") && /chats and memory/.test(p().querySelector(".upout").textContent), "removing a copy asks first");
    p().querySelector(".rmu").click(); await tick(60);
    ok((w.__userCalls || []).some(c => c[0] === "remove" && c[1] === "u2"), "then removes it");
    key(w, "ArrowRight"); await tick(); key(w, "ArrowRight"); await tick();
    const rm = p().querySelector(".rmu");
    ok(p().querySelector(".upname").textContent === "New user" && rm && /^Remove/.test(rm.getAttribute("aria-label")), "a new account not set up has Remove");
    ok(rm && rm.querySelector("svg") && rm.textContent.trim() === "", "Remove is a bin icon, not the word (15 Dec 2026)");
  }
  // 15 Dec 2026: every account but the first has the bin; a set-up account asks first, and one with a PIN takes it.
  {
    const { w, d } = await page({ show: true, current: "main", users: [
      { id: "main", name: "Lena", email: "lena@example.org", signed_in: true, current: true },
      { id: "u4", name: "Sam", email: "sam@example.org", signed_in: true, removable: true, has_pin: true }] });
    await wait(() => d.querySelector(".userpick"));
    const p = () => d.querySelector(".userpick");
    let pinTries = [];
    w.go.main.App.UsersRemove = async (id, pin) => { pinTries.push(pin); return pin === "" ? "pin" : pin === "4821" ? "" : "That PIN isn't right."; };
    key(w, "ArrowRight"); await tick();
    ok(p().querySelector(".upname").textContent === "Sam" && p().querySelector(".rmu svg"), "a set-up account has the bin too");
    p().querySelector(".rmu").click(); await tick();
    ok(!pinTries.length && /from this computer/.test(p().querySelector(".upout").textContent), "first press asks, nothing removed");
    ok(/Remove for good/.test(p().querySelector(".rmu").textContent) && p().querySelector(".rmu").classList.contains("danger"), "the bin turns into Remove for good");
    p().querySelector(".rmu").click(); await tick(40);
    ok(pinTries[0] === "" && /PIN/.test(p().querySelector(".upout").textContent), "with a PIN it asks for the PIN");
    const f = p().querySelector(".upfield input");
    f.value = "4821";
    p().querySelector(".rmu").click(); await tick(60);
    ok(pinTries[1] === "4821", "the PIN goes with the remove");
  }
  // The sign-in screen of a new account goes back to the picker.
  {
    const { w, d } = await page({ show: false, current: "u3", users: [
      { id: "main", name: "Lena", email: "lena@example.org", signed_in: true },
      { id: "u3", name: "New user", signed_in: false, current: true, removable: true }] });
    w.__acct.signed_in = false; w.__acct.user = null;
    await w.loadAccount(); await tick(200);
    const back = d.querySelector(".signgate .sgback");
    ok(!!back, "sign-in has Back to users when there are other users");
    if (back) { back.click(); await wait(() => d.querySelector(".userpick")); }
    ok(!!d.querySelector(".userpick"), "Back to users opens the picker over sign-in");
  }
  console.log(`\n${n - fails}/${n} passed`);
  process.exit(fails ? 1 : 0);
})();
