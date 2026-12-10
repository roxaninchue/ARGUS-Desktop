package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A chat is saved whole through a temp file and a rename, and leaves no temp file behind.
func TestSaveConvWritesWholeFile(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := NewApp()
	s := &session{id: "savetest", started: true, hist: []llm.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: strings.Repeat("x", 1<<20)}}}
	a.saveConv(s)
	s.hist = append(s.hist, llm.Message{Role: "user", Content: "again"})
	a.saveConv(s)
	b, err := os.ReadFile(filepath.Join(convDir(), "savetest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c Conv
	if err := json.Unmarshal(b, &c); err != nil || len(c.Messages) != 3 {
		t.Fatalf("saved chat: err=%v messages=%d", err, len(c.Messages))
	}
	if left, _ := filepath.Glob(filepath.Join(convDir(), "*.tmp")); len(left) > 0 {
		t.Fatalf("temp files left: %v", left)
	}
	// a.mu is free again after a save.
	a.mu.Lock()
	a.mu.Unlock()
}
