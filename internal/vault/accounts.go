package vault

// Site accounts (account-migration). A sign-in the user makes in Argus's built-in browser used to live only in that
// browser profile's cookies and password store, so it went with a throwaway profile. Now the browser offers to keep
// the account here, in the vault that holds API keys: a login secret limited to the site's host, with the username,
// the password (a secret value, in the OS keychain) and a few non-secret extras ("2fa": "totp", "account": "work").
//
// An Account is that login as the browser and the UI see it: host, username, extras, saved_at, updated_at. Never
// the password. The browser may read an account's values only to type them into a sign-in form on its own host
// (FillAccount); it never writes one. Writes come from the user: the secure form (Forms.Submit for a form opened on a
// capture), the browser's key indicator, or an import the user started.
//
// Rules (the owner, 14 Dec 2026):
//   - one entry per host and username: saving the same host and username again updates its password, silently;
//   - a different username on a host that already has an account asks first: update that one, keep the old one,
//     or (when the user says so) save both;
//   - deleting a browser profile never touches the vault.

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Account is a saved site sign-in, without its password.
type Account struct {
	ID        string            `json:"id"`
	Host      string            `json:"host"`
	Username  string            `json:"username"`
	Extras    map[string]string `json:"extras,omitempty"`
	From      string            `json:"from,omitempty"` // where it was saved from: "browser", "browser:tmp-1a2b3c4d", "import"
	HasPass   bool              `json:"has_password"`
	SavedAt   int64             `json:"saved_at"`
	UpdatedAt int64             `json:"updated_at"`
}

// AccountInput is an account to save. Password is the value; it goes to the keychain and nowhere else.
type AccountInput struct {
	Host     string
	Username string
	Password string
	Extras   map[string]string
	From     string
}

// How SaveAccount treats a host that already has an account under another username.
const (
	ModeAsk    = ""       // return *HostTaken so the caller can ask
	ModeUpdate = "update" // the existing account (target, or the only one) takes the new username and password
	ModeKeep   = "keep"   // nothing changes
	ModeAdd    = "add"    // save a second account for the host
)

// What SaveAccount did.
const (
	SavedNew     = "saved"
	SavedUpdated = "updated"
	SavedKept    = "kept"
)

// HostTaken is SaveAccount's answer when the host has accounts under other usernames and no mode was chosen.
type HostTaken struct{ Existing []Account }

func (e *HostTaken) Error() string {
	names := make([]string, 0, len(e.Existing))
	for _, a := range e.Existing {
		names = append(names, a.Username)
	}
	return fmt.Sprintf("an account for this site is already saved (%s): update it or keep it", strings.Join(names, ", "))
}

// ErrNoAccountHost: an account needs the site it signs in to.
var ErrNoAccountHost = errors.New("an account needs the site's host, e.g. gitlab.com")

// AccountHost is the host an account is keyed by: lower case, no scheme, path, port or leading "www.".
// "https://www.GitLab.com/users/sign_in" -> "gitlab.com". "" when raw names no host.
func AccountHost(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	h = strings.TrimPrefix(h, "www.")
	if h == "" || strings.ContainsAny(h, " /\\@") {
		return ""
	}
	return h
}

// SecureOrigin reports whether a page at raw may hand a password over: https, or http on this computer.
func SecureOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return u.Hostname() != ""
	case "http":
		h := strings.ToLower(u.Hostname())
		if h == "localhost" {
			return true
		}
		ip := net.ParseIP(h)
		return ip != nil && ip.IsLoopback()
	}
	return false
}

// extraKeys are the extras an account may carry; anything else is dropped. Values are short, one line, never secret.
var extraKeys = map[string]string{
	"2fa": "2fa", "twofa": "2fa", "two_factor": "2fa", "mfa": "2fa", "2fa_method": "2fa",
	"account": "account", "account_name": "account", "name": "account", "label": "account",
	"via": "via", "provider": "via", "sign_in_with": "via",
	"note": "note", "notes": "note",
}

// TwoFAMethods are the 2fa values the form offers (others are kept as typed).
var TwoFAMethods = []string{"none", "totp", "sms", "email", "security_key", "push"}

