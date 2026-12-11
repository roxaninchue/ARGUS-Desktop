package vault

import (
	"strings"
	"testing"
)

func TestSignInMatches(t *testing.T) {
	list := []Secret{
		{ID: "google_oauth", Kind: KindOAuth, Title: "Google", Purpose: "Use when signing into google services", Preview: "someone@gmail.com"},
		{ID: "gitlab_login", Kind: KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}, Preview: "a@example.com"},
		{ID: "gmail_login", Kind: KindLogin, Title: "Mail", Preview: "x@gmail.com"},
		{ID: "google_key", Kind: KindAPIKey, Title: "Google API key"},
		{ID: "yt_login", Kind: KindLogin, Title: "Channel", Hosts: []string{"youtube.com"}},
		{ID: "ig", Kind: KindLogin, Title: "Instagram login", Hosts: []string{"instagram.com"}},
	}
	ids := func(l []Secret) map[string]bool {
		m := map[string]bool{}
		for _, s := range l {
			m[s.ID] = true
		}
		return m
	}
	g := ids(SignInMatches(list, "accounts.google.com"))
	for _, want := range []string{"google_oauth", "gmail_login"} {
		if !g[want] {
			t.Errorf("accounts.google.com: missing %s (got %v)", want, g)
		}
	}
	for _, no := range []string{"gitlab_login", "google_key", "ig", "yt_login"} {
		if g[no] {
			t.Errorf("accounts.google.com: %s should not match", no)
		}
	}
	if m := ids(SignInMatches(list, "gitlab.com")); !m["gitlab_login"] || len(m) != 1 {
		t.Errorf("gitlab.com: got %v", m)
	}
	if m := ids(SignInMatches(list, "www.youtube.com")); !m["yt_login"] || !m["google_oauth"] {
		t.Errorf("youtube.com: got %v", m)
	}
}

func TestIsSignInPage(t *testing.T) {
	for _, u := range []string{
		"https://accounts.google.com/v3/signin/identifier?continue=https://www.youtube.com/",
		"https://gitlab.com/users/sign_in",
		"https://www.instagram.com/accounts/login/",
		"https://github.com/login",
		"https://login.microsoftonline.com/common/oauth2",
	} {
		if !IsSignInPage(u) {
			t.Errorf("%s should be a sign-in page", u)
		}
	}
	for _, u := range []string{"https://www.youtube.com/", "https://example.com/blog/authors", "https://gitlab.com/explore"} {
		if IsSignInPage(u) {
			t.Errorf("%s should not be a sign-in page", u)
		}
	}
}

