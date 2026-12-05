package main

import "testing"

// A read-only command handed to a shell runs in Auto like the bare command; anything else wrapped still asks.
func TestPureAskShellWrapped(t *testing.T) {
	for cmd, ask := range map[string]bool{
		`sh -c "cd /tmp && pwd"`:                     false,
		`bash -c 'pwd'`:                              false,
		`/bin/sh -c 'cd / && pwd'`:                   false,
		`exec bash -c 'cd / && pwd'`:                 false,
		`exec /bin/bash --login -c 'cd /home && ls'`: false,
		`bash -lc 'git status'`:                      false,
		`sh -c 'rm -rf /tmp/x'`:                      true,
		`sh -c 'pwd' && rm x`:                        true,
		`sh -c "echo $(rm x)"`:                       true,
		`sh -c 'echo hi' > out.txt`:                  true,
		`bash -c 'echo a'; touch b`:                  true,
		`sh -c 'pwd'"; rm x"`:                        true,
		`python3 -c 'print(1)'`:                      true,
	} {
		if got := pureAsk("auto", cmd); got != ask {
			t.Errorf("%q: ask %v, want %v", cmd, got, ask)
		}
	}
}
