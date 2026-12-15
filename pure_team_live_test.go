package main

// Live check of how Argus leads its team, against a real model through an OpenAI-compatible gateway. Skipped unless
// ARGUS_LIVE_KEY is set (ARGUS_LIVE_BASE defaults to the ARGUS Gateway, ARGUS_LIVE_MODEL to argus-auto). Each case is
// one user message on a team of three bots; it checks the first move Argus makes.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/config"
	"github.com/lacksonkapapahue/argus-desktop/internal/llm"
)

func liveTurn(base, key, model string, msgs []llm.Message, tl []llm.Tool) (*llm.Result, error) {
	body, _ := json.Marshal(map[string]any{"model": model, "messages": msgs, "tools": tl, "temperature": 0.2})
	req, _ := http.NewRequest("POST", strings.TrimRight(base, "/")+"/chat/completions", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	c := &http.Client{Timeout: 120 * time.Second}
	r, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer r.Body.Close()
	var out struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Content   string         `json:"content"`
				ToolCalls []llm.ToolCall `json:"tool_calls"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Error any `json:"error"`
	}
	if err := json.NewDecoder(r.Body).Decode(&out); err != nil || len(out.Choices) == 0 {
		return nil, fmt.Errorf("status %d, err %v, body error %v", r.StatusCode, err, out.Error)
	}
	m := out.Choices[0].Message
	return &llm.Result{Text: m.Content, ToolCalls: m.ToolCalls, Model: out.Model, Finish: out.Choices[0].Finish}, nil
}

func TestPureTeamLive(t *testing.T) {
	key := os.Getenv("ARGUS_LIVE_KEY")
	if key == "" {
		t.Skip("ARGUS_LIVE_KEY not set")
	}
	base := os.Getenv("ARGUS_LIVE_BASE")
	if base == "" {
		base = "https://blaze-gateway.blaze-app.workers.dev/v1"
	}
	model := os.Getenv("ARGUS_LIVE_MODEL")
	if model == "" {
		model = "argus-auto"
	}
	cases := []struct{ say, want string }{
		{"What's 17 times 23?", "none"},
		{"Make me a bot that keeps an eye on new free LLM models and tells me what's worth trying.", "create_bot"},
		{"Have the team dig into the top five Zambian fintech startups: who funds them, what they charge, how big they are. I'll check back later.", "ask_bot"},
		{"Give Kade web access and make it think harder.", "edit_bot"},
		{"Every Monday at 8am, have Nova send me a short roundup of AI news.", "schedule_bot"},
		{"Make Nova's reports shorter and have it focus on African markets.", "edit_bot"},
		{"I want a new agent.", "ask_user|none"},
	}
	pass := 0
	for _, c := range cases {
		a, s := pureWebApp(t, "autopilot")
		_ = a
		t.Setenv("ARGUS_HOME", t.TempDir())
		a.cfg = &config.Config{}
		for _, b := range []BotSaveReq{
			{Name: "Nova", Label: "Research", Portfolio: "Market and competitor research", Kits: []string{"web", "files"}},
			{Name: "Kade", Label: "Engineering", Portfolio: "Code, builds and tests for the user's repos", Kits: []string{"terminal", "files"}},
			{Name: "Iris", Label: "Writing", Portfolio: "Drafts posts, docs and emails", Kits: []string{"files"}},
		} {
			if r := a.BotSave(b); !r.OK {
				t.Fatal(r.Error)
			}
		}
		var res *llm.Result
		var err error
		completeTurn = func(ctx context.Context, _ *config.Config, msgs []llm.Message, tl []llm.Tool, o llm.Opts) (*llm.Result, error) {
			if res == nil && err == nil {
				if os.Getenv("ARGUS_LIVE_DRY") != "" {
					names := []string{}
					for _, x := range tl {
						names = append(names, x.Function.Name)
					}
					t.Logf("tools: %v\nteam line in system: %v", names, strings.Contains(msgs[0].Content, "Nova"))
					err = fmt.Errorf("dry")
					return nil, err
				}
				res, err = liveTurn(base, key, model, msgs, tl)
				if err != nil {
					return nil, err
				}
				return res, nil
			}
			return &llm.Result{Text: "ok", Finish: "stop"}, nil
		}
		s.id = "live-team"
		s.hist = []llm.Message{{Role: "user", Content: c.say}}
		a.runPure(context.Background(), s, &turnTrace{})
		if err != nil {
			t.Logf("%q: error %v", c.say, err)
			continue
		}
		got := "none"
		var args []string
		for _, tc := range res.ToolCalls {
			if got == "none" {
				got = tc.Function.Name
			}
			args = append(args, tc.Function.Name+" "+tc.Function.Arguments)
		}
		ok := false
		for _, w := range strings.Split(c.want, "|") {
			ok = ok || w == got
		}
		if ok {
			pass++
		}
		t.Logf("[%v] %s (%s)\n  user: %s\n  calls: %s\n  text: %.300s", map[bool]string{true: "OK", false: "MISS"}[ok], got, res.Model, c.say, strings.Join(args, " | "), res.Text)
	}
	t.Logf("%d of %d as expected", pass, len(cases))
}
