package main

import (
	"strings"
	"testing"
)

func TestContTrim0272(t *testing.T) {
	run := func(prev string, chunks ...string) (string, string) {
		var out strings.Builder
		c := newContTrim(prev, func(s string) { out.WriteString(s) })
		full := ""
		for _, ch := range chunks {
			c.Write(ch)
			full += ch
		}
		c.Flush()
		return out.String(), c.TrimResult(full)
	}
	cases := []struct {
		prev, want string
		chunks     []string
	}{
		{"Kitwe now, not Ndola — got", " it, Lina's a nurse in Kitwe.", []string{"Kitwe now, ", "not Ndola — got", " it, Lina's a nurse in Kitwe."}},
		{"The fix is to use", " dict.get with a default.", []string{"fix is to use", " dict.get with a default."}},
		{"The fix is to use", "dict.get with a default.", []string{"dict.get with a default."}},
		{"", "Anything.", []string{"Anything."}},
	}
	for _, c := range cases {
		shown, kept := run(c.prev, c.chunks...)
		if shown != c.want || kept != c.want {
			t.Errorf("prev %q: shown %q kept %q, want %q", c.prev, shown, kept, c.want)
		}
	}
}
