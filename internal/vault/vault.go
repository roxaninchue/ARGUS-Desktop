// Package vault is Argus's secure forms (0.40.0): credentials the user types into a form card that
// the model never sees.
//
// How a secret moves (docs: HANDOFF-secure-forms.md):
//
//   - The agent calls request_secret{type,title,purpose,…}. The app shows a form card; the user types the
//     values there and the card posts them straight to Go (a Wails binding, Forms.Submit). They are written
//     to the OS keychain through internal/keystore (account "argus-secret:<id>", one JSON object of field
//     values) and never enter the chat, the model's context, a trace, a log, memory or cloud sync.
//   - The tool returns only the secret's id, its fields' names and a safe preview ("•••• 4242", a username).
//   - The agent uses a secret by reference: {{secret:<id>.<field>}} in a tool call, or the field's
//     environment variable (ARGUS_SECRET_<ID>_<FIELD>). Fill resolves the reference inside the tool executor
//     at run time: a terminal command gets an environment variable (the value is never in the command
//     text), an HTTP call or the browser's type action gets the value in place, after a host check.
//   - Every tool result is scrubbed of every stored value (Scrub) before it goes anywhere.
//
// Metadata (title, purpose, type, field names, preview, who may use it; never a value) lives in
// <dir>/secrets.json (0600). Secrets stay on this computer: neither values nor metadata are synced.
package vault

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Kinds of secret. The agent picks one; the form's fields come from it.
const (
	KindAPIKey = "api_key"
	KindLogin  = "login"
	KindCard   = "card"
	KindOAuth  = "oauth"
	KindSSH    = "ssh_key"
	KindCustom = "custom"
)

// Kinds lists every kind, in the order the docs give them.
var Kinds = []string{KindAPIKey, KindLogin, KindCard, KindOAuth, KindSSH, KindCustom}

// Scopes. Team (the default): Argus, its helpers and every bot, or only the agents in Allow when it is set.
// Private: only Argus's own chat.
const (
	ScopeTeam    = "team"
	ScopePrivate = "private"
)

// AgentArgus is the main chat (and the background agents and specialists it starts). A bot is "bot:<id>".
const AgentArgus = "argus"

// AccountPrefix is the keychain account a secret's values live under ("argus-secret:<id>").
const AccountPrefix = "argus-secret:"

// Field is one input on a form. Values are never stored here.
type Field struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	Secret    bool   `json:"secret,omitempty"`    // masked, with the reveal toggle; scrubbed from every output
	Multiline bool   `json:"multiline,omitempty"` // a textarea (private keys)
	Optional  bool   `json:"optional,omitempty"`
	Input     string `json:"input,omitempty"` // text | email | url | number | cc-number | cc-exp | cc-csc | postal-code
	Hint      string `json:"hint,omitempty"`  // placeholder text
}

// Secret is what Argus keeps about a secret: everything but its values.
type Secret struct {
	ID       string   `json:"id"`
	Kind     string   `json:"type"`
	Title    string   `json:"title"`
	Purpose  string   `json:"purpose,omitempty"`
	Service  string   `json:"service,omitempty"` // "gitlab", "github"… for the icon
	Hosts    []string `json:"hosts,omitempty"`   // the value is only sent to these hosts (HTTP, browser)
	Scope    string   `json:"scope"`
	Allow    []string `json:"allow,omitempty"` // team scope: only these agents ("argus", "bot:<id>"); empty = all
	Fields   []Field  `json:"fields"`
	Preview  string   `json:"preview,omitempty"`
	Created  int64    `json:"created"`
	Updated  int64    `json:"updated"`
	LastUsed int64    `json:"last_used,omitempty"`
	UsedBy   string   `json:"used_by,omitempty"`
	Uses     int      `json:"uses,omitempty"`
	// Extras (account-migration) are a site account's non-secret details: "2fa": "totp", "account": "work",
	// "via": "google". From says where it was saved from ("browser", "browser:tmp-1a2b3c4d", "import"). Neither
	// is ever a value.
	Extras map[string]string `json:"extras,omitempty"`
	From   string            `json:"from,omitempty"`
}

// Backend is where values live: keystore.Store (OS keychain, or ~/.argus/keys.json without one).
type Backend interface {
	Get(account string) string
	Set(account, value string) (string, error)
	Delete(account string) error
}

