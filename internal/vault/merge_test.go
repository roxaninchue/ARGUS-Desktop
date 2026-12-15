package vault

import (
	"strings"
	"testing"
	"time"
)

// 11 Dec 2026: a vault holding "GitLab sign-in" (login), "GitLab password" (api_key) and "GitLab login" (login)
// for one account ends up with one login.
func TestMergeDuplicates(t *testing.T) {
	v, kv, _ := newVault(t)
	put := func(s Secret, vals map[string]string) Secret {
		s, err := Normalize(s)
		if err != nil {
			t.Fatal(err)
		}
		s.Created = time.Now().UnixNano()
		s.Updated = s.Created
		l := v.load()
		l = append(l, s)
		raw := `{`
		i := 0
		for k, x := range vals {
			if i > 0 {
				raw += ","
			}
			raw += `"` + k + `":"` + x + `"`
			i++
		}
		kv.Set(AccountPrefix+s.ID, raw+`}`)
		v.store(l)
		return s
	}
	a := put(Secret{ID: "gitlab_sign_in", Kind: KindLogin, Title: "GitLab sign-in", Hosts: []string{"gitlab.com"}, Scope: "personal"}, map[string]string{"username": "lena@example.org", "password": "old-TESTONLY"})
	put(Secret{ID: "gitlab_password", Kind: KindAPIKey, Title: "GitLab password", Hosts: []string{"gitlab.com"}, Scope: "personal"}, map[string]string{"key": "new-TESTONLY"})
	put(Secret{ID: "gitlab_login", Kind: KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}, Scope: "personal"}, map[string]string{"username": "Lena@example.org", "password": "new-TESTONLY", "url": "https://gitlab.com"})
	put(Secret{ID: "gitlab_work", Kind: KindLogin, Title: "GitLab work", Hosts: []string{"gitlab.com"}, Scope: "personal"}, map[string]string{"username": "work@x.io", "password": "w"})
	put(Secret{ID: "cf1", Kind: KindAPIKey, Title: "Cloudflare token", Hosts: []string{"api.cloudflare.com"}, Scope: "personal"}, map[string]string{"key": "same"})
	put(Secret{ID: "cf2", Kind: KindAPIKey, Title: "Cloudflare API token", Hosts: []string{"api.cloudflare.com"}, Scope: "personal"}, map[string]string{"key": "same"})
	put(Secret{ID: "cf3", Kind: KindAPIKey, Title: "Cloudflare other", Hosts: []string{"api.cloudflare.com"}, Scope: "personal"}, map[string]string{"key": "different"})

	n, err := v.MergeDuplicates()
	if err != nil || n != 3 {
		t.Fatalf("merged %d %v", n, err)
	}
	var ids []string
	for _, s := range v.List() {
		ids = append(ids, s.ID)
	}
	if strings.Join(ids, ",") != "gitlab_sign_in,gitlab_work,cf1,cf3" {
		t.Fatalf("left %v", ids)
	}
	vals := v.valuesLocked(a.ID)
	if vals["password"] != "new-TESTONLY" || vals["url"] != "https://gitlab.com" || vals["username"] == "" {
		t.Fatal("merged login lost the newer values")
	}
	if kv.Get(AccountPrefix+"gitlab_login") != "" || kv.Get(AccountPrefix+"gitlab_password") != "" || kv.Get(AccountPrefix+"cf2") != "" {
		t.Fatal("a copy's values stayed in the keychain")
	}
	for _, s := range v.List() {
		if strings.Contains(s.Preview, "TESTONLY") {
			t.Fatal("a value reached the preview")
		}
	}
	if n, _ := v.MergeDuplicates(); n != 0 {
		t.Fatal("second run merged again")
	}
	v.Locked = func() bool { return true }
	if _, err := v.MergeDuplicates(); err != ErrLocked {
		t.Fatal("ran while locked")
	}
}
