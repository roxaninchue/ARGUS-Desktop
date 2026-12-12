package main

// Unreleased, adaptive sign-in forms (the owner, 11 Dec 2026: signing in to a site that asks for an email, then a phone
// number, then a password on its own page, while Argus always showed the same username + password + site form).
//
//   - A login is any set of fields (internal/vault LoginFields: username, email, phone, password, pin, otp_secret,
//     recovery_code, url). request_secret takes them in fields, as names (["email","phone","password"]).
//   - from_page: true builds the form from what the browser's current page asks for (signinPageFields reads its
//     visible inputs: type, autocomplete, name, label). Each page of a sign-in is one step.
//   - add_to: <login id> adds to a saved login only the fields it lacks (vault.Forms.NewAddForm, Vault.AddFields), so
//     the next page of a sign-in asks the user for the phone number alone and the login keeps the rest.
//   - One-time codes are never saved: a page that asks only for a code answers so, and the code is asked with
//     ask_user (a background task) or in the chat.

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// signinFieldsJS lists what the page's visible form fields ask for, one name each: email, username, phone, password,
// pin, otp (a one-time code) or url. Nothing on the page changes.
const signinFieldsJS = `(() => {
 const seen = new Set(), out = [];
 const vis = el => { const r = el.getBoundingClientRect(), cs = getComputedStyle(el); return r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none"; };
 const label = el => { let t = el.getAttribute("aria-label") || el.placeholder || el.name || el.id || "";
   if (el.labels && el.labels[0]) t += " " + el.labels[0].innerText; return t.toLowerCase(); };
 for (const el of document.querySelectorAll("input, select")) {
   const type = (el.getAttribute("type") || "text").toLowerCase();
   if (["hidden", "submit", "button", "image", "checkbox", "radio", "reset", "file", "search"].includes(type) || el.disabled || !vis(el)) continue;
   const ac = (el.getAttribute("autocomplete") || "").toLowerCase(), t = label(el), im = (el.getAttribute("inputmode") || "").toLowerCase();
   let k = "";
   if (ac.includes("one-time-code") || /\b(otp|2fa|mfa|one[- ]?time|verification|verify|security code|auth(entication)? code|code)\b/.test(t)) k = "otp";
   else if (type === "password" && /\bpin\b/.test(t)) k = "pin";
   else if (type === "password" || ac.includes("password")) k = "password";
   else if (type === "email" || ac === "email" || /e-?mail/.test(t)) k = "email";
   else if (type === "tel" || ac.startsWith("tel") || /phone|mobile|\btel\b/.test(t)) k = "phone";
   else if (ac === "username" || /user ?name|login|account|\buser\b|\bid\b/.test(t)) k = "username";
   else if (/\bpin\b/.test(t) && (im === "numeric" || type === "number")) k = "pin";
   if (k && !seen.has(k)) { seen.add(k); out.push(k); }
 }
 // The other ways in: a "Continue with Google" button, a GitHub icon link (Dec 2026, the owner: "it should've asked
 // how to sign in (google, github, etc..) then the form").
 const ways = [], WAYS = { google: /google/, github: /github/, microsoft: /microsoft|outlook|azure/, apple: /apple/ };
 for (const el of document.querySelectorAll("a, button, [role=button]")) {
   if (!vis(el)) continue;
   const t = (el.innerText + " " + (el.getAttribute("aria-label") || "") + " " + (el.title || "") + " " + ((el.querySelector("img[alt]") || {}).alt || "")).toLowerCase();
   const href = (el.getAttribute("href") || "").toLowerCase();
   if (!/(sign|log) ?(in|up)|continue|with|oauth|auth/.test(t + " " + href)) continue;
   for (const [k, re] of Object.entries(WAYS)) if ((re.test(t) || re.test(href)) && !ways.includes(k)) ways.push(k);
 }
 return { fields: out, page: location.href, ways };
})()`

// signinPage is what signinPageFields read.
type signinPage struct {
	Fields []string `json:"fields"`
	Page   string   `json:"page"`
	Ways   []string `json:"ways"` // sign-in providers the page offers (google, github, microsoft, apple)
}

// signinProviders are the ways in a login form can offer besides the site's own email and password, with the site
// whose login each one uses.
var signinProviders = map[string]struct{ Name, Host string }{
	"google":    {"Google", "google.com"},
	"github":    {"GitHub", "github.com"},
	"microsoft": {"Microsoft", "microsoft.com"},
	"apple":     {"Apple", "apple.com"},
}