func cleanExtras(in map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range in {
		k = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(k)), "_"), "_")
		key, ok := extraKeys[k]
		if !ok {
			continue
		}
		v = clip(oneLine(v), 80)
		if v == "" {
			continue
		}
		if key == "2fa" || key == "via" {
			v = strings.ToLower(v)
		}
		out[key] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func mergeExtras(old, add map[string]string) map[string]string {
	if len(old) == 0 && len(add) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range old {
		out[k] = v
	}
	for k, v := range add {
		out[k] = v
	}
	return out
}

// loginUser is the account name a login's values hold: username, else email, else phone.
func loginUser(vals map[string]string) string {
	for _, k := range []string{"username", "email", "phone"} {
		if u := strings.TrimSpace(vals[k]); u != "" {
			return u
		}
	}
	return ""
}

func sameUser(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// accountFor is a login secret as an Account on host. Callers hold v.mu.
func (v *Vault) accountForLocked(s Secret, host string) Account {
	vals := v.valuesLocked(s.ID)
	if host == "" && len(s.Hosts) > 0 {
		host = s.Hosts[0]
	}
	return Account{ID: s.ID, Host: host, Username: loginUser(vals), Extras: s.Extras, From: s.From,
		HasPass: vals["password"] != "", SavedAt: s.Created, UpdatedAt: s.Updated}
}

// accountsLocked is every login limited to host (or a parent of it: a gitlab.com login on about.gitlab.com),
// oldest first. Callers hold v.mu.
func (v *Vault) accountsLocked(l []Secret, host string) []Account {
	var out []Account
	for _, s := range l {
		if s.Kind != KindLogin || len(s.Hosts) == 0 || !HostAllowed(s.Hosts, host) {
			continue
		}
		out = append(out, v.accountForLocked(s, host))
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SavedAt < out[j].SavedAt })
	return out
}

