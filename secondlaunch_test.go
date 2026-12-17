package main

import "testing"

// 2026-12-09: "Sometimes my argus app pulls me to itself and ovelays over the app I'm currently using".
func TestSecondLaunchOnlyShowsForTheUser(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{nil, "main"},                  // the launcher, the dock
		{[]string{"--orb"}, "main"},    // the old quick-ask flag brings the full window
		{[]string{"--from-argus"}, ""}, // a command Argus ran itself (main adds the flag when ARGUS=1)
		{[]string{"--orb", "--from-argus"}, ""},
		{[]string{"--background"}, ""}, // a login item starting it hidden
		{[]string{"--hidden"}, ""},
		{[]string{"--version"}, ""},
		{[]string{"-v"}, ""},
		{[]string{"/home/kofi/notes.txt"}, "main"}, // anything else the user opened stays as it was
	}
	for _, c := range cases {
		if got := secondShows(c.args); got != c.want {
			t.Errorf("secondShows(%q) = %q, want %q", c.args, got, c.want)
		}
	}
}

func TestParseFlagsFromArgusAndVersion(t *testing.T) {
	f := parseFlags([]string{"--from-argus", "--version"})
	if !f.fromArgus || !f.version || f.background || f.orb {
		t.Fatalf("flags: %+v", f)
	}
}