// ErrLocked: Argus is locked (Windows Hello / Touch ID); secrets can't be saved or used until it opens.
var ErrLocked = errors.New("Argus is locked; unlock it to use saved secrets")

// ErrNotFound: no secret with that id.
var ErrNotFound = errors.New("no saved secret with that id")

// Vault is the secret store under one folder.
type Vault struct {
	dir string
	kv  Backend
	// Locked, when set, reports whether the app is locked (the biolock Guard). Locked: no saves, no use.
	Locked func() bool
	// Changed, when set, runs after any change (the UI redraws its lists).
	Changed func()

	mu    sync.Mutex
	cache map[string]map[string]string // id -> values, for Fill and Scrub (process memory only)
}

// Open returns the vault keeping metadata in dir and values in kv.
func Open(dir string, kv Backend) *Vault { return &Vault{dir: dir, kv: kv} }

func (v *Vault) metaPath() string { return filepath.Join(v.dir, "secrets.json") }

func (v *Vault) locked() bool { return v.Locked != nil && v.Locked() }

type metaFile struct {
	V       int      `json:"v"`
	Secrets []Secret `json:"secrets"`
}

func (v *Vault) load() []Secret {
	var f metaFile
	if b, err := os.ReadFile(v.metaPath()); err == nil {
		_ = json.Unmarshal(b, &f)
	}
	return f.Secrets
}

