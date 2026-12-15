package vault

import "testing"

// The live case (11 Dec 2026): one GitLab account saved three times.
func TestSaveSameLoginUpdatesInPlace(t *testing.T) {
	v, _, _ := newVault(t)
	a, _, err := v.Save(Secret{Kind: KindLogin, Title: "GitLab sign-in", Hosts: []string{"gitlab.com"}},
		map[string]string{"username": "lena@example.org", "password": "first-pass-123"})
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := v.Save(Secret{Kind: KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}},
		map[string]string{"username": "Lena@example.org ", "password": "second-pass-456"})
	if err != nil {
		t.Fatal(err)
	}
	if b.ID != a.ID || b.Title != "GitLab sign-in" {
		t.Fatalf("second save should update %s in place, got %s %q", a.ID, b.ID, b.Title)
	}
	if n := len(v.List()); n != 1 {
		t.Fatalf("want 1 secret, have %d", n)
	}
	v.mu.Lock()
	got := v.valuesLocked(a.ID)["password"]
	v.mu.Unlock()
	if got != "second-pass-456" {
		t.Fatal("the newer password should win")
	}
	// A different account on the same site is a second login.
	if _, _, err := v.Save(Secret{Kind: KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}},
		map[string]string{"username": "other@example.org", "password": "x-pass-789"}); err != nil {
		t.Fatal(err)
	}
	if n := len(v.List()); n != 2 {
		t.Fatalf("want 2 secrets, have %d", n)
	}
}

func TestSameKeyValueIsOneSecret(t *testing.T) {
	v, _, _ := newVault(t)
	a, _, _ := v.Save(Secret{Kind: KindAPIKey, Title: "Cloudflare token", Service: "cloudflare"}, map[string]string{"key": "abcdef123456"})
	b, _, _ := v.Save(Secret{Kind: KindAPIKey, Title: "CF API token", Service: "cloudflare"}, map[string]string{"key": "abcdef123456"})
	if a.ID == "" || a.ID != b.ID || len(v.List()) != 1 {
		t.Fatalf("same key saved twice: %s %s (%d)", a.ID, b.ID, len(v.List()))
	}
}

func TestExisting(t *testing.T) {
	list := []Secret{
		{ID: "gitlab_sign_in_1", Kind: KindLogin, Title: "GitLab sign-in", Hosts: []string{"gitlab.com"}},
		{ID: "cf_1", Kind: KindAPIKey, Title: "Cloudflare API token", Service: "cloudflare"},
	}
	for _, c := range []struct {
		spec Secret
		want string
	}{
		{Secret{Kind: KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}}, "gitlab_sign_in_1"},
		{Secret{Kind: KindAPIKey, Title: "GitLab password", Purpose: "GitLab password for lena@example.org", Hosts: []string{"gitlab.com"}}, "gitlab_sign_in_1"},
		{Secret{Kind: KindLogin, Title: "GitLab login"}, "gitlab_sign_in_1"}, // no host: by brand
		{Secret{Kind: KindAPIKey, Title: "Cloudflare token", Service: "cloudflare"}, "cf_1"},
		{Secret{Kind: KindAPIKey, Title: "GitLab access token", Hosts: []string{"gitlab.com"}}, ""}, // a token is not the login
		{Secret{Kind: KindLogin, Title: "GitHub login", Hosts: []string{"github.com"}}, ""},
	} {
		got, ok := Existing(list, c.spec)
		if (c.want == "") == ok || got.ID != c.want {
			t.Errorf("%q: got %q (%v), want %q", c.spec.Title, got.ID, ok, c.want)
		}
	}
}
