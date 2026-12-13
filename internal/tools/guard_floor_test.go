package tools

import "testing"

// Argus_Loop.md Invariant 7: publishing asks first in Auto, and is on the floor Full access keeps.
func TestPublishingAsks(t *testing.T) {
	for _, c := range []string{"git push origin main", "git -C repo push", "npm publish", "cargo publish", "gh release create v1", "docker push me/app", "wrangler pages deploy public"} {
		if !risky(c) {
			t.Errorf("%q runs without asking in Auto", c)
		}
		if FloorReason(c) == "" {
			t.Errorf("%q isn't on the floor", c)
		}
	}
	for _, c := range []string{"git status", "git pull", "npm install", "rm -rf build"} {
		if FloorReason(c) != "" {
			t.Errorf("%q is on the floor", c)
		}
	}
}
