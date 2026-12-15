package cloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
)

// blaze-auth 0.10.0: sign-up answers 202 with a verify token instead of a session, and a
// password sign-in on an unverified account answers 403 email_unverified with one.
func TestSignUpVerifyFlow(t *testing.T) {
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]string
		_ = json.NewDecoder(r.Body).Decode(&b)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/auth/signup":
			w.WriteHeader(202)
			w.Write([]byte(`{"verify_required":true,"verify_token":"vt1","email_hint":"f**n@example.com"}`))
		case "/v1/auth/login":
			w.WriteHeader(403)
			w.Write([]byte(`{"error":"email_unverified","verify_token":"vt2","email_hint":"f**n@example.com"}`))
		case "/v1/auth/signup/verify":
			if b["verify_token"] != "vt1" || b["code"] != "123456" {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"invalid_code","tries_left":4}`))
				return
			}
			w.Write([]byte(`{"token":"sess","user":{"id":"u1","email":"kofi@example.com"}}`))
		case "/v1/auth/signup/resend":
			w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(404)
		}
	})
	ctx := context.Background()
	r, err := c.SignUp(ctx, "", "kofi@example.com", "password1")
	if err != nil || !r.VerifyRequired || r.VerifyToken != "vt1" || r.Token != "" {
		t.Fatalf("signup: %+v %v", r, err)
	}
	_, err = c.SignIn(ctx, "kofi@example.com", "password1")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "email_unverified" || ae.VerifyToken != "vt2" {
		t.Fatalf("login: %#v", err)
	}
	if _, err := c.SignUpVerify(ctx, "vt1", "000000"); !strings.Contains(Message(err), "4 tries left") {
		t.Fatalf("wrong code: %v", Message(err))
	}
	s, err := c.SignUpVerify(ctx, "vt1", "123456")
	if err != nil || s.Token != "sess" {
		t.Fatalf("verify: %+v %v", s, err)
	}
	if err := c.SignUpResend(ctx, "vt1"); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"verify_expired", "disposable_email", "account_locked", "email_unverified"} {
		if m := Message(&APIError{Status: 400, Code: code}); strings.HasPrefix(m, "Sign-in failed") {
			t.Fatalf("%s has no sentence: %q", code, m)
		}
	}
}
