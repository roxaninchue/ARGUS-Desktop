//go:build live

package llm

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
)

// TestHarnessLive drives the real CLIs found on PATH. Set ARGUS_HARNESS_LIVE=1, and
// ARGUS_HARNESS_MODEL=<id>:<model> for the one expected to answer (for example
// cli-opencode:opencode/big-pickle, a free model that needs no sign-in). Every other CLI found
// must either answer or fail with a plain line.
func TestHarnessLive(t *testing.T) {
	if os.Getenv("ARGUS_HARNESS_LIVE") == "" {
		t.Skip("set ARGUS_HARNESS_LIVE=1")
	}
	want := strings.SplitN(os.Getenv("ARGUS_HARNESS_MODEL"), ":", 2)
	hs := DiscoverHarnesses()
	if len(hs) == 0 {
		t.Fatal("no agent CLI found on PATH")
	}
	for _, h := range hs {
		t.Logf("found %s (%s) at %s", h.ID, h.Kind, h.Path)
	}
	for _, h := range hs {
		model := ""
		if len(h.Models) > 0 {
			model = h.Models[0]
		}
		expect := len(want) == 2 && want[0] == h.ID
		if expect {
			model = want[1]
		}
		p, _ := config.ProviderByID(h.ID)
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		start := time.Now()
		msgs := []Message{{Role: "system", Content: "You are a helpful assistant inside a desktop app."},
			{Role: "user", Content: "Use the file_read tool to read notes.txt."}}
		r, err := Chat(ctx, p, "", model, msgs, []Tool{fileReadTool()}, nil)
		cancel()
		if err != nil {
			t.Logf("%s (%s): %v [%s]", h.ID, model, err, time.Since(start).Round(time.Second))
			if expect {
				t.Errorf("%s should have answered", h.ID)
			}
			continue
		}
		t.Logf("%s (%s): text=%q calls=%d [%s]", h.ID, model, r.Text, len(r.ToolCalls), time.Since(start).Round(time.Second))
		if expect && (len(r.ToolCalls) != 1 || r.ToolCalls[0].Function.Name != "file_read" || !strings.Contains(r.ToolCalls[0].Function.Arguments, "notes.txt")) {
			t.Errorf("%s: want a file_read call for notes.txt, got %+v", h.ID, r.ToolCalls)
		}
		if expect && len(r.ToolCalls) == 1 {
			msgs = append(msgs, Message{Role: "assistant", Content: r.Text, ToolCalls: r.ToolCalls},
				Message{Role: "tool", Name: "file_read", ToolCallID: r.ToolCalls[0].ID, Content: "The meeting moved to Thursday 3 pm."})
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
			r2, err := Chat(ctx, p, "", model, msgs, []Tool{fileReadTool()}, nil)
			cancel()
			if err != nil || !strings.Contains(strings.ToLower(r2.Text), "thursday") {
				t.Errorf("%s: second step should use the result: %v %+v", h.ID, err, r2)
			} else {
				t.Logf("%s second step: %q", h.ID, r2.Text)
			}
		}
	}
}

func fileReadTool() Tool {
	var t Tool
	t.Type = "function"
	t.Function.Name = "file_read"
	t.Function.Description = "Read a text file in the user's folder."
	t.Function.Parameters = map[string]any{"type": "object", "properties": map[string]any{"path": map[string]any{"type": "string"}}, "required": []string{"path"}}
	return t
}

// TestPerchLive lists the real Perch's models (no sign-in needed) and, when ARGUS_PERCH_MODEL is set and Perch is
// signed in, gets one reply on that model.
func TestPerchLive(t *testing.T) {
	if os.Getenv("ARGUS_HARNESS_LIVE") == "" {
		t.Skip("set ARGUS_HARNESS_LIVE=1")
	}
	DiscoverHarnesses()
	h, ok := HarnessByID("cli-perch")
	if !ok {
		t.Skip("perch isn't on PATH")
	}
	if h.Kind != KindPerch {
		t.Fatalf("perch should use its own driver, got %s", h.Kind)
	}
	ms, err := HarnessModels(context.Background(), h.ID)
	if err != nil || len(ms) < 10 {
		t.Fatalf("Perch should list its tiers and named models: %v %+v", err, ms)
	}
	var ids []string
	for _, m := range ms {
		ids = append(ids, m.ID)
	}
	t.Logf("%d models: %s", len(ms), strings.Join(ids, ", "))
	model := os.Getenv("ARGUS_PERCH_MODEL")
	if model == "" {
		return
	}
	p, _ := config.ProviderByID(h.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	start := time.Now()
	r, err := Chat(ctx, p, "", model, []Message{{Role: "user", Content: "Reply with exactly: PONG"}}, nil, nil)
	if err != nil {
		t.Fatalf("%s: %v", model, err)
	}
	t.Logf("%s answered in %s: %q", model, time.Since(start).Round(time.Millisecond), r.Text)
	if !strings.Contains(strings.ToUpper(r.Text), "PONG") {
		t.Fatalf("unexpected reply %q", r.Text)
	}
}

// TestCheckProgramPerchLive adds Perch the way a user would and expects its whole model list.
func TestCheckProgramPerchLive(t *testing.T) {
	c, err := CheckProgram(context.Background(), "", "perch", "auto", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Harness.Kind != KindPerch || len(c.Models) < 10 {
		t.Fatalf("kind %q, %d models: %v", c.Harness.Kind, len(c.Models), c.Models)
	}
	t.Logf("%d models; note: %s", len(c.Models), c.Note)
}
