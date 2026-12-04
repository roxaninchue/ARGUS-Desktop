package main

import (
	"context"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

// A bot's own model routes that bot's turns only and is forgotten with the bot.
func TestBotModelRoutesThatBotOnly(t *testing.T) {
	a := pickApp(t)
	if r := a.BotSave(BotSaveReq{Name: "Vega", Label: "Engineering", Color: "#06B6D4"}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	if r := a.BotSave(BotSaveReq{Name: "Nova", Label: "Research", Color: "#22C55E"}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	if v := a.BotModel("vega"); v.Own {
		t.Fatalf("a new bot follows Settings: %+v", v)
	}
	v := a.SetBotModel("vega", "groq", "qwen/qwen3-32b")
	if v.Error != "" || !v.Own || v.Model != "qwen/qwen3-32b" {
		t.Fatalf("pick: %+v", v)
	}
	c := a.botTurnCfg("vega")
	if c == a.cfg || c.Default == nil || c.Default.Model != "qwen/qwen3-32b" {
		t.Fatalf("bot turn cfg: %+v", c.Default)
	}
	if a.cfg.Default != nil {
		t.Fatal("the saved config must not change")
	}
	if a.botTurnCfg("nova") != a.cfg {
		t.Fatal("another bot must follow Settings")
	}
	if _, own := a.chatChoice(nil, "vega"); own {
		t.Fatal("a bot's choice must not leak to a chat with the same id")
	}
	if v := a.SetBotModel("vega", config.Auto, ""); v.Error != "" || !v.Auto || !v.Own {
		t.Fatalf("auto: %+v", v)
	}
	if c := a.botTurnCfg("vega"); c == a.cfg || c.Default != nil {
		t.Fatalf("auto must clear the default: %+v", c.Default)
	}
	if v := a.SetBotModel("manager", "groq", "qwen/qwen3-32b"); v.Error == "" {
		t.Fatal("Argus's own model is the main chat's, not a bot's")
	}
	if r := a.BotDelete("vega"); !r.OK {
		t.Fatalf("delete: %+v", r)
	}
	if _, own := a.chatChoice(nil, botModelKey("vega")); own {
		t.Fatal("a deleted bot's model must be forgotten")
	}
}

func TestBotRetryCut(t *testing.T) {
	h := []BotMsg{{Role: "user", Content: "a"}, {Role: "assistant", Content: "A"}, {Role: "user", Content: "b"}, {Role: "assistant", Content: "B"}}
	keep, u, ok := botRetryCut(h)
	if !ok || u.Content != "b" || len(keep) != 3 {
		t.Fatalf("cut: %v %+v %d", ok, u, len(keep))
	}
	if _, _, ok := botRetryCut([]BotMsg{{Role: "user", Content: "a"}, {Role: "user", Content: "b", Queued: true}}); ok {
		t.Fatal("a queued message means it's still working")
	}
	if _, _, ok := botRetryCut(nil); ok {
		t.Fatal("nothing to ask again")
	}
}

// Retry replaces the bot's last answer with a fresh one and never repeats your message.
func TestBotRetryAsksAgain(t *testing.T) {
	t.Setenv("ARGUS_HOME", t.TempDir())
	a := &App{cfg: &config.Config{}}
	if r := a.BotSave(BotSaveReq{Name: "Vega", Color: "#06B6D4"}); !r.OK {
		t.Fatalf("save: %+v", r)
	}
	n := 0
	old := completeTurn
	completeTurn = func(_ context.Context, _ *config.Config, _ []llm.Message, _ []llm.Tool, _ llm.Opts) (*llm.Result, error) {
		n++
		if n == 1 {
			return &llm.Result{Text: "first"}, nil
		}
		return &llm.Result{Text: "second"}, nil
	}
	t.Cleanup(func() { completeTurn = old })
	if a.BotRetry("vega") != "nothing" {
		t.Fatal("an empty thread has nothing to ask again")
	}
	if st := a.BotSend("vega", "hello"); st != "ok" {
		t.Fatalf("send = %q", st)
	}
	wait := func(want string) []BotMsg {
		dl := time.Now().Add(3 * time.Second)
		for time.Now().Before(dl) {
			det := a.BotGet("vega")
			if !det.Bot.Running && len(det.Messages) == 2 && det.Messages[1].Content == want {
				botMu.Lock()
				_, busy := botRuns["vega"]
				botMu.Unlock()
				if !busy {
					return det.Messages
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("no %q reply: %+v", want, a.BotGet("vega").Messages)
		return nil
	}
	wait("first")
	if st := a.BotRetry("vega"); st != "ok" {
		t.Fatalf("retry = %q", st)
	}
	m := wait("second")
	if m[0].Role != "user" || m[0].Content != "hello" {
		t.Fatalf("thread after retry: %+v", m)
	}
	if a.BotRetry("manager") != "invalid" || a.BotRetry("ghost") != "not_found" {
		t.Fatal("retry guards")
	}
}
