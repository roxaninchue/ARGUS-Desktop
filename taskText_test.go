package main

import (
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A [Continue] is judged against the request it picks back up, not its own words.
func TestTaskTextSkipsContinue(t *testing.T) {
	h := []llm.Message{
		{Role: "user", Content: "Can you make agent/bots?"},
		{Role: "assistant", Content: "Yes."},
		{Role: "user", Content: "/nwe"},
		{Role: "assistant", Content: "…"},
		{Role: "user", Content: continueTag + " Pick up exactly where you stopped."},
	}
	if got := taskText(h); got != "/nwe" {
		t.Fatalf("taskText = %q, want /nwe", got)
	}
}