// signinVia is the list a form asks from: the providers known, in a fixed order, then email. One way alone asks nothing.
func signinVia(ways []string) []string {
	var out []string
	for _, k := range []string{"google", "github", "microsoft", "apple"} {
		for _, w := range ways {
			if strings.EqualFold(strings.TrimSpace(w), k) {
				out = append(out, k)
				break
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return append(out, "email")
}

// signinPageHook replaces the browser's page in tests.
var signinPageHook func() signinPage

// signinPageFields reads what the browser's current page asks for.
func signinPageFields(ctx context.Context) (signinPage, error) {
	if signinPageHook != nil {
		return signinPageHook(), nil
	}
	var p signinPage
	nb, err := nativeFor(ctx)
	if err != nil {
		return p, err
	}
	if nb != nil {
		if err := nb.Ensure(hostBrowser.emitState); err != nil {
			return p, err
		}
		return p, nativeEvalJSON(ctx, nb, signinFieldsJS, &p)
	}
	s, err := webSessionFor(ctx)
	if err != nil {
		return p, err
	}
	return p, s.conn.eval(ctx, signinFieldsJS, &p)
}

// secretFieldsArg reads request_secret's fields in either shape: names (["email","phone"]) or objects
// ([{"name":"email"}, …]).
func secretFieldsArg(raw json.RawMessage) []vault.Field {
	if len(raw) == 0 {
		return nil
	}
	var names []string
	if json.Unmarshal(raw, &names) == nil {
		out := make([]vault.Field, 0, len(names))
		for _, n := range names {
			if n = strings.TrimSpace(n); n != "" {
				out = append(out, vault.Field{Name: n})
			}
		}
		return out
	}
	var fs []vault.Field
	_ = json.Unmarshal(raw, &fs)
	return fs
}

// loginFromPage turns a page's fields into a login's: a one-time code is left out (never saved). It returns the
// fields and whether the page asked for a code.
func loginFromPage(p signinPage) (fields []vault.Field, code bool) {
	for _, n := range p.Fields {
		if n == "otp" {
			code = true
			continue
		}
		if vault.LoginFieldName(n) != "" {
			fields = append(fields, vault.Field{Name: n})
		}
	}
	return fields, code
}

// pageHost is a page's host, lower case ("" when it has none).
func pageHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// credAskRe matches a reply that asks the user, in words, for a credential or for the secure form itself (the owner's
// screenshot, 12 Dec 2026: "Please give me a secure login form (email + password) for runcomputer.id … Use a secret of
// type login"). Only request_secret shows a form, so such a reply leaves the user with nothing to fill in.
var credAskRe = regexp.MustCompile(`(?i)(secure (login )?form|secret of type|request_secret|(give|send|share|provide|enter|paste|need) (me )?(your |the |a |an )?(login|credentials|password|email and password|api key|access token|token)\b)`)

var apiKeyAskRe = regexp.MustCompile(`(?i)\b(api key|access token|token)\b`)
var loginAskRe = regexp.MustCompile(`(?i)\b(login|log in|sign ?in|sign ?up|password|account)\b`)

// appSecretCall is the request_secret call the app makes for such a reply: a login built from the browser's page
// when one is open (it asks how the user signs in when the page offers Google and the like), else an API key.
// ok is false when the reply asks for nothing the app can tell.
func appSecretCall(reply, pageURL string) (llm.ToolCall, bool) {
	if !credAskRe.MatchString(reply) {
		return llm.ToolCall{}, false
	}
	host := strings.TrimPrefix(pageHost(pageURL), "www.")
	args := map[string]any{}
	switch {
	case loginAskRe.MatchString(reply) && host != "":
		args = map[string]any{"type": "login", "title": host + " account", "purpose": "Signing in to " + host, "from_page": true, "hosts": []string{host}}
	case apiKeyAskRe.MatchString(reply):
		title := "API key"
		if host != "" {
			title = host + " API key"
		}
		args = map[string]any{"type": "api_key", "title": title, "purpose": "The key " + firstNonEmpty(host, "the service") + " gave you"}
		if host != "" {
			args["hosts"] = []string{host}
		}
	case loginAskRe.MatchString(reply):
		args = map[string]any{"type": "login", "title": "Login", "purpose": "The account you asked " + brand.NAME + " to use"}
	default:
		return llm.ToolCall{}, false
	}
	b, _ := json.Marshal(args)
	c := llm.ToolCall{ID: "app-secret", Type: "function"}
	c.Function.Name = pureReqSecretName
	c.Function.Arguments = string(b)
	return c, true
}