func (v *Vault) store(l []Secret) error {
	sort.SliceStable(l, func(i, j int) bool { return l[i].Created < l[j].Created })
	b, _ := json.MarshalIndent(metaFile{V: 1, Secrets: l}, "", "  ")
	if err := os.MkdirAll(v.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(v.dir, ".secrets.json.*")
	if err != nil {
		return err
	}
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	tmp.Close()
	if err := os.Rename(tmp.Name(), v.metaPath()); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	_ = os.Chmod(v.metaPath(), 0o600)
	return nil
}

func (v *Vault) changed() {
	if v.Changed != nil {
		v.Changed()
	}
}

// List is every saved secret, oldest first. Metadata only.
func (v *Vault) List() []Secret {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.load()
}

// ListFor is the secrets an agent may use.
func (v *Vault) ListFor(agent string) []Secret {
	var out []Secret
	for _, s := range v.List() {
		if Allowed(s, agent) {
			out = append(out, s)
		}
	}
	return out
}

// Get returns one secret's metadata.
func (v *Vault) Get(id string) (Secret, bool) {
	for _, s := range v.List() {
		if s.ID == id {
			return s, true
		}
	}
	return Secret{}, false
}

// Allowed reports whether agent may use s. Argus's own chat may use every secret; a private one is only
// Argus's; a team one is everyone's, or only the agents in its Allow list.
func Allowed(s Secret, agent string) bool {
	if agent == AgentArgus {
		return true
	}
	if s.Scope == ScopePrivate {
		return false
	}
	if len(s.Allow) == 0 {
		return true
	}
	for _, a := range s.Allow {
		if a == agent {
			return true
		}
	}
	return false
}

// ---------------- fields per kind ----------------

var fieldName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// FieldsFor is the form for a kind. custom is only read for KindCustom: the agent names each field and says
// whether it is secret (at least one must be). An unknown kind is an error.
func FieldsFor(kind string, custom []Field) ([]Field, error) {
	switch kind {
	case KindAPIKey:
		return []Field{{Name: "key", Label: "Key", Secret: true, Hint: "Paste the key or token"}}, nil
	case KindLogin:
		if len(custom) == 0 {
			return []Field{LoginFields["username"], LoginFields["password"], LoginFields["url"]}, nil
		}
		return loginFields(custom)
	case KindCard:
		return []Field{
			{Name: "name", Label: "Cardholder name"},
			{Name: "number", Label: "Card number", Secret: true, Input: "cc-number", Hint: "1234 5678 9012 3456"},
			{Name: "expiry", Label: "Expiry", Input: "cc-exp", Hint: "MM/YY"},
			{Name: "cvc", Label: "CVC", Secret: true, Input: "cc-csc", Hint: "123"},
			{Name: "zip", Label: "Billing ZIP", Input: "postal-code"},
		}, nil
	case KindOAuth:
		return []Field{
			{Name: "client_id", Label: "Client ID"},
			{Name: "client_secret", Label: "Client secret", Secret: true},
		}, nil
	case KindSSH:
		return []Field{
			{Name: "private_key", Label: "Private key", Secret: true, Multiline: true, Hint: "-----BEGIN OPENSSH PRIVATE KEY-----"},
			{Name: "passphrase", Label: "Passphrase", Secret: true, Optional: true},
		}, nil
	case KindCustom:
		if len(custom) == 0 || len(custom) > 8 {
			return nil, errors.New("a custom secret needs 1 to 8 fields")
		}
		seen := map[string]bool{}
		anySecret := false
		out := make([]Field, 0, len(custom))
		for _, f := range custom {
			f.Name = strings.ToLower(strings.TrimSpace(f.Name))
			if !fieldName.MatchString(f.Name) {
				return nil, fmt.Errorf("field name %q: use lower-case letters, digits and _", f.Name)
			}
			if seen[f.Name] {
				return nil, fmt.Errorf("field %q is listed twice", f.Name)
			}
			seen[f.Name] = true
			if strings.TrimSpace(f.Label) == "" {
				f.Label = strings.ReplaceAll(f.Name, "_", " ")
				f.Label = strings.ToUpper(f.Label[:1]) + f.Label[1:]
			}
			f.Label = clip(strings.TrimSpace(f.Label), 40)
			f.Hint = clip(strings.TrimSpace(f.Hint), 60)
			switch f.Input {
			case "", "text", "email", "url", "number":
			default:
				f.Input = ""
			}
			anySecret = anySecret || f.Secret
			out = append(out, f)
		}
		if !anySecret {
			return nil, errors.New("a custom secret needs at least one field marked secret")
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown secret type %q (use %s)", kind, strings.Join(Kinds, ", "))
}

// LoginFields are the fields a login can hold (11 Dec 2026, the owner: a sign-in that asks for an email, then a phone
// number, then a password on its own page). A login is any set of these, named by what the page asks for; with none
// named it is username, password and site, as before. One-time codes are never saved: they are asked when needed.
var LoginFields = map[string]Field{
	"username":      {Name: "username", Label: "Username or email", Input: "email", Hint: "you@example.com"},
	"email":         {Name: "email", Label: "Email", Input: "email", Hint: "you@example.com"},
	"phone":         {Name: "phone", Label: "Phone number", Input: "tel", Hint: "+260 97 123 4567"},
	"password":      {Name: "password", Label: "Password", Secret: true},
	"pin":           {Name: "pin", Label: "PIN", Secret: true, Input: "number"},
	"otp_secret":    {Name: "otp_secret", Label: "Authenticator setup key", Secret: true, Hint: "The key shown when you set up two-step sign-in"},
	"recovery_code": {Name: "recovery_code", Label: "Recovery code", Secret: true},
	"url":           {Name: "url", Label: "Site", Input: "url", Optional: true, Hint: "https://"},
}

// LoginFieldNames are LoginFields' names in the order a form shows them.
var LoginFieldNames = []string{"username", "email", "phone", "password", "pin", "otp_secret", "recovery_code", "url"}

// loginAliases are other names for a login field (what pages and models call them).
var loginAliases = map[string]string{
	"user": "username", "login": "username", "user_name": "username", "username_or_email": "username", "account": "username",
	"e_mail": "email", "mail": "email", "email_address": "email",
	"phone_number": "phone", "mobile": "phone", "tel": "phone", "telephone": "phone", "mobile_number": "phone",
	"pass": "password", "passcode": "pin", "totp": "otp_secret", "totp_secret": "otp_secret", "authenticator": "otp_secret",
	"backup_code": "recovery_code", "site": "url", "website": "url",
}

// LoginFieldName is the login field a name means ("" when it is none of them).
func LoginFieldName(n string) string {
	n = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(n)), "_"), "_")
	if a, ok := loginAliases[n]; ok {
		n = a
	}
	if _, ok := LoginFields[n]; ok {
		return n
	}
	return ""
}

