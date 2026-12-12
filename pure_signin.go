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
	"strings"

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
 return { fields: out, page: location.href };
})()`

// signinPage is what signinPageFields read.
type signinPage struct {
	Fields []string `json:"fields"`
	Page   string   `json:"page"`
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