func TestRetypeToLogin(t *testing.T) {
	v, _, _ := newVault(t)
	s, _, err := v.Save(Secret{Kind: KindOAuth, Title: "Google", Purpose: "Use when signing into google services"},
		map[string]string{"client_id": "someone@gmail.com", "client_secret": "hunter22-secret"})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := v.Get(s.ID)
	n, err := v.Retype(s.ID, KindLogin, []string{"google.com", "youtube.com"})
	if err != nil {
		t.Fatal(err)
	}
	if n.ID != s.ID || n.Kind != KindLogin || n.Title != "Google" || n.Purpose != before.Purpose || n.Created != before.Created {
		t.Fatalf("metadata not kept: %+v", n)
	}
	if n.Preview != "someone@gmail.com" {
		t.Errorf("preview = %q", n.Preview)
	}
	if len(n.Hosts) != 2 || !HostAllowed(n.Hosts, "accounts.google.com") {
		t.Errorf("hosts = %v", n.Hosts)
	}
	if len(v.List()) != 1 {
		t.Errorf("retype made a second secret: %d", len(v.List()))
	}
	// the values moved: a browser_type fill on Google's page gets the email and the password
	f, err := v.Fill(Request{Agent: AgentArgus, Tool: "browser_type", Host: "accounts.google.com",
		Args: `{"ref":3,"text":"{{secret:` + s.ID + `.username}}|{{secret:` + s.ID + `.password}}"}`})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"ref":3,"text":"someone@gmail.com|hunter22-secret"}`; f.Args != want {
		t.Errorf("filled %s, want %s", f.Args, want)
	}
	// and the new login is found for the sign-in
	if m := SignInMatches(v.List(), "accounts.google.com"); len(m) != 1 || m[0].ID != s.ID {
		t.Errorf("matches = %v", m)
	}
	if _, err := v.Retype(s.ID, KindLogin, nil); err == nil {
		t.Error("retyping a login to a login should fail")
	}
	if _, err := v.Retype(s.ID, KindCard, nil); err == nil {
		t.Error("retyping to a card should fail")
	}
	if _, err := v.Retype("nope", KindLogin, nil); err != ErrNotFound {
		t.Errorf("missing id: %v", err)
	}
}

func TestRetypeUnmappable(t *testing.T) {
	v, _, _ := newVault(t)
	s, _, err := v.Save(Secret{Kind: KindAPIKey, Title: "Google key"}, map[string]string{"key": "abcdefghijklmnop"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v.Retype(s.ID, KindLogin, nil); err == nil {
		t.Fatal("an API key alone has no username; retype should fail")
	}
	if g, _ := v.Get(s.ID); g.Kind != KindAPIKey {
		t.Errorf("a failed retype changed the kind to %s", g.Kind)
	}
}

func TestSignInHint(t *testing.T) {
	list := []Secret{
		{ID: "google_ab12", Kind: KindOAuth, Title: "Google", Preview: "someone@gmail.com", Fields: []Field{{Name: "client_id"}, {Name: "client_secret", Secret: true}}},
		{ID: "gl_login", Kind: KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}, Fields: []Field{{Name: "username"}, {Name: "password", Secret: true}}},
	}
	h := SignInHint("https://accounts.google.com/v3/signin/identifier?continue=https://www.youtube.com/", list, "update_secret")
	for _, want := range []string{"google_ab12", "client_id, client_secret", "saved as oauth, not a login", "ask before typing it", "update_secret with type login"} {
		if !strings.Contains(h, want) {
			t.Errorf("hint lacks %q:\n%s", want, h)
		}
	}
	if strings.Contains(h, "gl_login") {
		t.Errorf("GitLab login offered on Google's page:\n%s", h)
	}
	g := SignInHint("https://gitlab.com/users/sign_in", list, "update_secret")
	if !strings.Contains(g, "gl_login") || strings.Contains(g, "not a login") || strings.Contains(g, "google_ab12") {
		t.Errorf("gitlab hint:\n%s", g)
	}
	if SignInHint("https://www.youtube.com/watch?v=x", list, "update_secret") != "" {
		t.Error("a page that isn't a sign-in got a hint")
	}
	if SignInHint("https://example.com/login", list, "update_secret") != "" {
		t.Error("a sign-in with no matching secret got a hint")
	}
}

func TestIsGoogleSignIn(t *testing.T) {
	for in, want := range map[string]bool{
		"https://accounts.google.com/v3/signin/identifier?continue=https%3A%2F%2Fwww.youtube.com": true,
		"https://accounts.google.com/ServiceLogin":                                                true,
		"https://accounts.youtube.com/accounts/SetSID":                                            true,
		"https://www.google.com/accounts/ServiceLogin":                                            true,
		"https://google.com/ServiceLogin?service=youtube":                                         true,
		"https://www.google.com/search?q=accounts":                                                false,
		"https://www.youtube.com/":                                                                false,
		"https://gitlab.com/users/sign_in":                                                        false,
		"https://accounts.google.com.evil.example/signin":                                         false,
		"https://evil.example/accounts.google.com/signin":                                         false,
		"javascript:accounts.google.com":                                                          false,
		"":                                                                                        false,
	} {
		if got := IsGoogleSignIn(in); got != want {
			t.Errorf("IsGoogleSignIn(%q) = %v, want %v", in, got, want)
		}
	}
}
