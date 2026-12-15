// Gemini-style account rows (frontend/dist/steps.js): app_tools / app_run / app_connect read as the service a
// person knows, with its real logo, and never as "app run" or "app tools". Run: node ci/appsteps.test.js
const S = require("../frontend/dist/steps.js");
let n = 0, fail = 0;
const eq = (label, got, want) => { n++; const g = JSON.stringify(got), w = JSON.stringify(want); if (g !== w) { fail++; console.error(`FAIL ${label}\n  got:  ${g}\n  want: ${w}`); } };
const J = o => JSON.stringify(o);

eq("gmail run info", S.appInfo("app_run", J({ name: "gmail_search", arguments: { q: "is:unread" } })), { id: "gmail", name: "Gmail" });
eq("gateway-prefixed github", S.appInfo("app_run", J({ name: "app_github_list_repos" })), { id: "github", name: "GitHub" });
eq("calendar", S.appInfo("app_run", J({ name: "gcal_events" })), { id: "calendar", name: "Google Calendar" });
eq("tools for google", S.appInfo("app_tools", J({ app: "google" })), { id: "google", name: "Google" });
eq("tools for nothing", S.appInfo("app_tools", "{}"), { id: "", name: "Your apps" });
eq("unknown gateway app", S.appInfo("app_run", J({ name: "wikipedia_search" })), { id: "", name: "Wikipedia" });
eq("not an app tool", S.appInfo("run_shell", J({ command: "ls" })), null);

eq("model summary wins", S.describe("app_run", J({ name: "gmail_search", summary: "checking your unread mail" })), "Checking your unread mail");
eq("unsafe summary ignored", S.describe("app_run", J({ name: "gmail_search", summary: "rm -rf ~/; echo" })), "Searching your email");
eq("known phrase", S.describe("app_run", J({ name: "gmail_search" })), "Searching your email");
eq("tool words", S.describe("app_run", J({ name: "gmail_list_labels" })), "Working in Gmail: list labels");
eq("tools line", S.describe("app_tools", J({ app: "google" })), "Checking what Google can do");
eq("connect line", S.describe("app_connect", J({ app: "github", reason: "x" })), "Asking you to connect GitHub");

// Nothing a user sees says the plumbing's name.
for (const [nm, a] of [["app_run", { name: "gmail_search" }], ["app_tools", {}], ["app_connect", { app: "google" }], ["app_run", {}]]) {
  const d = S.describe(nm, J(a)), r = S.row(nm, J(a), "");
  n++; if (/app (run|tools|connect)/i.test(d + " " + r.verb + " " + r.obj)) { fail++; console.error("PLUMBING SHOWN:", nm, d, r); }
}
const r = S.row("app_run", J({ name: "gmail_search", summary: "Checking your unread mail" }), "ok");
eq("finished row keeps the line and the app", [r.verb, r.obj, r.app], ["", "Checking your unread mail", { id: "gmail", name: "Gmail" }]);

eq("gmail logo", S.appLogo("gmail"), { file: "gmail", mono: false });
eq("github mark lifts in dark", S.appLogo("github"), { file: "github", mono: true });
eq("no logo", S.appLogo(""), null);
const fs = require("fs"), path = require("path");
for (const id of ["gmail", "calendar", "drive", "youtube", "slack", "spotify", "linear", "google", "github", "notion"]) {
  const f = path.join(__dirname, "../frontend/dist/icons", S.appLogo(id).file + ".svg");
  n++; if (!fs.existsSync(f) || !/<svg/.test(fs.readFileSync(f, "utf8"))) { fail++; console.error("MISSING LOGO:", id, f); }
}

eq("expired is needs-reconnect", S.needsSignIn("Error: the user's Google connection has expired. Argus showed them a Reconnect button."), true);
eq("not connected is needs-reconnect", S.needsSignIn("Google isn't connected, is turned off or has expired. app_connect shows the user a card to connect it."), true);
eq("a real error is not", S.needsSignIn("Error: 500 from Gmail"), false);

console.log(`${n - fail}/${n} passed`);
process.exit(fail ? 1 : 0);
