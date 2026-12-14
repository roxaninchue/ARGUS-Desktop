package vault

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccountHost(t *testing.T) {
	for in, want := range map[string]string{
		"https://www.GitLab.com/users/sign_in": "gitlab.com",
		"gitlab.com":                           "gitlab.com",
		"http://localhost:8080/login":          "localhost",
		"accounts.google.com.":                 "accounts.google.com",
		"":                                     "",
		"not a host":                           "",
	} {
		if got := AccountHost(in); got != want {
			t.Errorf("AccountHost(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]bool{
		"https://gitlab.com/x": true, "http://gitlab.com/x": false, "http://127.0.0.1:3000/": true,
		"http://localhost/": true, "file:///etc/passwd": false, "javascript:alert(1)": false,
	} {
		if got := SecureOrigin(in); got != want {
			t.Errorf("SecureOrigin(%q) = %v", in, got)
		}
	}
}

func TestSaveAccountNewAndFormat(t *testing.T) {
	v, kv, dir := newVault(t)
	a, outcome, err := v.SaveAccount(AccountInput{Host: "https://www.gitlab.com/users/sign_in", Username: "finn@example.com",
		Password: fakePass, Extras: map[string]string{"2FA": "TOTP", "account_name": "work", "password": "nope"}, From: "browser:tmp-1a2b3c4d"}, ModeAsk, "")
	if err != nil || outcome != SavedNew {
		t.Fatalf("save: %v %q", err, outcome)
	}
	if a.Host != "gitlab.com" || a.Username != "finn@example.com" || !a.HasPass || a.SavedAt == 0 || a.UpdatedAt == 0 {
		t.Fatalf("account: %+v", a)
	}
	if a.Extras["2fa"] != "totp" || a.Extras["account"] != "work" || a.Extras["password"] != "" || len(a.Extras) != 2 {
		t.Fatalf("extras: %+v", a.Extras)
	}
	// The password is in the keychain only; the metadata file never holds it.
	b, _ := os.ReadFile(filepath.Join(dir, "secrets.json"))
	if strings.Contains(string(b), fakePass) {
		t.Fatal("password in metadata")
	}
	var vals map[string]string
	_ = json.Unmarshal([]byte(kv.Get(AccountPrefix+a.ID)), &vals)
	if vals["password"] != fakePass || vals["username"] != "finn@example.com" {
		t.Fatalf("keychain: %v", vals)
	}
	// The Account never marshals a password.
	j, _ := json.Marshal(a)
	if strings.Contains(string(j), fakePass) {
		t.Fatal("password in Account json")
	}
	for _, k := range []string{`"host"`, `"username"`, `"extras"`, `"saved_at"`, `"updated_at"`} {
		if !strings.Contains(string(j), k) {
			t.Errorf("Account json lacks %s: %s", k, j)
		}
	}
}

func TestSaveAccountSameUserUpdatesSilently(t *testing.T) {
	v, kv, _ := newVault(t)
	a1, _, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "Finn@Example.com", Password: "old-pass-TEST", Extras: map[string]string{"2fa": "sms"}}, ModeAsk, "")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
	a2, outcome, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "finn@example.com", Password: "new-pass-TEST", Extras: map[string]string{"account": "work"}}, ModeAsk, "")
	if err != nil || outcome != SavedUpdated {
		t.Fatalf("update: %v %q", err, outcome)
	}
	if a2.ID != a1.ID || a2.SavedAt != a1.SavedAt || a2.UpdatedAt <= a1.UpdatedAt {
		t.Fatalf("not updated in place: %+v vs %+v", a1, a2)
	}
	if a2.Extras["2fa"] != "sms" || a2.Extras["account"] != "work" {
		t.Fatalf("extras not merged: %+v", a2.Extras)
	}
	var vals map[string]string
	_ = json.Unmarshal([]byte(kv.Get(AccountPrefix+a1.ID)), &vals)
	if vals["password"] != "new-pass-TEST" {
		t.Fatal("password not replaced")
	}
	if n := len(v.Accounts("gitlab.com")); n != 1 {
		t.Fatalf("%d accounts", n)
	}
}