// loginFields is a login's form from the fields asked for, in LoginFieldNames order. A field the agent marked optional
// stays optional; at least one field must be one a person keeps secret or signs in with.
func loginFields(asked []Field) ([]Field, error) {
	want := map[string]Field{}
	for _, f := range asked {
		n := LoginFieldName(f.Name)
		if n == "" {
			return nil, fmt.Errorf("a login has no field %q (it can have %s)", f.Name, strings.Join(LoginFieldNames, ", "))
		}
		want[n] = f
	}
	out := make([]Field, 0, len(want))
	for _, n := range LoginFieldNames {
		a, ok := want[n]
		if !ok {
			continue
		}
		f := LoginFields[n]
		f.Optional = f.Optional || a.Optional
		out = append(out, f)
	}
	return out, nil
}

// Primary is the field a bare {{secret:<id>}} means: the first secret field.
func Primary(s Secret) string {
	for _, f := range s.Fields {
		if f.Secret {
			return f.Name
		}
	}
	if len(s.Fields) > 0 {
		return s.Fields[0].Name
	}
	return ""
}

// ---------------- validation ----------------

var (
	digitsOnly = regexp.MustCompile(`[^0-9]`)
	expiryRe   = regexp.MustCompile(`^(0[1-9]|1[0-2])\s*/\s*(\d{2}|\d{4})$`)
	cvcRe      = regexp.MustCompile(`^\d{3,4}$`)
)

// Luhn reports whether a card number passes the Luhn check (spaces and dashes ignored).
func Luhn(number string) bool {
	d := digitsOnly.ReplaceAllString(number, "")
	if len(d) < 12 || len(d) > 19 {
		return false
	}
	sum, dbl := 0, false
	for i := len(d) - 1; i >= 0; i-- {
		n := int(d[i] - '0')
		if dbl {
			n *= 2
			if n > 9 {
				n -= 9
			}
		}
		sum += n
		dbl = !dbl
	}
	return sum%10 == 0
}

// ExpiryOK checks MM/YY or MM/YYYY and that the card hasn't expired before now's month.
func ExpiryOK(exp string, now time.Time) bool {
	m := expiryRe.FindStringSubmatch(strings.TrimSpace(exp))
	if m == nil {
		return false
	}
	var mon, yr int
	fmt.Sscan(m[1], &mon)
	fmt.Sscan(m[2], &yr)
	if yr < 100 {
		yr += 2000
	}
	return yr > now.Year() || (yr == now.Year() && mon >= int(now.Month()))
}

// Validate checks values against the form. It returns one plain message per bad field (empty = fine).
// Values are trimmed (a private key keeps its inner lines).
func Validate(kind string, fields []Field, values map[string]string, now time.Time) map[string]string {
	bad := map[string]string{}
	for _, f := range fields {
		val := strings.TrimSpace(values[f.Name])
		if val == "" {
			if !f.Optional {
				bad[f.Name] = f.Label + " is required."
			}
			continue
		}
		if len(val) > 16384 {
			bad[f.Name] = f.Label + " is too long."
			continue
		}
		switch {
		case kind == KindCard && f.Name == "number" && !Luhn(val):
			bad[f.Name] = "That card number doesn't look right."
		case kind == KindCard && f.Name == "expiry" && !ExpiryOK(val, now):
			if expiryRe.MatchString(val) {
				bad[f.Name] = "This card has expired."
			} else {
				bad[f.Name] = "Use MM/YY."
			}
		case kind == KindCard && f.Name == "cvc" && !cvcRe.MatchString(val):
			bad[f.Name] = "3 or 4 digits."
		case kind == KindSSH && f.Name == "private_key" && !strings.Contains(val, "PRIVATE KEY"):
			bad[f.Name] = "Paste the whole private key, BEGIN and END lines included."
		case f.Input == "url" && !(strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://") || !strings.Contains(val, "://")):
			bad[f.Name] = "Use an http or https address."
		case f.Input == "number" && digitsOnly.ReplaceAllString(val, "") != val:
			bad[f.Name] = "Digits only."
		}
	}
	return bad
}

// Preview is what anyone may see of a secret: never a whole secret value.
func Preview(kind string, fields []Field, values map[string]string) string {
	last4 := func(s string) string {
		s = strings.TrimSpace(s)
		if len(s) < 12 {
			return "••••"
		}
		return "•••• " + s[len(s)-4:]
	}
	switch kind {
	case KindAPIKey:
		return last4(values["key"])
	case KindLogin:
		for _, n := range []string{"username", "email", "phone"} {
			if v := strings.TrimSpace(values[n]); v != "" {
				return clip(v, 48)
			}
		}
		return fmt.Sprintf("%d fields", len(fields))
	case KindCard:
		d := digitsOnly.ReplaceAllString(values["number"], "")
		if len(d) >= 4 {
			return "•••• " + d[len(d)-4:]
		}
		return "••••"
	case KindOAuth:
		return clip(strings.TrimSpace(values["client_id"]), 24)
	case KindSSH:
		first := strings.SplitN(strings.TrimSpace(values["private_key"]), "\n", 2)[0]
		first = strings.Trim(first, "- ")
		return clip(strings.TrimSuffix(strings.TrimPrefix(first, "BEGIN "), " PRIVATE KEY")+" private key", 40)
	}
	for _, f := range fields {
		if !f.Secret && strings.TrimSpace(values[f.Name]) != "" {
			return clip(strings.TrimSpace(values[f.Name]), 32)
		}
	}
	return fmt.Sprintf("%d fields", len(fields))
}

// ---------------- saving ----------------

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// NewID makes an id from a title: "gitlab_access_token_3f9a".
func NewID(title string) string {
	s := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(title), "_"), "_")
	if len(s) > 24 {
		s = strings.TrimRight(s[:24], "_")
	}
	if s == "" {
		s = "secret"
	}
	b := make([]byte, 2)
	_, _ = rand.Read(b)
	return s + "_" + hex.EncodeToString(b)
}

