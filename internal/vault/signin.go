package vault

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// signInFamily maps a site to the account it signs in with: YouTube and Gmail sign in through Google's
// accounts page, so a saved Google login fits all of them.
var signInFamily = map[string]string{
	"youtube": "google", "gmail": "google", "googlemail": "google",
	"live": "microsoft", "outlook": "microsoft", "office": "microsoft", "microsoftonline": "microsoft", "xbox": "microsoft",
	"icloud": "apple", "appleid": "apple",
}

// mailDomains: a login whose username is an address here is an account with that brand.
var mailDomains = map[string]string{
	"gmail.com": "google", "googlemail.com": "google",
	"outlook.com": "microsoft", "hotmail.com": "microsoft", "live.com": "microsoft",
	"icloud.com": "apple", "me.com": "apple",
}

// siteBrand is the name a site goes by: accounts.google.com -> google, www.youtube.com -> google (its family),
// shop.example.co.uk -> example.
func siteBrand(host string) string {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return host
	}
	i := len(labels) - 2
	if i > 0 && len(labels[i]) <= 3 && len(labels[len(labels)-1]) == 2 { // co.uk, com.au
		i--
	}
	b := labels[i]
	if f, ok := signInFamily[b]; ok {
		return f
	}
	return b
}

var wordRe = regexp.MustCompile(`[a-z0-9]+`)

// mentions reports whether text names brand as a whole word ("Google", "my google account", "google.com").
func mentions(text, brand string) bool {
	if brand == "" {
		return false
	}
	for _, w := range wordRe.FindAllString(strings.ToLower(text), -1) {
		if w == brand {
			return true
		}
	}
	return false
}

// SignInMatches is the saved secrets that fit a sign-in on host, best first: a login, OAuth or custom secret
// limited to that site (a youtube.com login isn't sent to accounts.google.com), then one with no site limit whose title, purpose, service or username names the site's
// brand (a "Google" secret, or a login for name@gmail.com, on accounts.google.com). Cards, API keys and SSH keys
// are never a sign-in. Every match is one Fill would accept on host.
func SignInMatches(list []Secret, host string) []Secret {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "" {
		return nil
	}
	brand := siteBrand(host)
	var scoped, named []Secret
	for _, s := range list {
		if s.Kind != KindLogin && s.Kind != KindOAuth && s.Kind != KindCustom {
			continue
		}
		if len(s.Hosts) > 0 { // limited to sites: only where Fill would send it
			if HostAllowed(s.Hosts, host) {
				scoped = append(scoped, s)
			}
			continue
		}
		if mentions(s.Title, brand) || mentions(s.Purpose, brand) || mentions(s.Service, brand) || userBrand(s.Preview) == brand {
			named = append(named, s)
		}
	}
	return append(scoped, named...)
}

// userBrand is the brand of the address a login's preview shows ("name@gmail.com" -> google), "" for none.
func userBrand(preview string) string {
	p := strings.ToLower(strings.TrimSpace(preview))
	i := strings.LastIndex(p, "@")
	if i < 0 {
		return ""
	}
	return mailDomains[strings.TrimRight(p[i+1:], ".…")]
}

// signInPath: an address that is a sign-in page by its path.
var signInPath = regexp.MustCompile(`(?i)(^|[/_.-])(sign[-_]?in|log[-_]?in|signon|sso|auth|authorize|identifier|account/login|session/new)([/_.?-]|$)`)

// IsSignInPage reports whether a page address looks like a sign-in: a known accounts host, or a sign-in path.
func IsSignInPage(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if strings.HasPrefix(h, "accounts.") || strings.HasPrefix(h, "login.") || strings.HasPrefix(h, "signin.") || strings.HasPrefix(h, "auth.") || strings.HasPrefix(h, "sso.") {
		return true
	}
	return signInPath.MatchString(u.Path)
}