func TestSaveAccountOtherUserAsks(t *testing.T) {
	v, kv, _ := newVault(t)
	old, _, _ := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "alice", Password: "alice-pass-TEST"}, ModeAsk, "")
	_, _, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "bob", Password: "bob-pass-TEST"}, ModeAsk, "")
	var taken *HostTaken
	if !errors.As(err, &taken) || len(taken.Existing) != 1 || taken.Existing[0].Username != "alice" {
		t.Fatalf("want HostTaken, got %v", err)
	}
	if kept, outcome, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "bob", Password: "bob-pass-TEST"}, ModeKeep, ""); err != nil || outcome != SavedKept || kept.ID != old.ID {
		t.Fatalf("keep: %v %q", err, outcome)
	}
	if u, _, _ := v.FillAccount(old.ID, "gitlab.com"); u != "alice" {
		t.Fatal("keep changed the account")
	}
	up, outcome, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "bob", Password: "bob-pass-TEST"}, ModeUpdate, "")
	if err != nil || outcome != SavedUpdated || up.ID != old.ID || up.Username != "bob" {
		t.Fatalf("update: %v %q %+v", err, outcome, up)
	}
	var vals map[string]string
	_ = json.Unmarshal([]byte(kv.Get(AccountPrefix+old.ID)), &vals)
	if vals["password"] != "bob-pass-TEST" {
		t.Fatal("update kept the old password")
	}
	if _, outcome, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "carol", Password: "carol-pass-TEST"}, ModeAdd, ""); err != nil || outcome != SavedNew {
		t.Fatalf("add: %v %q", err, outcome)
	}
	if n := len(v.Accounts("gitlab.com")); n != 2 {
		t.Fatalf("%d accounts after add", n)
	}
	// Two accounts now: update needs to know which.
	if _, _, err := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "dave", Password: "x-TEST-123"}, ModeUpdate, ""); !errors.As(err, &taken) {
		t.Fatalf("ambiguous update: %v", err)
	}
}

func TestFillAccountHostCheck(t *testing.T) {
	v, _, _ := newVault(t)
	a, _, _ := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "finn", Password: fakePass}, ModeAsk, "")
	if u, p, err := v.FillAccount(a.ID, "gitlab.com"); err != nil || u != "finn" || p != fakePass {
		t.Fatalf("fill: %v", err)
	}
	if _, _, err := v.FillAccount(a.ID, "about.gitlab.com"); err != nil {
		t.Fatalf("subdomain: %v", err)
	}
	for _, h := range []string{"evil.com", "gitlab.com.evil.com", "notgitlab.com", ""} {
		if _, p, err := v.FillAccount(a.ID, h); err == nil || p != "" {
			t.Errorf("filled on %q", h)
		}
	}
	// An API key is never an account to fill.
	k := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "GitLab token", Hosts: []string{"gitlab.com"}}, map[string]string{"key": fakeToken})
	if _, _, err := v.FillAccount(k.ID, "gitlab.com"); err == nil {
		t.Fatal("filled an api key")
	}
	v.Locked = func() bool { return true }
	if _, _, err := v.FillAccount(a.ID, "gitlab.com"); err != ErrLocked {
		t.Fatalf("locked: %v", err)
	}
}

func TestAccountsSurviveOtherSaves(t *testing.T) {
	v, _, _ := newVault(t)
	a, _, _ := v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "finn", Password: fakePass, Extras: map[string]string{"2fa": "totp"}, From: "browser:tmp-0000beef"}, ModeAsk, "")
	// A fresh value through the ordinary replace form keeps the extras and where it came from.
	mustSave(t, v, Secret{ID: a.ID, Kind: KindLogin, Title: "gitlab.com", Fields: []Field{{Name: "username"}, {Name: "password"}}}, map[string]string{"username": "finn", "password": "another-TEST-1"})
	got, ok := v.FindAccount("gitlab.com", "FINN")
	if !ok || got.Extras["2fa"] != "totp" || got.From != "browser:tmp-0000beef" {
		t.Fatalf("lost extras: %+v", got)
	}
}

