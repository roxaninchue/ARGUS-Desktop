package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// Test values only. None of these is a real credential.
const acctTestPass = "hunter2-TESTONLY-xyz"

// acctPage fakes the page in front for one test.
func acctPage(t *testing.T, url, profile string, userHas bool) *string {
	t.Helper()
	u := url
	old := accountPageHook
	accountPageHook = func() (string, string, string, bool) { return "tab1", u, profile, userHas }
	t.Cleanup(func() { accountPageHook = old })
	return &u
}

func acctSeen(t *testing.T, seen *accountSeen) {
	t.Helper()
	old := accountEvalHook
	accountEvalHook = func(js string) (accountSeen, error) {
		if !strings.Contains(js, accountKey) {
			t.Fatal("watcher script without its key")
		}
		s := *seen
		*seen = accountSeen{URL: s.URL} // the page forgets once read
		return s, nil
	}
	t.Cleanup(func() { accountEvalHook = old })
}

func resetAccountWatch(t *testing.T) {
	t.Helper()
	oldCaps := accountCaps
	accountCaps = &vault.Captures{}
	accountWatch.Lock()
	accountWatch.lastURL, accountWatch.user, accountWatch.lastSent = map[string]string{}, map[string]accountUser{}, ""
	accountWatch.Unlock()
	t.Cleanup(func() { accountCaps = oldCaps; vaultForms = nil })
}

func seenSubmit(url, host, user, pass string) accountSeen {
	s := accountSeen{URL: url}
	s.R = &struct {
		U    string `json:"u"`
		P    string `json:"p"`
		Step string `json:"step"`
		Auto bool   `json:"auto"`
		Host string `json:"host"`
	}{U: user, P: pass, Step: "submit", Host: host}
	if pass == "" {
		s.R.Step = "user"
	}
	return s
}

func TestAccountCaptureOfferedQuietlyAndSaved(t *testing.T) {
	v := testVault(t)
	resetAccountWatch(t)
	var events []map[string]any
	captureEmit(t, func(ev string, d any) {
		if ev == "account_captures" {
			b, _ := json.Marshal(d)
			if strings.Contains(string(b), acctTestPass) {
				t.Fatal("the event carries the password")
			}
			var m map[string]any
			_ = json.Unmarshal(b, &m)
			events = append(events, m)
		}
	})
	a := &App{ctx: context.Background()}
	acctPage(t, "https://gitlab.com/users/sign_in", "tmp-1a2b3c4d", true)
	seen := seenSubmit("https://gitlab.com/users/sign_in", "gitlab.com", "finn", acctTestPass)
	acctSeen(t, &seen)
	a.accountStep(context.Background())
	caps := a.AccountCaptures("gitlab.com")
	if len(caps) != 1 || caps[0].Username != "finn" || caps[0].Profile != "tmp-1a2b3c4d" {
		t.Fatalf("captures: %+v", caps)
	}
	if len(events) == 0 {
		t.Fatal("no indicator event")
	}
	if len(v.List()) != 0 {
		t.Fatal("saved before the user clicked")
	}
	// The click opens the secure form with the password already held: nothing to re-type.
	r := a.AccountCaptureSave(caps[0].ID)
	if r.Form == nil || !r.Form.Captured || r.Form.Prefill["username"] != "finn" {
		t.Fatalf("click: %+v", r)
	}
	sr := a.SecretFormSubmit(r.Form.ID, map[string]string{"username": "finn", "2fa": "totp"})
	if !sr.OK || sr.Outcome != vault.SavedNew {
		t.Fatalf("submit: %+v", sr)
	}
	got, ok := v.FindAccount("gitlab.com", "finn")
	if !ok || got.Extras["2fa"] != "totp" || got.From != "browser:tmp-1a2b3c4d" {
		t.Fatalf("account: %+v", got)
	}
	// The throwaway profile going does not take the account with it.
	profileGone("tmp-1a2b3c4d")
	if _, ok := v.FindAccount("gitlab.com", "finn"); !ok {
		t.Fatal("account lost with the profile")
	}
}

func TestAccountTwoPageSignInAndSilentUpdate(t *testing.T) {
	v := testVault(t)
	resetAccountWatch(t)
	captureEmit(t, func(string, any) {})
	a := &App{ctx: context.Background()}
	v.SaveAccount(vault.AccountInput{Host: "accounts.example.com", Username: "finn@example.com", Password: "old-TEST-pass"}, vault.ModeAsk, "")
	acctPage(t, "https://accounts.example.com/signin", "", true)
	seen := seenSubmit("https://accounts.example.com/signin", "accounts.example.com", "finn@example.com", "")
	acctSeen(t, &seen)
	a.accountStep(context.Background()) // page one: the email
	seen = seenSubmit("https://accounts.example.com/signin/pw", "accounts.example.com", "", acctTestPass)
	a.accountStep(context.Background()) // page two: the password
	caps := a.AccountCaptures("")
	if len(caps) != 1 || caps[0].Username != "finn@example.com" || caps[0].Known != vault.KnownSame {
		t.Fatalf("captures: %+v", caps)
	}
	r := a.AccountCaptureSave(caps[0].ID)
	if r.Form != nil || r.Outcome != vault.SavedUpdated {
		t.Fatalf("same host and username must update without a form: %+v", r)
	}
	if _, p, _ := v.FillAccount(r.Account.ID, "accounts.example.com"); p != acctTestPass {
		t.Fatal("password not updated")
	}
}

