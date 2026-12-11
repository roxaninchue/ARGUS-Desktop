package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// 11 Dec 2026: asking again for a secret already saved shows no second form and saves no second copy; another
// page of the same sign-in adds to the saved login.
func TestRequestSecretNoDuplicates(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	v := testVault(t)
	forms := 0
	captureEmit(t, func(ev string, d any) {
		if ev != "secret_form" {
			return
		}
		forms++
		f := d.(vault.Form)
		vals := map[string]string{}
		for _, x := range f.Fields {
			vals[x.Name] = map[string]string{"username": "finn", "password": "pw-TESTONLY-1", "phone": "+260971234567", "url": "https://gitlab.com"}[x.Name]
		}
		if strings.Contains(f.Title, "work") {
			vals["username"] = "finn-work" // a different account
		}
		go func() { time.Sleep(10 * time.Millisecond); a.SecretFormSubmit(f.ID, vals) }()
	})
	ask := func(n string, args map[string]any) string {
		return a.pureSecretRun(context.Background(), s, secretCall(n, "request_secret", args))
	}
	r := ask("1", map[string]any{"type": "login", "title": "GitLab sign-in", "purpose": "x", "hosts": []string{"gitlab.com"}})
	if !strings.HasPrefix(r, "Saved GitLab sign-in") {
		t.Fatalf("%q", r)
	}
	id := v.List()[0].ID
	r = ask("2", map[string]any{"type": "login", "title": "GitLab login", "purpose": "x", "hosts": []string{"https://gitlab.com/users/sign_in"}})
	if !strings.HasPrefix(r, "No form shown: GitLab sign-in") || !strings.Contains(r, id) || forms != 1 || len(v.List()) != 1 {
		t.Fatalf("duplicate: forms=%d list=%d %q", forms, len(v.List()), r)
	}
	// Another page of the same sign-in asks for a phone: it's added to the saved login.
	signinPageHook = func() signinPage {
		return signinPage{Fields: []string{"phone"}, Page: "https://gitlab.com/users/sign_in/phone"}
	}
	t.Cleanup(func() { signinPageHook = nil })
	r = ask("3", map[string]any{"type": "login", "title": "GitLab", "purpose": "x", "from_page": true})
	if !strings.HasPrefix(r, "Saved GitLab sign-in (login) as secret "+id) || len(v.List()) != 1 || forms != 2 {
		t.Fatalf("not added: forms=%d list=%d %q", forms, len(v.List()), r)
	}
	// A second account on purpose.
	r = ask("4", map[string]any{"type": "login", "title": "GitLab work", "purpose": "x", "hosts": []string{"gitlab.com"}, "another": true})
	if !strings.HasPrefix(r, "Saved GitLab work") || len(v.List()) != 2 {
		t.Fatalf("another: %q", r)
	}
	if strings.Contains(r, "TESTONLY") {
		t.Fatal("a value reached the result")
	}
}
