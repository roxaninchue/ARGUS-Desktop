package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lacksonkapapahue/argus-desktop/internal/agents"
)

// Interactive questions (Unreleased): a background agent's ask_user reaches the card as one event with its questions,
// and the card's answers come back to the agent mapped to each question.
func askAndAnswer(t *testing.T, raw, reply string) (map[string]any, string) {
	t.Helper()
	a := testApp(t)
	a.ctx = context.Background()
	a.questions = map[string]chan string{}
	a.agents = agents.New(agents.Runtime{}, t.TempDir(), 1)
	old := agentAway
	agentAway = func(*App) (string, bool) { return "", false }
	t.Cleanup(func() { agentAway = old })
	var mu sync.Mutex
	var ev map[string]any
	oldHook := setEmitHook(func(name string, d any) {
		if name == "agent_question" {
			mu.Lock()
			ev, _ = d.(map[string]any)
			mu.Unlock()
		}
	})
	t.Cleanup(func() { setEmitHook(oldHook) })
	done := make(chan string, 1)
	go func() { done <- a.agentQuestion(context.Background(), "shop", raw) }()
	var id string
	for i := 0; i < 200 && id == ""; i++ {
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		if ev != nil {
			id, _ = ev["id"].(string)
		}
		mu.Unlock()
	}
	if id == "" {
		t.Fatal("no agent_question event")
	}
	a.AnswerAgent(id, reply)
	select {
	case res := <-done:
		return ev, res
	case <-time.After(2 * time.Second):
		t.Fatal("the agent never got the answer")
	}
	return nil, ""
}

func TestAgentQuestionCard(t *testing.T) {
	ev, res := askAndAnswer(t, `{"questions":[{"id":"color","prompt":"What color?","options":["Red","Blue"]},{"id":"size","prompt":"What size?","options":["S","M"],"allow_free_text":false}]}`,
		`{"answers":[{"id":"color","text":"Teal"},{"id":"size","choice":"M"}]}`)
	qs, _ := ev["questions"].([]agents.AskQuestion)
	if len(qs) != 2 || ev["agent"] != "shop" || qs[1].AllowFreeText {
		t.Fatalf("event: %+v", ev)
	}
	if !strings.Contains(res, `color ("What color?"): typed their own answer "Teal"`) || !strings.Contains(res, `size ("What size?"): chose option "M"`) {
		t.Fatalf("result: %s", res)
	}
}

func TestAgentQuestionLegacyUnchanged(t *testing.T) {
	ev, res := askAndAnswer(t, `{"question":"Which file?","choices":["a.txt","b.txt"]}`, "b.txt")
	if ev["question"] != "Which file?" || len(ev["choices"].([]string)) != 2 {
		t.Fatalf("event keeps question and choices: %+v", ev)
	}
	if res != "The user answered: b.txt" {
		t.Fatalf("result: %q", res)
	}
}

func TestAgentQuestionNeedsAQuestion(t *testing.T) {
	a := testApp(t)
	if res := a.agentQuestion(context.Background(), "shop", `{}`); res != "Error in ask_user: write the question." {
		t.Fatalf("%q", res)
	}
}
