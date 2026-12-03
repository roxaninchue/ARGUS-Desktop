package llm

import (
	"strings"
	"testing"
)

// 0.36.0: prose passes on once per streamed chunk, not once per character, in order.
func TestTextGuardOneEventPerChunk(t *testing.T) {
	var got []string
	g := &TextGuard{Known: []string{"run_shell"}, Out: func(s string) { got = append(got, s) }}
	for _, c := range []string{"The", " capital of Zambia", " is Lusaka,\nand today is", " 3 December", " 2026."} {
		g.Write(c)
	}
	all := strings.Join(got, "") + g.Held()
	if all != "The capital of Zambia is Lusaka,\nand today is 3 December 2026." {
		t.Fatalf("text: %q", all)
	}
	if len(got) > 5 {
		t.Fatalf("%d events for 5 chunks: %q", len(got), got)
	}
}
