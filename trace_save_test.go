package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/cloudai"
	"github.com/lacksonkapapahue/argus-desktop/internal/weights"
)

// Every finished turn's trace is kept as one JSON line tagged with the weights ID it ran on; a private chat keeps none.
func TestTraceIsSavedWithItsWeights(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{}

	tr := newTurnTrace("turn-1")
	tr.tool(1, "run_shell", time.Now(), "ok", false)
	a.emitTrace(&session{id: "chat-1"}, tr, cloudai.NewTurn(), time.Now())

	priv := newTurnTrace("turn-private")
	a.emitTrace(&session{id: privatePrefix + "x"}, priv, cloudai.NewTurn(), time.Now())

	b, err := os.ReadFile(traceLogPath())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 1 {
		t.Fatalf("want 1 saved trace, got %d:\n%s", len(lines), b)
	}
	var got struct {
		Turn, Weights, At string
		Tools             []traceTool
	}
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatal(err)
	}
	if got.Turn != "turn-1" || got.Weights != weights.Default.ID() || got.At == "" || len(got.Tools) != 1 {
		t.Fatalf("saved %+v, want turn-1 tagged %s with one tool", got, weights.Default.ID())
	}
}
