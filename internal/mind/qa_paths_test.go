package mind

import "testing"

// QA 2026-12-10 (argus/qa-guards): memory refused every line with a long folder path as "an API key".
func TestQAPathIsNotAKey(t *testing.T) {
	for _, s := range []string{
		"Full backup at /tmp/TestDeleteLive2298971488/006/_snapshot_2026-12-10/",
		"Build output in /home/me/Projects/AppV2Build/dist",
	} {
		if c, _ := Sensitive(s); c != "" {
			t.Errorf("Sensitive(%q) = %s: a path is not a secret", s, c)
		}
	}
	for _, s := range []string{
		"key at /run/secrets/k9Xq2LmZ7vB4nR8tW1yH6pD3sF5gJ0aQeU",
		"token ghp_A1b2C3d4E5f6G7h8I9j0K1l2M3n4O5p6Q7r8",
	} {
		if c, _ := Sensitive(s); c == "" {
			t.Errorf("Sensitive(%q) = none: a key slipped through", s)
		}
	}
}
