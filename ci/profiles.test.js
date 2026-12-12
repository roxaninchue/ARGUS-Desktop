// Browser profiles (browser_profiles.go): each tab of the built-in browser can live in a profile of its own. Run:
// node ci/profiles.test.js (jsdom on NODE_PATH).
//  - browser.js: a tab in the default profile looks as it always did; a tab in a named profile wears a chip with the
//    name and the profile's colour (the same colour for every tab of that profile); a throwaway profile's chip reads
//    "temp" and is dashed; the tab's tooltip says which profile it is in.
//  - steps.js: browser_open with a profile and browser_tabs profiles read as plain steps; forget_profile never
//    reads "Deleted" when nothing was deleted.
const fs = require("fs"), path = require("path");
const { JSDOM, VirtualConsole } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };
const tick = (ms = 30) => new Promise(r => setTimeout(r, ms));

const TABS = [
  { id: "1", url: "https://mail.example/", title: "Inbox" },
  { id: "2", url: "https://mail.example/", title: "Inbox", profile: "work-2" },
  { id: "3", url: "https://mail.example/b", title: "Other", profile: "work-2" },
  { id: "4", url: "https://mail.example/", title: "Fresh", profile: "tmp-0123abcd" },
  { id: "5", url: "https://shop.example/", title: "Shop", profile: "acct-b" },
];

(async () => {
  const dom = new JSDOM(`<!doctype html><body><div id="v"></div></body>`, {
    url: "http://argus.test/", runScripts: "dangerously", pretendToBeVisual: true, virtualConsole: new VirtualConsole(),
  });
  const w = dom.window;
  w.esc = s => String(s ?? "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  w.ResizeObserver = class { observe() {} disconnect() {} unobserve() {} };
  const view = { ok: true, native: false, name: "Chromium", url: TABS[0].url, title: "Inbox", current: "2", tabs: TABS };
  w.go = { main: { App: new Proxy({}, { get: (_, k) => async () => (/^Browser(Open|Tabs|NewTab|SwitchTab)$/.test(k) ? view : k === "BrowserAgentTabs" ? [] : {}) }) } };
  w.eval(fs.readFileSync(path.join(dist, "browser.js"), "utf8") + "\nwindow.ArgusBrowser = ArgusBrowser;");
  const B = w.ArgusBrowser;

  // The chip on its own.
  ok(B.profChip({ id: "1" }) === "" && B.profChip({ id: "1", profile: "" }) === "", "no chip for the default profile");
  const named = B.profChip({ profile: "work-2" });
  ok(/class="ab-prof"/.test(named) && />work-2</.test(named) && /--pc:#[0-9a-f]{6}/.test(named), "a named profile's chip: " + named);
  ok(B.profColor("work-2") === B.profColor("work-2") && B.profColor("work-2") !== B.profColor("acct-b"), "one colour per profile, two profiles differ");
  const tmp = B.profChip({ profile: "tmp-0123abcd" });
  ok(/ab-prof tmp/.test(tmp) && />temp</.test(tmp) && /throwaway/.test(tmp), "a throwaway profile's chip: " + tmp);
  ok(B.profLabel("a-very-long-profile-name-x").length <= 14, "a long name is cut on the chip");
  const evil = B.profChip({ profile: `"><img src=x onerror=alert(1)>` });
  ok(!/<img/.test(evil) && /&lt;img/.test(evil), "a name is escaped: " + evil);

  // The tab strip, as the view draws it.
  const el = w.document.getElementById("v");
  B.mount(el);
  for (let i = 0; i < 60 && !el.querySelector(".ab-tab"); i++) await tick();
  const tabs = [...el.querySelectorAll(".ab-tab")];
  ok(tabs.length === TABS.length, "every tab drawn: " + tabs.length);
  const byId = id => el.querySelector(`.ab-tab[data-id="${id}"]`);
  const t1 = byId("1"), t2 = byId("2"), t3 = byId("3"), t4 = byId("4"), t5 = byId("5");
  ok(t1 && !t1.classList.contains("has-prof") && !t1.querySelector(".ab-prof") && !t1.hasAttribute("data-profile") && !/Profile/.test(t1.title), "a default tab looks as before");
  ok(t2 && t2.classList.contains("has-prof") && t2.dataset.profile === "work-2" && t2.querySelector(".ab-prof").textContent === "work-2", "a work-2 tab wears its chip");
  ok(/Profile: work-2/.test(t2.title), "its tooltip names the profile: " + JSON.stringify(t2.title));
  ok(t2.style.getPropertyValue("--pc") === t3.style.getPropertyValue("--pc") && t2.style.getPropertyValue("--pc") !== t5.style.getPropertyValue("--pc"), "tabs of one profile share a colour");
  ok(t4.querySelector(".ab-prof.tmp") && t4.querySelector(".ab-prof").textContent === "temp", "a throwaway tab reads temp");
  ok(t2.classList.contains("on"), "the tab in front is still marked");
  ok(t2.querySelector(".ab-tx") && t2.querySelector(".ab-tt").textContent === "Inbox", "title and close button kept");

  // CSS for the chip exists.
  const css = fs.readFileSync(path.join(dist, "browser.css"), "utf8");
  ok(/\.ab-prof\s*\{/.test(css) && /\.ab-tab\.has-prof::after/.test(css) && /\.ab-prof\.tmp/.test(css), "browser.css styles the chip");

  // Step lines.
  const S = require(path.join(dist, "steps.js"));
  const live = S.describe("browser_open", JSON.stringify({ url: "https://mail.example/", profile: "work-2" }));
  ok(/^Opening mail\.example in the browser/.test(live), "browser_open with a profile: " + live);
  const p = S.describe("browser_tabs", JSON.stringify({ action: "profiles" }));
  ok(p === "Checking the browser's profiles", "browser_tabs profiles: " + p);
  const r = S.row("browser_tabs", JSON.stringify({ action: "profiles" }), "Browser profiles (…):\n- default");
  ok(/^Checked the browser's profiles/.test((r.verb + " " + r.obj).trim()), "browser_tabs profiles row: " + (r.verb + " " + r.obj));
  ok(S.describe("browser_tabs", JSON.stringify({})) === "Checking the browser's tabs", "browser_tabs list unchanged");
  const fa = JSON.stringify({ action: "forget_profile", profile: "work-2" });
  const fd = S.describe("browser_tabs", fa);
  ok(fd === "Deleting browser profile work-2", "browser_tabs forget_profile: " + fd);
  const fr = r2 => { const x = S.row("browser_tabs", fa, r2); return (x.verb + " " + x.obj).trim(); };
  ok(fr("Deleted profile work-2: its sign-ins … are gone.") === "Deleted browser profile work-2", "a deleted profile's row: " + fr("Deleted profile work-2: …"));
  ok(fr("Not deleted: the user said no. Profile work-2 and its sign-ins are kept.") === "Kept browser profile work-2", "a no never reads Deleted: " + fr("Not deleted: the user said no."));
  ok(fr("Not deleted: profile work-2 still has tab(s) 3 open.") === "Didn't delete browser profile work-2", "a refusal never reads Deleted: " + fr("Not deleted: profile work-2 still has tab(s) 3 open."));

  if (fails) { console.log(fails + " failure(s)"); process.exit(1); }
  console.log("all profile checks passed");
  process.exit(0);
})().catch(e => { console.log("FAIL " + (e && e.stack || e)); process.exit(1); });