// Accounts is the saved accounts for host (metadata and usernames, never passwords).
func (v *Vault) Accounts(host string) []Account {
	host = AccountHost(host)
	if host == "" {
		return nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.accountsLocked(v.load(), host)
}

// AllAccounts is every saved site account, by host then username.
func (v *Vault) AllAccounts() []Account {
	v.mu.Lock()
	defer v.mu.Unlock()
	var out []Account
	for _, s := range v.load() {
		if s.Kind == KindLogin && len(s.Hosts) > 0 {
			out = append(out, v.accountForLocked(s, ""))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Host != out[j].Host {
			return out[i].Host < out[j].Host
		}
		return strings.ToLower(out[i].Username) < strings.ToLower(out[j].Username)
	})
	return out
}

// FindAccount is the account for host and username, if one is saved.
func (v *Vault) FindAccount(host, username string) (Account, bool) {
	for _, a := range v.Accounts(host) {
		if sameUser(a.Username, username) {
			return a, true
		}
	}
	return Account{}, false
}

// PasswordKnown reports whether the vault already holds password for host and username (so a password the browser
// sees being typed, or filled from the vault, is not offered again).
func (v *Vault) PasswordKnown(host, username, password string) bool {
	host = AccountHost(host)
	if host == "" || password == "" {
		return false
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, s := range v.load() {
		if s.Kind != KindLogin || len(s.Hosts) == 0 || !HostAllowed(s.Hosts, host) {
			continue
		}
		vals := v.valuesLocked(s.ID)
		if vals["password"] == password && (username == "" || sameUser(loginUser(vals), username)) {
			return true
		}
	}
	return false
}

// SaveAccount saves an account the user chose to keep. See the rules at the top of this file. target, with
// ModeUpdate, is the id of the account to update when the host has more than one.
func (v *Vault) SaveAccount(in AccountInput, mode, target string) (Account, string, error) {
	if v.locked() {
		return Account{}, "", ErrLocked
	}
	host := AccountHost(in.Host)
	if host == "" {
		return Account{}, "", ErrNoAccountHost
	}
	user := strings.TrimSpace(in.Username)
	extras := cleanExtras(in.Extras)
	if strings.TrimSpace(in.Password) == "" && (extras == nil || extras["via"] == "") {
		return Account{}, "", errors.New("an account needs a password, or how it signs in (via)")
	}
	from := clip(oneLine(in.From), 40)

	v.mu.Lock()
	l := v.load()
	all := v.accountsLocked(l, host)
	var same *Account
	var others []Account
	for i := range all {
		if all[i].Host != host && !hostExact(l, all[i].ID, host) {
			continue // a parent site's login (gitlab.com on about.gitlab.com) is not this host's account
		}
		if sameUser(all[i].Username, user) {
			a := all[i]
			same = &a
		} else {
			others = append(others, all[i])
		}
	}
	var old Secret
	var oldVals map[string]string
	pick := func(id string) {
		for _, s := range l {
			if s.ID == id {
				old = s
			}
		}
		oldVals = map[string]string{}
		for k, val := range v.valuesLocked(id) {
			oldVals[k] = val
		}
	}
	outcome := SavedNew
	switch {
	case same != nil:
		pick(same.ID)
		outcome = SavedUpdated
	case len(others) == 0 || mode == ModeAdd:
	case mode == ModeKeep:
		v.mu.Unlock()
		return others[0], SavedKept, nil
	case mode == ModeUpdate:
		id := target
		if id == "" {
			if len(others) > 1 {
				v.mu.Unlock()
				return Account{}, "", &HostTaken{Existing: others}
			}
			id = others[0].ID
		}
		found := false
		for _, a := range others {
			found = found || a.ID == id
		}
		if !found {
			v.mu.Unlock()
			return Account{}, "", ErrNotFound
		}
		pick(id)
		outcome = SavedUpdated
	default:
		v.mu.Unlock()
		return Account{}, "", &HostTaken{Existing: others}
	}
	v.mu.Unlock()

	vals := map[string]string{}
	for k, val := range oldVals {
		vals[k] = val
	}
	if user != "" {
		delete(vals, "email")
		delete(vals, "phone")
		vals["username"] = user
	}
	if p := strings.TrimSpace(in.Password); p != "" {
		vals["password"] = in.Password
	}
	names := []Field{}
	for _, n := range LoginFieldNames {
		if strings.TrimSpace(vals[n]) != "" {
			names = append(names, Field{Name: n, Optional: true})
		}
	}
	spec := Secret{Kind: KindLogin, Title: host, Purpose: "Signing in to " + host, Service: siteBrand(host),
		Hosts: []string{host}, Fields: names, Extras: mergeExtras(nil, extras), From: from}
	if old.ID != "" {
		spec.ID, spec.Title, spec.Purpose, spec.Service, spec.Hosts = old.ID, old.Title, old.Purpose, old.Service, old.Hosts
		spec.Scope, spec.Allow = old.Scope, old.Allow
		spec.Extras = mergeExtras(old.Extras, extras)
		if old.From != "" {
			spec.From = old.From
		}
		// keep fields the login had that hold nothing now (none are lost: their values are in vals)
	}
	s, bad, err := v.Save(spec, vals)
	if len(bad) > 0 {
		return Account{}, "", fmt.Errorf("couldn't save the account: %v", bad)
	}
	if err != nil {
		return Account{}, "", err
	}
	v.mu.Lock()
	a := v.accountForLocked(s, host)
	v.mu.Unlock()
	return a, outcome, nil
}

// hostExact reports whether secret id is limited to host itself (not only a parent of it).
func hostExact(l []Secret, id, host string) bool {
	for _, s := range l {
		if s.ID == id {
			for _, h := range s.Hosts {
				if h == host {
					return true
				}
			}
		}
	}
	return false
}

// FillAccount is what the browser types into a sign-in form on pageHost: the account's username and password. It is
// refused unless the account is limited to that host (or a parent of it). The values go to the page and nowhere else.
func (v *Vault) FillAccount(id, pageHost string) (username, password string, err error) {
	if v.locked() {
		return "", "", ErrLocked
	}
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(pageHost), "."))
	if host == "" {
		return "", "", errors.New("no page to fill")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, s := range v.load() {
		if s.ID != id {
			continue
		}
		if s.Kind != KindLogin || len(s.Hosts) == 0 || !HostAllowed(s.Hosts, host) {
			return "", "", fmt.Errorf("%q isn't for %s", s.Title, host)
		}
		vals := v.valuesLocked(id)
		v.noteUseLocked(s.ID, "browser")
		return loginUser(vals), vals["password"], nil
	}
	return "", "", ErrNotFound
}

// noteUseLocked records a use by the browser's autofill. Callers hold v.mu; the write happens later.
func (v *Vault) noteUseLocked(id, who string) {
	go v.noteUse([]string{id}, who)
}

// accountNow is the clock captures use (tests set it).
var accountNow = time.Now
