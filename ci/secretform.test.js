// 0.40.0 secure forms (frontend/dist/secretform.js). Run: NODE_PATH=<jsdom>/node_modules node ci/secretform.test.js
//  - each kind of secret shows its own fields; secret fields are masked with a reveal toggle;
//  - empty saves, a bad card number and a bad expiry are caught on the card;
//  - Save posts the values to Go once (SecretFormSubmit) and clears every field; the card folds to a pill
//    ("Saved GitLab access token") that shows the preview and never the value;
//  - a saved chat shows the pill from the tool result; the step lines read in plain words.
const fs = require("fs");
const path = require("path");
const { JSDOM } = require("jsdom");
const dist = path.join(__dirname, "..", "frontend", "dist");
let fails = 0;
const ok = (c, m) => { if (!c) { fails++; console.log("FAIL " + m); } else console.log("ok   " + m); };

const dom = new JSDOM(`<!doctype html><body><div id="log"><div class="col"></div></div></body>`, { runScripts: "outside-only" });
const w = dom.window;
const posted = [];
const TOKEN = "glpat-TESTONLY-ci-0042";
w.go = { main: { App: {
  SecretFormSubmit: async (id, values) => { posted.push({ id, values: { ...values } }); return { ok: true, secret: { id: "gitlab_access_token_ab12", title: "GitLab access token", type: "api_key", service: "gitlab", preview: "•••• 0042" } }; },
  SecretFormCancel: id => posted.push({ id, cancel: true }),
  Secrets: async () => [], SecretAgents: async () => [{ id: "argus", name: "Argus" }],
} } };
w.BrandName = { NAME: "Argus" };
for (const f of ["lucide.js", "secretform.js"]) w.eval(fs.readFileSync(path.join(dist, f), "utf8"));
const SF = w.SecretForm;
ok(!!SF, "SecretForm loads");

const kinds = {
  api_key: ["key"], login: ["username", "password", "url"], card: ["name", "number", "expiry", "cvc", "zip"],
  oauth: ["client_id", "client_secret"], ssh_key: ["private_key", "passphrase"],
};
// The fields Go sends for each kind (internal/vault FieldsFor), as the card receives them.
const goFields = {
  api_key: [{ name: "key", label: "Key", secret: true }],
  login: [{ name: "username", label: "Username or email" }, { name: "password", label: "Password", secret: true }, { name: "url", label: "Site", optional: true, input: "url" }],
  card: [{ name: "name", label: "Cardholder name" }, { name: "number", label: "Card number", secret: true, input: "cc-number" }, { name: "expiry", label: "Expiry", input: "cc-exp" }, { name: "cvc", label: "CVC", secret: true, input: "cc-csc" }, { name: "zip", label: "Billing ZIP", input: "postal-code" }],
  oauth: [{ name: "client_id", label: "Client ID" }, { name: "client_secret", label: "Client secret", secret: true }],
  ssh_key: [{ name: "private_key", label: "Private key", secret: true, multiline: true }, { name: "passphrase", label: "Passphrase", secret: true, optional: true }],
};
for (const [k, names] of Object.entries(kinds)) {
  const c = SF.card({ id: "f_" + k, type: k, title: "T " + k, purpose: "One line.", fields: goFields[k] }, { focus: false });
  const got = [...c.querySelectorAll(".sf-f")].map(x => x.dataset.name);
  ok(got.join(",") === names.join(","), `${k}: fields ${got.join(",")}`);
  const secrets = [...c.querySelectorAll(".sf-f.secret")];
  ok(secrets.every(f => f.querySelector(".sf-eye")), `${k}: every secret field has a reveal toggle`);
  ok(secrets.every(f => { const i = f.querySelector("input,textarea"); return i.type === "password" || i.classList.contains("masked"); }), `${k}: secret fields start masked`);
  ok(/Secured by Argus/.test(c.querySelector(".sf-foot").textContent), `${k}: footer says Secured by Argus`);
}
// SSH key is a textarea; the eye unmasks it.
const ssh = SF.card({ id: "ssh", type: "ssh_key", title: "Deploy key", fields: goFields.ssh_key }, { focus: false });
const ta = ssh.querySelector("textarea");
ok(!!ta && ta.classList.contains("masked"), "ssh private key is a masked textarea");
ssh.querySelector(".sf-eye").click();
ok(!ta.classList.contains("masked"), "the eye reveals it");

