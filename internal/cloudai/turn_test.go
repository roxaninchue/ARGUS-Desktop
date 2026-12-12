package cloudai

import (
	"net/http"
	"strings"
	"testing"
)

func TestHeaderSafe(t *testing.T) {
	if got := headerSafe("groq/llama 3\r\nX-Evil: 1"); strings.ContainsAny(got, " \r\n") {
		t.Fatalf("unsafe header value %q", got)
	}
	if len(headerSafe(strings.Repeat("a", 500))) != 120 {
		t.Fatal("header value not capped at 120")
	}
	var nilTurn *Turn
	nilTurn.Served("x") // no panic
	nilTurn.Apply(http.Header{})
}
