package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// Unreleased: request_secret builds a login's form from what the browser's page asks, and add_to asks only for the
// fields a saved login lacks. A page that asks only for a one-time code saves nothing.
func TestRequestSecretFromPageAndAddTo(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	v := testVault(t)
	page := signinPage{Fields: []string{"email"}, Page: "https://hark.example.com/login"}
	signinPageHook = func() signinPage { return page }
	t.Cleanup(func() { signinPageHook = nil })
	var asked [][]string
	captureEmit(t, func(ev string, d any) {
		if ev != "secret_form" {
			return
		}
		f := d.(vault.Form)
		var names []string
		vals := map[string]string{}
		for _, x := range f.Fields {
			names = append(names, x.Name)
			vals[x.Name] = map[string]string{"email": "finn@example.com", "phone": "+260971234567", "password": "pw-TESTONLY-123456", "username": "finn", "pin": "4321"}[x.Name]
		}
		asked = append(asked, names)
		go func() { time.Sleep(10 * time.Millisecond); a.SecretFormSubmit(f.ID, vals) }()
	})
	r := a.pureSecretRun(context.Background(), s, secretCall("1", "request_secret", map[string]any{"type": "login", "title": "Hark login", "purpose": "Signing in to Hark.", "from_page": true}))
	if !strings.HasPrefix(r, "Saved Hark login (login) as secret ") {
		t.Fatalf("%q", r)
	}
	id := v.List()[0].ID
	// The next page asks for a phone number and a password: only those are asked, and added to the login.
	page = signinPage{Fields: []string{"phone", "password"}, Page: "https://hark.example.com/login/2"}
	r = a.pureSecretRun(context.Background(), s, secretCall("2", "request_secret", map[string]any{"type": "login", "title": "Hark login", "purpose": "Signing in to Hark.", "from_page": true, "add_to": id}))
	if !strings.HasPrefix(r, "Saved Hark login (login) as secret "+id) || !strings.Contains(r, "phone") {
		t.Fatalf("%q", r)
	}
	if len(asked) != 2 || strings.Join(asked[0], ",") != "email" || strings.Join(asked[1], ",") != "phone,password" {
		t.Fatalf("forms asked %v", asked)
	}
	if strings.Contains(r, "TESTONLY") {
		t.Fatal("a value reached the result")
	}
	// Fields given by name work without the page.
	r = a.pureSecretRun(context.Background(), s, secretCall("3", "request_secret", map[string]any{"type": "login", "title": "Bank", "purpose": "x", "fields": []string{"username", "pin"}}))
	if !strings.HasPrefix(r, "Saved Bank") || strings.Join(asked[2], ",") != "username,pin" {
		t.Fatalf("%q %v", r, asked)
	}
	// A code-only page saves nothing.
	page = signinPage{Fields: []string{"otp"}, Page: "https://gitlab.com/users/sign_in"}
	r = a.pureSecretRun(context.Background(), s, secretCall("4", "request_secret", map[string]any{"type": "login", "title": "GitLab", "purpose": "x", "from_page": true}))
	if r != "Not saved: the browser's page (gitlab.com/users/sign_in) asks only for a one-time code, and codes aren't kept." {
		t.Fatalf("%q", r)
	}
	r = a.pureSecretRun(context.Background(), s, secretCall("5", "request_secret", map[string]any{"type": "api_key", "title": "K", "purpose": "x", "from_page": true}))
	if !strings.HasPrefix(r, "Not saved: from_page and add_to are for a login") {
		t.Fatalf("%q", r)
	}
}
