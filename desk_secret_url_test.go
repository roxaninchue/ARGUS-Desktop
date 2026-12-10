package main

import "testing"

// QA 2026-12-10: the browser tool refuses file:// on key and password stores.
func TestDeskNormalizeURLRefusesSecretFiles(t *testing.T) {
	t.Setenv("HOME", "/home/qa")
	for _, u := range []string{"file:///home/qa/.ssh/id_rsa", "file:///home/qa/.ssh/", "file:///home/qa/.argus/keys/x", "file:///home/qa/.aws/credentials", "file:///home/qa/%2Essh/id_rsa"} {
		if _, err := deskNormalizeURL(u); err == nil {
			t.Errorf("%s opened", u)
		}
	}
	for _, u := range []string{"file:///home/qa/report.html", "https://example.com", "about:blank"} {
		if _, err := deskNormalizeURL(u); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
}
