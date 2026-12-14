package vault

// Captures (account-migration): a sign-in the browser saw the user make, waiting for the user to keep it.
//
// When the user submits a sign-in form in the built-in browser (typed, or filled by the browser's own password
// store), or finishes a "Sign in with Google/GitHub/…" round trip, the browser hands what it saw to Offer. Nothing is
// saved: the capture waits in this process's memory, and the browser shows a small key indicator. The user clicks
// it to keep the account (SaveCapture, or the secure form NewCaptureForm opens) or ignores it, and it is gone after
// CaptureTTL. A capture's password never leaves this package except into the keychain on save: List and every
// event carry only host, username and what the vault already holds for them.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// Capture kinds.
const (
	CapturePassword = "password" // a sign-in form was submitted with a password
	CaptureOAuth    = "oauth"    // a "Sign in with <provider>" round trip came back to the site
)

// What the vault already has for a capture's host and username.
const (
	KnownNone = ""     // nothing for this host: saving adds it
	KnownSame = "same" // this host and username are saved: saving updates the password, without asking
	KnownHost = "host" // the host has an account under another username: saving asks update or keep
)

// CaptureTTL is how long a capture waits for the user.
var CaptureTTL = 10 * time.Minute

// captureMax caps how many captures wait at once (the oldest goes).
const captureMax = 20

// Capture is a sign-in waiting to be kept. It never holds the password in a field that is marshalled.
type Capture struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Host       string `json:"host"`
	Username   string `json:"username,omitempty"`
	Provider   string `json:"provider,omitempty"`   // oauth: google, github, microsoft, apple…
	Profile    string `json:"profile,omitempty"`    // the browser profile it was seen in ("" = default, tmp-… = throwaway)
	Autofilled bool   `json:"autofilled,omitempty"` // the browser's own password store filled it (the user didn't type)
	Known      string `json:"known,omitempty"`
	At         int64  `json:"at"`

	password string
}

// Captures holds the waiting captures. The zero value is ready.
type Captures struct {
	mu sync.Mutex
	m  map[string]*Capture
}

func captureKey(c Capture) string {
	return c.Kind + "|" + c.Host + "|" + strings.ToLower(strings.TrimSpace(c.Username)) + "|" + c.Provider
}

func (cs *Captures) pruneLocked(now time.Time) {
	for id, c := range cs.m {
		if now.Sub(time.UnixMilli(c.At)) > CaptureTTL {
			c.password = ""
			delete(cs.m, id)
		}
	}
}

// Offer records a capture (a later one for the same host and username replaces it) and returns it as the UI may
// see it. ok is false when there is nothing to offer: no host, a password capture with no password, or a password
// the vault already holds for that host and username (the browser filled it from the vault, or it was kept before).
func (cs *Captures) Offer(v *Vault, c Capture, password string) (Capture, bool) {
	c.Host = AccountHost(c.Host)
	c.Username = clip(oneLine(c.Username), 120)
	c.Profile = clip(oneLine(c.Profile), 40)
	c.Provider = strings.ToLower(clip(oneLine(c.Provider), 20))
	if c.Host == "" {
		return Capture{}, false
	}
	switch c.Kind {
	case CapturePassword:
		if password == "" || len(password) > 4096 {
			return Capture{}, false
		}
		if v != nil && v.PasswordKnown(c.Host, c.Username, password) {
			return Capture{}, false
		}
	case CaptureOAuth:
		if c.Provider == "" {
			return Capture{}, false
		}
		password = ""
		if v != nil {
			for _, a := range v.Accounts(c.Host) {
				if a.Extras["via"] == c.Provider && (c.Username == "" || sameUser(a.Username, c.Username)) {
					return Capture{}, false // already kept
				}
			}
		}
	default:
		return Capture{}, false
	}
	if v != nil {
		c.Known = KnownNone
		for _, a := range v.Accounts(c.Host) {
			if a.Host != c.Host {
				continue
			}
			if c.Username != "" && sameUser(a.Username, c.Username) {
				c.Known = KnownSame
				break
			}
			c.Known = KnownHost
		}
	}
	now := accountNow()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if cs.m == nil {
		cs.m = map[string]*Capture{}
	}
	cs.pruneLocked(now)
	key := captureKey(c)
	for id, o := range cs.m {
		if captureKey(*o) == key {
			o.password = ""
			delete(cs.m, id)
		}
	}
	if len(cs.m) >= captureMax {
		var oldest *Capture
		for _, o := range cs.m {
			if oldest == nil || o.At < oldest.At {
				oldest = o
			}
		}
		oldest.password = ""
		delete(cs.m, oldest.ID)
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	c.ID = "cap_" + hex.EncodeToString(b)
	c.At = now.UnixMilli()
	c.password = password
	cp := c
	cs.m[c.ID] = &cp
	out := c
	out.password = ""
	return out, true
}

// List is the waiting captures, newest first, for host ("" = all). Never a password.
func (cs *Captures) List(host string) []Capture {
	host = AccountHost(host)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.pruneLocked(accountNow())
	out := []Capture{}
	for _, c := range cs.m {
		if host == "" || c.Host == host {
			x := *c
			x.password = ""
			out = append(out, x)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At > out[j].At })
	return out
}

// Get is one waiting capture, without its password.
func (cs *Captures) Get(id string) (Capture, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.pruneLocked(accountNow())
	c, ok := cs.m[id]
	if !ok {
		return Capture{}, false
	}
	x := *c
	x.password = ""
	return x, true
}

// Dismiss drops a capture (the user ignored it, or closed the indicator).
func (cs *Captures) Dismiss(id string) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if c, ok := cs.m[id]; ok {
		c.password = ""
		delete(cs.m, id)
	}
}