var idRe = regexp.MustCompile(`^[a-z0-9_]{1,40}$`)

// Normalize tidies what an agent or the UI asked for. It fills Fields from the kind.
func Normalize(s Secret) (Secret, error) {
	s.Kind = strings.ToLower(strings.TrimSpace(s.Kind))
	switch s.Kind {
	case "apikey", "api", "token", "key", "access_token", "pat":
		s.Kind = KindAPIKey
	case "password", "credentials", "account":
		s.Kind = KindLogin
	case "credit_card", "payment", "creditcard":
		s.Kind = KindCard
	case "client_credentials", "oauth_client", "client":
		s.Kind = KindOAuth
	case "ssh", "private_key", "sshkey", "key_pair":
		s.Kind = KindSSH
	case "env", "custom_fields", "other":
		s.Kind = KindCustom
	}
	f, err := FieldsFor(s.Kind, s.Fields)
	if err != nil {
		return s, err
	}
	s.Fields = f
	s.Title = clip(oneLine(s.Title), 60)
	if s.Title == "" {
		return s, errors.New("a secret needs a short title, e.g. \"GitLab access token\"")
	}
	s.Purpose = clip(oneLine(s.Purpose), 140)
	s.Service = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s.Service), "-"), "-")
	if s.Scope != ScopePrivate {
		s.Scope = ScopeTeam
	}
	var hosts []string
	for _, h := range s.Hosts {
		h = strings.ToLower(strings.TrimSpace(h))
		h = strings.TrimPrefix(strings.TrimPrefix(h, "https://"), "http://")
		if i := strings.IndexAny(h, "/?#"); i >= 0 {
			h = h[:i]
		}
		h = strings.TrimPrefix(h, "*.")
		if h != "" && !contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	s.Hosts = hosts
	s.Allow = cleanAgents(s.Allow)
	return s, nil
}

func cleanAgents(l []string) []string {
	var out []string
	for _, a := range l {
		a = strings.TrimSpace(a)
		if (a == AgentArgus || strings.HasPrefix(a, "bot:")) && !contains(out, a) {
			out = append(out, a)
		}
	}
	return out
}