// IsGoogleSignIn reports whether a page is Google's own sign-in (accounts.google.com, google.com/accounts or
// /ServiceLogin, accounts.youtube.com), which refuses passwords typed in embedded browsers.
func IsGoogleSignIn(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch h {
	case "accounts.google.com", "accounts.youtube.com":
		return true
	case "google.com":
		return strings.HasPrefix(u.Path, "/accounts") || strings.HasPrefix(u.Path, "/ServiceLogin")
	}
	return false
}

// loginFrom: which saved field becomes a login's username and password when a secret saved under another type
// holds a sign-in (the user picked OAuth client for "my Gmail and password").
var loginFrom = map[string][]string{
	"username": {"username", "user", "email", "login", "client_id", "account"},
	"password": {"password", "pass", "passwd", "client_secret", "secret", "key", "token"},
}

// Retype saves a secret again under kind (only login for now), moving its values between fields inside the vault:
// nothing is returned or shown. It keeps the id, title, purpose, access and history, and sets hosts when given
// (nil keeps them). A secret that is already that kind, or whose fields don't map, is an error.
func (v *Vault) Retype(id, kind string, hosts []string) (Secret, error) {
	if v.locked() {
		return Secret{}, ErrLocked
	}
	if kind != KindLogin {
		return Secret{}, errors.New("a secret can only be changed to a login for now")
	}
	old, ok := v.Get(id)
	if !ok {
		return Secret{}, ErrNotFound
	}
	if old.Kind == kind {
		return Secret{}, fmt.Errorf("%q is already a %s", old.Title, kind)
	}
	if old.Kind == KindCard || old.Kind == KindSSH {
		return Secret{}, fmt.Errorf("%q is a %s and can't be a login", old.Title, old.Kind)
	}
	v.mu.Lock()
	vals := v.valuesLocked(old.ID)
	v.mu.Unlock()
	pick := func(want string, skip string) (string, string) {
		for _, f := range loginFrom[want] {
			if f != skip && strings.TrimSpace(vals[f]) != "" {
				return f, vals[f]
			}
		}
		return "", ""
	}
	pf, pw := pick("password", "")
	uf, un := pick("username", pf)
	if pw == "" || un == "" {
		return Secret{}, fmt.Errorf("couldn't tell which of %q's fields is the username and which the password; ask the user to save it again as a login", old.Title)
	}
	_ = uf
	values := map[string]string{"username": un, "password": pw}
	if u := strings.TrimSpace(vals["url"]); u != "" {
		values["url"] = u
	}
	spec := old
	spec.Kind, spec.Fields = kind, nil
	if hosts != nil {
		spec.Hosts = hosts
	}
	s, _, err := v.Save(spec, values)
	return s, err
}

// SignInHint is what a sign-in page's result adds: the saved secrets that fit it, so the model fills them instead
// of handing the sign-in to the user. A match saved under another type is a guess (Argus can't see the values):
// the model asks before using it and offers to save it again as a login. "" when the page isn't a sign-in.
func SignInHint(page string, list []Secret, retypeTool string) string {
	if !IsSignInPage(page) {
		return ""
	}
	u, err := url.Parse(page)
	if err != nil {
		return ""
	}
	m := SignInMatches(list, u.Hostname())
	if len(m) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\nSaved secrets that may be this sign-in (type them with browser_type, e.g. {{secret:<id>.<field>}}):")
	for _, s := range m {
		fmt.Fprintf(&b, "\n- %s · %s · id %s", s.Title, s.Kind, s.ID)
		if s.Preview != "" {
			b.WriteString(" · " + s.Preview)
		}
		var f []string
		for _, x := range s.Fields {
			f = append(f, x.Name)
		}
		b.WriteString(" · fields: " + strings.Join(f, ", "))
		if s.Kind == KindLogin {
			b.WriteString(" · used in browser profiles: " + strings.Join(ProfilesOf(s), ", "))
		}
		if s.Kind != KindLogin {
			b.WriteString(" · saved as " + s.Kind + ", not a login: it is probably this sign-in, but you can't see it. Tell the user it looks like it's there, ask before typing it, and offer to save it again as a login (" + retypeTool + " with type login) so it's found next time.")
		}
	}
	return b.String()
}
