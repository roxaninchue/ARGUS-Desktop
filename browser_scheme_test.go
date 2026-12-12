package main

import "testing"

func TestBrowserColorSchemeDefaultsLight(t *testing.T) {
	for in, want := range map[string]string{"": "light", "junk": "light", "Dark": "dark", " auto ": "auto", "light": "light"} {
		t.Setenv("ARGUS_BROWSER_SCHEME", in)
		if got := browserColorScheme(); got != want {
			t.Fatalf("%q: %q, want %q", in, got, want)
		}
	}
}
