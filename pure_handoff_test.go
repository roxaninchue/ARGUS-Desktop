package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
	"github.com/lacksonkapapahue/argus-desktop/internal/tools"
)

// A turn stopped by a new message with an untested file hands it to a verifier agent. The agent starts locked on
// that file: its first "done" is held, it runs a check that covers the file, then it finishes and the result reaches
// the chat that started it.
func TestHandoffVerifierHeldUntilGreen(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
	a, s, _ := gateApp(t)
	a.envs = map[string]*tools.Env{}
	dir := a.prefs.Folder
	if err := os.WriteFile(filepath.Join(dir, "ball.sh"), []byte("echo bounce\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	vg := newVerifyGate(a, s, "write ball.sh that prints bounce")
	full := filepath.Join(dir, "ball.sh")
	vg.files[full] = &vfile{full: full, shown: "ball.sh", lang: "Shell", ver: 1, syntaxOK: true, syntaxBy: "fake"}
	vg.order = append(vg.order, full)

	var seen []string
	step := 0
	results := make(chan agents.View, 1)
	m := agents.New(agents.Runtime{
		Complete: func(ctx context.Context, msgs []llm.Message, _ []llm.Tool) (*llm.Result, error) {
			step++
			last := msgs[len(msgs)-1].Content
			seen = append(seen, last)
			switch step {
			case 1:
				if !strings.Contains(last, "ball.sh") || !strings.Contains(last, "not tested") {
					t.Errorf("brief: %q", last)
				}
				return &llm.Result{Text: "Looks fine to me.", Finish: "stop"}, nil
			case 2:
				var c llm.ToolCall
				c.ID, c.Function.Name, c.Function.Arguments = "c1", pureShellName, `{"command":"sh ball.sh"}`
				return &llm.Result{ToolCalls: []llm.ToolCall{c}, Finish: "tool_calls"}, nil
			}
			return &llm.Result{Text: "Ran sh ball.sh: prints bounce. All green.", Finish: "stop"}, nil
		},
		Tools:    func(*agents.Agent) []llm.Tool { return nil },
		Known:    func() []string { return []string{pureShellName} },
		Exec:     a.agentExec,
		System:   func(*agents.Agent) string { return "sys" },
		MaxSteps: 10,
		After:    a.agentAfter,
		Hold:     a.agentHold,
	}, t.TempDir(), 2)
	m.OnResult = func(v agents.View) { results <- v }
	a.agents = m

	h := a.handoffVerify(s, vg)
	if !strings.HasPrefix(h, VerifierPrefix) {
		t.Fatalf("handle %q", h)
	}
	select {
	case v := <-results:
		if v.Status != agents.Done || !strings.Contains(v.Result, "All green") || v.Conv != s.id {
			t.Fatalf("result: %+v", v)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("verifier never finished")
	}
	if step != 3 || len(seen) < 2 || !strings.Contains(seen[1], gateMarker) {
		t.Fatalf("steps %d, held note %q", step, seen)
	}
}

// Nothing red: nothing to hand off.
func TestHandoffNothingRed(t *testing.T) {
	a, s, _ := gateApp(t)
	a.agents = agents.New(agents.Runtime{}, t.TempDir(), 1)
	if h := a.handoffVerify(s, newVerifyGate(a, s, "hi")); h != "" {
		t.Fatalf("handed off %q", h)
	}
}
