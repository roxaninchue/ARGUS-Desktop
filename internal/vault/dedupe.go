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
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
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

// RepeatOf is the saved secret a new save of spec with values would be folded into by Save (repeatLocked: the same
// kind for the same site or service and the same account), with ok=false when there is none or the vault is locked.
// save_secret asks it before its card, so the card names the secret it replaces (pure_savesecret.go).
func (v *Vault) RepeatOf(spec Secret, values map[string]string) (Secret, bool) {
	if v.locked() {
		return Secret{}, false
	}
	s, err := Normalize(spec)
	if err != nil {
		return Secret{}, false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	if i := v.repeatLocked(l, s, values); i >= 0 {
		return l[i], true
	}
	return Secret{}, false
}

// MergeDuplicates folds secrets saved more than once into one (11 Dec 2026: the vaults already holding a site's
// login two or three times, from before Save updated in place). It runs at startup and returns how many copies
// went. For each pair, the older secret keeps its id (references to it keep working):
//   - two logins for the same site and the same account (username, else email, else phone; a login with none of
//     them joins the other): their fields are joined, the newer value winning where both have one;
//   - a sign-in's password saved under another type ("GitLab password", an api_key) next to that site's login: it
//     goes into the login when the login has no password, and is dropped when it is the login's password; a
//     different value stays, since it may be a real key;
//   - two api keys or oauth clients for the same site with the same value.
//
// Values never leave the vault. Nothing runs while the vault is locked.
func (v *Vault) MergeDuplicates() (int, error) {
	if v.locked() {
		return 0, ErrLocked
	}
	v.mu.Lock()
	l := v.load()
	type plan struct {
		keep    string
		vals    map[string]string
		fields  []Field
		hosts   []string
		uses    int
		lastUse int64
	}
	gone := map[string]bool{}
	plans := map[string]*plan{} // keep id -> merged
	planFor := func(s Secret) *plan {
		if p, ok := plans[s.ID]; ok {
			return p
		}
		vals := map[string]string{}
		for k, x := range v.valuesLocked(s.ID) {
			vals[k] = x
		}
		p := &plan{keep: s.ID, vals: vals, fields: append([]Field{}, s.Fields...), hosts: append([]string{}, s.Hosts...), uses: s.Uses, lastUse: s.LastUsed}
		plans[s.ID] = p
		return p
	}
	acct := func(vals map[string]string) string {
		for _, k := range []string{"username", "email", "phone"} {
			if x := strings.ToLower(strings.TrimSpace(vals[k])); x != "" {
				return k + ":" + x
			}
		}
		return ""
	}
	hasField := func(fs []Field, n string) bool {
		for _, f := range fs {
			if f.Name == n {
				return true
			}
		}
		return false
	}
	fold := func(p *plan, o Secret, newer bool) {
		for k, x := range v.valuesLocked(o.ID) {
			if x == "" {
				continue
			}
			if p.vals[k] == "" || newer {
				p.vals[k] = x
			}
		}
		for _, f := range o.Fields {
			if !hasField(p.fields, f.Name) {
				p.fields = append(p.fields, f)
			}
		}
		for _, h := range o.Hosts {
			if !contains(p.hosts, h) {
				p.hosts = append(p.hosts, h)
			}
		}
		p.uses += o.Uses
		if o.LastUsed > p.lastUse {
			p.lastUse = o.LastUsed
		}
		gone[o.ID] = true
	}
	sort.SliceStable(l, func(i, j int) bool { return l[i].Created < l[j].Created })
	// Logins first, so a stray password can join the merged login.
	for i, a := range l {
		if a.Kind != KindLogin || gone[a.ID] {
			continue
		}
		for _, b := range l[i+1:] {
			if b.Kind != KindLogin || gone[b.ID] || !sameSite(a, b) {
				continue
			}
			p := planFor(a)
			ka, kb := acct(p.vals), acct(v.valuesLocked(b.ID))
			if ka == "" || kb == "" || ka == kb {
				fold(p, b, b.Updated >= a.Updated)
			}
		}
	}
	for _, a := range l {
		if gone[a.ID] || a.Kind == KindLogin {
			continue
		}
		if loginish(a) {
			for _, o := range l {
				if o.Kind != KindLogin || gone[o.ID] || !sameSite(a, o) {
					continue
				}
				p := planFor(o)
				pw := strings.TrimSpace(v.valuesLocked(a.ID)[Primary(a)])
				if pw == "" {
					break
				}
				if p.vals["password"] == "" {
					p.vals["password"] = pw
					if !hasField(p.fields, "password") {
						p.fields = append(p.fields, LoginFields["password"])
					}
					gone[a.ID] = true
				} else if p.vals["password"] == pw {
					gone[a.ID] = true
				}
				break
			}
			if gone[a.ID] {
				continue
			}
		}
		if a.Kind != KindAPIKey && a.Kind != KindOAuth {
			continue
		}
		for _, b := range l {
			if b.Created <= a.Created || b.ID == a.ID || gone[b.ID] || b.Kind != a.Kind || !sameSite(a, b) {
				continue
			}
			if x := strings.TrimSpace(v.valuesLocked(a.ID)[Primary(a)]); x != "" && x == strings.TrimSpace(v.valuesLocked(b.ID)[Primary(b)]) {
				fold(planFor(a), b, false)
			}
		}
	}
	if len(gone) == 0 {
		v.mu.Unlock()
		return 0, nil
	}
	now := time.Now().UnixMilli()
	out := l[:0]
	for _, s := range l {
		if gone[s.ID] {
			continue
		}
		if p, ok := plans[s.ID]; ok {
			raw, _ := json.Marshal(p.vals)
			if _, err := v.kv.Set(AccountPrefix+s.ID, string(raw)); err != nil {
				v.mu.Unlock()
				return 0, fmt.Errorf("couldn't save to the keychain: %v", err)
			}
			if v.cache != nil {
				v.cache[s.ID] = p.vals
			}
			s.Fields, s.Hosts, s.Uses, s.LastUsed, s.Updated = p.fields, p.hosts, p.uses, p.lastUse, now
			s.Preview = Preview(s.Kind, s.Fields, p.vals)
		}
		out = append(out, s)
	}
	if err := v.store(out); err != nil {
		v.mu.Unlock()
		return 0, err
	}
	for id := range gone { // values last, once the list no longer names them
		_ = v.kv.Delete(AccountPrefix + id)
		delete(v.cache, id)
	}
	v.mu.Unlock()
	go v.changed()
	return len(gone), nil
}