// Save stores values for spec. With spec.ID set to an existing secret, its values are replaced (a fresh
// form) and its title, purpose and access are kept unless spec changes them. It returns the metadata.
func (v *Vault) Save(spec Secret, values map[string]string) (Secret, map[string]string, error) {
	if v.locked() {
		return Secret{}, nil, ErrLocked
	}
	s, err := Normalize(spec)
	if err != nil {
		return Secret{}, nil, err
	}
	clean := map[string]string{}
	for _, f := range s.Fields {
		val := values[f.Name]
		if f.Multiline {
			val = strings.TrimSpace(strings.ReplaceAll(val, "\r\n", "\n")) + "\n"
		} else {
			val = strings.TrimSpace(val)
		}
		if s.Kind == KindCard && (f.Name == "number" || f.Name == "cvc") {
			val = digitsOnly.ReplaceAllString(val, "") // one form to fill and to scrub
		}
		if strings.TrimSpace(val) != "" {
			clean[f.Name] = val
		}
	}
	if bad := Validate(s.Kind, s.Fields, clean, time.Now()); len(bad) > 0 {
		return Secret{}, bad, errors.New("some fields need a look")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	now := time.Now().UnixMilli()
	idx := -1
	if s.ID != "" {
		for i := range l {
			if l[i].ID == s.ID {
				idx = i
			}
		}
		if idx < 0 && !idRe.MatchString(s.ID) {
			s.ID = ""
		}
	}
	if idx < 0 && s.ID == "" {
		// A new secret that repeats a saved one (same kind, site and account) updates it in place (dedupe.go).
		if i := v.repeatLocked(l, s, clean); i >= 0 {
			old := l[i]
			idx, s.ID, s.Title = i, old.ID, old.Title
			for _, h := range old.Hosts {
				if !contains(s.Hosts, h) {
					s.Hosts = append(s.Hosts, h)
				}
			}
			spec.Hosts = s.Hosts
			if s.Purpose == "" {
				s.Purpose = old.Purpose
			}
			spec.Scope, s.Scope = old.Scope, old.Scope
		}
	}
	if idx >= 0 {
		old := l[idx]
		s.Created, s.LastUsed, s.UsedBy, s.Uses = old.Created, old.LastUsed, old.UsedBy, old.Uses
		if spec.Purpose == "" {
			s.Purpose = old.Purpose
		}
		if spec.Service == "" {
			s.Service = old.Service
		}
		if spec.Hosts == nil {
			s.Hosts = old.Hosts
		}
		if spec.Allow == nil {
			s.Allow = old.Allow
		}
		if spec.Scope == "" {
			s.Scope = old.Scope
		}
		if spec.Extras == nil {
			s.Extras = old.Extras
		}
		if spec.From == "" {
			s.From = old.From
		}
	} else {
		if s.ID == "" {
			s.ID = NewID(s.Title)
		}
		s.Created = now
	}
	s.Updated = now
	s.Preview = Preview(s.Kind, s.Fields, clean)
	raw, _ := json.Marshal(clean)
	if _, err := v.kv.Set(AccountPrefix+s.ID, string(raw)); err != nil {
		return Secret{}, nil, fmt.Errorf("couldn't save to the keychain: %v", err)
	}
	if idx >= 0 {
		l[idx] = s
	} else {
		l = append(l, s)
	}
	if err := v.store(l); err != nil {
		return Secret{}, nil, err
	}
	if v.cache != nil {
		v.cache[s.ID] = clean
	}
	go v.changed()
	return s, nil, nil
}

// AddFields adds fields to a saved login (11 Dec 2026): a sign-in's next page asks for something the login doesn't
// hold yet (a phone number after the email), so the form asks only for that and the login keeps the rest. Fields the
// login already has are left as they are. It returns the metadata, or the bad fields.
func (v *Vault) AddFields(id string, add []Field, values map[string]string) (Secret, map[string]string, error) {
	if v.locked() {
		return Secret{}, nil, ErrLocked
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	idx := -1
	for i := range l {
		if l[i].ID == id {
			idx = i
		}
	}
	if idx < 0 {
		return Secret{}, nil, ErrNotFound
	}
	s := l[idx]
	if s.Kind != KindLogin {
		return Secret{}, nil, errors.New("only a login takes more fields")
	}
	have := map[string]bool{}
	for _, f := range s.Fields {
		have[f.Name] = true
	}
	merged := append([]Field{}, s.Fields...)
	var fresh []Field
	for _, f := range add {
		if !have[f.Name] {
			merged = append(merged, Field{Name: f.Name})
			fresh = append(fresh, f)
			have[f.Name] = true
		}
	}
	all, err := loginFields(merged)
	if err != nil {
		return Secret{}, nil, err
	}
	clean := map[string]string{}
	for k, val := range v.valuesLocked(id) {
		clean[k] = val
	}
	for _, f := range fresh {
		if val := strings.TrimSpace(values[f.Name]); val != "" {
			clean[f.Name] = val
		}
	}
	if bad := Validate(s.Kind, fresh, clean, time.Now()); len(bad) > 0 {
		return Secret{}, bad, errors.New("some fields need a look")
	}
	s.Fields = all
	s.Updated = time.Now().UnixMilli()
	s.Preview = Preview(s.Kind, s.Fields, clean)
	raw, _ := json.Marshal(clean)
	if _, err := v.kv.Set(AccountPrefix+s.ID, string(raw)); err != nil {
		return Secret{}, nil, fmt.Errorf("couldn't save to the keychain: %v", err)
	}
	l[idx] = s
	if err := v.store(l); err != nil {
		return Secret{}, nil, err
	}
	v.cache[s.ID] = clean
	go v.changed()
	return s, nil, nil
}

// Patch changes a secret's metadata. nil fields stay as they are.
type Patch struct {
	Title   *string   `json:"title,omitempty"`
	Purpose *string   `json:"purpose,omitempty"`
	Scope   *string   `json:"scope,omitempty"`
	Allow   *[]string `json:"allow,omitempty"`
	Hosts   *[]string `json:"hosts,omitempty"`
}

// Update applies p to the secret id.
func (v *Vault) Update(id string, p Patch) (Secret, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	for i := range l {
		if l[i].ID != id {
			continue
		}
		s := l[i]
		if p.Title != nil {
			t := clip(oneLine(*p.Title), 60)
			if t == "" {
				return s, errors.New("the title can't be empty")
			}
			s.Title = t
		}
		if p.Purpose != nil {
			s.Purpose = clip(oneLine(*p.Purpose), 140)
		}
		if p.Scope != nil {
			s.Scope = ScopeTeam
			if *p.Scope == ScopePrivate {
				s.Scope = ScopePrivate
			}
		}
		if p.Allow != nil {
			s.Allow = cleanAgents(*p.Allow)
		}
		if p.Hosts != nil {
			n, _ := Normalize(Secret{Kind: s.Kind, Title: s.Title, Fields: s.Fields, Hosts: *p.Hosts})
			s.Hosts = n.Hosts
		}
		s.Updated = time.Now().UnixMilli()
		l[i] = s
		if err := v.store(l); err != nil {
			return s, err
		}
		go v.changed()
		return s, nil
	}
	return Secret{}, ErrNotFound
}

// Delete removes a secret's values from the keychain and its metadata.
func (v *Vault) Delete(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	out := l[:0]
	found := false
	for _, s := range l {
		if s.ID == id {
			found = true
			continue
		}
		out = append(out, s)
	}
	if !found {
		return ErrNotFound
	}
	if err := v.kv.Delete(AccountPrefix + id); err != nil {
		return err
	}
	delete(v.cache, id)
	if err := v.store(out); err != nil {
		return err
	}
	go v.changed()
	return nil
}

// values reads a secret's values (cached in memory). Callers hold v.mu.
func (v *Vault) valuesLocked(id string) map[string]string {
	if v.cache == nil {
		v.cache = map[string]map[string]string{}
	}
	if m, ok := v.cache[id]; ok {
		return m
	}
	m := map[string]string{}
	_ = json.Unmarshal([]byte(v.kv.Get(AccountPrefix+id)), &m)
	v.cache[id] = m
	return m
}

// noteUse records who used a secret and when (at most once a minute per secret).
func (v *Vault) noteUse(ids []string, agent string) {
	if len(ids) == 0 {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	l := v.load()
	now := time.Now().UnixMilli()
	dirty := false
	for i := range l {
		if contains(ids, l[i].ID) {
			l[i].Uses++
			if now-l[i].LastUsed > 60_000 || l[i].UsedBy != agent {
				l[i].LastUsed, l[i].UsedBy = now, agent
				dirty = true
			}
		}
	}
	if dirty {
		_ = v.store(l)
	}
}

// ---------------- small helpers ----------------

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func contains(l []string, x string) bool {
	for _, v := range l {
		if v == x {
			return true
		}
	}
	return false
}
