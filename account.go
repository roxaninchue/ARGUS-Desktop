package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lacksonkapapahue/argus-desktop/internal/biolock"
	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	wr "github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloud"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/connect"
)

// Argus accounts and one-click connectors, through blaze-auth (cloud/ in this repo,
// a free Cloudflare Worker). The session token lives in the OS keychain; the signed-in
// user's name and email are cached in ~/.argus/desktop/account.json for the UI.

const sessionKey = "argus-account:session"

type cloudState struct {
	mu      sync.Mutex
	client  *cloud.Client
	sec     connect.Secrets
	prov    *cloud.Providers
	checked time.Time
	user    *cloud.User
	pending string // "google" | "github" while a browser sign-in runs
	cancel  context.CancelFunc
	online  bool
	lock    *biolock.Guard // 0.20.0: the session behind Windows Hello / Touch ID (nil in tests)
	vault   biolock.Vault
	code    *CodeSignIn // 0.26.1: a code sign-in waiting for approval
}

func accountFile() string { return filepath.Join(config.Dir(), "desktop", "account.json") }

func (a *App) startCloud() {
	dir := filepath.Join(config.Dir(), "desktop")
	guard, vault := newSessionStore() // every key passes through; the session goes through the lock
	a.cloud = &cloudState{client: cloud.New(cloud.BaseURL(dir)), sec: guard, lock: guard, vault: vault}
	if b, err := os.ReadFile(accountFile()); err == nil {
		var u cloud.User
		if json.Unmarshal(b, &u) == nil && u.ID != "" {
			a.cloud.user = &u
		}
	}
	a.conn.SetBroker(&broker{cs: a.cloud})
	// 0.34.0: apps from the gateway (argus-connect) run on this account's session.
	a.conn.SetHub(connect.HubBase(), func() string {
		if a.cloud == nil || (a.cloud.lock != nil && a.cloud.lock.Locked()) {
			return ""
		}
		tok, _ := a.cloud.sec.Get(sessionKey)
		return tok
	})
	go func() {
		a.cloud.refreshProviders(true)
		a.conn.SetBroker(&broker{cs: a.cloud}) // redraw with what the service offers
		a.checkSession()
		a.refreshHub()
		a.startKeySync()
		a.startCloudSync() // Settings › Account › Sync across devices (cloudsync_app.go)
	}()
}

// refreshProviders asks the service which sign-ins are switched on (cached 10 minutes).
func (cs *cloudState) refreshProviders(force bool) {
	cs.mu.Lock()
	if !force && time.Since(cs.checked) < 10*time.Minute {
		cs.mu.Unlock()
		return
	}
	cs.checked = time.Now()
	c := cs.client
	cs.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	p, err := c.Providers(ctx)
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if err != nil {
		cs.online = false
		return
	}
	cs.prov, cs.online = p, true
}

func (a *App) emitAccount() {
	if a.ctx != nil {
		st := a.AccountState()
		setTrayLock(st.Bio != nil && st.Bio.On && !st.Locked)
		wr.EventsEmit(a.ctx, "account", st)
	}
	go a.syncUserProfile() // the user picker's name and picture (users_app.go)
}

