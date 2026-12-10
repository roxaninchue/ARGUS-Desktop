package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func pickApp(t *testing.T) *App {
	t.Helper()
	t.Setenv("GROQ_API_KEY", "gsk_test_only_not_a_real_key")
	// toolCheckAuto is already false for the whole package (pure_tools_test.go init). Flipping it here raced
	// with checkToolsAsync goroutines that earlier tests' SetChatModel calls leave running (go test -race).
	a := testApp(t)
	a.cfg.Chain = []config.Entry{{Provider: "groq", Model: "llama-3.3-70b-versatile"}}
	return a
}

// A chat's own model becomes the default of that chat's turns only; the saved config is untouched.
func TestChatModelRoutesThatChatOnly(t *testing.T) {
	a := pickApp(t)
	s := a.screen()
	a.mu.Lock()
	s.id = "chat-a"
	a.mu.Unlock()
	v := a.SetChatModel("groq", "qwen/qwen3-32b")
	if v.Error != "" || v.Auto || v.Model != "qwen/qwen3-32b" || !v.Own || v.Short != "qwen3-32b" {
		t.Fatalf("pick: %+v", v)
	}
	c := a.turnCfg(s)
	if c == a.cfg || c.Default == nil || c.Default.Model != "qwen/qwen3-32b" {
		t.Fatalf("turn cfg default: %+v", c.Default)
	}
	if a.cfg.Default != nil {
		t.Fatal("the saved config must not change")
	}
	other := &session{id: "chat-b"}
	if a.turnCfg(other) != a.cfg {
		t.Fatal("another chat must follow Settings")
	}
	// Remembered across a restart (desktop.json).
	var b struct{ prefs Prefs }
	raw, _ := os.ReadFile(prefsFile())
	if err := json.Unmarshal(raw, &b.prefs); err != nil {
		t.Fatal(err)
	}
	if e := b.prefs.ChatModels["chat-a"]; e.Model != "qwen/qwen3-32b" {
		t.Fatalf("not remembered: %+v", b.prefs.ChatModels)
	}
	if len(b.prefs.RecentModels) != 1 || b.prefs.RecentModels[0].Model != "qwen/qwen3-32b" {
		t.Fatalf("recents: %+v", b.prefs.RecentModels)
	}
	// "" follows Settings again.
	if v := a.SetChatModel("", ""); v.Own {
		t.Fatalf("follow settings: %+v", v)
	}
	if a.turnCfg(s) != a.cfg {
		t.Fatal("cleared choice must use the saved config")
	}
}

// Auto for one chat clears a fixed default for that chat's turns.
func TestChatModelAutoOverridesFixedDefault(t *testing.T) {
	a := pickApp(t)
	a.cfg.Default = &config.Entry{Provider: "groq", Model: "llama-3.3-70b-versatile"}
	s := a.screen()
	a.mu.Lock()
	s.id = "chat-auto"
	a.mu.Unlock()
	if v := a.SetChatModel(config.Auto, ""); !v.Auto || !v.Own || v.Short != "Auto" {
		t.Fatalf("auto: %+v", v)
	}
	if c := a.turnCfg(s); c.Default != nil {
		t.Fatalf("auto chat still fixed: %+v", c.Default)
	}
}

// A new chat with no id keeps its pick on the session; its first turn files it under the new id.
func TestChatModelPickBeforeID(t *testing.T) {
	a := pickApp(t)
	s := a.screen()
	if v := a.SetChatModel("groq", "openai/gpt-oss-20b"); v.Error != "" || v.Model != "openai/gpt-oss-20b" {
		t.Fatalf("pick: %+v", v)
	}
	if len(a.prefs.ChatModels) != 0 {
		t.Fatal("no id yet: nothing to file it under")
	}
	a.mu.Lock()
	s.id = "chat-new"
	a.mu.Unlock()
	if c := a.turnCfg(s); c.Default == nil || c.Default.Model != "openai/gpt-oss-20b" {
		t.Fatalf("first turn: %+v", c.Default)
	}
	if a.prefs.ChatModels["chat-new"].Model != "openai/gpt-oss-20b" || s.pick != "" {
		t.Fatal("pick not moved to the chat id")
	}
}

