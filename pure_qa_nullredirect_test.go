package main

import "testing"

// A redirect to the null device keeps a command read-only; one that only starts like it ("2>nulx") writes a
// file, so the command asks first.
func TestQANullRedirectWholeToken(t *testing.T) {
	for _, c := range []string{"ls 2>/dev/null", "ls 2> /dev/null", "ls >/dev/null 2>&1", "ls 2>nul", "ls 2>NUL",
		"ls 2>$null", "ls 2>/dev/null | head", "ls 2>&1|head", "ls 2>/dev/null; pwd"} {
		if !readOnlyCmd(c) {
			t.Errorf("%q should run without asking", c)
		}
	}
	for _, c := range []string{"ls 2>nulx", "ls >/dev/nullx", "ls 2>nul.txt", "ls 2>$nullfile", "ls > out.txt"} {
		if readOnlyCmd(c) {
			t.Errorf("%q writes a file and should ask", c)
		}
	}
}
