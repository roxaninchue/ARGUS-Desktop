package main

import (
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/vault"
)

// On Google's sign-in the browser result steers to the Google connector and never lists a saved secret to
// type (Google refuses embedded sign-in); every other sign-in page still lists the secrets that may fit.
func TestSignInHintGoogle(t *testing.T) {
	list := []vault.Secret{
		{ID: "gmail_ab12", Kind: vault.KindOAuth, Title: "Gmail", Preview: "someone@gmail.com", Fields: []vault.Field{{Name: "client_id"}, {Name: "client_secret", Secret: true}}},
		{ID: "gl_login", Kind: vault.KindLogin, Title: "GitLab login", Hosts: []string{"gitlab.com"}, Fields: []vault.Field{{Name: "username"}, {Name: "password", Secret: true}}},
	}
	g := signInHint("https://accounts.google.com/v3/signin/identifier?continue=https://www.youtube.com/", list)
	for _, want := range []string{"don't type a Google password", "connector_tools", "group youtube", "suggest_connector", "connector google", "own browser"} {
		if !strings.Contains(g, want) {
			t.Fatalf("Google note lacks %q: %q", want, g)
		}
	}
	if strings.Contains(g, "gmail_ab12") || strings.Contains(g, "{{secret:") {
		t.Fatal("Google's sign-in must not offer a secret to type:", g)
	}
	gl := signInHint("https://gitlab.com/users/sign_in", list)
	if !strings.Contains(gl, "gl_login") || strings.Contains(gl, "suggest_connector") {
		t.Fatal("other sign-ins keep the saved-secret list:", gl)
	}
	if signInHint("https://www.youtube.com/", list) != "" {
		t.Fatal("not a sign-in page")
	}
}
