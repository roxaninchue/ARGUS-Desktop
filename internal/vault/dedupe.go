package vault

// Duplicates (11 Dec 2026). Live: one GitLab account was saved three times — "GitLab sign-in" (login),
// "GitLab password" (an api_key holding the same account's password) and "GitLab login" (login) — because every
// request_secret opened a fresh form and every save appended a new secret. Now:
//
//   - Existing finds the saved secret a new request would repeat, before any form is shown: the same kind for the
//     same site or service, or a sign-in's password asked for under another type while a login for that site is
//     already saved. request_secret answers with it instead of a form (pure_secrets.go); a second, different
//     account on the same site is still possible on purpose (another=true).
//   - Save, for a new secret, updates the one it repeats in place (same kind, same site or service, and the same
//     account: a login's username, or the same value for a key) instead of adding a second copy. The id, its
//     references and its history stay.
//
// Nothing here ever returns a value.

import (
	"strings"
)

// sameSite reports whether two secrets are for the same site or service: their hosts overlap, or they name the
// same service, or (with neither set) their titles name the same brand.
func sameSite(a, b Secret) bool {
	if len(a.Hosts) > 0 && len(b.Hosts) > 0 {
		for _, h := range a.Hosts {
			if HostAllowed(b.Hosts, h) {
				return true
			}
		}
		for _, h := range b.Hosts {
			if HostAllowed(a.Hosts, h) {
				return true
			}
		}
		return false
	}
	if a.Service != "" && a.Service == b.Service {
		return true
	}
	ab, bb := secretBrand(a), secretBrand(b)
	return ab != "" && ab == bb
}

// secretBrand is the brand a secret is for: its first host's, else its service, else the first word of its title
// that names a site it could be ("GitLab access token" -> gitlab).
func secretBrand(s Secret) string {
	if len(s.Hosts) > 0 {
		return siteBrand(s.Hosts[0])
	}
	if s.Service != "" {
		return s.Service
	}
	for _, w := range wordRe.FindAllString(strings.ToLower(s.Title), -1) {
		if !genericWords[w] {
			return w
		}
	}
	return ""
}

// genericWords never name a brand on their own.
var genericWords = map[string]bool{
	"my": true, "the": true, "a": true, "an": true, "your": true, "work": true, "personal": true,
	"api": true, "key": true, "token": true, "access": true, "secret": true, "login": true, "sign": true, "in": true,
	"signin": true, "password": true, "account": true, "credentials": true, "admin": true, "client": true, "oauth": true,
}

// loginish reports whether a secret saved under another type is really a sign-in's password ("GitLab password",
// "password for name@site").
func loginish(s Secret) bool {
	if s.Kind == KindLogin || s.Kind == KindCard || s.Kind == KindSSH {
		return false
	}
	t := strings.ToLower(s.Title + " " + s.Purpose)
	for _, w := range []string{"password", "passcode", "sign-in", "sign in", "signin", "login", "log in"} {
		if strings.Contains(t, w) {
			return true
		}
	}
	return false
}

// Existing is the saved secret a request for spec would repeat, best first, with ok=false when there is none:
//   - a login for the same site (a site has one login unless the user says they have a second account);
//   - a secret of the same kind for the same site or service with the same title, or any of that kind and site
//     for kinds a site has one of (api_key, oauth);
//   - for a password asked for under another type, the site's login.
//
// Cards, SSH keys and custom secrets only match by the same title and site.
func Existing(list []Secret, spec Secret) (Secret, bool) {
	s, err := Normalize(spec)
	if err != nil {
		return Secret{}, false
	}
	title := strings.ToLower(s.Title)
	var sameTitle, sameKind, login Secret
	for _, o := range list {
		if !sameSite(s, o) {
			continue
		}
		if o.Kind == s.Kind && strings.ToLower(o.Title) == title && sameTitle.ID == "" {
			sameTitle = o
		}
		if o.Kind == s.Kind && sameKind.ID == "" && (s.Kind == KindLogin || s.Kind == KindAPIKey || s.Kind == KindOAuth) {
			sameKind = o
		}
		if o.Kind == KindLogin && login.ID == "" {
			login = o
		}
	}
	switch {
	case sameTitle.ID != "":
		return sameTitle, true
	case sameKind.ID != "":
		return sameKind, true
	case loginish(s) && login.ID != "":
		return login, true
	}
	return Secret{}, false
}

// account is what tells two secrets of one kind on one site apart: a login's username, otherwise the primary value.
func account(kind string, vals map[string]string, primary string) string {
	if kind == KindLogin {
		return strings.ToLower(strings.TrimSpace(vals["username"]))
	}
	return strings.TrimSpace(vals[primary])
}

// repeatLocked is the index in l of the secret that s (about to be saved new, with values clean) repeats: the same
// kind for the same site or service and the same account. -1 for none. Callers hold v.mu.
func (v *Vault) repeatLocked(l []Secret, s Secret, clean map[string]string) int {
	want := account(s.Kind, clean, Primary(s))
	if want == "" {
		return -1
	}
	for i, o := range l {
		if o.Kind != s.Kind || !sameSite(s, o) {
			continue
		}
		if account(o.Kind, v.valuesLocked(o.ID), Primary(o)) == want {
			return i
		}
	}
	return -1
}