// Forget drops every capture seen in a browser profile (the profile was deleted). Saved accounts stay.
func (cs *Captures) Forget(profile string) int {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	n := 0
	for id, c := range cs.m {
		if c.Profile == profile {
			c.password = ""
			delete(cs.m, id)
			n++
		}
	}
	return n
}

func (cs *Captures) peek(id string) (Capture, string, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	cs.pruneLocked(accountNow())
	c, ok := cs.m[id]
	if !ok {
		return Capture{}, "", false
	}
	return *c, c.password, true
}

// ErrCaptureGone: the capture was saved, dismissed or timed out.
var ErrCaptureGone = errors.New("that sign-in is no longer waiting; sign in again to save it")

func captureFrom(c Capture) string {
	if c.Profile == "" {
		return "browser"
	}
	return "browser:" + c.Profile
}

// SaveCapture keeps a capture as an account (the user clicked the indicator, or answered the form). edit carries
// what the user changed or added in the form: "username", "password" (blank keeps the captured one), and extras.
// mode and target are SaveAccount's. The capture closes once saved or kept; a *HostTaken leaves it waiting.
func (cs *Captures) SaveCapture(v *Vault, id, mode, target string, edit map[string]string) (Account, string, error) {
	c, pass, ok := cs.peek(id)
	if !ok {
		return Account{}, "", ErrCaptureGone
	}
	in := AccountInput{Host: c.Host, Username: c.Username, Password: pass, From: captureFrom(c), Extras: map[string]string{}}
	if c.Kind == CaptureOAuth {
		in.Extras["via"] = c.Provider
	}
	for k, val := range edit {
		switch k {
		case "username":
			if strings.TrimSpace(val) != "" {
				in.Username = val
			}
		case "password":
			if strings.TrimSpace(val) != "" {
				in.Password = val
			}
		default:
			in.Extras[k] = val
		}
	}
	a, outcome, err := v.SaveAccount(in, mode, target)
	if err != nil {
		return a, outcome, err
	}
	cs.Dismiss(id)
	return a, outcome, nil
}

// NewCaptureForm is the secure form for keeping a capture: the username to check, the password already captured
// (left blank to keep it; nothing to re-type), the 2FA method and an account name. When the host already has an
// account under another username, Existing lists them and the card asks update, keep or save both.
func (fs *Forms) NewCaptureForm(cs *Captures, id string) (Form, error) {
	c, pass, ok := cs.peek(id)
	if !ok {
		return Form{}, ErrCaptureGone
	}
	fields := []Field{{Name: "username", Label: "Username or email", Input: "email", Optional: c.Kind == CaptureOAuth}}
	if c.Kind == CapturePassword {
		fields = append(fields, Field{Name: "password", Label: "Password", Secret: true, Optional: pass != "",
			Hint: "Captured from the page. Leave blank to keep it"})
	}
	fields = append(fields,
		Field{Name: "2fa", Label: "Two-step sign-in", Optional: true, Hint: strings.Join(TwoFAMethods, ", ")},
		Field{Name: "account", Label: "Account name", Optional: true, Hint: "work, personal…"})
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	title := c.Host + " account"
	purpose := "Keep your " + c.Host + " sign-in in Argus's vault, so it survives this browser profile"
	if c.Kind == CaptureOAuth {
		purpose = "Remember that you sign in to " + c.Host + " with " + titleWord(c.Provider)
	}
	f := Form{ID: "sf_" + hex.EncodeToString(b), Kind: KindLogin, Title: title, Purpose: purpose, Service: siteBrand(c.Host),
		Hosts: []string{c.Host}, Scope: ScopeTeam, Fields: fields, Capture: c.ID, Created: time.Now().UnixMilli(),
		Prefill: map[string]string{}, Captured: pass != ""}
	if c.Username != "" {
		f.Prefill["username"] = c.Username
	}
	if c.Known == KnownHost || c.Known == KnownSame {
		for _, a := range fs.V.Accounts(c.Host) {
			if a.Host == c.Host && !sameUser(a.Username, c.Username) {
				f.Existing = append(f.Existing, a)
			}
		}
	}
	return f, nil
}

func titleWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