// checkSession confirms a saved session is still good (signed out elsewhere, deleted…).
func (a *App) checkSession() {
	if a.cloud.lock != nil && a.cloud.lock.Locked() {
		return // sealed until the user unlocks; an empty read here is not "signed out"
	}
	tok, _ := a.cloud.sec.Get(sessionKey)
	if tok == "" {
		if a.cloud.user != nil {
			a.setSession(nil)
		}
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	u, err := a.cloud.client.Me(ctx, tok)
	var ae *cloud.APIError
	switch {
	case err == nil:
		a.cloud.mu.Lock()
		a.cloud.user = u
		a.cloud.mu.Unlock()
		a.saveUser(u)
		a.emitAccount()
	case errors.As(err, &ae) && ae.Status == 401:
		a.setSession(nil)
	}
}

func (a *App) saveUser(u *cloud.User) {
	if u == nil {
		_ = os.Remove(accountFile())
		return
	}
	_ = os.MkdirAll(filepath.Dir(accountFile()), 0o700)
	b, _ := json.MarshalIndent(u, "", "  ")
	_ = os.WriteFile(accountFile(), b, 0o600)
}

// setSession keeps a new session (or clears it with nil) and tells the UI.
func (a *App) setSession(s *cloud.Session) error {
	cs := a.cloud
	if s == nil {
		_ = cs.sec.Delete(sessionKey)
		cs.mu.Lock()
		cs.user = nil
		cs.mu.Unlock()
		a.saveUser(nil)
		a.emitAccount()
		go a.refreshHub()
		return nil
	}
	if err := cs.sec.Set(sessionKey, s.Token); err != nil {
		return err
	}
	u := s.User
	cs.mu.Lock()
	cs.user = &u
	cs.mu.Unlock()
	a.saveUser(&u)
	a.emitAccount()
	go func() { _, _ = a.syncKeys(false) }() // bring this account's model keys here, and ours there
	go a.refreshHub()
	return nil
}

// ---------------- bound to the frontend ----------------

// AccountView is Settings › Account and the sign-in screen.
type AccountView struct {
	SignedIn bool            `json:"signed_in"`
	User     *cloud.User     `json:"user"`
	Login    map[string]bool `json:"login"` // email, google, github: switched on at the service
	Online   bool            `json:"online"`
	Pending  string          `json:"pending"`        // provider while its browser sign-in runs ("code" for a code sign-in)
	Code     *CodeSignIn     `json:"code,omitempty"` // 0.26.1: the code waiting for approval
	Service  string          `json:"service"`        // the Worker's base URL
	Locked   bool            `json:"locked"`         // 0.20.0: show the lock screen (Windows Hello / Touch ID)
	Bio      *BioView        `json:"bio,omitempty"`
}

func (a *App) AccountState() AccountView {
	a.waitReady()
	cs := a.cloud
	if cs == nil {
		return AccountView{}
	}
	go cs.refreshProviders(false)
	bio := a.bioView()
	cs.mu.Lock()
	defer cs.mu.Unlock()
	v := AccountView{Bio: bio, Locked: bio != nil && bio.Locked, User: cs.user, SignedIn: cs.user != nil, Online: cs.online, Pending: cs.pending, Code: cs.code, Service: cs.client.Base,
		Login: map[string]bool{"email": cs.online}}
	if cs.prov != nil {
		for k, on := range cs.prov.Login {
			v.Login[k] = on
		}
	}
	return v
}

// AccountResult answers a sign-in or sign-up.
type AccountResult struct {
	Error  string       `json:"error,omitempty"`
	State  *AccountView `json:"state,omitempty"`
	MFA    *MFAStep     `json:"mfa,omitempty"`    // the sign-in needs a second factor
	Verify *VerifyStep  `json:"verify,omitempty"` // the email needs confirming with a mailed code (blaze-auth 0.10.0)
	Sent   string       `json:"sent,omitempty"`   // a code was emailed to this (masked) address
}

// VerifyStep is the email-confirmation step of a sign-up, or of signing in to an account
// whose email isn't confirmed yet (blaze-auth 0.10.0). The code is already in the mail.
type VerifyStep struct {
	Token     string `json:"token"`
	EmailHint string `json:"email_hint"`
}

// verifyStep turns an email_unverified refusal into the confirmation step.
func verifyStep(err error) *VerifyStep {
	var ae *cloud.APIError
	if !errors.As(err, &ae) || ae.Code != "email_unverified" || ae.VerifyToken == "" {
		return nil
	}
	return &VerifyStep{Token: ae.VerifyToken, EmailHint: ae.EmailHint}
}

// AccountVerifyEmail confirms the email with the mailed code and signs in.
func (a *App) AccountVerifyEmail(token, code string) AccountResult {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if code == "" {
		return AccountResult{Error: "Enter the code."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := a.cloud.client.SignUpVerify(ctx, token, code)
	if err != nil {
		if m := a.mfaStep(err); m != nil {
			return AccountResult{MFA: m}
		}
		return AccountResult{Error: cloud.Message(err)}
	}
	if err := a.setSession(s); err != nil {
		return AccountResult{Error: err.Error()}
	}
	st := a.AccountState()
	return AccountResult{State: &st}
}

// AccountVerifyResend mails a new confirmation code.
func (a *App) AccountVerifyResend(token string) AccountResult {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := a.cloud.client.SignUpResend(ctx, token); err != nil {
		return AccountResult{Error: cloud.Message(err)}
	}
	return AccountResult{Sent: "sent"}
}

// MFAStep is the two-factor step of a sign-in (blaze-auth 0.9.1).
type MFAStep struct {
	Token     string   `json:"token"`
	Methods   []string `json:"methods"` // app, email, recovery
	EmailHint string   `json:"email_hint"`
	SentTo    string   `json:"sent_to,omitempty"` // emailed already (no authenticator app)
	SendError string   `json:"send_error,omitempty"`
}

func hasMethod(ms []string, m string) bool {
	for _, x := range ms {
		if x == m {
			return true
		}
	}
	return false
}

// mfaStep turns an mfa_required refusal into the two-factor step. Without an authenticator
// app the code is emailed straight away.
func (a *App) mfaStep(err error) *MFAStep {
	var ae *cloud.APIError
	if !errors.As(err, &ae) || ae.Code != "mfa_required" || ae.MFAToken == "" {
		return nil
	}
	st := &MFAStep{Token: ae.MFAToken, Methods: ae.Methods, EmailHint: ae.EmailHint}
	if len(st.Methods) == 0 {
		st.Methods = []string{"app"} // blaze-auth 0.9.0 sent no methods: app codes only
	}
	if !hasMethod(st.Methods, "app") && hasMethod(st.Methods, "email") {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if to, _, e := a.cloud.client.MFAEmail(ctx, st.Token); e != nil {
			st.SendError = cloud.Message(e)
		} else {
			st.SentTo = to
		}
	}
	return st
}

// AccountMFAVerify finishes a two-factor sign-in with an app, emailed or recovery code.
func (a *App) AccountMFAVerify(token, code string) AccountResult {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if code == "" {
		return AccountResult{Error: "Enter the code."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := a.cloud.client.MFAVerify(ctx, token, code)
	if err != nil {
		return AccountResult{Error: cloud.Message(err)}
	}
	if err := a.setSession(s); err != nil {
		return AccountResult{Error: err.Error()}
	}
	st := a.AccountState()
	return AccountResult{State: &st}
}

// AccountMFAEmail emails a sign-in code ("Email me a code instead", "Send a new code").
func (a *App) AccountMFAEmail(token string) AccountResult {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	to, _, err := a.cloud.client.MFAEmail(ctx, token)
	if err != nil {
		if errors.Is(err, cloud.ErrNotConfigured) {
			return AccountResult{Error: "Emailed codes aren't switched on yet. Use your authenticator app."}
		}
		return AccountResult{Error: cloud.Message(err)}
	}
	return AccountResult{Sent: to}
}

// AccountEmailCodesSend emails the code that switches emailed sign-in codes on or off.
func (a *App) AccountEmailCodesSend(on bool) AccountResult {
	tok, _ := a.cloud.sec.Get(sessionKey)
	if tok == "" {
		return AccountResult{Error: "You're signed out. Sign in again."}
	}
	purpose := "disable"
	if on {
		purpose = "enable"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	to, err := a.cloud.client.EmailCodesSend(ctx, tok, purpose)
	if err != nil {
		if errors.Is(err, cloud.ErrNotConfigured) {
			return AccountResult{Error: "Emailed codes aren't switched on at " + brand.NAME + " yet."}
		}
		return AccountResult{Error: cloud.Message(err)}
	}
	return AccountResult{Sent: to}
}

// AccountEmailCodesSet switches emailed sign-in codes on or off with the emailed code.
func (a *App) AccountEmailCodesSet(on bool, code string) AccountResult {
	tok, _ := a.cloud.sec.Get(sessionKey)
	if tok == "" {
		return AccountResult{Error: "You're signed out. Sign in again."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	u, err := a.cloud.client.EmailCodesSet(ctx, tok, on, strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	if err != nil {
		return AccountResult{Error: cloud.Message(err)}
	}
	a.cloud.mu.Lock()
	a.cloud.user = u
	a.cloud.mu.Unlock()
	a.saveUser(u)
	a.emitAccount()
	st := a.AccountState()
	return AccountResult{State: &st}
}

// AccountAvatar sets the profile picture from a data: URL the page made (already cropped to a
// 256 px square and compressed), or removes it when dataURL is "" (back to the letter avatar).
func (a *App) AccountAvatar(dataURL string) AccountResult {
	tok, _ := a.cloud.sec.Get(sessionKey)
	if tok == "" {
		return AccountResult{Error: "You're signed out. Sign in again."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var u *cloud.User
	var err error
	if dataURL == "" {
		u, err = a.cloud.client.AvatarDelete(ctx, tok)
	} else {
		ctype, data, ok := parseDataURL(dataURL)
		if !ok {
			return AccountResult{Error: "Use a PNG, JPEG or WebP picture."}
		}
		u, err = a.cloud.client.AvatarUpload(ctx, tok, ctype, data)
	}
	if err != nil {
		return AccountResult{Error: cloud.Message(err)}
	}
	a.cloud.mu.Lock()
	a.cloud.user = u
	a.cloud.mu.Unlock()
	a.saveUser(u)
	a.emitAccount()
	st := a.AccountState()
	return AccountResult{State: &st}
}

// parseDataURL splits "data:image/webp;base64,..." into its type and bytes.
func parseDataURL(s string) (string, []byte, bool) {
	head, b64, ok := strings.Cut(s, ",")
	if !ok || !strings.HasPrefix(head, "data:") || !strings.HasSuffix(head, ";base64") {
		return "", nil, false
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", nil, false
	}
	return strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64"), data, true
}

// AccountEmail signs in (mode "signin") or creates an account (mode "signup").
func (a *App) AccountEmail(mode, name, email, password string) AccountResult {
	email = strings.TrimSpace(email)
	if email == "" || password == "" {
		return AccountResult{Error: "Enter your email and password."}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var s *cloud.Session
	var err error
	if mode == "signup" {
		if len(password) < 8 {
			return AccountResult{Error: "Use a password of at least 8 characters."}
		}
		var r *cloud.SignUpResult
		r, err = a.cloud.client.SignUp(ctx, strings.TrimSpace(name), email, password)
		if err == nil && r.VerifyRequired {
			return AccountResult{Verify: &VerifyStep{Token: r.VerifyToken, EmailHint: r.EmailHint}}
		}
		if r != nil {
			s = &r.Session
		}
	} else {
		s, err = a.cloud.client.SignIn(ctx, email, password)
	}
	if err != nil {
		if m := a.mfaStep(err); m != nil {
			return AccountResult{MFA: m}
		}
		if v := verifyStep(err); v != nil {
			return AccountResult{Verify: v}
		}
		return AccountResult{Error: cloud.Message(err)}
	}
	if err := a.setSession(s); err != nil {
		return AccountResult{Error: err.Error()}
	}
	st := a.AccountState()
	return AccountResult{State: &st}
}

// AccountSignIn starts "Sign in with Google/GitHub" in the browser. The result
// arrives as an "account" event; "" means the browser is open.
func (a *App) AccountSignIn(provider string) string {
	if provider != "google" && provider != "github" {
		return brand.NAME + " can't sign in with " + provider + "."
	}
	cs := a.cloud
	cs.refreshProviders(false)
	cs.mu.Lock()
	if cs.prov == nil || !cs.prov.Login[provider] {
		cs.mu.Unlock()
		if !cs.online {
			return "Couldn't reach " + brand.NAME + "'s sign-in service. Check your internet connection."
		}
		return "Sign in with " + titleCase(provider) + " isn't switched on yet. Use your email instead."
	}
	if cs.cancel != nil {
		cs.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
	cs.cancel, cs.pending = cancel, provider
	cs.mu.Unlock()
	a.emitAccount()
	go func() {
		defer cancel()
		s, err := cs.client.SignInWith(ctx, provider, func(u string) { wr.BrowserOpenURL(a.ctx, u) })
		cs.mu.Lock()
		superseded := cs.pending != provider || ctx.Err() == context.Canceled
		if !superseded {
			cs.pending, cs.cancel = "", nil
		}
		cs.mu.Unlock()
		if superseded {
			return
		}
		if err == nil {
			err = a.setSession(s)
		}
		if m := a.mfaStep(err); m != nil {
			a.emitAccount()
			wr.EventsEmit(a.ctx, "account_mfa", m) // the sign-in page asks for the second factor
			a.showWindow()
			return
		}
		if err != nil {
			a.emitAccount()
			wr.EventsEmit(a.ctx, "toast", map[string]string{"text": cloud.Message(err), "kind": "error"})
			return
		}
		wr.EventsEmit(a.ctx, "toast", map[string]string{"text": "Signed in as " + s.User.Email, "kind": "ok"})
		a.showWindow()
	}()
	return ""
}

// CodeSignIn is a code sign-in waiting for approval (Settings and the sign-in screen show it).
type CodeSignIn struct {
	Code    string `json:"code"`    // ABCD-EFGH
	URL     string `json:"url"`     // the approval page
	Full    string `json:"full"`    // the page with the code filled in
	Expires int64  `json:"expires"` // unix seconds
	Error   string `json:"error,omitempty"`
}

// AccountSignInCode starts "Sign in with a code" (0.26.1): approve the code on any device or
// browser where you're signed in to Argus. No browser redirect to this computer, no keychain
// needed for the round trip. The result arrives as an "account" event, like the browser sign-in.
func (a *App) AccountSignInCode() CodeSignIn {
	cs := a.cloud
	cs.mu.Lock()
	if cs.cancel != nil {
		cs.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 11*time.Minute)
	cs.cancel, cs.pending = cancel, "code"
	cs.code = nil
	cs.mu.Unlock()
	client := brand.NAME + " Desktop"
	if h, err := os.Hostname(); err == nil && realHostname(h) {
		client += " on " + h
	}
	sctx, scancel := context.WithTimeout(ctx, 30*time.Second)
	d, err := cs.client.DeviceStart(sctx, client)
	scancel()
	if err != nil {
		cancel()
		cs.mu.Lock()
		cs.pending, cs.cancel = "", nil
		cs.mu.Unlock()
		a.emitAccount()
		return CodeSignIn{Error: cloud.Message(err)}
	}
	view := &CodeSignIn{Code: d.UserCode, URL: d.VerificationURI, Full: d.VerificationURIComplete, Expires: time.Now().Add(time.Duration(d.ExpiresIn) * time.Second).Unix()}
	cs.mu.Lock()
	cs.code = view
	cs.mu.Unlock()
	a.emitAccount()
	go func() {
		defer cancel()
		s, err := cs.client.DeviceWait(ctx, d, client)
		cs.mu.Lock()
		superseded := cs.pending != "code" || cs.code != view || ctx.Err() == context.Canceled
		if !superseded {
			cs.pending, cs.cancel, cs.code = "", nil, nil
		}
		cs.mu.Unlock()
		if superseded {
			return
		}
		if err == nil {
			err = a.setSession(s)
		}
		if err != nil {
			a.emitAccount()
			wr.EventsEmit(a.ctx, "toast", map[string]string{"text": "Code sign-in: " + cloud.Message(err), "kind": "error"})
			return
		}
		wr.EventsEmit(a.ctx, "toast", map[string]string{"text": "Signed in as " + s.User.Email, "kind": "ok"})
		a.showWindow()
	}()
	return *view
}

// AccountCancel stops a browser sign-in in progress.
func (a *App) AccountCancel() {
	cs := a.cloud
	cs.mu.Lock()
	if cs.cancel != nil {
		cs.cancel()
	}
	cs.cancel, cs.pending, cs.code = nil, "", nil
	cs.mu.Unlock()
	a.emitAccount()
}

// AccountSignOut ends the session here and at the service.
func (a *App) AccountSignOut() string {
	if tok, _ := a.cloud.sec.Get(sessionKey); tok != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		_ = a.cloud.client.Logout(ctx, tok) // best effort: offline still signs out here
		cancel()
	}
	_ = a.setSession(nil)
	return ""
}

// AccountDelete deletes the Argus account (connectors and keys on this computer stay).
func (a *App) AccountDelete() string {
	if err := a.approveSensitive("Delete your " + brand.NAME + " account"); err != nil {
		if m := a.bioMessage(err, "Not deleted"); m != "cancelled" {
			return m
		}
		return "Not deleted."
	}
	tok, _ := a.cloud.sec.Get(sessionKey)
	if tok == "" {
		_ = a.setSession(nil)
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := a.cloud.client.DeleteAccount(ctx, tok); err != nil {
		var ae *cloud.APIError
		if !(errors.As(err, &ae) && ae.Status == 401) {
			return cloud.Message(err)
		}
	}
	_ = a.setSession(nil)
	return ""
}

// ConnectorConnectManual connects through the user's own developer app or token.
func (a *App) ConnectorConnectManual(id string) connect.ConnectResult {
	return a.conn.ConnectManual(id)
}

func titleCase(s string) string {
	switch s {
	case "github":
		return "GitHub"
	case "google":
		return "Google"
	}
	return s
}

// ---------------- the connectors' broker ----------------

// broker adapts cloud.Client to connect.Broker.
type broker struct{ cs *cloudState }

func (b *broker) Known() bool {
	b.cs.mu.Lock()
	defer b.cs.mu.Unlock()
	return b.cs.online && b.cs.prov != nil
}

func (b *broker) Available(id string) bool {
	go b.cs.refreshProviders(false)
	b.cs.mu.Lock()
	defer b.cs.mu.Unlock()
	return b.cs.online && b.cs.prov != nil && b.cs.prov.Connectors[id]
}

func toToken(t *cloud.Tokens) *connect.Token {
	tok := &connect.Token{AccessToken: t.AccessToken, RefreshToken: t.RefreshToken, TokenType: t.TokenType, Scope: t.Scope}
	if t.ExpiresIn > 0 {
		tok.ExpiresAt = time.Now().Add(time.Duration(t.ExpiresIn) * time.Second).UnixMilli()
	}
	return tok
}

func (b *broker) Connect(ctx context.Context, id string, scopes []string, open func(string)) (*connect.Token, []string, string, error) {
	r, err := b.cs.client.Connect(ctx, id, scopes, open)
	if err != nil {
		if errors.Is(err, cloud.ErrNotConfigured) {
			go b.cs.refreshProviders(true)
		}
		return nil, nil, "", err
	}
	if r.Tokens == nil || r.Tokens.AccessToken == "" {
		return nil, nil, "", errors.New("the sign-in service sent no token back")
	}
	return toToken(r.Tokens), r.Scopes, r.Tokens.Account, nil
}

func (b *broker) Refresh(ctx context.Context, id, rt string) (*connect.Token, error) {
	t, err := b.cs.client.Refresh(ctx, id, rt)
	if err != nil {
		var un *cloud.Unreachable
		var ae *cloud.APIError
		switch {
		case errors.As(err, &un), errors.Is(err, cloud.ErrCancelled):
			return nil, connect.ErrBrokerUnreachable
		case errors.Is(err, cloud.ErrBadAnswer),
			errors.As(err, &ae) && (ae.Status >= 500 || ae.Status == 408 || ae.Status == 429):
			// The service is up but hiccuped (5xx, rate limit, a proxy page): keep the
			// connection; only a real refusal (invalid_grant, revoked) means Reconnect.
			return nil, fmt.Errorf("%w: %v", connect.ErrBrokerTemporary, err)
		}
		return nil, err
	}
	return toToken(t), nil
}

func (b *broker) Message(err error) string { return cloud.Message(err) }

// realHostname is a computer name worth showing on the approval page. Linux reports "(none)"
// when no name was set (the approval page said "Argus Desktop on (none)"), and some setups say
// localhost; those are left out.
func realHostname(h string) bool {
	switch strings.ToLower(strings.TrimSpace(h)) {
	case "", "(none)", "none", "localhost", "localhost.localdomain", "(unknown)", "unknown":
		return false
	}
	return true
}