func TestCapturesOfferAndSave(t *testing.T) {
	v, _, _ := newVault(t)
	var cs Captures
	c, ok := cs.Offer(v, Capture{Kind: CapturePassword, Host: "https://gitlab.com/users/sign_in", Username: "finn", Profile: "tmp-1a2b3c4d"}, fakePass)
	if !ok || c.Known != KnownNone || c.Host != "gitlab.com" {
		t.Fatalf("offer: %+v %v", c, ok)
	}
	j, _ := json.Marshal(cs.List(""))
	if strings.Contains(string(j), fakePass) {
		t.Fatal("capture list leaks the password")
	}
	a, outcome, err := cs.SaveCapture(v, c.ID, ModeAsk, "", nil)
	if err != nil || outcome != SavedNew || a.From != "browser:tmp-1a2b3c4d" {
		t.Fatalf("save: %v %q %+v", err, outcome, a)
	}
	if len(cs.List("")) != 0 {
		t.Fatal("capture still waiting after save")
	}
	// The vault now holds it: the same password seen again (autofilled from the vault) is not offered.
	if _, ok := cs.Offer(v, Capture{Kind: CapturePassword, Host: "gitlab.com", Username: "finn"}, fakePass); ok {
		t.Fatal("offered a password the vault holds")
	}
	// A new password for the same account is offered as "same" and saves without asking.
	c2, ok := cs.Offer(v, Capture{Kind: CapturePassword, Host: "gitlab.com", Username: "finn"}, "changed-TEST-pass")
	if !ok || c2.Known != KnownSame {
		t.Fatalf("offer same: %+v", c2)
	}
	if _, outcome, err := cs.SaveCapture(v, c2.ID, ModeAsk, "", nil); err != nil || outcome != SavedUpdated {
		t.Fatalf("silent update: %v %q", err, outcome)
	}
	// Another username on the host asks.
	c3, _ := cs.Offer(v, Capture{Kind: CapturePassword, Host: "gitlab.com", Username: "work-finn"}, "work-TEST-pass")
	if c3.Known != KnownHost {
		t.Fatalf("known: %q", c3.Known)
	}
	var taken *HostTaken
	if _, _, err := cs.SaveCapture(v, c3.ID, ModeAsk, "", nil); !errors.As(err, &taken) {
		t.Fatalf("want HostTaken, got %v", err)
	}
	if len(cs.List("gitlab.com")) != 1 {
		t.Fatal("a capture that asks must keep waiting")
	}
	// Deleting the profile drops its waiting captures, never the saved account.
	cs.Offer(v, Capture{Kind: CapturePassword, Host: "example.com", Username: "x", Profile: "tmp-1a2b3c4d"}, "zzz-TEST-123")
	if n := cs.Forget("tmp-1a2b3c4d"); n != 1 {
		t.Fatalf("forget dropped %d", n)
	}
	if _, ok := v.FindAccount("gitlab.com", "finn"); !ok {
		t.Fatal("account lost with the profile")
	}
}

func TestCaptureTTLAndOAuth(t *testing.T) {
	v, _, _ := newVault(t)
	var cs Captures
	now := time.Now()
	accountNow = func() time.Time { return now }
	defer func() { accountNow = time.Now }()
	c, _ := cs.Offer(v, Capture{Kind: CapturePassword, Host: "gitlab.com", Username: "finn"}, fakePass)
	now = now.Add(CaptureTTL + time.Second)
	if _, _, err := cs.SaveCapture(v, c.ID, ModeAsk, "", nil); err != ErrCaptureGone {
		t.Fatalf("expired: %v", err)
	}
	if _, ok := cs.Offer(v, Capture{Kind: CaptureOAuth, Host: "linear.app"}, ""); ok {
		t.Fatal("oauth with no provider")
	}
	o, ok := cs.Offer(v, Capture{Kind: CaptureOAuth, Host: "linear.app", Provider: "Google"}, "ignored")
	if !ok {
		t.Fatal("oauth not offered")
	}
	a, _, err := cs.SaveCapture(v, o.ID, ModeAsk, "", map[string]string{"username": "finn@gmail.com"})
	if err != nil || a.Extras["via"] != "google" || a.HasPass {
		t.Fatalf("oauth save: %v %+v", err, a)
	}
	if _, ok := cs.Offer(v, Capture{Kind: CaptureOAuth, Host: "linear.app", Provider: "google"}, ""); ok {
		t.Fatal("oauth offered again after it was kept")
	}
}

func TestCaptureFormNeverAsksToRetype(t *testing.T) {
	v, _, _ := newVault(t)
	cs := &Captures{}
	fs := &Forms{V: v, C: cs}
	v.SaveAccount(AccountInput{Host: "gitlab.com", Username: "alice", Password: "a-TEST-pass"}, ModeAsk, "")
	c, _ := cs.Offer(v, Capture{Kind: CapturePassword, Host: "gitlab.com", Username: "bob"}, fakePass)
	f, err := fs.NewCaptureForm(cs, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !f.Captured || f.Prefill["username"] != "bob" || len(f.Existing) != 1 {
		t.Fatalf("form: %+v", f)
	}
	for _, fl := range f.Fields {
		if fl.Name == "password" && !fl.Optional {
			t.Fatal("captured password must not be required again")
		}
	}
	j, _ := json.Marshal(f)
	if strings.Contains(string(j), fakePass) {
		t.Fatal("form leaks the password")
	}
	fs.Open(f)
	r := fs.Submit(f.ID, map[string]string{"username": "bob", "password": "", "2fa": "totp"})
	if r.OK || len(r.Existing) != 1 {
		t.Fatalf("want the update/keep question, got %+v", r)
	}
	r = fs.Submit(f.ID, map[string]string{"username": "bob", "2fa": "totp", "_mode": ModeAdd})
	if !r.OK || r.Outcome != SavedNew {
		t.Fatalf("submit: %+v", r)
	}
	got, ok := v.FindAccount("gitlab.com", "bob")
	if !ok || got.Extras["2fa"] != "totp" {
		t.Fatalf("saved: %+v", got)
	}
	if _, p, _ := v.FillAccount(got.ID, "gitlab.com"); p != fakePass {
		t.Fatal("captured password not saved")
	}
}