// Validation on the card.
ok(SF.luhn("4242 4242 4242 4242") && !SF.luhn("4242 4242 4242 4241"), "luhn");
ok(SF.expiryOK("12/30", new Date(2026, 11, 4)) === "" && SF.expiryOK("11/26", new Date(2026, 11, 4)) === "This card has expired." && SF.expiryOK("13/30") === "Use MM/YY.", "expiry");
const cardForm = { id: "c1", type: "card", title: "Visa", fields: goFields.card };
let bad = SF.check(cardForm, { name: "A", number: "1234", expiry: "1/2", cvc: "1", zip: "" });
ok(bad.number && bad.expiry && bad.cvc && bad.zip, "card: bad number, expiry, cvc and an empty required field are caught");
ok(Object.keys(SF.check({ type: "api_key", fields: goFields.api_key }, { key: "   " })).length === 1, "an empty key can't be saved");

(async () => {
  // Formatting while typing.
  const cc = SF.card(cardForm, { focus: false });
  const num = cc.querySelector('[name="number"]');
  num.value = "4242424242424242"; num.dispatchEvent(new w.Event("input"));
  ok(num.value === "4242 4242 4242 4242", "card number groups by four: " + num.value);
  const exp = cc.querySelector('[name="expiry"]');
  exp.value = "1230"; exp.dispatchEvent(new w.Event("input"));
  ok(exp.value === "12/30", "expiry gets its slash");

  // Empty save: nothing posted.
  const col = w.document.querySelector("#log .col");
  const c = SF.show({ id: "sf_1", type: "api_key", title: "GitLab access token", purpose: "Your GitLab personal access token for work.", service: "gitlab", fields: goFields.api_key }, x => col.append(x));
  c.querySelector("form").dispatchEvent(new w.Event("submit", { cancelable: true }));
  await new Promise(r => setTimeout(r, 10));
  ok(posted.length === 0 && /required/.test(c.textContent), "an empty save stays on the card");
  ok(c.querySelector(".sf-purpose").textContent === "Your GitLab personal access token for work.", "one line says what it's for");

  // Save: posted once, fields cleared, folded to the pill.
  const inp = c.querySelector('[name="key"]');
  inp.value = TOKEN;
  c.querySelector("form").dispatchEvent(new w.Event("submit", { cancelable: true }));
  await new Promise(r => setTimeout(r, 20));
  ok(posted.length === 1 && posted[0].id === "sf_1" && posted[0].values.key === TOKEN, "the value is posted to Go once, straight from the form");
  ok(inp.value === "", "the field is cleared after saving");
  const pill = col.querySelector(".sf-pill");
  ok(pill && /Saved GitLab access token/.test(pill.textContent) && /0042/.test(pill.textContent), "the card folds to the Saved pill with its preview");
  ok(!col.innerHTML.includes(TOKEN), "the value is nowhere in the chat");

  // A saved chat: the pill from the tool result.
  const p = SF.fromResult("Saved GitLab access token (api_key) as secret gitlab_access_token_ab12. Preview: •••• 0042. Fields: key (ARGUS_SECRET_GITLAB_ACCESS_TOKEN_AB12_KEY, secret).");
  ok(p && /Saved GitLab access token/.test(p.textContent) && /•••• 0042/.test(p.textContent), "a saved chat shows the pill");
  ok(SF.fromResult("Not saved: the user closed the form without saving.").classList.contains("skipped"), "a closed form shows as not saved");

  // Cancel.
  const c2 = SF.show({ id: "sf_2", type: "login", title: "Shop login", fields: goFields.login }, x => col.append(x));
  c2.querySelector(".sf-cancel").click();
  ok(posted.some(x => x.id === "sf_2" && x.cancel), "Not now cancels the form in Go");

  // Unreleased: a login's next step asks only for what it lacks; a phone number is a phone field.
  const c3 = SF.card({ id: "sf_3", type: "login", title: "Hark login", add_to: "hark_login_ab12", fields: [{ name: "phone", label: "Phone number", input: "tel" }, { name: "password", label: "Password", secret: true }] }, { focus: false });
  ok(/Adds to saved login/.test(c3.querySelector(".sf-head").textContent), "an add-to form says it adds to the saved login");
  const tel = c3.querySelector('input[name="phone"]');
  ok(tel && tel.type === "tel" && tel.inputMode === "tel", "a phone number field is a tel input");

  // Step lines (steps.js) for the new tools.
  const S = require(path.join(dist, "steps.js"));
  ok(S.describe("request_secret", JSON.stringify({ title: "GitLab access token" })) === "Asking for your GitLab access token", "request_secret step line");
  ok(S.describe("browser_type", JSON.stringify({ ref: 3, text: "{{secret:x.password}}" })) === "Typing a saved secret in the browser", "typing a secret says so");
  ok(S.notRunWhy("Not run: the user declined a browser action earlier in this turn (x). No card was shown for this one.") === "Skipped after your no", "a held browser action reads Skipped after your no");

  console.log(fails ? `${fails} failed` : "all passed");
  process.exit(fails ? 1 : 0);
})();