func TestAccountWatchRefusals(t *testing.T) {
	v := testVault(t)
	resetAccountWatch(t)
	captureEmit(t, func(string, any) {})
	a := &App{ctx: context.Background()}
	cases := []struct {
		page, host string
		userHas    bool
	}{
		{"http://gitlab.com/login", "gitlab.com", true},   // not https
		{"https://gitlab.com/login", "evil.com", true},    // a frame of another site
		{"https://gitlab.com/login", "gitlab.com", false}, // Argus is driving
	}
	for _, c := range cases {
		acctPage(t, c.page, "", c.userHas)
		seen := seenSubmit(c.page, c.host, "finn", acctTestPass)
		acctSeen(t, &seen)
		a.accountStep(context.Background())
		if n := len(a.AccountCaptures("")); n != 0 {
			t.Fatalf("%+v offered %d", c, n)
		}
	}
	// A password the vault already holds (Argus or the user filled it from the vault) is not offered.
	v.SaveAccount(vault.AccountInput{Host: "gitlab.com", Username: "finn", Password: acctTestPass}, vault.ModeAsk, "")
	acctPage(t, "https://gitlab.com/login", "", true)
	seen := seenSubmit("https://gitlab.com/login", "gitlab.com", "finn", acctTestPass)
	acctSeen(t, &seen)
	a.accountStep(context.Background())
	if n := len(a.AccountCaptures("")); n != 0 {
		t.Fatalf("offered a known password")
	}
}

func TestOAuthReturn(t *testing.T) {
	for _, c := range []struct {
		prev, cur, host, provider string
	}{
		{"https://accounts.google.com/o/oauth2/v2/auth?client_id=x", "https://linear.app/auth/callback?code=1", "linear.app", "google"},
		{"https://github.com/login/oauth/authorize?client_id=x", "https://app.netlify.com/", "app.netlify.com", "github"},
		{"https://github.com/login?return_to=x", "https://github.com/", "", ""},    // still GitHub
		{"https://github.com/torvalds", "https://example.com/", "", ""},            // not a sign-in page
		{"https://accounts.google.com/signin", "https://www.youtube.com/", "", ""}, // Google's own
		{"https://accounts.google.com/signin", "http://insecure.example/", "", ""}, // not https
		{"https://login.microsoftonline.com/common/oauth2", "https://app.slack.com/", "app.slack.com", "microsoft"},
	} {
		h, p, ok := oauthReturn(c.prev, c.cur)
		if h != c.host || p != c.provider || ok != (c.host != "") {
			t.Errorf("oauthReturn(%q, %q) = %q %q %v", c.prev, c.cur, h, p, ok)
		}
	}
}

func TestAccountFillOnlyOwnHost(t *testing.T) {
	v := testVault(t)
	resetAccountWatch(t)
	a := &App{ctx: context.Background()}
	acc, _, _ := v.SaveAccount(vault.AccountInput{Host: "gitlab.com", Username: "finn", Password: acctTestPass}, vault.ModeAsk, "")
	var typed string
	old := accountFillHook
	accountFillHook = func(js string) error { typed = js; return nil }
	t.Cleanup(func() { accountFillHook = old })

	acctPage(t, "https://gitlab.com/users/sign_in", "", true)
	if msg := a.AccountFill(acc.ID); msg != "" || !strings.Contains(typed, acctTestPass) {
		t.Fatalf("fill: %q", msg)
	}
	typed = ""
	acctPage(t, "https://gitlab.com.evil.com/login", "", true)
	if msg := a.AccountFill(acc.ID); msg == "" || typed != "" {
		t.Fatal("filled another site")
	}
	acctPage(t, "http://gitlab.com/login", "", true)
	if msg := a.AccountFill(acc.ID); msg == "" || typed != "" {
		t.Fatal("filled an insecure page")
	}
	if got := a.AccountsForPage(); len(got) != 0 {
		// http page's host is still gitlab.com; listing is fine, filling is not
		_ = got
	}
}

func TestAccountImportFromExport(t *testing.T) {
	v := testVault(t)
	p := t.TempDir() + "/passwords.csv"
	if err := os.WriteFile(p, []byte("name,url,username,password\ngitlab,https://gitlab.com/,finn,"+acctTestPass+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := accountImportPick
	accountImportPick = func() string { return p }
	t.Cleanup(func() { accountImportPick = old })
	r := (&App{ctx: context.Background()}).AccountImport()
	if r.Error != "" || r.Added != 1 {
		t.Fatalf("import: %+v", r)
	}
	if a, ok := v.FindAccount("gitlab.com", "finn"); !ok || a.From != "import" {
		t.Fatalf("account: %+v", a)
	}
}
