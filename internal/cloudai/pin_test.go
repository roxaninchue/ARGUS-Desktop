package cloudai

import (
	"net/http"
	"testing"
)

// 0.29.1: a pure chat keeps one model: the route token the gateway answered with seeds the next turn.
func TestServedTokenAndSeed(t *testing.T) {
	h := http.Header{}
	h.Set("X-Blaze-Route", "r_0123456789abcdef")
	if servedToken(h) != "r_0123456789abcdef" {
		t.Fatal("normal lane token")
	}
	h = http.Header{}
	h.Set("X-Argus-Model", "r_fedcba9876543210")
	if servedToken(h) != "r_fedcba9876543210" {
		t.Fatal("direct lane token")
	}
	h.Set("X-Argus-Model", "groq/llama")
	if servedToken(h) != "" {
		t.Fatal("only route tokens")
	}
	turn := NewTurn()
	turn.Seed("r_0123456789abcdef")
	turn.Served("r_fedcba9876543210")
	if turn.Pin() != "r_0123456789abcdef" || turn.Seeded() != "r_0123456789abcdef" || turn.Last() != "r_fedcba9876543210" {
		t.Fatalf("pin %q seeded %q last %q", turn.Pin(), turn.Seeded(), turn.Last())
	}
	req := http.Header{}
	turn.Apply(req)
	if req.Get(PreferHeader) != "r_0123456789abcdef" {
		t.Fatal("prefer header")
	}
	var nilTurn *Turn
	nilTurn.Seed("x")
	if nilTurn.Seeded() != "" || nilTurn.Last() != "" {
		t.Fatal("nil turn")
	}
}
