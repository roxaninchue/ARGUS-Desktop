package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/brand"
	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// The bot's system line follows the pure-models rules: one message, facts not instructions, Argus's voice with the
// bot's name, names no provider or model, and carries argus_status.
func TestBotSystemLineIsPure(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	if r := a.BotSave(BotSaveReq{Name: "Wren", Label: "Writer", Kits: []string{"web", "files", "terminal", "memory", "alerts", "data"}, Place: "computer", Color: "#EC4899"}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	b := a.BotGet("wren").Bot
	botResolve(&b)
	line := a.botSystemLine(b, "", nil, time.Now())
	low := strings.ToLower(line)
	for _, w := range []string{"never", "don't", "must", "always", "should", "please"} {
		if strings.Contains(low, w) {
			t.Errorf("an instruction (%q), not a fact: %q", w, line)
		}
	}
	for _, w := range []string{"openai", "gpt", "anthropic", "claude", "gemini", "llama", "qwen", "deepseek", "glm", "nvidia", "groq", "blaze", "finn"} {
		if strings.Contains(low, w) {
			t.Errorf("names %q: %q", w, line)
		}
	}
	for _, w := range []string{"You are Wren", "Wren talks like", pureStatusName, "file_write", "Current date and time", pureDataFact} {
		if !strings.Contains(line, w) {
			t.Errorf("missing %q: %q", w, line)
		}
	}
	if strings.Contains(line, brand.NAME+" talks like") {
		t.Errorf("voice kept Argus's name: %q", line)
	}
	a.prefs.Personality = "plain"
	if strings.Contains(a.botSystemLine(b, "", nil, time.Now()), "talks like") {
		t.Error("plain personality still has a voice")
	}
}

// A bot's tool that ignores Stop is dropped after the grace, and the turn ends.
func TestBotToolHonorsStop(t *testing.T) {
	oldG := botStopGrace
	botStopGrace = 50 * time.Millisecond
	botExecHook = func(ctx context.Context, x *botBox, allowed map[string]bool, name, args string) string {
		time.Sleep(3 * time.Second) // a tool that never looks at ctx
		return "late"
	}
	t.Cleanup(func() { botExecHook, botStopGrace = nil, oldG })
	a := &App{}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	t0 := time.Now()
	res := a.botExecStoppable(ctx, &botBox{a: a}, map[string]bool{"run_shell": true}, "run_shell", `{"command":"sleep 100"}`)
	if took := time.Since(t0); took > time.Second || !strings.HasPrefix(res, "Stopped by the user") {
		t.Fatalf("%v %q", took, res)
	}
}

// A bot's reply gets the claim check, with its own tool names: "I've saved it to memory" after memory_save is
// backed; after nothing, it isn't.
func TestBotClaimCheckReadsBotTools(t *testing.T) {
	c := llm.ToolCall{}
	c.Function.Name, c.Function.Arguments = "memory_save", `{"text":"x"}`
	it := botReceiptFor(c, "Saved line 4.", time.Millisecond)
	if u := unproven("I've saved that to your memory.", []receiptItem{it}); len(u) != 0 {
		t.Fatalf("flagged with memory_save: %v", u)
	}
	if u := unproven("I've saved that to your memory.", nil); len(u) == 0 {
		t.Fatal("not flagged with no call")
	}
}

// Every bot can answer "where is my key" with argus_status in one call.
func TestBotHasStatus(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.BotSave(BotSaveReq{Name: "Quill", Label: "Writer", Kits: []string{}, Color: "#EC4899"})
	b := a.BotGet("quill").Bot
	found := false
	for _, tl := range botTools(b) {
		found = found || tl.Function.Name == pureStatusName
	}
	if !found {
		t.Fatal("no argus_status")
	}
	var mu sync.Mutex
	n := 0
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, msgs []llm.Message, _ []llm.Tool, o llm.Opts) (*llm.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		n++
		if n == 1 {
			return &llm.Result{ToolCalls: []llm.ToolCall{call("s1", pureStatusName, `{}`)}}, nil
		}
		if !strings.Contains(msgs[len(msgs)-1].Content, "Desktop") {
			return &llm.Result{Text: "no status"}, nil
		}
		return &llm.Result{Text: "Your keys are listed in Settings."}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	a.BotSend("quill", "where is my key?")
	det := waitBotIdle(t, "quill", 2)
	last := det.Messages[len(det.Messages)-1]
	if last.Content != "Your keys are listed in Settings." || len(last.Receipt) != 1 || last.Receipt[0].Tool != pureStatusName {
		t.Fatalf("%q %+v", last.Content, last.Receipt)
	}
}

// Bots are Argus: every bot has argus_docs and it answers from the guide.
func TestBotHasDocs(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	a.BotSave(BotSaveReq{Name: "Quill", Label: "Writer", Kits: []string{}, Color: "#EC4899"})
	b := a.BotGet("quill").Bot
	n := 0
	for _, tl := range botTools(b) {
		if tl.Function.Name == pureManualName {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("argus_docs %d times", n)
	}
	if r := a.botExec(context.Background(), &botBox{bot: b}, map[string]bool{}, pureManualName, `{"query":"pair phone"}`); !strings.Contains(r, "Pairing") {
		t.Fatalf("%q", r)
	}
}
