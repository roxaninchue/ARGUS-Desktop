package main

import (
	"strings"
	"testing"
)

func TestAppSecretCallFromProse(t *testing.T) {
	reply := "I need a Runcomputer account to sign up. Please give me a secure login form (email + password) for runcomputer.id – I'll use it to create the account. Use a secret of type login with host runcomputer.id."
	c, ok := appSecretCall(reply, "https://runcomputer.id/")
	if !ok || c.Function.Name != pureReqSecretName || !strings.Contains(c.Function.Arguments, `"type":"login"`) || !strings.Contains(c.Function.Arguments, `"from_page":true`) || !strings.Contains(c.Function.Arguments, "runcomputer.id") {
		t.Fatalf("%v %+v", ok, c.Function)
	}
	if c, ok := appSecretCall("Paste your API key here and I'll save it.", "https://openrouter.ai/keys"); !ok || !strings.Contains(c.Function.Arguments, `"type":"api_key"`) {
		t.Fatalf("api key: %v %s", ok, c.Function.Arguments)
	}
	for _, r := range []string{"Done, the gateway is live.", "Your password was never shown to me.", "I opened the login page."} {
		if _, ok := appSecretCall(r, "https://x.com/"); ok {
			t.Fatalf("no ask, but a form: %q", r)
		}
	}
}

func TestSigninVia(t *testing.T) {
	if v := signinVia([]string{"github", "Google", "twitter"}); strings.Join(v, ",") != "google,github,email" {
		t.Fatal(v)
	}
	if v := signinVia(nil); v != nil {
		t.Fatal(v)
	}
}
