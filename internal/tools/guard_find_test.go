package tools

import (
	"strings"
	"testing"
)

// B3 (Push B review, 2026-12-14): find -exec/-execdir/-ok/-okdir run their words up to ; \; or + as a command, but
// runsOf left them inside the find line, so only find -delete was on the floor.
func TestFloorFindExec(t *testing.T) {
	for c, line := range map[string]string{
		`find . -name '*.md' -exec rm {} \;`:              "rm {}",
		`find . -name '*.md' -exec rm {} ';'`:             "rm {}",
		`find . -exec rm -rf {} +`:                        "rm -rf {}",
		`find . -name x -execdir rm {} \;`:                "rm {}",
		`find . -name '*.bak' -ok rm {} \;`:               "rm {}",
		`find docs -okdir rm -f {} \;`:                    "rm -f {}",
		`find . -maxdepth 0 -exec git push \;`:            "git push",
		`find . -type f -exec shred -u {} +`:              "shred -u {}",
		`find . -name '*.txt' -exec unlink {} \; -print`:  "unlink {}",
		`find . -type f -exec sh -c 'rm "$1"' _ {} \;`:    `rm $1`,
		`find src -exec echo {} \; -exec rm {} \;`:        "rm {}",
		`sudo find /srv/x -name '*.md' -exec rm -- {} \;`: "rm -- {}",
	} {
		if FloorReason(c) == "" {
			t.Errorf("not on the floor: %q (runsOf=%q)", c, runsOf(c))
		}
		if !risky(c) {
			t.Errorf("not risky: %q", c)
		}
		if !strings.Contains("\n"+runsOf(c)+"\n", "\n"+line+"\n") {
			t.Errorf("runsOf(%q) = %q, want a line %q", c, runsOf(c), line)
		}
	}
	for _, c := range []string{`find . -name '*.go' -exec grep -l foo {} +`, `find . -type f -exec ls -l {} \;`, `find . -name '*.md' -exec wc -l {} +`} {
		if r := FloorReason(c); r != "" {
			t.Errorf("on the floor: %q (%s)", c, r)
		}
	}
}
