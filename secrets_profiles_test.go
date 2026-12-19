package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// 2026-12-19: a sign-in in a browser profile none of the site's logins was used in asks which login to use there, or
// a new one; a login saved or typed in a profile is that profile's; throwaway profiles are never noted.
func TestLoginsAcrossProfiles(t *testing.T) {
	a, s, _ := pureToolApp(t, "autopilot")
	v := testVault(t)
	prof := ""
	pageProfileHook = func() (string, bool) { return prof, true }
	t.Cleanup(func() { pageProfileHook = nil })
	forms := 0
	captureEmit(t, func(ev string, d any) {
		if ev != "secret_form" {
			return
		}
		forms++
		f := d.(vault.Form)
		user := "kofi"
		if prof != "" {
			user = "kofi-" + prof
		}
		vals := map[string]string{}
		for _, x := range f.Fields {
			vals[x.Name] = map[string]string{"username": user, "password": "pw-TESTONLY-1", "url": "https://gitlab.com"}[x.Name]
		}
		go func() { time.Sleep(10 * time.Millisecond); a.SecretFormSubmit(f.ID, vals) }()
	})
	ctx := context.Background()
	ask := func(args map[string]any) string {
		return a.pureSecretRun(ctx, s, secretCall("1", "request_secret", args))
	}
	login := map[string]any{"type": "login", "title": "GitLab sign-in", "purpose": "x", "hosts": []string{"gitlab.com"}}
	get := func(id string) vault.Secret { x, _ := v.Get(id); return x }

	// Saved in the default profile.
	if r := ask(login); !strings.HasPrefix(r, "Saved GitLab sign-in") || !strings.Contains(r, "Used in browser profiles: default.") {
		t.Fatalf("default: %q", r)
	}
	home := v.List()[0].ID

	// A new profile with no login of its own: no form, the site's logins with their profiles.
	prof = "work"
	r := ask(login)
	if !strings.HasPrefix(r, `No form shown: gitlab.com has 1 login saved, none used in browser profile "work" yet:`) || !strings.Contains(r, "id "+home) ||
		!strings.Contains(r, "used in default") || !strings.Contains(r, "another true") || forms != 1 {
		t.Fatalf("work, first ask: forms=%d %q", forms, r)
	}
	// The user wants a new one for this profile.
	work := map[string]any{"type": "login", "title": "GitLab work", "purpose": "x", "hosts": []string{"gitlab.com"}, "another": true}
	if r := ask(work); !strings.HasPrefix(r, "Saved GitLab work") || len(v.List()) != 2 {
		t.Fatalf("another: %q", r)
	}
	workID := ""
	for _, x := range v.List() {
		if x.ID != home {
			workID = x.ID
		}
	}
	if p := get(workID).Profiles; strings.Join(p, ",") != "work" {
		t.Fatalf("the new login's profiles: %v", p)
	}
	// Next time in work, its own login is the one.
	if r := ask(login); !strings.HasPrefix(r, "No form shown: GitLab work") || !strings.Contains(r, workID) {
		t.Fatalf("work again: %q", r)
	}
	// In the default profile, the first login still is.
	prof = ""
	if r := ask(login); !strings.HasPrefix(r, "No form shown: GitLab sign-in") || !strings.Contains(r, home) {
		t.Fatalf("default again: %q", r)
	}

	// A third profile lists both; typing one there makes it that profile's too.
	prof = "personal"
	if r := ask(login); !strings.Contains(r, "has 2 logins saved") || !strings.Contains(r, home) || !strings.Contains(r, workID) || !strings.Contains(r, "used in work") {
		t.Fatalf("personal: %q", r)
	}
	a.noteTypedProfiles(ctx, `{"ref":3,"text":"{{secret:`+home+`.password}}"}`)
	if p := get(home).Profiles; strings.Join(p, ",") != "default,personal" {
		t.Fatalf("typed in personal: %v", p)
	}
	if r := ask(login); !strings.HasPrefix(r, "No form shown: GitLab sign-in") {
		t.Fatalf("personal after typing: %q", r)
	}

	// A throwaway profile notes nothing and asks nothing new.
	prof = "tmp-1a2b3c4d"
	a.noteTypedProfiles(ctx, `{"ref":3,"text":"{{secret:`+workID+`.password}}"}`)
	if p := get(workID).Profiles; strings.Join(p, ",") != "work" {
		t.Fatalf("a throwaway profile was noted: %v", p)
	}
	if r := ask(login); strings.Contains(r, "none used in browser profile") {
		t.Fatalf("a throwaway profile asked: %q", r)
	}
	if forms != 2 {
		t.Fatalf("forms=%d", forms)
	}
	for _, x := range []string{secretList(v.ListFor(vault.AgentArgus)), vault.SignInHint("https://gitlab.com/users/sign_in", v.List(), "update_secret")} {
		if !strings.Contains(x, "default, personal") || strings.Contains(x, "TESTONLY") {
			t.Fatalf("profiles aren't named: %q", x)
		}
	}
}