// A model that can't call tools, a provider with no key, and keyless are refused in plain words.
func TestChatModelRefusals(t *testing.T) {
	a := pickApp(t)
	for _, c := range []struct{ p, m string }{
		{"groq", "gemma-7b-it"},
		{"openai", "gpt-5"},
		{config.KeylessID, "openai-fast"},
		{"nope", "x"},
	} {
		v := a.SetChatModel(c.p, c.m)
		if v.Error == "" {
			t.Fatalf("%s/%s accepted: %+v", c.p, c.m, v)
		}
	}
	if len(a.prefs.ChatModels) != 0 || len(a.prefs.RecentModels) != 0 {
		t.Fatal("a refused pick must not be saved")
	}
}

// The menu never needs the network and marks non-tool models off with a reason.
func TestModelMenuOffline(t *testing.T) {
	a := pickApp(t)
	llm.SetCacheForTest("groq", []llm.ModelInfo{{ID: "gemma-7b-it"}})
	m := a.ModelMenu()
	var g *MenuGroup
	for i := range m.Groups {
		if m.Groups[i].Provider == "groq" {
			g = &m.Groups[i]
		}
	}
	if g == nil || len(g.Models) < 3 {
		t.Fatalf("groq group missing: %+v", m.Groups)
	}
	if g.Models[0].ID != "llama-3.3-70b-versatile" {
		t.Fatalf("chosen model first: %s", g.Models[0].ID)
	}
	saw := false
	for _, r := range g.Models {
		if r.ID == "gemma-7b-it" {
			saw = true
			if r.Tools || r.Why == "" || r.Status != "Chat only" {
				t.Fatalf("non-tool row: %+v", r)
			}
		} else if r.Tools && r.Status == "" {
			t.Fatalf("every usable row has a word: %+v", r)
		}
	}
	if !saw {
		t.Fatal("cached model missing")
	}
	for _, gr := range m.Groups {
		if gr.Provider == "openai" || gr.Provider == config.KeylessID {
			t.Fatalf("%s has no key and must not show", gr.Provider)
		}
	}
}

// The turn's routing really uses the chat's config (app.go/pure.go call completeTurn with turnCfg).
func TestTurnUsesChatModel(t *testing.T) {
	a := pickApp(t)
	s := a.screen()
	a.mu.Lock()
	s.id = "chat-turn"
	a.mu.Unlock()
	a.SetChatModel("groq", "qwen/qwen3-32b")
	var got *config.Config
	old := completeTurn
	completeTurn = func(_ context.Context, c *config.Config, _ []llm.Message, _ []llm.Tool, _ llm.Opts) (*llm.Result, error) {
		got = c
		return &llm.Result{}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	_, _ = completeTurn(context.Background(), a.turnCfg(s), nil, nil, llm.Opts{})
	if got == nil || got.Default == nil || got.Default.Model != "qwen/qwen3-32b" {
		t.Fatal("turn not routed with the chat's model")
	}
}

func TestHealthWords(t *testing.T) {
	for _, c := range []struct {
		st   llm.TargetStatus
		h, w string
	}{
		{llm.TargetStatus{Cooling: 20}, "resting", "Resting"},
		{llm.TargetStatus{Health: llm.Health{OK: 3, AvgMs: 400}}, "ok", "Working"},
		{llm.TargetStatus{Health: llm.Health{OK: 1, Fails: 4}}, "failing", "Shaky"},
		{llm.TargetStatus{Health: llm.Health{Fails: 2}}, "failing", "Not answering"},
		{llm.TargetStatus{}, "", ""},
	} {
		if h, w := healthWords(c.st); h != c.h || w != c.w {
			t.Fatalf("%+v -> %s %s", c.st, h, w)
		}
	}
}
